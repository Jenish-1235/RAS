package plan

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Jenish-1235/ras/internal/manifest"
)

// kubeShop is a repository of services built from their folders, run by the
// Kubernetes manifests it keeps beside them.
func kubeShop() fstest.MapFS {
	file := func(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }
	return fstest.MapFS{
		"src/web/Dockerfile":    file("FROM scratch\nEXPOSE 3000\n"),
		"src/cart/Dockerfile":   file("FROM scratch\nEXPOSE 7070\n"),
		"src/loader/Dockerfile": file("FROM scratch\n"),
		"src/tool/Dockerfile":   file("FROM scratch\nEXPOSE 9000\n"),
		"k8s/kustomization.yaml": file(`resources:
- web.yaml
- cart.yaml
- loader.yaml
- ../elsewhere
- https://example.com/remote.yaml
`),
		"k8s/web.yaml": file(`# the shop's front
apiVersion: apps/v1
kind: Deployment
metadata: {name: web}
spec:
  selector: {matchLabels: {app: web}}
  template:
    metadata: {labels: {app: web}}
    spec:
      containers:
      - name: server
        image: web
        args: [serve, --quiet]
        ports: [{name: http, containerPort: 8080}]
        readinessProbe:
          httpGet: {path: /_healthz, port: http}
        env:
        - {name: CART_ADDR, value: "cart:7070"}
        - {name: CART_URL, value: "http://cart.shop.svc.cluster.local:7070/api"}
        - {name: ELSEWHERE, value: "payments.example.com:443"}
        - {name: MODE, value: "live"}
        - name: DB_PASSWORD
          valueFrom: {secretKeyRef: {name: db, key: password}}
        - name: NODE
          valueFrom: {fieldRef: {fieldPath: spec.nodeName}}
---
apiVersion: v1
kind: Service
metadata: {name: web}
spec:
  selector: {app: web}
  ports: [{port: 80, targetPort: http}]
---
apiVersion: v1
kind: Service
metadata: {name: web-external}
spec:
  type: LoadBalancer
  selector: {app: web}
  ports: [{port: 80, targetPort: http}]
`),
		"k8s/cart.yaml": file(`apiVersion: apps/v1
kind: Deployment
metadata: {name: cart}
spec:
  template:
    metadata: {labels: {app: cart}}
    spec:
      containers:
      - image: registry.example.com/shop/cart:latest
        env: [{name: REDIS_ADDR, value: "redis-cache:6379"}]
---
apiVersion: v1
kind: Service
metadata: {name: cart}
spec:
  selector: {app: cart}
  ports: [{port: 7070}]
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: redis-cache}
spec:
  template:
    metadata: {labels: {app: redis-cache}}
    spec:
      containers:
      - image: redis:7
        ports: [{containerPort: 6379}]
        volumeMounts: [{name: scratch, mountPath: /data}]
      volumes: [{name: scratch, emptyDir: {}}]
---
apiVersion: v1
kind: Service
metadata: {name: redis-cache}
spec:
  selector: {app: redis-cache}
  ports: [{port: 6379}]
`),
		"k8s/loader.yaml": file(`apiVersion: apps/v1
kind: Deployment
metadata: {name: loader}
spec:
  template:
    metadata: {labels: {app: loader}}
    spec:
      initContainers: [{name: wait, image: busybox}]
      containers:
      - image: loader
        env: [{name: TARGET, value: "web:80"}]
`),
		// Not named by the kustomization, so not run.
		"k8s/tool.yaml": file("apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: tool}\nspec:\n  template:\n    spec:\n      containers: [{image: tool}]\n"),
		// What was released already, pinned to its versions.
		"release/all.yaml": file("kind: Deployment\nmetadata: {name: web}\nspec:\n  template:\n    spec:\n      containers: [{image: ghcr.io/shop/web:v1.2}]\n---\nkind: Deployment\nmetadata: {name: cart}\nspec:\n  template:\n    spec:\n      containers: [{image: ghcr.io/shop/cart:v1.2}]\n---\nkind: Deployment\nmetadata: {name: loader}\nspec:\n  template:\n    spec:\n      containers: [{image: ghcr.io/shop/loader:v1.2}]\n---\nkind: Deployment\nmetadata: {name: tool}\nspec:\n  template:\n    spec:\n      containers: [{image: ghcr.io/shop/tool@sha256:abc}]\n"),
		// A chart says nothing until it is rendered.
		"chart/templates/web.yaml": file("kind: Deployment\nmetadata: {name: {{ .Release.Name }}}\n"),
	}
}

func drafted(t *testing.T, repo fstest.MapFS) map[string]Draft {
	t.Helper()
	by := map[string]Draft{}
	all, _ := Drafts(repo, "shop")
	for _, d := range all {
		if _, err := d.Manifest.Write(); err != nil {
			t.Fatalf("the draft of %s can't be written: %v", d.Manifest.Service, err)
		}
		by[d.Manifest.Service] = d
	}
	return by
}

