package cloudflare

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	manifestName   = "worker.json"
	manifestFormat = 1
	mebibyte       = 1 << 20
	// maxBuildBytes bounds the uncompressed archive. Pack refuses to write
	// more and Prepare refuses to read more, so a build that is too large
	// fails in the pipeline and not in the middle of a release.
	maxBuildBytes = 256 * mebibyte
	// maxAssetBytes is Cloudflare's limit for one static asset.
	maxAssetBytes = 25 * mebibyte
	// entryMode is every entry's mode: the files' own would make two packs
	// of one build differ.
	entryMode = 0o644

	useWrangler = "Upload this Worker with wrangler and push the version ID instead"
)

// manifest is worker.json, the first entry of a packed build. It holds every
// setting Prepare sends to Cloudflare, already in the shape the Workers
// upload API takes, so Prepare never reads a wrangler config or guesses.
//
//	{
//	  "format": 1,
//	  "main_module": "index.js",
//	  "modules": [{"name": "index.js", "content_type": "application/javascript+module"}],
//	  "compatibility_date": "2026-11-01",
//	  "compatibility_flags": ["nodejs_compat"],
//	  "bindings": [
//	    {"name": "BREAK_ERROR_RATE", "type": "plain_text", "text": "0"},
//	    {"name": "LINKS", "type": "kv_namespace", "namespace_id": "18e7…"},
//	    {"name": "VERSION", "type": "version_metadata"}
//	  ],
//	  "observability": {"enabled": true},
//	  "crons": ["0 * * * *"],
//	  "workers_dev": true,
//	  "assets": {"config": {"html_handling": "auto-trailing-slash"}}
//	}
//
// The archive holds each module's bytes at modules/<name> and, when assets
// is set, each static file at assets/<path>. The Worker's name is not
// carried: the release names the Worker a build goes to.
type manifest struct {
	Format             int              `json:"format"`
	MainModule         string           `json:"main_module"`
	Modules            []module         `json:"modules"`
	CompatibilityDate  string           `json:"compatibility_date"`
	CompatibilityFlags []string         `json:"compatibility_flags,omitempty"`
	Bindings           []map[string]any `json:"bindings"`
	Observability      map[string]any   `json:"observability,omitempty"`
	Crons              []string         `json:"crons,omitempty"`
	WorkersDev         bool             `json:"workers_dev"`
	Assets             *assets          `json:"assets,omitempty"`
}

// module is one file of the Worker's code. ContentType is what tells
// Cloudflare how to load it.
type module struct {
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
}

// assets says the Worker serves static files. Config is the "config" object
// of the upload API: html_handling, not_found_handling, run_worker_first and
// the text of the _headers and _redirects files.
type assets struct {
	Config map[string]any `json:"config"`
}

// source is one file Pack copies into the archive.
type source struct {
	name string // in the archive
	from fs.FS
	path string // in from
}

