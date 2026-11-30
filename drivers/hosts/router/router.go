// Package router is the program on each machine of a hosts target that
// owns port 80. It sends each request to the service its hostname names,
// on a port of the machine itself, from the routes the agent writes.
package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Jenish-1235/ras/drivers/hosts"
)

// hostname is a name a route may answer to: lower-case DNS labels.
var hostname = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)

// Router answers requests by their hostname. It is safe for concurrent use.
type Router struct {
	// Traffic, when set, is where the router writes every second what the
	// requests it routed did over the last minute, by port.
	Traffic string
	counts  traffic
	file    string
	log     *slog.Logger
	routes  atomic.Pointer[table]
	read    []byte // the file as last taken, so an unchanged one is not parsed again
}

type table struct { // one set of routes
	byHost   map[string]*httputil.ReverseProxy
	internal map[string]bool // the names that answer only from inside
	edge     []netip.Prefix  // where the public way in comes from
	relays   map[string]int  // where a platform port is listened on (loopback, the gateway) to the port of the slot that runs it
	portOf   map[string]int  // by name: the port its requests go to, for counting them
	anyPort  int
	any      *httputil.ReverseProxy // the route with no hostname, which takes every request
}

// forwarded are the headers an edge writes. They can take access away,
// never grant it: anyone can write one, nobody can fake where a TCP
// connection comes from.
var forwarded = []string{"Forwarded", "X-Forwarded-For", "X-Real-Ip", "Cf-Connecting-Ip"}

// inside reports whether a request may reach an internal name: it came
// from somewhere other than the edge, and says it wasn't forwarded.
func (t *table) inside(req *http.Request) bool {
	for _, h := range forwarded {
		if req.Header.Get(h) != "" {
			return false
		}
	}
	from, err := netip.ParseAddrPort(req.RemoteAddr)
	if err != nil {
		return false
	}
	for _, edge := range t.edge {
		if edge.Contains(from.Addr().Unmap()) {
			return false
		}
	}
	return true
}

// New returns a router that takes its routes from file, with none until Load.
func New(file string, log *slog.Logger) *Router {
	r := &Router{file: file, log: log}
	r.routes.Store(&table{})
	return r
}

// Load reads the routes file when it has changed. A file that isn't there
// yet means no routes. A file that can't be taken leaves the routes as
// they were, so a half-written file never takes a site down.
func (r *Router) Load() error {
	raw, err := os.ReadFile(r.file)
	switch {
	case errors.Is(err, os.ErrNotExist):
		raw = []byte(`{"routes":[]}`)
	case err != nil:
		return err
	}
	if bytes.Equal(raw, r.read) {
		return nil
	}
	var routes hosts.Routes
	if err := json.Unmarshal(raw, &routes); err != nil {
		return fmt.Errorf("%s: %w; the routes before it stay", r.file, err)
	}
	t := &table{byHost: map[string]*httputil.ReverseProxy{}, internal: map[string]bool{}, relays: map[string]int{}, portOf: map[string]int{}}
	at := []string{"127.0.0.1"}
	if routes.Gateway != "" {
		gateway, err := netip.ParseAddr(routes.Gateway)
		if err != nil || gateway.IsUnspecified() {
			return fmt.Errorf("%s: the gateway %q isn't one address of the machine; the routes before it stay", r.file, routes.Gateway)
		}
		at = append(at, gateway.String())
	}
	for _, relay := range routes.Relays {
		if relay.Listen < 1 || relay.Listen > 65535 || relay.To < 1 || relay.To > 65535 || relay.Listen == relay.To {
			return fmt.Errorf("%s: %d to %d isn't a relay; the routes before it stay", r.file, relay.Listen, relay.To)
		}
		for _, address := range at {
			t.relays[net.JoinHostPort(address, strconv.Itoa(relay.Listen))] = relay.To
		}
	}
	for _, edge := range routes.Edge {
		prefix, err := netip.ParsePrefix(edge)
		if err != nil {
			return fmt.Errorf("%s: the edge %q isn't an address range; the routes before it stay", r.file, edge)
		}
		t.edge = append(t.edge, prefix)
	}
	for _, route := range routes.Routes {
		switch {
		case (route.Host != "" && !hostname.MatchString(route.Host)) || route.Port < 1 || route.Port > 65535:
			return fmt.Errorf("%s: %q to port %d isn't a route; the routes before it stay", r.file, route.Host, route.Port)
		case route.Host == "" && route.Internal:
			return fmt.Errorf("%s: an internal route needs a name; the routes before it stay", r.file)
		case route.Host == "":
			t.any, t.anyPort = r.to(route.Port), route.Port
		default:
			t.byHost[route.Host], t.internal[route.Host], t.portOf[route.Host] = r.to(route.Port), route.Internal, route.Port
		}
	}
	r.read = raw
	r.routes.Store(t)
	return nil
}