func TestKubernetesManifestsSayHowEachServiceRunsAndWhatItCalls(t *testing.T) {
	drafts := drafted(t, kubeShop())
	if len(drafts) != 4 {
		t.Fatalf("drafted %v, want web, cart, loader and the cache", keys(drafts))
	}

	web := drafts["web"].Manifest
	if web.Listens != (manifest.Listens{Port: 8080, Health: "/_healthz", Public: true}) {
		t.Errorf("web listens %+v, want the port its Service sends to by name, over its Dockerfile's, its probe's path, and its load balancer as the way in", web.Listens)
	}
	if drafts["cart"].Manifest.Listens.Public {
		t.Error("the cart is drafted as the way in from outside, but only a Service inside the cluster sends it traffic")
	}
	want := map[string]manifest.Setting{
		"CART_ADDR":   {From: "cart"},
		"CART_URL":    {From: "cart", As: "http://{address}/api"},
		"ELSEWHERE":   {Value: "payments.example.com:443"},
		"MODE":        {Value: "live"},
		"DB_PASSWORD": {Secret: "db-password"},
	}
	if len(web.Settings) != len(want) {
		t.Errorf("web's settings are %+v, want %+v", web.Settings, want)
	}
	for key, setting := range want {
		if web.Settings[key] != setting {
			t.Errorf("web's %s is %+v, want %+v", key, web.Settings[key], setting)
		}
	}
	if strings.Join(web.Command, " ") != "serve --quiet" {
		t.Errorf("web is started with %q, want its args", web.Command)
	}
	if asks := strings.Join(drafts["web"].Asked(), "\n"); !strings.Contains(asks, "settings.NODE") || strings.Contains(asks, "listens") {
		t.Errorf("web asks:\n%s\nwant the setting Kubernetes fills in asked about, and no port", asks)
	}

	cache := drafts["shop-redis-cache"]
	if m := cache.Manifest; m.Image != "redis:7" || m.Alias != "redis-cache" || m.Listens.Port != 6379 || m.Data != "" || cache.File() != "ras/redis-cache/ras.yaml" {
		t.Errorf("the cache is drafted as %+v at %s, want the image it runs, called what the manifests call it, keeping nothing", m, cache.File())
	}
	if got := drafts["cart"].Manifest.Settings["REDIS_ADDR"]; got != (manifest.Setting{From: "shop-redis-cache"}) {
		t.Errorf("cart's REDIS_ADDR is %+v, want the cache's address", got)
	}

	loader := drafts["loader"]
	if loader.Manifest.Listens.Port != 0 || loader.Manifest.Settings["TARGET"] != (manifest.Setting{From: "web"}) {
		t.Errorf("the loader is drafted as %+v, want it calling web and answering nothing", loader.Manifest)
	}
	if asks := strings.Join(loader.Asked(), "\n"); strings.Contains(asks, "listens") {
		t.Errorf("the loader asks:\n%s\nwant no port asked for: nothing sends it traffic", asks)
	}

	if _, drafted := drafts["tool"]; drafted {
		t.Error("tool was drafted, but nothing the manifests run is built from it")
	}
	_, said := Drafts(kubeShop(), "shop")
	notes := strings.Join(said, "\n")
	for _, want := range []string{"RAS read k8s/kustomization.yaml", "release hold Kubernetes manifests too", "nothing built from src/tool"} {
		if !strings.Contains(notes, want) {
			t.Errorf("the notes on the repository say:\n%s\nwant them to say %q", notes, want)
		}
	}
	if guessed := strings.Join(drafts["shop-redis-cache"].Guessed, "\n"); strings.Contains(guessed, "RAS read") {
		t.Errorf("the cache's draft says:\n%s\nwant what is about the repository kept out of any one service's", guessed)
	}
}

func TestADatabaseKeepsWhatItsClaimHolds(t *testing.T) {
	repo := fstest.MapFS{
		"Dockerfile": {Data: []byte("FROM scratch\nEXPOSE 8080\n")},
		"deploy/app.yaml": {Data: []byte(`kind: Deployment
metadata: {name: shop}
spec:
  template:
    spec:
      containers:
      - image: registry.example.com/team/storefront:${CI_COMMIT_SHA}
        volumeMounts: [{name: config, mountPath: /etc/api}]
      volumes: [{name: config, configMap: {name: api}}]
---
kind: StatefulSet
metadata: {name: db}
spec:
  template:
    spec:
      containers:
      - image: postgres:17
        command: [postgres, -c, fsync=on]
        volumeMounts: [{name: data, mountPath: /var/lib/postgresql/data/}]
  volumeClaimTemplates: [{metadata: {name: data}}]
`)},
	}
	drafts := drafted(t, repo)
	if len(drafts) != 2 {
		t.Fatalf("drafted %v, want the app and its database", keys(drafts))
	}
	// The workload is called what the repository is, so it runs what the repository builds.
	if api := drafts["shop"]; api.Manifest.Build.Dockerfile != "Dockerfile" || !strings.Contains(strings.Join(api.Asked(), "\n"), "mounts /etc/api") {
		t.Errorf("the app is drafted as %+v asking %v, want it built here and the ConfigMap it mounts asked about", api.Manifest, api.Asked())
	}
	db := drafts["shop-db"]
	if db.Manifest.Data != "/var/lib/postgresql/data" || !strings.Contains(strings.Join(db.Asked(), "\n"), "command:") {
		t.Errorf("the database is drafted as %+v asking %v, want its claim kept as data and its entrypoint asked about", db.Manifest, db.Asked())
	}
}

