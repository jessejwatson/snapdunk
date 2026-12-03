package build

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// scriptEnv runs the generated scripts with stubbed macOS tools (scutil,
// dscl, id, ditto, chown, stat, logger, launchctl, sysctl) first on the
// script's PATH, the package folder in /Library/Application Support
// redirected to a temp dir, and /Library/LaunchDaemons to another.
type scriptEnv struct {
	t       *testing.T
	dir     string // temp root
	bin     string // stub tools
	base    string // stand-in for UserHomeBase
	stage   string // base/userhome
	daemons string // stand-in for /Library/LaunchDaemons
	homes   string // homes live here: <homes>/<user>
	logFile string // logger, chown and launchctl calls
}

const testID = "com.x.demo"

const stubs = `#!/usr/bin/env bash
# Stubs for the macOS tools the generated scripts call.
case "$(basename "$0")" in
scutil)
	cat >/dev/null
	if [ -n "${SD_CONSOLE-}" ]; then
		printf '<dictionary> {\n  GID : 20\n  Name : %s\n  SessionInfo : <array> {\n    0 : <dictionary> {\n      kCGSSessionUserNameKey : other\n    }\n  }\n}\n' "$SD_CONSOLE"
	else
		echo "  No such key"
	fi ;;
dscl)
	if [ "$2" = -list ]; then
		printf '%s\n' "_spotlight 89" "daemon 1"
		[ -z "$SD_USERS" ] || printf '%s\n' "$SD_USERS"
	else
		u=${3#/Users/}
		[ -d "$SD_HOMES/$u" ] && echo "NFSHomeDirectory: $SD_HOMES/$u"
	fi ;;
id) echo staff ;;
ditto) cp -R "$1" "$2" ;;
chown) echo "chown $*" >> "$SD_LOG" ;;
stat) echo 755 ;;
logger) shift 2; echo "logger $*" >> "$SD_LOG" ;;
launchctl) echo "launchctl $*" >> "$SD_LOG"; [ "$1" != bootout ] || [ -n "${SD_LOADED-}" ] ;;
sysctl) echo "{ sec = 1700000000, usec = 0 } Tue Nov 14 22:13:20 2023" ;;
esac
`

func newScriptEnv(t *testing.T) *scriptEnv {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	dir := t.TempDir()
	e := &scriptEnv{t: t, dir: dir, bin: filepath.Join(dir, "bin"), base: filepath.Join(dir, "base"),
		daemons: filepath.Join(dir, "LaunchDaemons"), homes: filepath.Join(dir, "homes"), logFile: filepath.Join(dir, "log")}
	e.stage = filepath.Join(e.base, "userhome")
	for _, tool := range []string{"scutil", "dscl", "id", "ditto", "chown", "stat", "logger", "launchctl", "sysctl"} {
		mk(t, filepath.Join(e.bin, tool), stubs, 0o755)
	}
	os.MkdirAll(e.daemons, 0o755)
	mk(t, filepath.Join(e.stage, "Desktop", "note.txt"), "hello", 0o644)
	return e
}

// withDelivery adds deliver.sh and the plist as the package installs them.
func (e *scriptEnv) withDelivery() {
	mk(e.t, filepath.Join(e.base, "deliver.sh"), e.localize(DeliverScript(testID, "2.0", testItems)), 0o755)
	mk(e.t, filepath.Join(e.base, DeliverLabel(testID)+".plist"), DeliverPlist(testID), 0o644)
}

func (e *scriptEnv) home(user string) string {
	h := filepath.Join(e.homes, user)
	os.MkdirAll(h, 0o755)
	return h
}

func (e *scriptEnv) exists(p string) bool { _, err := os.Lstat(p); return err == nil }

var testItems = []UserItem{{Rel: "Desktop", Dir: true}, {Rel: "Desktop/note.txt"}}

// localize points a rendered script at the stubs and temp folders.
func (e *scriptEnv) localize(script string) string {
	script = strings.Replace(script, "local PATH=/usr/bin:", "local PATH="+e.bin+":/usr/bin:", 1)
	script = strings.ReplaceAll(script, shQuote(UserHomeStage(testID)), shQuote(e.stage))
	script = strings.ReplaceAll(script, shQuote(UserHomeBase(testID)), shQuote(e.base))
	return strings.ReplaceAll(script, `"/Library/LaunchDaemons/`, `"`+e.daemons+`/`)
}

type runOpts struct {
	user    string // the project's own pre/postinstall
	console string // logged-in user ("" = nobody)
	users   string // dscl -list lines
	volume  string // installer $3 (default "/")
	loaded  bool   // launchctl bootout succeeds (a daemon is loaded)
}

