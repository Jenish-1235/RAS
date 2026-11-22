package plan

import (
	"cmp"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Jenish-1235/ras/internal/manifest"
)

// kubeSet is one folder of Kubernetes manifests as RAS read it: the
// workloads it runs and the Services that send them traffic.
type kubeSet struct {
	dir       string
	from      string // what a draft calls the set: its kustomization, or its folder
	workloads []workload
	services  []kubeService
}

// workload is a Deployment, a StatefulSet or a DaemonSet.
type workload struct {
	file   string
	name   string
	labels map[string]string
	pod    podSpec
	claims []string // the volumes a StatefulSet claims for each of its pods, which outlive them
}

// kubeService is a Kubernetes Service: the pods it selects, and the port of
// theirs each of its ports sends to.
type kubeService struct {
	name     string
	selector map[string]string
	targets  []yaml.Node
	outside  bool // a load balancer: what the cluster opens to the world
}

// kubeObject is the part of every Kubernetes object RAS reads first: what
// kind it is, so its spec can be read as that kind.
type kubeObject struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec yaml.Node `yaml:"spec"`
}

type workloadSpec struct {
	Template struct {
		Metadata struct {
			Labels map[string]string `yaml:"labels"`
		} `yaml:"metadata"`
		Spec podSpec `yaml:"spec"`
	} `yaml:"template"`
	VolumeClaimTemplates []struct {
		Metadata struct {
			Name string `yaml:"name"`
		} `yaml:"metadata"`
	} `yaml:"volumeClaimTemplates"`
}

type serviceSpec struct {
	Type     string            `yaml:"type"`
	Selector map[string]string `yaml:"selector"`
	Ports    []struct {
		Port       int       `yaml:"port"`
		TargetPort yaml.Node `yaml:"targetPort"`
	} `yaml:"ports"`
}

type podSpec struct {
	Containers     []container `yaml:"containers"`
	InitContainers []yaml.Node `yaml:"initContainers"`
	Volumes        []struct {
		Name                  string     `yaml:"name"`
		EmptyDir              *yaml.Node `yaml:"emptyDir"`
		PersistentVolumeClaim *yaml.Node `yaml:"persistentVolumeClaim"`
	} `yaml:"volumes"`
}

type container struct {
	Image   string   `yaml:"image"`
	Command []string `yaml:"command"`
	Args    []string `yaml:"args"`
	Ports   []struct {
		Name          string `yaml:"name"`
		ContainerPort int    `yaml:"containerPort"`
	} `yaml:"ports"`
	Env []struct {
		Name      string `yaml:"name"`
		Value     string `yaml:"value"`
		ValueFrom *struct {
			SecretKeyRef *struct {
				Name string `yaml:"name"`
				Key  string `yaml:"key"`
			} `yaml:"secretKeyRef"`
		} `yaml:"valueFrom"`
	} `yaml:"env"`
	EnvFrom        []yaml.Node `yaml:"envFrom"`
	ReadinessProbe *probe      `yaml:"readinessProbe"`
	LivenessProbe  *probe      `yaml:"livenessProbe"`
	VolumeMounts   []struct {
		Name      string `yaml:"name"`
		MountPath string `yaml:"mountPath"`
	} `yaml:"volumeMounts"`
}

type probe struct {
	HTTPGet *struct {
		Path string    `yaml:"path"`
		Port yaml.Node `yaml:"port"`
	} `yaml:"httpGet"`
}

var (
	// kubeName is what Kubernetes lets an object be called. It refuses any
	// other, so RAS drafts nothing from one: a name such as "../x" would
	// otherwise put a draft outside the repository.
	kubeName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
	// address is a value that is another service's address inside a
	// cluster: cart:7070, http://cart.shop.svc.cluster.local:7070/api.
	address = regexp.MustCompile(`^([a-z][a-z0-9+.-]*://)?([a-z0-9](?:[-a-z0-9]*[a-z0-9])?)(?:\.[a-z0-9-]+)?(?:\.svc(?:\.cluster\.local)?)?:[0-9]{1,5}([/?].*)?$`)
)

