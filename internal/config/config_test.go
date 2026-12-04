package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/jessejwatson/snapdunk/internal/snapshot"
)

// fakeHome points UserHome at a temp folder.
func fakeHome(t *testing.T) string {
	t.Helper()
	h := t.TempDir()
	t.Setenv("SUDO_USER", "")
	t.Setenv("HOME", h)
	return h
}

func TestDefaultRootsIncludeHome(t *testing.T) {
	h := fakeHome(t)
	roots := ExpandAll(Default().Roots)
	if !slices.Contains(roots, h) {
		t.Fatalf("default roots %v do not include the home %s", roots, h)
	}
	if slices.Contains(Default().Roots, "~/Library") {
		t.Error("~/Library is redundant next to ~")
	}
}

func TestHomeExclusions(t *testing.T) {
	h := fakeHome(t)
	m := snapshot.NewMatcher(ExpandPatterns(Default().Exclude, nil))
	cases := map[string]bool{
		// noisy or huge: excluded
		h + "/Library/Caches/com.foo/db":                            true,
		h + "/Library/Logs/x.log":                                   true,
		h + "/.Trash/old.txt":                                       true,
		h + "/Library/Containers/com.foo/Data/Library/Caches/x":     true,
		h + "/Library/Application Support/Google/Cache/data_0":      true,
		h + "/Library/Application Support/Code/CachedData/x":        true,
		h + "/Library/CloudStorage/OneDrive/doc.docx":               true,
		h + "/Library/Mobile Documents/com~apple~CloudDocs/a.txt":   true,
		h + "/Library/Metadata/CoreSpotlight/x":                     true,
		h + "/Library/Biome/streams/x":                              true,
		h + "/Library/Saved Application State/com.foo.savedState/x": true,
		h + "/Library/HTTPStorages/com.foo":                         true,
		h + "/Library/WebKit/com.foo/x":                             true,
		h + "/.cache/pip/x":                                         true,
		h + "/src/app/node_modules/left-pad/index.js":               true,
		h + "/node_modules/x":                                       true,
		h + "/.npm/_cacache/x":                                      true,
		h + "/.Spotlight-V100/x":                                    true,
		h + "/Desktop/.DS_Store":                                    true,
		h + "/Library/Application Support/snapdunk/projects/x":      true,
		h + "/.config/snapdunk/config.yaml":                         true,
		// what users install: kept
		h + "/Desktop/note.txt":                                      false,
		h + "/Documents/report.pdf":                                  false,
		h + "/Downloads/setup.dmg":                                   false,
		h + "/Library/Preferences/com.vendor.app.plist":              false,
		h + "/Library/Application Support/Vendor/license.dat":        false,
		h + "/Library/Containers/com.foo/Data/Library/Preferences/x": false,
		h + "/.zshrc": false,
		"/usr/local/lib/node_modules/npm/package.json": false, // global npm installs
		"/Library/Application Support/Vendor/Cache/x":  false, // only home caches by pattern
	}
	for p, want := range cases {
		if got := m.Match(p); got != want {
			t.Errorf("Match(%q) = %v, want %v", p, got, want)
		}
	}
	for _, e := range HomeExclude {
		if !slices.Contains(Default().Exclude, e) {
			t.Errorf("%s missing from the default exclusions", e)
		}
	}
}

func TestTrialHomes(t *testing.T) {
	fakeHome(t)
	m := snapshot.NewMatcher(ExpandPatterns(Default().Exclude, TrialHomes([]string{"/tmp/trial"})))
	if !m.Match("/tmp/trial/Users/trialuser/Library/Caches/x") || !m.Match("/tmp/trial/Users/trialuser/proj/node_modules/y") {
		t.Error("home exclusions not applied inside the --root")
	}
	if m.Match("/tmp/trial/Users/trialuser/Desktop/note.txt") {
		t.Error("Desktop excluded inside the --root")
	}
}

func writeConfig(t *testing.T, c Config) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("SNAPDUNK_CONFIG", p)
	b, _ := yaml.Marshal(c)
	os.WriteFile(p, b, 0o644)
	return p
}

func TestLoadUpgradesUntouchedLegacyConfig(t *testing.T) {
	fakeHome(t)
	p := writeConfig(t, Config{Roots: legacyRoots, Exclude: legacyExclude, Noise: []string{"x"}})
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.Roots, Default().Roots) || !slices.Equal(c.Exclude, Default().Exclude) {
		t.Errorf("not upgraded: %v %v", c.Roots, c.Exclude)
	}
	if !slices.Equal(c.Noise, []string{"x"}) {
		t.Errorf("noise changed: %v", c.Noise)
	}
	if !strings.Contains(c.Notice, "whole home folder") {
		t.Errorf("notice = %q", c.Notice)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "- \"~\"\n") || strings.Contains(string(b), "- ~/Library\n") {
		t.Errorf("file not rewritten:\n%s", b)
	}
	if c2, _ := Load(); c2.Notice != "" {
		t.Error("upgrade notice shown twice")
	}
}

func TestLoadUpgradeKeepsEditedExclude(t *testing.T) {
	fakeHome(t)
	ex := append(slices.Clone(legacyExclude), "MyStuff")
	writeConfig(t, Config{Roots: legacyRoots, Exclude: ex})
	c, _ := Load()
	if !slices.Contains(c.Exclude, "MyStuff") || !slices.Contains(c.Exclude, "~/**/node_modules") {
		t.Errorf("exclude = %v", c.Exclude)
	}
}

func TestLoadKeepsEditedRoots(t *testing.T) {
	fakeHome(t)
	roots := []string{"/Applications", "~/Library"}
	writeConfig(t, Config{Roots: roots, Exclude: legacyExclude})
	c, _ := Load()
	if !slices.Equal(c.Roots, roots) || !slices.Equal(c.Exclude, legacyExclude) || c.Notice != "" {
		t.Errorf("edited config changed: %v %v %q", c.Roots, c.Exclude, c.Notice)
	}
}

func TestLoadBareTildeRoot(t *testing.T) {
	fakeHome(t)
	p := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("SNAPDUNK_CONFIG", p)
	os.WriteFile(p, []byte("roots:\n  - /Applications\n  - ~\n"), 0o644)
	c, err := Load()
	if err != nil || !slices.Equal(c.Roots, []string{"/Applications", "~"}) {
		t.Errorf("roots = %q, %v", c.Roots, err)
	}
}
