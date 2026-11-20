package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Jenish-1235/ras/internal/config"
)

// answeringAt makes every name the pretend machine asks about resolve to
// ip and answer from one HTTPS server, as RAS's own address and GitLab.
func answeringAt(t *testing.T, machine *setup, ip string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"ok":true}`)) })
	mux.HandleFunc("GET /oauth/discovery/keys", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"keys":[{"kid":"a"}]}`)) })
	web := httptest.NewTLSServer(mux)
	t.Cleanup(web.Close)
	machine.web = &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // a test server's own certificate
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, web.Listener.Addr().String())
		},
	}}
	machine.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(ip)}, nil
	}
}

// onATailnet puts the pretend machine on a tailnet as ras-1.tail1234.ts.net,
// with GitLab on it too. served is what `tailscale serve status --json`
// says; the commands Tailscale was given are returned.
func onATailnet(t *testing.T, machine *setup, certs bool, served string) *[]string {
	t.Helper()
	answeringAt(t, machine, "100.70.0.9")
	domains := `[]`
	if certs {
		domains = `["ras-1.tail1234.ts.net"]`
	}
	told := &[]string{}
	machine.tailscale = func(_ context.Context, args ...string) ([]byte, error) {
		*told = append(*told, strings.Join(args, " "))
		switch strings.Join(args, " ") {
		case "status --json":
			return []byte(`{"BackendState":"Running","Self":{"DNSName":"ras-1.tail1234.ts.net.","TailscaleIPs":["100.67.1.2"]},"CertDomains":` + domains + `}`), nil
		case "serve status --json":
			return []byte(served), nil
		case "serve --bg 7300":
			return nil, nil
		}
		return nil, errors.New("not a command init gives")
	}
	return told
}

func TestInitAsksOnlyWhatItCantFindOutAndServesRASOnTheTailnet(t *testing.T) {
	machine, started := pretendMachine(t)
	told := onATailnet(t, &machine, true, `{}`)
	var out bytes.Buffer
	a, err := machine.interview(context.Background(), strings.NewReader("\nhttps://gitlab.tail1234.ts.net/\n\nalice\n"), &out)
	if err != nil {
		t.Fatal(err)
	}
	if a.address != "https://ras-1.tail1234.ts.net" || a.gitlab != "https://gitlab.tail1234.ts.net" || strings.Join(a.stages, ",") != "staging,production" || a.name != "alice" {
		t.Fatalf("answers = %+v", a)
	}
	if _, err := os.Stat(filepath.Join(machine.root, "etc/ras/ras.json")); err == nil || len(*started) != 0 {
		t.Fatal("asking changed the machine")
	}
	if err := initServer(context.Background(), machine, a, "", &out); err != nil {
		t.Fatal(err)
	}
	said := out.String()
	for _, want := range []string{
		"RAS will run on this machine, ras-1",
		"It is on your tailnet as ras-1.tail1234.ts.net.",
		"publishes the keys",
		"add ras-1.tail1234.ts.net and 100.67.1.2 to the allowlist",
		"RAS answers at https://ras-1.tail1234.ts.net.",
		"Open https://ras-1.tail1234.ts.net and paste the token above",
		"  1. On your own machine: export RAS_URL=https://ras-1.tail1234.ts.net",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("it never said %q", want)
		}
	}
	if strings.Contains(said, "Caddy") || !strings.Contains(strings.Join(*told, "; "), "serve --bg 7300") {
		t.Fatalf("Tailscale was told: %v\nit said:\n%s", *told, said)
	}
	if settings, err := config.Load(filepath.Join(machine.root, "etc/ras/ras.json")); err != nil || settings.PublicURL != a.address || settings.Actors[0].ID != "alice" {
		t.Fatalf("settings: %+v %v", settings, err)
	}
}

func TestInitAsksAgainForWhatItCantTakeAndPointsAtCaddyOffATailnet(t *testing.T) {
	machine, _ := pretendMachine(t)
	var out bytes.Buffer
	a, err := machine.interview(context.Background(), strings.NewReader("http://ras.example.com\nhttps://ras.example.com\n\nStaging One\n\nmy name\n\n"), &out)
	if err != nil {
		t.Fatal(err)
	}
	if a.address != "https://ras.example.com" || a.gitlab != "" || strings.Join(a.stages, ",") != "staging,production" || a.name != "admin" {
		t.Fatalf("answers = %+v", a)
	}
	said := out.String()
	for _, want := range []string{"isn't HTTPS", `"Staging One" can't be a stage's name`, `"my name" can't be a name here`} {
		if !strings.Contains(said, want) {
			t.Errorf("it never said %q:\n%s", want, said)
		}
	}
	out.Reset()
	if err := initServer(context.Background(), machine, a, "", &out); err != nil {
		t.Fatal(err)
	}
	if said := out.String(); !strings.Contains(said, "  1. Put it behind TLS at https://ras.example.com. With Caddy, /etc/caddy/Caddyfile is three lines: ras.example.com {, then reverse_proxy 127.0.0.1:7300, then }") {
		t.Fatalf("it said:\n%s", said)
	}
}

