package build

import (
	"context"
	"flag"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jessejwatson/snapdunk/internal/snapshot"
	"github.com/jessejwatson/snapdunk/internal/tree"
)

var update = flag.Bool("update", false, "rewrite golden files")

// homeFixture: a trial-style root with a fake user home, grouped via the
// root as home base (as the TUI and `export` do for --root).
func homeFixture(t *testing.T) (live string, root *tree.Node) {
	live, _ = filepath.EvalSymlinks(t.TempDir())
	home := filepath.Join(live, "Users", "trialuser")
	mk(t, filepath.Join(home, "Desktop", "note.txt"), "hello", 0o644)
	mk(t, filepath.Join(home, "Library", "Preferences", "com.vendor.plist"), "<plist/>", 0o600)
	mk(t, filepath.Join(live, "Users", "Shared", "shared.txt"), "s", 0o644)
	mk(t, filepath.Join(live, "Library", "LaunchDaemons", "com.vendor.plist"), "<plist/>", 0o644)
	os.Chmod(filepath.Join(home, "Library"), 0o700)

	var changes []snapshot.Change
	for _, rel := range []string{
		"Users/trialuser/Desktop/note.txt",
		"Users/trialuser/Library/Preferences/com.vendor.plist",
		"Users/Shared/shared.txt",
		"Library/LaunchDaemons/com.vendor.plist",
	} {
		e, _ := snapshot.StatEntry(filepath.Join(live, rel))
		changes = append(changes, snapshot.Change{Kind: snapshot.New, Entry: e})
	}
	// Desktop is a new folder too.
	e, _ := snapshot.StatEntry(filepath.Join(home, "Desktop"))
	changes = append(changes, snapshot.Change{Kind: snapshot.New, Entry: e})
	root = tree.Build(changes, nil)
	root.SetHomeBases([]string{"", live})
	return live, root
}

func TestRemapUserHome(t *testing.T) {
	live, root := homeFixture(t)
	root.Find(filepath.Join(live, "Users/trialuser/Desktop/note.txt")).Perm = &tree.PermEdit{Owner: "root", Mode: 0o640, SetMode: true}
	plan := PlanFromTree(root)
	if !plan.HasUserHome() {
		t.Fatal("user-home items not detected under the --root base")
	}
	remapped, items := RemapUserHome(plan, "com.x.demo")
	base := "/Library/Application Support/snapdunk/com.x.demo/userhome"
	dests := map[string]Item{}
	for _, it := range remapped.Items {
		dests[it.Dest] = it
	}
	note, ok := dests[base+"/Desktop/note.txt"]
	if !ok {
		t.Fatalf("note.txt not remapped; dests=%v", keys(dests))
	}
	if note.Perm.Owner != "" || note.Perm.Mode != 0o640 || !note.Perm.SetMode {
		t.Errorf("owner must be dropped, mode kept: %+v", note.Perm)
	}
	if _, ok := dests[filepath.Join(live, "Users/Shared/shared.txt")]; !ok {
		t.Error("/Users/Shared must keep its absolute path")
	}
	if _, ok := dests[filepath.Join(live, "Library/LaunchDaemons/com.vendor.plist")]; !ok {
		t.Error("non-home item changed")
	}
	for d := range dests {
		if strings.Contains(d, "/Users/trialuser") {
			t.Errorf("user-home item left at its literal path: %s", d)
		}
	}
	want := []UserItem{{Rel: "Desktop", Dir: true}, {Rel: "Desktop/note.txt"}, {Rel: "Library/Preferences/com.vendor.plist"}}
	if len(items) != len(want) {
		t.Fatalf("items = %+v", items)
	}
	for i := range want {
		if items[i] != want[i] {
			t.Errorf("items[%d] = %+v, want %+v", i, items[i], want[i])
		}
	}
}

func keys(m map[string]Item) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func bashSyntax(t *testing.T, name, script string) {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not available")
	}
	p := filepath.Join(t.TempDir(), name)
	os.WriteFile(p, []byte(script), 0o755)
	if out, err := exec.Command(bash, "-n", p).CombinedOutput(); err != nil {
		t.Fatalf("bash -n %s: %v\n%s", name, err, out)
	}
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	golden := filepath.Join("testdata", name)
	if *update {
		os.WriteFile(golden, []byte(got), 0o644)
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/build -run Golden -update)", err)
	}
	if got != string(want) {
		t.Errorf("generated script differs from %s; rerun with -update if intended", golden)
	}
	bashSyntax(t, name, got)
}