// to returns a proxy to one port of this machine, and nowhere else.
func (r *Router) to(port int) *httputil.ReverseProxy {
	target := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)}
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.SetXForwarded()
			pr.Out.Host = pr.In.Host
			// HTTPS ends at the team's edge, which says so; this hop is
			// plain HTTP, and saying that would send the app's links there.
			if proto := pr.In.Header.Get("X-Forwarded-Proto"); proto != "" {
				pr.Out.Header.Set("X-Forwarded-Proto", proto)
			}
		},
		// Each piece of a streamed answer goes on at once.
		FlushInterval: -1,
		Transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
			ResponseHeaderTimeout: 5 * time.Minute,
			IdleConnTimeout:       90 * time.Second,
			MaxIdleConnsPerHost:   64,
		},
		ErrorHandler: func(w http.ResponseWriter, req *http.Request, err error) {
			r.log.Warn("a service didn't answer", "host", req.Host, "port", port, "err", err)
			w.Header().Set(hosts.RouterAnswer, "no answer")
			http.Error(w, "The service isn't answering.", http.StatusBadGateway)
		},
	}
}

// ServeHTTP sends a request to the route its hostname names, or answers 404.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	t := r.routes.Load()
	name := strings.ToLower(req.Host)
	if host, _, err := net.SplitHostPort(name); err == nil {
		name = host
	}
	proxy, ok := t.byHost[name]
	port := t.portOf[name]
	switch {
	case ok && t.internal[name] && !t.inside(req):
		// Answered as if the name weren't there: outside can't even learn it exists.
		proxy = nil
	case !ok:
		proxy, port = t.any, t.anyPort
	}
	if proxy == nil {
		// It names no service: the name may not even exist here.
		w.Header().Set(hosts.RouterAnswer, "no route")
		http.NotFound(w, req)
		return
	}
	start := time.Now()
	answer := &timed{ResponseWriter: w}
	proxy.ServeHTTP(answer, req)
	if answer.status == 0 {
		// The proxy took the connection over (a websocket): the service
		// answered, and how long the socket stayed open is no latency.
		r.counts.record(port, start, false, -1)
		return
	}
	r.counts.record(port, start, answer.status >= 500, float64(answer.began.Sub(start).Microseconds())/1000)
}

// Run serves on listen until ctx ends, taking the routes again every second.
// While another program holds the port (a container published on it before
// there was a router, until its next release), it waits for the port.
func (r *Router) Run(ctx context.Context, listen string) error {
	r.reload()
	// The relays don't wait for port 80: a service in a slot is reached on
	// its platform port whether or not something else holds port 80.
	open := &relays{log: r.log, open: map[string]*relay{}}
	defer open.close()
	open.follow(ctx, r.routes.Load().relays)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	socket, err := net.Listen("tcp", listen)
	for tries := 0; err != nil; tries++ {
		if tries%60 == 0 { // once a minute is enough to say it in the log
			r.log.Warn("waiting for the port", "listen", listen, "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			r.reload()
			open.follow(ctx, r.routes.Load().relays)
			socket, err = net.Listen("tcp", listen)
		}
	}
	return r.serve(ctx, socket, open)
}

// serve answers on socket until ctx ends, with the routes read again first
// and every second after: the first request is routed by what the agent
// wrote last, however long the router waited for its port.
func (r *Router) serve(ctx context.Context, socket net.Listener, open *relays) error {
	r.reload()
	server := &http.Server{
		Handler: r, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute,
		// No read or write deadline, so websockets and streams last; a silent
		// connection is closed by ReadHeaderTimeout and IdleTimeout.
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(socket) }()
	r.log.Info("routing", "listen", socket.Addr().String(), "routes", r.file)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	open.follow(ctx, r.routes.Load().relays)
	for {
		select {
		case err := <-served:
			return err
		case <-ctx.Done():
			stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			return server.Shutdown(stop)
		case <-ticker.C:
			r.reload()
			open.follow(ctx, r.routes.Load().relays)
			r.tell(time.Now())
		}
	}
}

// tell writes what the requests did over the last minute, whole, for the
// agent to read. A failure is logged and tried again next second.
func (r *Router) tell(now time.Time) {
	if r.Traffic == "" {
		return
	}
	raw, err := json.Marshal(r.counts.minute(now))
	if err == nil {
		err = os.WriteFile(r.Traffic+".next", raw, 0o644)
	}
	if err == nil {
		err = os.Rename(r.Traffic+".next", r.Traffic)
	}
	if err != nil {
		r.log.Warn("traffic", "err", err)
	}
}

func (r *Router) reload() {
	if err := r.Load(); err != nil {
		r.log.Warn("routes", "err", err)
	}
}
