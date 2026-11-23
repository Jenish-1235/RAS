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
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Jenish-1235/ras/drivers/hosts"
)

// hostname is a name a route may answer to: lower-case DNS labels.
var hostname = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)

// Router answers requests by their hostname. It is safe for concurrent use.
type Router struct {
	file   string
	log    *slog.Logger
	routes atomic.Pointer[table]
	read   []byte // the file as last taken, so an unchanged one is not parsed again
}

type table struct { // one set of routes
	byHost map[string]*httputil.ReverseProxy
	any    *httputil.ReverseProxy // the route with no hostname, which takes every request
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
		raw = []byte("[]")
	case err != nil:
		return err
	}
	if bytes.Equal(raw, r.read) {
		return nil
	}
	var routes []hosts.Route
	if err := json.Unmarshal(raw, &routes); err != nil {
		return fmt.Errorf("%s: %w; the routes before it stay", r.file, err)
	}
	t := &table{byHost: map[string]*httputil.ReverseProxy{}}
	for _, route := range routes {
		switch {
		case (route.Host != "" && !hostname.MatchString(route.Host)) || route.Port < 1 || route.Port > 65535:
			return fmt.Errorf("%s: %q to port %d isn't a route; the routes before it stay", r.file, route.Host, route.Port)
		case route.Host == "":
			t.any = r.to(route.Port)
		default:
			t.byHost[route.Host] = r.to(route.Port)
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
	if !ok {
		proxy = t.any
	}
	if proxy == nil {
		// It names no service: the name may not even exist here.
		w.Header().Set(hosts.RouterAnswer, "no route")
		http.NotFound(w, req)
		return
	}
	proxy.ServeHTTP(w, req)
}

// Run serves on listen until ctx ends, taking the routes again every second.
// While another program holds the port (a container published on it before
// there was a router, until its next release), it waits for the port.
func (r *Router) Run(ctx context.Context, listen string) error {
	r.reload()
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
			socket, err = net.Listen("tcp", listen)
		}
	}
	return r.serve(ctx, socket)
}

// serve answers on socket until ctx ends, with the routes read again first
// and every second after: the first request is routed by what the agent
// wrote last, however long the router waited for its port.
func (r *Router) serve(ctx context.Context, socket net.Listener) error {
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
		}
	}
}

func (r *Router) reload() {
	if err := r.Load(); err != nil {
		r.log.Warn("routes", "err", err)
	}
}
