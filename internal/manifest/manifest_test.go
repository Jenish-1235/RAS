package manifest

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

const cart = `service: cart
build:
  dockerfile: src/Dockerfile
  context: src
checks:
  test:
    image: mcr.microsoft.com/dotnet/sdk:9.0
    run: [dotnet test]
    beside:
      - name: redis
        image: redis:7
listens:
  port: 7070
jobs:
  migrate:
    dockerfile: Dockerfile.migrate
    when: before
`

func file(content string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(content)} }

func TestAManifestSaysWhatAServiceIs(t *testing.T) {
	m, err := Parse([]byte(cart))
	if err != nil {
		t.Fatal(err)
	}
	if m.Service != "cart" || m.Build.Context != "src" || m.Listens.Port != 7070 {
		t.Fatalf("read %+v", m)
	}
	if test := m.Checks["test"]; test.Run[0] != "dotnet test" || test.Beside[0].Name != "redis" {
		t.Fatalf("its test is %+v", test)
	}
	if m.Jobs["migrate"].When != Before {
		t.Fatalf("its jobs are %+v", m.Jobs)
	}

	// What RAS writes is what RAS reads.
	written, err := m.Write()
	if err != nil {
		t.Fatal(err)
	}
	again, err := Parse(written)
	if err != nil || again.Service != "cart" || again.Checks["test"].Image != m.Checks["test"].Image || !reflect.DeepEqual(again.Jobs, m.Jobs) {
		t.Fatalf("written and read back: %+v, %v\n%s", again, err, written)
	}
}

func TestAManifestThatCannotBeFollowedSaysWhichLineOfItIsWrong(t *testing.T) {
	least := "service: cart\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 7070}\n"
	if _, err := Parse([]byte(least)); err != nil {
		t.Fatalf("the least a manifest can say was refused: %v", err)
	}
	for content, want := range map[string]string{
		"service: Cart Service\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 1}\n":                                       "service:",
		"service: cart\nlistens: {port: 7070}\n":                                                                             "build.dockerfile",
		least + "replicas: 3\n":                                                                                              "replicas",
		"service: cart\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 7070, health: healthz}\n":                           "listens.health",
		"service: cart\nbuild: {dockerfile: Dockerfile}\nlistens: {public: true}\n":                                          "listens.public",
		"service: cart\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 80, host: vote}\n":                                  "listens.host",
		"service: cart\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 80, public: true, internal: true}\n":                "listens.internal",
		"service: cart\nbuild: {dockerfile: Dockerfile}\nlistens: {internal: true}\n":                                        "listens.internal",
		"service: cart\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 80, public: true, host: Vote.Example}\n":            "listens.host",
		least + "checks: {test: {image: golang}}\n":                                                                          "checks.test",
		least + "checks: {test: {image: golang, run: [go test], beside: [{name: db}]}}\n":                                    "checks.test.beside",
		least + "jobs: {migrate: {dockerfile: Dockerfile.migrate}}\n":                                                        "jobs.migrate.when",
		least + "jobs: {migrate: {when: before}}\n":                                                                          "jobs.migrate",
		"service: cart-\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 7070}\n":                                           "service:",
		least + "checks: {build: {image: golang, run: [go build]}}\n":                                                        "checks.build",
		"service: cart\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 7070, health: /" + strings.Repeat("a", 200) + "}\n": "listens.health",
	} {
		if _, err := Parse([]byte(content)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want it to name %s", content, err, want)
		}
	}
}

