package plan

import (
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
	for _, d := range Drafts(repo, name) {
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
		"REGION":         {Value: "eu"},
		"SESSION_SECRET": {Secret: "session-secret", Generate: true},
		"STRIPE_API_KEY": {Secret: "stripe-api-key"},
	}
	for key, setting := range want {
		if m.Settings[key] != setting {
			t.Errorf("settings.%s = %+v, want %+v", key, m.Settings[key], setting)
		}
	}
	if asks := strings.Join(app.Asks, "\n"); strings.Contains(asks, "mounts") {
		t.Errorf("asks:\n%s\nwant nothing asked about its own code being mounted", asks)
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
	if asks := strings.Join(db.Asks, "\n"); !strings.Contains(asks, "settings.POSTGRES_INITDB_ARGS_KEY") {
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
	asks := strings.Join(api.Asks, "\n")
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
	bridge := strings.Join(drafts["an-unusually-long-repository-name-bridge"].Asks, "\n")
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
	drafts := Drafts(files(map[string]string{
		"compose.yaml": "services: [not, a, map",
		"Dockerfile":   "FROM scratch\nEXPOSE 8080\n",
	}), "api")
	if len(drafts) != 1 || drafts[0].Manifest.Service != "api" || drafts[0].Manifest.Listens.Port != 8080 {
		t.Fatalf("drafts = %+v, want the one its Dockerfile describes", drafts)
	}
}

func TestAComposeServiceThatHasAManifestGetsNoDraft(t *testing.T) {
	drafts := Drafts(files(map[string]string{
		"compose.yaml":     "services:\n  db:\n    image: postgres:16\n  api:\n    build: ./api\n",
		"api/Dockerfile":   "FROM scratch\n",
		"ras/db/ras.yaml":  "service: shop-db\nimage: postgres:16\n",
		"unrelated/go.mod": "module x\n",
	}), "shop")
	if len(drafts) != 1 || drafts[0].Manifest.Service != "shop-api" {
		t.Fatalf("drafts = %+v, want only the service with no manifest", drafts)
	}
}
