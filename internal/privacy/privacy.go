// Package privacy explains paths a scan was not allowed to read. On macOS
// the usual cause is privacy protection (TCC): ~/Desktop, ~/Documents,
// ~/Downloads, Mail, Safari and others fail with EPERM even for root unless
// the terminal app has Full Disk Access.
package privacy

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/jessejwatson/snapdunk/internal/snapshot"
)

// SettingsURL opens System Settings → Privacy & Security → Full Disk Access.
const SettingsURL = "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles"

// Group is the set of denied paths under one top-level folder.
type Group struct {
	Label string // e.g. "~/Desktop", "~/Library/Mail", "/Library/Application Support"
	Paths []string
	TCC   bool // at least one path failed with EPERM (privacy protection)
}

// GroupDenied groups denied paths by top-level folder of the scan root they
// are in (or of the user home, for <root>/Users/<name>/...): the first
// folder below it, or the first two when that is "Library". home is shown
// as "~".
func GroupDenied(denied []snapshot.Denial, roots []string, home string) []Group {
	byLabel := map[string]*Group{}
	var order []string
	for _, d := range denied {
		l := label(d.Path, roots, home)
		g := byLabel[l]
		if g == nil {
			g = &Group{Label: l}
			byLabel[l] = g
			order = append(order, l)
		}
		g.Paths = append(g.Paths, d.Path)
		g.TCC = g.TCC || d.TCC
	}
	sort.Strings(order)
	out := make([]Group, 0, len(order))
	for _, l := range order {
		out = append(out, *byLabel[l])
	}
	return out
}

func label(p string, roots []string, home string) string {
	root := ""
	for _, r := range roots {
		if under(p, r) && len(r) > len(root) {
			root = r
		}
	}
	if root == "" {
		root = "/"
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(p, root), "/")
	parts := strings.Split(rel, "/")
	// Inside a user home (/Users/<name> under a root, as in --root trial
	// runs) group by the home's own folders.
	if len(parts) > 2 && parts[0] == "Users" {
		root = filepath.Join(root, "Users", parts[1])
		parts = parts[2:]
		rel = strings.Join(parts, "/")
	}
	n := 1
	if parts[0] == "Library" && len(parts) > 1 {
		n = 2
	}
	if rel == "" {
		n = 0
	}
	return tilde(filepath.Join(append([]string{root}, parts[:min(n, len(parts))]...)...), home)
}

func under(p, dir string) bool {
	return dir == "/" || p == dir || strings.HasPrefix(p, dir+"/")
}

func tilde(p, home string) string {
	if home != "" && home != "/" && under(p, home) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

// Warning returns the text shown after a scan (or a preflight) found
// unreadable folders: one paragraph for privacy (EPERM) blocks with the Full
// Disk Access instructions, one for plain permission errors. app is the
// terminal app's name (see TerminalApp). isRoot drops the "use sudo" advice.
func Warning(groups []Group, app string, isRoot bool) string {
	var tcc, perm []string
	for _, g := range groups {
		if g.TCC {
			tcc = append(tcc, g.Label)
		} else {
			perm = append(perm, g.Label)
		}
	}
	var b strings.Builder
	if len(tcc) > 0 {
		fmt.Fprintf(&b, "macOS blocked access to %s (%s). Files there won't be detected.\n"+
			"Grant Full Disk Access to %s in System Settings → Privacy & Security → "+
			"Full Disk Access, then restart it.", plural(len(tcc), "folder"), list(tcc), app)
	}
	if len(perm) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "%s could not be read (permission denied): %s. Files there won't be detected.",
			plural(len(perm), "folder"), list(perm))
		if !isRoot {
			b.WriteString(" Run snapdunk with sudo to include them.")
		}
	}
	return b.String()
}

// HasTCC reports whether any group is a privacy (Full Disk Access) block.
func HasTCC(groups []Group) bool {
	for _, g := range groups {
		if g.TCC {
			return true
		}
	}
	return false
}

func plural(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return strconv.Itoa(n) + " " + w + "s"
}

