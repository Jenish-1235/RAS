package main

import (
	"go/ast"
	"go/parser"
	gotoken "go/token"
	"io/fs"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

// The rules of AGENTS.md's architecture section, checked on every package
// of the module. Tests are left out: they are meant to wire in fakes.

const module = "github.com/Jenish-1235/ras/"

const yamlParser = "go.yaml.in/yaml/v3"

// layerOf says which layer a package belongs to, by its folder. A folder
// that isn't named here is an error, so a new package is placed on purpose.
func layerOf(dir string) (string, bool) {
	switch dir {
	case "internal/engine", "internal/gates", "internal/policy", "internal/ledger", "internal/manifest", "internal/plan":
		return "core", true
	case "internal/server", "internal/mcp", "internal/ui":
		return "surface", true
	case "internal/artifact":
		return "adapter", true // storage, by its README
	case "pkg/driver":
		return "public", true
	case "cmd/ras", "internal/config":
		return "wiring", true
	}
	for _, root := range []string{"drivers/", "forges/", "chats/"} {
		if strings.HasPrefix(dir, root) {
			return "adapter", true
		}
	}
	if strings.HasPrefix(dir, "examples/") {
		return "example", true
	}
	return "", false
}

// family is the adapter a package is part of: drivers/hosts/agent is part of
// drivers/hosts, so the two may import each other.
func family(dir string) string {
	parts := strings.SplitN(dir, "/", 3)
	if len(parts) < 2 {
		return dir
	}
	return parts[0] + "/" + parts[1]
}

// wallTime are the calls that read the machine's clock.
var wallTime = []string{"Now", "Since", "Until", "Sleep", "After", "Tick", "NewTimer", "NewTicker", "AfterFunc"}

// environment are the calls that read the process's environment.
var environment = []string{"Getenv", "LookupEnv", "Environ"}

// violations lists every break of the rules in the module held by fsys, one
// line each, naming the file and what it does wrong.
func violations(t *testing.T, fsys fs.FS) []string {
	t.Helper()
	var found []string
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			// web/ at the root is the screen's TypeScript; a Go package named
			// web anywhere else is checked like any other.
			if skip := d.Name(); name == "web" || (name != "." && (strings.HasPrefix(skip, ".") || skip == "node_modules" || skip == "testdata")) {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		src, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(gotoken.NewFileSet(), name, src, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		found = append(found, check(path.Dir(name), name, file)...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// check returns what one file of the package in dir does against the rules.
func check(dir, name string, file *ast.File) []string {
	layer, known := layerOf(dir)
	if !known {
		return []string{name + ": its folder has no layer; add it to layerOf in cmd/ras/layers_test.go"}
	}
	if layer == "example" {
		return nil
	}
	var found []string
	local := map[string]string{} // what the file calls time, os and math/rand
	for _, spec := range file.Imports {
		imported, _ := strconv.Unquote(spec.Path.Value)
		as := path.Base(imported)
		if spec.Name != nil {
			as = spec.Name.Name
		}
		local[imported] = as
		if why := refused(layer, dir, imported); why != "" {
			found = append(found, name+": imports "+imported+": "+why)
		}
	}
	readsClock := layer == "adapter" || dir == "cmd/ras"
	if !readsClock && (local["math/rand"] != "" || local["math/rand/v2"] != "") {
		found = append(found, name+": imports math/rand; take randomness as an io.Reader")
	}
	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		switch {
		case !readsClock && pkg.Name == local["time"] && slices.Contains(wallTime, sel.Sel.Name):
			found = append(found, name+": reads the clock with time."+sel.Sel.Name+"; take now func() time.Time")
		case dir != "internal/config" && pkg.Name == local["os"] && slices.Contains(environment, sel.Sel.Name):
			found = append(found, name+": reads the environment with os."+sel.Sel.Name+"; only internal/config does")
		}
		return true
	})
	return found
}

// refused says why a package of layer, in dir, may not import imported, or ""
// when it may.
func refused(layer, dir, imported string) string {
	own, isOwn := strings.CutPrefix(imported, module)
	isStd := !strings.Contains(strings.SplitN(imported, "/", 2)[0], ".")
	target, _ := layerOf(own)
	switch layer {
	case "core":
		if imported == "net/http" || strings.HasPrefix(imported, "net/http/") || imported == "database/sql" {
			return "the core never talks to the network or a database"
		}
		if isOwn && target != "core" && own != "pkg/driver" {
			return "the core imports only the core and pkg/driver"
		}
		if !isStd && !isOwn && (imported != yamlParser || (dir != "internal/manifest" && dir != "internal/plan")) {
			return "the core imports only the standard library; manifest and plan may use the YAML parser"
		}
	case "surface":
		if isOwn && target != "core" && own != "pkg/driver" {
			return "a surface imports only the core and pkg/driver"
		}
	case "adapter":
		if isOwn && (target == "surface" || target == "wiring") {
			return "an adapter never imports a surface or internal/config"
		}
		if isOwn && target == "adapter" && family(own) != family(dir) {
			return "an adapter never imports another adapter"
		}
	case "public":
		if !isStd {
			return "pkg/driver imports only the standard library"
		}
	case "wiring":
		if dir == "internal/config" && isOwn {
			return "internal/config imports nothing internal"
		}
	}
	return ""
}

func TestTheModuleKeepsItsLayers(t *testing.T) {
	for _, v := range violations(t, os.DirFS("../..")) {
		t.Error(v)
	}
}

func TestLayerBreaksAreFound(t *testing.T) {
	cases := []struct {
		name, file, src, want string
	}{
		{"the core reaches the network", "internal/engine/x.go",
			`package engine; import _ "net/http"`, "never talks to the network"},
		{"the core imports an adapter", "internal/engine/x.go",
			`package engine; import _ "github.com/Jenish-1235/ras/drivers/simulator"`, "only the core and pkg/driver"},
		{"the core takes a module beyond YAML", "internal/gates/x.go",
			`package gates; import _ "example.com/lib"`, "only the standard library"},
		{"YAML outside manifest and plan", "internal/engine/x.go",
			`package engine; import _ "go.yaml.in/yaml/v3"`, "may use the YAML parser"},
		{"a surface imports an adapter", "internal/server/x.go",
			`package server; import _ "github.com/Jenish-1235/ras/drivers/hosts"`, "a surface imports only"},
		{"a surface reads the settings", "internal/mcp/x.go",
			`package mcp; import _ "github.com/Jenish-1235/ras/internal/config"`, "a surface imports only"},
		{"an adapter imports another", "forges/gitlab/x.go",
			`package gitlab; import _ "github.com/Jenish-1235/ras/drivers/hosts"`, "another adapter"},
		{"an adapter reads the settings", "drivers/hosts/x.go",
			`package hosts; import _ "github.com/Jenish-1235/ras/internal/config"`, "never imports a surface or internal/config"},
		{"the contract imports a module", "pkg/driver/x.go",
			`package driver; import _ "example.com/lib"`, "pkg/driver imports only"},
		{"config imports the core", "internal/config/x.go",
			`package config; import _ "github.com/Jenish-1235/ras/internal/engine"`, "imports nothing internal"},
		{"the core reads the clock", "internal/engine/x.go",
			`package engine; import "time"; var _ = time.Now`, "time.Now"},
		{"a surface sleeps under another name", "internal/server/x.go",
			`package server; import clock "time"; func f() { clock.Sleep(1) }`, "time.Sleep"},
		{"the core takes math/rand", "internal/policy/x.go",
			`package policy; import _ "math/rand/v2"`, "math/rand"},
		{"an adapter reads the environment", "drivers/cloudflare/x.go",
			`package cloudflare; import "os"; var _ = os.Getenv("X")`, "os.Getenv"},
		{"a new folder has no layer", "internal/cache/x.go",
			`package cache`, "has no layer"},
		{"a package named web is still checked", "internal/web/x.go",
			`package web`, "has no layer"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := violations(t, fstest.MapFS{c.file: {Data: []byte(c.src)}})
			if len(got) != 1 || !strings.Contains(got[0], c.want) {
				t.Errorf("got %q, want one finding saying %q", got, c.want)
			}
		})
	}
}

func TestAllowedImportsPass(t *testing.T) {
	allowed := fstest.MapFS{
		"internal/manifest/x.go":   {Data: []byte(`package manifest; import _ "go.yaml.in/yaml/v3"`)},
		"forges/gitlab/x.go":       {Data: []byte(`package gitlab; import _ "github.com/Jenish-1235/ras/internal/manifest"`)},
		"drivers/hosts/agent/x.go": {Data: []byte(`package agent; import ("time"; _ "github.com/Jenish-1235/ras/drivers/hosts"); var _ = time.Now`)},
		"internal/ui/x.go":         {Data: []byte(`package ui; import _ "crypto/rand"`)},
		"internal/config/x.go":     {Data: []byte(`package config; import "os"; var _ = os.Getenv("X")`)},
		"cmd/ras/x.go":             {Data: []byte(`package main; import ("time"; _ "github.com/Jenish-1235/ras/drivers/hosts"); var _ = time.Now`)},
		"examples/hello/x.go":      {Data: []byte(`package main; import "os"; var _ = os.Getenv("PORT")`)},
		"internal/engine/x.go":     {Data: []byte(`package engine; import "time"; var _ time.Duration = time.Second`)},
	}
	if got := violations(t, allowed); len(got) > 0 {
		t.Errorf("allowed code was refused: %q", got)
	}
}
