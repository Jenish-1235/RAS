// Command hello is the smallest service RAS can release to a host: it says
// which version it is and whether it is healthy. Build it with a version,
// and with broken=yes to make a build that fails its health check:
//
//	go build -ldflags "-X main.version=1.1.0" -o hello ./examples/hello
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

// Set at build time with -ldflags.
var (
	version = "dev"
	broken  = "no"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		if broken == "yes" {
			http.Error(w, "this build is broken on purpose", http.StatusInternalServerError)
			return
		}
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, version)
	})
	server := &http.Server{
		Addr: "127.0.0.1:" + port, Handler: mux,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: time.Minute,
	}
	log.Printf("hello %s listening on %s", version, server.Addr)
	log.Fatal(server.ListenAndServe())
}
