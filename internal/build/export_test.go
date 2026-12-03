package build

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jessejwatson/snapdunk/internal/snapshot"
	"github.com/jessejwatson/snapdunk/internal/tree"
)

// fakeRunner records commands instead of executing them.
type fakeRunner struct {
	calls   [][]string
	missing map[string]bool
	onRun   func(name string, args []string) (string, error)
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) (string, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	if name == "ditto" { // behave like ditto so later steps see the staged files
		if err := (Stager{}).copyTree(args[0], args[1]); err != nil {
			return "", err
		}
	}
	if f.onRun != nil {
		return f.onRun(name, args)
	}
	return "", nil
}

func (f *fakeRunner) LookPath(name string) (string, error) {
	if f.missing[name] {
		return "", fmt.Errorf("not found")
	}
	return "/usr/bin/" + name, nil
}

func mk(t *testing.T, p, content string, mode fs.FileMode) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// liveFixture builds a fake "installed" tree and the curated tree for it.
func liveFixture(t *testing.T) (live string, root *tree.Node) {
	live, _ = filepath.EvalSymlinks(t.TempDir())
	app := filepath.Join(live, "Applications", "Demo.app")
	mk(t, filepath.Join(app, "Contents", "Info.plist"), "<plist/>", 0o644)
	mk(t, filepath.Join(app, "Contents", "MacOS", "Demo"), "#!/bin/sh\n", 0o755)
	mk(t, filepath.Join(live, "Library", "Demo", "settings.conf"), "x=1", 0o600)
	mk(t, filepath.Join(live, "Library", "Demo", "noise.log"), "", 0o644)
	os.Symlink("settings.conf", filepath.Join(live, "Library", "Demo", "current"))

	var changes []snapshot.Change
	filepath.WalkDir(live, func(p string, d fs.DirEntry, err error) error {
		if p == live || err != nil {
			return err
		}
		if strings.HasPrefix(p, filepath.Join(live, "Applications")) && p != filepath.Join(live, "Applications") {
			return fs.SkipDir // the app is added manually below
		}
		e, _ := snapshot.StatEntry(p)
		changes = append(changes, snapshot.Change{Kind: snapshot.New, Entry: e})
		return nil
	})
	root = tree.Build(changes, snapshot.NewMatcher([]string{"*.log"}))
	e, _ := snapshot.StatEntry(app)
	root.AddManual(app, "", e)
	return live, root
}

func TestStageAndPermissions(t *testing.T) {
	live, root := liveFixture(t)
	// Recursive mode edit on the manually added app; per-file override on the conf.
	root.Find(filepath.Join(live, "Applications", "Demo.app")).Perm = &tree.PermEdit{Mode: 0o750, SetMode: true, Recursive: true}
	root.Find(filepath.Join(live, "Library", "Demo")).Perm = &tree.PermEdit{Mode: 0o700, SetMode: true, Recursive: true}
	root.Find(filepath.Join(live, "Library", "Demo", "settings.conf")).Perm = &tree.PermEdit{Mode: 0o640, SetMode: true}

	plan := PlanFromTree(root)
	stage := t.TempDir()
	var warnings []string
	st := Stager{Runner: &fakeRunner{}, Warn: func(w string) { warnings = append(warnings, w) }}
	if err := st.Stage(context.Background(), plan, stage); err != nil {
		t.Fatal(err)
	}
	if err := st.ApplyPerms(context.Background(), plan, stage, nil); err != nil {
		t.Fatal(err)
	}
	sp := func(rel string) string { return StagePath(stage, filepath.Join(live, rel)) }
	mode := func(rel string) fs.FileMode {
		fi, err := os.Lstat(sp(rel))
		if err != nil {
			t.Fatalf("%s not staged: %v", rel, err)
		}
		return fi.Mode()
	}
	if _, err := os.Lstat(sp("Library/Demo/noise.log")); err == nil {
		t.Error("noise file should not be staged")
	}
	if m := mode("Library/Demo/current"); m&fs.ModeSymlink == 0 {
		t.Error("symlink not preserved")
	}
	for rel, want := range map[string]fs.FileMode{
		"Applications/Demo.app":                     fs.ModeDir | 0o750,
		"Applications/Demo.app/Contents/MacOS/Demo": 0o750, // deep: inside recursive copy
		"Applications/Demo.app/Contents/Info.plist": 0o750,
		"Library/Demo":                              fs.ModeDir | 0o700,
		"Library/Demo/settings.conf":                0o640, // own edit overrides parent
	} {
		if got := mode(rel); got != want {
			t.Errorf("%s mode = %v, want %v", rel, got, want)
		}
	}
	// Live files are untouched.
	if fi, _ := os.Stat(filepath.Join(live, "Library", "Demo", "settings.conf")); fi.Mode().Perm() != 0o600 {
		t.Error("live file permissions changed!")
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings %v", warnings)
	}
}

