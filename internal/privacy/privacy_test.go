package privacy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jessejwatson/snapdunk/internal/snapshot"
)

func TestGroupDenied(t *testing.T) {
	home := "/Users/me"
	roots := []string{"/Library", "/Users/me"}
	denied := []snapshot.Denial{
		{Path: "/Users/me/Desktop", TCC: true},
		{Path: "/Users/me/Documents", TCC: true},
		{Path: "/Users/me/Documents/Sub", TCC: true},
		{Path: "/Users/me/Downloads", TCC: true},
		{Path: "/Users/me/Library/Mail", TCC: true},
		{Path: "/Users/me/Library/Mail/V10", TCC: true},
		{Path: "/Library/Application Support/com.apple.TCC", TCC: false},
	}
	g := GroupDenied(denied, roots, home)
	var labels []string
	for _, x := range g {
		labels = append(labels, x.Label)
	}
	want := "/Library/Application Support, ~/Desktop, ~/Documents, ~/Downloads, ~/Library/Mail"
	if got := strings.Join(labels, ", "); got != want {
		t.Fatalf("groups = %s, want %s", got, want)
	}
	if len(g[2].Paths) != 2 || !g[2].TCC || g[0].TCC {
		t.Errorf("groups = %+v", g)
	}
}

func TestGroupDeniedTrialHome(t *testing.T) {
	g := GroupDenied([]snapshot.Denial{
		{Path: "/tmp/trial/Users/trialuser/Documents"},
		{Path: "/tmp/trial/Users/trialuser/Library/Mail/x"},
		{Path: "/tmp/trial/Users/other"},
	}, []string{"/tmp/trial"}, "/Users/me")
	var labels []string
	for _, x := range g {
		labels = append(labels, x.Label)
	}
	want := "/tmp/trial/Users, /tmp/trial/Users/trialuser/Documents, /tmp/trial/Users/trialuser/Library/Mail"
	if got := strings.Join(labels, ", "); got != want {
		t.Errorf("groups = %s, want %s", got, want)
	}
}

func TestWarningText(t *testing.T) {
	tcc := []Group{{Label: "~/Desktop", TCC: true}, {Label: "~/Documents", TCC: true}, {Label: "~/Downloads", TCC: true}}
	want := "macOS blocked access to 3 folders (~/Desktop, ~/Documents, ~/Downloads). Files there won't be detected.\n" +
		"Grant Full Disk Access to Terminal in System Settings → Privacy & Security → Full Disk Access, then restart it."
	if got := Warning(tcc, "Terminal", true); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	perm := []Group{{Label: "/Library/Foo"}}
	if got := Warning(perm, "Terminal", false); got != "1 folder could not be read (permission denied): /Library/Foo. "+
		"Files there won't be detected. Run snapdunk with sudo to include them." {
		t.Errorf("perm warning: %s", got)
	}
	if strings.Contains(Warning(perm, "x", true), "sudo") {
		t.Error("sudo advice shown to root")
	}
	both := Warning(append(tcc[:1:1], perm...), "iTerm", true)
	if !strings.HasPrefix(both, "macOS blocked access to 1 folder (~/Desktop).") || !strings.Contains(both, "\n\n1 folder could not be read") {
		t.Errorf("combined warning: %s", both)
	}
	var many []Group
	for _, l := range strings.Split("a b c d e f g h", " ") {
		many = append(many, Group{Label: l, TCC: true})
	}
	if !strings.Contains(Warning(many, "x", true), "(a, b, c, d, e, f and 2 more)") {
		t.Error("long list not summarised")
	}
}

func TestTerminalApp(t *testing.T) {
	none := func() []string { return nil }
	for in, want := range map[string]string{
		"Apple_Terminal": "Terminal",
		"iTerm.app":      "iTerm",
		"WezTerm":        "WezTerm",
		"ghostty":        "Ghostty",
		"vscode":         "Visual Studio Code",
		"":               Fallback,
		"tmux":           Fallback,
		"Alacritty":      "Alacritty",
	} {
		if got := terminalApp(in, none); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
	// Under sudo TERM_PROGRAM is gone: the parent .app is used.
	anc := func() []string {
		return []string{"/usr/bin/sudo", "-zsh", "/System/Applications/Utilities/Terminal.app/Contents/MacOS/Terminal"}
	}
	if got := terminalApp("", anc); got != "Terminal" {
		t.Errorf("from ancestors: %q", got)
	}
	if got := terminalApp("tmux", func() []string { return []string{"/Applications/iTerm.app/Contents/MacOS/iTerm2"} }); got != "iTerm" {
		t.Errorf("tmux in iTerm: %q", got)
	}
}

func TestPreflight(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read chmod 000 folders")
	}
	d := t.TempDir()
	open, locked := filepath.Join(d, "Open"), filepath.Join(d, "Desktop")
	os.Mkdir(open, 0o755)
	os.Mkdir(locked, 0)
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	got := Preflight([]string{open, locked, filepath.Join(d, "missing")})
	if len(got) != 1 || got[0].Path != locked {
		t.Errorf("Preflight = %+v", got)
	}
}

func TestProbes(t *testing.T) {
	h := t.TempDir()
	if p := Probes(h, false); len(p) != 1 || p[0] != filepath.Join(h, "Desktop") {
		t.Errorf("no Safari, not root: %v", p)
	}
	if p := Probes(h, true); len(p) != 2 || !strings.Contains(p[1], "com.apple.TCC") {
		t.Errorf("no Safari, root: %v", p)
	}
	os.MkdirAll(filepath.Join(h, "Library", "Safari"), 0o755)
	if p := Probes(h, false); len(p) != 2 || p[1] != filepath.Join(h, "Library", "Safari") {
		t.Errorf("with Safari: %v", p)
	}
}
