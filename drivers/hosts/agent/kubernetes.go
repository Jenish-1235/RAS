package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Jenish-1235/ras/drivers/hosts"
)

// Where a program inside a cluster finds the cluster's own credentials.
const (
	clusterToken     = "/var/run/secrets/kubernetes.io/serviceaccount/token"
	clusterCA        = "/var/run/secrets/kubernetes.io/serviceaccount/ca.crt"
	clusterNamespace = "/var/run/secrets/kubernetes.io/serviceaccount/namespace"
)

const (
	// What the cluster's objects carry so that a restarted agent can find
	// a service again and tell which version it runs, and in which way.
	serviceLabel = "ras.service"
	portLabel    = "ras.port"
	// secretsName is the Secret of a namespace that holds its services' secrets.
	secretsName = "ras-secrets"
	// registryName is a pull secret a person may put beside the agent. It
	// is copied into every namespace the agent makes.
	registryName = "ras-registry"
	// tokenName is the Secret beside the agent that holds its own token for RAS.
	tokenName = "ras-agent"
	// rolloutLimit is how long a version has to become ready.
	rolloutLimit = 5 * time.Minute
	// dataSize is what is asked for a service's data when nothing says.
	dataSize = "5Gi"
	// ownPolicy is the network policy of a namespace: who may reach its pods.
	ownPolicy = "ras-own"
	// doorSuffix names the load balancer and the policy that make a
	// service its stage's way in from outside: <service>-public.
	doorSuffix = "-public"
	// shape names the way this agent lays a service out on a cluster. A
	// service laid out another way is stated again, once, by the agent
	// that knows the new way: nothing else would ever touch its Services.
	shapeLabel = "ras.shape"
	shape      = "2"
	// A cluster needs a moment to let a new pod's address through its
	// network policies. A service asks again and never notices; a job
	// asks once, at its start, and would be refused. So a job's pod waits
	// this long before the job starts, in the image the agent itself runs
	// on, which the cluster already has.
	settleImage   = "alpine:3.20"
	settleSeconds = "8"
)

// locked is what every container RAS starts on a cluster is held to: it
// can't gain privileges it wasn't started with, and it runs under the
// runtime's default filter of system calls.
var locked = map[string]any{"allowPrivilegeEscalation": false, "seccompProfile": map[string]string{"type": "RuntimeDefault"}}

// drain holds a pod that is being stopped for a few seconds before its
// program is told to stop. The cluster takes a pod off its Service at the
// moment it tells it to stop, and those that send traffic learn of that a
// moment later: a program that exits at once would turn that traffic away.
// The cluster does the waiting itself, so it works for an image with no
// shell or sleep in it.
var drain = map[string]any{"preStop": map[string]any{"sleep": map[string]int{"seconds": drainSeconds}}}

// drainSeconds is how long a pod that is being stopped still answers.
const drainSeconds = 5

// asked is what a container is given when its service doesn't say what it
// needs: enough for the cluster to place it.
var asked = map[string]any{"requests": map[string]string{"cpu": "25m", "memory": "64Mi"}}

var (
	// A Service's name is a DNS label that starts with a letter.
	clusterName = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)
	namespace   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	onMachine   = regexp.MustCompile(regexp.QuoteMeta(hosts.Machine) + `:([0-9]{1,5})`)
)

// Kubernetes runs the services that ship as images on the cluster this
// agent runs in, through the cluster's own API and with the agent's own
// service account. To RAS the cluster is one machine. A service is a
// Deployment and a Service in the namespace of its owner, so the services
// of one repository find each other by name and no other repository's can.
type Kubernetes struct {
	API string // where the cluster's API answers, such as https://10.43.0.1:443

	once   sync.Once
	client *http.Client
	mu     sync.Mutex
	homes  map[string]string // the namespace each service was last found in
	// keeping is held while a project's Secret is read and written: two of
	// its services may make the same secret at once, and must agree on it.
	keeping sync.Mutex
}

// failure is the cluster's API saying no.
type failure struct {
	status int
	said   string
}

func (f *failure) Error() string { return fmt.Sprintf("the cluster answered %d: %s", f.status, f.said) }

func missing(err error) bool {
	var f *failure
	return errors.As(err, &f) && f.status == http.StatusNotFound
}

