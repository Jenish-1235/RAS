package router

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/drivers/hosts"
)

// service is a pretend service on this machine that says who it is and
// what it was told about the request.
func service(t *testing.T, name string) int {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, name+" host="+r.Host+" for="+r.Header.Get("X-Forwarded-For")+" proto="+r.Header.Get("X-Forwarded-Proto"))
	}))
	t.Cleanup(s.Close)
	return s.Listener.Addr().(*net.TCPAddr).Port
}

func routed(t *testing.T, routes string) (*Router, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "routes.json")
	if routes != "" {
		if err := os.WriteFile(file, []byte(`{"edge":[],"routes":`+routes+`}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := New(file, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := r.Load(); err != nil {
		t.Fatal(err)
	}
	return r, file
}

func ask(r http.Handler, host string, header ...string) (int, string) {
	req := httptest.NewRequest(http.MethodGet, "http://"+host+"/", nil)
	req.RemoteAddr = "100.80.1.5:51000"
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestEachNameReachesItsOwnService(t *testing.T) {
	vote, result := service(t, "vote"), service(t, "result")
	r, _ := routed(t, `[{"host":"vote.example.com","port":`+strconv.Itoa(vote)+`},{"host":"result.example.com","port":`+strconv.Itoa(result)+`}]`)
	for host, want := range map[string]string{"vote.example.com": "vote host=vote.example.com", "Result.Example.com:80": "result host=Result.Example.com:80", "other.example.com": "404"} {
		code, body := ask(r, host)
		if (want == "404" && code != http.StatusNotFound) || (want != "404" && !strings.HasPrefix(body, want)) {
			t.Errorf("%s: %d %q, want %s", host, code, body, want)
		}
	}
}

func TestTheRouteWithNoNameTakesEveryRequestAndNoRoutesTakeNone(t *testing.T) {
	front := service(t, "front")
	r, _ := routed(t, `[{"host":"","port":`+strconv.Itoa(front)+`}]`)
	if _, body := ask(r, "203.0.113.9"); !strings.HasPrefix(body, "front") {
		t.Fatalf("got %q, want the one way in", body)
	}
	if code, _ := ask(New("/no/routes/yet", r.log), "vote.example.com"); code != http.StatusNotFound {
		t.Fatalf("with no routes yet: %d, want 404", code)
	}
}

func TestABadFileLeavesTheRoutesAsTheyWere(t *testing.T) {
	front := service(t, "front")
	r, file := routed(t, `[{"host":"","port":`+strconv.Itoa(front)+`}]`)
	for _, bad := range []string{`{"routes":[{"host":"","port":`, `{"routes":[{"host":"evil.com/../x","port":80}]}`, `{"routes":[{"host":"a.example.com","port":0}]}`,
		`[{"host":"","port":1}]`, // the shape before there was an edge: an old file is never read as a new one
		`{"edge":["somewhere"],"routes":[]}`, `{"routes":[{"host":"","port":1,"internal":true}]}`} {
		if err := os.WriteFile(file, []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := r.Load(); err == nil {
			t.Errorf("%s was taken", bad)
		}
		if _, body := ask(r, "anything"); !strings.HasPrefix(body, "front") {
			t.Errorf("after %s: %q, want the routes before it", bad, body)
		}
	}
}

func TestARouteReachesOnlyThisMachine(t *testing.T) {
	r, _ := routed(t, `[{"host":"","port":1}]`)
	req := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	pr := &httputil.ProxyRequest{In: req, Out: req.Clone(req.Context())}
	r.routes.Load().any.Rewrite(pr)
	if pr.Out.URL.Host != "127.0.0.1:1" {
		t.Fatalf("the request goes to %s, want this machine", pr.Out.URL.Host)
	}
}

func TestTheServiceIsToldWhoAskedAndHowTheEdgeWasReached(t *testing.T) {
	front := service(t, "front")
	r, _ := routed(t, `[{"host":"","port":`+strconv.Itoa(front)+`}]`)
	_, body := ask(r, "vote.example.com", "X-Forwarded-Proto", "https")
	if !strings.Contains(body, "for=100.80.1.5") || !strings.Contains(body, "proto=https") {
		t.Fatalf("got %q, want the asker's address and the edge's https", body)
	}
	if _, body := ask(r, "vote.example.com"); !strings.Contains(body, "proto=http") {
		t.Fatalf("got %q, want http when no edge said otherwise", body)
	}
}

func TestTheFirstRequestOnThePortIsRoutedByTheLatestRoutes(t *testing.T) {
	front := service(t, "front")
	r, file := routed(t, "") // started before the agent wrote any route
	if err := os.WriteFile(file, []byte(`{"edge":[],"routes":[{"host":"","port":`+strconv.Itoa(front)+`}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	socket, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() { _ = r.serve(ctx, socket, &relays{log: r.log, open: map[string]*relay{}}) }()
	res, err := http.Get("http://" + socket.Addr().String() + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if body, _ := io.ReadAll(res.Body); res.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "front") {
		t.Fatalf("the first request got %d %q, want the route the agent wrote while the router waited", res.StatusCode, body)
	}
}

func TestARelayListensOnTheMachinesOwnAddressesNeverOnEveryOne(t *testing.T) {
	r, file := routed(t, "")
	if err := os.WriteFile(file, []byte(`{"edge":[],"routes":[],"relays":[{"listen":20003,"to":30006}],"gateway":"172.17.0.1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.Load(); err != nil {
		t.Fatal(err)
	}
	if got := r.routes.Load().relays; len(got) != 2 || got["127.0.0.1:20003"] != 30006 || got["172.17.0.1:20003"] != 30006 {
		t.Fatalf("relays on %v, want the port on loopback, for the agent, and on the gateway, for other repositories' containers", got)
	}
	if err := os.WriteFile(file, []byte(`{"edge":[],"routes":[],"relays":[{"listen":20003,"to":30006}],"gateway":"0.0.0.0"}`), 0o644); err == nil {
		if err := r.Load(); err == nil || !strings.Contains(err.Error(), "isn't one address of the machine") {
			t.Fatalf("got %v, want a gateway of every address refused", err)
		}
	}
	if got := r.routes.Load().relays; got["172.17.0.1:20003"] != 30006 {
		t.Fatalf("relays on %v after a refused file, want the routes before it kept", got)
	}
}

func TestTheRoutersOwnAnswersSaySo(t *testing.T) {
	for _, c := range []struct{ routes, want string }{
		{`[{"host":"","port":1}]`, "no answer"}, // nothing listens on port 1
		{"", "no route"},
	} {
		r, _ := routed(t, c.routes)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://vote.example.com/", nil))
		if rec.Header().Get(hosts.RouterAnswer) != c.want {
			t.Errorf("%d %q, want an answer the router marks %q", rec.Code, rec.Header().Get(hosts.RouterAnswer), c.want)
		}
	}
}

func TestAnInternalNameAnswersOnlyFromInside(t *testing.T) {
	admin, shop := service(t, "admin"), service(t, "shop")
	file := filepath.Join(t.TempDir(), "routes.json")
	routes := `{"edge":["100.80.1.0/24"],"routes":[{"host":"admin.example.com","port":` + strconv.Itoa(admin) + `,"internal":true},{"host":"shop.example.com","port":` + strconv.Itoa(shop) + `}]}`
	if err := os.WriteFile(file, []byte(routes), 0o644); err != nil {
		t.Fatal(err)
	}
	r := New(file, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := r.Load(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		from, host, header, want string
	}{
		{"100.90.0.7:51000", "admin.example.com", "", "admin"},                   // a person inside
		{"100.80.1.5:51000", "admin.example.com", "", "no route"},                // through the edge
		{"100.90.0.7:51000", "admin.example.com", "X-Forwarded-For", "no route"}, // says it was forwarded
		{"100.90.0.7:51000", "admin.example.com", "Forwarded", "no route"},
		{"100.80.1.5:51000", "shop.example.com", "X-Forwarded-For", "shop"}, // the public name, from anywhere
		{"[::ffff:100.80.1.5]:51000", "admin.example.com", "", "no route"},  // the edge, written as IPv6
	} {
		req := httptest.NewRequest(http.MethodGet, "http://"+c.host+"/", nil)
		req.RemoteAddr = c.from
		if c.header != "" {
			req.Header.Set(c.header, "203.0.113.9")
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		got := rec.Header().Get(hosts.RouterAnswer)
		if got == "" {
			got = strings.Fields(rec.Body.String())[0]
		}
		if got != c.want {
			t.Errorf("%s asking for %s with %q: got %q, want %q", c.from, c.host, c.header, got, c.want)
		}
	}
}

func TestTheRelaysRunWhileSomethingElseHoldsPort80(t *testing.T) {
	slot, platform := echo(t, "catalog"), freePort(t)
	held, err := net.Listen("tcp", "127.0.0.1:0") // someone else's program on the router's port
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	file := filepath.Join(t.TempDir(), "routes.json")
	if err := os.WriteFile(file, []byte(`{"edge":[],"routes":[],"relays":[{"listen":`+strconv.Itoa(platform)+`,"to":`+strconv.Itoa(slot)+`}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r := New(file, slog.New(slog.NewTextHandler(io.Discard, nil)))
	go func() { _ = r.Run(t.Context(), held.Addr().String()) }()
	conn, in := dial(t, platform)
	defer conn.Close()
	if got := say(t, conn, in, "ping"); got != "catalog ping" {
		t.Fatalf("got %q: want the platform port relayed though the router can't have port 80", got)
	}
}

func TestTheRouterCountsWhatEachVersionsRequestsDid(t *testing.T) {
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/fail") {
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer broken.Close()
	port := broken.Listener.Addr().(*net.TCPAddr).Port
	r, _ := routed(t, `[{"host":"shop.example.com","port":`+strconv.Itoa(port)+`},{"host":"gone.example.com","port":1}]`)
	for _, path := range []string{"/", "/", "/fail"} {
		ask(r, "shop.example.com"+path)
	}
	ask(r, "gone.example.com")    // nothing answers: the router's 502 is a failure too
	ask(r, "nowhere.example.com") // a 404 for no route belongs to no version
	r.Traffic = filepath.Join(t.TempDir(), "traffic.json")
	r.tell(time.Now())
	raw, _ := os.ReadFile(r.Traffic)
	var got map[string]hosts.Traffic
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	shop, gone := got[strconv.Itoa(port)], got["1"]
	if shop.Requests != 3 || shop.Failures != 1 || gone.Requests != 1 || gone.Failures != 1 || len(got) != 2 {
		t.Fatalf("got %+v, want the shop's 3 requests with 1 failure, and the unanswered one", got)
	}
	if later := r.counts.minute(time.Now().Add(2 * time.Minute)); len(later) != 0 {
		t.Fatalf("a minute later the count still says %+v", later)
	}
}

func TestAWebsocketCountsAsARequestNotAFailureOrALatency(t *testing.T) {
	socket := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_ = rw.Flush()
		time.Sleep(300 * time.Millisecond) // the socket stays open a while; that is no latency
	}))
	defer socket.Close()
	port := socket.Listener.Addr().(*net.TCPAddr).Port
	r, _ := routed(t, `[{"host":"","port":`+strconv.Itoa(port)+`}]`)
	front := httptest.NewServer(r)
	defer front.Close()
	conn, err := net.Dial("tcp", front.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprint(conn, "GET / HTTP/1.1\r\nHost: chat.example.com\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
	_, _ = io.ReadAll(conn) // until the service closes its side
	_ = conn.Close()        // and the person theirs: the socket is over
	for range 100 {         // the router records once the socket has closed
		if got := r.counts.minute(time.Now())[strconv.Itoa(port)]; got.Requests == 1 {
			if got.Failures != 0 || got.P95 != 0 {
				t.Fatalf("got %+v, want one request, no failure and no timing", got)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the websocket was never counted")
}
