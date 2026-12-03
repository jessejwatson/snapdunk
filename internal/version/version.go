// Package version holds build metadata, overridden at link time by
// goreleaser / the Makefile via -ldflags "-X".
package version

var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

// String renders the version line printed by `snapdunk --version`.
func String() string {
	return "snapdunk " + Version + " (" + Commit + ", " + Date + ")"
}