// do asks the cluster's API. kind is the body's content type; out, when
// given, is filled from the answer.
func (k *Kubernetes) do(ctx context.Context, method, path, kind string, body, out any) error {
	k.once.Do(func() {
		pool := x509.NewCertPool()
		if ca, err := os.ReadFile(clusterCA); err == nil {
			pool.AppendCertsFromPEM(ca)
		}
		k.client = &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	})
	var sent io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		sent = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(k.API, "/")+path, sent)
	if err != nil {
		return err
	}
	// The token is read each time: the cluster replaces it while the agent runs.
	if token, err := os.ReadFile(clusterToken); err == nil {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	}
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	res, err := k.client.Do(req)
	if err != nil {
		return fmt.Errorf("reach the cluster: %w", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		var status struct{ Message string }
		_ = json.Unmarshal(raw, &status) // a plain answer is passed on as it is
		if status.Message == "" {
			status.Message = strings.TrimSpace(string(raw[:min(len(raw), 200)]))
		}
		return &failure{res.StatusCode, status.Message}
	}
	if out == nil {
		return nil
	}
	if text, plain := out.(*string); plain {
		*text = string(raw)
		return nil
	}
	return json.Unmarshal(raw, out)
}

// apply states what an object should be. Saying it twice is saying it once.
func (k *Kubernetes) apply(ctx context.Context, path string, object map[string]any) error {
	return k.do(ctx, http.MethodPatch, path+"?fieldManager=ras&force=true", "application/apply-patch+yaml", object, nil)
}

type object struct {
	Metadata struct {
		Name              string
		Namespace         string
		Generation        int64
		Annotations       map[string]string
		CreationTimestamp string // RFC 3339, so it sorts as text
		DeletionTimestamp string
	}
	Data map[string]string
	Spec struct {
		Containers []struct{ Image string }
	}
	Status struct {
		ObservedGeneration int64
		Replicas           int
		UpdatedReplicas    int
		AvailableReplicas  int
		Succeeded          int
		Failed             int
		ContainerStatuses  []struct {
			RestartCount int
			State        struct {
				Waiting    *struct{ Reason, Message string }
				Terminated *struct{ Reason, Message string }
			}
		}
	}
}

// deployment finds a service's Deployment, wherever in the cluster it is.
func (k *Kubernetes) deployment(ctx context.Context, service string) (object, bool, error) {
	if !clusterName.MatchString(service) {
		return object{}, false, fmt.Errorf("%q can't be a service's name on a cluster: lower-case letters, digits and dashes, starting with a letter", service)
	}
	var found struct{ Items []object }
	if err := k.do(ctx, http.MethodGet, "/apis/apps/v1/deployments?labelSelector="+url.QueryEscape(serviceLabel+"="+service), "", nil, &found); err != nil {
		return object{}, false, err
	}
	if len(found.Items) == 0 {
		return object{}, false, nil
	}
	k.home(service, found.Items[0].Metadata.Namespace)
	return found.Items[0], true, nil
}

// home remembers the namespace a service is in, which is where its health
// is asked.
func (k *Kubernetes) home(service, ns string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.homes == nil {
		k.homes = map[string]string{}
	}
	k.homes[service] = ns
}

// Running returns the version the service's Deployment runs and the way
// it runs it, or "" when it has none that is ready.
func (k *Kubernetes) Running(ctx context.Context, service string) (version, revision string, err error) {
	d, found, err := k.deployment(ctx, service)
	if err != nil || !found || !rolledOut(d) {
		return "", "", err
	}
	if d.Metadata.Annotations[shapeLabel] != shape {
		return d.Metadata.Annotations[versionLabel], "", nil // run, but not laid out the way it is now
	}
	return d.Metadata.Annotations[versionLabel], d.Metadata.Annotations[revisionLabel], nil
}

// Up reports whether the service's pods are ready and have stayed up.
func (k *Kubernetes) Up(ctx context.Context, service string) (bool, int, error) {
	d, found, err := k.deployment(ctx, service)
	if err != nil || !found || d.Status.AvailableReplicas < 1 {
		return false, 0, err
	}
	pods, err := k.pods(ctx, d.Metadata.Namespace, serviceLabel+"="+service)
	if err != nil {
		return false, 0, err
	}
	restarts := 0
	for _, pod := range pods {
		for _, c := range pod.Status.ContainerStatuses {
			restarts += c.RestartCount
		}
	}
	return true, restarts, nil
}

func (k *Kubernetes) pods(ctx context.Context, ns, selector string) ([]object, error) {
	var found struct{ Items []object }
	err := k.do(ctx, http.MethodGet, "/api/v1/namespaces/"+ns+"/pods?labelSelector="+url.QueryEscape(selector), "", nil, &found)
	return found.Items, err
}

// Pull does nothing: the cluster's nodes fetch an image when a pod needs it.
func (*Kubernetes) Pull(_ context.Context, image string) error {
	if !hosts.IsImage(image) {
		return fmt.Errorf("%q is not an image pinned by its digest", image)
	}
	return nil
}

