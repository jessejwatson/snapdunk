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
			"~/Library",
		},
		Exclude: []string{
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
		},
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
