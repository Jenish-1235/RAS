package cloudflare

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Jenish-1235/ras/pkg/driver"
)

const (
	// maxBuildEntries bounds how many files Prepare holds, whatever their
	// size. Cloudflare's own limit is 100,000 assets for one Worker.
	maxBuildEntries = 101_000
	// maxTagBytes is Cloudflare's limit for the workers/tag annotation.
	maxTagBytes = 100
	// shortHash is how much of a build's SHA-256 names it in a message.
	shortHash = 12
	// maxAnswerBytes is how much of any answer is read.
	maxAnswerBytes = mebibyte
	// workerNotFound is Cloudflare's error code for a script name that has
	// no Worker.
	workerNotFound = 10007
)

// build is a packed Worker, read into memory.
type build struct {
	manifest manifest
	modules  map[string][]byte // by module name
	assets   map[string][]byte // by path below the assets directory, starting with a slash
}

// metadata is the "metadata" part of a Worker upload.
type metadata struct {
	MainModule         string            `json:"main_module"`
	Bindings           []map[string]any  `json:"bindings"`
	CompatibilityDate  string            `json:"compatibility_date"`
	CompatibilityFlags []string          `json:"compatibility_flags,omitempty"`
	KeepBindings       []string          `json:"keep_bindings"`
	Annotations        map[string]string `json:"annotations"`
	Assets             *uploadedAssets   `json:"assets,omitempty"`
}

type uploadedAssets struct {
	JWT    string         `json:"jwt"`
	Config map[string]any `json:"config"`
}

// request is one call to Cloudflare's API.
type request struct {
	method      string
	path        string
	bearer      string // the API token, or an asset upload session's token
	contentType string
	apiDate     string // the Cloudflare-Workers-Script-Api-Date header, when the call needs one
	body        []byte
	client      *http.Client
}

// apiError is a failure Cloudflare reported in its answer.
type apiError struct {
	status  int
	code    int
	message string
}

func (e *apiError) Error() string {
	if e.message == "" {
		return fmt.Sprintf("status %d", e.status)
	}
	return fmt.Sprintf("%s (code %d)", e.message, e.code)
}

// Prepare uploads a build made by Pack as a new version of the Worker
// w.Service and returns the version's ID. The version serves nobody until
// Apply names it.
//
// A Worker that doesn't exist yet is created by the upload, still serving
// nobody. Cloudflare creates it bare, so Prepare then gives it what belongs
// to a Worker and not to a version: its workers.dev address, its cron
// schedules and its logging settings.
//
// Secrets set on the Worker are kept: the upload names none, and asks
// Cloudflare to carry the existing ones into the new version. Each o.Env
// entry replaces the variable of that name, or adds one.
//
// Preparing a build twice makes two versions. Static files Cloudflare
// already has are not sent again.
func (d *Driver) Prepare(ctx context.Context, w driver.Workload, a driver.Artifact, o driver.Options) (string, error) {
	b, err := readBuild(a)
	if err != nil {
		return "", fmt.Errorf("prepare %s for Cloudflare: %w", w.Service, err)
	}
	bindings, err := withEnv(b.manifest.Bindings, o.Env)
	if err != nil {
		return "", fmt.Errorf("prepare %s for Cloudflare: %w", w.Service, err)
	}
	// Asked before the upload, because the upload is what creates a Worker.
	unreleased, err := d.unreleased(ctx, w.Service)
	if err != nil {
		return "", fmt.Errorf("look up %s on Cloudflare: %w", w.Service, err)
	}
	meta := metadata{
		MainModule:         b.manifest.MainModule,
		Bindings:           bindings,
		CompatibilityDate:  b.manifest.CompatibilityDate,
		CompatibilityFlags: b.manifest.CompatibilityFlags,
		// What wrangler sends on every upload: without it, a secret the
		// upload doesn't name is deleted from the new version.
		KeepBindings: []string{"secret_text", "secret_key"},
		Annotations:  map[string]string{"workers/message": "RAS " + a.SHA256[:min(shortHash, len(a.SHA256))]},
	}
	if o.Tag != "" {
		meta.Annotations["workers/tag"] = truncate(o.Tag, maxTagBytes)
	}
	if b.manifest.Assets != nil {
		token, err := d.syncAssets(ctx, w.Service, b.assets)
		if err != nil {
			return "", fmt.Errorf("upload the assets of %s to Cloudflare: %w", w.Service, err)
		}
		meta.Assets = &uploadedAssets{JWT: token, Config: b.manifest.Assets.Config}
	}

	var version struct {
		ID string `json:"id"`
	}
	if err := d.uploadWorker(ctx, http.MethodPost, d.script(w.Service)+"/versions", meta, b, &version); err != nil {
		return "", fmt.Errorf("upload a version of %s to Cloudflare: %w", w.Service, err)
	}
	if version.ID == "" {
		return "", fmt.Errorf("upload a version of %s to Cloudflare: the answer names no version", w.Service)
	}
	if unreleased {
		if err := d.settle(ctx, w.Service, b); err != nil {
			return "", err
		}
	}
	return version.ID, nil
}

