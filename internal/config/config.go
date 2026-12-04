// Package config loads ~/.config/snapdunk/config.yaml and resolves the
// invoking user's home directory (which differs from $HOME under sudo).
package config

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// CurrentVersion is the config_version written by this snapdunk. Version 2
// files list only what the user changed: an omitted roots/exclude/noise
// means "use the built-in defaults", so future default changes reach them.
const CurrentVersion = 2

// Config is the user-editable configuration.
type Config struct {
	// Version is config_version: 0 (absent) for files written by 0.1.x,
	// which spelled out every default list.
	Version int `yaml:"config_version"`
	// Roots are the directories scanned by a snapshot. "~" is the invoking user's home.
	Roots []string `yaml:"roots,omitempty"`
	// Exclude patterns are never recorded in a snapshot. See snapshot.Matcher for syntax.
	Exclude []string `yaml:"exclude,omitempty"`
	// Noise patterns appear in the diff but start unticked.
	Noise []string `yaml:"noise,omitempty"`
	// Checksum turns on SHA-256 comparison in "New & modified" mode by default.
	Checksum bool `yaml:"checksum,omitempty"`

	// Notice is a one-line message for the user from Load (not saved).
	Notice string `yaml:"-"`
}

// legacyRoots, legacyExclude and legacyNoise are the defaults snapdunk 0.1.x
// wrote to config.yaml (version 1, no config_version) on first run.
var legacyRoots = []string{"/Applications", "/Library", "/usr/local", "/opt", "/private/etc", "~/Library"}

var legacyExclude = []string{
	"Caches", "Logs", "/private/var/log", "/private/var/folders", "/private/var/vm", "swapfile*",
	".Spotlight-V100", ".fseventsd", ".DocumentRevisions-V100", ".TemporaryItems", ".Trashes", ".DS_Store",
	"Backups.backupdb", ".MobileBackups", "com.apple.TimeMachine.*", "/Volumes",
	"~/Library/Application Support/snapdunk", "~/.config/snapdunk",
}

var legacyNoise = []string{
	"Preferences/com.apple.*", "Preferences/ByHost/com.apple.*", ".DS_Store", "DiagnosticReports",
	"CrashReporter", "*.crash", "*.ips", "Saved Application State", ".localized",
}

// sameList reports whether a and b hold the same entries, ignoring order and
// duplicates, with "~", the expanded home and SUDO_USER's home all equal.
func sameList(a, b []string) bool {
	return slices.Equal(normList(a), normList(b))
}