func TestEveryFolderWithAManifestIsAServiceWhereverItsDockerfileIs(t *testing.T) {
	repo := fstest.MapFS{
		"src/cart/ras.yaml":            file(cart),
		"src/cart/src/Dockerfile":      file("FROM scratch\n"),
		"src/cart/Dockerfile.migrate":  file("FROM scratch\n"),
		"services/mail/ras.yaml":       file("service: mail\nbuild: {dockerfile: ../../docker/mail.Dockerfile, context: ../..}\nlistens: {port: 8080}\n"),
		"docker/mail.Dockerfile":       file("FROM scratch\n"),
		"node_modules/pkg/ras.yaml":    file("not a manifest"),
		".git/ras.yaml":                file("not a manifest"),
		"src/loadgenerator/Dockerfile": file("FROM scratch\n"),
	}
	found, err := Find(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 2 || found[0].Service != "mail" || found[1].Service != "cart" {
		t.Fatalf("found %+v, want mail and cart and nothing that has no manifest", found)
	}
	mail, cart := found[0], found[1]
	if mail.Dockerfile() != "docker/mail.Dockerfile" || mail.Context() != "." {
		t.Fatalf("mail builds %s in %s, want the Dockerfile and folder its manifest points at", mail.Dockerfile(), mail.Context())
	}
	if cart.Dockerfile() != "src/cart/src/Dockerfile" || cart.Context() != "src/cart/src" || cart.JobDockerfile("migrate") != "src/cart/Dockerfile.migrate" {
		t.Fatalf("cart builds %s in %s", cart.Dockerfile(), cart.Context())
	}

	// A change touches a service through its own folder or the folder it
	// is built from. Mail is built from the whole repository, so every
	// change touches it.
	for changed, want := range map[string][2]bool{"src/cart/main.cs": {true, true}, "docker/mail.Dockerfile": {true, false}, "README.md": {true, false}} {
		if got := [2]bool{mail.TouchedBy([]string{changed}), cart.TouchedBy([]string{changed})}; got != want {
			t.Errorf("a change to %s touches mail and cart: %v, want %v", changed, got, want)
		}
	}
	if !cart.TouchedBy(nil) || cart.TouchedBy([]string{}) {
		t.Error("a change that can't be told must touch every service, and one of no files none")
	}
	// A Dockerfile kept outside the folders a service is built from is
	// still what it is built with.
	apart := Located{Dir: "services/api", Manifest: Manifest{Service: "api", Build: Build{Dockerfile: "../../docker/api.Dockerfile"},
		Jobs: map[string]Job{"migrate": {Dockerfile: "../../docker/migrate.Dockerfile", When: "before"}}}}
	if !apart.TouchedBy([]string{"docker/api.Dockerfile"}) || !apart.TouchedBy([]string{"docker/migrate.Dockerfile"}) || apart.TouchedBy([]string{"docker/other.Dockerfile"}) {
		t.Error("a change to a Dockerfile kept apart didn't touch the service built with it, or touched one that isn't")
	}
}

func TestOneManifestThatCannotBeFollowedFailsTheRepositoryAndIsNamed(t *testing.T) {
	good := "service: cart\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 7070}\n"
	for want, repo := range map[string]fstest.MapFS{
		"b/ras.yaml: the service cart is already described in a/ras.yaml": {
			"a/ras.yaml": file(good), "a/Dockerfile": file(""), "b/ras.yaml": file(good), "b/Dockerfile": file("")},
		"a/ras.yaml: build.dockerfile: the repository has no a/Dockerfile": {"a/ras.yaml": file(good)},
		"a/ras.yaml: build.context: ../elsewhere is outside the repository": {
			"a/ras.yaml": file("service: cart\nbuild: {dockerfile: Dockerfile, context: ../../elsewhere}\nlistens: {port: 1}\n"), "a/Dockerfile": file("")},
		"a/ras.yaml: service:": {"a/ras.yaml": file("service: \n"), "a/Dockerfile": file("")},
	} {
		if _, err := Find(repo); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}

func TestSettingsAreValuesAddressesOrSecrets(t *testing.T) {
	least := "service: cart\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 7070}\n"
	m, err := Parse([]byte(least + "settings:\n  PORT: 7070\n  LOG_LEVEL: info\n  REDIS_ADDR: {from: redis}\n  API_KEY: {secret: api-key}\n  TOKEN_SECRET: {secret: token-secret, generate: true}\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Setting{"PORT": {Value: "7070"}, "LOG_LEVEL": {Value: "info"}, "REDIS_ADDR": {From: "redis"}, "API_KEY": {Secret: "api-key"}, "TOKEN_SECRET": {Secret: "token-secret", Generate: true}}
	if !reflect.DeepEqual(m.Settings, want) {
		t.Fatalf("settings = %+v, want %+v", m.Settings, want)
	}
	written, err := m.Write()
	if err != nil || !strings.Contains(string(written), "LOG_LEVEL: info") {
		t.Fatalf("written as:\n%s\n%v\nwant a plain value written as itself", written, err)
	}
	if again, err := Parse(written); err != nil || !reflect.DeepEqual(again.Settings, want) {
		t.Fatalf("written and read back: %+v, %v", again.Settings, err)
	}

	for settings, fault := range map[string]string{
		"  REDIS_ADDR: {form: redis}\n":                      "has no \"form\"",
		"  REDIS_ADDR: {from: redis, secret: redis-token}\n": "settings.REDIS_ADDR: it is one thing",
		"  API_KEY: {secret: true}\n":                        "settings.API_KEY.secret: name the secret",
		"  API_KEY: {secret: Api Key}\n":                     "settings.API_KEY.secret",
		"  LOG_LEVEL: {value: info, generate: true}\n":       "settings.LOG_LEVEL.generate",
		"  REDIS_ADDR: {from: Redis Cart}\n":                 "settings.REDIS_ADDR.from",
		"  redis addr: x\n":                                  "settings.redis addr",
		"  REDIS_ADDR: [a, b]\n":                             "a setting is a value",
	} {
		if _, err := Parse([]byte(least + "settings:\n" + settings)); err == nil || !strings.Contains(err.Error(), fault) {
			t.Errorf("%q: got %v, want it to say %s", settings, err, fault)
		}
	}
}

func TestAServiceCanBeAnImageSomeoneElseMade(t *testing.T) {
	m, err := Parse([]byte("service: redis\nimage: redis:7.4-alpine\ncommand: [redis-server, --appendonly, \"yes\"]\nlistens: {port: 6379}\ndata: /data\n"))
	if err != nil {
		t.Fatal(err)
	}
	if m.Image != "redis:7.4-alpine" || len(m.Command) != 3 || m.Data != "/data" || m.Build != (Build{}) {
		t.Fatalf("read %+v", m)
	}
	written, err := m.Write()
	if err != nil || strings.Contains(string(written), "build:") {
		t.Fatalf("written as:\n%s\n%v\nwant no build for a service that has none", written, err)
	}
	// It has nothing in the repository to point at, so only its manifest is needed.
	found, err := Find(fstest.MapFS{"deps/redis/ras.yaml": file(string(written))})
	if err != nil || len(found) != 1 || found[0].Service != "redis" {
		t.Fatalf("found %+v, %v", found, err)
	}

	least := "service: redis\nlistens: {port: 6379}\n"
	for content, want := range map[string]string{
		least: "build.dockerfile",
		least + "image: redis:7\nbuild: {dockerfile: Dockerfile}\n":                         "not both",
		least + "image: redis:7\njobs: {migrate: {dockerfile: Dockerfile, when: before}}\n": "not both",
		least + "image: Redis Latest\n":                                                     "isn't an image's name",
		least + "image: redis:7\ndata: data\n":                                              "data:",
		least + "image: redis:7\ndata: /data/../etc\n":                                      "data:",
	} {
		if _, err := Parse([]byte(content)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want it to say %s", content, err, want)
		}
	}
	for _, name := range []string{"redis", "redis:7.4-alpine", "hiett/serverless-redis-http:0.0.10", "registry.example.com:5050/team/api:1.2", "redis@sha256:" + strings.Repeat("a", 64)} {
		if _, err := Parse([]byte(least + "image: " + name + "\n")); err != nil {
			t.Errorf("%s was refused as an image: %v", name, err)
		}
	}
}

func TestAManifestCanExpectATextWriteAnAddressItsOwnWayAndWaitToBeAskedFor(t *testing.T) {
	m, err := Parse([]byte(`service: shop
build: {dockerfile: Dockerfile}
release: on-request
listens: {port: 3000, health: /shop, expect: Master Shop}
settings:
  REDIS_URL: {from: redis, as: "redis://{address}/0"}
  DATABASE_URL: {secret: db-password, generate: true, as: "postgres://shop:{secret}@db/shop"}
`))
	if err != nil {
		t.Fatal(err)
	}
	if m.Release != OnRequest || m.Listens.Expect != "Master Shop" || m.Settings["REDIS_URL"] != (Setting{From: "redis", As: "redis://{address}/0"}) {
		t.Fatalf("read %+v", m)
	}
	if got := m.Settings["DATABASE_URL"]; got != (Setting{Secret: "db-password", Generate: true, As: "postgres://shop:{secret}@db/shop"}) {
		t.Fatalf("read %+v, want a secret and the value it is a part of", got)
	}
	staged, err := Parse([]byte("service: shop\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 3000}\njobs: {load: {dockerfile: Dockerfile.load, when: after, on: [staging]}}\n"))
	if err != nil || len(staged.Jobs["load"].On) != 1 || staged.Jobs["load"].On[0] != "staging" {
		t.Fatalf("read %+v, %v; want the load test on staging only", staged.Jobs, err)
	}
	tried, err := Parse([]byte("service: shop\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 3000, health: /shop}\ntrial: {rate: 50, for: 30s, on: [staging], slower: 25}\n"))
	if err != nil || tried.Trial == nil || tried.Trial.Seconds() != 30 || tried.Trial.Rate != 50 || tried.Trial.Slower == nil || *tried.Trial.Slower != 25 {
		t.Fatalf("read %+v, %v; want a load test on staging", tried.Trial, err)
	}
	nightly, err := Parse([]byte("service: shop\nbuild: {dockerfile: Dockerfile}\njobs: {digest: {dockerfile: Dockerfile.digest, every: 24h, on: [production]}}\n"))
	if err != nil || nightly.Jobs["digest"].Interval() != 24*time.Hour || nightly.Jobs["digest"].When != "" {
		t.Fatalf("read %+v, %v; want a job that runs every day", nightly.Jobs, err)
	}
	least := "service: shop\nbuild: {dockerfile: Dockerfile}\n"
	for content, want := range map[string]string{
		least + "trial: {on: [staging]}\n":                                                                             "trial:",
		least + "listens: {port: 3000}\ntrial: {rate: 50}\n":                                                           "trial.on",
		least + "listens: {port: 3000}\ntrial: {on: [staging], for: 2h}\n":                                             "trial:",
		least + "jobs: {digest: {dockerfile: Dockerfile.digest, every: 10s}}\n":                                        "jobs.digest.every",
		least + "jobs: {digest: {dockerfile: Dockerfile.digest, every: 24h, when: after}}\n":                           "jobs.digest.every",
		least + "jobs: {digest: {dockerfile: Dockerfile.digest, every: often}}\n":                                      "jobs.digest.every",
		least + "jobs: {digest: {dockerfile: Dockerfile.digest}}\n":                                                    "jobs.digest.when",
		least + "listens: {port: 3000}\njobs: {load: {dockerfile: Dockerfile.load, when: after, on: [Staging One]}}\n": "jobs.load.on",
		least + "listens: {port: 3000, expect: Master Shop}\n":                                                         "listens.expect",
		least + "listens: {port: 3000}\nrelease: sometimes\n":                                                          "release:",
		least + "listens: {port: 3000}\nsettings:\n  X: {value: v, as: \"{address}\"}\n":                               "settings.X.as",
		least + "listens: {port: 3000}\nsettings:\n  X: {from: redis, as: \"redis://\"}\n":                             "settings.X.as",
		least + "listens: {port: 3000}\nsettings:\n  X: {secret: db-password, as: \"postgres://{address}\"}\n":         "settings.X.as",
		least + "listens: {port: 3000}\nsettings:\n  X: {secret: db-password, as: \"a={secret}\\nB={secret}\"}\n":      "settings.X.as",
	} {
		if _, err := Parse([]byte(content)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want it to name %s", content, err, want)
		}
	}
}

func TestAServiceCanAnswerOnNoPortNeedOthersAndBeKnownByAnotherName(t *testing.T) {
	worker, err := Parse([]byte("service: vote-worker\nbuild: {dockerfile: Dockerfile}\nneeds: [vote-db, vote-redis]\n"))
	if err != nil || worker.Listens.Port != 0 || len(worker.Needs) != 2 {
		t.Fatalf("read %+v, %v; want a worker with no port that needs two services", worker, err)
	}
	if written, err := worker.Write(); err != nil || strings.Contains(string(written), "listens") {
		t.Fatalf("written as:\n%s\n%v\nwant nothing about a port it doesn't have", written, err)
	}
	store, err := Parse([]byte("service: vote-db\nimage: postgres:15-alpine\nalias: db\nlistens: {port: 5432}\ndata: /var/lib/postgresql/data\n"))
	if err != nil || store.Alias != "db" {
		t.Fatalf("read %+v, %v; want the store known as db", store, err)
	}
	least := "service: vote-worker\nbuild: {dockerfile: Dockerfile}\n"
	for content, want := range map[string]string{
		least + "listens: {health: /healthz}\n": "listens.health",
		least + "alias: The Store\n":            "alias:",
		least + "needs: [vote-worker]\n":        "needs:",
		least + "needs: [Vote DB]\n":            "needs:",
	} {
		if _, err := Parse([]byte(content)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want it to name %s", content, err, want)
		}
	}
}

func TestALoadTestThatAllowsNoFailureMeansNone(t *testing.T) {
	m, err := Parse([]byte("service: cart\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 7070}\ntrial: {on: [staging], errors: 0, slower: 0}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if m.Trial.Errors == nil || *m.Trial.Errors != 0 || m.Trial.Slower == nil || *m.Trial.Slower != 0 {
		t.Fatalf("trial %+v, want 0 kept as 0 and not taken for the default", m.Trial)
	}
	left, err := Parse([]byte("service: cart\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 7070}\ntrial: {on: [staging]}\n"))
	if err != nil || left.Trial.Errors != nil || left.Trial.Slower != nil {
		t.Fatalf("trial %+v, %v; want what is left out left to the defaults", left.Trial, err)
	}
}

func TestAManifestThatIsNotAFileIsRefusedWithoutReadingIt(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("/dev/zero", filepath.Join(dir, File)); err != nil {
		t.Skip("no /dev/zero to link to:", err)
	}
	if _, err := Find(os.DirFS(dir)); err == nil || !strings.Contains(err.Error(), "isn't a file") {
		t.Fatalf("got %v, want a link to /dev/zero refused", err)
	}
}

func TestAJobIsAnImageOfItsOwnOrTheServicesOwnRunAnotherWay(t *testing.T) {
	least := "service: cart\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 7070}\n"
	m, err := Parse([]byte(least + "jobs: {migrate: {command: [cart, migrate], when: before}}\n"))
	if err != nil || len(m.Jobs["migrate"].Command) != 2 {
		t.Fatalf("a job of the service's own image was read as %+v, %v", m.Jobs, err)
	}
	for _, both := range []string{"jobs: {migrate: {when: before}}\n", "jobs: {migrate: {dockerfile: Dockerfile.migrate, command: [cart, migrate], when: before}}\n"} {
		if _, err := Parse([]byte(least + both)); err == nil || !strings.Contains(err.Error(), "either the Dockerfile") {
			t.Errorf("%q: got %v, want a job that is neither or both refused", both, err)
		}
	}
	// It names no Dockerfile, so there is none to find in the repository.
	repo := fstest.MapFS{"ras.yaml": file(least + "jobs: {migrate: {command: [cart, migrate], when: before}}\n"), "Dockerfile": file("FROM scratch\n")}
	if _, err := Find(repo); err != nil {
		t.Fatalf("a job of the service's own image made the repository unreadable: %v", err)
	}
}