// unreleased reports whether the Worker has never served anyone: it doesn't
// exist, or it exists and nothing was ever deployed to it. The second case is
// a Worker whose first Prepare got as far as creating it and no further, so
// asking this, and not "does it exist", lets a retry finish the job.
func (d *Driver) unreleased(ctx context.Context, service string) (bool, error) {
	var answer struct {
		Deployments []json.RawMessage `json:"deployments"`
	}
	list := request{method: http.MethodGet, path: d.script(service) + "/deployments", bearer: d.token, client: d.client}
	err := d.call(ctx, list, &answer)
	var failure *apiError
	if errors.As(err, &failure) && failure.status == http.StatusNotFound && failure.code == workerNotFound {
		return true, nil
	}
	return err == nil && len(answer.Deployments) == 0, err
}

// settle gives a Worker that has never been released the settings that
// belong to the Worker and not to a version: its workers.dev address, its
// cron schedules and its logging. Every step states what should be true, so
// it is safe to repeat.
//
// It runs only before a Worker's first release. Later builds leave these as
// they are, so a changed schedule has to be changed on Cloudflare: setting
// them on every upload would change the live Worker before its new version
// serves anyone.
func (d *Driver) settle(ctx context.Context, service string, b build) error {
	var steps []request
	if b.manifest.WorkersDev {
		steps = append(steps, request{
			method: http.MethodPost, path: d.script(service) + "/subdomain", bearer: d.token, client: d.client,
			contentType: "application/json", body: []byte(`{"enabled":true}`),
			// The date wrangler sends, so the call means what it means there.
			apiDate: "2025-08-01",
		})
	}
	if len(b.manifest.Crons) > 0 {
		schedules := make([]map[string]string, len(b.manifest.Crons))
		for i, cron := range b.manifest.Crons {
			schedules[i] = map[string]string{"cron": cron}
		}
		body, err := json.Marshal(schedules)
		if err != nil {
			return fmt.Errorf("encode the cron schedules of %s: %w", service, err)
		}
		steps = append(steps, request{
			method: http.MethodPut, path: d.script(service) + "/schedules", bearer: d.token, client: d.client,
			contentType: "application/json", body: body,
		})
	}
	if len(b.manifest.Observability) > 0 {
		body, err := json.Marshal(map[string]any{"observability": b.manifest.Observability})
		if err != nil {
			return fmt.Errorf("encode the logging settings of %s: %w", service, err)
		}
		steps = append(steps, request{
			method: http.MethodPatch, path: d.script(service) + "/script-settings", bearer: d.token, client: d.client,
			contentType: "application/json", body: body,
		})
	}
	for _, step := range steps {
		if err := d.call(ctx, step, nil); err != nil {
			return fmt.Errorf("set up the new Worker %s on Cloudflare (%s %s): %w", service, step.method, strings.TrimPrefix(step.path, d.script(service)), err)
		}
	}
	return nil
}