// exec runs a script file and returns the exit code and output
// (stdout+stderr, then the stub log).
func (e *scriptEnv) exec(p string, o runOpts, args ...string) (int, string) {
	e.t.Helper()
	os.Remove(e.logFile)
	// SNAPDUNK_TEST_BASH runs the scripts with another bash, e.g. a wrapper
	// around the bash:3.2 Docker image (macOS ships bash 3.2).
	bash := os.Getenv("SNAPDUNK_TEST_BASH")
	if bash == "" {
		bash = "bash"
	}
	cmd := exec.Command(bash, append([]string{p}, args...)...)
	loaded := ""
	if o.loaded {
		loaded = "1"
	}
	cmd.Env = append(os.Environ(), "SD_CONSOLE="+o.console, "SD_USERS="+o.users, "SD_HOMES="+e.homes,
		"SD_LOG="+e.logFile, "SD_LOADED="+loaded)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		e.t.Fatal(err)
	}
	log, _ := os.ReadFile(e.logFile)
	return code, string(out) + string(log)
}

// run renders the pre/postinstall for targets, merges the project's own
// script and runs it like Installer does.
func (e *scriptEnv) run(name string, targets UserHomeTargets, o runOpts) (int, string) {
	e.t.Helper()
	gen := UserHomeGuard(targets)
	if name == "postinstall" {
		gen = UserHomeScript(testID, targets, testItems)
	}
	script, _ := MergeScript(name, gen, o.user)
	p := filepath.Join(e.dir, name)
	os.WriteFile(p, []byte(e.localize(script)), 0o755)
	if o.volume == "" {
		o.volume = "/"
	}
	return e.exec(p, o, "/pkg", "/", o.volume, "/")
}

var (
	current      = UserHomeTargets{Console: true}
	currentDefer = UserHomeTargets{Console: true, Defer: true}
)

func TestPreinstallGuard(t *testing.T) {
	e := newScriptEnv(t)
	for _, nobody := range []string{"", "loginwindow", "root", "_mbsetupuser"} {
		code, out := e.run("preinstall", current, runOpts{user: "echo vendor-pre\n", console: nobody})
		if code != 1 || !strings.Contains(out, "logger no user is logged in") || strings.Contains(out, "vendor-pre") {
			t.Errorf("console=%q: preinstall must abort before the user's script (code %d):\n%s", nobody, code, out)
		}
	}
	// FUT does not stand in for the current user: the guard still runs.
	if code, out := e.run("preinstall", UserHomeTargets{Console: true, Template: true}, runOpts{}); code != 1 {
		t.Errorf("current + new users, nobody logged in must abort (code %d):\n%s", code, out)
	}
	if code, out := e.run("preinstall", current, runOpts{user: "echo vendor-pre\n", console: "alice"}); code != 0 || !strings.Contains(out, "vendor-pre") {
		t.Errorf("logged-in user must pass (code %d):\n%s", code, out)
	}
	if code, out := e.run("preinstall", current, runOpts{console: "alice", volume: "/Volumes/Other"}); code != 1 || !strings.Contains(out, "boot volume") {
		t.Errorf("non-boot volume must abort (code %d):\n%s", code, out)
	}
	// Deferral and FEU need no logged-in user.
	for _, tg := range []UserHomeTargets{currentDefer, {Existing: true}} {
		if code, out := e.run("preinstall", tg, runOpts{}); code != 0 {
			t.Errorf("%+v: nobody logged in must pass (code %d):\n%s", tg, code, out)
		}
	}
}

