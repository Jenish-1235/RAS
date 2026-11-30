package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Jenish-1235/ras/drivers/hosts"
)

// cluster is a pretend Kubernetes API: it keeps what was stated and
// answers the few questions the agent asks.
type cluster struct {
	mu      sync.Mutex
	stated  map[string]map[string]any // by "METHOD path"
	deleted []string
	jobEnds string // "succeeded" or "failed"
	crashes string // the image of shop that crashes as it starts, if one does
}

func (c *cluster) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	path, query := r.URL.Path, r.URL.Query().Get("labelSelector")
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch {
	case r.Method == http.MethodDelete:
		c.deleted = append(c.deleted, path)
		answer(map[string]any{})
	case r.Method != http.MethodGet:
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		c.stated[r.Method+" "+path] = body
		answer(map[string]any{})
	case strings.Contains(path, "/networkpolicies/"):
		// As the agent's role says: it may change a policy, not read one.
		http.Error(w, `{"message":"forbidden"}`, http.StatusForbidden)
	case strings.HasSuffix(path, "/services") && r.URL.Query().Get("fieldSelector") != "":
		name := strings.TrimPrefix(r.URL.Query().Get("fieldSelector"), "metadata.name=")
		at := strings.TrimSuffix(path, "/services") + "/services/" + name
		items := []any{}
		if c.stated["PATCH "+at] != nil && !slices.Contains(c.deleted, at) {
			items = append(items, map[string]any{"metadata": map[string]any{"name": name}})
		}
		answer(map[string]any{"items": items})
	case strings.HasSuffix(path, "/secrets/ras-secrets") && c.crashes != "":
		answer(map[string]any{"data": map[string]string{"db-password": base64.StdEncoding.EncodeToString([]byte("hunter2-very-secret"))}})
	case strings.HasSuffix(path, "/secrets/ras-secrets"), strings.HasSuffix(path, "/secrets/ras-agent"):
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
	case path == "/api/v1/services" && query == "ras.port=20013":
		answer(map[string]any{"items": []any{map[string]any{"metadata": map[string]any{"name": "shop-db", "namespace": "ras-7"}}}})
	case strings.HasSuffix(path, "/services") && query == "ras.service=shop":
		answer(map[string]any{"items": []any{map[string]any{"metadata": map[string]any{"name": "shop"}}, map[string]any{"metadata": map[string]any{"name": "old-name"}}}})
	case strings.HasPrefix(path, "/apis/apps/v1/") && strings.Contains(path+query, "shop"):
		stated := c.stated["PATCH /apis/apps/v1/namespaces/ras-7/deployments/shop"]
		d := map[string]any{"metadata": map[string]any{"name": "shop", "namespace": "ras-7", "generation": 1, "annotations": map[string]any{}}, "status": map[string]any{"observedGeneration": 1, "replicas": 1, "updatedReplicas": 1, "availableReplicas": 1}}
		if c.crashes != "" {
			d["status"].(map[string]any)["availableReplicas"] = 0
		}
		if stated != nil {
			d["metadata"].(map[string]any)["annotations"] = stated["metadata"].(map[string]any)["annotations"]
		}
		if strings.HasSuffix(path, "/deployments") {
			answer(map[string]any{"items": []any{d}})
		} else {
			answer(d)
		}
	case strings.Contains(path, "/jobs/"):
		answer(map[string]any{"status": map[string]any{c.jobEnds: 1}})
	case strings.HasSuffix(path, "/pods") && strings.HasPrefix(query, "job-name="):
		answer(map[string]any{"items": []any{map[string]any{"metadata": map[string]any{"name": "shop-migrate-pod"}}}})
	case strings.HasSuffix(path, "/pods") && query == "ras.service=shop" && c.crashes != "":
		answer(map[string]any{"items": []any{map[string]any{
			"metadata": map[string]any{"name": "shop-7d9f", "creationTimestamp": "2026-11-13T05:00:00Z", "annotations": map[string]any{"ras.revision": "rev1"}},
			"spec":     map[string]any{"containers": []any{map[string]any{"image": c.crashes}}},
			"status": map[string]any{"containerStatuses": []any{map[string]any{"restartCount": 3, "state": map[string]any{"waiting": map[string]any{
				"reason": "CrashLoopBackOff", "message": "back-off 40s restarting failed container=app pod=shop-7d9f",
			}}}}},
		}}})
	case strings.HasSuffix(path, "/log") && r.URL.Query().Get("previous") == "true":
		_, _ = io.WriteString(w, "panic: dial postgres://shop:hunter2-very-secret@db/shop: connection refused\n\ngoroutine 1 [running]:\nmain.connect(...)\n")
	case strings.HasSuffix(path, "/log"):
		_, _ = io.WriteString(w, "applying 0007_orders\nmigrate: column \"total\" already exists\n")
	default:
		answer(map[string]any{"items": []any{}})
	}
}