// Pack writes the Worker built in dir as one gzipped tar that Prepare can
// upload. It reads dir's wrangler.json or wrangler.jsonc and the bundle that
// "wrangler deploy --dry-run --outdir dist" left in dir/dist.
//
// It supports the settings name, main, compatibility_date,
// compatibility_flags, observability, assets, vars, kv_namespaces,
// r2_buckets, d1_databases, services, version_metadata, triggers.crons and
// workers_dev, and refuses a config with any other: a setting RAS doesn't
// send must stop the pack, never vanish from the Worker. The Worker has to be
// an ES module, the only kind Cloudflare makes versions of.
//
// The same build packs to the same bytes, so its SHA-256 names it.
func Pack(dir string, out io.Writer) error {
	configName, raw, err := readConfig(dir)
	if err != nil {
		return err
	}
	m, assetsDir, err := parseConfig(stripJSONC(raw))
	if err != nil {
		return fmt.Errorf("pack %s: %w", configName, err)
	}

	// Both folders are opened as roots, so nothing in them can lead a read
	// to a file outside them.
	dist, err := os.OpenRoot(filepath.Join(dir, "dist"))
	if err != nil {
		return fmt.Errorf(`open the bundle (run "wrangler deploy --dry-run --outdir dist" before packing): %w`, err)
	}
	defer dist.Close()
	if m.Modules, err = findModules(dist.FS(), m.MainModule); err != nil {
		return err
	}
	var sources []source
	for _, module := range m.Modules {
		sources = append(sources, source{name: "modules/" + module.Name, from: dist.FS(), path: module.Name})
	}
	if m.Assets != nil {
		public, err := os.OpenRoot(filepath.Join(dir, assetsDir))
		if err != nil {
			return fmt.Errorf("open the assets directory: %w", err)
		}
		defer public.Close()
		files, err := findAssets(public.FS(), m.Assets.Config)
		if err != nil {
			return err
		}
		sources = append(sources, files...)
	}
	encoded, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", manifestName, err)
	}

	// No times or owners go into either header: they would make two packs
	// of one build differ.
	zipped := gzip.NewWriter(out)
	archive := tar.NewWriter(&limitWriter{to: zipped, left: maxBuildBytes})
	if err := writeEntry(archive, manifestName, int64(len(encoded)), bytes.NewReader(encoded)); err != nil {
		return err
	}
	for _, s := range sources {
		if err := copyFile(archive, s); err != nil {
			return err
		}
	}
	if err := archive.Close(); err != nil {
		return fmt.Errorf("finish the build archive: %w", err)
	}
	if err := zipped.Close(); err != nil {
		return fmt.Errorf("finish the build archive: %w", err)
	}
	return nil
}

// readConfig finds the config in the order wrangler looks for it.
func readConfig(dir string) (name string, text []byte, err error) {
	for _, name = range []string{"wrangler.json", "wrangler.jsonc"} {
		text, err = os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", nil, fmt.Errorf("read %s: %w", name, err)
		}
		return name, text, nil
	}
	return "", nil, fmt.Errorf("%s has no wrangler.json or wrangler.jsonc, the only configs RAS reads. %s", dir, useWrangler)
}

// stripJSONC turns JSON with comments and trailing commas into JSON. Text
// inside a string is never touched.
func stripJSONC(src []byte) []byte {
	out := make([]byte, 0, len(src))
	// trailing is where the last comma sits in out while only white space
	// and comments have followed it, and -1 otherwise.
	trailing := -1
	for i := 0; i < len(src); {
		if end := commentEnd(src, i); end > i {
			// A comment separates tokens the way white space does.
			out = append(out, ' ')
			i = end
			continue
		}
		if src[i] == '"' {
			end := stringEnd(src, i)
			out = append(out, src[i:end]...)
			trailing = -1
			i = end
			continue
		}
		switch src[i] {
		case ',':
			trailing = len(out)
		case '}', ']':
			if trailing >= 0 {
				out[trailing] = ' '
			}
			trailing = -1
		case ' ', '\t', '\n', '\r':
		default:
			trailing = -1
		}
		out = append(out, src[i])
		i++
	}
	return out
}

// commentEnd returns where the comment that starts at i ends, or i when none
// starts there. A block comment that never closes is not one: it stays, and
// the JSON decoder reports it.
func commentEnd(src []byte, i int) int {
	rest := src[i:]
	switch {
	case bytes.HasPrefix(rest, []byte("//")):
		if end := bytes.IndexByte(rest, '\n'); end >= 0 {
			return i + end
		}
		return len(src)
	case bytes.HasPrefix(rest, []byte("/*")):
		if end := bytes.Index(rest[len("/*"):], []byte("*/")); end >= 0 {
			return i + len("/*") + end + len("*/")
		}
	}
	return i
}

// stringEnd returns where the string that starts at i ends.
func stringEnd(src []byte, i int) int {
	for i++; i < len(src); i++ {
		switch src[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return len(src)
}

// decode fills into from a JSON object and refuses any key outside allowed.
// where names the object inside the config, and is empty for the config.
func decode(raw []byte, where string, into any, allowed ...string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return fmt.Errorf("read %s as an object: %w", cmp.Or(where, "the config"), err)
	}
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		if !slices.Contains(allowed, key) {
			return fmt.Errorf("RAS can't upload Workers that use %q yet. %s", strings.TrimPrefix(where+"."+key, "."), useWrangler)
		}
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("read %s: %w", cmp.Or(where, "the config"), err)
	}
	return nil
}