func TestManifestsThatRunNothingBuiltHereAreLeftAlone(t *testing.T) {
	repo := fstest.MapFS{
		"src/web/Dockerfile":       {Data: []byte("FROM scratch\nEXPOSE 3000\n")},
		"examples/monitoring.yaml": {Data: []byte("kind: Deployment\nmetadata: {name: grafana}\nspec:\n  template:\n    spec:\n      containers: [{image: grafana/grafana}]\n")},
		"release/web.yaml":         {Data: []byte("kind: Deployment\nmetadata: {name: web}\nspec:\n  template:\n    spec:\n      containers: [{image: ghcr.io/shop/web:v2}]\n")},
	}
	drafts := drafted(t, repo)
	web, ok := drafts["web"]
	if _, notes := Drafts(repo, "shop"); len(drafts) != 1 || !ok || web.Manifest.Listens.Port != 3000 || len(notes) > 0 {
		t.Fatalf("drafted %+v noting %q, want web from its Dockerfile alone", drafts, notes)
	}
}

func TestANameKubernetesWouldRefuseDraftsNothing(t *testing.T) {
	drafts := drafted(t, fstest.MapFS{
		"src/web/Dockerfile": {Data: []byte("FROM scratch\nEXPOSE 3000\n")},
		"k8s/all.yaml":       {Data: []byte("kind: Deployment\nmetadata: {name: web}\nspec:\n  template:\n    spec:\n      containers: [{image: web}]\n---\nkind: Deployment\nmetadata: {name: ../../etc}\nspec:\n  template:\n    spec:\n      containers: [{image: redis}]\n")},
	})
	for _, d := range drafts {
		if !strings.HasPrefix(d.File(), "src/") {
			t.Errorf("drafted %s at %s, want nothing outside a service's folder", d.Manifest.Service, d.File())
		}
	}
}

func keys(drafts map[string]Draft) []string {
	var names []string
	for name := range drafts {
		names = append(names, name)
	}
	return names
}

func TestTwoLoadBalancersMakeNeitherTheWayInAndAskWhichIs(t *testing.T) {
	balanced := func(name string) string {
		return "kind: Deployment\nmetadata: {name: " + name + "}\nspec:\n  template:\n    metadata: {labels: {app: " + name + "}}\n    spec:\n      containers: [{image: " + name + ", ports: [{containerPort: 8080}]}]\n---\nkind: Service\nmetadata: {name: " + name + "}\nspec:\n  type: LoadBalancer\n  selector: {app: " + name + "}\n  ports: [{port: 80, targetPort: 8080}]\n"
	}
	drafts := drafted(t, fstest.MapFS{
		"web/Dockerfile":   {Data: []byte("FROM scratch\n")},
		"admin/Dockerfile": {Data: []byte("FROM scratch\n")},
		"k8s/web.yaml":     {Data: []byte(balanced("web"))},
		"k8s/admin.yaml":   {Data: []byte(balanced("admin"))},
	})
	for _, name := range []string{"web", "admin"} {
		if d := drafts[name]; d.Manifest.Listens.Public || !strings.Contains(strings.Join(d.Asked(), "\n"), "listens.public: admin, web are each reached from outside") {
			t.Errorf("%s is drafted as %+v asking %v, want it asked which one is the way in", name, d.Manifest.Listens, d.Asked())
		}
	}
	// A person in the moment may answer it: each one, or neither.
	q := drafts["web"].Asks[len(drafts["web"].Asks)-1]
	var answers []string
	for _, c := range q.Choices {
		answers = append(answers, c.Answer)
	}
	if !slices.Equal(answers, []string{"admin", "web", "none of them"}) {
		t.Fatalf("the way in may be answered %v, want each service and neither", answers)
	}
	for i, want := range map[int]string{0: "admin", 1: "web", 2: ""} {
		all := []Draft{drafts["web"], drafts["admin"]}
		q.Choices[i].Apply(all)
		var public []string
		for _, d := range all {
			if d.Manifest.Listens.Public {
				public = append(public, d.Manifest.Service)
			}
		}
		if strings.Join(public, "") != want {
			t.Errorf("answering %q made %v the way in, want only %q", q.Choices[i].Answer, public, want)
		}
	}
}