// reference is how a setting's value looks when it names another entry of
// the environment, the way a cluster reads it.
const reference = "$" + "(echo 5)"

func TestOnAClusterAServiceIsADeploymentAndAServiceInItsOwnersNamespace(t *testing.T) {
	fake := &cluster{stated: map[string]map[string]any{}}
	api := httptest.NewServer(fake)
	defer api.Close()
	// It was found in another project's namespace before this one took it over.
	k := &Kubernetes{API: api.URL, homes: map[string]string{"shop": "ras-3"}}
	ctx := context.Background()
	how := hosts.Container{
		Network: "ras-7", Owner: "7", Publish: []string{"20001:8080"}, Aliases: []string{"web"}, Probe: "/healthz",
		Env:     map[string]string{"DB_ADDR": "ras-host:20013", "PRICE": reference},
		Secrets: []hosts.Secret{{Name: "DATABASE_URL", Key: "db-password", Generate: true, Form: "postgres://shop:{secret}@db/shop"}},
	}
	if err := k.Replace(ctx, "shop", "registry.example.com/shop@sha256:"+strings.Repeat("a", 64), "rev1", how); err != nil {
		t.Fatal(err)
	}
	if at := k.Reach(ctx, "shop", "http://127.0.0.1:20001/healthz"); at != "http://shop.ras-7.svc:20001/healthz" {
		t.Fatalf("its health is asked at %q, want its name in the namespace it was just put in", at)
	}

	if fake.stated["PATCH /api/v1/namespaces/ras-7"] == nil {
		t.Fatal("the owner's namespace was never stated")
	}
	made, _ := fake.stated["POST /api/v1/namespaces/ras-7/secrets"]["stringData"].(map[string]any)
	if password, _ := made["db-password"].(string); len(password) != 64 {
		t.Fatalf("the cluster was given %v to keep, want a secret made of 32 random bytes", made)
	}
	stated, _ := json.Marshal(fake.stated["PATCH /apis/apps/v1/namespaces/ras-7/deployments/shop"])
	for _, want := range []string{
		`"ras.version":"registry.example.com/shop@sha256:`, `"ras.revision":"rev1"`,
		// The address RAS wrote for a machine is the peer's name in the cluster.
		`{"name":"DB_ADDR","value":"shop-db.ras-7.svc:20013"}`,
		// The secret is written into its value by the cluster, from the Secret.
		`{"name":"RAS_SECRET_0","valueFrom":{"secretKeyRef":{"key":"db-password","name":"ras-secrets"}}}`,
		`{"name":"DATABASE_URL","value":"postgres://shop:$` + `(RAS_SECRET_0)@db/shop"}`,
		// What a service wrote is never read as a reference.
		`{"name":"PRICE","value":"$` + reference + `"}`,
		`"maxUnavailable":0`, `"containerPort":8080`,
		// Ready is asked on its health page; alive is only ever whether it listens.
		`"readinessProbe":{"failureThreshold":2,"httpGet":{"path":"/healthz","port":8080}`, `"livenessProbe":{"failureThreshold":3,"periodSeconds":10,"tcpSocket":{"port":8080}}`,
		// It can gain no privilege, and holds no token for the cluster.
		`"allowPrivilegeEscalation":false`, `"seccompProfile":{"type":"RuntimeDefault"}`, `"automountServiceAccountToken":false`, `"requests":{"cpu":"25m","memory":"64Mi"}`,
		// A pod being stopped answers a little longer, while the cluster stops sending it traffic.
		`"lifecycle":{"preStop":{"sleep":{"seconds":5}}}`,
	} {
		if !strings.Contains(string(stated), want) {
			t.Errorf("the Deployment was stated as\n%s\nwant it to hold %s", stated, want)
		}
	}
	// Its namespace is closed to what doesn't belong in it.
	own, _ := json.Marshal(fake.stated["PATCH /apis/networking.k8s.io/v1/namespaces/ras-7/networkpolicies/ras-own"])
	if !strings.Contains(string(own), `"ingress":[{"from":[{"podSelector":{}}]}]`) {
		t.Errorf("the namespace's policy was stated as %s, want only its own pods let in", own)
	}
	service, _ := json.Marshal(fake.stated["PATCH /api/v1/namespaces/ras-7/services/shop"])
	if !strings.Contains(string(service), `"port":20001`) || !strings.Contains(string(service), `"targetPort":8080`) || !strings.Contains(string(service), `"ras.port":"20001"`) {
		t.Errorf("the Service was stated as %s, want the platform's port leading to the container's", service)
	}
	// The name its neighbours use answers on the port their code asks.
	if alias, _ := json.Marshal(fake.stated["PATCH /api/v1/namespaces/ras-7/services/web"]); !strings.Contains(string(alias), `{"name":"c8080","port":8080,"targetPort":8080}`) {
		t.Errorf("the name its neighbours use was stated as %s, want the container's own port under it", alias)
	}
	// A service that isn't the way in from outside, and never was, is left
	// without one: nothing is made for it and nothing taken away.
	if fake.stated["PATCH /api/v1/namespaces/ras-7/services/web"] == nil || len(fake.deleted) != 1 || !strings.HasSuffix(fake.deleted[0], "/services/old-name") {
		t.Errorf("stated %d objects and took away %v, want the name its neighbours use added and the one it lost removed", len(fake.stated), fake.deleted)
	}
	if fake.stated["PATCH /apis/networking.k8s.io/v1/namespaces/ras-7/networkpolicies/shop-public"] != nil {
		t.Errorf("made a way-in policy for a service that isn't the way in")
	}

	version, revision, err := k.Running(ctx, "shop")
	if err != nil || !strings.HasPrefix(version, "registry.example.com/shop@sha256:") || revision != "rev1" {
		t.Fatalf("running %q in the way %q, %v; want what was stated", version, revision, err)
	}
	if at := k.Reach(ctx, "shop", "http://127.0.0.1:20001/healthz"); at != "http://shop.ras-7.svc:20001/healthz" {
		t.Fatalf("its health is asked at %q, want its name in the cluster", at)
	}
}