// bindingKind says how one list of bindings in a wrangler config becomes
// bindings of the upload API, as wrangler's createWorkerUploadForm does it.
type bindingKind struct {
	key      string            // in the wrangler config
	kind     string            // the upload API's binding type
	required string            // the config field that names the resource
	sent     map[string]string // the config fields that are uploaded, and their upload API names
	local    []string          // fields for local development that wrangler never uploads
}

func bindingKinds() []bindingKind {
	return []bindingKind{
		{
			key: "kv_namespaces", kind: "kv_namespace", required: "id",
			sent: map[string]string{"id": "namespace_id"}, local: []string{"preview_id"},
		},
		{
			key: "r2_buckets", kind: "r2_bucket", required: "bucket_name",
			sent: map[string]string{"bucket_name": "bucket_name", "jurisdiction": "jurisdiction"}, local: []string{"preview_bucket_name"},
		},
		{
			key: "d1_databases", kind: "d1", required: "database_id",
			sent:  map[string]string{"database_id": "id"},
			local: []string{"database_name", "preview_database_id", "migrations_dir", "migrations_table"},
		},
		{
			key: "services", kind: "service", required: "service",
			sent: map[string]string{"service": "service", "environment": "environment", "entrypoint": "entrypoint"},
		},
	}
}

// parseConfig turns a wrangler config into a manifest without its modules,
// and returns the assets directory as the config wrote it.
func parseConfig(raw []byte) (m manifest, assetsDir string, err error) {
	var config struct {
		Main               string          `json:"main"`
		CompatibilityDate  string          `json:"compatibility_date"`
		CompatibilityFlags []string        `json:"compatibility_flags"`
		Observability      map[string]any  `json:"observability"`
		Vars               map[string]any  `json:"vars"`
		WorkersDev         *bool           `json:"workers_dev"`
		Assets             json.RawMessage `json:"assets"`
		VersionMetadata    json.RawMessage `json:"version_metadata"`
		Triggers           json.RawMessage `json:"triggers"`
	}
	// The lists of bindings share a shape, so they are read by key.
	var lists map[string]json.RawMessage
	allowed := []string{
		"$schema", "name", "main", "compatibility_date", "compatibility_flags", "observability",
		"vars", "workers_dev", "assets", "version_metadata", "triggers",
	}
	for _, kind := range bindingKinds() {
		allowed = append(allowed, kind.key)
	}
	if err := decode(raw, "", &config, allowed...); err != nil {
		return manifest{}, "", err
	}
	if err := json.Unmarshal(raw, &lists); err != nil {
		return manifest{}, "", fmt.Errorf("read the config: %w", err)
	}
	if config.Main == "" || config.CompatibilityDate == "" {
		return manifest{}, "", errors.New(`"main" and "compatibility_date" must both be set`)
	}

	m = manifest{
		Format: manifestFormat,
		// wrangler names the bundle after the entry point: src/index.ts
		// becomes index.js.
		MainModule:         strings.TrimSuffix(path.Base(config.Main), path.Ext(config.Main)) + ".js",
		CompatibilityDate:  config.CompatibilityDate,
		CompatibilityFlags: config.CompatibilityFlags,
		Observability:      config.Observability,
		// wrangler turns workers.dev on unless the config says no or names
		// routes, and a config with routes is refused above.
		WorkersDev: config.WorkersDev == nil || *config.WorkersDev,
	}
	if m.Bindings, err = configBindings(config.Vars, lists); err != nil {
		return manifest{}, "", err
	}
	if config.VersionMetadata != nil {
		var metadata struct{ Binding string }
		if err := decode(config.VersionMetadata, "version_metadata", &metadata, "binding"); err != nil {
			return manifest{}, "", err
		}
		m.Bindings = append(m.Bindings, map[string]any{"name": metadata.Binding, "type": "version_metadata"})
	}
	if config.Triggers != nil {
		var triggers struct{ Crons []string }
		if err := decode(config.Triggers, "triggers", &triggers, "crons"); err != nil {
			return manifest{}, "", err
		}
		m.Crons = triggers.Crons
	}
	if config.Assets != nil {
		if assetsDir, err = m.readAssets(config.Assets); err != nil {
			return manifest{}, "", err
		}
	}

	seen := map[string]bool{}
	for _, binding := range m.Bindings {
		name, _ := binding["name"].(string)
		if name == "" || seen[name] {
			return manifest{}, "", fmt.Errorf("every binding needs its own name, and %q is missing or used twice", name)
		}
		seen[name] = true
	}
	return m, assetsDir, nil
}

