// Package ui is the screen people watch RAS on: a page and its files, kept
// in the binary. The page holds no data and no rule. It reads the HTTP API
// with the reader's own token and shows what the API says.
package ui

import (
	"bytes"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed app
var files embed.FS

// policy is what a browser may do with the page: load only what RAS itself
// serves, and never be put inside another site's frame. A style the page
// writes itself, as its dialogs do, must carry the nonce of the response
// that served the page ({nonce}), so no style can be slipped in.
const policy = "default-src 'none'; script-src 'self'; style-src 'self' 'nonce-{nonce}'; font-src 'self'; img-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'"

// Handler serves the page for "/" and its files under "/ui/".
func Handler() http.Handler {
	app, err := fs.Sub(files, "app")
	if err != nil {
		panic(err) // the folder is part of the binary
	}
	page, err := fs.ReadFile(app, "index.html")
	if err != nil {
		panic(err) // the page is part of the binary
	}
	assets := http.StripPrefix("/ui/", http.FileServerFS(app))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := make([]byte, 16)
		_, _ = rand.Read(raw) // crypto/rand never fails on the systems Go supports
		nonce := base64.StdEncoding.EncodeToString(raw)
		head := w.Header()
		head.Set("Content-Security-Policy", strings.ReplaceAll(policy, "{nonce}", nonce))
		head.Set("X-Content-Type-Options", "nosniff")
		head.Set("Referrer-Policy", "no-referrer")
		// The files change only with the binary, and a browser should ask
		// again after an upgrade rather than show the old screen.
		head.Set("Cache-Control", "no-cache")
		if r.URL.Path == "/" {
			head.Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(bytes.ReplaceAll(page, []byte("{nonce}"), []byte(nonce)))
			return
		}
		assets.ServeHTTP(w, r)
	})
}