func TestOnAClusterTheWayInFromOutsideIsALoadBalancerOnPort80(t *testing.T) {
	fake := &cluster{stated: map[string]map[string]any{}}
	api := httptest.NewServer(fake)
	defer api.Close()
	k := &Kubernetes{API: api.URL}
	how := hosts.Container{Network: "ras-7", Owner: "7", Publish: []string{"20001:8080"}, Public: true}
	if err := k.Replace(context.Background(), "shop", "registry.example.com/shop@sha256:"+strings.Repeat("a", 64), "rev1", how); err != nil {
		t.Fatal(err)
	}
	balancer, _ := json.Marshal(fake.stated["PATCH /api/v1/namespaces/ras-7/services/shop-public"])
	if !strings.Contains(string(balancer), `"type":"LoadBalancer"`) || !strings.Contains(string(balancer), `{"name":"http","port":80,"targetPort":8080}`) {
		t.Errorf("the way in was stated as %s, want a load balancer on port 80 leading to the container's port", balancer)
	}
	// Anyone may reach that port of its pods, and nothing else of the namespace.
	open, _ := json.Marshal(fake.stated["PATCH /apis/networking.k8s.io/v1/namespaces/ras-7/networkpolicies/shop-public"])
	if !strings.Contains(string(open), `"ingress":[{"ports":[{"port":8080}]}]`) || !strings.Contains(string(open), `"podSelector":{"matchLabels":{"ras.service":"shop"}}`) {
		t.Errorf("the policy was stated as %s, want the service's own port opened to anyone, on its pods only", open)
	}
	if len(fake.deleted) != 1 || !strings.HasSuffix(fake.deleted[0], "/services/old-name") {
		t.Errorf("took away %v, want the way in kept", fake.deleted)
	}

	// It is closed with the service: the load balancer goes, and the policy
	// lets nothing in. The agent may change a policy, not delete one.
	fake.deleted = nil
	if err := k.Remove(context.Background(), "shop"); err != nil {
		t.Fatal(err)
	}
	closed, _ := json.Marshal(fake.stated["PATCH /apis/networking.k8s.io/v1/namespaces/ras-7/networkpolicies/shop-public"])
	if !slices.ContainsFunc(fake.deleted, func(p string) bool { return strings.HasSuffix(p, "/services/shop-public") }) || !strings.Contains(string(closed), `"ingress":[]`) || slices.ContainsFunc(fake.deleted, func(p string) bool { return strings.Contains(p, "/networkpolicies/") }) {
		t.Errorf("removing the service took away %v and left the policy %s, want the load balancer gone and the policy letting nothing in", fake.deleted, closed)
	}
}