func TestPostinstallConsoleUser(t *testing.T) {
	e := newScriptEnv(t)
	alice := e.home("alice")
	code, out := e.run("postinstall", current, runOpts{console: "alice"})
	if code != 0 {
		t.Fatalf("code %d:\n%s", code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(alice, "Desktop", "note.txt")); string(b) != "hello" {
		t.Errorf("note.txt not delivered to the console user's home:\n%s", out)
	}
	if !strings.Contains(out, "chown alice:staff "+filepath.Join(alice, "Desktop")) ||
		!strings.Contains(out, "chown -R -h alice:staff "+filepath.Join(alice, "Desktop", "note.txt")) {
		t.Errorf("created folder and file must be chowned to the user and their primary group:\n%s", out)
	}
	if strings.Contains(out, "other") {
		t.Errorf("SessionInfo user names must not be taken for the console user:\n%s", out)
	}
	if strings.Contains(out, "chown alice:staff "+alice+"\n") {
		t.Error("the home folder itself must not be re-owned")
	}
	if strings.Contains(out, "launchctl") {
		t.Errorf("no daemon without deferral:\n%s", out)
	}
}

func TestPostinstallNoUserFails(t *testing.T) {
	e := newScriptEnv(t)
	for _, nobody := range []string{"", "loginwindow", "_mbsetupuser", "root"} {
		// The user's script still runs, but its "exit 0" can't hide the failure.
		code, out := e.run("postinstall", current, runOpts{user: "#!/bin/sh\necho vendor-post\nexit 0\n", console: nobody})
		if code != 1 || !strings.Contains(out, "logger no user is logged in; user home files were NOT installed") ||
			!strings.Contains(out, "vendor-post") {
			t.Errorf("console=%q: want exit 1 after the user's script (code %d):\n%s", nobody, code, out)
		}
	}
}

func TestPostinstallFEUPartialFailure(t *testing.T) {
	e := newScriptEnv(t)
	alice := e.home("alice")
	bob := e.home("bob")
	carol := e.home("carol")
	// bob's Desktop is a symlink: refused, counted as a failure.
	os.Symlink(e.dir, filepath.Join(bob, "Desktop"))
	code, out := e.run("postinstall", UserHomeTargets{Existing: true}, runOpts{users: "alice 501\nbob 502\ncarol 503\nnohome 504"})
	if code != 1 {
		t.Errorf("a failed user must fail the install (code %d):\n%s", code, out)
	}
	for _, h := range []string{alice, carol} {
		if !e.exists(filepath.Join(h, "Desktop", "note.txt")) {
			t.Errorf("users before and after the failure must still be filled (%s):\n%s", h, out)
		}
	}
	for _, w := range []string{"refusing to write through symlink " + filepath.Join(bob, "Desktop"), "FAILED", "the install will be reported as failed"} {
		if !strings.Contains(out, w) {
			t.Errorf("log missing %q:\n%s", w, out)
		}
	}
	if strings.Contains(out, "_spotlight") || strings.Contains(out, "daemon") {
		t.Errorf("system accounts must be skipped:\n%s", out)
	}
}

func TestPostinstallTemplateMissingFails(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("would touch the real /Library/User Template")
	}
	if _, err := os.Stat("/Library/User Template"); err == nil {
		t.Skip("/Library/User Template exists here")
	}
	e := newScriptEnv(t)
	code, out := e.run("postinstall", UserHomeTargets{Template: true}, runOpts{})
	if code != 1 || !strings.Contains(out, "new users will NOT get the files") {
		t.Errorf("missing template must fail (code %d):\n%s", code, out)
	}
}

func TestPostinstallDeferLoggedInLeavesNoDaemon(t *testing.T) {
	e := newScriptEnv(t)
	e.withDelivery()
	alice := e.home("alice")
	code, out := e.run("postinstall", currentDefer, runOpts{console: "alice"})
	if code != 0 || !e.exists(filepath.Join(alice, "Desktop", "note.txt")) {
		t.Fatalf("logged-in user must get the files now (code %d):\n%s", code, out)
	}
	for _, p := range []string{filepath.Join(e.daemons, DeliverLabel(testID)+".plist"), filepath.Join(e.base, "deliver.sh"),
		filepath.Join(e.base, DeliverLabel(testID)+".plist")} {
		if e.exists(p) {
			t.Errorf("%s left behind after immediate delivery", p)
		}
	}
	if strings.Contains(out, "launchctl bootstrap") {
		t.Errorf("daemon must not be started:\n%s", out)
	}
}

func TestPostinstallDeferNobodyStartsDaemon(t *testing.T) {
	e := newScriptEnv(t)
	e.withDelivery()
	code, out := e.run("postinstall", currentDefer, runOpts{})
	daemon := filepath.Join(e.daemons, DeliverLabel(testID)+".plist")
	if code != 0 || !e.exists(daemon) || !e.exists(filepath.Join(e.stage, "Desktop", "note.txt")) {
		t.Fatalf("nobody logged in: daemon installed, staged files kept, exit 0 (code %d):\n%s", code, out)
	}
	for _, w := range []string{"chown root:wheel " + daemon, "launchctl bootstrap system " + daemon, "deferred to first login (" + DeliverLabel(testID) + ")"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q:\n%s", w, out)
		}
	}
	if fi, _ := os.Stat(daemon); fi == nil || fi.Mode().Perm() != 0o644 {
		t.Errorf("daemon plist mode: %v", fi)
	}

	// Without deliver.sh in place, deferral fails and so does the install.
	os.Remove(filepath.Join(e.base, "deliver.sh"))
	if code, out := e.run("postinstall", currentDefer, runOpts{}); code != 1 || !strings.Contains(out, "could not set up deferred delivery") {
		t.Errorf("broken deferral must fail (code %d):\n%s", code, out)
	}
}

