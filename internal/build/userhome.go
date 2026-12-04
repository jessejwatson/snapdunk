package build

import (
	"encoding/xml"
	"fmt"
	"path"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// UserHomeTargets selects where files captured in a user's home folder go
// when a .pkg is installed (Composer's FEU/FUT, plus "current user only").
// Saved in project.yaml under package.user_home.
type UserHomeTargets struct {
	Console  bool `yaml:"currentUser"`       // the user logged in at install time (excludes Existing)
	Existing bool `yaml:"existingUsers"`     // FEU: every local user, UID >= 501
	Template bool `yaml:"newUsers"`          // FUT: /Library/User Template/Non_localized
	Defer    bool `yaml:"deferToFirstLogin"` // with Console: nobody logged in → deliver at first login
}

// DefaultUserHomeTargets is "current logged-in user only".
var DefaultUserHomeTargets = UserHomeTargets{Console: true}

// UnmarshalYAML fills keys missing from a saved project with the defaults.
func (t *UserHomeTargets) UnmarshalYAML(n *yaml.Node) error {
	type plain UserHomeTargets
	v := plain(DefaultUserHomeTargets)
	if err := n.Decode(&v); err != nil {
		return err
	}
	*t = UserHomeTargets(v)
	return nil
}

// Option labels, shared by the settings screen and the summary.
const (
	LabelConsole  = "Current logged-in user only"
	LabelExisting = "Existing users"
	LabelTemplate = "New users"
	LabelDefer    = "If no one is logged in, deliver to the first user who logs in"
)

// NotTransactionalNote is shown on the summary whenever the .pkg delivers
// user-home files.
const NotTransactionalNote = "pkg installs aren't transactional: a script failure is reported, but files already installed stay."

// HomeTargets returns the configured targets (the default when unset).
func (s Settings) HomeTargets() UserHomeTargets {
	if s.UserHome == nil {
		return DefaultUserHomeTargets
	}
	return *s.UserHome
}

// Validate reports conflicting choices.
func (t UserHomeTargets) Validate() error {
	if t.Existing && t.Console {
		return fmt.Errorf("user home files: choose either %q or %q, not both", LabelExisting, LabelConsole)
	}
	if t.Defer && !t.Console {
		return fmt.Errorf("user home files: %q only works with %q", LabelDefer, LabelConsole)
	}
	return nil
}

// Deferred reports whether the deferred-delivery LaunchDaemon is used.
func (t UserHomeTargets) Deferred() bool { return t.Console && t.Defer }

// GuardNeeded reports whether the preinstall must refuse to install when
// nobody is logged in.
func (t UserHomeTargets) GuardNeeded() bool { return t.Console && !t.Defer }

// Label describes the targets in a few words, e.g. for logs.
func (t UserHomeTargets) Label() string {
	var parts []string
	switch {
	case t.Existing:
		parts = append(parts, "all existing users")
	case t.Deferred():
		parts = append(parts, "logged-in user now, or the first user to log in")
	case t.Console:
		parts = append(parts, "logged-in user")
	}
	if t.Template {
		parts = append(parts, "new user template")
	}
	if len(parts) == 0 {
		return "nobody (no target selected; files are only staged)"
	}
	return strings.Join(parts, " + ")
}

// SummaryLine is the summary-screen line for n user-home files.
func (t UserHomeTargets) SummaryLine(n int) string {
	files := fmt.Sprintf("%d file", n)
	if n != 1 {
		files += "s"
	}
	fut := ""
	if t.Template {
		fut = " + new user template"
	}
	switch {
	case t.Existing:
		return files + " → all existing users" + fut
	case t.Deferred():
		return files + " → logged-in user now, or the first user to log in (one-time, self-removing)" + fut
	case t.Console:
		return files + " → logged-in user" + fut + ". Install will FAIL if no user is logged in. Enable 'deliver to the first user who logs in' to defer instead."
	case t.Template:
		return files + " → new user template"
	}
	return files + " → nobody (no target selected; files are only staged)"
}

// UserHomeStage is where a package stages user-home files before the
// postinstall copies them into homes.
func UserHomeStage(identifier string) string {
	return "/Library/Application Support/snapdunk/" + identifier + "/userhome"
}

// UserItem is one entry copied by the generated postinstall.
type UserItem struct {
	Rel string // path relative to the home folder, slash-separated
	Dir bool   // create the folder only (its content is listed separately)
}

// HasUserHome reports whether the plan contains user-home items.
func (p Plan) HasUserHome() bool {
	for _, it := range p.Items {
		if it.UserHome && it.UserRel != "" && !it.PermOnly {
			return true
		}
	}
	return false
}

// RemapUserHome moves user-home items to the package staging folder (see
// UserHomeStage) and returns the list the postinstall copies. Owner/group
// edits on those items are dropped: each copy is owned by its target user.
// The home folder itself is never copied.
func RemapUserHome(p Plan, identifier string) (Plan, []UserItem) {
	base := UserHomeStage(identifier)
	out := Plan{Notes: append([]string(nil), p.Notes...)}
	var items []UserItem
	for _, it := range p.Items {
		if !it.UserHome {
			out.Items = append(out.Items, it)
			continue
		}
		if it.UserRel == "" {
			continue // the home folder itself
		}
		it.Dest = path.Join(base, it.UserRel)
		it.MetaSrcRoot, it.MetaDestRoot = it.HomePath, base
		it.Perm.Owner, it.Perm.Group = "", ""
		out.Items = append(out.Items, it)
		if !it.PermOnly {
			items = append(items, UserItem{Rel: it.UserRel, Dir: it.IsDir && !it.Recursive})
		}
	}
	return out, items
}

// shQuote single-quotes s for bash.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

const (
	userHomeBegin  = "# >>> snapdunk: user home files (generated by snapdunk; do not edit, regenerated on every export) >>>"
	userHomeEnd    = "# <<< snapdunk: user home files <<<"
	userGuardBegin = "# >>> snapdunk: user home pre-flight check (generated by snapdunk; do not edit) >>>"
	userGuardEnd   = "# <<< snapdunk: user home pre-flight check <<<"
)

// UserHomeBase is the package's folder in /Library/Application Support.
func UserHomeBase(identifier string) string {
	return "/Library/Application Support/snapdunk/" + identifier
}

// DeliverLabel is the launchd label of the deferred-delivery daemon.
func DeliverLabel(identifier string) string { return "com.snapdunk." + identifier + ".deliver" }

// DeliverScriptPath is where deliver.sh is installed.
func DeliverScriptPath(identifier string) string { return UserHomeBase(identifier) + "/deliver.sh" }

// DeliverPlistPayloadPath is where the package installs the daemon's plist.
// The postinstall copies it to /Library/LaunchDaemons only when it defers,
// so a package that delivered immediately never leaves a daemon behind.
func DeliverPlistPayloadPath(identifier string) string {
	return UserHomeBase(identifier) + "/" + DeliverLabel(identifier) + ".plist"
}

// DeliverPlistPath is the daemon's plist once deferral is set up.
func DeliverPlistPath(identifier string) string {
	return "/Library/LaunchDaemons/" + DeliverLabel(identifier) + ".plist"
}

// DeliverLogPath is the daemon's stdout/stderr log.
func DeliverLogPath(identifier string) string {
	return "/Library/Logs/snapdunk-" + identifier + "-deliver.log"
}

// consoleUserFunc prints the user logged in at the console, or fails when
// nobody is (login window, Setup Assistant, root). It never trusts $USER,
// whoami or $HOME: the scripts run as root. The scutil query is Apple's
// recommended one; matching the top-level "Name" key exactly (and taking
// the first match) keeps SessionInfo entries such as
// kCGSSessionUserNameKey, which can name a fast-user-switched user, out.
const consoleUserFunc = `	sd_console_user() {
		local u
		u=$(scutil <<< "show State:/Users/ConsoleUser" 2>/dev/null |
			awk '$1 == "Name" && $2 == ":" && ! /loginwindow/ { print $3; exit }')
		case "$u" in
			"" | root | loginwindow | _mbsetupuser) return 1 ;;
		esac
		echo "$u"
	}
`

const logFunc = `	sd_log() { logger -t snapdunk "$*" 2>/dev/null; echo "snapdunk: $*"; }
`

// copyFuncs copy ITEMS from SRC into a home, counting failures in the
// caller's "errors" variable and reporting through sd_log.
const copyFuncs = `	# sd_ensure_dirs HOME RELDIR OWNER GROUP: create missing folders of RELDIR
	# inside HOME, owned by OWNER:GROUP with the staged folder's mode.
	# Existing folders are left exactly as they are. Refuses symlinked
	# components so a user can't redirect root's writes elsewhere.
	sd_ensure_dirs() {
		local home=$1 rel=$2 owner=$3 group=$4 path=$1 sofar="" part mode parts
		[ "$rel" = "." ] && return 0
		IFS=/ read -r -a parts <<< "$rel"
		for part in "${parts[@]}"; do
			path="$path/$part"
			sofar="${sofar:+$sofar/}$part"
			if [ -L "$path" ]; then
				sd_log "refusing to write through symlink $path"
				return 1
			elif [ ! -d "$path" ]; then
				mode=$(stat -f %Lp "$SRC/$sofar" 2>/dev/null) || mode=755
				if ! { mkdir "$path" && chmod "$mode" "$path" && chown "$owner:$group" "$path"; }; then
					sd_log "failed to create $path"
					return 1
				fi
			fi
		done
	}

	# sd_copy_into HOME OWNER GROUP
	sd_copy_into() {
		local home=$1 owner=$2 group=$3 entry kind rel dst n=0 failed=0
		for entry in "${ITEMS[@]}"; do
			kind=${entry:0:1}
			rel=${entry:2}
			dst="$home/$rel"
			if ! sd_ensure_dirs "$home" "$(dirname "$rel")" "$owner" "$group"; then
				failed=$((failed + 1)); continue
			fi
			if [ "$kind" = d ]; then
				if [ -L "$dst" ]; then
					sd_log "refusing to write through symlink $dst"; failed=$((failed + 1))
				elif [ ! -d "$dst" ]; then
					sd_ensure_dirs "$home" "$rel" "$owner" "$group" || failed=$((failed + 1))
				fi
			else
				# Replace a symlink at the destination rather than following it.
				[ -L "$dst" ] && rm -f "$dst"
				if ditto "$SRC/$rel" "$dst" && chown -R -h "$owner:$group" "$dst"; then
					n=$((n + 1))
				else
					sd_log "failed to copy $rel into $home"; failed=$((failed + 1))
				fi
			fi
		done
		errors=$((errors + failed))
		if [ "$failed" -eq 0 ]; then
			sd_log "copied $n item(s) into $home ($owner)"
		else
			sd_log "copied $n item(s) into $home ($owner); $failed FAILED"
		fi
	}

	# sd_copy_for_user NAME: the user's real home comes from the directory
	# service (NFSHomeDirectory), never assumed to be /Users/NAME.
	sd_copy_for_user() {
		local user=$1 home group
		home=$(dscl . -read "/Users/$user" NFSHomeDirectory 2>/dev/null | sed -n 's/^NFSHomeDirectory: //p')
		case "$home" in
			/*) ;;
			*) sd_log "no home folder found for $user"; errors=$((errors + 1)); return ;;
		esac
		if [ -L "$home" ] || [ ! -d "$home" ]; then
			sd_log "home folder $home of $user is missing or a symlink"; errors=$((errors + 1)); return
		fi
		if ! group=$(id -gn "$user" 2>/dev/null); then
			sd_log "cannot find the primary group of $user"; errors=$((errors + 1)); return
		fi
		sd_copy_into "$home" "$user" "$group"
	}
`

func itemList(items []UserItem) string {
	var list strings.Builder
	for _, it := range items {
		kind := "f"
		if it.Dir {
			kind = "d"
		}
		fmt.Fprintf(&list, "\t\t%s\n", shQuote(kind+"|"+it.Rel))
	}
	return list.String()
}

func render(tmpl, identifier string, t UserHomeTargets, extra ...string) string {
	pairs := []string{
		"@@BASE@@", shQuote(UserHomeBase(identifier)),
		"@@SRC@@", shQuote(UserHomeStage(identifier)),
		"@@LABEL@@", shQuote(DeliverLabel(identifier)),
		"@@FEU@@", fmt.Sprint(b2i(t.Existing)),
		"@@FUT@@", fmt.Sprint(b2i(t.Template)),
		"@@CONSOLE@@", fmt.Sprint(b2i(t.Console)),
		"@@DEFER@@", fmt.Sprint(b2i(t.Deferred())),
		"@@REQUIRE_USER@@", fmt.Sprint(b2i(t.GuardNeeded())),
		"@@LOG@@\n", logFunc,
		"@@CONSOLEUSER@@\n", consoleUserFunc,
		"@@COPY@@\n", copyFuncs,
	}
	return strings.NewReplacer(append(pairs, extra...)...).Replace(tmpl)
}

// UserHomeGuard renders the preinstall block. It aborts the install
// (exit 1) before any payload is laid down when the package targets a
// non-boot volume, or when "current user" is on without deferral and
// nobody is logged in.
func UserHomeGuard(t UserHomeTargets) string {
	return render(userGuardTemplate, "", t, "@@BEGIN@@", userGuardBegin, "@@END@@", userGuardEnd)
}

const userGuardTemplate = `@@BEGIN@@
# Fails the install before anything is copied when the user home files
# could not be delivered. Logs go to /var/log/install.log and to the system
# log under the tag "snapdunk".
snapdunk_userhome_guard() {
	local PATH=/usr/bin:/bin:/usr/sbin:/sbin
	local REQUIRE_USER=@@REQUIRE_USER@@ user
@@LOG@@
@@CONSOLEUSER@@
	if [ "${3:-/}" != "/" ]; then
		sd_log "user home files can only be installed on the boot volume (target is ${3}); aborting install"
		return 1
	fi
	if [ "$REQUIRE_USER" = 1 ]; then
		if ! user=$(sd_console_user); then
			sd_log "no user is logged in, and this package installs files into the logged-in user's home; aborting install"
			return 1
		fi
		sd_log "installing user home files for $user"
	fi
	return 0
}
if ! snapdunk_userhome_guard ${1+"$@"}; then
	exit 1
fi
unset -f snapdunk_userhome_guard sd_log sd_console_user
@@END@@
`

// UserHomeScript renders the postinstall block that copies the staged
// user-home files into the target homes. It is idempotent: files are
// re-copied, folders are only created when missing, and existing folders
// (and their ownership) are never modified. Every failure (any user, any
// target) is logged and counted; the block sets sd_userhome_failed=1 and
// MergeScript makes the whole script exit non-zero. With deferral and
// nobody logged in, it installs and starts the one-shot delivery daemon.
func UserHomeScript(identifier string, t UserHomeTargets, items []UserItem) string {
	return render(userHomeTemplate, identifier, t,
		"@@BEGIN@@", userHomeBegin, "@@END@@", userHomeEnd, "@@ITEMS@@\n", itemList(items))
}

const userHomeTemplate = `@@BEGIN@@
# Copies files captured in a user's home folder (staged by this package at
# the SRC path below) into real users' homes: the user logged in at install
# time, every existing user (Composer's "Fill existing users") and/or the
# new-user template ("Fill user template"). Logs go to the installer log
# (/var/log/install.log) and to the system log under the tag "snapdunk".
# Any failure makes this script exit non-zero, so the install is reported
# as failed; files already copied stay (installs are not transactional).
snapdunk_userhome() {
	local PATH=/usr/bin:/bin:/usr/sbin:/sbin
	local BASE=@@BASE@@
	local SRC=@@SRC@@
	local FEU=@@FEU@@ FUT=@@FUT@@ CONSOLE=@@CONSOLE@@ DEFER=@@DEFER@@
	local LABEL=@@LABEL@@
	local DAEMON="/Library/LaunchDaemons/$LABEL.plist"
	# Set to 1 to delete the staged copy after copying. Kept by default: it
	# stays available for a reinstall or a manual rerun.
	local REMOVE_STAGE=0
	local ITEMS=(
@@ITEMS@@
	)
	local errors=0 deferred=0

@@LOG@@
@@CONSOLEUSER@@
@@COPY@@
	# sd_remove_daemon: stop and delete the deferred-delivery daemon (from
	# this or an earlier install of the package).
	sd_remove_daemon() {
		launchctl bootout "system/$LABEL" 2>/dev/null
		rm -f "$DAEMON" "$BASE/deliver.sh" "$BASE/$LABEL.plist"
	}

	# sd_defer: nobody is logged in; deliver.sh will copy the files for the
	# first user who logs in, then remove itself.
	sd_defer() {
		launchctl bootout "system/$LABEL" 2>/dev/null
		if [ -f "$BASE/deliver.sh" ] && [ -f "$BASE/$LABEL.plist" ] &&
			cp "$BASE/$LABEL.plist" "$DAEMON" && chown root:wheel "$DAEMON" && chmod 644 "$DAEMON" &&
			launchctl bootstrap system "$DAEMON"; then
			sd_log "no user is logged in; deferred to first login ($LABEL)"
			return 0
		fi
		sd_log "could not set up deferred delivery ($DAEMON)"
		return 1
	}

	if [ "${3:-/}" != "/" ]; then
		sd_log "user home files can only be installed on the boot volume (target is ${3})"
		return 1
	fi
	if [ ! -d "$SRC" ]; then
		sd_log "staged user files missing at $SRC"
		return 1
	fi

	local user uid home
	if [ "$FEU" = 1 ]; then
		while read -r user uid; do
			[ "$uid" -ge 501 ] 2>/dev/null || continue
			case "$user" in _* | Shared | Guest | .*) continue ;; esac
			# Skip accounts without a real home (service accounts).
			home=$(dscl . -read "/Users/$user" NFSHomeDirectory 2>/dev/null | sed -n 's/^NFSHomeDirectory: //p')
			case "$home" in "" | /var/empty | /dev/null | /Users/Shared) continue ;; esac
			sd_copy_for_user "$user"
		done < <(dscl . -list /Users UniqueID)
	elif [ "$CONSOLE" = 1 ]; then
		if user=$(sd_console_user); then
			sd_copy_for_user "$user"
			[ "$DEFER" = 1 ] && sd_remove_daemon
		elif [ "$DEFER" = 1 ]; then
			sd_defer || errors=$((errors + 1))
			deferred=1
		else
			sd_log "no user is logged in; user home files were NOT installed"
			errors=$((errors + 1))
		fi
	fi

	if [ "$FUT" = 1 ]; then
		# macOS 10.15+ keeps the template in /Library (the /System volume is
		# read-only); older systems used /System/Library/User Template.
		local tmpl="/Library/User Template/Non_localized"
		if [ ! -d "/Library/User Template" ] && [ -w "/System/Library/User Template" ]; then
			tmpl="/System/Library/User Template/Non_localized"
		fi
		if [ -d "${tmpl%/*}" ] && mkdir -p "$tmpl"; then
			sd_copy_into "$tmpl" root wheel
		else
			sd_log "no user template folder found; new users will NOT get the files"
			errors=$((errors + 1))
		fi
	fi

	if [ "$REMOVE_STAGE" = 1 ] && [ "$errors" -eq 0 ] && [ "$deferred" = 0 ]; then
		rm -rf "$SRC"
	fi
	if [ "$errors" -ne 0 ]; then
		sd_log "user home files: $errors failure(s); the install will be reported as failed"
		return 1
	fi
	return 0
}
sd_userhome_failed=0
set -u
snapdunk_userhome ${1+"$@"} || sd_userhome_failed=1
set +u
unset -f snapdunk_userhome sd_log sd_console_user sd_ensure_dirs sd_copy_into sd_copy_for_user sd_remove_daemon sd_defer
@@END@@
`

// DeliverScript renders deliver.sh, run as root by the deferred-delivery
// daemon every 15 seconds until it succeeds once.
func DeliverScript(identifier, version string, items []UserItem) string {
	return render(deliverTemplate, identifier, DefaultUserHomeTargets,
		"@@VERSION@@", shQuote(version), "@@ITEMS@@\n", itemList(items))
}

const deliverTemplate = `#!/bin/bash
# Generated by snapdunk; do not edit. Run as root by launchd every 15 s
# (label below) after the package was installed while nobody was logged
# in. Copies the staged user home files into the first user who logs in,
# writes a receipt, then removes itself: the daemon plist, this script and
# the staged files. On failure everything stays and it retries.
set -u
snapdunk_deliver() {
	local PATH=/usr/bin:/bin:/usr/sbin:/sbin
	local BASE=@@BASE@@
	local SRC=@@SRC@@
	local LABEL=@@LABEL@@ VERSION=@@VERSION@@
	local DAEMON="/Library/LaunchDaemons/$LABEL.plist"
	local ITEMS=(
@@ITEMS@@
	)
	local errors=0 msgs="" user boot

	# Messages are collected and logged once at the end (see sd_fail).
	sd_log() { msgs="${msgs}${msgs:+; }$*"; }
	sd_say() { logger -t snapdunk "$*" 2>/dev/null; echo "snapdunk: $*"; }

	# sd_fail MESSAGE: log a failure, but the same one at most every 10 min.
	sd_fail() {
		local now last=0 lastmsg=""
		now=$(date +%s)
		{ IFS= read -r last; IFS= read -r lastmsg; } 2>/dev/null < "$BASE/.lasterr"
		case "$last" in "" | *[!0-9]*) last=0 ;; esac
		if [ "$lastmsg" != "$*" ] || [ $((now - last)) -ge 600 ]; then
			sd_say "$*"
			printf '%s\n%s\n' "$now" "$*" > "$BASE/.lasterr"
		fi
	}

@@CONSOLEUSER@@
@@COPY@@
	if ! user=$(sd_console_user); then
		# Nobody logged in yet: wait quietly, and say so once per boot.
		boot=$(sysctl -n kern.boottime 2>/dev/null | sed -n 's/^{ sec = \([0-9]*\).*/\1/p')
		if [ "$(cat "$BASE/.nouser" 2>/dev/null)" != "$boot" ]; then
			sd_say "$LABEL: waiting for a user to log in"
			echo "$boot" > "$BASE/.nouser"
		fi
		return 0
	fi

	if [ -d "$SRC" ]; then
		sd_copy_for_user "$user"
	else
		sd_log "staged files missing at $SRC"
		errors=$((errors + 1))
	fi
	if [ "$errors" -eq 0 ] &&
		! printf 'user=%s\ndate=%s\nversion=%s\n' "$user" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$VERSION" > "$BASE/delivered-$VERSION"; then
		sd_log "cannot write the receipt $BASE/delivered-$VERSION"
		errors=$((errors + 1))
	fi
	if [ "$errors" -ne 0 ]; then
		sd_fail "$LABEL: delivery to $user failed, retrying: $msgs"
		return 1
	fi

	sd_say "$LABEL: delivered to $user ($msgs); removing the deferred delivery"
	rm -f "$DAEMON" "$BASE/.lasterr" "$BASE/.nouser" "$BASE/$LABEL.plist"
	rm -rf "$SRC"
	rm -f "$BASE/deliver.sh"
	# Last: this stops the job, and with it this script.
	launchctl bootout "system/$LABEL"
	return 0
}
snapdunk_deliver
`

// DeliverPlist renders the deferred-delivery LaunchDaemon plist.
func DeliverPlist(identifier string) string {
	x := func(s string) string {
		var b strings.Builder
		xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + x(DeliverLabel(identifier)) + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>/bin/bash</string>
		<string>` + x(DeliverScriptPath(identifier)) + `</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>StartInterval</key>
	<integer>15</integer>
	<key>StandardOutPath</key>
	<string>` + x(DeliverLogPath(identifier)) + `</string>
	<key>StandardErrorPath</key>
	<string>` + x(DeliverLogPath(identifier)) + `</string>
</dict>
</plist>
`
}

var shebangSh = regexp.MustCompile(`^#!\s*(/bin/(ba)?sh|/usr/bin/env\s+(ba)?sh)\b`)

// MergeScript combines a generated block with the user's own script of the
// same name (preinstall or postinstall; may be empty). The result is one
// bash script: the generated block runs first, then the user's script. A
// user script in sh/bash is inlined; one written for another interpreter
// (zsh, python…) is shipped as "<name>-user" (returned in extra) and run
// from the combined script with the same arguments.
//
// A failed generated postinstall block (sd_userhome_failed=1) fails the
// whole script: an EXIT trap turns any exit status into 1, so a user
// script ending in "exit 0" cannot hide it. The user's script still runs.
// A failed preinstall guard exits 1 before the user's script.
func MergeScript(name, generated, user string) (combined string, extra map[string]string) {
	var b strings.Builder
	b.WriteString("#!/bin/bash\n")
	b.WriteString(generated)
	if strings.Contains(generated, "sd_userhome_failed=") {
		b.WriteString(`trap '[ "${sd_userhome_failed:-0}" = 0 ] || exit 1' EXIT` + "\n")
	}
	if strings.TrimSpace(user) == "" {
		b.WriteString("exit 0\n")
		return b.String(), nil
	}
	first, rest, _ := strings.Cut(user, "\n")
	if strings.HasPrefix(first, "#!") && !shebangSh.MatchString(first) {
		fmt.Fprintf(&b, "\n# Your %s uses its own interpreter; it ships as %s-user.\n", name, name)
		fmt.Fprintf(&b, `"$(dirname "$0")/%s-user" "$@"`+"\n", name)
		b.WriteString("exit $?\n")
		return b.String(), map[string]string{name + "-user": user}
	}
	body := user
	if strings.HasPrefix(first, "#!") {
		body = rest
	}
	fmt.Fprintf(&b, "\n# >>> your %s (snapdunk project scripts/%s) >>>\n", name, name)
	b.WriteString(body)
	if !strings.HasSuffix(body, "\n") {
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "# <<< your %s <<<\n", name)
	return b.String(), nil
}

// MergePostinstall is MergeScript for the postinstall.
func MergePostinstall(generated, user string) (string, map[string]string) {
	return MergeScript("postinstall", generated, user)
}