func TestOwnerEditWithoutRootWarns(t *testing.T) {
	live, root := liveFixture(t)
	root.Find(filepath.Join(live, "Library", "Demo", "settings.conf")).Perm = &tree.PermEdit{Owner: "root", Group: "wheel"}
	plan := PlanFromTree(root)
	stage := t.TempDir()
	var warnings []string
	st := Stager{Runner: &fakeRunner{}, Warn: func(w string) { warnings = append(warnings, w) }}
	st.Stage(context.Background(), plan, stage)
	if err := st.ApplyPerms(context.Background(), plan, stage, nil); err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "needs sudo") {
		t.Fatalf("warnings = %v", warnings)
	}
}

func TestExportCommandSequence(t *testing.T) {
	live, root := liveFixture(t)
	out := t.TempDir()
	scripts := t.TempDir()
	mk(t, filepath.Join(scripts, "postinstall"), "#!/bin/sh\necho done\n", 0o755)

	s := DefaultSettings("Demo App", out)
	s.Version = "2.0"
	s.Format = FormatBoth
	s.SigningIdentity = "Developer ID Installer: Example (ABCDE12345)"
	s.ScriptsDir = scripts

	fr := &fakeRunner{}
	var plist string
	fr.onRun = func(name string, args []string) (string, error) {
		for i, a := range args {
			if a == "--component-plist" {
				b, _ := os.ReadFile(args[i+1])
				plist = string(b)
			}
		}
		return "", nil
	}
	x := Exporter{Runner: fr, GOOS: "darwin"}
	res, err := x.Export(context.Background(), PlanFromTree(root), s)
	if err != nil {
		t.Fatal(err)
	}

	var names []string
	for _, c := range fr.calls {
		names = append(names, c[0])
	}
	// darwin: files are copied with ditto (preserves xattrs/ACLs).
	got := strings.Join(names, ",")
	if !strings.HasPrefix(got, "ditto,") || !strings.HasSuffix(got, "pkgbuild,productbuild,productsign,hdiutil") {
		t.Fatalf("command sequence = %s", got)
	}
	var dittoApp bool
	for _, c := range fr.calls {
		if c[0] == "ditto" && c[1] == filepath.Join(live, "Applications", "Demo.app") {
			dittoApp = true
		}
	}
	if !dittoApp {
		t.Error("app bundle should be copied with ditto as one unit")
	}

	pkgbuild := fr.calls[len(fr.calls)-4]
	joined := strings.Join(pkgbuild, " ")
	for _, want := range []string{"--identifier com.snapdunk.demo-app", "--version 2.0", "--ownership recommended", "--scripts ", "--component-plist "} {
		if !strings.Contains(joined, want) {
			t.Errorf("pkgbuild missing %q: %s", want, joined)
		}
	}
	wantApp := strings.TrimPrefix(filepath.Join(live, "Applications", "Demo.app"), "/")
	if !strings.Contains(plist, "<string>"+wantApp+"</string>") || !strings.Contains(plist, "<false/>") {
		t.Errorf("component plist wrong:\n%s", plist)
	}
	sign := fr.calls[len(fr.calls)-2]
	if sign[2] != s.SigningIdentity || sign[4] != filepath.Join(out, "Demo_App-2.0.pkg") {
		t.Errorf("productsign args %q", sign)
	}
	if want := []string{filepath.Join(out, "Demo_App-2.0.pkg"), filepath.Join(out, "Demo_App-2.0.dmg")}; strings.Join(res.Outputs, "|") != strings.Join(want, "|") {
		t.Errorf("outputs = %v", res.Outputs)
	}
	if _, err := os.Stat(res.StageDir); !os.IsNotExist(err) {
		t.Error("staging dir should be cleaned up")
	}
}

