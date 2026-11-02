// Package web embeds the built dashboard so the ras binary can serve it.
//
// Run `make web` to populate dist/. Without it the server still starts and
// serves a short notice in place of the dashboard.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist returns the built dashboard files, rooted at dist/.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
