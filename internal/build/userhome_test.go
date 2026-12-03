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

	"gopkg.in/yaml.v3"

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
		"local FEU=1 FUT=1 CONSOLE=0 DEFER=0",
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
	for _, c := range []struct {
		name string
		t    UserHomeTargets
	}{{"console", current}, {"console-defer", UserHomeTargets{Console: true, Defer: true, Template: true}}} {
		post, _ := MergePostinstall(UserHomeScript("com.x.demo", c.t, goldenItems), "")
		checkGolden(t, "userhome-postinstall-"+c.name+".golden", post)
		pre, _ := MergeScript("preinstall", UserHomeGuard(c.t), "")
		checkGolden(t, "userhome-preinstall-"+c.name+".golden", pre)
		for _, w := range []string{
			`scutil <<< "show State:/Users/ConsoleUser"`,
			`"" | root | loginwindow | _mbsetupuser) return 1`,
			"dscl . -read \"/Users/$user\" NFSHomeDirectory",
			"id -gn \"$user\"",
		} {
			if !strings.Contains(post, w) {
				t.Errorf("%s postinstall missing %q", c.name, w)
			}
		}
	}
	post, _ := MergePostinstall(UserHomeScript("com.x.demo", current, goldenItems), "")
	if !strings.Contains(post, "local FEU=0 FUT=0 CONSOLE=1 DEFER=0") {
		t.Error("current-only flags")
	}
	pre, _ := MergeScript("preinstall", UserHomeGuard(current), "")
	if !strings.Contains(pre, "local REQUIRE_USER=1") {
		t.Error("guard must require a user in current-only mode")
	}
	for _, tg := range []UserHomeTargets{{Console: true, Defer: true}, {Existing: true}, {Template: true}} {
		if g := UserHomeGuard(tg); !strings.Contains(g, "local REQUIRE_USER=0") {
			t.Errorf("%+v: guard must not require a user", tg)
		}
	}
	if g := UserHomeGuard(UserHomeTargets{Console: true, Template: true}); !strings.Contains(g, "local REQUIRE_USER=1") {
		t.Error("FUT does not stand in for the current user: the guard must still run")
	}
}

func TestDeliverGolden(t *testing.T) {
	sh := DeliverScript("com.x.demo", "1.2", goldenItems)
	checkGolden(t, "userhome-deliver.sh.golden", sh)
	plist := DeliverPlist("com.x.demo")
	golden := filepath.Join("testdata", "userhome-deliver.plist.golden")
	if *update {
		os.WriteFile(golden, []byte(plist), 0o644)
	}
	if want, _ := os.ReadFile(golden); string(want) != plist {
		t.Errorf("plist differs from %s", golden)
	}
	for _, w := range []string{"<string>com.snapdunk.com.x.demo.deliver</string>", "<key>RunAtLoad</key>\n\t<true/>",
		"<integer>15</integer>", "<string>/Library/Application Support/snapdunk/com.x.demo/deliver.sh</string>"} {
		if !strings.Contains(plist, w) {
			t.Errorf("plist missing %q", w)
		}
	}
	if plutil, err := exec.LookPath("plutil"); err == nil {
		if out, err := exec.Command(plutil, "-lint", golden).CombinedOutput(); err != nil {
			t.Errorf("plutil -lint: %v\n%s", err, out)
		}
	}
}