func TestOnAClusterAPodThatKeepsCrashingSaysWhatItLastPrinted(t *testing.T) {
	image := "registry.example.com/shop@sha256:" + strings.Repeat("b", 64)
	api := httptest.NewServer(&cluster{stated: map[string]map[string]any{}, crashes: image})
	defer api.Close()
	k := &Kubernetes{API: api.URL}
	// What it printed is reported, and the password it was given is not.
	how := hosts.Container{Network: "ras-7", Owner: "7", Publish: []string{"20001:8080"}, Secrets: []hosts.Secret{{Name: "DATABASE_URL", Key: "db-password", Form: "postgres://shop:{secret}@db/shop"}}}
	err := k.Replace(context.Background(), "shop", image, "rev1", how)
	want := "panic: dial postgres://shop:[secret db-password]@db/shop: connection refused"
	if err == nil || err.Error() != "its pod can't start: it keeps crashing. It last printed: "+want {
		t.Fatalf("err = %v, want why the program crashed, from the run that ended, with its secret hidden", err)
	}
	if said, err := k.Said(context.Background(), "shop", how); err != nil || cause(said) != want || strings.Contains(said, "hunter2") {
		t.Fatalf("it said %q, %v; want what its crashed run printed, with its secret hidden", said, err)
	}
}

func TestOnAClusterAJobThatFailsSaysWhatItPrintedAndAMissingSecretIsNeverMade(t *testing.T) {
	fake := &cluster{stated: map[string]map[string]any{}, jobEnds: "failed"}
	api := httptest.NewServer(fake)
	defer api.Close()
	k := &Kubernetes{API: api.URL}
	image := "registry.example.com/shop/migrate@sha256:" + strings.Repeat("b", 64)

	err := k.Finish(context.Background(), "r-0001/staging/0", "shop", "migrate", image, hosts.Container{Network: "ras-7", Owner: "7"}, false)
	if err == nil || !strings.Contains(err.Error(), `column "total" already exists`) {
		t.Fatalf("got %v, want the job's own last words", err)
	}
	fake.jobEnds = "succeeded"
	if err := k.Finish(context.Background(), "r-0002/staging/0", "shop", "migrate", image, hosts.Container{Network: "ras-7", Owner: "7"}, false); err != nil {
		t.Fatalf("a job that ended well was reported as %v", err)
	}

	needs := hosts.Container{Network: "ras-7", Owner: "7", Secrets: []hosts.Secret{{Name: "PAYMENT_KEY", Key: "payment-key"}}}
	err = k.Replace(context.Background(), "shop", image, "rev1", needs)
	if err == nil || !strings.Contains(err.Error(), "put its value in the Secret ras-secrets of the namespace ras-7, under payment-key") {
		t.Fatalf("got %v, want the version refused and told where the secret goes", err)
	}
	if fake.stated["POST /api/v1/namespaces/ras-7/secrets"] != nil {
		t.Fatal("a secret that only a person may provide was made")
	}
	if err := k.Replace(context.Background(), "9lives", image, "rev1", hosts.Container{Network: "ras-7"}); err == nil {
		t.Fatal("a name a cluster can't use was accepted")
	}
}