// Replace states the service's Deployment and Service and waits until the
// new version is ready. The cluster swaps the pods one for one, so the old
// version answers until the new one does; a service that keeps data is
// stopped first, because two versions must never write the same folder.
func (k *Kubernetes) Replace(ctx context.Context, service, image, revision string, how hosts.Container) error {
	// A cluster's way in is one load balancer on port 80. Answering by name
	// needs an Ingress, not built yet: two services each taking port 80
	// would take it from each other, so the release stops here, saying why.
	if how.Host != "" || how.Internal {
		return fmt.Errorf("%s is asked to answer as %s, and RAS can't route a cluster by name yet: take the domain off this stage's target", service, how.Host)
	}
	ns, err := k.surroundings(ctx, service, how)
	if err != nil {
		return err
	}
	env, err := k.environment(ctx, service, ns, how)
	if err != nil {
		return err
	}
	labels := map[string]string{serviceLabel: service}
	container := map[string]any{"name": "app", "image": image, "env": env, "securityContext": locked, "resources": asked, "lifecycle": drain}
	if len(how.Command) > 0 {
		container["args"] = how.Command
	}
	var ports []map[string]any
	door := 0 // the container's port the way in from outside leads to, if it is one
	for _, published := range how.Publish {
		outer, inner, ok := strings.Cut(published, ":")
		from, errOuter := strconv.Atoi(outer)
		to, errInner := strconv.Atoi(inner)
		if !ok || errOuter != nil || errInner != nil {
			return fmt.Errorf("%s publishes %q, which is not a port mapping like 20000:8080", service, published)
		}
		// The platform's port is where RAS's addresses lead. The container's
		// own port answers under the same names too, because that is what
		// the code of its neighbours already asks, as it can on a machine.
		ports = append(ports, map[string]any{"name": "p" + outer, "port": from, "targetPort": to})
		if to != from {
			ports = append(ports, map[string]any{"name": "c" + inner, "port": to, "targetPort": to})
		}
		container["ports"] = []map[string]any{{"containerPort": to}}
		if how.Public {
			door = to
		}
		// Whether it listens is asked of every container. Whether it is
		// ready is asked on its health page when it has one. A page that
		// depends on something else must never get the container restarted,
		// so staying alive is only ever a matter of listening.
		listens := map[string]any{"tcpSocket": map[string]any{"port": to}}
		healthy := listens
		if how.Probe != "" {
			healthy = map[string]any{"httpGet": map[string]any{"path": how.Probe, "port": to}}
		}
		container["startupProbe"] = withPace(healthy, 2, 90)
		container["readinessProbe"] = withPace(healthy, 5, 2)
		container["livenessProbe"] = withPace(listens, 10, 3)
		labels[portLabel] = outer
	}
	// A service's pod gets no token for the cluster's API and no list of
	// the other services in its namespace: it has no business with either.
	pod := map[string]any{"containers": []any{container}, "automountServiceAccountToken": false, "enableServiceLinks": false}
	strategy := map[string]any{"type": "RollingUpdate", "rollingUpdate": map[string]any{"maxUnavailable": 0, "maxSurge": 1}}
	if how.Data != "" {
		claim := service + "-data"
		if err := k.apply(ctx, "/api/v1/namespaces/"+ns+"/persistentvolumeclaims/"+claim, map[string]any{
			"apiVersion": "v1", "kind": "PersistentVolumeClaim", "metadata": map[string]any{"name": claim, "labels": map[string]string{serviceLabel: service}},
			"spec": map[string]any{"accessModes": []string{"ReadWriteOnce"}, "resources": map[string]any{"requests": map[string]string{"storage": dataSize}}},
		}); err != nil {
			return fmt.Errorf("keep %s's data: %w", service, err)
		}
		container["volumeMounts"] = []map[string]any{{"name": "data", "mountPath": how.Data}}
		pod["volumes"] = []map[string]any{{"name": "data", "persistentVolumeClaim": map[string]string{"claimName": claim}}}
		strategy = map[string]any{"type": "Recreate"}
	}
	if k.registry(ctx, ns) {
		pod["imagePullSecrets"] = []map[string]string{{"name": registryName}}
	}
	if err := k.apply(ctx, "/apis/apps/v1/namespaces/"+ns+"/deployments/"+service, map[string]any{
		"apiVersion": "apps/v1", "kind": "Deployment",
		"metadata": map[string]any{"name": service, "labels": labels, "annotations": map[string]string{versionLabel: image, revisionLabel: revision, shapeLabel: shape}},
		"spec": map[string]any{
			"replicas": 1, "strategy": strategy, "selector": map[string]any{"matchLabels": map[string]string{serviceLabel: service}},
			"template": map[string]any{"metadata": map[string]any{"labels": map[string]string{serviceLabel: service}, "annotations": map[string]string{revisionLabel: revision}}, "spec": pod},
		},
	}); err != nil {
		return err
	}
	// A service another project took over has moved to that project's
	// namespace: the one it was found in before is empty now.
	k.home(service, ns)
	if err := k.known(ctx, service, ns, labels, ports, how.Aliases); err != nil {
		return err
	}
	if err := k.door(ctx, service, ns, door); err != nil {
		return err
	}
	return k.ready(ctx, service, ns, image, revision, how)
}

