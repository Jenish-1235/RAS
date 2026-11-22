package plan

import (
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Jenish-1235/ras/internal/manifest"
)

// files makes a repository from each file's path and text.
func files(texts map[string]string) fstest.MapFS {
	repo := fstest.MapFS{}
	for name, text := range texts {
		repo[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return repo
}

// byService returns a repository's drafts by the service each describes.
func byService(t *testing.T, repo fstest.MapFS, name string) map[string]Draft {
	t.Helper()
	drafts := map[string]Draft{}
	all, _ := Drafts(repo, name)
	for _, d := range all {
		drafts[d.Manifest.Service] = d
	}
	return drafts
}

const shop = `
services:
  app:
    build: .
    ports: ["${APP_PORT:-3000}:3000"]
    environment:
      CACHE_URL: redis://cache:6379
      DATABASE_URL: postgres://shop:${DB_PASSWORD:-shop}@db/shop
      ORIGIN: ${ORIGIN:-http://localhost:${APP_PORT:-3000}}
      REGION: ${REGION}
      SESSION_SECRET: ${SESSION_SECRET:-dev-only}
      STRIPE_API_KEY: ${STRIPE_API_KEY:?set it}
    depends_on:
      db: {condition: service_healthy}
      cache: {condition: service_started}
    healthcheck:
      test: ["CMD", "wget", "-qO-", "http://127.0.0.1:3000/healthz"]
    volumes: [".:/app"]
  worker:
    build: {context: ./worker, target: dev}
    command: ["node", "worker.js"]
    depends_on: [cache]
  cache:
    image: redis:7.4-alpine
    command: redis-server --appendonly yes
    volumes: ["cache-data:/data"]
  db:
    image: postgres:${PG:-16}
    environment:
      - POSTGRES_PASSWORD=${DB_PASSWORD:-shop}
      - POSTGRES_INITDB_ARGS_KEY=written-out
    volumes:
      - type: volume
        source: db-data
        target: /var/lib/postgresql/data
  seed:
    build: ./seed
    profiles: ["seed"]
`

func TestDraftsFollowAComposeFile(t *testing.T) {
	drafts := byService(t, files(map[string]string{
		"compose.yaml":      shop,
		".env":              "REGION=eu\n# a comment\n",
		"Dockerfile":        "FROM node\nEXPOSE 3000\n",
		"worker/Dockerfile": "FROM node\n",
		"seed/Dockerfile":   "FROM node\n",
	}), "shop")
	if len(drafts) != 4 || drafts["shop-seed"].Dir != "" {
		t.Fatalf("drafted %d services, want the four that run without a profile", len(drafts))
	}

	app := drafts["shop"]
	m := app.Manifest
	if app.File() != "ras.yaml" || m.Alias != "app" || m.Build.Dockerfile != "Dockerfile" || m.Build.Context != "" {
		t.Fatalf("the service built from the root is %s in %s, built %+v", m.Service, app.File(), m.Build)
	}
	if m.Listens.Port != 3000 || m.Listens.Health != "/healthz" {
		t.Errorf("it listens %+v, want the port published and the path its health check asks", m.Listens)
	}
	if got := strings.Join(m.Needs, " "); got != "shop-cache shop-db" {
		t.Errorf("it needs %q, want what it depends on, as RAS calls them", got)
	}
	want := map[string]manifest.Setting{
		"CACHE_URL":      {Value: "redis://cache:6379"},
		"DATABASE_URL":   {Secret: "db-password", Generate: true, As: "postgres://shop:{secret}@db/shop"},
		"ORIGIN":         {Value: "http://localhost:3000"},
		"SESSION_SECRET": {Secret: "session-secret", Generate: true},
		"STRIPE_API_KEY": {Secret: "stripe-api-key"},
	}
	for key, setting := range want {
		if m.Settings[key] != setting {
			t.Errorf("settings.%s = %+v, want %+v", key, m.Settings[key], setting)
		}
	}
	if asks := strings.Join(app.Asked(), "\n"); strings.Contains(asks, "mounts") {
		t.Errorf("asks:\n%s\nwant nothing asked about its own code being mounted", asks)
	}
	// What .env says is a developer's, and the draft is committed.
	if _, kept := m.Settings["REGION"]; kept || !strings.Contains(strings.Join(app.Asked(), "\n"), "settings.REGION: compose.yaml takes REGION from the .env file") {
		t.Errorf("REGION is %+v and asks are %v, want it asked for and never copied from .env", m.Settings["REGION"], app.Asked())
	}

	worker := drafts["shop-worker"].Manifest
	if drafts["shop-worker"].File() != "worker/ras.yaml" || worker.Listens.Port != 0 || strings.Join(worker.Command, " ") != "node worker.js" {
		t.Errorf("the worker is %+v in %s, want its own folder, no port and its command", worker, drafts["shop-worker"].File())
	}

	cache := drafts["shop-cache"].Manifest
	if drafts["shop-cache"].File() != "ras/cache/ras.yaml" || cache.Image != "redis:7.4-alpine" || cache.Listens.Port != 6379 || cache.Data != "/data" {
		t.Errorf("the cache is %+v in %s", cache, drafts["shop-cache"].File())
	}
	if strings.Join(cache.Command, " ") != "redis-server --appendonly yes" {
		t.Errorf("its command is %q, want the line as words", cache.Command)
	}

	db := drafts["shop-db"]
	if db.Manifest.Image != "postgres:16" || db.Manifest.Listens.Port != 5432 || db.Manifest.Data != "/var/lib/postgresql/data" {
		t.Errorf("the database is %+v", db.Manifest)
	}
	if got := db.Manifest.Settings["POSTGRES_PASSWORD"]; got != (manifest.Setting{Secret: "db-password", Generate: true}) {
		t.Errorf("its password is %+v, want the secret the app's address holds too", got)
	}
	if asks := strings.Join(db.Asked(), "\n"); !strings.Contains(asks, "settings.POSTGRES_INITDB_ARGS_KEY") {
		t.Errorf("asks:\n%s\nwant a secret written out in the file pointed at", asks)
	}

	for service, d := range drafts {
		raw, err := d.Manifest.Write()
		if err != nil {
			t.Fatalf("%s: %v", service, err)
		}
		if _, err := manifest.Parse(raw); err != nil {
			t.Errorf("the draft of %s can't be followed: %v\n%s", service, err, raw)
		}
	}
}

func TestServicesBuiltFromOneFolderEachGetTheirOwnManifest(t *testing.T) {
	drafts := byService(t, files(map[string]string{
		"docker-compose.yml": `
services:
  cart:
    build: {context: ./, dockerfile: "${CART_DOCKERFILE}"}
    expose: ["7070"]
  mail:
    build: {context: ., dockerfile: src/mail/Dockerfile}
  web:
    build: {context: rails}
  sidekiq:
    build: {context: rails}
    command: bundle exec sidekiq
`,
		".env":                "CART_DOCKERFILE=./src/cart/Dockerfile\n",
		"src/cart/Dockerfile": "FROM scratch\n",
		"src/cart/go.mod":     "module example.com/cart\n\ngo 1.26\n",
		"src/mail/Dockerfile": "FROM scratch\nEXPOSE 6060\n",
		"rails/Dockerfile":    "FROM ruby\nEXPOSE 3000\n",
	}), "shop")

	cart := drafts["shop-cart"]
	if cart.File() != "src/cart/ras.yaml" || cart.Manifest.Build != (manifest.Build{Dockerfile: "Dockerfile", Context: "../.."}) {
		t.Errorf("cart is in %s, built %+v, want beside its Dockerfile, reading the root", cart.File(), cart.Manifest.Build)
	}
	if cart.Manifest.Listens.Port != 7070 || cart.Manifest.Checks["lint"].Image == "" {
		t.Errorf("cart is %+v, want the port exposed and the checks of its own code", cart.Manifest)
	}
	if mail := drafts["shop-mail"].Manifest; mail.Listens.Port != 6060 {
		t.Errorf("mail listens on %d, want what its Dockerfile exposes", mail.Listens.Port)
	}
	for _, service := range []string{"web", "sidekiq"} {
		d := drafts["shop-"+service]
		if d.File() != "ras/"+service+"/ras.yaml" || d.Manifest.Build != (manifest.Build{Dockerfile: "../../rails/Dockerfile", Context: "../../rails"}) {
			t.Errorf("%s is in %s, built %+v, want a folder apart that points at the build they share", service, d.File(), d.Manifest.Build)
		}
		if d.Manifest.Checks != nil {
			t.Errorf("%s has checks %+v, want none: its code is another's too", service, d.Manifest.Checks)
		}
	}
}

func TestAComposeDraftAsksForWhatTheFileCantSay(t *testing.T) {
	drafts := byService(t, files(map[string]string{
		"compose.yml": `
services:
  api_server:
    build: ../elsewhere
    command: sh -c "migrate && serve"
    env_file: .env.production
    environment:
      - REGION
      - DSN=postgres://${DB_HOST}/app
    volumes: ["./config.yml:/etc/app.yml", "one:/a", "two:/b"]
  bridge:
    image: ${BRIDGE_IMAGE}
`}), "an-unusually-long-repository-name")

	api := drafts["an-unusually-long-repository-name-api-server"]
	asks := strings.Join(api.Asked(), "\n")
	for _, want := range []string{
		"service:", "alias:", "build: compose.yml builds it from ../elsewhere/Dockerfile",
		"command:", "settings.REGION:", "settings.DSN:", "env_file", "mounts ./config.yml", "data: compose.yml keeps /b as well as /a",
	} {
		if !strings.Contains(asks, want) {
			t.Errorf("asks:\n%s\nwant %q asked", asks, want)
		}
	}
	if len(api.Manifest.Settings) != 0 || api.Manifest.Command != nil {
		t.Errorf("drafted %+v, want nothing filled in for what was asked", api.Manifest)
	}
	bridge := strings.Join(drafts["an-unusually-long-repository-name-bridge"].Asked(), "\n")
	if !strings.Contains(bridge, "image:") || !strings.Contains(bridge, "listens.port:") {
		t.Errorf("asks:\n%s\nwant its image and its port asked", bridge)
	}
}

func TestAPortComesFromWhereTheOtherServicesCallIt(t *testing.T) {
	drafts := byService(t, files(map[string]string{
		"compose.yaml": `
services:
  app:
    image: example/app:1
    environment:
      BRIDGE_URL: http://redis-http:80
      REDIS_URL: redis://redis:6380
  redis:
    image: example/redis-fork:2
  redis-http:
    image: example/bridge:3
`}), "shop")
	if got := drafts["shop-redis"].Manifest.Listens.Port; got != 6380 {
		t.Errorf("redis listens on %d, want 6380", got)
	}
	if got := drafts["shop-redis-http"].Manifest.Listens.Port; got != 80 {
		t.Errorf("the bridge listens on %d, want 80", got)
	}
}

func TestAComposeFileThatCantBeReadCountsAsAbsent(t *testing.T) {
	drafts, _ := Drafts(files(map[string]string{
		"compose.yaml": "services: [not, a, map",
		"Dockerfile":   "FROM scratch\nEXPOSE 8080\n",
	}), "api")
	if len(drafts) != 1 || drafts[0].Manifest.Service != "api" || drafts[0].Manifest.Listens.Port != 8080 {
		t.Fatalf("drafts = %+v, want the one its Dockerfile describes", drafts)
	}
}

func TestAComposeServiceThatHasAManifestGetsNoDraft(t *testing.T) {
	drafts, _ := Drafts(files(map[string]string{
		"compose.yaml":     "services:\n  db:\n    image: postgres:16\n  api:\n    build: ./api\n",
		"api/Dockerfile":   "FROM scratch\n",
		"ras/db/ras.yaml":  "service: shop-db\nimage: postgres:16\n",
		"unrelated/go.mod": "module x\n",
	}), "shop")
	if len(drafts) != 1 || drafts[0].Manifest.Service != "shop-api" {
		t.Fatalf("drafts = %+v, want only the service with no manifest", drafts)
	}
}

func TestADraftHoldsNothingFromTheDotEnvFile(t *testing.T) {
	password := "example-only-pass"
	drafts := byService(t, files(map[string]string{
		"compose.yaml": "services:\n  app:\n    build: .\n    environment:\n      DATABASE_URL: ${DATABASE_URL}\n      LOG_LEVEL: ${LOG_LEVEL:-info}\n",
		".env":         "DATABASE_URL=postgres://admin:" + password + "@db:5432/app\nLOG_LEVEL=debug\n",
		"Dockerfile":   "FROM alpine\nEXPOSE 8080\n",
	}), "shop")
	app := drafts["shop"]
	written, err := app.Manifest.Write()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(written), password) || strings.Contains(string(written), "debug") {
		t.Fatalf("the draft holds what .env says:\n%s", written)
	}
	if asks := strings.Join(app.Asked(), "\n"); !strings.Contains(asks, "settings.DATABASE_URL:") || !strings.Contains(asks, "settings.LOG_LEVEL:") {
		t.Fatalf("asks:\n%s\nwant both settings .env gives asked for", asks)
	}
}

func TestNoDraftLandsOutsideTheRepository(t *testing.T) {
	drafts, _ := Drafts(files(map[string]string{
		"compose.yaml": "services:\n  ../../escape:\n    image: redis:7\n  app:\n    build: ../elsewhere\n",
		"Dockerfile":   "FROM alpine\n",
	}), "shop")
	for _, d := range drafts {
		if !fs.ValidPath(d.File()) {
			t.Fatalf("a draft would be written at %s", d.File())
		}
		// The Dockerfile at the root, which no Compose service builds, is
		// drafted and asked about rather than ignored.
		if d.Manifest.Service == "shop" && strings.Contains(strings.Join(d.Asked(), "\n"), "service: no Compose service builds .") {
			continue
		}
		if d.Manifest.Service != "shop-app" {
			t.Fatalf("drafted %s, want nothing from a name Compose itself refuses", d.Manifest.Service)
		}
		if !strings.Contains(strings.Join(d.Asked(), "\n"), "which this repository doesn't hold") {
			t.Fatalf("asks %v, want the build outside the repository asked about", d.Asked())
		}
	}
}

func TestAFileThatNeverEndsIsNotRead(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("/dev/zero", filepath.Join(dir, "compose.yaml")); err != nil {
		t.Skip("no /dev/zero to link to:", err)
	}
	if got := read(os.DirFS(dir), "compose.yaml"); got != "" {
		t.Fatalf("read %d bytes from a link to /dev/zero, want none", len(got))
	}
}

func TestComposeIsReadAsComposeReadsIt(t *testing.T) {
	drafts := byService(t, files(map[string]string{
		"compose.yaml": `services:
  api:
    build: {context: ., dockerfile: docker/Dockerfile.api}
    command: ["uvicorn", "app:app", "--port", "${PORT:-8000}"]
    healthcheck: {test: ["CMD", "curl", "-f", "http://localhost:9901/ready"]}
    ports: ["8000:8000"]
  worker:
    build: {context: ., dockerfile: docker/Dockerfile.worker}
    command: ["work", "--queue", "${QUEUE}"]
    volumes:
      - type: tmpfs
        target: /tmp/cache
  cache:
    image: redis:${TAG:-7.4}
    volumes: ["cachedata:/data/", "/scratch"]
  proxy:
    image: ${PROXY_IMAGE:-${FALLBACK_IMAGE}}
`,
		".env":                     "TAG=\nPROXY_IMAGE=caddy:2\nQUEUE=jobs\n",
		"docker/Dockerfile.api":    "FROM python\nEXPOSE 8000\n",
		"docker/Dockerfile.worker": "FROM python\n",
	}), "shop")

	api, worker, cache, proxy := drafts["shop-api"], drafts["shop-worker"], drafts["shop-cache"], drafts["shop-proxy"]
	if api.File() == worker.File() {
		t.Fatalf("two services built from side-by-side Dockerfiles are both drafted at %s", api.File())
	}
	if got := strings.Join(api.Manifest.Command, " "); got != "uvicorn app:app --port 8000" {
		t.Errorf("api starts with %q, want the default filled in: no shell fills a list", got)
	}
	if api.Manifest.Listens.Health != "" {
		t.Errorf("api's health is %q, taken from a check of another port", api.Manifest.Listens.Health)
	}
	if worker.Manifest.Command != nil || !strings.Contains(strings.Join(worker.Asked(), "\n"), "QUEUE") {
		t.Errorf("worker starts with %q and asks %v, want a word only .env fills asked for", worker.Manifest.Command, worker.Asked())
	}
	if worker.Manifest.Data != "" || cache.Manifest.Data != "/data" {
		t.Errorf("data is %q for the worker and %q for the cache, want none for scratch space and /data for the volume", worker.Manifest.Data, cache.Manifest.Data)
	}
	if cache.Manifest.Image != "redis:7.4" {
		t.Errorf("the cache runs %q, want the default: a variable set to nothing counts as unset with :-", cache.Manifest.Image)
	}
	if proxy.Manifest.Image != "caddy:2" || strings.Contains(strings.Join(proxy.Asked(), "\n"), "image:") {
		t.Errorf("the proxy runs %q and asks %v, want the variable that is set, and nothing missing", proxy.Manifest.Image, proxy.Asked())
	}
}

func TestACheckNameIsAlwaysOneAManifestTakes(t *testing.T) {
	drafts, _ := Drafts(files(map[string]string{
		"Dockerfile":             "FROM node\nEXPOSE 3000\n",
		"package.json":           `{"scripts": {"test": "jest"}}`,
		"app.csproj":             "<Project Sdk=\"Microsoft.NET.Sdk\"></Project>",
		"tests/app.tests.csproj": "<Project Sdk=\"Microsoft.NET.Sdk\"></Project>",
	}), "shop")
	for _, d := range drafts {
		raw, err := d.Manifest.Write()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := manifest.Parse(raw); err != nil && strings.Contains(err.Error(), "checks.") {
			t.Fatalf("the draft's checks can't be followed: %v\n%s", err, raw)
		}
		if _, ok := d.Manifest.Checks["net-test"]; !ok {
			t.Fatalf("checks are %v, want the .NET test named net-test", slices.Collect(maps.Keys(d.Manifest.Checks)))
		}
	}
}

func TestAComposeFileIsFoundWhereverItIsKept(t *testing.T) {
	local := `services:
  postgres:
    image: postgres:16-alpine
    volumes: ["pgdata:/var/lib/postgresql/data"]
  control:
    build: {context: ../.., dockerfile: deploy/Dockerfile}
    ports: ["127.0.0.1:8080:8080"]
    environment:
      DATABASE_URL: ${DATABASE_URL:-postgres://app:app@postgres:5432/app}
`
	repo := files(map[string]string{
		"deploy/Dockerfile":                 "FROM golang\nEXPOSE 8080\n",
		"deploy/local/docker-compose.yml":   local,
		"e2e/compose.yaml":                  "services:\n  runner:\n    image: alpine:3\n",
		"vendor/lib/compose.yaml":           "services:\n  nothing:\n    image: alpine:3\n",
		"deploy/local/compose.override.yml": "services:\n  control:\n    environment: {DEBUG: \"1\"}\n",
	})
	drafts := byService(t, repo, "app")
	control, ok := drafts["app"] // built from the repository's root, so named after it
	if !ok || drafts["app-postgres"].Manifest.Image != "postgres:16-alpine" {
		t.Fatalf("drafted %v, want the services of the Compose file kept in deploy/local", slices.Collect(maps.Keys(drafts)))
	}
	if built := path.Join(control.Dir, control.Manifest.Build.Dockerfile); built != "deploy/Dockerfile" || control.Manifest.Listens.Port != 8080 {
		t.Errorf("control is built from %s and listens on %d, want the paths read from the Compose file's own folder", built, control.Manifest.Listens.Port)
	}
	asks := strings.Join(control.Asked(), "\n")
	if !strings.Contains(asks, "RAS read deploy/local/docker-compose.yml. e2e/compose.yaml is Compose too") || strings.Contains(asks, "vendor") || strings.Contains(asks, "override") {
		t.Errorf("asks:\n%s\nwant the other Compose file named, and nothing from vendor or an override", asks)
	}

	// One for production is preferred to one for a developer's machine.
	repo["deploy/prod/compose.yaml"] = &fstest.MapFile{Data: []byte("services:\n  web:\n    image: nginx:1.27\n    ports: [\"80:80\"]\n")}
	if _, ok := byService(t, repo, "app")["app-web"]; !ok {
		t.Error("the Compose file for production was passed over")
	}
}

func TestAServiceThatRunsOnceWithAnothersBuildIsAJobOfIt(t *testing.T) {
	drafts := byService(t, files(map[string]string{
		"compose.yaml": `services:
  db:
    image: postgres:16-alpine
    volumes: ["data:/var/lib/postgresql/data"]
  migrate:
    build: .
    command: ["app", "migrate"]
    environment: {DATABASE_URL: "postgres://app@db/app", MIGRATE_LOCK: "1"}
    depends_on: {db: {condition: service_healthy}}
    restart: "no"
  app:
    build: .
    ports: ["8080:8080"]
    environment: {DATABASE_URL: "postgres://app@db/app"}
    depends_on: {migrate: {condition: service_completed_successfully}}
`,
		"Dockerfile": "FROM golang\nEXPOSE 8080\n",
	}), "shop")
	if _, drafted := drafts["shop-migrate"]; drafted || len(drafts) != 2 {
		t.Fatalf("drafted %v, want the app and its database, and the migration no service of its own", slices.Collect(maps.Keys(drafts)))
	}
	app := drafts["shop"] // now the only service built from the root
	job := app.Manifest.Jobs["migrate"]
	if strings.Join(job.Command, " ") != "app migrate" || job.When != manifest.Before || job.Dockerfile != "" {
		t.Fatalf("the migration is %+v, want the app's own image run with its command before traffic", job)
	}
	if !slices.Contains(app.Manifest.Needs, "shop-db") {
		t.Errorf("the app needs %v, want the database its migration needs", app.Manifest.Needs)
	}
	if !strings.Contains(strings.Join(app.Asked(), "\n"), "jobs.migrate: compose.yaml gives it MIGRATE_LOCK") {
		t.Errorf("asks %v, want the setting only the migration has asked about", app.Asked())
	}
}

func TestAMigrationWithADockerfileOfItsOwnIsAJobBuiltFromIt(t *testing.T) {
	drafts := byService(t, files(map[string]string{
		"deploy/local/compose.yaml": `services:
  postgres:
    image: postgres:16-alpine
    volumes: ["data:/var/lib/postgresql/data"]
  migrate:
    build: {context: ../.., dockerfile: deploy/Dockerfile.migrate}
    depends_on: {postgres: {condition: service_healthy}}
    restart: "no"
  app:
    build: {context: ../.., dockerfile: deploy/Dockerfile}
    ports: ["8080:8080"]
    depends_on: {migrate: {condition: service_completed_successfully}}
`,
		"deploy/Dockerfile":         "FROM golang\nEXPOSE 8080\n",
		"deploy/Dockerfile.migrate": "FROM golang\n",
	}), "shop")
	if _, drafted := drafts["shop-migrate"]; drafted {
		t.Fatalf("drafted %v, want the migration a job, not a service", slices.Collect(maps.Keys(drafts)))
	}
	app := drafts["shop"]
	job := app.Manifest.Jobs["migrate"]
	if path.Join(app.Dir, job.Dockerfile) != "deploy/Dockerfile.migrate" || job.Command != nil || job.When != manifest.Before || !slices.Contains(app.Manifest.Needs, "shop-postgres") {
		t.Fatalf("the migration is %+v and the app needs %v, want a job built from its own Dockerfile before traffic, and the database needed", job, app.Manifest.Needs)
	}
}

func TestAComposeServicePublishedOnPort80IsTheWayInFromOutside(t *testing.T) {
	drafts := byService(t, files(map[string]string{
		"compose.yaml": `services:
  web:
    build: ./web
    ports: ["80:8080"]
  admin:
    build: ./admin
    ports: ["127.0.0.1:80:9000"]
  api:
    build: ./api
    ports: [{target: 3000, published: 3000}]
  tls:
    build: ./tls
    ports: ["443:8443"]
`,
		"web/Dockerfile": "FROM scratch\n", "admin/Dockerfile": "FROM scratch\n", "api/Dockerfile": "FROM scratch\n", "tls/Dockerfile": "FROM scratch\n",
	}), "shop")
	// web on 80 and api on 3000 are both reached from outside: which one
	// people open is asked, never guessed.
	for _, name := range []string{"shop-web", "shop-api"} {
		if d := drafts[name]; d.Manifest.Listens.Public || !strings.Contains(strings.Join(d.Asked(), "\n"), "listens.public: shop-api, shop-web are each reached from outside") {
			t.Errorf("%s listens %+v asking %v, want it asked which one is the way in", name, d.Manifest.Listens, d.Asked())
		}
	}
	// What answers on 443 speaks TLS, and the way in is plain HTTP on 80;
	// what is published only on the machine itself is for the developer.
	for _, name := range []string{"shop-admin", "shop-tls"} {
		if d := drafts[name]; d.Manifest.Listens.Public || strings.Contains(strings.Join(d.Asked(), "\n"), "listens.public") {
			t.Errorf("%s is offered as the way in, but it is published only on the machine itself or on a port people don't open", name)
		}
	}
	alone := byService(t, files(map[string]string{"compose.yaml": "services:\n  web:\n    build: ./web\n    ports: [\"80:8080\"]\n", "web/Dockerfile": "FROM scratch\n"}), "shop")
	if web := alone["shop-web"].Manifest.Listens; !web.Public || web.Port != 8080 {
		t.Errorf("web listens %+v, want the one service on port 80 the way in", web)
	}
	if api := drafts["shop-api"].Manifest.Listens; api.Port != 3000 {
		t.Errorf("api listens on %d, want the port its long form names", api.Port)
	}
}

func TestWhatComposePublishesOnAnotherPortIsAskedAboutNotDropped(t *testing.T) {
	// The voting app: two pages, on 8080 and 8081, and a database published
	// for a developer, which is never the way in.
	vote := byService(t, files(map[string]string{
		"compose.yaml":    "services:\n  vote:\n    build: ./vote\n    ports: [\"8080:80\"]\n  result:\n    build: ./result\n    ports: [\"8081:80\"]\n  db:\n    image: postgres:15-alpine\n    ports: [\"5432:5432\"]\n",
		"vote/Dockerfile": "FROM scratch\n", "result/Dockerfile": "FROM scratch\n",
	}), "polls")
	q := question(t, vote["polls-vote"], "listens.public")
	if !strings.Contains(q.Text, "polls-result, polls-vote are each reached from outside") || len(q.Choices) != 3 {
		t.Fatalf("asked %q with %d choices, want which of the two pages people open, or neither", q.Text, len(q.Choices))
	}
	if d := vote["polls-db"]; strings.Contains(strings.Join(d.Asked(), "\n"), "listens.public") || strings.Contains(strings.Join(d.Asked(), "\n"), "listens.health") {
		t.Errorf("the database is asked %v, want it never offered as the way in nor asked for a page", d.Asked())
	}

	// Uptime Kuma: one service on 3001, keeping its database in a folder of
	// the machine the repository doesn't hold.
	kuma := byService(t, files(map[string]string{
		"compose.yaml":       "services:\n  kuma:\n    image: louislam/uptime-kuma:2\n    ports: [\"3001:3001\"]\n    volumes: [\"./data:/app/data\", \"./conf:/app/conf\"]\n",
		"conf/settings.json": "{}\n",
	}), "monitor")["monitor-kuma"]
	wayIn := question(t, kuma, "listens.public")
	if !strings.Contains(wayIn.Text, "monitor-kuma is published on port 3001") || wayIn.Choices[0].Answer != "yes, people open it" {
		t.Fatalf("asked %q, want whether the one service on 3001 is the way in", wayIn.Text)
	}
	data := question(t, kuma, "data")
	if !strings.Contains(data.Text, "./data from the machine into /app/data") || kuma.Manifest.Data != "" {
		t.Fatalf("asked %q with data %q, want the folder asked about and not assumed", data.Text, kuma.Manifest.Data)
	}
	// ./conf is in the repository: files it reads, so it is asked as before.
	if !strings.Contains(strings.Join(kuma.Asked(), "\n"), "mounts ./conf from where Compose runs") {
		t.Errorf("asks %v, want a folder the repository holds told to go into the image", kuma.Asked())
	}
	all := []Draft{kuma}
	wayIn.Choices[0].Apply(all)
	data.Choices[0].Apply(all)
	if !all[0].Manifest.Listens.Public || all[0].Manifest.Data != "/app/data" {
		t.Fatalf("after the answers it listens %+v and keeps %q, want the way in keeping /app/data", all[0].Manifest.Listens, all[0].Manifest.Data)
	}
	health := question(t, kuma, "listens.health")
	if err := health.Give(all, "setup"); err == nil {
		t.Fatal("a health path without its / was taken")
	}
	if err := health.Give(all, "/api/status"); err != nil || all[0].Manifest.Listens.Health != "/api/status" {
		t.Fatalf("got %v and health %q, want /api/status taken", err, all[0].Manifest.Listens.Health)
	}
}

// question is the one question of a draft about key.
func question(t *testing.T, d Draft, key string) Question {
	t.Helper()
	for _, q := range d.Asks {
		if strings.HasPrefix(q.Text, key+":") || strings.HasPrefix(q.Text, key+" (") {
			return q
		}
	}
	t.Fatalf("%s isn't asked about %s; it asks %v", d.Manifest.Service, key, d.Asked())
	return Question{}
}

func TestHowASecretIsKeptIsAskedOnceAndAnsweredForEveryServiceThatSharesIt(t *testing.T) {
	drafts := byService(t, files(map[string]string{
		"compose.yaml": `services:
  app:
    build: .
    environment:
      DB_PASSWORD: umami
      APP_SECRET: ${APP_SECRET:-replace-me}
  db:
    image: postgres:16
    environment:
      DB_PASSWORD: umami
  audit:
    image: postgres:16
    environment:
      DB_PASSWORD: other
`,
		"Dockerfile": "FROM scratch\n",
	}), "umami")
	shared := question(t, drafts["umami"], "settings.DB_PASSWORD")
	if !strings.Contains(shared.Text, "(umami, umami-db)") || len(shared.Choices) != 3 {
		t.Fatalf("asked %q with %d choices, want one question for both services sharing it, keeping included", shared.Text, len(shared.Choices))
	}
	if apart := question(t, drafts["umami-audit"], "settings.DB_PASSWORD"); apart.Text == shared.Text {
		t.Fatal("a password of the same name but another value is asked together with the shared one")
	}
	fallback := question(t, drafts["umami"], "settings.APP_SECRET")
	if !strings.Contains(fallback.Text, "one machine per stage") || len(fallback.Choices) != 2 || strings.Contains(strings.Join(drafts["umami"].Guessed, "\n"), "APP_SECRET") {
		t.Fatalf("asked %q with %d choices, want a machine-made secret asked about, not guessed", fallback.Text, len(fallback.Choices))
	}

	all := []Draft{drafts["umami"], drafts["umami-db"], drafts["umami-audit"]}
	shared.Choices[1].Apply(all) // a person puts the same value on every machine
	for _, d := range all[:2] {
		if got := d.Manifest.Settings["DB_PASSWORD"]; got != (manifest.Setting{Secret: "db-password"}) {
			t.Errorf("%s has DB_PASSWORD %+v, want the secret a person puts there", d.Manifest.Service, got)
		}
	}
	if got := all[2].Manifest.Settings["DB_PASSWORD"]; got.Value != "other" {
		t.Errorf("audit has DB_PASSWORD %+v, want its own value untouched", got)
	}
}

func TestWhatComposeDoesntBuildIsAskedAboutOrSaidNeverIgnored(t *testing.T) {
	// Umami: Compose runs the published image of the very code here.
	umami := byService(t, files(map[string]string{
		"docker-compose.yml": "services:\n  umami:\n    image: ghcr.io/umami-software/umami:latest\n    ports: [\"3000:3000\"]\n",
		"Dockerfile":         "FROM node:22\nEXPOSE 3000\n",
		"package.json":       `{"scripts": {"test": "jest"}}`,
	}), "umami")["umami"]
	q := question(t, umami, "build")
	if !strings.Contains(q.Text, "this repository has Dockerfile") || q.Choices[0].Answer != "build it from Dockerfile" {
		t.Fatalf("asked %q, want whether to build from the repository's Dockerfile or release the image", q.Text)
	}
	all := []Draft{umami}
	q.Choices[0].Apply(all)
	if m := all[0].Manifest; m.Image != "" || m.Build.Dockerfile != "../../Dockerfile" || m.Build.Context != "../.." || len(m.Checks) == 0 {
		t.Fatalf("after building from it: %+v, want the repository's Dockerfile and its checks", m)
	}
	// Its checks are the repository's, so they run at its root, not in
	// ras/umami where the manifest is.
	for name, c := range all[0].Manifest.Checks {
		if len(c.Run) == 0 || c.Run[0] != "cd ../.." {
			t.Errorf("check %s runs %v, want it to start at the repository's root", name, c.Run)
		}
	}

	// Uptime Kuma: an image named like the repository, and no Dockerfile RAS finds.
	kuma := byService(t, files(map[string]string{
		"compose.yaml":      "services:\n  uptime-kuma:\n    image: louislam/uptime-kuma:2\n",
		"docker/dockerfile": "FROM node:22\n",
	}), "uptime-kuma")["uptime-kuma"]
	if !strings.Contains(strings.Join(kuma.Asked(), "\n"), "a push to this repository changes nothing that runs") {
		t.Errorf("asks %v, want it said that the published image is released, not this code", kuma.Asked())
	}

	// PetClinic: Compose holds only its databases; the app has no Dockerfile.
	_, notes := Drafts(files(map[string]string{
		"docker-compose.yml": "services:\n  mysql:\n    image: mysql:9\n  postgres:\n    image: postgres:18\n",
		"pom.xml":            "<project/>\n",
	}), "spring-petclinic")
	if !strings.Contains(strings.Join(notes, "\n"), "Java code in .: no Compose service builds it") {
		t.Errorf("notes %v, want the app RAS can't build said", notes)
	}

	// A Dockerfile Compose doesn't build is drafted and asked about.
	drafts := byService(t, files(map[string]string{
		"compose.yaml":      "services:\n  web:\n    build: ./web\n",
		"web/Dockerfile":    "FROM scratch\n",
		"worker/Dockerfile": "FROM scratch\n",
	}), "shop")
	extra := question(t, drafts["shop-worker"], "service")
	if !strings.Contains(extra.Text, "no Compose service builds worker") {
		t.Fatalf("asked %q, want whether the worker is a service", extra.Text)
	}
	all = []Draft{drafts["shop-web"], drafts["shop-worker"]}
	extra.Choices[1].Apply(all)
	if !all[0].Wanted() || all[1].Wanted() {
		t.Fatal("leaving the worker out didn't leave only it out")
	}
}

func TestWhatADockerfileSaysIsAskedNotGuessed(t *testing.T) {
	// Gitea: SSH and the web in one EXPOSE, and everything kept in a VOLUME.
	gitea := byService(t, files(map[string]string{
		"Dockerfile": "FROM golang AS build\nEXPOSE 8080\nFROM alpine\nEXPOSE 22 3000/tcp\nVOLUME [\"/data\"]\n",
		"go.mod":     "module code.gitea.io/gitea\n\ngo 1.26\n",
	}), "gitea")["gitea"]
	port := question(t, gitea, "listens.port")
	if gitea.Manifest.Listens.Port != 0 || len(port.Choices) != 2 || port.Choices[0].Answer != "22" || port.Choices[1].Answer != "3000" {
		t.Fatalf("listens on %d, asked %q with %v, want no guess and a choice of 22 or 3000", gitea.Manifest.Listens.Port, port.Text, port.Choices)
	}
	data := question(t, gitea, "data")
	all := []Draft{gitea}
	port.Choices[1].Apply(all)
	data.Choices[0].Apply(all)
	if all[0].Manifest.Listens.Port != 3000 || all[0].Manifest.Data != "/data" {
		t.Fatalf("after the answers: port %d, data %q; want 3000 and /data", all[0].Manifest.Listens.Port, all[0].Manifest.Data)
	}
	// The text a working page shows needs that page first.
	expect := question(t, gitea, "listens.expect")
	if err := expect.Give(all, "Gitea"); err == nil {
		t.Fatal("a health text was taken with no health page")
	}
	if err := question(t, gitea, "listens.health").Give(all, "/api/healthz"); err != nil {
		t.Fatal(err)
	}
	if err := expect.Give(all, "pass"); err != nil || all[0].Manifest.Listens.Expect != "pass" {
		t.Fatalf("got %v and expect %q, want the text taken", err, all[0].Manifest.Listens.Expect)
	}

	// MySQL's config folder, mounted read-only in both of Compose's forms.
	db := byService(t, files(map[string]string{
		"compose.yaml": "services:\n  mysql:\n    image: mysql:9\n    volumes: [\"./conf.d:/etc/mysql/conf.d:ro\", {type: bind, source: ./more, target: /etc/more, read_only: true}]\n",
	}), "clinic")["clinic-mysql"]
	if asked := strings.Join(db.Asked(), "\n"); db.Manifest.Data != "" || strings.Contains(asked, "data:") || strings.Count(asked, "read-only into") != 2 {
		t.Fatalf("data %q, asks %v; want read-only folders never offered as data", db.Manifest.Data, db.Asked())
	}

	// Uptime Kuma: a Dockerfile in another folder builds something else.
	kuma := byService(t, files(map[string]string{
		"compose.yaml":                      "services:\n  uptime-kuma:\n    image: louislam/uptime-kuma:2\n",
		"extra/uptime-kuma-push/Dockerfile": "FROM golang\n",
	}), "uptime-kuma")
	if asked := strings.Join(kuma["uptime-kuma"].Asked(), "\n"); strings.Contains(asked, "build: Compose runs") || !strings.Contains(asked, "found no Dockerfile that builds it") {
		t.Errorf("asks %v, want the push tool's Dockerfile never offered as the app's build", kuma["uptime-kuma"].Asked())
	}
	if _, drafted := kuma["uptime-kuma-push"]; !drafted {
		t.Errorf("drafted %v, want the push tool asked about as a service of its own", keys(kuma))
	}
}

// caseless is a disk that ignores case, as macOS's does by default.
type caseless struct{ fstest.MapFS }

func (c caseless) Open(name string) (fs.File, error) {
	for real := range c.MapFS {
		if strings.EqualFold(real, name) {
			return c.MapFS.Open(real)
		}
	}
	return c.MapFS.Open(name)
}

func (c caseless) Stat(name string) (fs.FileInfo, error) {
	for real := range c.MapFS {
		if strings.EqualFold(real, name) {
			return c.MapFS.Stat(real)
		}
	}
	return c.MapFS.Stat(name)
}

func TestADockerfileIsFoundOnlyByItsRealName(t *testing.T) {
	disk := caseless{files(map[string]string{"docker/dockerfile": "FROM node\n", "package.json": "{}"})}
	if has(disk, "docker/Dockerfile") {
		t.Fatal("docker/dockerfile was taken for docker/Dockerfile, which a Linux runner won't have")
	}
	if !has(disk, "docker/dockerfile") {
		t.Fatal("a file wasn't found by its real name")
	}
}