var goldenItems = []UserItem{{Rel: "Desktop", Dir: true}, {Rel: "Desktop/it's a note.txt"}, {Rel: "Library/Preferences/com.vendor.plist"}}

func TestUserHomeScriptGolden(t *testing.T) {
	feuFut := UserHomeTargets{Existing: true, Template: true}
	got, _ := MergePostinstall(UserHomeScript("com.x.demo", feuFut, goldenItems), "")
	checkGolden(t, "userhome-postinstall.golden", got)
	for _, w := range []string{
		"local SRC='/Library/Application Support/snapdunk/com.x.demo/userhome'",
		"local FEU=1 FUT=1 CONSOLE=0",
		`'f|Desktop/it'\''s a note.txt'`,
		"'d|Desktop'",
		"logger -t snapdunk",
		"/Library/User Template/Non_localized",
		"chown -R -h",
		"local REMOVE_STAGE=0",
		"set -u",
		userHomeBegin, userHomeEnd,
	} {
		if !strings.Contains(got, w) {
			t.Errorf("script missing %q", w)
		}
	}
	if !strings.HasSuffix(got, "exit 0\n") {
		t.Error("script without a user postinstall must end with exit 0")
	}
	for _, bad := range []string{"$USER", "whoami", "$HOME", "/dev/console"} {
		if strings.Contains(got, bad) {
			t.Errorf("script must not use %s to find users", bad)
		}
	}
}

func TestConsoleUserScriptGolden(t *testing.T) {
	post, _ := MergePostinstall(UserHomeScript("com.x.demo", DefaultUserHomeTargets, goldenItems), "")
	checkGolden(t, "userhome-postinstall-console.golden", post)
	pre, _ := MergeScript("preinstall", UserHomeGuard(DefaultUserHomeTargets), "")
	checkGolden(t, "userhome-preinstall-console.golden", pre)
	for _, w := range []string{
		"local FEU=0 FUT=0 CONSOLE=1",
		`scutil <<< "show State:/Users/ConsoleUser"`,
		`"" | root | loginwindow | _mbsetupuser) return 1`,
		"dscl . -read \"/Users/$user\" NFSHomeDirectory",
		"id -gn \"$user\"",
	} {
		if !strings.Contains(post, w) {
			t.Errorf("postinstall missing %q", w)
		}
	}
	if !strings.Contains(pre, "local CONSOLE=1") || !strings.Contains(pre, "exit 1") {
		t.Errorf("preinstall guard incomplete:\n%s", pre)
	}
}

func TestMergePostinstall(t *testing.T) {
	gen := UserHomeScript("a.b", UserHomeTargets{Console: true}, []UserItem{{Rel: "x"}})
	if !strings.Contains(gen, "local FEU=0 FUT=0 CONSOLE=1") {
		t.Error("targets not rendered")
	}

	// sh/bash user script: inlined after the generated block, shebang dropped.
	user := "#!/bin/sh\n# vendor setup\nlaunchctl load /Library/LaunchDaemons/x.plist\nexit 0\n"
	got, extra := MergePostinstall(gen, user)
	if extra != nil {
		t.Errorf("unexpected extra files %v", extra)
	}
	gi, ui := strings.Index(got, userHomeEnd), strings.Index(got, "launchctl load")
	if gi < 0 || ui < 0 || gi > ui {
		t.Fatal("generated block must run first, then the user's script")
	}
	if strings.Count(got, "#!") != 1 || !strings.HasPrefix(got, "#!/bin/bash\n") {
		t.Error("combined script must have exactly one bash shebang")
	}
	if !strings.Contains(got, "# >>> your postinstall") || !strings.Contains(got, "# <<< your postinstall <<<") {
		t.Error("user part not delimited")
	}
	bashSyntax(t, "merged-sh", got)

	// No shebang: also inlined.
	got, _ = MergePostinstall(gen, "echo hi\n")
	if !strings.Contains(got, "echo hi") {
		t.Error("shebang-less script not inlined")
	}

	// Other interpreters ship separately and are exec'd with the same args.
	py := "#!/usr/bin/python3\nprint('hi')\n"
	got, extra = MergePostinstall(gen, py)
	if extra["postinstall-user"] != py || !strings.Contains(got, `"$(dirname "$0")/postinstall-user" "$@"`) {
		t.Errorf("python postinstall not shipped separately: %v\n%s", extra, got)
	}
	bashSyntax(t, "merged-py", got)
}