// kubernetesDrafts fills in the drafts of a repository's services from the
// Kubernetes manifests it keeps, when it keeps some that run what it
// builds: their port, health page, settings, command and data, and the
// address of each service another one calls. A workload that runs an
// image this repository doesn't build, such as a Redis, gets a draft of its
// own. A service no workload runs gets none. Without such manifests the
// drafts are returned as they are.
func kubernetesDrafts(repo fs.FS, name string, built []Draft) ([]Draft, []string) {
	sets := findKubernetes(repo)
	score := func(s kubeSet) int {
		n := 0
		for _, w := range s.workloads {
			if unpinned(w.main().Image) && runs(w, built) >= 0 {
				n++
			}
		}
		return n
	}
	slices.SortStableFunc(sets, func(a, b kubeSet) int {
		return cmp.Or(cmp.Compare(score(b), score(a)), cmp.Compare(standing(strings.Split(strings.ToLower(a.dir), "/"), ""), standing(strings.Split(strings.ToLower(b.dir), "/"), "")),
			cmp.Compare(strings.Count(a.dir, "/"), strings.Count(b.dir, "/")), cmp.Compare(a.dir, b.dir))
	})
	// Manifests that run nothing built here, or only versions already
	// released, describe someone else's release.
	if len(sets) == 0 || score(sets[0]) == 0 {
		return built, nil
	}
	set := sets[0]

	type placed struct {
		w workload
		d Draft
	}
	var all []placed
	taken := map[int]bool{}
	called := map[string]string{} // what RAS calls the service each workload is
	for _, w := range set.workloads {
		i := runs(w, built)
		switch {
		case i >= 0 && taken[i]:
			continue // a second workload of the same build is the same service
		case i >= 0:
			taken[i] = true
			all = append(all, placed{w, built[i]})
		default:
			all = append(all, placed{w, imageDraft(name, w)})
		}
		called[w.name] = all[len(all)-1].d.Manifest.Service
	}
	// A value naming a Service is the address of the service whose pods it selects.
	addressOf := map[string]string{}
	for _, s := range set.services {
		if i := slices.IndexFunc(set.workloads, s.selects); i >= 0 && called[set.workloads[i].name] != "" {
			addressOf[s.name] = called[set.workloads[i].name]
		}
	}

	drafts := make([]Draft, len(all))
	for i, p := range all {
		set.fill(&p.d, p.w, addressOf)
		drafts[i] = p.d
	}
	slices.SortFunc(drafts, func(a, b Draft) int { return strings.Compare(a.Dir, b.Dir) })

	// What the set leaves out is said, never dropped silently.
	note := fmt.Sprintf("RAS read %s, which runs %d of the services this repository builds", set.from, score(set))
	if len(sets) > 1 {
		var others []string
		for _, s := range sets[1:] {
			others = append(others, s.from)
		}
		note += fmt.Sprintf("; %s hold Kubernetes manifests too", strings.Join(others, ", "))
	}
	notes := []string{note}
	for i, d := range built {
		if !taken[i] && d.Manifest.Build.Dockerfile != "" {
			notes = append(notes, fmt.Sprintf("%s runs nothing built from %s, so RAS drafted no manifest for it; write one if it is released", set.from, d.Dir))
		}
	}
	return oneWayIn(drafts), notes
}

// findKubernetes returns every folder of the repository that holds a
// Kubernetes workload, read as Kubernetes would read it: the files its
// kustomization names when it has one, and otherwise every YAML file in
// it. A template, such as a Helm chart's, says nothing until it is
// rendered, and is passed over.
func findKubernetes(repo fs.FS) []kubeSet {
	files, kustomized := map[string][]string{}, map[string]string{}
	_ = fs.WalkDir(repo, ".", func(name string, entry fs.DirEntry, err error) error {
		switch base := entry.Name(); {
		case err != nil:
			return nil // what can't be read counts as absent
		case entry.IsDir():
			if name != "." && (strings.HasPrefix(base, ".") || slices.Contains(notCode, base) || strings.Count(name, "/") >= maxDepth+3) {
				return fs.SkipDir
			}
		case base == "kustomization.yaml" || base == "kustomization.yml" || base == "Kustomization":
			kustomized[path.Dir(name)] = name
		case strings.HasSuffix(base, ".yaml") || strings.HasSuffix(base, ".yml"):
			files[path.Dir(name)] = append(files[path.Dir(name)], name)
		}
		return nil
	})
	var sets []kubeSet
	for _, dir := range slices.Sorted(maps.Keys(files)) {
		set := kubeSet{dir: dir, from: dir}
		named := files[dir]
		if k := kustomized[dir]; k != "" {
			set.from, named = k, resources(repo, k)
		}
		for _, file := range named {
			set.read(repo, file)
		}
		if len(set.workloads) > 0 {
			sets = append(sets, set)
		}
	}
	return sets
}