// syncAssets gives Cloudflare the static files it doesn't have yet and
// returns the token that attaches all of them to an upload of the Worker.
func (d *Driver) syncAssets(ctx context.Context, service string, files map[string][]byte) (string, error) {
	type listed struct {
		Hash string `json:"hash"`
		Size int    `json:"size"`
	}
	list := make(map[string]listed, len(files))
	names := make(map[string]string, len(files))
	for name, content := range files {
		hash := assetHash(name, content)
		list[name] = listed{Hash: hash, Size: len(content)}
		names[hash] = name
	}
	body, err := json.Marshal(map[string]any{"manifest": list})
	if err != nil {
		return "", fmt.Errorf("encode the list of assets: %w", err)
	}
	var session struct {
		JWT     string     `json:"jwt"`
		Buckets [][]string `json:"buckets"`
	}
	start := request{
		method: http.MethodPost, path: d.script(service) + "/assets-upload-session", bearer: d.token, client: d.client,
		contentType: "application/json", body: body,
	}
	if err := d.call(ctx, start, &session); err != nil {
		return "", err
	}
	if session.JWT == "" {
		return "", errors.New("the answer has no upload token")
	}
	// When Cloudflare has every file already, it asks for none and the
	// session's token is the one that completes the upload.
	if len(slices.Concat(session.Buckets...)) == 0 {
		return session.JWT, nil
	}
	completion := ""
	for _, bucket := range session.Buckets {
		if len(bucket) == 0 {
			continue
		}
		answered, err := d.uploadBucket(ctx, session.JWT, bucket, names, files)
		if err != nil {
			return "", err
		}
		// Only the answer to the upload that completes the set has a token.
		completion = cmp.Or(answered, completion)
	}
	if completion == "" {
		return "", errors.New("the files were taken, but no answer confirmed that the set is complete")
	}
	return completion, nil
}

// uploadBucket sends the files Cloudflare asked for together, named by
// their hashes, and returns the completion token if the answer has one. The
// call is authorized by the session's token, not the API token.
func (d *Driver) uploadBucket(ctx context.Context, session string, bucket []string, names map[string]string, files map[string][]byte) (string, error) {
	var form bytes.Buffer
	parts := multipart.NewWriter(&form)
	for _, hash := range bucket {
		name, isKnown := names[hash]
		if !isKnown {
			return "", fmt.Errorf("the answer asks for the file %q, which the build doesn't have", hash)
		}
		// Each file is a part named by its hash, holding its bytes as
		// base64. Cloudflare serves it with the part's content type.
		if err := addFile(parts, hash, assetType(name), []byte(base64.StdEncoding.EncodeToString(files[name]))); err != nil {
			return "", err
		}
	}
	if err := parts.Close(); err != nil {
		return "", fmt.Errorf("encode the assets: %w", err)
	}
	var uploaded struct {
		JWT string `json:"jwt"`
	}
	upload := request{
		method: http.MethodPost, path: "/accounts/" + url.PathEscape(d.accountID) + "/workers/assets/upload?base64=true",
		bearer: session, client: d.uploads, contentType: parts.FormDataContentType(), body: form.Bytes(),
	}
	if err := d.call(ctx, upload, &uploaded); err != nil {
		return "", err
	}
	return uploaded.JWT, nil
}

// assetHash is the name Cloudflare knows a static file's content by: 32 hex
// characters that the client chooses. Cloudflare doesn't check them against
// the bytes, only whether it has seen them before, so they must change
// whenever the bytes or the extension do. wrangler takes them from BLAKE3,
// which the standard library lacks. This is the SHA-256 that Cloudflare's own
// API example uses, over the same input: the base64 text of the bytes, then
// the extension.
func assetHash(name string, content []byte) string {
	sum := sha256.Sum256([]byte(base64.StdEncoding.EncodeToString(content) + strings.TrimPrefix(path.Ext(name), ".")))
	return hex.EncodeToString(sum[:])[:32]
}

// assetType is the content type Cloudflare will serve a static file with.
// Like wrangler, it marks text as UTF-8, and sends "application/null" for an
// unknown extension, which Cloudflare takes to mean no content type at all.
func assetType(name string) string {
	extension := strings.ToLower(path.Ext(name))
	if known := mime.TypeByExtension(extension); known != "" {
		return known
	}
	// Common on the web, and missing from Go's own table, which is all a
	// small container has.
	switch extension {
	case ".txt":
		return "text/plain; charset=utf-8"
	case ".map":
		return "application/json"
	case ".webmanifest":
		return "application/manifest+json"
	case ".ico":
		return "image/vnd.microsoft.icon"
	case ".woff":
		return "font/woff"
	case ".woff2":
		return "font/woff2"
	case ".ttf":
		return "font/ttf"
	}
	return "application/null"
}

