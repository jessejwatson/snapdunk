package config

import (
	"fmt"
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

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("SNAPDUNK_CONFIG", p)
	os.WriteFile(p, []byte(body), 0o644)
	return p
}

// v1 renders a 0.1.x-style file (no config_version, every list spelled out).
func v1(roots, exclude, noise []string) string {
	b, _ := yaml.Marshal(struct {
		Roots    []string `yaml:"roots"`
		Exclude  []string `yaml:"exclude"`
		Noise    []string `yaml:"noise"`
		Checksum bool     `yaml:"checksum"`
	}{roots, exclude, noise, false})
	return "# snapdunk configuration.\n" + string(b)
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// lists returns the uncommented YAML of a config file (comments dropped).
func lists(t *testing.T, p string) map[string]any {
	t.Helper()
	m := map[string]any{}
	if err := yaml.Unmarshal([]byte(read(t, p)), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestFirstRunWritesV2WithoutLists(t *testing.T) {
	fakeHome(t)
	p := filepath.Join(t.TempDir(), "sub", "config.yaml")
	t.Setenv("SNAPDUNK_CONFIG", p)
	c, err := Load()
	if err != nil || !slices.Equal(c.Roots, Default().Roots) || c.Notice != "" {
		t.Fatalf("Load = %+v, %v", c, err)
	}
	m := lists(t, p)
	if len(m) != 1 || m["config_version"] != 2 {
		t.Errorf("first-run file has more than config_version: %v\n%s", m, read(t, p))
	}
	if !strings.Contains(read(t, p), "#     - ~/**/node_modules") {
		t.Errorf("defaults not shown as comments:\n%s", read(t, p))
	}
}

func TestV2WithoutListsUsesDefaults(t *testing.T) {
	fakeHome(t)
	writeConfig(t, "config_version: 2\nchecksum: true\n")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	d := Default()
	if !slices.Equal(c.Roots, d.Roots) || !slices.Equal(c.Exclude, d.Exclude) || !slices.Equal(c.Noise, d.Noise) || !c.Checksum {
		t.Errorf("v2 without lists: %+v", c)
	}
}

func TestV2ExplicitListsRespected(t *testing.T) {
	fakeHome(t)
	writeConfig(t, "config_version: 2\nroots: [/Applications, ~/Library]\nexclude: []\n")
	c, _ := Load()
	if !slices.Equal(c.Roots, []string{"/Applications", "~/Library"}) || c.Exclude == nil || len(c.Exclude) != 0 || c.Notice != "" {
		t.Errorf("explicit v2 lists changed: %+v", c)
	}
}

func TestUntouchedV1Upgraded(t *testing.T) {
	h := fakeHome(t)
	// Same lists in another order, with the home written out: still untouched.
	roots := []string{h + "/Library", "/opt", "/Applications", "/Library", "/usr/local", "/private/etc"}
	ex := slices.Clone(legacyExclude)
	slices.Reverse(ex)
	orig := v1(roots, ex, legacyNoise)
	p := writeConfig(t, orig)

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	d := Default()
	if !slices.Equal(c.Roots, d.Roots) || !slices.Equal(c.Exclude, d.Exclude) || !slices.Equal(c.Noise, d.Noise) {
		t.Errorf("not upgraded: %+v", c)
	}
	if read(t, p+".bak") != orig {
		t.Error("backup is not the original file")
	}
	if !strings.Contains(c.Notice, "whole home folder") || !strings.Contains(c.Notice, p+".bak") {
		t.Errorf("notice = %q", c.Notice)
	}
	if m := lists(t, p); len(m) != 1 || m["config_version"] != 2 {
		t.Errorf("upgraded file should hold only config_version: %v", m)
	}

	// Idempotent: the second load changes nothing and says nothing.
	upgraded := read(t, p)
	os.Remove(p + ".bak")
	c2, _ := Load()
	if c2.Notice != "" || read(t, p) != upgraded || !slices.Equal(c2.Roots, d.Roots) {
		t.Errorf("second load: notice %q, file changed %v", c2.Notice, read(t, p) != upgraded)
	}
	if _, err := os.Stat(p + ".bak"); err == nil {
		t.Error("backup written again")
	}
}

func TestSudoUserHomeCountsAsTilde(t *testing.T) {
	h := fakeHome(t)
	// UserHome is SUDO_USER's home under sudo; normList treats it, $HOME and
	// ~ alike. Here SUDO_USER is unset, so both are h.
	if !sameList([]string{"~/Library", "/opt"}, []string{"/opt", h + "/Library"}) || !sameList([]string{"~"}, []string{h}) {
		t.Error("home spellings not equal")
	}
	if sameList([]string{"~/Library"}, []string{"/Library"}) {
		t.Error("different lists equal")
	}
}

func TestEditedV1Untouched(t *testing.T) {
	fakeHome(t)
	roots := []string{"/Applications", "~/Library", "/srv"}
	ex := append(slices.Clone(legacyExclude), "MyStuff")
	orig := v1(roots, ex, legacyNoise)
	p := writeConfig(t, orig)
	c, _ := Load()
	if !slices.Equal(c.Roots, roots) || !slices.Equal(c.Exclude, ex) || c.Notice != "" {
		t.Errorf("edited v1 changed: %+v", c)
	}
	if read(t, p) != orig {
		t.Error("edited v1 file rewritten")
	}
	if _, err := os.Stat(p + ".bak"); err == nil {
		t.Error("backup written for an edited file")
	}
}

func TestV1UpgradedListByList(t *testing.T) {
	fakeHome(t)
	// Untouched roots, edited exclude: roots upgraded; the user's exclude
	// entries kept in order, the home exclusions appended once.
	h := os.Getenv("HOME")
	ex := append(slices.Clone(legacyExclude), "MyStuff", h+"/.cache") // already has one, spelled out
	p := writeConfig(t, v1(legacyRoots, ex, []string{"mine"}))
	c, _ := Load()
	want := slices.Clone(ex)
	for _, e := range HomeExclude {
		if e != "~/.cache" {
			want = append(want, e)
		}
	}
	if !slices.Equal(c.Roots, Default().Roots) || !slices.Equal(c.Exclude, want) || !slices.Equal(c.Noise, []string{"mine"}) {
		t.Errorf("untouched roots / edited exclude:\n got %q\nwant %q", c.Exclude, want)
	}
	if n := len(HomeExclude) - 1; !strings.Contains(c.Notice, fmt.Sprintf("added %d home exclusions to your exclude list", n)) {
		t.Errorf("notice = %q", c.Notice)
	}
	if m := lists(t, p); m["roots"] != nil || m["exclude"] == nil {
		t.Errorf("written lists: %v", m)
	}
	if c2, _ := Load(); c2.Notice != "" || !slices.Equal(c2.Exclude, want) {
		t.Errorf("not idempotent: %q %q", c2.Notice, c2.Exclude)
	}

	// Edited roots, untouched exclude: roots kept, exclude upgraded.
	p = writeConfig(t, v1([]string{"/Applications"}, legacyExclude, legacyNoise))
	c, _ = Load()
	if !slices.Equal(c.Roots, []string{"/Applications"}) || !slices.Equal(c.Exclude, Default().Exclude) ||
		!strings.Contains(c.Notice, "new default exclusions") || strings.Contains(c.Notice, "added") {
		t.Errorf("edited roots / untouched exclude: %+v", c)
	}
	if _, err := os.Stat(p + ".bak"); err != nil {
		t.Error("no backup")
	}
}

func TestLoadBareTildeRoot(t *testing.T) {
	fakeHome(t)
	writeConfig(t, "config_version: 2\nroots:\n  - /Applications\n  - ~\n")
	c, err := Load()
	if err != nil || !slices.Equal(c.Roots, []string{"/Applications", "~"}) {
		t.Errorf("roots = %q, %v", c.Roots, err)
	}
}