// resources returns the files of its own folder a kustomization names.
// What it takes from elsewhere, another folder or a URL, is that folder's.
func resources(repo fs.FS, kustomization string) []string {
	var k struct {
		Resources []string `yaml:"resources"`
	}
	if yaml.Unmarshal([]byte(read(repo, kustomization)), &k) != nil {
		return nil
	}
	var files []string
	for _, r := range k.Resources {
		if clean := path.Clean(r); !strings.HasPrefix(clean, "..") && !path.IsAbs(clean) && !strings.Contains(r, "://") && (strings.HasSuffix(clean, ".yaml") || strings.HasSuffix(clean, ".yml")) {
			files = append(files, path.Join(path.Dir(kustomization), clean))
		}
	}
	return files
}

// read adds the workloads and Services of one file to the set.
func (s *kubeSet) read(repo fs.FS, file string) {
	text := read(repo, file)
	if strings.Contains(text, "{{") {
		return
	}
	decoder := yaml.NewDecoder(strings.NewReader(text))
	for {
		var object kubeObject
		if decoder.Decode(&object) != nil {
			return // the end, or what can't be read, which counts as absent
		}
		if !kubeName.MatchString(object.Metadata.Name) {
			continue
		}
		switch object.Kind {
		case "Deployment", "StatefulSet", "DaemonSet":
			var spec workloadSpec
			if object.Spec.Decode(&spec) != nil || len(spec.Template.Spec.Containers) == 0 {
				continue
			}
			w := workload{file: file, name: object.Metadata.Name, labels: spec.Template.Metadata.Labels, pod: spec.Template.Spec}
			for _, claim := range spec.VolumeClaimTemplates {
				w.claims = append(w.claims, claim.Metadata.Name)
			}
			s.workloads = append(s.workloads, w)
		case "Service":
			var spec serviceSpec
			if object.Spec.Decode(&spec) != nil {
				continue
			}
			service := kubeService{name: object.Metadata.Name, selector: spec.Selector, outside: spec.Type == "LoadBalancer"}
			for _, port := range spec.Ports {
				target := port.TargetPort
				if target.Kind == 0 { // without one, the Service's own port
					target = yaml.Node{Kind: yaml.ScalarNode, Value: strconv.Itoa(port.Port)}
				}
				service.targets = append(service.targets, target)
			}
			s.services = append(s.services, service)
		}
	}
}

// main is the container a workload is there to run: its only one, or the
// one named like it.
func (w workload) main() container {
	for _, c := range w.pod.Containers {
		if base(c.Image) == w.name {
			return c
		}
	}
	return w.pod.Containers[0]
}

// runs returns which of the built drafts the workload runs, or -1: the one
// its image or its own name is called.
func runs(w workload, built []Draft) int {
	image := base(w.main().Image)
	return slices.IndexFunc(built, func(d Draft) bool {
		return d.Manifest.Build.Dockerfile != "" && (d.Manifest.Service == image || d.Manifest.Service == w.name)
	})
}

// selects reports whether the Service sends its traffic to the workload's pods.
func (s kubeService) selects(w workload) bool {
	if len(s.selector) == 0 {
		return false
	}
	for key, value := range s.selector {
		if w.labels[key] != value {
			return false
		}
	}
	return true
}

// port returns the port of the container a probe or a Service names:
// written as a number or as the name of one of its ports.
func (c container) port(n yaml.Node) int {
	if n.Kind != yaml.ScalarNode {
		return 0
	}
	if port, err := strconv.Atoi(n.Value); err == nil {
		return port
	}
	for _, p := range c.Ports {
		if p.Name == n.Value {
			return p.ContainerPort
		}
	}
	return 0
}

// base is what an image is called, without where it is kept or which
// version it is: registry.example.com/shop/cart:1.2 is cart.
func base(image string) string {
	image, _, _ = strings.Cut(image, "@")
	name, _, _ := strings.Cut(image[strings.LastIndex(image, "/")+1:], ":")
	return name
}

// unpinned reports whether an image names no version, or one its pipeline
// fills in: such an image is what the repository builds. One pinned to a
// version or a digest was released already.
func unpinned(image string) bool {
	if strings.Contains(image, "@") {
		return false
	}
	_, tag, tagged := strings.Cut(image[strings.LastIndex(image, "/")+1:], ":")
	return !tagged || tag == "latest" || strings.ContainsAny(tag, "${")
}

