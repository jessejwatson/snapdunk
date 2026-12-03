// Package version holds build metadata, set at link time with
// -ldflags "-X github.com/jessejwatson/snapdunk/internal/version.Version=..."
// by the Makefile (from `git describe`) and the Homebrew formula (from the tag).
package version

var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

// String renders the version line printed by `snapdunk --version`, e.g.
// "snapdunk v0.1.0 (abc1234, 2026-12-03T00:00:00Z)" from `make build`, or
// "snapdunk 0.1.0" from a Homebrew build where only the version is injected.
func String() string {
	s := "snapdunk " + Version
	if Commit != "none" || Date != "unknown" {
		s += " (" + Commit + ", " + Date + ")"
	}
	return s
}