// rolling is a pretend Kubernetes API for one Deployment that is part way
// through its rollout: the version before still has a pod, in a crash loop,
// and the new one comes up on the second look.
type rolling struct {
	mu     sync.Mutex
	looked int
	jobs   []string
}

func (c *rolling) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	status := map[string]any{"observedGeneration": 2, "replicas": 2, "updatedReplicas": 1, "availableReplicas": 1}
	switch {
	case r.Method != http.MethodGet:
		if strings.Contains(r.URL.Path, "/jobs/") {
			c.jobs = append(c.jobs, r.URL.Path)
		}
		answer(map[string]any{})
	case strings.HasSuffix(r.URL.Path, "/deployments/shop"), strings.HasSuffix(r.URL.Path, "/deployments"):
		if c.looked++; c.looked > 1 {
			status = map[string]any{"observedGeneration": 2, "replicas": 1, "updatedReplicas": 1, "availableReplicas": 1}
		}
		d := map[string]any{"metadata": map[string]any{"name": "shop", "namespace": "ras-7", "generation": 2, "annotations": map[string]string{"ras.version": "new", "ras.revision": "r2", "ras.shape": "2"}}, "status": status}
		if strings.HasSuffix(r.URL.Path, "/deployments") {
			answer(map[string]any{"items": []any{d}})
		} else {
			answer(d)
		}
	case strings.HasSuffix(r.URL.Path, "/pods"):
		old := map[string]any{"metadata": map[string]any{"name": "shop-old", "annotations": map[string]string{"ras.revision": "r1"}},
			"spec":   map[string]any{"containers": []any{map[string]any{"image": "old"}}},
			"status": map[string]any{"containerStatuses": []any{map[string]any{"state": map[string]any{"waiting": map[string]any{"reason": "CrashLoopBackOff", "message": "the old version"}}}}}}
		answer(map[string]any{"items": []any{old}})
	case strings.Contains(r.URL.Path, "/jobs/"):
		answer(map[string]any{"status": map[string]any{"succeeded": 1}})
	default:
		answer(map[string]any{"items": []any{}})
	}
}

func TestOnAClusterOnlyTheNewVersionsPodsSayWhetherItIsReady(t *testing.T) {
	api := httptest.NewServer(&rolling{})
	defer api.Close()
	k := &Kubernetes{API: api.URL}
	// The version before crash-loops on its way out; that is not this one failing.
	if err := k.ready(context.Background(), "shop", "ras-7", "new", "r2", hosts.Container{}); err != nil {
		t.Fatalf("got %v, want the new version ready once its rollout ends", err)
	}
}

func TestOnAClusterAVersionRunsOnlyOnceItsRolloutHasEnded(t *testing.T) {
	api := httptest.NewServer(&rolling{})
	defer api.Close()
	k := &Kubernetes{API: api.URL}
	if version, _, err := k.Running(context.Background(), "shop"); err != nil || version != "" {
		t.Fatalf("part way through its rollout it runs %q, %v; want nothing yet", version, err)
	}
	if version, _, err := k.Running(context.Background(), "shop"); err != nil || version != "new" {
		t.Fatalf("once rolled out it runs %q, %v; want the version stated", version, err)
	}
}