func TestExportNeedsMacTools(t *testing.T) {
	_, root := liveFixture(t)
	fr := &fakeRunner{missing: map[string]bool{"pkgbuild": true}}
	_, err := Exporter{Runner: fr}.Export(context.Background(), PlanFromTree(root), DefaultSettings("X", t.TempDir()))
	if err == nil || !strings.Contains(err.Error(), "requires macOS") {
		t.Fatalf("err = %v", err)
	}
	if len(fr.calls) != 0 {
		t.Error("nothing should run when tools are missing")
	}
}

func TestSummarize(t *testing.T) {
	live, root := liveFixture(t)
	p := PlanFromTree(root)
	p.Items = append(p.Items, Item{Src: filepath.Join(live, "gone"), Dest: "/Users/bob/gone"})
	sum := Summarize(p, DefaultSettings("X", "/o"), false)
	// Dirs: Applications, Demo.app, Contents, MacOS, Library, Library/Demo.
	// Files: Info.plist, Demo, settings.conf (noise.log is unticked).
	if sum.Files != 3 || sum.Symlinks != 1 || sum.Dirs != 6 {
		t.Errorf("summary counts %+v", sum)
	}
	all := strings.Join(sum.Warnings, "\n")
	for _, w := range []string{"under /Users", "no longer exist", "unsigned", "Not running as root"} {
		if !strings.Contains(all, w) {
			t.Errorf("missing warning %q in:\n%s", w, all)
		}
	}
}

// trialFixture mirrors `make trial-install`: a fake app WITHOUT Info.plist
// whose files arrive in the diff individually, plus one modified file.
func trialFixture(t *testing.T, withInfoPlist bool) (live string, root *tree.Node) {
	live, _ = filepath.EvalSymlinks(t.TempDir())
	app := filepath.Join(live, "Applications", "Trial.app")
	mk(t, filepath.Join(app, "Contents", "MacOS", "Trial"), "#!/bin/sh\n", 0o755)
	if withInfoPlist {
		mk(t, filepath.Join(app, "Contents", "Info.plist"), "<plist/>", 0o644)
	}
	mk(t, filepath.Join(live, "Library", "LaunchDaemons", "com.vendor.trial.plist"), "<plist/>", 0o644)
	var changes []snapshot.Change
	filepath.WalkDir(live, func(p string, d fs.DirEntry, err error) error {
		if p != live && err == nil {
			e, _ := snapshot.StatEntry(p)
			changes = append(changes, snapshot.Change{Kind: snapshot.New, Entry: e})
		}
		return err
	})
	return live, tree.Build(changes, nil)
}

