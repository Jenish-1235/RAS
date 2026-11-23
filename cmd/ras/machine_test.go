package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jenish-1235/ras/internal/config"
)

// pretendMachine is a machine whose files go in a folder of the test's and
// whose services are only said to start.
func pretendMachine(t *testing.T) (setup, *[]string) {
	t.Helper()
	root := t.TempDir()
	program := filepath.Join(root, "ras")
	if err := os.WriteFile(program, []byte("the ras program"), 0o755); err != nil {
		t.Fatal(err)
	}
	started := &[]string{}
	return setup{root: root, program: program, name: "ras-1", systemctl: func(_ context.Context, args ...string) error {
		*started = append(*started, strings.Join(args, " "))
		return nil
	}, tailscale: func(context.Context, ...string) ([]byte, error) { return nil, exec.ErrNotFound },
		lookup:    func(context.Context, string, string) ([]netip.Addr, error) { return nil, errors.New("no such host") },
		listening: func(int) bool { return false }}, started
}

func read(t *testing.T, machine setup, name string) (string, os.FileMode) {
	t.Helper()
	path := filepath.Join(machine.root, name)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	return string(raw), info.Mode().Perm()
}

func TestJoinMakesTheMachinesTokenOnTheMachineAndSendsRASOnlyItsHash(t *testing.T) {
	var sent struct{ Code, TokenSha256 string }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/agent/join" || json.NewDecoder(r.Body).Decode(&sent) != nil {
			http.NotFound(w, r)
			return
		}
		if sent.Code != "the-code" {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error": {"message": "That join code isn't good."}}`)
			return
		}
		io.WriteString(w, `{"id": "staging-2", "target": "staging"}`)
	}))
	defer server.Close()
	machine, started := pretendMachine(t)
	var out bytes.Buffer

	if err := join(context.Background(), machine, server.URL, "a-guess", &out); err == nil || !strings.Contains(err.Error(), "isn't good") {
		t.Fatalf("got %v, want RAS's refusal", err)
	}
	if _, err := os.Stat(filepath.Join(machine.root, "etc/ras/agent.env")); err == nil || len(*started) != 0 {
		t.Fatal("a machine RAS refused kept a token or started an agent")
	}

	if err := join(context.Background(), machine, server.URL, "the-code", &out); err != nil {
		t.Fatal(err)
	}
	env, mode := read(t, machine, "etc/ras/agent.env")
	token := strings.TrimSpace(env[strings.Index(env, "RAS_AGENT_TOKEN=")+len("RAS_AGENT_TOKEN="):])
	sum := sha256.Sum256([]byte(token))
	if mode != 0o600 || !strings.Contains(env, "RAS_URL="+server.URL+"\n") || hex.EncodeToString(sum[:]) != sent.TokenSha256 {
		t.Fatalf("agent.env (mode %o) doesn't hold the token whose hash RAS was sent", mode)
	}
	if strings.Contains(out.String(), token) {
		t.Fatal("the machine's token was printed")
	}
	unit, _ := read(t, machine, "etc/systemd/system/ras-agent.service")
	if !strings.Contains(unit, "ExecStart="+machine.program+" agent -dir /var/lib/ras") {
		t.Fatalf("the unit is:\n%s", unit)
	}
	if got := strings.Join(*started, ", "); got != "daemon-reload, enable ras-agent.service, restart ras-agent.service" {
		t.Fatalf("systemctl was asked: %s", got)
	}
	if !strings.Contains(out.String(), "This machine is staging-2, one of staging.") {
		t.Fatalf("it said:\n%s", out.String())
	}
}

func TestInitWritesSettingsRASStartsWithAndShowsTheTokenOnce(t *testing.T) {
	machine, started := pretendMachine(t)
	var out bytes.Buffer
	err := initServer(context.Background(), machine, answers{address: "https://ras.example.com/", gitlab: "https://gitlab.example.com", stages: []string{"staging", "production"}, name: "maya"}, "", &out)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := config.Load(filepath.Join(machine.root, "etc/ras/ras.json"))
	if err != nil {
		t.Fatal(err)
	}
	if settings.PublicURL != "https://ras.example.com" || settings.Forge == nil || settings.Forge.URL != "https://gitlab.example.com" || settings.CLI == "" {
		t.Fatalf("settings = %+v", settings)
	}
	if len(settings.Targets) != 2 || settings.Targets[1].Name != "production" || settings.Targets[1].Kind != "hosts" || !strings.Contains(string(settings.Path), `"target": "production"`) {
		t.Fatalf("targets = %+v, path = %s; want a group of machines and a stage for each", settings.Targets, settings.Path)
	}
	said := out.String()
	token := said[strings.Index(said, "ras_"):]
	token = token[:strings.IndexAny(token, " \n")]
	sum := sha256.Sum256([]byte(token))
	if len(settings.Actors) != 1 || settings.Actors[0].Kind != "person" || settings.Actors[0].ID != "maya" || settings.Actors[0].TokenSHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("actors = %+v, want maya, known by the hash of the token shown", settings.Actors)
	}
	if raw, _ := read(t, machine, "etc/ras/ras.json"); strings.Contains(raw, token) {
		t.Fatal("the settings file holds the token itself")
	}
	sums, _ := read(t, machine, "var/lib/ras-server/cli/SHA256SUMS")
	offered := sha256.Sum256([]byte("the ras program"))
	if !strings.HasPrefix(sums, hex.EncodeToString(offered[:])+"  ras-linux-") {
		t.Fatalf("SHA256SUMS = %q, want the checksum of the program RAS offers", sums)
	}
	unit, _ := read(t, machine, "etc/systemd/system/ras.service")
	if !strings.Contains(unit, "serve -config /etc/ras/ras.json") || !strings.Contains(unit, "DynamicUser=yes") {
		t.Fatalf("the unit is:\n%s", unit)
	}
	if got := strings.Join(*started, ", "); got != "daemon-reload, enable ras.service, restart ras.service" {
		t.Fatalf("systemctl was asked: %s", got)
	}

	// A second run must not make a second token or touch what is there.
	if err := initServer(context.Background(), machine, answers{address: "https://ras.example.com", gitlab: "", stages: []string{"staging"}, name: "maya"}, "", &out); err == nil || !strings.Contains(err.Error(), "set up here before") {
		t.Fatalf("got %v, want a machine that was set up left alone", err)
	}
}