func TestOnAClusterTheSameRunOfAJobIsOneJob(t *testing.T) {
	fake := &rolling{}
	api := httptest.NewServer(fake)
	defer api.Close()
	k := &Kubernetes{API: api.URL}
	image := "registry.example.com/shop/migrate@sha256:" + strings.Repeat("c", 64)
	for _, id := range []string{"r-0001/staging/0", "r-0001/staging/0", "r-0002/staging/0"} {
		if err := k.Finish(context.Background(), id, "shop", "migrate", image, hosts.Container{Network: "ras-7", Owner: "7"}, false); err != nil {
			t.Fatal(err)
		}
	}
	if len(fake.jobs) != 3 || fake.jobs[0] != fake.jobs[1] || fake.jobs[1] == fake.jobs[2] {
		t.Fatalf("stated %v, want the same run under one name and another run under another", fake.jobs)
	}
}

func TestOnAClusterARunOrderedBeforeThatIsGoneIsNeverStartedAgain(t *testing.T) {
	var stated []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/jobs/") && r.Method == http.MethodGet:
			http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		case r.Method != http.MethodGet:
			stated = append(stated, r.URL.Path) // its namespace and policy too: only looking changes nothing
		default:
			_, _ = io.WriteString(w, `{"items":[]}`)
		}
	}))
	defer api.Close()
	k := &Kubernetes{API: api.URL}
	image := "registry.example.com/shop/migrate@sha256:" + strings.Repeat("c", 64)
	err := k.Finish(context.Background(), "r-0001/staging/0", "shop", "migrate", image, hosts.Container{Network: "ras-7", Owner: "7"}, true)
	if err == nil || !strings.Contains(err.Error(), "it may have run") || len(stated) != 0 {
		t.Fatalf("err = %v after stating %v, want the Job only looked for and said to have maybe run", err, stated)
	}
}

func TestTheClusterAgentMayNotListSecrets(t *testing.T) {
	manifest := string(hosts.ClusterManifest("https://ras.example.com"))
	rules := manifest[strings.Index(manifest, "rules:"):strings.Index(manifest, "kind: ClusterRoleBinding")]
	for _, rule := range strings.Split(rules, "- apiGroups") {
		if strings.Contains(rule, "[secrets]") && strings.Contains(rule, "list") {
			t.Fatalf("the agent may list every Secret in the cluster:\n%s", rule)
		}
	}
}

func TestOnAClusterAJobOfTheServicesOwnImageRunsWithItsCommand(t *testing.T) {
	fake := &cluster{stated: map[string]map[string]any{}, jobEnds: "succeeded"}
	api := httptest.NewServer(fake)
	defer api.Close()
	k := &Kubernetes{API: api.URL}
	image := "registry.example.com/shop@sha256:" + strings.Repeat("e", 64)
	if err := k.Finish(context.Background(), "r-0003/cluster/0", "shop", "migrate", image, hosts.Container{Network: "ras-7", Owner: "7", Command: []string{"shop", "migrate"}}, false); err != nil {
		t.Fatal(err)
	}
	for request, body := range fake.stated {
		if strings.Contains(request, "/jobs/") {
			if stated, _ := json.Marshal(body); !strings.Contains(string(stated), `"args":["shop","migrate"]`) {
				t.Fatalf("the Job was stated as %s, want its container started with the job's command", stated)
			}
			return
		}
	}
	t.Fatal("no Job was stated")
}

func TestAClusterRefusesToAnswerByNameRatherThanFightOverPort80(t *testing.T) {
	k := &Kubernetes{API: "http://127.0.0.1:1"} // never asked: the refusal comes first
	how := hosts.Container{Network: "ras-7", Owner: "7", Publish: []string{"20001:8080"}, Public: true, Host: "shop.cluster.example.com"}
	err := k.Replace(context.Background(), "shop", "registry.example.com/shop@sha256:"+strings.Repeat("a", 64), "", how)
	if err == nil || !strings.Contains(err.Error(), "can't route a cluster by name yet: take the domain off this stage's target") {
		t.Fatalf("got %v, want the release stopped, saying why", err)
	}
}