// configBindings turns the config's variables and lists of bindings into
// bindings of the upload API: a text variable is plain_text, any other is
// json.
func configBindings(vars map[string]any, lists map[string]json.RawMessage) ([]map[string]any, error) {
	bindings := []map[string]any{}
	for _, name := range slices.Sorted(maps.Keys(vars)) {
		binding := map[string]any{"name": name, "type": "json", "json": vars[name]}
		if text, isText := vars[name].(string); isText {
			binding = map[string]any{"name": name, "type": "plain_text", "text": text}
		}
		bindings = append(bindings, binding)
	}
	for _, kind := range bindingKinds() {
		var items []json.RawMessage
		if list, isSet := lists[kind.key]; isSet {
			if err := json.Unmarshal(list, &items); err != nil {
				return nil, fmt.Errorf("read %s: %w", kind.key, err)
			}
		}
		for i, item := range items {
			binding, err := kind.binding(item, fmt.Sprintf("%s[%d]", kind.key, i))
			if err != nil {
				return nil, err
			}
			bindings = append(bindings, binding)
		}
	}
	return bindings, nil
}

// binding turns one item of a config list into an upload API binding.
func (k bindingKind) binding(item json.RawMessage, where string) (map[string]any, error) {
	var fields map[string]string
	allowed := append(slices.Collect(maps.Keys(k.sent)), k.local...)
	if err := decode(item, where, &fields, append(allowed, "binding")...); err != nil {
		return nil, err
	}
	if fields[k.required] == "" {
		// wrangler can create a resource that has no ID yet. RAS only binds
		// to ones that exist.
		return nil, fmt.Errorf("%s needs %q: RAS binds only to resources that already exist", where, k.required)
	}
	binding := map[string]any{"name": fields["binding"], "type": k.kind}
	for from, to := range k.sent {
		if fields[from] != "" {
			binding[to] = fields[from]
		}
	}
	return binding, nil
}

// readAssets sets the manifest's assets from the config's, and returns the
// directory the files are in.
func (m *manifest) readAssets(raw json.RawMessage) (string, error) {
	var config struct {
		Directory        string
		Binding          string
		HTMLHandling     string `json:"html_handling"`
		NotFoundHandling string `json:"not_found_handling"`
		RunWorkerFirst   any    `json:"run_worker_first"`
	}
	if err := decode(raw, "assets", &config, "directory", "binding", "html_handling", "not_found_handling", "run_worker_first"); err != nil {
		return "", err
	}
	if config.Directory == "" {
		return "", errors.New(`"assets.directory" must be set`)
	}
	m.Assets = &assets{Config: map[string]any{}}
	if config.HTMLHandling != "" {
		if !slices.Contains([]string{"auto-trailing-slash", "force-trailing-slash", "drop-trailing-slash", "none"}, config.HTMLHandling) {
			return "", fmt.Errorf(`"assets.html_handling" is %q, which Cloudflare doesn't know`, config.HTMLHandling)
		}
		m.Assets.Config["html_handling"] = config.HTMLHandling
	}
	if config.NotFoundHandling != "" {
		if !slices.Contains([]string{"single-page-application", "404-page", "none"}, config.NotFoundHandling) {
			return "", fmt.Errorf(`"assets.not_found_handling" is %q, which Cloudflare doesn't know`, config.NotFoundHandling)
		}
		m.Assets.Config["not_found_handling"] = config.NotFoundHandling
	}
	switch rule := config.RunWorkerFirst.(type) {
	case nil:
	case bool:
		m.Assets.Config["run_worker_first"] = rule
	case []any:
		for _, pattern := range rule {
			if _, isText := pattern.(string); !isText {
				return "", errors.New(`"assets.run_worker_first" must be true, false or a list of paths`)
			}
		}
		m.Assets.Config["run_worker_first"] = rule
	default:
		return "", errors.New(`"assets.run_worker_first" must be true, false or a list of paths`)
	}
	if config.Binding != "" {
		m.Bindings = append(m.Bindings, map[string]any{"name": config.Binding, "type": "assets"})
	}
	return config.Directory, nil
}