// list joins up to 6 labels and summarises the rest.
func list(ls []string) string {
	const show = 6
	if len(ls) <= show {
		return strings.Join(ls, ", ")
	}
	return strings.Join(ls[:show], ", ") + fmt.Sprintf(" and %d more", len(ls)-show)
}

// terminalNames maps TERM_PROGRAM values to app names.
var terminalNames = map[string]string{
	"Apple_Terminal": "Terminal",
	"iTerm.app":      "iTerm",
	"WezTerm":        "WezTerm",
	"ghostty":        "Ghostty",
	"vscode":         "Visual Studio Code",
	"Hyper":          "Hyper",
	"tmux":           "", // inside tmux: look at the parent processes instead
}

// Fallback is used when the terminal app cannot be detected.
const Fallback = "your terminal app"

// TerminalApp names the app that needs Full Disk Access: from TERM_PROGRAM,
// else (sudo usually drops TERM_PROGRAM) from the first ancestor process
// inside an .app bundle, else Fallback.
func TerminalApp() string {
	return terminalApp(os.Getenv("TERM_PROGRAM"), ancestorCommands)
}

func terminalApp(termProgram string, ancestors func() []string) string {
	if n, ok := terminalNames[termProgram]; ok && n != "" {
		return n
	} else if !ok && termProgram != "" {
		return termProgram
	}
	if ancestors != nil {
		for _, c := range ancestors() {
			if i := strings.Index(c, ".app/Contents/MacOS/"); i > 0 {
				return filepath.Base(c[:i])
			}
		}
	}
	return Fallback
}

// ancestorCommands returns the executable paths of the parent processes,
// nearest first (macOS ps prints full paths for comm).
func ancestorCommands() []string {
	if runtime.GOOS != "darwin" {
		return nil
	}
	var out []string
	pid := os.Getppid()
	for i := 0; i < 20 && pid > 1; i++ {
		b, err := exec.Command("/bin/ps", "-o", "ppid=,comm=", "-p", strconv.Itoa(pid)).Output()
		if err != nil {
			break
		}
		f := strings.SplitN(strings.TrimSpace(string(b)), " ", 2)
		if len(f) != 2 {
			break
		}
		out = append(out, strings.TrimSpace(f[1]))
		if pid, err = strconv.Atoi(f[0]); err != nil {
			break
		}
	}
	return out
}

// Probes are the paths checked before the first snapshot: ~/Desktop
// (privacy-protected for every app without consent or Full Disk Access) and
// a Full-Disk-Access-only folder that reliably exists: ~/Library/Safari, or
// /Library/Application Support/com.apple.TCC when Safari was never run
// (only as root: that folder is root-only, so a plain user is always denied).
func Probes(home string, isRoot bool) []string {
	ps := []string{filepath.Join(home, "Desktop")}
	if safari := filepath.Join(home, "Library", "Safari"); exists(safari) {
		ps = append(ps, safari)
	} else if isRoot {
		ps = append(ps, "/Library/Application Support/com.apple.TCC")
	}
	return ps
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// Preflight tries to list each path and returns the ones that were denied.
// Missing paths are ignored.
func Preflight(paths []string) []snapshot.Denial {
	var out []snapshot.Denial
	for _, p := range paths {
		f, err := os.Open(p)
		if err == nil {
			_, err = f.Readdirnames(1)
			f.Close()
		}
		if err == nil {
			continue
		}
		if d, ok := snapshot.DenialFor(p, err); ok {
			out = append(out, d)
		}
	}
	return out
}

// OpenSettings opens the Full Disk Access pane. Under sudo it runs `open` as
// the invoking user so System Settings opens in their session.
func OpenSettings() error {
	cmd := exec.Command("/usr/bin/open", SettingsURL)
	if su := os.Getenv("SUDO_USER"); su != "" && su != "root" && os.Geteuid() == 0 {
		cmd = exec.Command("/usr/bin/sudo", "-u", su, "/usr/bin/open", SettingsURL)
	}
	return cmd.Run()
}