func normList(ps []string) []string {
	homes := []string{UserHome()}
	if h, err := os.UserHomeDir(); err == nil {
		homes = append(homes, h)
	}
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		p = strings.TrimSpace(p)
		for _, h := range homes {
			if h == "" || h == "/" {
				continue
			}
			if p == h {
				p = "~"
			} else if strings.HasPrefix(p, h+"/") {
				p = "~" + strings.TrimPrefix(p, h)
			}
		}
		out = append(out, p)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// upgradeV1 turns a 0.1.x file (no config_version) into version 2, list by
// list: a list that still exactly matches the old default is dropped, so
// the built-in default applies; an edited list is kept as written. If
// neither roots nor exclude is untouched there is nothing to upgrade, and
// ok is false (the file is left alone). homeAdded reports whether the roots
// moved from ~/Library to the whole home.
//
// One exception to "edited lists are kept as written": when the roots are
// upgraded (whole-home scanning starts) and exclude was edited, the user's
// entries are kept and HomeExclude is appended (deduplicated), so the home
// is not walked without noise filtering. added counts the appended entries.
func upgradeV1(c Config) (u Config, homeAdded bool, added int, ok bool) {
	if c.Version != 0 {
		return c, false, 0, false
	}
	rootsDefault := sameList(c.Roots, legacyRoots)
	excludeDefault := c.Exclude != nil && sameList(c.Exclude, legacyExclude)
	if !rootsDefault && !excludeDefault {
		return c, false, 0, false
	}
	u = Config{Version: CurrentVersion, Checksum: c.Checksum}
	if !rootsDefault {
		u.Roots = c.Roots
	}
	if !excludeDefault {
		u.Exclude = slices.Clone(c.Exclude)
		if rootsDefault {
			have := normList(u.Exclude)
			for _, e := range HomeExclude {
				if !slices.Contains(have, e) {
					u.Exclude = append(u.Exclude, e)
					have = append(have, e)
					added++
				}
			}
		}
	}
	if c.Noise != nil && !sameList(c.Noise, legacyNoise) {
		u.Noise = c.Noise
	}
	return u, rootsDefault, added, true
}

// HomeExclude are the default exclusions for noisy or huge places in a user
// home. "~" is the invoking user's home (and <root>/Users/* for --root runs,
// see ExpandPatterns); "**" matches any number of folders.
var HomeExclude = []string{
	"~/Library/Caches",
	"~/Library/Logs",
	"~/.Trash",
	"~/Library/Containers/*/Data/Library/Caches",
	"~/Library/Application Support/*/Cache*",
	"~/Library/CloudStorage",
	"~/Library/Mobile Documents",
	"~/Library/Metadata",
	"~/Library/Biome",
	"~/Library/Saved Application State",
	"~/Library/HTTPStorages",
	"~/Library/WebKit",
	"~/.cache",
	"~/**/node_modules",
	"~/.npm",
	"~/.Spotlight-V100",
	"~/**/.DS_Store",
}

// Default returns the built-in configuration.
func Default() Config {
	return Config{
		Roots: []string{
			"/Applications",
			"/Library",
			"/usr/local",
			"/opt",
			"/private/etc",
			"~",
		},
		Exclude: append([]string{
			// caches and logs
			"Caches",
			"Logs",
			"/private/var/log",
			// per-user temp, swap
			"/private/var/folders",
			"/private/var/vm",
			"swapfile*",
			// filesystem metadata
			".Spotlight-V100",
			".fseventsd",
			".DocumentRevisions-V100",
			".TemporaryItems",
			".Trashes",
			".DS_Store",
			// Time Machine
			"Backups.backupdb",
			".MobileBackups",
			"com.apple.TimeMachine.*",
			"/Volumes",
			// snapdunk's own state
			"~/Library/Application Support/snapdunk",
			"~/.config/snapdunk",
		}, HomeExclude...),
		Noise: []string{
			"Preferences/com.apple.*",
			"Preferences/ByHost/com.apple.*",
			".DS_Store",
			"DiagnosticReports",
			"CrashReporter",
			"*.crash",
			"*.ips",
			"Saved Application State",
			".localized",
		},
	}
}

// Path returns the config file location for the invoking user.
func Path() string {
	if p := os.Getenv("SNAPDUNK_CONFIG"); p != "" {
		return p
	}
	return filepath.Join(UserHome(), ".config", "snapdunk", "config.yaml")
}

// Load reads the config file and fills omitted lists with the built-in
// defaults. If there is no file yet, a version 2 file with only comments
// (the defaults, commented out) is written so users have something to edit.
// A 0.1.x file with untouched default roots is upgraded once: the original
// is kept as config.yaml.bak and Notice says so.
func Load() (Config, error) {
	p := Path()
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		_ = Save(p, Config{Version: CurrentVersion}) // best effort; a read-only home is not fatal
		return Default(), nil
	}
	if err != nil {
		return Default(), err
	}
	var c Config
	if err := yaml.Unmarshal(b, &c); err != nil {
		return Default(), fmt.Errorf("parse %s: %w", p, err)
	}
	// YAML reads a bare ~ as null (and drops it from a []string); in roots
	// it can only mean the home.
	var raw struct {
		Roots []*string `yaml:"roots"`
	}
	if yaml.Unmarshal(b, &raw) == nil && len(raw.Roots) != len(c.Roots) {
		c.Roots = c.Roots[:0]
		for _, r := range raw.Roots {
			if r == nil || strings.TrimSpace(*r) == "" {
				c.Roots = append(c.Roots, "~")
			} else {
				c.Roots = append(c.Roots, *r)
			}
		}
	}
	var notice string
	if u, home, added, ok := upgradeV1(c); ok {
		bak := p + ".bak"
		if err := os.WriteFile(bak, b, 0o644); err == nil {
			ChownToInvoker(bak)
			if err := Save(p, u); err == nil {
				what := "now uses the new default exclusions"
				if home {
					what = "now scans your whole home folder (was only ~/Library)"
				}
				if added > 0 {
					what += fmt.Sprintf("; added %d home exclusions to your exclude list", added)
				}
				notice = "Updated " + p + ": snapdunk " + what + ". Old file saved as " + bak + "."
			}
		}
		c = u // use the upgraded settings even if the file could not be written
	}
	c = withDefaults(c)
	c.Notice = notice
	return c, nil
}

// withDefaults fills omitted (nil) lists with the built-in defaults. An
// explicit empty list ("exclude: []") is kept.
func withDefaults(c Config) Config {
	d := Default()
	if len(c.Roots) == 0 {
		c.Roots = d.Roots
	}
	if c.Exclude == nil {
		c.Exclude = d.Exclude
	}
	if c.Noise == nil {
		c.Noise = d.Noise
	}
	return c
}

// Save writes c to path as a version 2 file: a comment header that explains
// the syntax and shows the built-in defaults (commented out), then
// config_version and only the lists that c sets.
func Save(path string, c Config) error {
	if err := MkdirAllOwned(filepath.Dir(path)); err != nil {
		return err
	}
	c.Version = CurrentVersion
	b, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, append([]byte(header()), b...), 0o644); err != nil {
		return err
	}
	ChownToInvoker(path)
	return nil
}