// imageDraft drafts a workload that runs an image this repository doesn't
// build, such as a database, as a service of its own.
func imageDraft(repository string, w workload) Draft {
	d := Draft{Dir: path.Join(apart, w.name), Manifest: manifest.Manifest{Service: serviceName(repository, w.name), Image: w.main().Image}}
	d.Guessed = append(d.Guessed, fmt.Sprintf("image: %s runs it from %s, an image this repository doesn't build", w.file, w.main().Image))
	switch {
	case len(d.Manifest.Service) > 31:
		d.ask(fmt.Sprintf("service: %s is longer than the 31 characters a name may be. Give it a shorter one.", d.Manifest.Service))
	case d.Manifest.Service != w.name && partName.MatchString(w.name):
		d.Manifest.Alias = w.name
		d.Guessed = append(d.Guessed, fmt.Sprintf("alias: %s calls it %s, and the repository's other services may reach it by that name", w.file, w.name))
	}
	return d
}

// fill writes into a draft how the workload runs it.
func (s kubeSet) fill(d *Draft, w workload, addressOf map[string]string) {
	because := func(format string, args ...any) { d.Guessed = append(d.Guessed, fmt.Sprintf(format, args...)) }
	ask := func(format string, args ...any) { d.ask(fmt.Sprintf(format, args...)) }
	c := w.main()
	if n := len(w.pod.Containers); n > 1 {
		ask("%s runs %d containers in each pod, and RAS releases one: %s. Make each of the others a service, or build what it does into this one.", w.file, n, c.Image)
	}
	if len(w.pod.InitContainers) > 0 {
		because("%s runs init containers before it; RAS starts it once the services it calls are live", w.file)
	}

	s.listen(d, w, c)

	switch {
	case len(c.Command) > 0:
		ask("command: %s starts it with its own entrypoint (%s). RAS starts the image's: write what it needs under command, or build it into the image.", w.file, strings.Join(c.Command, " "))
	case slices.ContainsFunc(c.Args, func(a string) bool { return strings.Contains(a, "$(") }):
		ask("command: %s starts it with settings Kubernetes fills in (%s). Write the words out.", w.file, strings.Join(c.Args, " "))
	case len(c.Args) > 0:
		d.Manifest.Command = c.Args
		because("command: %s starts it this way", w.file)
	}

	for _, e := range c.Env {
		var setting manifest.Setting
		switch from := e.ValueFrom; {
		case from != nil && from.SecretKeyRef != nil:
			name := secretName(from.SecretKeyRef.Name + "-" + from.SecretKeyRef.Key)
			if !partName.MatchString(name) {
				ask("settings.%s: %s takes it from the Kubernetes secret %s. Name it as a secret of at most 31 letters, digits and dashes.", e.Name, w.file, from.SecretKeyRef.Name)
				continue
			}
			setting = manifest.Setting{Secret: name}
			because("settings.%s: %s takes it from the Kubernetes secret %s, so a person puts it on each machine", e.Name, w.file, from.SecretKeyRef.Name)
		case from != nil:
			ask("settings.%s: %s has Kubernetes fill it in from the pod or a ConfigMap. Give its value, or name it as a secret.", e.Name, w.file)
			continue
		case strings.Contains(e.Value, "$("):
			ask("settings.%s: %s builds it from other settings (%s), which RAS doesn't fill in. Write the value out.", e.Name, w.file, e.Value)
			continue
		default:
			setting = manifest.Setting{Value: e.Value}
			if m := address.FindStringSubmatch(e.Value); m != nil && addressOf[m[2]] != "" {
				setting = manifest.Setting{From: addressOf[m[2]]}
				if m[1] != "" || m[3] != "" {
					setting.As = m[1] + "{address}" + m[3]
				}
				because("settings.%s: %s gives it %s, where the Service %s answers, so RAS gives it the address of %s on each stage", e.Name, w.file, e.Value, m[2], setting.From)
			} else if looksSecret.MatchString(e.Name) && e.Value != "" {
				ask("settings.%s: its name says it is a secret, and %s writes its value out. Make it a secret before this is released anywhere real.", e.Name, w.file)
			}
		}
		if d.Manifest.Settings == nil {
			d.Manifest.Settings = map[string]manifest.Setting{}
		}
		d.Manifest.Settings[e.Name] = setting
	}
	if len(c.EnvFrom) > 0 {
		ask("settings: %s gives it more settings from a ConfigMap or a Secret (envFrom). Write them here, the secret ones as secrets.", w.file)
	}

	for _, mount := range c.VolumeMounts {
		switch kind := w.volume(mount.Name); {
		case kind == "scratch":
			because("%s gives it %s as scratch space that ends with its pod; a release's container has its own", w.file, mount.MountPath)
		case kind != "claim":
			ask("%s mounts %s from a ConfigMap, a Secret or the node. A release can't rely on that: build what it needs into the image, or make it settings.", w.file, mount.MountPath)
		case d.Manifest.Data == "":
			d.Manifest.Data = path.Clean(mount.MountPath)
			because("data: %s keeps %s on a volume claim, so it must outlive every release", w.file, mount.MountPath)
		default:
			ask("data: %s keeps %s as well as %s. A service keeps one folder: say which, or keep both under one.", w.file, mount.MountPath, d.Manifest.Data)
		}
	}
}

