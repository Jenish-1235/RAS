package manifest

import (
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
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
	if err != nil || again.Service != "cart" || again.Checks["test"].Image != m.Checks["test"].Image || again.Jobs["migrate"] != m.Jobs["migrate"] {
		t.Fatalf("written and read back: %+v, %v\n%s", again, err, written)
	}
}

func TestAManifestThatCannotBeFollowedSaysWhichLineOfItIsWrong(t *testing.T) {
	least := "service: cart\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 7070}\n"
	if _, err := Parse([]byte(least)); err != nil {
		t.Fatalf("the least a manifest can say was refused: %v", err)
	}
	for content, want := range map[string]string{
		"service: Cart Service\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 1}\n":             "service:",
		"service: cart\nlistens: {port: 7070}\n":                                                   "build.dockerfile",
		"service: cart\nbuild: {dockerfile: Dockerfile}\n":                                         "listens.port",
		least + "replicas: 3\n":                                                                    "replicas",
		"service: cart\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 7070, health: healthz}\n": "listens.health",
		least + "checks: {test: {image: golang}}\n":                                                "checks.test",
		least + "checks: {test: {image: golang, run: [go test], beside: [{name: db}]}}\n":          "checks.test.beside",
		least + "jobs: {migrate: {dockerfile: Dockerfile.migrate}}\n":                              "jobs.migrate.when",
		least + "jobs: {migrate: {when: before}}\n":                                                "jobs.migrate",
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

	// A push touches a service through its own folder or the folder it is built from.
	names := func(services []Located) string {
		var out []string
		for _, s := range services {
			out = append(out, s.Service)
		}
		return strings.Join(out, ",")
	}
	// Mail is built from the whole repository, so every change touches it.
	for changed, want := range map[string]string{"src/cart/main.cs": "mail,cart", "docker/mail.Dockerfile": "mail", "README.md": "mail"} {
		if got := names(Touched(found, []string{changed})); got != want {
			t.Errorf("a change to %s touches %q, want %q", changed, got, want)
		}
	}
	if got := names(Touched(found, nil)); got != "mail,cart" {
		t.Errorf("a push that can't be told apart touches %q, want every service", got)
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
	m, err := Parse([]byte(least + "settings:\n  PORT: 7070\n  LOG_LEVEL: info\n  REDIS_ADDR: {from: redis}\n  API_KEY: {secret: true}\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Setting{"PORT": {Value: "7070"}, "LOG_LEVEL": {Value: "info"}, "REDIS_ADDR": {From: "redis"}, "API_KEY": {Secret: true}}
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
		"  REDIS_ADDR: {form: redis}\n":               "has no \"form\"",
		"  REDIS_ADDR: {from: redis, secret: true}\n": "settings.REDIS_ADDR: it is one thing",
		"  REDIS_ADDR: {from: Redis Cart}\n":          "settings.REDIS_ADDR.from",
		"  redis addr: x\n":                           "settings.redis addr",
		"  REDIS_ADDR: [a, b]\n":                      "a setting is a value",
	} {
		if _, err := Parse([]byte(least + "settings:\n" + settings)); err == nil || !strings.Contains(err.Error(), fault) {
			t.Errorf("%q: got %v, want it to say %s", settings, err, fault)
		}
	}
}