// moduleType is the content type Cloudflare needs for a file wrangler left
// in dist, by the rules wrangler bundles with. It is empty for a file that
// is not a module.
func moduleType(name string) string {
	switch path.Ext(name) {
	case ".js", ".mjs":
		return "application/javascript+module"
	case ".wasm":
		return "application/wasm"
	case ".txt", ".html", ".sql":
		return "text/plain"
	case ".bin":
		return "application/octet-stream"
	}
	return ""
}

// findModules lists the modules in dist, sorted by name. Source maps are
// left out: Cloudflare runs a Worker without them.
func findModules(dist fs.FS, main string) ([]module, error) {
	var modules []module
	err := fs.WalkDir(dist, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		// wrangler writes a README.md next to the bundle.
		if name == "README.md" || path.Ext(name) == ".map" {
			return nil
		}
		contentType := moduleType(name)
		if contentType == "" || !entry.Type().IsRegular() {
			return fmt.Errorf("dist/%s is not a kind of module RAS can upload. %s", name, useWrangler)
		}
		modules = append(modules, module{Name: name, ContentType: contentType})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the bundle in dist: %w", err)
	}
	if !slices.ContainsFunc(modules, func(m module) bool { return m.Name == main }) {
		return nil, fmt.Errorf(`dist has no %s: run "wrangler deploy --dry-run --outdir dist" before packing`, main)
	}
	slices.SortFunc(modules, func(a, b module) int { return strings.Compare(a.Name, b.Name) })
	return modules, nil
}

// findAssets lists the files of the assets directory, sorted by name, the
// way wrangler picks them: _headers and _redirects at the top are settings,
// so their text goes into config and they are not served as files.
func findAssets(public fs.FS, config map[string]any) ([]source, error) {
	var sources []source
	err := fs.WalkDir(public, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		switch {
		case name == ".assetsignore":
			return fmt.Errorf("RAS can't upload Workers that use an .assetsignore file yet. %s", useWrangler)
		case name == "_worker.js":
			// wrangler refuses it too: it is server code in a public folder.
			return errors.New("_worker.js would be published as a static asset: move it out of the assets directory")
		case entry.IsDir():
			return nil
		case !entry.Type().IsRegular():
			return fmt.Errorf("%s is not a regular file: RAS uploads only regular files as assets", name)
		case name == "_headers" || name == "_redirects":
			text, err := fs.ReadFile(public, name)
			if err != nil {
				return err
			}
			config[name] = string(text)
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Size() > maxAssetBytes {
			return fmt.Errorf("%s is %d bytes, more than the %d MiB Cloudflare allows for one asset", name, info.Size(), maxAssetBytes/mebibyte)
		}
		sources = append(sources, source{name: "assets/" + name, from: public, path: name})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the assets directory: %w", err)
	}
	slices.SortFunc(sources, func(a, b source) int { return strings.Compare(a.name, b.name) })
	return sources, nil
}

func copyFile(archive *tar.Writer, s source) error {
	file, err := s.from.Open(s.path)
	if err != nil {
		return fmt.Errorf("pack %s: %w", s.name, err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("pack %s: %w", s.name, err)
	}
	return writeEntry(archive, s.name, info.Size(), file)
}

func writeEntry(archive *tar.Writer, name string, size int64, content io.Reader) error {
	header := &tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: entryMode, Size: size}
	if err := archive.WriteHeader(header); err != nil {
		return fmt.Errorf("pack %s: %w", name, err)
	}
	if _, err := io.Copy(archive, content); err != nil {
		return fmt.Errorf("pack %s: %w", name, err)
	}
	return nil
}

// limitWriter fails the write that would pass the limit.
type limitWriter struct {
	to   io.Writer
	left int64
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > l.left {
		return 0, fmt.Errorf("the build is larger than %d MiB, the most RAS uploads", maxBuildBytes/mebibyte)
	}
	l.left -= int64(len(p))
	return l.to.Write(p)
}
