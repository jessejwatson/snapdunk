package build

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// scriptEnv runs the generated pre/postinstall scripts with stubbed macOS
// tools (scutil, dscl, id, ditto, chown, stat, logger) placed first on the
// script's PATH, and the staging folder redirected to a temp dir.
type scriptEnv struct {
	t       *testing.T
	dir     string // temp root
	bin     string // stub tools
	stage   string // stand-in for UserHomeStage
	homes   string // homes live here: <homes>/<user>
	logFile string // logger + chown calls
}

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
esac
`

func newScriptEnv(t *testing.T) *scriptEnv {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	dir := t.TempDir()
	e := &scriptEnv{t: t, dir: dir, bin: filepath.Join(dir, "bin"), stage: filepath.Join(dir, "stage"),
		homes: filepath.Join(dir, "homes"), logFile: filepath.Join(dir, "log")}
	for _, tool := range []string{"scutil", "dscl", "id", "ditto", "chown", "stat", "logger"} {
		mk(t, filepath.Join(e.bin, tool), stubs, 0o755)
	}
	mk(t, filepath.Join(e.stage, "Desktop", "note.txt"), "hello", 0o644)
	return e
}

func (e *scriptEnv) home(user string) string {
	h := filepath.Join(e.homes, user)
	os.MkdirAll(h, 0o755)
	return h
}

// run renders name for targets, merges user's script, runs it and returns
// the exit code and output (stdout+stderr+stub log).
func (e *scriptEnv) run(name string, targets UserHomeTargets, user, console, users, volume string) (int, string) {
	e.t.Helper()
	items := []UserItem{{Rel: "Desktop", Dir: true}, {Rel: "Desktop/note.txt"}}
	gen := UserHomeGuard(targets)
	if name == "postinstall" {
		gen = UserHomeScript("com.x.demo", targets, items)
	}
	script, _ := MergeScript(name, gen, user)
	script = strings.Replace(script, "local PATH=/usr/bin:", "local PATH="+e.bin+":/usr/bin:", 1)
	script = strings.Replace(script, shQuote(UserHomeStage("com.x.demo")), shQuote(e.stage), 1)
	p := filepath.Join(e.dir, name)
	os.WriteFile(p, []byte(script), 0o755)
	os.Remove(e.logFile)
	// SNAPDUNK_TEST_BASH runs the scripts with another bash, e.g. a wrapper
	// around the bash:3.2 Docker image (macOS ships bash 3.2).
	bash := os.Getenv("SNAPDUNK_TEST_BASH")
	if bash == "" {
		bash = "bash"
	}
	cmd := exec.Command(bash, p, "/pkg", "/", volume, "/")
	cmd.Env = append(os.Environ(), "SD_CONSOLE="+console, "SD_USERS="+users, "SD_HOMES="+e.homes, "SD_LOG="+e.logFile)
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

func TestPreinstallGuard(t *testing.T) {
	e := newScriptEnv(t)
	console := UserHomeTargets{Console: true}
	for _, nobody := range []string{"", "loginwindow", "root", "_mbsetupuser"} {
		code, out := e.run("preinstall", console, "echo vendor-pre\n", nobody, "", "/")
		if code != 1 || !strings.Contains(out, "logger no user is logged in") || strings.Contains(out, "vendor-pre") {
			t.Errorf("console=%q: preinstall must abort before the user's script (code %d):\n%s", nobody, code, out)
		}
	}
	if code, out := e.run("preinstall", console, "echo vendor-pre\n", "alice", "", "/"); code != 0 || !strings.Contains(out, "vendor-pre") {
		t.Errorf("logged-in user must pass (code %d):\n%s", code, out)
	}
	if code, out := e.run("preinstall", console, "", "alice", "", "/Volumes/Other"); code != 1 || !strings.Contains(out, "boot volume") {
		t.Errorf("non-boot volume must abort (code %d):\n%s", code, out)
	}
	// FEU/FUT need no logged-in user.
	if code, out := e.run("preinstall", UserHomeTargets{Existing: true}, "", "", "", "/"); code != 0 {
		t.Errorf("FEU must not require a console user (code %d):\n%s", code, out)
	}
}

func TestPostinstallConsoleUser(t *testing.T) {
	e := newScriptEnv(t)
	alice := e.home("alice")
	code, out := e.run("postinstall", DefaultUserHomeTargets, "", "alice", "", "/")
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
}

func TestPostinstallNoUserFails(t *testing.T) {
	e := newScriptEnv(t)
	for _, nobody := range []string{"", "loginwindow", "_mbsetupuser", "root"} {
		// The user's script still runs, but its "exit 0" can't hide the failure.
		code, out := e.run("postinstall", DefaultUserHomeTargets, "#!/bin/sh\necho vendor-post\nexit 0\n", nobody, "", "/")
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
	// bob's Desktop is a symlink: refused, counted as a failure.
	os.Symlink(e.dir, filepath.Join(bob, "Desktop"))
	code, out := e.run("postinstall", UserHomeTargets{Existing: true}, "", "", "alice 501\nbob 502\nnohome 503", "/")
	if code != 1 {
		t.Errorf("a failed user must fail the install (code %d):\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(alice, "Desktop", "note.txt")); err != nil {
		t.Errorf("other users must still be filled after a failure: %v\n%s", err, out)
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
	code, out := e.run("postinstall", UserHomeTargets{Template: true}, "", "", "", "/")
	if code != 1 || !strings.Contains(out, "new users will NOT get the files") {
		t.Errorf("missing template must fail (code %d):\n%s", code, out)
	}
}