// listen writes where the workload answers: the port a Service sends its
// traffic to, or the one its container names, and the path its probe asks.
// One no Service sends traffic to and that names no port answers nothing.
func (s kubeSet) listen(d *Draft, w workload, c container) {
	port, why, served := 0, "", false
	for _, service := range s.services {
		if !service.selects(w) {
			continue
		}
		served = true
		if service.outside && !d.Manifest.Listens.Public {
			d.Manifest.Listens.Public = true
			d.Guessed = append(d.Guessed, fmt.Sprintf("listens.public: the Service %s in %s is a load balancer, so it is each stage's way in from outside", service.name, s.from))
		}
		for _, target := range service.targets {
			if p := c.port(target); p != 0 && port == 0 {
				port, why = p, fmt.Sprintf("the Service %s sends its traffic to port %d", service.name, p)
			}
		}
	}
	if port == 0 && len(c.Ports) > 0 && c.Ports[0].ContainerPort > 0 {
		port, why = c.Ports[0].ContainerPort, fmt.Sprintf("%s says its container listens on %d", w.file, c.Ports[0].ContainerPort)
	}
	switch {
	case port != 0 && port != d.Manifest.Listens.Port:
		d.Manifest.Listens.Port = port
		d.Guessed = append(without(d.Guessed, "listens"), "listens.port: "+why)
		d.Asks = unasked(d.Asks, "listens")
	case port == 0 && !served:
		d.Manifest.Listens = manifest.Listens{}
		d.Guessed = append(without(d.Guessed, "listens"), fmt.Sprintf("listens: no Service in %s sends it traffic and it names no port, so RAS takes it for a service nothing calls", s.from))
		d.Asks = unasked(d.Asks, "listens")
	}
	if d.Manifest.Listens.Port == 0 {
		return
	}
	for _, p := range []*probe{c.ReadinessProbe, c.LivenessProbe} {
		if p != nil && p.HTTPGet != nil && c.port(p.HTTPGet.Port) == d.Manifest.Listens.Port {
			d.Manifest.Listens.Health = max(p.HTTPGet.Path, "/")
			d.Guessed = append(d.Guessed, fmt.Sprintf("listens.health: its probe in %s asks %s", w.file, d.Manifest.Listens.Health))
			return
		}
	}
}

// volume says what a workload's volume is: a "claim" that outlives the
// pod, "scratch" space that ends with it, or something else the cluster
// mounts, such as a ConfigMap.
func (w workload) volume(name string) string {
	if slices.Contains(w.claims, name) {
		return "claim"
	}
	for _, v := range w.pod.Volumes {
		switch {
		case v.Name != name:
		case v.PersistentVolumeClaim != nil:
			return "claim"
		case v.EmptyDir != nil:
			return "scratch"
		}
	}
	return "other"
}

// unasked returns the questions that are not about key.
func unasked(questions []Question, key string) []Question {
	return slices.DeleteFunc(questions, func(q Question) bool {
		return strings.HasPrefix(q.Text, key+":") || strings.HasPrefix(q.Text, key+".")
	})
}

// without returns the lines that are not about key.
func without(lines []string, key string) []string {
	return slices.DeleteFunc(lines, func(line string) bool {
		return strings.HasPrefix(line, key+":") || strings.HasPrefix(line, key+".")
	})
}
