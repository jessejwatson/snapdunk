package build

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// AppInfo is what snapdunk needs to know about a .app bundle.
type AppInfo struct {
	Path     string // absolute source path
	Name     string // bundle name without .app
	Version  string // CFBundleShortVersionString (or CFBundleVersion), "" if unknown
	BundleID string
}

// InstallPath is where the bundle goes in the package.
func (a AppInfo) InstallPath() string { return "/Applications/" + filepath.Base(a.Path) }

// InspectApp validates a .app bundle and reads its Info.plist when it is
// XML. Binary plists leave Version/BundleID empty; the user can type them.
func InspectApp(path string) (AppInfo, error) {
	abs, err := filepath.Abs(strings.TrimRight(path, "/"))
	if err != nil {
		return AppInfo{}, err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return AppInfo{}, err
	}
	if !fi.IsDir() || !strings.HasSuffix(abs, ".app") {
		return AppInfo{}, fmt.Errorf("%s is not a .app bundle", abs)
	}
	a := AppInfo{Path: abs, Name: strings.TrimSuffix(filepath.Base(abs), ".app")}
	if b, err := os.ReadFile(filepath.Join(abs, "Contents", "Info.plist")); err == nil {
		a.Version = plistString(b, "CFBundleShortVersionString")
		if a.Version == "" {
			a.Version = plistString(b, "CFBundleVersion")
		}
		a.BundleID = plistString(b, "CFBundleIdentifier")
	}
	return a, nil
}

// plistString extracts <key>k</key><string>v</string> from an XML plist.
func plistString(b []byte, key string) string {
	re := regexp.MustCompile(`<key>` + regexp.QuoteMeta(key) + `</key>\s*<string>([^<]*)</string>`)
	if m := re.FindSubmatch(b); m != nil {
		return strings.TrimSpace(string(m[1]))
	}
	return ""
}