func TestUserHomeTargetsExclusive(t *testing.T) {
	s := DefaultSettings("X", "/o")
	if d := s.HomeTargets(); !d.Console || d.Existing || d.Template {
		t.Fatalf("default must be current user only, got %+v", d)
	}
	s.UserHome = &UserHomeTargets{Existing: true, Console: true}
	if err := s.Validate(); err == nil || !strings.Contains(err.Error(), `either "Existing users" or "Current logged-in user only"`) {
		t.Errorf("FEU + console accepted: %v", err)
	}
	s.UserHome = &UserHomeTargets{Console: true, Template: true}
	if err := s.Validate(); err != nil {
		t.Error(err)
	}
	if l := s.HomeTargets().Label(); l != "the user logged in at install time + new users (user template)" {
		t.Errorf("label %q", l)
	}
}

func TestExportUserHome(t *testing.T) {
	live, root := homeFixture(t)
	out := t.TempDir()
	scripts := t.TempDir()
	mk(t, filepath.Join(scripts, "postinstall"), "#!/bin/bash\necho vendor\n", 0o755)
	s := DefaultSettings("Trial", out)
	s.Format = FormatBoth
	s.ScriptsDir = scripts

	fr := &fakeRunner{}
	var pkgRoot, dmgRoot, postinstall, preinstall string
	fr.onRun = func(name string, args []string) (string, error) {
		switch name {
		case "pkgbuild":
			for i, a := range args {
				switch a {
				case "--root":
					pkgRoot = args[i+1]
				case "--scripts":
					b, _ := os.ReadFile(filepath.Join(args[i+1], "postinstall"))
					postinstall = string(b)
					b, _ = os.ReadFile(filepath.Join(args[i+1], "preinstall"))
					preinstall = string(b)
				}
			}
		case "hdiutil":
			dmgRoot = args[4]
		}
		return "", nil
	}
	plan := PlanFromTree(root)
	sum := Summarize(plan, s, false)
	if len(sum.Info) != 4 || !strings.Contains(sum.Info[0], "2 file(s) in user home folders → the user logged in at install time") ||
		sum.Info[1] != ConsoleUserNote+ConsoleUserHint || sum.Info[2] != NotTransactionalNote ||
		!strings.Contains(sum.Info[3], "Fill existing users") {
		t.Errorf("summary info = %q", sum.Info)
	}
	res, err := Exporter{Runner: fr, GOOS: "darwin", KeepStage: true}.Export(context.Background(), plan, s)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(res.StageDir)

	exists := func(root, p string) bool { _, err := os.Lstat(StagePath(root, p)); return err == nil }
	base := UserHomeStage(s.Identifier)
	if !exists(pkgRoot, base+"/Desktop/note.txt") || exists(pkgRoot, filepath.Join(live, "Users/trialuser/Desktop/note.txt")) {
		t.Error("pkg stage: user file must be under the staging folder, not /Users")
	}
	if fi, err := os.Stat(StagePath(pkgRoot, base+"/Library")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("staged ~/Library must copy the live folder's mode (0700): %v %v", fi, err)
	}
	if !exists(pkgRoot, filepath.Join(live, "Users/Shared/shared.txt")) {
		t.Error("pkg stage: /Users/Shared must stay absolute")
	}
	if !exists(dmgRoot, filepath.Join(live, "Users/trialuser/Desktop/note.txt")) || exists(dmgRoot, base) {
		t.Error("dmg stage must keep /Users/<name>/ paths (Jamf FEU/FUT)")
	}
	if !strings.Contains(postinstall, "'f|Desktop/note.txt'") || !strings.Contains(postinstall, "echo vendor") ||
		strings.Index(postinstall, userHomeEnd) > strings.Index(postinstall, "echo vendor") {
		t.Errorf("postinstall wrong:\n%s", postinstall)
	}
	bashSyntax(t, "postinstall", postinstall)
	if !strings.Contains(preinstall, userGuardBegin) || !strings.Contains(preinstall, "local CONSOLE=1") {
		t.Errorf("preinstall guard missing:\n%s", preinstall)
	}
	bashSyntax(t, "preinstall", preinstall)
	_ = fs.ModePerm
}