// surroundings makes sure the service's namespace is there, with the
// secrets its version names, and returns the namespace.
func (k *Kubernetes) surroundings(ctx context.Context, service string, how hosts.Container) (string, error) {
	ns := how.Network
	switch {
	case !clusterName.MatchString(service):
		return "", fmt.Errorf("%q can't be a service's name on a cluster: lower-case letters, digits and dashes, starting with a letter", service)
	case !namespace.MatchString(ns):
		return "", fmt.Errorf("%s belongs to %q, which can't be a namespace's name", service, ns)
	}
	if err := k.apply(ctx, "/api/v1/namespaces/"+ns, map[string]any{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": ns, "labels": map[string]string{"ras.owner": how.Owner}}}); err != nil {
		return "", fmt.Errorf("make the namespace %s: %w", ns, err)
	}
	// Its pods are reached from their own namespace and by RAS's agent,
	// which asks their health. Anything else has to be let in by name.
	from := []map[string]any{{"podSelector": map[string]any{}}}
	if own, err := os.ReadFile(clusterNamespace); err == nil {
		from = append(from, map[string]any{"namespaceSelector": map[string]any{"matchLabels": map[string]string{"kubernetes.io/metadata.name": strings.TrimSpace(string(own))}}})
	}
	if err := k.apply(ctx, "/apis/networking.k8s.io/v1/namespaces/"+ns+"/networkpolicies/"+ownPolicy, map[string]any{
		"apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy", "metadata": map[string]any{"name": ownPolicy},
		"spec": map[string]any{"podSelector": map[string]any{}, "policyTypes": []string{"Ingress"}, "ingress": []map[string]any{{"from": from}}},
	}); err != nil {
		return "", fmt.Errorf("close the namespace %s to what doesn't belong in it: %w", ns, err)
	}
	if len(how.Secrets) == 0 {
		return ns, nil
	}
	k.keeping.Lock()
	defer k.keeping.Unlock()
	path := "/api/v1/namespaces/" + ns + "/secrets/" + secretsName
	var kept object
	err := k.do(ctx, http.MethodGet, path, "", nil, &kept)
	if err != nil && !missing(err) {
		return "", err
	}
	absent := missing(err)
	made := map[string]string{}
	for _, s := range how.Secrets {
		if !envName.MatchString(s.Name) || !secretName.MatchString(s.Key) || strings.ContainsAny(s.Form, "\r\n") {
			return "", fmt.Errorf("%s has a secret named %q for %q, which can't be kept", service, s.Key, s.Name)
		}
		if _, has := kept.Data[s.Key]; has || made[s.Key] != "" {
			continue
		}
		if !s.Generate {
			return "", fmt.Errorf("%s needs the secret %s: put its value in the Secret %s of the namespace %s, under %s", service, s.Key, secretsName, ns, s.Key)
		}
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return "", err
		}
		made[s.Key] = hex.EncodeToString(raw)
	}
	if len(made) == 0 {
		return ns, nil
	}
	// Only what was missing is added: a secret that is there is never
	// replaced, and none is taken away.
	if absent {
		err = k.do(ctx, http.MethodPost, "/api/v1/namespaces/"+ns+"/secrets", "application/json", map[string]any{
			"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": secretsName}, "stringData": made,
		}, nil)
	} else {
		err = k.do(ctx, http.MethodPatch, path, "application/merge-patch+json", map[string]any{"stringData": made}, nil)
	}
	if err != nil {
		return "", fmt.Errorf("keep %s's secrets: %w", service, err)
	}
	return ns, nil
}

// environment is the version's settings and secrets as the cluster takes
// them. The address of another service, which RAS writes as this machine
// and that service's port, becomes that service's name in the cluster. A
// secret that is a part of a larger value is written in by the cluster.
func (k *Kubernetes) environment(ctx context.Context, service, ns string, how hosts.Container) ([]map[string]any, error) {
	var env []map[string]any
	for i, s := range how.Secrets {
		from := map[string]any{"secretKeyRef": map[string]string{"name": secretsName, "key": s.Key}}
		if s.Form == "" {
			env = append(env, map[string]any{"name": s.Name, "valueFrom": from})
			continue
		}
		part := "RAS_SECRET_" + strconv.Itoa(i)
		env = append(env, map[string]any{"name": part, "valueFrom": from},
			map[string]any{"name": s.Name, "value": k.elsewhere(ctx, ns, s.Written("$("+part+")"))})
	}
	for _, name := range slices.Sorted(maps.Keys(how.Env)) {
		if !envName.MatchString(name) {
			return nil, fmt.Errorf("%s has a setting named %q, which can't be an environment variable", service, name)
		}
		// "$(" would be read by the cluster as a reference to another entry.
		env = append(env, map[string]any{"name": name, "value": k.elsewhere(ctx, ns, strings.ReplaceAll(how.Env[name], "$(", "$$("))})
	}
	return env, nil
}

