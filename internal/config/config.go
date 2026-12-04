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

// Config is the user-editable configuration.
type Config struct {
	// Roots are the directories scanned by a snapshot. "~" is the invoking user's home.
	Roots []string `yaml:"roots"`
	// Exclude patterns are never recorded in a snapshot. See snapshot.Matcher for syntax.
	Exclude []string `yaml:"exclude"`
	// Noise patterns appear in the diff but start unticked.
	Noise []string `yaml:"noise"`
	// Checksum turns on SHA-256 comparison in "New & modified" mode by default.
	Checksum bool `yaml:"checksum"`

	// Notice is a one-line message for the user from Load (not saved).
	Notice string `yaml:"-"`
}

// legacyRoots and legacyExclude are the defaults snapdunk 0.1.x wrote to
// config.yaml on first run. A file still holding exactly these was never
// edited, so Load upgrades it to the current defaults.
var legacyRoots = []string{"/Applications", "/Library", "/usr/local", "/opt", "/private/etc", "~/Library"}

var legacyExclude = []string{
	"Caches", "Logs", "/private/var/log", "/private/var/folders", "/private/var/vm", "swapfile*",
	".Spotlight-V100", ".fseventsd", ".DocumentRevisions-V100", ".TemporaryItems", ".Trashes", ".DS_Store",
	"Backups.backupdb", ".MobileBackups", "com.apple.TimeMachine.*", "/Volumes",
	"~/Library/Application Support/snapdunk", "~/.config/snapdunk",
}

// upgradeLegacy replaces untouched 0.1.x default roots (and, with them, the
// untouched default exclusions) by the current defaults; edited exclusions
// only gain HomeExclude. Edited roots are left alone. Reports whether
// anything changed.
func upgradeLegacy(c *Config) bool {
	if !slices.Equal(c.Roots, legacyRoots) {
		return false
	}
	d := Default()
	c.Roots = d.Roots
	if c.Exclude == nil || slices.Equal(c.Exclude, legacyExclude) {
		c.Exclude = d.Exclude
		return true
	}
	// Edited exclusions are kept; the home ones are added so the wider scan
	// does not walk caches, iCloud or node_modules.
	for _, e := range HomeExclude {
		if !slices.Contains(c.Exclude, e) {
			c.Exclude = append(c.Exclude, e)
		}
	}
	return true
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

// Load reads the config file, writing the defaults there first if it does
// not exist yet so users have something to edit.
func Load() (Config, error) {
	p := Path()
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		c := Default()
		_ = Save(p, c) // best effort; a read-only home is not fatal
		return c, nil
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
	d := Default()
	if upgradeLegacy(&c) {
		c.Notice = "Updated " + p + ": snapdunk now scans your whole home folder (was only ~/Library)."
		_ = Save(p, c)
	}
	if len(c.Roots) == 0 {
		c.Roots = d.Roots
	}
	if c.Exclude == nil {
		c.Exclude = d.Exclude
	}
	if c.Noise == nil {
		c.Noise = d.Noise
	}
	return c, nil
}

// Save writes c to path as YAML.
func Save(path string, c Config) error {
	if err := MkdirAllOwned(filepath.Dir(path)); err != nil {
		return err
	}
	b, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	hdr := "# snapdunk configuration. Patterns: a bare name matches any path component;\n" +
		"# a/b matches consecutive components anywhere; /a/b is anchored at /.\n" +
		"# Globs (* ? [..]) work per component; ~ is your home directory.\n"
	if err := os.WriteFile(path, append([]byte(hdr), b...), 0o644); err != nil {
		return err
	}
	ChownToInvoker(path)
	return nil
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
