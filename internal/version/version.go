// Package version holds build information, set at link time with -ldflags.
package version

// Version and Commit are overwritten by the Makefile at build time.
var (
	Version = "dev"
	Commit  = "none"
)