// elsewhere rewrites every address on "this machine" in a value to the
// cluster's name for the service RAS gave that port. A service in another
// namespace is told to let the caller's namespace in: naming a service's
// address is what says one service calls another.
func (k *Kubernetes) elsewhere(ctx context.Context, caller, value string) string {
	return onMachine.ReplaceAllStringFunc(value, func(found string) string {
		port := onMachine.FindStringSubmatch(found)[1]
		var services struct{ Items []object }
		if err := k.do(ctx, http.MethodGet, "/api/v1/services?labelSelector="+url.QueryEscape(portLabel+"="+port), "", nil, &services); err != nil || len(services.Items) == 0 {
			return found // not released here yet: the address stays as RAS wrote it
		}
		at := services.Items[0].Metadata
		if at.Namespace != caller {
			name := fmt.Sprintf("%.63s", "from-"+caller+"-to-"+at.Name)
			// The peer keeps answering its own namespace if this fails, and
			// the caller's health will say that it can't reach it.
			_ = k.apply(ctx, "/apis/networking.k8s.io/v1/namespaces/"+at.Namespace+"/networkpolicies/"+name, map[string]any{
				"apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy", "metadata": map[string]any{"name": name},
				"spec": map[string]any{
					"podSelector": map[string]any{"matchLabels": map[string]string{serviceLabel: at.Name}}, "policyTypes": []string{"Ingress"},
					"ingress": []map[string]any{{"from": []map[string]any{{"namespaceSelector": map[string]any{"matchLabels": map[string]string{"kubernetes.io/metadata.name": caller}}}}}},
				},
			})
		}
		return at.Name + "." + at.Namespace + ".svc:" + port
	})
}

// withPace returns a probe asked every so many seconds, that gives up
// after so many failures in a row.
func withPace(probe map[string]any, seconds, failures int) map[string]any {
	paced := maps.Clone(probe)
	paced["periodSeconds"], paced["failureThreshold"] = seconds, failures
	return paced
}

// registry copies the pull secret a person put beside the agent into ns,
// and reports whether there is one.
func (k *Kubernetes) registry(ctx context.Context, ns string) bool {
	own, err := os.ReadFile(clusterNamespace)
	if err != nil {
		return false
	}
	var secret struct {
		Type string
		Data map[string]string
	}
	if err := k.do(ctx, http.MethodGet, "/api/v1/namespaces/"+strings.TrimSpace(string(own))+"/secrets/"+registryName, "", nil, &secret); err != nil {
		return false
	}
	return k.apply(ctx, "/api/v1/namespaces/"+ns+"/secrets/"+registryName, map[string]any{
		"apiVersion": "v1", "kind": "Secret", "type": secret.Type, "metadata": map[string]any{"name": registryName}, "data": secret.Data,
	}) == nil
}

// known states the names the service is reached by: its own, on the port
// the platform gave it, and any other name its neighbours already use. A
// name it no longer has is taken away.
func (k *Kubernetes) known(ctx context.Context, service, ns string, labels map[string]string, ports []map[string]any, aliases []string) error {
	wanted := map[string]bool{}
	if len(ports) > 0 {
		wanted[service] = true
	}
	for _, alias := range aliases {
		if !clusterName.MatchString(alias) {
			return fmt.Errorf("%s is known as %q, which can't be a name in a cluster", service, alias)
		}
		wanted[alias] = true
	}
	for name := range wanted {
		spec := map[string]any{"selector": map[string]string{serviceLabel: service}}
		if len(ports) > 0 {
			spec["ports"] = ports
		} else {
			spec["clusterIP"] = "None" // a name with no port to ask, for a service that listens on none
		}
		tags := maps.Clone(labels)
		if name != service {
			delete(tags, portLabel) // only its own name is where an address leads
		}
		if err := k.apply(ctx, "/api/v1/namespaces/"+ns+"/services/"+name, map[string]any{"apiVersion": "v1", "kind": "Service", "metadata": map[string]any{"name": name, "labels": tags}, "spec": spec}); err != nil {
			return fmt.Errorf("name %s as %s: %w", service, name, err)
		}
	}
	var have struct{ Items []object }
	if err := k.do(ctx, http.MethodGet, "/api/v1/namespaces/"+ns+"/services?labelSelector="+url.QueryEscape(serviceLabel+"="+service), "", nil, &have); err != nil {
		return err
	}
	for _, old := range have.Items {
		if !wanted[old.Metadata.Name] {
			if err := k.do(ctx, http.MethodDelete, "/api/v1/namespaces/"+ns+"/services/"+old.Metadata.Name, "", nil, nil); err != nil && !missing(err) {
				return err
			}
		}
	}
	return nil
}

