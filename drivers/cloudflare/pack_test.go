package cloudflare

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// linksConfig is the config of the app RAS is tested with, plus one binding
// of every other kind Pack supports.
const linksConfig = `{
  "$schema": "node_modules/wrangler/config-schema.json",
  "name": "ras-links",
  "main": "src/index.ts",
  "compatibility_date": "2026-11-01",
  "compatibility_flags": ["nodejs_compat"],
  "observability": { "enabled": true },

  // index.html and other files in public/ are served before the Worker runs.
  "assets": { "directory": "./public", "binding": "ASSETS", "html_handling": "auto-trailing-slash", "run_worker_first": ["/api/*"] },

  /* The namespace this Worker's links live in. */
  "kv_namespaces": [{ "binding": "LINKS", "id": "18e7d3f4e90344be9dcd360789f9a20f", "preview_id": "local" }],
  "r2_buckets": [{ "binding": "FILES", "bucket_name": "links-files", "jurisdiction": "eu" }],
  "d1_databases": [{ "binding": "DB", "database_id": "d1-id", "database_name": "links", "migrations_dir": "migrations" }],
  "services": [{ "binding": "AUTH", "service": "auth", "entrypoint": "Sessions" }],
  "version_metadata": { "binding": "VERSION" },
  "triggers": { "crons": ["0 * * * *"], },
  "vars": {
    "BREAK_ERROR_RATE": "0",
    "LIMITS": { "perMinute": 60 },
  },
}`

func linksFiles() map[string]string {
	return map[string]string{
		"dist/index.js":         "export default { fetch() { return new Response('ok') } }",
		"dist/index.js.map":     `{"version":3}`,
		"dist/README.md":        "This folder contains the built output.",
		"public/index.html":     "<h1>links</h1>",
		"public/img/logo.svg":   "<svg/>",
		"public/_headers":       "/*\n  X-Frame-Options: DENY\n",
		"src/index.ts":          "not the bundle",
		"node_modules/x/y.json": "{}",
	}
}

