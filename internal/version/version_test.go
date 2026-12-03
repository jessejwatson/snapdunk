package version

import "testing"

func TestString(t *testing.T) {
	defer func(v, c, d string) { Version, Commit, Date = v, c, d }(Version, Commit, Date)

	Version, Commit, Date = "dev", "none", "unknown"
	if got := String(); got != "snapdunk dev" {
		t.Errorf("default: %q", got)
	}
	Version = "0.1.0" // Homebrew: only the version is injected
	if got := String(); got != "snapdunk 0.1.0" {
		t.Errorf("brew: %q", got)
	}
	Version, Commit, Date = "v0.1.0", "abc1234", "2026-12-03T00:00:00Z"
	if got := String(); got != "snapdunk v0.1.0 (abc1234, 2026-12-03T00:00:00Z)" {
		t.Errorf("make: %q", got)
	}
}