// rolledOut reports whether a Deployment runs what was last stated of it:
// every copy is of that statement, and one answers. Until then the version
// it names isn't the one serving.
func rolledOut(d object) bool {
	s := d.Status
	return s.ObservedGeneration >= d.Metadata.Generation && s.UpdatedReplicas >= 1 && s.AvailableReplicas >= 1 && s.Replicas == s.UpdatedReplicas
}

// ready waits until the cluster runs the Deployment as it was last stated,
// and says why when a pod of that version can't start. Pods of the version
// before, still on their way out, say nothing about this one.
func (k *Kubernetes) ready(ctx context.Context, service, ns, image, revision string, how hosts.Container) error {
	deadline := time.Now().Add(rolloutLimit)
	for {
		var d object
		if err := k.do(ctx, http.MethodGet, "/apis/apps/v1/namespaces/"+ns+"/deployments/"+service, "", nil, &d); err != nil {
			return err
		}
		if rolledOut(d) {
			return nil
		}
		pods, err := k.pods(ctx, ns, serviceLabel+"="+service)
		if err != nil {
			return err
		}
		for _, pod := range pods {
			if pod.Metadata.DeletionTimestamp != "" || pod.Metadata.Annotations[revisionLabel] != revision || len(pod.Spec.Containers) == 0 || pod.Spec.Containers[0].Image != image {
				continue
			}
			for _, c := range pod.Status.ContainerStatuses {
				w := c.State.Waiting
				switch {
				case w == nil:
				case w.Reason == "CrashLoopBackOff":
					// The cluster only says it keeps restarting; the program
					// said why, in the run that ended.
					if said := cause(hidden(k.printed(ctx, ns, pod.Metadata.Name, true), k.values(ctx, ns, how))); said != "" {
						return fmt.Errorf("its pod can't start: it keeps crashing. It last printed: %s", said)
					}
					return fmt.Errorf("its pod can't start: %s: %s", w.Reason, strings.TrimSpace(w.Message))
				case slices.Contains([]string{"ImagePullBackOff", "ErrImagePull", "InvalidImageName", "CreateContainerConfigError", "CreateContainerError"}, w.Reason):
					return fmt.Errorf("its pod can't start: %s: %s", w.Reason, strings.TrimSpace(w.Message))
				}
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("its pod wasn't ready within %s", rolloutLimit)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// printed returns the end of what a pod's container printed: in the run
// that ended before its last restart, or in the one going now. It is ""
// when that can't be read.
func (k *Kubernetes) printed(ctx context.Context, ns, pod string, ended bool) string {
	var log string
	path := "/api/v1/namespaces/" + ns + "/pods/" + pod + "/log?tailLines=50"
	if ended {
		path += "&previous=true"
	}
	if err := k.do(ctx, http.MethodGet, path, "", nil, &log); err != nil {
		return ""
	}
	return log
}

// The cluster can say what a pod printed: the agent reports why one
// didn't come up in its own words.
var _ Teller = (*Kubernetes)(nil)

// values returns the secrets how names that the namespace keeps, by key.
// One that can't be read is left out.
func (k *Kubernetes) values(ctx context.Context, ns string, how hosts.Container) map[string]string {
	values := map[string]string{}
	if len(how.Secrets) == 0 {
		return values
	}
	var kept object
	if err := k.do(ctx, http.MethodGet, "/api/v1/namespaces/"+ns+"/secrets/"+secretsName, "", nil, &kept); err != nil {
		return values
	}
	for _, s := range how.Secrets {
		if raw, err := base64.StdEncoding.DecodeString(kept.Data[s.Key]); err == nil && len(raw) > 0 {
			values[s.Key] = string(raw)
		}
	}
	return values
}

// Said returns the end of what the service's newest pod printed, in the
// run before its last restart when it has restarted, with its secrets'
// values hidden.
func (k *Kubernetes) Said(ctx context.Context, service string, how hosts.Container) (string, error) {
	k.mu.Lock()
	ns := k.homes[service]
	k.mu.Unlock()
	if ns == "" {
		return "", fmt.Errorf("%s has not been put on this cluster", service)
	}
	pods, err := k.pods(ctx, ns, serviceLabel+"="+service)
	if err != nil || len(pods) == 0 {
		return "", err
	}
	newest := slices.MaxFunc(pods, func(a, b object) int {
		return strings.Compare(a.Metadata.CreationTimestamp, b.Metadata.CreationTimestamp)
	})
	restarted := false
	for _, c := range newest.Status.ContainerStatuses {
		restarted = restarted || c.RestartCount > 0
	}
	return hidden(k.printed(ctx, ns, newest.Metadata.Name, restarted), k.values(ctx, ns, how)), nil
}

// Finish runs the service's job from image to its end as a Job in the
// service's namespace, with the service's settings and secrets and no
// name to be reached by, and fails with what it last printed when it does.
// The Job is kept for an hour after it ends, so an agent that starts again
// reads how it ended.
func (k *Kubernetes) Finish(ctx context.Context, id, service, job, image string, how hosts.Container, again bool) error {
	if !hosts.IsImage(image) {
		return fmt.Errorf("%q is not an image pinned by its digest", image)
	}
	// The Job is named after the run RAS ordered, so the same run ordered
	// again, after the agent started again, finds it instead of starting a
	// second copy beside it.
	run := sha256.Sum256([]byte(id))
	name := fmt.Sprintf("%.24s-%.24s-%s", service, job, hex.EncodeToString(run[:4]))
	ns := how.Network
	path := "/apis/batch/v1/namespaces/" + ns + "/jobs/" + name
	if again {
		// Only looked for: setting up its namespace again could fail, and
		// report as failed a run that may be going well.
		if !namespace.MatchString(ns) {
			return fmt.Errorf("%s belongs to %q, which can't be a namespace's name", service, ns)
		}
		var j object
		switch err := k.do(ctx, http.MethodGet, path, "", nil, &j); {
		case missing(err):
			return fmt.Errorf("the agent started again while the %s job ran, and its Job is gone, so how it ended can't be told: it may have run, in part or whole", job)
		case err != nil:
			return err
		}
	} else if err := k.start(ctx, service, image, ns, path, name, how); err != nil {
		return err
	}
	deadline := time.Now().Add(jobLimit)
	for {
		var j object
		if err := k.do(ctx, http.MethodGet, path, "", nil, &j); err != nil {
			return err
		}
		switch {
		case j.Status.Succeeded > 0:
			return nil
		case j.Status.Failed > 0:
			return errors.New(hidden(k.said(ctx, ns, name), k.values(ctx, ns, how)))
		case time.Now().After(deadline):
			return fmt.Errorf("the %s job didn't end within %s", job, jobLimit)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// start states the Job of one run of a service's job, in the service's
// namespace with its settings and secrets.
func (k *Kubernetes) start(ctx context.Context, service, image, ns, path, name string, how hosts.Container) error {
	if _, err := k.surroundings(ctx, service, how); err != nil {
		return err
	}
	env, err := k.environment(ctx, service, ns, how)
	if err != nil {
		return err
	}
	pod := map[string]any{"restartPolicy": "Never", "automountServiceAccountToken": false, "enableServiceLinks": false,
		"initContainers": []any{map[string]any{"name": "settle", "image": settleImage, "command": []string{"sleep", settleSeconds}, "securityContext": locked, "resources": asked}},
		"containers":     []any{map[string]any{"name": "job", "image": image, "env": env, "securityContext": locked, "resources": asked}}}
	// A job that is the service's own image, run another way, says how.
	if len(how.Command) > 0 {
		pod["containers"].([]any)[0].(map[string]any)["args"] = how.Command
	}
	if k.registry(ctx, ns) {
		pod["imagePullSecrets"] = []map[string]string{{"name": registryName}}
	}
	return k.apply(ctx, path, map[string]any{
		"apiVersion": "batch/v1", "kind": "Job", "metadata": map[string]any{"name": name, "labels": map[string]string{"ras.job": service}},
		"spec": map[string]any{"backoffLimit": 0, "activeDeadlineSeconds": int(jobLimit.Seconds()), "ttlSecondsAfterFinished": 3600, "template": map[string]any{"spec": pod}},
	})
}

// said returns the end of what a failed job's pod printed.
func (k *Kubernetes) said(ctx context.Context, ns, job string) string {
	pods, err := k.pods(ctx, ns, "job-name="+job)
	if err != nil || len(pods) == 0 {
		return "the job failed, and what it printed can't be read"
	}
	var log string
	if err := k.do(ctx, http.MethodGet, "/api/v1/namespaces/"+ns+"/pods/"+pods[0].Metadata.Name+"/log?tailLines=20", "", nil, &log); err != nil || strings.TrimSpace(log) == "" {
		return "the job failed and printed nothing"
	}
	return log
}

// Remove takes away the service's Deployment and the names it is reached
// by. Its data and its secrets stay.
func (k *Kubernetes) Remove(ctx context.Context, service string) error {
	d, found, err := k.deployment(ctx, service)
	if err != nil || !found {
		return err
	}
	ns := d.Metadata.Namespace
	if err := k.do(ctx, http.MethodDelete, "/apis/apps/v1/namespaces/"+ns+"/deployments/"+service, "", nil, nil); err != nil && !missing(err) {
		return err
	}
	if err := k.door(ctx, service, ns, 0); err != nil {
		return err
	}
	return k.known(ctx, service, ns, nil, nil, nil)
}

// door makes the service its stage's way in from outside, leading to the
// container's port, or closes it when port is 0. The way in is a load
// balancer on port 80, as a cloud's cluster gives one and k3s does on the
// node itself, and a policy that lets anyone reach that port of the
// service's pods, and only that one: the rest of the namespace stays
// closed.
//
// The agent may change a policy, but not read or delete one, so the load
// balancer is what marks a way in: it is made first and taken away last,
// and a door cut short either way is finished by the next call. Closed,
// the policy lets nothing in, which leaves the namespace's own policy as
// all there is.
func (k *Kubernetes) door(ctx context.Context, service, ns string, port int) error {
	name := service + doorSuffix
	balancer := "/api/v1/namespaces/" + ns + "/services/" + name
	policy := func(let []map[string]any) error {
		return k.apply(ctx, "/apis/networking.k8s.io/v1/namespaces/"+ns+"/networkpolicies/"+name, map[string]any{
			"apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy", "metadata": map[string]any{"name": name},
			"spec": map[string]any{"podSelector": map[string]any{"matchLabels": map[string]string{serviceLabel: service}}, "policyTypes": []string{"Ingress"}, "ingress": let},
		})
	}
	if port == 0 {
		var found struct{ Items []object }
		if err := k.do(ctx, http.MethodGet, "/api/v1/namespaces/"+ns+"/services?fieldSelector="+url.QueryEscape("metadata.name="+name), "", nil, &found); err != nil {
			return fmt.Errorf("close %s's way in: %w", service, err)
		}
		if len(found.Items) == 0 {
			return nil // it isn't the way in
		}
		if err := policy([]map[string]any{}); err != nil {
			return fmt.Errorf("close %s's way in: %w", service, err)
		}
		if err := k.do(ctx, http.MethodDelete, balancer, "", nil, nil); err != nil && !missing(err) {
			return fmt.Errorf("close %s's way in: %w", service, err)
		}
		return nil
	}
	if err := k.apply(ctx, balancer, map[string]any{
		"apiVersion": "v1", "kind": "Service", "metadata": map[string]any{"name": name},
		"spec": map[string]any{"type": "LoadBalancer", "selector": map[string]string{serviceLabel: service}, "ports": []map[string]any{{"name": "http", "port": 80, "targetPort": port}}},
	}); err != nil {
		return fmt.Errorf("open %s's way in: %w", service, err)
	}
	if err := policy([]map[string]any{{"ports": []map[string]any{{"port": port}}}}); err != nil {
		return fmt.Errorf("open %s's way in: %w", service, err)
	}
	return nil
}

// Reach returns where a service is asked from inside the cluster, given
// the address RAS wrote for a machine: its own name in place of the
// machine's own address.
func (k *Kubernetes) Reach(ctx context.Context, service, address string) string {
	k.mu.Lock()
	ns := k.homes[service]
	k.mu.Unlock()
	if ns == "" {
		if d, found, err := k.deployment(ctx, service); err == nil && found {
			ns = d.Metadata.Namespace
		}
	}
	if ns == "" {
		return address
	}
	return strings.Replace(address, "127.0.0.1:", service+"."+ns+".svc:", 1)
}

// Token returns the token this agent is known to RAS by, kept in a Secret
// beside it, or "" when it has not joined yet.
func (k *Kubernetes) Token(ctx context.Context) (string, error) {
	own, err := os.ReadFile(clusterNamespace)
	if err != nil {
		return "", fmt.Errorf("this is not a pod of a cluster: %w", err)
	}
	var kept object
	if err := k.do(ctx, http.MethodGet, "/api/v1/namespaces/"+strings.TrimSpace(string(own))+"/secrets/"+tokenName, "", nil, &kept); err != nil {
		if missing(err) {
			return "", nil
		}
		return "", err
	}
	token, err := base64.StdEncoding.DecodeString(kept.Data["token"])
	return string(token), err
}

// Keep stores the token this agent joined RAS with, so that the pod that
// replaces this one is the same machine to RAS.
func (k *Kubernetes) Keep(ctx context.Context, token string) error {
	own, err := os.ReadFile(clusterNamespace)
	if err != nil {
		return err
	}
	return k.apply(ctx, "/api/v1/namespaces/"+strings.TrimSpace(string(own))+"/secrets/"+tokenName, map[string]any{
		"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": tokenName}, "stringData": map[string]string{"token": token},
	})
}