func TestMergePostinstall(t *testing.T) {
	gen := UserHomeScript("a.b", UserHomeTargets{Console: true}, []UserItem{{Rel: "x"}})
	if !strings.Contains(gen, "local FEU=0 FUT=0 CONSOLE=1 DEFER=0") {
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
	if d := s.HomeTargets(); !d.Console || d.Existing || d.Template || d.Defer {
		t.Fatalf("default must be current user only, got %+v", d)
	}
	s.UserHome = &UserHomeTargets{Existing: true, Console: true}
	if err := s.Validate(); err == nil || !strings.Contains(err.Error(), `either "Existing users" or "Current logged-in user only"`) {
		t.Errorf("FEU + console accepted: %v", err)
	}
	s.UserHome = &UserHomeTargets{Existing: true, Defer: true}
	if err := s.Validate(); err == nil || !strings.Contains(err.Error(), "only works with") {
		t.Errorf("deferral without current user accepted: %v", err)
	}
	s.UserHome = &UserHomeTargets{Console: true, Template: true, Defer: true}
	if err := s.Validate(); err != nil {
		t.Error(err)
	}
}

func TestSummaryLines(t *testing.T) {
	for tg, want := range map[UserHomeTargets]string{
		{Console: true}:                              "3 files → logged-in user. Install will FAIL if no user is logged in. Enable 'deliver to the first user who logs in' to defer instead.",
		{Console: true, Template: true}:              "3 files → logged-in user + new user template. Install will FAIL if no user is logged in. Enable 'deliver to the first user who logs in' to defer instead.",
		{Console: true, Defer: true}:                 "3 files → logged-in user now, or the first user to log in (one-time, self-removing)",
		{Console: true, Defer: true, Template: true}: "3 files → logged-in user now, or the first user to log in (one-time, self-removing) + new user template",
		{Existing: true}:                             "3 files → all existing users",
		{Existing: true, Template: true}:             "3 files → all existing users + new user template",
		{Template: true}:                             "3 files → new user template",
	} {
		if got := tg.SummaryLine(3); got != want {
			t.Errorf("%+v:\n got %q\nwant %q", tg, got, want)
		}
	}
	if got := (UserHomeTargets{Existing: true}).SummaryLine(1); got != "1 file → all existing users" {
		t.Errorf("singular: %q", got)
	}
}

func TestUserHomeTargetsYAML(t *testing.T) {
	var s struct {
		U *UserHomeTargets `yaml:"user_home"`
	}
	// Keys missing from an older save get the defaults (current user on).
	if err := yaml.Unmarshal([]byte("user_home:\n  newUsers: true\n"), &s); err != nil {
		t.Fatal(err)
	}
	if *s.U != (UserHomeTargets{Console: true, Template: true}) {
		t.Errorf("partial = %+v", *s.U)
	}
	b, _ := yaml.Marshal(UserHomeTargets{Console: true, Defer: true})
	for _, k := range []string{"currentUser: true", "existingUsers: false", "newUsers: false", "deferToFirstLogin: true"} {
		if !strings.Contains(string(b), k) {
			t.Errorf("yaml missing %q:\n%s", k, b)
		}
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
	if len(sum.Info) != 3 || !strings.HasPrefix(sum.Info[0], "2 files → logged-in user. Install will FAIL") ||
		sum.Info[1] != NotTransactionalNote || !strings.Contains(sum.Info[2], "Fill existing users") {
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
	if !strings.Contains(preinstall, userGuardBegin) || !strings.Contains(preinstall, "local REQUIRE_USER=1") {
		t.Errorf("preinstall guard missing:\n%s", preinstall)
	}
	bashSyntax(t, "preinstall", preinstall)
	_ = fs.ModePerm
}

func TestExportDeferPayload(t *testing.T) {
	for _, deferOn := range []bool{false, true} {
		_, root := homeFixture(t)
		s := DefaultSettings("Trial", t.TempDir())
		s.UserHome = &UserHomeTargets{Console: true, Defer: deferOn}
		fr := &fakeRunner{}
		var pkgRoot string
		fr.onRun = func(name string, args []string) (string, error) {
			for i, a := range args {
				if name == "pkgbuild" && a == "--root" {
					pkgRoot = args[i+1]
				}
			}
			return "", nil
		}
		res, err := Exporter{Runner: fr, GOOS: "darwin", KeepStage: true}.Export(context.Background(), PlanFromTree(root), s)
		if err != nil {
			t.Fatal(err)
		}
		for path, mode := range map[string]os.FileMode{
			DeliverScriptPath(s.Identifier):       0o755,
			DeliverPlistPayloadPath(s.Identifier): 0o644,
		} {
			fi, err := os.Stat(StagePath(pkgRoot, path))
			switch {
			case !deferOn && err == nil:
				t.Errorf("current-only payload must not contain %s", path)
			case deferOn && (err != nil || fi.Mode().Perm() != mode):
				t.Errorf("defer payload: %s: %v %v (want %o)", path, fi, err, mode)
			}
		}
		if _, err := os.Stat(StagePath(pkgRoot, DeliverPlistPath(s.Identifier))); err == nil {
			t.Error("the payload must never install into /Library/LaunchDaemons directly")
		}
		os.RemoveAll(res.StageDir)
	}
}
