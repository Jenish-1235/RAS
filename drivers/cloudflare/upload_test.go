package cloudflare

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Jenish-1235/ras/pkg/driver"
)

var _ driver.Preparer = (*Driver)(nil)

const (
	sessionToken = "session-token"
	scriptPath   = "/accounts/acct/workers/scripts/links"
)

// part is one file of a multipart form as Cloudflare received it.
type part struct {
	contentType string
	content     string
}

// cloudflareFake is Cloudflare's API for one Worker named links, as far as
// Prepare uses it.
type cloudflareFake struct {
	t      *testing.T
	exists bool            // whether the Worker has been created
	live   bool            // whether anything was ever deployed to it
	has    map[string]bool // the asset hashes Cloudflare already holds
	fail   map[string]string

	calls     []string // "METHOD path", in order
	auth      map[string]string
	listed    map[string]map[string]any // the asset session's manifest
	uploaded  map[string]part           // assets, by hash
	metadata  map[string]any            // of the last Worker upload
	modules   map[string]part
	query     string // of the last Worker upload
	subdomain string // the body that set it, and the API date header
	schedules string
	settings  string // the body that patched the Worker's settings
}

func (f *cloudflareFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	call := r.Method + " " + r.URL.Path
	f.calls = append(f.calls, call)
	f.auth[call] = r.Header.Get("Authorization")
	if answer, fails := f.fail[call]; fails {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(answer))
		return
	}

	switch call {
	case "POST " + scriptPath + "/assets-upload-session":
		var body struct {
			Manifest map[string]map[string]any `json:"manifest"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			f.t.Error(err)
		}
		f.listed = body.Manifest
		missing := []string{}
		for _, file := range body.Manifest {
			if hash := file["hash"].(string); !f.has[hash] {
				missing = append(missing, hash)
			}
		}
		slices.Sort(missing)
		if len(missing) == 0 {
			w.Write([]byte(`{"success":true,"result":{"jwt":"completion-from-session","buckets":[]}}`))
			return
		}
		answer, err := json.Marshal(map[string]any{"success": true, "result": map[string]any{"jwt": sessionToken, "buckets": [][]string{missing}}})
		if err != nil {
			f.t.Error(err)
		}
		w.Write(answer)
	case "POST /accounts/acct/workers/assets/upload":
		if r.URL.RawQuery != "base64=true" {
			f.t.Errorf("assets uploaded with the query %q, want base64=true", r.URL.RawQuery)
		}
		for hash, file := range f.form(r) {
			decoded, err := base64.StdEncoding.DecodeString(file.content)
			if err != nil {
				f.t.Errorf("asset %s is not base64: %v", hash, err)
			}
			f.uploaded[hash] = part{file.contentType, string(decoded)}
			f.has[hash] = true
		}
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"success":true,"result":{"jwt":"completion-from-upload"}}`))
	case "POST " + scriptPath + "/versions":
		// As the real API does: uploading a version to a Worker that doesn't
		// exist creates it, with nothing deployed.
		f.worker(r)
		f.exists = true
		w.Write([]byte(`{"success":true,"result":{"id":"` + versionID + `","number":7}}`))
	case "PATCH " + scriptPath + "/script-settings":
		body, _ := io.ReadAll(r.Body)
		f.settings = string(body)
		w.Write([]byte(`{"success":true,"result":{}}`))
	case "POST " + scriptPath + "/subdomain":
		body, _ := io.ReadAll(r.Body)
		f.subdomain = string(body) + " " + r.Header.Get("Cloudflare-Workers-Script-Api-Date")
		w.Write([]byte(`{"success":true,"result":{"enabled":true}}`))
	case "PUT " + scriptPath + "/schedules":
		body, _ := io.ReadAll(r.Body)
		f.schedules = string(body)
		w.Write([]byte(`{"success":true,"result":{"schedules":[]}}`))
	case "GET " + scriptPath + "/deployments":
		switch {
		case !f.exists:
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"success":false,"errors":[{"code":10007,"message":"This Worker does not exist on your account."}]}`))
		case !f.live:
			w.Write([]byte(`{"success":true,"result":{"deployments":[]}}`))
		default:
			w.Write([]byte(`{"success":true,"result":{"deployments":[{"id":"d1","versions":[{"version_id":"live-version","percentage":100}]}]}}`))
		}
	default:
		f.t.Errorf("unexpected call %s", call)
		w.WriteHeader(http.StatusNotFound)
	}
}

// form reads a multipart body's file parts by name.
func (f *cloudflareFake) form(r *http.Request) map[string]part {
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		f.t.Errorf("%s %s: %v", r.Method, r.URL.Path, err)
		return nil
	}
	parts := map[string]part{}
	for name, headers := range r.MultipartForm.File {
		file, err := headers[0].Open()
		if err != nil {
			f.t.Error(err)
			continue
		}
		content, _ := io.ReadAll(file)
		if headers[0].Filename != name {
			f.t.Errorf("part %s has the file name %q, want the same", name, headers[0].Filename)
		}
		parts[name] = part{headers[0].Header.Get("Content-Type"), string(content)}
	}
	return parts
}

// worker records an upload of the Worker: its metadata and its modules.
func (f *cloudflareFake) worker(r *http.Request) {
	f.query = r.URL.RawQuery
	f.modules = f.form(r)
	f.metadata = nil
	if err := json.Unmarshal([]byte(r.FormValue("metadata")), &f.metadata); err != nil {
		f.t.Errorf("metadata is not JSON: %v", err)
	}
}

// cloudflare starts a fake Cloudflare and a driver that talks to it.
func cloudflare(t *testing.T, exists bool, has ...string) (*cloudflareFake, *Driver) {
	t.Helper()
	fake := &cloudflareFake{
		t: t, exists: exists, live: exists, has: map[string]bool{}, fail: map[string]string{},
		auth: map[string]string{}, uploaded: map[string]part{},
	}
	for _, hash := range has {
		fake.has[hash] = true
	}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	d := New("acct", "secret")
	d.base = server.URL
	return fake, d
}

// artifact is a build as RAS hands it to a driver.
func artifact(content []byte) driver.Artifact {
	sum := sha256.Sum256(content)
	return driver.Artifact{
		SHA256: hex.EncodeToString(sum[:]),
		Open:   func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(content)), nil },
	}
}

func links(t *testing.T) driver.Artifact {
	t.Helper()
	return artifact(pack(t, app(t, linksConfig, linksFiles())))
}

var (
	indexHash = assetHash("/index.html", []byte("<h1>links</h1>"))
	logoHash  = assetHash("/img/logo.svg", []byte("<svg/>"))
	workload  = driver.Workload{Target: "edge", Service: "links"}
)

func TestPrepareUploadsTheMissingAssetsAndThenAVersion(t *testing.T) {
	fake, d := cloudflare(t, true, indexHash)
	build := links(t)

	got, err := d.Prepare(context.Background(), workload, build, driver.Options{Tag: "v1.4.2"})
	if err != nil {
		t.Fatal(err)
	}
	if got != versionID {
		t.Fatalf("version = %q, want the ID Cloudflare gave the upload", got)
	}

	wantCalls := []string{
		"GET " + scriptPath + "/deployments",
		"POST " + scriptPath + "/assets-upload-session",
		"POST /accounts/acct/workers/assets/upload",
		"POST " + scriptPath + "/versions",
	}
	if !slices.Equal(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
	}

	wantListed := map[string]map[string]any{
		"/index.html":   {"hash": indexHash, "size": 14.0},
		"/img/logo.svg": {"hash": logoHash, "size": 6.0},
	}
	if !reflect.DeepEqual(fake.listed, wantListed) {
		t.Errorf("assets listed = %v, want %v", fake.listed, wantListed)
	}
	wantUploaded := map[string]part{logoHash: {"image/svg+xml", "<svg/>"}}
	if !reflect.DeepEqual(fake.uploaded, wantUploaded) {
		t.Errorf("assets uploaded = %v, want only the one Cloudflare lacked: %v", fake.uploaded, wantUploaded)
	}
	// The files are sent with the session's token. Everything else is sent
	// with the API token.
	if fake.auth[wantCalls[2]] != "Bearer "+sessionToken || fake.auth[wantCalls[1]] != "Bearer secret" || fake.auth[wantCalls[3]] != "Bearer secret" {
		t.Errorf("authorization = %v", fake.auth)
	}

	wantModules := map[string]part{"index.js": {"application/javascript+module", linksFiles()["dist/index.js"]}}
	if !reflect.DeepEqual(fake.modules, wantModules) {
		t.Errorf("modules = %v, want %v", fake.modules, wantModules)
	}
	want := `{
	  "main_module": "index.js",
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
	  "keep_bindings": ["secret_text", "secret_key"],
	  "annotations": {"workers/message": "RAS ` + build.SHA256[:12] + `", "workers/tag": "v1.4.2"},
	  "assets": {"jwt": "completion-from-upload", "config": {
	    "html_handling": "auto-trailing-slash",
	    "run_worker_first": ["/api/*"],
	    "_headers": "/*\n  X-Frame-Options: DENY\n"
	  }}
	}`
	var wanted map[string]any
	if err := json.Unmarshal([]byte(want), &wanted); err != nil {
		t.Fatal(err)
	}
	// Observability and schedules belong to the Worker, not to a version, so
	// they are absent here.
	if !reflect.DeepEqual(fake.metadata, wanted) {
		t.Errorf("metadata = %v\nwant %v", fake.metadata, wanted)
	}
}

func TestPrepareUploadsNoFilesWhenCloudflareHasThemAll(t *testing.T) {
	fake, d := cloudflare(t, true, indexHash, logoHash)

	if _, err := d.Prepare(context.Background(), workload, links(t), driver.Options{}); err != nil {
		t.Fatal(err)
	}
	wantCalls := []string{"GET " + scriptPath + "/deployments", "POST " + scriptPath + "/assets-upload-session", "POST " + scriptPath + "/versions"}
	if !slices.Equal(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
	}
	if token := fake.metadata["assets"].(map[string]any)["jwt"]; token != "completion-from-session" {
		t.Errorf("assets token = %v, want the one the session itself returned", token)
	}
	if _, hasTag := fake.metadata["annotations"].(map[string]any)["workers/tag"]; hasTag {
		t.Errorf("annotations = %v, want no tag when the release has none", fake.metadata["annotations"])
	}
}

func TestPrepareOfAWorkerWithoutAssetsOnlyUploadsAVersion(t *testing.T) {
	fake, d := cloudflare(t, true)
	config := `{"main": "index.js", "compatibility_date": "2026-11-01"}`
	build := artifact(pack(t, app(t, config, map[string]string{"dist/index.js": "export default {}"})))

	if _, err := d.Prepare(context.Background(), workload, build, driver.Options{}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(fake.calls, []string{"GET " + scriptPath + "/deployments", "POST " + scriptPath + "/versions"}) {
		t.Fatalf("calls = %v, want only the lookup and the version upload", fake.calls)
	}
	if _, hasAssets := fake.metadata["assets"]; hasAssets || fake.metadata["bindings"] == nil {
		t.Errorf("metadata = %v, want no assets and an empty list of bindings", fake.metadata)
	}
}

func TestPrepareOverridesVariablesFromTheOptions(t *testing.T) {
	fake, d := cloudflare(t, true, indexHash, logoHash)
	env := map[string]string{"BREAK_ERROR_RATE": "50", "BREAK_LATENCY_MS": "900"}

	if _, err := d.Prepare(context.Background(), workload, links(t), driver.Options{Env: env}); err != nil {
		t.Fatal(err)
	}
	bindings := fake.metadata["bindings"].([]any)
	variables := map[string]any{}
	for _, binding := range bindings {
		if b := binding.(map[string]any); b["type"] == "plain_text" {
			variables[b["name"].(string)] = b["text"]
		}
	}
	want := map[string]any{"BREAK_ERROR_RATE": "50", "BREAK_LATENCY_MS": "900"}
	// Eight bindings in the build, one replaced in place and one added.
	if !reflect.DeepEqual(variables, want) || len(bindings) != 9 {
		t.Fatalf("variables = %v among %d bindings, want %v among 9", variables, len(bindings), want)
	}
}

func TestPrepareRefusesToOverrideABindingThatIsNotAVariable(t *testing.T) {
	fake, d := cloudflare(t, true)

	_, err := d.Prepare(context.Background(), workload, links(t), driver.Options{Env: map[string]string{"LINKS": "x"}})
	if err == nil || !strings.Contains(err.Error(), "LINKS") || !strings.Contains(err.Error(), "kv_namespace") {
		t.Fatalf("err = %v, want it to name the binding and its type", err)
	}
	if len(fake.calls) != 0 {
		t.Errorf("calls = %v, want none", fake.calls)
	}
}

func TestPrepareCutsALongTagToCloudflaresLimit(t *testing.T) {
	fake, d := cloudflare(t, true, indexHash, logoHash)
	// 99 bytes, then a character of two bytes that straddles the limit.
	tag := strings.Repeat("a", 99) + "é" + "tail"

	if _, err := d.Prepare(context.Background(), workload, links(t), driver.Options{Tag: tag}); err != nil {
		t.Fatal(err)
	}
	sent := fake.metadata["annotations"].(map[string]any)["workers/tag"].(string)
	if sent != strings.Repeat("a", 99) || !utf8.ValidString(sent) {
		t.Fatalf("tag = %q (%d bytes), want the first 99 bytes and no half character", sent, len(sent))
	}
}

func TestPrepareSetsUpAWorkerThatDoesNotExistYet(t *testing.T) {
	fake, d := cloudflare(t, false)

	got, err := d.Prepare(context.Background(), workload, links(t), driver.Options{Tag: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	if got != versionID {
		t.Fatalf("version = %q, want the ID Cloudflare gave the upload", got)
	}
	// The upload creates the Worker. What a Worker has and a version doesn't
	// is set afterwards, and nothing is deployed: that is Apply's job.
	wantCalls := []string{
		"GET " + scriptPath + "/deployments",
		"POST " + scriptPath + "/assets-upload-session",
		"POST /accounts/acct/workers/assets/upload",
		"POST " + scriptPath + "/versions",
		"POST " + scriptPath + "/subdomain",
		"PUT " + scriptPath + "/schedules",
		"PATCH " + scriptPath + "/script-settings",
	}
	if !slices.Equal(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
	}
	if _, inVersion := fake.metadata["observability"]; inVersion {
		t.Errorf("metadata = %v, want no observability: it is a setting of the Worker", fake.metadata)
	}
	if fake.subdomain != `{"enabled":true} 2025-08-01` {
		t.Errorf("workers.dev set with %q", fake.subdomain)
	}
	if fake.schedules != `[{"cron":"0 * * * *"}]` {
		t.Errorf("schedules = %s", fake.schedules)
	}
	if fake.settings != `{"observability":{"enabled":true}}` {
		t.Errorf("settings = %s", fake.settings)
	}
}

func TestPrepareOfANewWorkerWithNothingToSetUpOnlyUploads(t *testing.T) {
	fake, d := cloudflare(t, false)
	config := `{"main": "index.js", "compatibility_date": "2026-11-01", "workers_dev": false}`
	build := artifact(pack(t, app(t, config, map[string]string{"dist/index.js": "export default {}"})))

	if _, err := d.Prepare(context.Background(), workload, build, driver.Options{}); err != nil {
		t.Fatal(err)
	}
	wantCalls := []string{"GET " + scriptPath + "/deployments", "POST " + scriptPath + "/versions"}
	if !slices.Equal(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
	}
}

func TestPrepareFinishesSettingUpAWorkerARetryFindsHalfDone(t *testing.T) {
	fake, d := cloudflare(t, false)
	fake.fail["POST "+scriptPath+"/subdomain"] = `{"success":false,"errors":[{"code":10063,"message":"no workers.dev subdomain"}]}`

	_, err := d.Prepare(context.Background(), workload, links(t), driver.Options{})
	if err == nil || !strings.Contains(err.Error(), "/subdomain") || !strings.Contains(err.Error(), "no workers.dev subdomain") {
		t.Fatalf("err = %v, want it to name the step that failed and why", err)
	}

	// The Worker exists now but was never released, so the retry sets it up.
	delete(fake.fail, "POST "+scriptPath+"/subdomain")
	if _, err := d.Prepare(context.Background(), workload, links(t), driver.Options{}); err != nil {
		t.Fatal(err)
	}
	if fake.subdomain == "" || fake.schedules == "" || fake.settings == "" {
		t.Fatalf("after the retry: address %q, schedules %q, settings %q; want all three set", fake.subdomain, fake.schedules, fake.settings)
	}
}

func TestPrepareLeavesALiveWorkersSettingsAlone(t *testing.T) {
	fake, d := cloudflare(t, true, indexHash, logoHash)

	if _, err := d.Prepare(context.Background(), workload, links(t), driver.Options{}); err != nil {
		t.Fatal(err)
	}
	if fake.subdomain != "" || fake.schedules != "" || fake.settings != "" {
		t.Fatalf("calls = %v, want nothing but the upload on a Worker that is serving people", fake.calls)
	}
}

func TestPrepareReportsCloudflaresErrorWithoutAToken(t *testing.T) {
	cases := []struct {
		name   string
		call   string
		answer string
		want   []string
	}{
		{
			"a refused list of assets", "POST " + scriptPath + "/assets-upload-session",
			`{"success":false,"errors":[{"code":10000,"message":"Authentication error"}]}`,
			[]string{"assets of links", "Authentication error", "10000"},
		},
		{
			"a refused file", "POST /accounts/acct/workers/assets/upload",
			`{"success":false,"errors":[{"code":10167,"message":"asset too large"}]}`,
			[]string{"assets of links", "asset too large"},
		},
		{
			"a refused version", "POST " + scriptPath + "/versions",
			`{"success":false,"errors":[{"code":10021,"message":"Uncaught SyntaxError"}]}`,
			[]string{"version of links", "Uncaught SyntaxError", "10021"},
		},
		{
			"an answer that is not JSON", "POST " + scriptPath + "/versions",
			`<html>bad gateway</html>`,
			[]string{"version of links", "status 400"},
		},
		{
			"a failure without a message", "POST " + scriptPath + "/versions",
			`{"success":false}`,
			[]string{"status 400"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fake, d := cloudflare(t, true)
			fake.fail[c.call] = c.answer

			_, err := d.Prepare(context.Background(), workload, links(t), driver.Options{})
			if err == nil {
				t.Fatal("err = nil, want Cloudflare's error")
			}
			for _, want := range c.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("err = %v, want it to mention %q", err, want)
				}
			}
			if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), sessionToken) {
				t.Errorf("err = %v, want no token in it", err)
			}
			if fake.calls[len(fake.calls)-1] != c.call {
				t.Errorf("calls = %v, want nothing after the one that failed", fake.calls)
			}
		})
	}
}

// entry is one entry of a hand-made archive. A size other than zero is what
// the header claims, whatever the content is.
type entry struct {
	name    string
	content string
	kind    byte
	size    int64
}

func archiveOf(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var out bytes.Buffer
	zipped := gzip.NewWriter(&out)
	archive := tar.NewWriter(zipped)
	for _, e := range entries {
		header := &tar.Header{Typeflag: e.kind, Name: e.name, Mode: 0o644, Size: int64(len(e.content))}
		if e.kind == tar.TypeSymlink {
			header.Linkname, header.Size = e.content, 0
		}
		if e.size != 0 {
			header.Size = e.size
		}
		if err := archive.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if e.kind == tar.TypeReg && e.size == 0 {
			if _, err := archive.Write([]byte(e.content)); err != nil {
				t.Fatal(err)
			}
		}
	}
	// The archive is not closed: an entry that claims more than it holds
	// would make that fail, and a reader has to cope with one cut short.
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestPrepareRefusesAnArchiveItCannotTrust(t *testing.T) {
	const manifest = `{"format": 1, "main_module": "index.js", "modules": [{"name": "index.js", "content_type": "application/javascript+module"}],
		"compatibility_date": "2026-11-01", "bindings": [], "workers_dev": true}`
	worker := entry{name: "worker.json", content: manifest, kind: tar.TypeReg}
	module := entry{name: "modules/index.js", content: "export default {}", kind: tar.TypeReg}
	cases := []struct {
		name    string
		archive []byte
		want    string
	}{
		{"a path that climbs out of the archive", archiveOf(t, worker, module, entry{name: "assets/../../etc/passwd", content: "x", kind: tar.TypeReg}), "assets/../../etc/passwd"},
		{"a path that starts at the root", archiveOf(t, worker, module, entry{name: "/etc/passwd", content: "x", kind: tar.TypeReg}), "/etc/passwd"},
		{"a path with a backslash", archiveOf(t, worker, module, entry{name: `assets\..\x`, content: "x", kind: tar.TypeReg}), `assets\\..\\x`},
		{"a module name that would break a header", archiveOf(t, worker, entry{name: "modules/a\r\nX: y.js", content: "x", kind: tar.TypeReg}), "not a file inside it"},
		{"a symbolic link", archiveOf(t, worker, module, entry{name: "assets/passwd", content: "/etc/passwd", kind: tar.TypeSymlink}), "assets/passwd"},
		{"a binding pack never writes", archiveOf(t, entry{name: "worker.json", content: strings.Replace(manifest, `"bindings": []`, `"bindings": [{"name": "VAULT", "type": "secrets_store_secret", "store_id": "x"}]`, 1), kind: tar.TypeReg}, module), "secrets_store_secret"},
		{"an entry that claims to be larger than RAS uploads", archiveOf(t, worker, entry{name: "modules/index.js", kind: tar.TypeReg, size: maxBuildBytes + 1}), "larger than 256 MiB"},
		{"an entry Pack never writes", archiveOf(t, worker, module, entry{name: "extra.txt", content: "x", kind: tar.TypeReg}), "extra.txt"},
		{"an archive without a manifest", archiveOf(t, module), "worker.json"},
		{"a manifest from a newer ras", archiveOf(t, entry{name: "worker.json", content: `{"format": 2}`, kind: tar.TypeReg}, module), "format 2"},
		{"a module the manifest lists but the archive lacks", archiveOf(t, worker), "modules"},
		{"a module typed as something Pack never writes", archiveOf(t, entry{
			name: "worker.json", kind: tar.TypeReg,
			content: strings.Replace(manifest, "application/javascript+module", `text/html\r\nX-Injected: 1`, 1),
		}, module), "wrong type"},
		{"assets the manifest doesn't mention", archiveOf(t, worker, module, entry{name: "assets/index.html", content: "x", kind: tar.TypeReg}), "assets"},
		{"bytes that are no archive", []byte("PK\x03\x04 not a tarball"), "ras pack"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fake, d := cloudflare(t, true)

			_, err := d.Prepare(context.Background(), workload, artifact(c.archive), driver.Options{})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to mention %q", err, c.want)
			}
			if len(fake.calls) != 0 {
				t.Errorf("calls = %v, want none for an archive that is refused", fake.calls)
			}
		})
	}
}

func TestPrepareAcceptsAHandMadeArchiveThatFollowsTheFormat(t *testing.T) {
	const manifest = `{"format": 1, "main_module": "index.js", "modules": [{"name": "index.js", "content_type": "application/javascript+module"}],
		"compatibility_date": "2026-11-01", "bindings": [], "workers_dev": true}`
	fake, d := cloudflare(t, true)
	build := archiveOf(t, entry{name: "worker.json", content: manifest, kind: tar.TypeReg}, entry{name: "modules/index.js", content: "export default {}", kind: tar.TypeReg})

	if _, err := d.Prepare(context.Background(), workload, artifact(build), driver.Options{}); err != nil {
		t.Fatalf("err = %v, want the refusals above to be about their one flaw", err)
	}
	if len(fake.calls) != 2 {
		t.Errorf("calls = %v, want the lookup and one upload", fake.calls)
	}
}