// header is the comment block at the top of config.yaml.
func header() string {
	var h strings.Builder
	h.WriteString("# snapdunk configuration.\n" +
		"#\n" +
		"# Lists you leave out use snapdunk's built-in defaults, which can improve\n" +
		"# in new versions. A list you add replaces the default entirely: copy the\n" +
		"# defaults below (remove the leading \"# \") and edit.\n" +
		"#\n" +
		"# Patterns: a bare name matches any path component; a/b matches consecutive\n" +
		"# components anywhere; /a/b is anchored at /. Globs (* ? [..]) work per\n" +
		"# component and ** matches any number of folders. ~ is your home folder\n" +
		"# (write it as \"~\" on its own).\n" +
		"#\n" +
		"# Defaults:\n")
	d := Default()
	db, _ := yaml.Marshal(struct {
		Roots   []string `yaml:"roots"`
		Exclude []string `yaml:"exclude"`
		Noise   []string `yaml:"noise"`
	}{d.Roots, d.Exclude, d.Noise})
	for _, l := range strings.Split(strings.TrimRight(string(db), "\n"), "\n") {
		h.WriteString("# " + l + "\n")
	}
	h.WriteString("#\n# checksum: false\n\n")
	return h.String()
}

// UserHome returns the home directory of the user who invoked snapdunk,
// honouring SUDO_USER so `sudo snapdunk` still uses the real user's
// ~/Library, config and Desktop.
func UserHome() string {
	if su := os.Getenv("SUDO_USER"); su != "" && su != "root" {
		if u, err := user.Lookup(su); err == nil && u.HomeDir != "" {
			return u.HomeDir
		}
	}
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return "/"
}

// ExpandHome replaces a leading "~" with the invoking user's home.
func ExpandHome(p string) string {
	if p == "~" {
		return UserHome()
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(UserHome(), p[2:])
	}
	return p
}

// ExpandPatterns expands exclusion/noise patterns. A pattern starting with
// "~/" applies to the invoking user's home and to every extra home given
// (e.g. "<root>/Users/*" for a --root trial run, see TrialHomes); other
// patterns pass through unchanged.
func ExpandPatterns(pats []string, extraHomes []string) []string {
	out := make([]string, 0, len(pats))
	for _, p := range pats {
		out = append(out, ExpandHome(p))
		if p == "~" || strings.HasPrefix(p, "~/") {
			for _, h := range extraHomes {
				out = append(out, h+strings.TrimPrefix(p, "~"))
			}
		}
	}
	return out
}

// TrialHomes returns "<root>/Users/*" for each root, so home-relative
// patterns also apply to fake user homes inside a --root folder.
func TrialHomes(roots []string) []string {
	out := make([]string, len(roots))
	for i, r := range roots {
		out[i] = filepath.Join(r, "Users", "*")
	}
	return out
}

// ExpandAll applies ExpandHome to each element.
func ExpandAll(ps []string) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = ExpandHome(p)
	}
	return out
}

// DataDir is where projects live: ~/Library/Application Support/snapdunk on
// macOS, $XDG_DATA_HOME/snapdunk (or ~/.local/share/snapdunk) elsewhere.
func DataDir() string {
	if p := os.Getenv("SNAPDUNK_DATA_DIR"); p != "" {
		return p
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(UserHome(), "Library", "Application Support", "snapdunk")
	}
	if x := os.Getenv("XDG_DATA_HOME"); x != "" && os.Getenv("SUDO_USER") == "" {
		return filepath.Join(x, "snapdunk")
	}
	return filepath.Join(UserHome(), ".local", "share", "snapdunk")
}

// DesktopDir is the default export location.
func DesktopDir() string {
	d := filepath.Join(UserHome(), "Desktop")
	if fi, err := os.Stat(d); err == nil && fi.IsDir() {
		return d
	}
	return UserHome()
}

// IsRoot reports whether we run with effective uid 0.
func IsRoot() bool { return os.Geteuid() == 0 }

// ChownToInvoker gives a file created under sudo back to the invoking user,
// so ~/.config and project files do not end up owned by root. Best effort.
func ChownToInvoker(path string) {
	uid, err1 := strconv.Atoi(os.Getenv("SUDO_UID"))
	gid, err2 := strconv.Atoi(os.Getenv("SUDO_GID"))
	if err1 != nil || err2 != nil || !IsRoot() {
		return
	}
	_ = os.Lchown(path, uid, gid)
}

// MkdirAllOwned is os.MkdirAll that hands each newly created directory back
// to the invoking user when running under sudo.
func MkdirAllOwned(dir string) error {
	var created []string
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(d); err == nil {
			break
		}
		created = append(created, d)
		if filepath.Dir(d) == d {
			break
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, d := range created {
		ChownToInvoker(d)
	}
	return nil
}