// uploadWorker sends a Worker's settings and modules as one multipart form:
// a "metadata" field of JSON, then a file part for each module, named after
// it and typed so Cloudflare knows how to load it.
func (d *Driver) uploadWorker(ctx context.Context, method, target string, meta metadata, b build, result any) error {
	encoded, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("encode the Worker's settings: %w", err)
	}
	var form bytes.Buffer
	parts := multipart.NewWriter(&form)
	if err := parts.WriteField("metadata", string(encoded)); err != nil {
		return fmt.Errorf("encode the Worker's settings: %w", err)
	}
	for _, module := range b.manifest.Modules {
		if err := addFile(parts, module.Name, module.ContentType, b.modules[module.Name]); err != nil {
			return err
		}
	}
	if err := parts.Close(); err != nil {
		return fmt.Errorf("encode the Worker: %w", err)
	}
	upload := request{
		method: method, path: target, bearer: d.token, client: d.uploads,
		contentType: parts.FormDataContentType(), body: form.Bytes(),
	}
	return d.call(ctx, upload, result)
}

// addFile adds a file part whose field and file are both called name, which
// is how Cloudflare finds a module or an asset in a form.
func addFile(parts *multipart.Writer, name, contentType string, content []byte) error {
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", multipart.FileContentDisposition(name, name))
	header.Set("Content-Type", contentType)
	part, err := parts.CreatePart(header)
	if err != nil {
		return fmt.Errorf("encode the file %s: %w", name, err)
	}
	if _, err := part.Write(content); err != nil {
		return fmt.Errorf("encode the file %s: %w", name, err)
	}
	return nil
}

// script is the API path of a Worker.
func (d *Driver) script(service string) string {
	return "/accounts/" + url.PathEscape(d.accountID) + "/workers/scripts/" + url.PathEscape(service)
}