// app writes a Worker's folder: its config and its files.
func app(t *testing.T, config string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files = mapsWith(files, "wrangler.jsonc", config)
	for name, content := range files {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func mapsWith(files map[string]string, name, content string) map[string]string {
	out := map[string]string{name: content}
	for name, content := range files {
		out[name] = content
	}
	return out
}

func pack(t *testing.T, dir string) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := Pack(dir, &out); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// unpack returns an archive's entry names in order, and their content.
func unpack(t *testing.T, archive []byte) (names []string, content map[string]string) {
	t.Helper()
	unzipped, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	content = map[string]string{}
	for entries := tar.NewReader(unzipped); ; {
		header, err := entries.Next()
		if errors.Is(err, io.EOF) {
			return names, content
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(entries)
		if err != nil {
			t.Fatal(err)
		}
		if header.Typeflag != tar.TypeReg || header.Mode != 0o644 || !header.ModTime.Equal(time.Unix(0, 0)) || header.Uname != "" {
			t.Errorf("entry %s has type %c, mode %o, time %s and owner %q: want a plain file with nothing of this machine", header.Name, header.Typeflag, header.Mode, header.ModTime, header.Uname)
		}
		names = append(names, header.Name)
		content[header.Name] = string(body)
	}
}

func TestPackPutsTheManifestModulesAndAssetsInOneArchive(t *testing.T) {
	names, content := unpack(t, pack(t, app(t, linksConfig, linksFiles())))

	wantNames := []string{"worker.json", "modules/index.js", "assets/img/logo.svg", "assets/index.html"}
	if !slices.Equal(names, wantNames) {
		t.Fatalf("entries = %v, want %v", names, wantNames)
	}
	if content["modules/index.js"] != linksFiles()["dist/index.js"] || content["assets/img/logo.svg"] != "<svg/>" {
		t.Errorf("the files in the archive are not the files of the app: %v", content)
	}

	const want = `{
	  "format": 1,
	  "main_module": "index.js",
	  "modules": [{"name": "index.js", "content_type": "application/javascript+module"}],
	  "compatibility_date": "2026-11-01",
	  "compatibility_flags": ["nodejs_compat"],
	  "bindings": [
	    {"name": "BREAK_ERROR_RATE", "type": "plain_text", "text": "0"},
	    {"name": "LIMITS", "type": "json", "json": {"perMinute": 60}},
	    {"name": "LINKS", "type": "kv_namespace", "namespace_id": "18e7d3f4e90344be9dcd360789f9a20f"},
	    {"name": "FILES", "type": "r2_bucket", "bucket_name": "links-files", "jurisdiction": "eu"},
	    {"name": "DB", "type": "d1", "id": "d1-id"},
	    {"name": "AUTH", "type": "service", "service": "auth", "entrypoint": "Sessions"},
	    {"name": "VERSION", "type": "version_metadata"},
	    {"name": "ASSETS", "type": "assets"}
	  ],
	  "observability": {"enabled": true},
	  "crons": ["0 * * * *"],
	  "workers_dev": true,
	  "assets": {"config": {
	    "html_handling": "auto-trailing-slash",
	    "run_worker_first": ["/api/*"],
	    "_headers": "/*\n  X-Frame-Options: DENY\n"
	  }}
	}`
	var got, wanted any
	if err := json.Unmarshal([]byte(content["worker.json"]), &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &wanted); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, wanted) {
		t.Fatalf("worker.json = %s\nwant %s", content["worker.json"], want)
	}
}

func TestPackOfAWorkerWithoutAssetsOrExtrasCarriesOnlyItsModule(t *testing.T) {
	config := `{"name": "plain", "main": "worker.mjs", "compatibility_date": "2026-11-01", "workers_dev": false}`
	names, content := unpack(t, pack(t, app(t, config, map[string]string{"dist/worker.js": "export default {}"})))

	if !slices.Equal(names, []string{"worker.json", "modules/worker.js"}) {
		t.Fatalf("entries = %v, want the manifest and the module", names)
	}
	var m manifest
	if err := json.Unmarshal([]byte(content["worker.json"]), &m); err != nil {
		t.Fatal(err)
	}
	if m.WorkersDev || m.Assets != nil || m.Bindings == nil || len(m.Bindings) != 0 || len(m.Crons) != 0 {
		t.Fatalf("manifest = %+v, want workers.dev off, no assets, no schedules and an empty list of bindings", m)
	}
}

func TestPackGivesTheSameBytesForTheSameBuild(t *testing.T) {
	dir := app(t, linksConfig, linksFiles())
	first := pack(t, dir)

	// A second checkout of the same commit has other times on its files.
	later := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(dir, "public", "index.html"), later, later); err != nil {
		t.Fatal(err)
	}
	if second := pack(t, dir); !bytes.Equal(first, second) {
		t.Fatal("two packs of the same build differ")
	}
	if other := pack(t, app(t, linksConfig, linksFiles())); !bytes.Equal(first, other) {
		t.Fatal("packs of the same build in two folders differ")
	}
}

func TestPackReadsAConfigWithCommentsAndTrailingCommas(t *testing.T) {
	cases := []struct {
		name string
		vars string
		want string
	}{
		{"a line comment ends at the line", "{\n// \"HOME\": \"no\",\n\"HOME\": \"yes\" // why\n}", "yes"},
		{"a block comment can span lines and sit between tokens", "{ /* one\n two */ \"HOME\" /* three */ : /**/ \"yes\" }", "yes"},
		{"a comma before a closing brace is dropped", `{ "HOME": "yes", }`, "yes"},
		{"a comma before a comment and a closing brace is dropped", "{ \"HOME\": \"yes\", // last\n /* really */ }", "yes"},
		{"two slashes inside a string are text", `{ "HOME": "https://example.com/a//b" }`, "https://example.com/a//b"},
		{"a block comment inside a string is text", `{ "HOME": "a /* b */ c" }`, "a /* b */ c"},
		{"an escaped quote does not end the string", `{ "HOME": "say \"hi\" // not a comment" }`, `say "hi" // not a comment`},
		{"a comma and brace inside a string are text", `{ "HOME": ",}" }`, ",}"},
		{"a string ending in a backslash is still a string", `{ "HOME": "C:\\" /* done */ }`, `C:\`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			config := `{"main": "index.js", "compatibility_date": "2026-11-01", "vars": ` + c.vars + `, "compatibility_flags": ["a", "b",], }`
			_, content := unpack(t, pack(t, app(t, config, map[string]string{"dist/index.js": "export default {}"})))
			var m manifest
			if err := json.Unmarshal([]byte(content["worker.json"]), &m); err != nil {
				t.Fatal(err)
			}
			if len(m.Bindings) != 1 || m.Bindings[0]["text"] != c.want || len(m.CompatibilityFlags) != 2 {
				t.Fatalf("bindings = %v and flags = %v, want HOME = %q and two flags", m.Bindings, m.CompatibilityFlags, c.want)
			}
		})
	}
}

func TestPackRefusesWhatItCannotCarry(t *testing.T) {
	const minimal = `"main": "index.js", "compatibility_date": "2026-11-01"`
	bundle := map[string]string{"dist/index.js": "export default {}"}
	withAssets := `{` + minimal + `, "assets": {"directory": "public"}}`
	cases := []struct {
		name   string
		config string
		files  map[string]string
		want   []string
	}{
		{
			"a setting RAS doesn't send is named", `{` + minimal + `, "durable_objects": {"bindings": []}}`, bundle,
			[]string{`"durable_objects"`, "wrangler", "version ID"},
		},
		{"environments are named", `{` + minimal + `, "env": {"staging": {}}}`, bundle, []string{`"env"`}},
		{"routes are named", `{` + minimal + `, "routes": ["example.com/*"]}`, bundle, []string{`"routes"`}},
		{
			"a setting inside assets is named with its place", `{` + minimal + `, "assets": {"directory": "public", "base_path": "/x"}}`, bundle,
			[]string{`"assets.base_path"`, "wrangler"},
		},
		{
			"a setting inside a binding is named with its place", `{` + minimal + `, "services": [{"binding": "A", "service": "a", "props": {}}]}`, bundle,
			[]string{`"services[0].props"`},
		},
		{
			"a setting inside triggers is named with its place", `{` + minimal + `, "triggers": {"crons": [], "queues": []}}`, bundle,
			[]string{`"triggers.queues"`},
		},
		{
			"a namespace wrangler would have to create", `{` + minimal + `, "kv_namespaces": [{"binding": "LINKS"}]}`, bundle,
			[]string{"kv_namespaces[0]", `"id"`},
		},
		{
			"two bindings with one name", `{` + minimal + `, "vars": {"A": "1"}, "kv_namespaces": [{"binding": "A", "id": "x"}]}`, bundle,
			[]string{`"A"`, "twice"},
		},
		{
			"a value Cloudflare doesn't know", `{` + minimal + `, "assets": {"directory": "public", "html_handling": "sometimes"}}`, bundle,
			[]string{"html_handling", "sometimes"},
		},
		{"a config that is not JSON", `{` + minimal, bundle, []string{"wrangler.jsonc"}},
		{"a config without an entry point", `{"compatibility_date": "2026-11-01"}`, bundle, []string{`"main"`}},
		{
			"a folder that was never built", `{` + minimal + `}`,
			map[string]string{"src/index.js": ""},
			[]string{"wrangler deploy --dry-run --outdir dist"},
		},
		{
			"a build without the entry point's module", `{` + minimal + `}`,
			map[string]string{"dist/other.js": ""},
			[]string{"index.js", "wrangler deploy --dry-run --outdir dist"},
		},
		{
			"a file in the bundle that is no module", `{` + minimal + `}`,
			map[string]string{"dist/index.js": "", "dist/data.csv": ""},
			[]string{"dist/data.csv"},
		},
		{
			"an .assetsignore file, which would be ignored", withAssets,
			map[string]string{"dist/index.js": "", "public/.assetsignore": "*.map"},
			[]string{".assetsignore", "wrangler"},
		},
		{
			"server code in the public folder", withAssets,
			map[string]string{"dist/index.js": "", "public/_worker.js": ""},
			[]string{"_worker.js"},
		},
		{"an assets directory that doesn't exist", withAssets, bundle, []string{"public"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := Pack(app(t, c.config, c.files), io.Discard)
			if err == nil {
				t.Fatal("err = nil, want a refusal")
			}
			for _, want := range c.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("err = %v, want it to mention %q", err, want)
				}
			}
		})
	}
}

func TestPackRefusesAnAssetLargerThanCloudflareAllows(t *testing.T) {
	dir := app(t, `{"main": "index.js", "compatibility_date": "2026-11-01", "assets": {"directory": "public"}}`,
		map[string]string{"dist/index.js": "export default {}", "public/video.mp4": ""})
	// Only the size is set, so the file takes no room on disk.
	if err := os.Truncate(filepath.Join(dir, "public", "video.mp4"), maxAssetBytes+1); err != nil {
		t.Fatal(err)
	}
	err := Pack(dir, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "video.mp4") || !strings.Contains(err.Error(), "25 MiB") {
		t.Fatalf("err = %v, want the file and Cloudflare's limit", err)
	}
}

func TestPackRefusesAFolderWithOnlyATOMLConfig(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "wrangler.toml"), []byte(`name = "links"`), 0o600); err != nil {
		t.Fatal(err)
	}
	err := Pack(dir, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "wrangler.jsonc") || !strings.Contains(err.Error(), "version ID") {
		t.Fatalf("err = %v, want the configs RAS reads and what to do instead", err)
	}
}