// Regression for the trial-flow export failure: a staged .app without
// Contents/Info.plist must not be listed in the component plist (pkgbuild
// rejects it); it is staged as plain files and reported as a warning.
func TestExportSkipsInvalidBundleInComponentPlist(t *testing.T) {
	live, root := trialFixture(t, false)
	out := t.TempDir()
	fr := &fakeRunner{}
	var pkgArgs []string
	fr.onRun = func(name string, args []string) (string, error) {
		if name == "pkgbuild" {
			pkgArgs = args
		}
		return "", nil
	}
	res, err := Exporter{Runner: fr, GOOS: "darwin"}.Export(context.Background(), PlanFromTree(root), DefaultSettings("Trial", out))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(pkgArgs, " "), "--component-plist") {
		t.Errorf("invalid bundle passed to pkgbuild via component plist: %q", pkgArgs)
	}
	var warned bool
	for _, w := range res.Warnings {
		warned = warned || strings.Contains(w, "Trial.app has no Contents/Info.plist")
	}
	if !warned {
		t.Errorf("no warning about the invalid bundle: %v", res.Warnings)
	}
	_ = live
}

// With a real Info.plist the same tree lists the bundle, non-relocatable.
func TestExportListsValidBundle(t *testing.T) {
	live, root := trialFixture(t, true)
	fr := &fakeRunner{}
	var plist string
	fr.onRun = func(name string, args []string) (string, error) {
		for i, a := range args {
			if a == "--component-plist" {
				b, _ := os.ReadFile(args[i+1])
				plist = string(b)
			}
		}
		return "", nil
	}
	if _, err := (Exporter{Runner: fr, GOOS: "darwin"}).Export(context.Background(), PlanFromTree(root), DefaultSettings("Trial", t.TempDir())); err != nil {
		t.Fatal(err)
	}
	want := strings.TrimPrefix(filepath.Join(live, "Applications", "Trial.app"), "/")
	if !strings.Contains(plist, "<string>"+want+"</string>") {
		t.Fatalf("component plist missing %s:\n%s", want, plist)
	}
}

// Selecting only a modified file inside an app still stages the whole bundle,
// and per-node permission edits inside it are still applied.
func TestBundlePackagedWhole(t *testing.T) {
	live, _ := filepath.EvalSymlinks(t.TempDir())
	app := filepath.Join(live, "Applications", "Old.app")
	mk(t, filepath.Join(app, "Contents", "Info.plist"), "<plist/>", 0o644)
	mk(t, filepath.Join(app, "Contents", "MacOS", "Old"), "v2", 0o755)
	mk(t, filepath.Join(app, "Contents", "Resources", "a.txt"), "a", 0o644)
	mk(t, filepath.Join(app, "Contents", "Resources", ".DS_Store"), "", 0o644)

	e1, _ := snapshot.StatEntry(filepath.Join(app, "Contents", "MacOS", "Old"))
	e2, _ := snapshot.StatEntry(filepath.Join(app, "Contents", "Resources", ".DS_Store"))
	root := tree.Build([]snapshot.Change{
		{Kind: snapshot.Modified, Entry: e1},
		{Kind: snapshot.New, Entry: e2},
	}, snapshot.NewMatcher([]string{".DS_Store"}))
	root.Find(filepath.Join(app, "Contents", "MacOS", "Old")).Perm = &tree.PermEdit{Mode: 0o700, SetMode: true}

	plan := PlanFromTree(root)
	if len(plan.Items) != 2 || plan.Items[0].Dest != app || !plan.Items[0].Recursive || !plan.Items[1].PermOnly {
		t.Fatalf("plan = %+v", plan.Items)
	}
	if len(plan.Notes) != 1 || !strings.Contains(plan.Notes[0], "1 unticked") {
		t.Errorf("notes = %v", plan.Notes)
	}
	stage := t.TempDir()
	st := Stager{Runner: &fakeRunner{}}
	if err := st.Stage(context.Background(), plan, stage); err != nil {
		t.Fatal(err)
	}
	if err := st.ApplyPerms(context.Background(), plan, stage, nil); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"Contents/Info.plist", "Contents/Resources/a.txt", "Contents/MacOS/Old"} {
		if _, err := os.Stat(StagePath(stage, filepath.Join(app, rel))); err != nil {
			t.Errorf("%s not staged: %v", rel, err)
		}
	}
	if fi, _ := os.Stat(StagePath(stage, filepath.Join(app, "Contents", "MacOS", "Old"))); fi.Mode().Perm() != 0o700 {
		t.Errorf("perm edit inside bundle not applied: %v", fi.Mode())
	}
}