func TestDeliverNoUser(t *testing.T) {
	e := newScriptEnv(t)
	e.withDelivery()
	deliver := filepath.Join(e.base, "deliver.sh")
	code, out := e.exec(deliver, runOpts{})
	if code != 0 || !e.exists(filepath.Join(e.stage, "Desktop", "note.txt")) || !e.exists(deliver) {
		t.Fatalf("no user: exit 0 and keep everything (code %d):\n%s", code, out)
	}
	if !strings.Contains(out, "logger "+DeliverLabel(testID)+": waiting for a user to log in") {
		t.Errorf("first run must say it is waiting:\n%s", out)
	}
	_, out = e.exec(deliver, runOpts{})
	if strings.Contains(out, "logger") {
		t.Errorf("'waiting' must be logged at most once per boot:\n%s", out)
	}
	if strings.Contains(out, "launchctl") {
		t.Errorf("must not boot out while waiting:\n%s", out)
	}
}

func TestDeliverSuccessRemovesItself(t *testing.T) {
	e := newScriptEnv(t)
	e.withDelivery()
	alice := e.home("alice")
	daemon := filepath.Join(e.daemons, DeliverLabel(testID)+".plist")
	mk(t, daemon, DeliverPlist(testID), 0o644)
	code, out := e.exec(filepath.Join(e.base, "deliver.sh"), runOpts{console: "alice", loaded: true})
	if code != 0 {
		t.Fatalf("code %d:\n%s", code, out)
	}
	if !e.exists(filepath.Join(alice, "Desktop", "note.txt")) || !strings.Contains(out, "chown -R -h alice:staff") {
		t.Errorf("files not delivered/owned:\n%s", out)
	}
	receipt, err := os.ReadFile(filepath.Join(e.base, "delivered-2.0"))
	if err != nil || !strings.Contains(string(receipt), "user=alice\n") || !strings.Contains(string(receipt), "date=") {
		t.Errorf("receipt: %q %v", receipt, err)
	}
	for _, p := range []string{daemon, filepath.Join(e.base, "deliver.sh"), e.stage, filepath.Join(e.base, DeliverLabel(testID)+".plist")} {
		if e.exists(p) {
			t.Errorf("%s not removed", p)
		}
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if last := lines[len(lines)-1]; last != "launchctl bootout system/"+DeliverLabel(testID) {
		t.Errorf("bootout must be the last step, got %q:\n%s", last, out)
	}
}

func TestDeliverFailureRetries(t *testing.T) {
	e := newScriptEnv(t)
	e.withDelivery()
	bob := e.home("bob")
	os.Symlink(e.dir, filepath.Join(bob, "Desktop"))
	deliver := filepath.Join(e.base, "deliver.sh")
	code, out := e.exec(deliver, runOpts{console: "bob"})
	if code == 0 {
		t.Fatalf("failure must exit non-zero:\n%s", out)
	}
	if e.exists(filepath.Join(e.base, "delivered-2.0")) {
		t.Error("no receipt on failure")
	}
	for _, p := range []string{deliver, filepath.Join(e.stage, "Desktop", "note.txt"), filepath.Join(e.base, DeliverLabel(testID)+".plist")} {
		if !e.exists(p) {
			t.Errorf("%s must be kept for the retry", p)
		}
	}
	if !strings.Contains(out, "logger "+DeliverLabel(testID)+": delivery to bob failed, retrying") || strings.Contains(out, "launchctl") {
		t.Errorf("failure log / no bootout:\n%s", out)
	}
	// The same failure again within 10 minutes is not logged again.
	if code, out := e.exec(deliver, runOpts{console: "bob"}); code == 0 || strings.Contains(out, "logger") {
		t.Errorf("repeat failure must be quiet but still fail (code %d):\n%s", code, out)
	}
	// ...but after 10 minutes it is.
	os.WriteFile(filepath.Join(e.base, ".lasterr"), []byte("1\nold\n"), 0o644)
	if _, out := e.exec(deliver, runOpts{console: "bob"}); !strings.Contains(out, "logger") {
		t.Errorf("failure must be logged again after 10 minutes:\n%s", out)
	}
}