// call sends one request and decodes the "result" of Cloudflare's answer
// into result, which may be nil. A failure Cloudflare reports is an
// *apiError. No error holds a token.
func (d *Driver) call(ctx context.Context, r request, result any) error {
	req, err := http.NewRequestWithContext(ctx, r.method, d.base+r.path, bytes.NewReader(r.body))
	if err != nil {
		return fmt.Errorf("build the request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+r.bearer)
	if r.contentType != "" {
		req.Header.Set("Content-Type", r.contentType)
	}
	if r.apiDate != "" {
		req.Header.Set("Cloudflare-Workers-Script-Api-Date", r.apiDate)
	}

	res, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	var answer struct {
		Success bool `json:"success"`
		Errors  []struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxAnswerBytes)).Decode(&answer); err != nil {
		return fmt.Errorf("status %d with an unreadable answer", res.StatusCode)
	}
	if res.StatusCode >= 300 || !answer.Success {
		failure := &apiError{status: res.StatusCode}
		if len(answer.Errors) > 0 {
			failure.code, failure.message = answer.Errors[0].Code, answer.Errors[0].Message
		}
		return failure
	}
	if result == nil || len(answer.Result) == 0 {
		return nil
	}
	if err := json.Unmarshal(answer.Result, result); err != nil {
		return fmt.Errorf("status %d with an unreadable result", res.StatusCode)
	}
	return nil
}

// withEnv returns the bindings with each entry of env as a variable,
// replacing the variable of that name if there is one.
func withEnv(bindings []map[string]any, env map[string]string) ([]map[string]any, error) {
	// Never nil: the upload has to hold a list, even an empty one.
	out := append([]map[string]any{}, bindings...)
	for _, name := range slices.Sorted(maps.Keys(env)) {
		variable := map[string]any{"name": name, "type": "plain_text", "text": env[name]}
		i := slices.IndexFunc(out, func(binding map[string]any) bool { return binding["name"] == name })
		switch {
		case i < 0:
			out = append(out, variable)
		case out[i]["type"] == "plain_text":
			out[i] = variable
		default:
			return nil, fmt.Errorf("can't override %s: the build binds that name to a %v, not a text variable", name, out[i]["type"])
		}
	}
	return out, nil
}

// truncate cuts s to at most limit bytes without splitting a character.
func truncate(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}

// packedBindings are the kinds of binding Pack writes into a build.
var packedBindings = []string{"assets", "d1", "json", "kv_namespace", "plain_text", "r2_bucket", "service", "version_metadata"}

// readBuild reads an archive made by Pack and checks that it is one.
func readBuild(a driver.Artifact) (build, error) {
	entries, err := readEntries(a)
	if err != nil {
		return build{}, err
	}
	b := build{modules: map[string][]byte{}, assets: map[string][]byte{}}
	for name, content := range entries {
		switch {
		case name == manifestName:
			if err := json.Unmarshal(content, &b.manifest); err != nil {
				return build{}, fmt.Errorf("read %s from the build: %w", manifestName, err)
			}
		case strings.HasPrefix(name, "modules/"):
			b.modules[strings.TrimPrefix(name, "modules/")] = content
		case strings.HasPrefix(name, "assets/"):
			b.assets[strings.TrimPrefix(name, "assets")] = content
		default:
			return build{}, fmt.Errorf("the build has the entry %q, which ras pack never writes", name)
		}
	}

	if _, hasManifest := entries[manifestName]; !hasManifest {
		return build{}, fmt.Errorf("the build has no %s: make it with ras pack", manifestName)
	}
	if b.manifest.Format != manifestFormat {
		return build{}, fmt.Errorf("the build is in format %d and this RAS reads format %d: pack it with the same version of ras", b.manifest.Format, manifestFormat)
	}
	// A build is untrusted until it is read: it may bind only what Pack
	// writes, never something it reaches through RAS's account token.
	for _, binding := range b.manifest.Bindings {
		if kind, _ := binding["type"].(string); !slices.Contains(packedBindings, kind) {
			return build{}, fmt.Errorf("the build binds a %q, which ras pack never writes: pack it with ras", kind)
		}
	}
	if _, hasMain := b.modules[b.manifest.MainModule]; !hasMain || len(b.modules) != len(b.manifest.Modules) {
		return build{}, fmt.Errorf("the modules in the build are not the ones its %s lists", manifestName)
	}
	for _, module := range b.manifest.Modules {
		// The type goes into a header of the upload, so only the ones Pack
		// writes are let through.
		if _, isPacked := b.modules[module.Name]; !isPacked || moduleType(module.Name) != module.ContentType {
			return build{}, fmt.Errorf("the build's %s lists the module %q, which is missing or has the wrong type", manifestName, module.Name)
		}
	}
	if b.manifest.Assets == nil && len(b.assets) > 0 {
		return build{}, fmt.Errorf("the build has assets that its %s doesn't mention", manifestName)
	}
	return b, nil
}

// readEntries reads an archive's files into memory, by name. The archive
// comes from a pipeline, so it is read as untrusted: bounded in size and in
// entries, only regular files, and only names that stay inside the archive.
func readEntries(a driver.Artifact) (map[string][]byte, error) {
	if a.Open == nil {
		return nil, errors.New("the build has no content")
	}
	source, err := a.Open()
	if err != nil {
		return nil, fmt.Errorf("open the build: %w", err)
	}
	defer source.Close()
	unzipped, err := gzip.NewReader(source)
	if err != nil {
		return nil, fmt.Errorf("read the build: it is not an archive made by ras pack: %w", err)
	}
	// One byte over the limit is allowed through, so that reaching the end
	// of the budget can be told from an archive that ends exactly on it.
	budget := &io.LimitedReader{R: unzipped, N: maxBuildBytes + 1}
	archive := tar.NewReader(budget)
	tooLarge := fmt.Errorf("the build is larger than %d MiB, the most RAS uploads", maxBuildBytes/mebibyte)

	entries := map[string][]byte{}
	for {
		header, err := archive.Next()
		if budget.N <= 0 {
			return nil, tooLarge
		}
		if errors.Is(err, io.EOF) {
			return entries, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read the build: %w", err)
		}
		if len(entries) == maxBuildEntries {
			return nil, fmt.Errorf("the build has more than %d files, the most RAS uploads", maxBuildEntries)
		}
		name := header.Name
		isLocal := fs.ValidPath(name) && !strings.ContainsRune(name, '\\') && !strings.ContainsFunc(name, unicode.IsControl)
		if header.Typeflag != tar.TypeReg || !isLocal {
			return nil, fmt.Errorf("the build has the entry %q, which is not a file inside it", name)
		}
		// The size is only what the archive claims, but a claim past the
		// budget is refused before anything is read for it.
		if header.Size >= budget.N {
			return nil, tooLarge
		}
		if entries[name], err = io.ReadAll(archive); err != nil {
			return nil, fmt.Errorf("read %s from the build: %w", name, err)
		}
	}
}
