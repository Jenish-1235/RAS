package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/policy"
	"github.com/Jenish-1235/ras/internal/server"
	"github.com/Jenish-1235/ras/pkg/driver"
)

// around is RAS's surroundings in a test: one HTTPS server playing both
// RAS's own address and GitLab, and a GitLab whose name is on a tailnet.
func around(t *testing.T, view engine.View, keys string) *surroundings {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"ok":true}`)) })
	mux.HandleFunc("GET /oauth/discovery/keys", func(w http.ResponseWriter, _ *http.Request) {
		if keys == "" {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(keys))
	})
	web := httptest.NewTLSServer(mux)
	t.Cleanup(web.Close)
	return &surroundings{
		public: web.URL, gitlab: web.URL,
		stages: []engine.StageSpec{{Name: "staging", Target: "staging"}, {Name: "production", Target: "vms"}},
		kinds:  map[string]string{"staging": "hosts", "vms": "hosts"},
		view:   func(policy.Actor) (engine.View, error) { return view, nil },
		web:    web.Client(),
		lookup: func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("100.101.2.3")}, nil
		},
	}
}

func checked(t *testing.T, s *surroundings) map[string]server.Check {
	t.Helper()
	checks, err := s.check(context.Background(), policy.Actor{ID: "you"})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]server.Check{}
	for _, c := range checks {
		byName[c.Name] = c
	}
	return byName
}

func TestAFreshRASSaysWhatIsLeftToDoAndHowOnATailnet(t *testing.T) {
	s := around(t, engine.View{Targets: []engine.TargetView{{Name: "vms", Hosts: []driver.Host{{ID: "vm-1", Online: true}}}}}, `{"keys":[{"kid":"a"}]}`)
	checks, err := s.check(context.Background(), policy.Actor{ID: "you"})
	var order []string
	for _, c := range checks {
		order = append(order, c.Name)
	}
	if err != nil || strings.Join(order, ", ") != "HTTPS, GitLab, Machines, Repositories, GitLab reaches RAS, Pipelines reach RAS" {
		t.Fatalf("%v; checks in the order %v, want the order a person sets RAS up in", err, order)
	}
	got := checked(t, s)
	want := map[string]struct{ state, says string }{
		"HTTPS":               {isOK, "RAS answers at https://127.0.0.1"},
		"GitLab":              {isOK, "publishes the keys"},
		"GitLab reaches RAS":  {notYet, "Outbound requests, add RAS's name and address to the allowlist"},
		"Pipelines reach RAS": {notYet, `dns = ["100.100.100.100"]`},
		"Machines":            {notYet, "ras host add -target staging"},
		"Repositories":        {notYet, "ras attach"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d checks, want %d: %v", len(got), len(want), got)
	}
	for name, w := range want {
		c := got[name]
		if c.State != w.state || !strings.Contains(c.Said+" "+c.Fix, w.says) {
			t.Errorf("%s: %q, %q / %q; want %q saying %q", name, c.State, c.Said, c.Fix, w.state, w.says)
		}
	}
}

func TestARASThatHasSeenItsPipelinesAndMachinesIsAllOK(t *testing.T) {
	view := engine.View{
		Targets: []engine.TargetView{
			{Name: "staging", Hosts: []driver.Host{{ID: "s-1", Online: true}}},
			{Name: "vms", Hosts: []driver.Host{{ID: "vm-1", Online: true}, {ID: "vm-2"}}},
		},
		Services: []engine.ServiceView{
			{Service: engine.Service{Name: "web", Origin: &engine.Origin{ID: "14", Path: "shop/web"}}},
			{Service: engine.Service{Name: "api", Origin: &engine.Origin{ID: "14", Path: "shop/web"}}},
			{Service: engine.Service{Name: "links"}},
		},
	}
	s := around(t, view, `{"keys":[{"kid":"a"}]}`)
	seen := time.Date(2026, 11, 20, 9, 30, 0, 0, time.UTC).UnixNano()
	s.fetched.Store(seen)
	s.proved.Store(seen)
	got := checked(t, s)
	for name, c := range got {
		if c.State != isOK || c.Fix != "" {
			t.Errorf("%s: %q %q / %q, want ok and nothing to do", name, c.State, c.Said, c.Fix)
		}
	}
	if !strings.Contains(got["Machines"].Said, "staging 1 of 1, production 1 of 2") || got["Repositories"].Said != "Attached: shop/web." || !strings.Contains(got["GitLab reaches RAS"].Said, "2026-11-20 09:30 UTC") {
		t.Fatalf("machines %q, repositories %q, GitLab %q", got["Machines"].Said, got["Repositories"].Said, got["GitLab reaches RAS"].Said)
	}
}

func TestWhatIsBrokenSaysWhatWentWrongAndWhatToDo(t *testing.T) {
	s := around(t, engine.View{Targets: []engine.TargetView{
		{Name: "staging", Hosts: []driver.Host{{ID: "s-1"}}},
		{Name: "vms", Hosts: []driver.Host{{ID: "vm-1", Online: true}}},
	}}, "")
	s.public = "https://ras.invalid"
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return nil, errors.New("no such host") }
	got := checked(t, s)
	if c := got["HTTPS"]; c.State != toFix || !strings.Contains(c.Said, "https://ras.invalid") || !strings.Contains(c.Fix, "Caddyfile is three lines: ras.invalid {, then reverse_proxy 127.0.0.1:7300, then }") {
		t.Errorf("HTTPS: %q %q / %q, want the Caddy block for its name", c.State, c.Said, c.Fix)
	}
	if c := got["GitLab"]; c.State != toFix || !strings.Contains(c.Said, "502") || c.Fix != "Let RAS's machine reach GitLab on 443." {
		t.Errorf("GitLab: %q %q / %q, want GitLab's answer, and no tailnet in the fix", c.State, c.Said, c.Fix)
	}
	if c := got["GitLab reaches RAS"]; strings.Contains(c.Fix, "allowlist") {
		t.Errorf("GitLab reaches RAS: %q, want no tailnet hint for a GitLab off the tailnet", c.Fix)
	}
	if c := got["Machines"]; c.State != toFix || !strings.Contains(c.Said, "staging") || !strings.Contains(c.Fix, "journalctl -u ras-agent") {
		t.Errorf("Machines: %q %q / %q, want staging's silent machine named", c.State, c.Said, c.Fix)
	}
}

func TestOnlyWhatRASIsSetUpForIsChecked(t *testing.T) {
	s := around(t, engine.View{}, "")
	s.gitlab, s.kinds = "", map[string]string{"staging": "cloudflare-workers", "vms": "cloudflare-workers"}
	got := checked(t, s)
	if len(got) != 1 || got["HTTPS"].State != isOK {
		t.Fatalf("got %v, want HTTPS alone: no GitLab and no machines to check", got)
	}
}

func TestRasCheckPrintsEachCheckAndFailsOnlyWhenSomethingMustBePutRight(t *testing.T) {
	answer := `{"checks":[{"name":"HTTPS","state":"ok","said":"RAS answers."},{"name":"Machines","state":"not yet","said":"No machine has joined staging yet.","fix":"ras host add -target staging"}]}`
	ras := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/checks" || r.Header.Get("Authorization") != "Bearer person-token" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(answer))
	}))
	defer ras.Close()
	t.Setenv("RAS_URL", ras.URL)
	t.Setenv("RAS_TOKEN", "person-token")
	said, err := say(t, "check")
	if err != nil || !strings.Contains(said, "not yet  Machines: No machine has joined staging yet.\n         ras host add -target staging") {
		t.Fatalf("%v\n%s", err, said)
	}
	answer = strings.Replace(answer, `"state":"ok"`, `"state":"fix"`, 1)
	if _, err := say(t, "check"); err == nil || err.Error() != "1 thing to put right" {
		t.Fatalf("with one to fix: %v, want it to fail", err)
	}
	t.Setenv("RAS_TOKEN", "an-older-ras")
	if _, err := say(t, "check"); err == nil || !strings.Contains(err.Error(), "older than this ras program") {
		t.Fatalf("against a RAS without checks: %v", err)
	}
}