func TestBuildLogWrittenOnFailure(t *testing.T) {
	_, root := trialFixture(t, true)
	out := t.TempDir()
	long := strings.Repeat("x", 5000)
	fr := &fakeRunner{onRun: func(name string, _ []string) (string, error) {
		if name == "pkgbuild" {
			return "pkgbuild: error: Path \"" + long + "\" is bad\n", fmt.Errorf("exit status 1")
		}
		return "", nil
	}}
	res, err := Exporter{Runner: fr, GOOS: "darwin"}.Export(context.Background(), PlanFromTree(root), DefaultSettings("Trial", out))
	if err == nil {
		t.Fatal("expected failure")
	}
	if !strings.Contains(err.Error(), long) {
		t.Error("error output was truncated")
	}
	if res.LogPath != filepath.Join(out, LogName) {
		t.Fatalf("LogPath = %q", res.LogPath)
	}
	b, _ := os.ReadFile(res.LogPath)
	for _, want := range []string{"$ pkgbuild --root", long, "EXPORT FAILED"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("log missing %.40q", want)
		}
	}
}

// Part A regression: a permission edit on a synthetic parent folder (no
// snapshot entry, e.g. the user's home) is applied to the staged folder, and
// "apply to enclosed items" reaches everything below it.
func TestPermOnContextFolder(t *testing.T) {
	live, _ := filepath.EvalSymlinks(t.TempDir())
	home := filepath.Join(live, "Users", "me")
	mk(t, filepath.Join(home, "Desktop", "note.txt"), "hi", 0o644)
	mk(t, filepath.Join(home, "Library", "Prefs", "x.plist"), "<plist/>", 0o644)

	var changes []snapshot.Change
	for _, rel := range []string{"Desktop/note.txt", "Library/Prefs/x.plist"} {
		e, _ := snapshot.StatEntry(filepath.Join(home, rel))
		changes = append(changes, snapshot.Change{Kind: snapshot.New, Entry: e})
	}
	root := tree.Build(changes, nil)
	homeNode := root.Find(home)
	if homeNode.HasEntry {
		t.Fatal("fixture: home must be a context node")
	}
	if why := homeNode.EditReason(); why != "" {
		t.Fatalf("home folder not editable: %s", why)
	}
	homeNode.Perm = &tree.PermEdit{Mode: 0o750, SetMode: true}                                                   // folder only
	root.Find(filepath.Join(home, "Library")).Perm = &tree.PermEdit{Mode: 0o700, SetMode: true, Recursive: true} // enclosed too

	plan := PlanFromTree(root)
	stage := t.TempDir()
	st := Stager{Runner: &fakeRunner{}}
	if err := st.Stage(context.Background(), plan, stage); err != nil {
		t.Fatal(err)
	}
	if err := st.ApplyPerms(context.Background(), plan, stage, nil); err != nil {
		t.Fatal(err)
	}
	mode := func(rel string) fs.FileMode {
		fi, err := os.Lstat(StagePath(stage, filepath.Join(home, rel)))
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		return fi.Mode().Perm()
	}
	for rel, want := range map[string]fs.FileMode{
		".":                     0o750, // edit on the context folder itself
		"Desktop/note.txt":      0o644, // non-recursive edit doesn't leak
		"Library":               0o700,
		"Library/Prefs":         0o700, // context folder inside a recursive edit
		"Library/Prefs/x.plist": 0o700,
	} {
		if got := mode(rel); got != want {
			t.Errorf("%s = %o, want %o", rel, got, want)
		}
	}
}