func TestInitRefusesWhatItCannotSetUp(t *testing.T) {
	for want, try := range map[string][3]string{
		"say where RAS will be reached": {"ras.example.com", "", "staging"},
		"-gitlab is your GitLab":        {"https://ras.example.com", "gitlab.example.com", "staging"},
		"isn't HTTPS":                   {"http://ras.example.com", "https://gitlab.example.com", "staging"},
		"can't be a stage's name":       {"https://ras.example.com", "", "Staging One"},
	} {
		machine, started := pretendMachine(t)
		err := initServer(context.Background(), machine, answers{address: try[0], gitlab: try[1], stages: strings.Split(try[2], ","), name: "maya"}, "", io.Discard)
		if err == nil || !strings.Contains(err.Error(), want) || len(*started) != 0 {
			t.Errorf("got %v, want a refusal about %q and nothing started", err, want)
		}
	}
}

func TestHostAddPrintsTheOneLineToRunOnTheMachine(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Target, Name string }
		if r.URL.Path != "/api/hosts" || json.NewDecoder(r.Body).Decode(&in) != nil || in.Target != "staging" || in.Name != "staging-9" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"code": "ras_the-code", "target": "staging", "expires": "2099-01-01T00:00:00Z"}`)
	}))
	defer server.Close()
	t.Setenv("RAS_URL", server.URL)
	t.Setenv("RAS_TOKEN", "a-person's-token")

	said, err := say(t, "host", "add", "-target", "staging", "-name", "staging-9")
	if err != nil || !strings.Contains(said, "curl -fsSL "+server.URL+"/join.sh | sudo sh -s -- ras_the-code") {
		t.Fatalf("it said:\n%s\n%v", said, err)
	}
	if _, err := say(t, "host", "add"); err == nil || !strings.Contains(err.Error(), "-target") {
		t.Fatalf("got %v, want to be asked which group of machines", err)
	}
}

func TestInitThatFailsLeavesNoSettingsBehind(t *testing.T) {
	machine, _ := pretendMachine(t)
	machine.systemctl = func(context.Context, ...string) error { return errors.New("the port is taken") }
	if err := initServer(context.Background(), machine, answers{address: "https://ras.example.com", gitlab: "", stages: []string{"staging"}, name: "maya"}, "", io.Discard); err == nil {
		t.Fatal("init said it worked though RAS never started")
	}
	if _, err := os.Stat(filepath.Join(machine.root, "etc/ras/ras.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the settings, with the hash of a token nobody was shown, were left: %v", err)
	}
	machine.systemctl = func(context.Context, ...string) error { return nil }
	if err := initServer(context.Background(), machine, answers{address: "https://ras.example.com", gitlab: "", stages: []string{"staging"}, name: "maya"}, "", io.Discard); err != nil {
		t.Fatalf("init didn't work the second time: %v", err)
	}
}

func TestInitWithATokenFileKeepsTheTokenOutOfWhatItSays(t *testing.T) {
	machine, _ := pretendMachine(t)
	var out bytes.Buffer
	if err := initServer(context.Background(), machine, answers{address: "https://ras.example.com", gitlab: "", stages: []string{"staging"}, name: "maya"}, "/root/ras-token", &out); err != nil {
		t.Fatal(err)
	}
	held, mode := read(t, machine, "root/ras-token")
	token := strings.TrimSpace(held)
	sum := sha256.Sum256([]byte(token))
	settings, err := config.Load(filepath.Join(machine.root, "etc/ras/ras.json"))
	if err != nil {
		t.Fatal(err)
	}
	if mode != 0o600 || !strings.HasPrefix(token, "ras_") || settings.Actors[0].TokenSHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("the file (mode %o) doesn't hold the token whose hash RAS keeps", mode)
	}
	if said := out.String(); strings.Contains(said, token) || !strings.Contains(said, "Your token is in /root/ras-token") {
		t.Fatalf("it said:\n%s", said)
	}
}

func TestInitRefusesATokenFileItCouldLoseOrOverwrite(t *testing.T) {
	for want, file := range map[string]string{
		"takes a full path": "ras-token",
		"is already there":  "/root/ras-token",
	} {
		machine, started := pretendMachine(t)
		if err := machine.write("root/ras-token", 0o600, "someone's token\n"); err != nil {
			t.Fatal(err)
		}
		err := initServer(context.Background(), machine, answers{address: "https://ras.example.com", gitlab: "", stages: []string{"staging"}, name: "maya"}, file, io.Discard)
		if err == nil || !strings.Contains(err.Error(), want) || len(*started) != 0 {
			t.Errorf("got %v, want a refusal about %q and nothing started", err, want)
		}
		if _, err := os.Stat(filepath.Join(machine.root, "etc/ras/ras.json")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("settings were written though %q was refused", file)
		}
		if kept, _ := read(t, machine, "root/ras-token"); kept != "someone's token\n" {
			t.Errorf("the file that was there now holds %q", kept)
		}
	}
}

func TestInitThatFailsTakesItsTokenFileAway(t *testing.T) {
	machine, _ := pretendMachine(t)
	machine.systemctl = func(context.Context, ...string) error { return errors.New("the port is taken") }
	if err := initServer(context.Background(), machine, answers{address: "https://ras.example.com", gitlab: "", stages: []string{"staging"}, name: "maya"}, "/root/ras-token", io.Discard); err == nil {
		t.Fatal("init said it worked though RAS never started")
	}
	if _, err := os.Stat(filepath.Join(machine.root, "root/ras-token")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the token of settings that were taken away was left: %v", err)
	}
	machine.systemctl = func(context.Context, ...string) error { return nil }
	if err := initServer(context.Background(), machine, answers{address: "https://ras.example.com", gitlab: "", stages: []string{"staging"}, name: "maya"}, "/root/ras-token", io.Discard); err != nil {
		t.Fatalf("init didn't work the second time with the same file: %v", err)
	}
}

func TestAFileWrittenOnAMachineHasTheModeItIsWrittenWith(t *testing.T) {
	machine, _ := pretendMachine(t)
	loose := filepath.Join(machine.root, "etc/ras/agent.env")
	if err := os.MkdirAll(filepath.Dir(loose), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(loose, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := machine.write("etc/ras/agent.env", 0o600, "RAS_AGENT_TOKEN=x\n"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(loose); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the token's file is %v, %v; want 0600 though one readable by all was there", info.Mode(), err)
	}
}

func TestTheRouterUnitIsPutInPlaceOnceAndNeverRestartedForNothing(t *testing.T) {
	machine, started := pretendMachine(t)
	unit := strings.NewReplacer("{program}", machine.program, "{routes}", "/etc/ras-router/routes.json", "{sum}", sumOf(machine.program)).Replace(routerUnit)
	if err := machine.keep(context.Background(), "ras-router.service", unit); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(*started, ", "); got != "daemon-reload, enable ras-router.service, restart ras-router.service" {
		t.Fatalf("systemctl was asked: %s", got)
	}
	written, _ := read(t, machine, "etc/systemd/system/ras-router.service")
	if !strings.Contains(written, machine.program+" router -routes /etc/ras-router/routes.json -listen :80") || !strings.Contains(written, "DynamicUser=yes") || !strings.Contains(written, "CapabilityBoundingSet=CAP_NET_BIND_SERVICE") {
		t.Fatalf("the unit is:\n%s", written)
	}
	*started = nil
	if err := machine.keep(context.Background(), "ras-router.service", unit); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(*started, ", "); got != "enable --now ras-router.service" {
		t.Fatalf("the agent starting again asked systemctl: %s; want the router left running", got)
	}
}

func TestTheRouterStartsAgainWhenTheProgramChanges(t *testing.T) {
	machine, started := pretendMachine(t)
	unit := func() string {
		return strings.NewReplacer("{program}", machine.program, "{routes}", "/r.json", "{sum}", sumOf(machine.program)).Replace(routerUnit)
	}
	if err := machine.keep(context.Background(), "ras-router.service", unit()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(machine.program, []byte("the next ras program"), 0o755); err != nil {
		t.Fatal(err)
	}
	*started = nil
	if err := machine.keep(context.Background(), "ras-router.service", unit()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(*started, ", "); !strings.Contains(got, "restart ras-router.service") {
		t.Fatalf("after an upgrade systemctl was asked: %s; want the router started again on the new program", got)
	}
}

func TestAnEdgeIsAddressesOrRanges(t *testing.T) {
	got, err := ranges([]string{"100.80.1.5", "10.0.0.7/24", "fd7a::1"})
	if err != nil || strings.Join(got, " ") != "100.80.1.5/32 10.0.0.0/24 fd7a::1/128" {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := ranges([]string{"the-edge"}); err == nil {
		t.Fatal("a name was taken as an edge")
	}
}