func TestInitStoppedPartwayChangesNothing(t *testing.T) {
	machine, started := pretendMachine(t)
	onATailnet(t, &machine, true, `{}`)
	_, err := machine.interview(context.Background(), strings.NewReader("\nhttps://gitlab.example.com\n"), &bytes.Buffer{})
	if !errors.Is(err, errNotSetUp) || len(*started) != 0 {
		t.Fatalf("got %v and %v started, want a stop with nothing changed", err, *started)
	}
	if entries, _ := os.ReadDir(machine.root); len(entries) != 1 {
		t.Fatalf("the machine has %d entries, want only the program", len(entries))
	}
}

func TestInitNeverTakesOverWhatTheTailnetAlreadyServes(t *testing.T) {
	theirs := `{"Web":{"ras-1.tail1234.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:3000"}}}}}`
	ours := `{"Web":{"ras-1.tail1234.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:7300"}}}}}`
	for name, c := range map[string]struct {
		certs  bool
		served string
		todo   string
	}{
		"something else on 443":    {true, theirs, "already serves ras-1.tail1234.ts.net:443/ on 443, to http://127.0.0.1:3000, so RAS left it alone"},
		"443 forwarded":            {true, `{"TCP":{"443":{"TCPForward":"127.0.0.1:8443"}}}`, "already forwards 443 to 127.0.0.1:8443"},
		"certificates off":         {false, `{}`, "Turn on HTTPS certificates"},
		"RAS served there already": {true, ours, ""},
	} {
		machine, _ := pretendMachine(t)
		told := onATailnet(t, &machine, c.certs, c.served)
		todo := machine.serveTailnet(context.Background(), machine.tailnet(context.Background()), "https://ras-1.tail1234.ts.net", &bytes.Buffer{})
		if (c.todo == "" && todo != "") || !strings.Contains(todo, c.todo) || strings.Contains(strings.Join(*told, "; "), "serve --bg") {
			t.Errorf("%s: %q, Tailscale told %v; want %q and nothing served", name, todo, *told, c.todo)
		}
	}
}

// withApt gives the pretend machine apt, recording what it is asked, and
// failing when fail is set.
func withApt(machine *setup, fail error) *[]string {
	asked := &[]string{}
	machine.aptGet = func(_ context.Context, args ...string) error {
		*asked = append(*asked, strings.Join(args, " "))
		return fail
	}
	return asked
}

func TestInitInstallsCaddyWhereNoWebServerRuns(t *testing.T) {
	machine, started := pretendMachine(t)
	answeringAt(t, &machine, "203.0.113.7")
	apt := withApt(&machine, nil)
	var out bytes.Buffer
	a, err := machine.interview(context.Background(), strings.NewReader("https://ras.example.com\n\n\n\n\n"), &out)
	if err != nil || !a.caddy {
		t.Fatalf("answers %+v, %v; want Caddy installed", a, err)
	}
	if len(*apt) != 0 {
		t.Fatal("asking installed something")
	}
	if err := initServer(context.Background(), machine, a, "", &out); err != nil {
		t.Fatal(err)
	}
	caddyfile, _ := read(t, machine, "etc/caddy/Caddyfile")
	said := out.String()
	if strings.Join(*apt, "; ") != "update; install -y caddy" || caddyfile != "ras.example.com {\n\treverse_proxy 127.0.0.1:7300\n}\n" || !slices.Contains(*started, "reload caddy") {
		t.Fatalf("apt %v, systemctl %v, Caddyfile %q", *apt, *started, caddyfile)
	}
	if !strings.Contains(said, "RAS answers at https://ras.example.com.") || !strings.Contains(said, "Open https://ras.example.com and paste") || strings.Contains(said, "Put it behind TLS") {
		t.Fatalf("it said:\n%s", said)
	}
}

func TestInitLeavesAWebServerItFindsAlone(t *testing.T) {
	for name, there := range map[string]func(*setup){
		"something on 443":      func(m *setup) { m.listening = func(port int) bool { return port == 443 } },
		"a Caddyfile":           func(m *setup) { _ = m.write("etc/caddy/Caddyfile", 0o644, "example.com { file_server }\n") },
		"a machine with no apt": func(m *setup) { m.aptGet = nil },
	} {
		machine, _ := pretendMachine(t)
		answeringAt(t, &machine, "203.0.113.7")
		apt := withApt(&machine, nil)
		there(&machine)
		var out bytes.Buffer
		a, err := machine.interview(context.Background(), strings.NewReader("https://ras.example.com\n\n\n\n"), &out)
		if err == nil {
			err = initServer(context.Background(), machine, a, "", &out)
		}
		if err != nil || a.caddy || len(*apt) != 0 || !strings.Contains(out.String(), "1. Put it behind TLS at https://ras.example.com") {
			t.Errorf("%s: %v, apt %v, it said:\n%s", name, err, *apt, out.String())
		}
	}
}

func TestInitSaysWhatIsLeftWhenCaddyCantBeHadOrTheNameIsWrong(t *testing.T) {
	machine, _ := pretendMachine(t)
	withApt(&machine, errors.New("E: Unable to locate package caddy"))
	var out bytes.Buffer
	a, err := machine.interview(context.Background(), strings.NewReader("https://ras.example.com\n\n\n\n\n"), &out)
	if err == nil {
		err = initServer(context.Background(), machine, a, "", &out)
	}
	said := out.String()
	if err != nil || !strings.Contains(said, "ras.example.com doesn't resolve yet") || !strings.Contains(said, "1. Caddy couldn't be set up: E: Unable to locate package caddy") {
		t.Fatalf("%v, it said:\n%s", err, said)
	}
}
