# [B1-T03] User home files install to real users' homes + fix "p" on included folders

## Summary

### Part A: `p` on included folders

**Cause.** `p` (permissions) refused every tree node without its own snapshot entry. That includes the parent folders that give a new file its context, e.g. `/Users/me` or `/Library/Application Support` above a newly installed file. Those folders existed before the install, so they have no "after" entry, and `enterPerms` rejected them (`!n.HasEntry`). A second problem was hidden behind the first: `PlanFromTree` only emitted selected nodes, so even if the dialog had opened, an edit on such a folder would have been dropped at export.

**Fix.**
- `tree.Node.EditReason()` returns "" when a node is editable, or a sentence saying why it isn't (virtual group, deleted item, nothing inside is included). The TUI shows that sentence.
- The permissions dialog reads defaults from the live file when the node has no snapshot entry.
- `PlanFromTree` emits a `PermOnly` item for an included context folder that carries a permission edit; staging applies it to the staged copy of that folder.

### Part B: user home files

Anything under `/Users/<name>/` (not `/Users/Shared`) is grouped under a virtual **👤 User home (~)** node at the top of the tree. This covers the live system and, with `--root`, `<root>/Users/<name>/`.

**Settings → User home files** (shown only when such items exist):

| Option | Default | Notes |
|---|---|---|
| Current logged-in user only | **on** | Install FAILS (preinstall) if nobody is logged in, unless deferral is on |
| └ If no one is logged in, deliver to the first user who logs in | off | only with Current user; cleared and disabled when Existing users is ticked |
| Existing users (FEU) | off | mutually exclusive with Current user |
| New users (FUT) | off | combines with any of the above |

- Saved in `project.yaml` as `package.user_home: {currentUser, existingUsers, newUsers, deferToFirstLogin}`. Keys missing from older projects get the defaults (current user on).
- Headless: `snapdunk export --user-home current[,defer][,new] | existing[,new] | new | none` (default `current`).

**.pkg layout**
- User home files are staged at `/Library/Application Support/snapdunk/<id>/userhome/<path in home>`, root-owned when exporting under sudo.
- With deferral, the payload also has `deliver.sh` (0755) and `com.snapdunk.<id>.deliver.plist` (0644) in `/Library/Application Support/snapdunk/<id>/`.
- Owner/group edits on user home items are dropped (the perms dialog says so); mode edits apply.

**Generated preinstall**
- Runs **iff Current user is on and deferral is off**. FUT doesn't change that.
- If nobody is logged in (empty / `root` / `loginwindow` / `_mbsetupuser`), it logs via `logger -t snapdunk` and exits 1 before any payload is laid down.
- It always aborts on a non-boot target volume.

**Generated postinstall**
- **Console user**: `scutil <<< "show State:/Users/ConsoleUser"`, with awk matching the top-level `$1 == "Name"` and taking the first match. This is an approved deviation: `/Name :/` also matches `kCGSSessionUserNameKey` inside SessionInfo.
- **Homes** come from `dscl . -read /Users/<u> NFSHomeDirectory`; the group from `id -gn`. Never `$USER`, `whoami`, `$HOME` or `/dev/console`.
- **Copying**: `ditto`, then `chown -R -h user:group`. Missing intermediate folders are created with the staged mode and owned by the user; existing folders are untouched. The script refuses to write through symlinks.
- **FEU**: UID ≥ 501, skipping `_*`, Shared and Guest, and accounts with no real home.
- **FUT**: `/Library/User Template/Non_localized` (root:wheel). Falls back to `/System/...` only if writable.
- **Deferral, user logged in**: delivers now, then removes `deliver.sh` and the plist (and boots out a daemon left by an earlier install). No daemon is left behind.
- **Deferral, nobody logged in**: copies the plist to `/Library/LaunchDaemons/com.snapdunk.<id>.deliver.plist` (root:wheel 644), runs `launchctl bootstrap system`, logs "deferred to first login" and exits 0. The staged copy is kept.
- **Failure semantics**:
  - `set -u`; every failed `mkdir`/`ditto`/`chown`, for any user and for FUT, is counted. So are "nobody logged in", "template folder missing" and "deferral could not be set up".
  - The script carries on to the other users and exits 1 at the end.
  - An `EXIT` trap fails the merged script even if the user's own postinstall ends with `exit 0` (approved). The user's script still runs.
- **Merging**: the generated block runs first, between `# >>> snapdunk … >>>` / `# <<< … <<<` markers. Your own pre/postinstall follows, between `# >>> your postinstall` markers. Non-sh/bash scripts ship as `<name>-user` and are exec'd with the same arguments.
- **Logging**: `logger -t snapdunk` and stdout (`/var/log/install.log`).

**Why the daemon plist is staged, not installed straight to /Library/LaunchDaemons.** Your spec left this to me; the end state is the same either way. A plist in the payload's `/Library/LaunchDaemons` would load at the next boot even when the postinstall delivered immediately but failed afterwards. Staging it next to `deliver.sh` means it only lands in `/Library/LaunchDaemons` when the postinstall actually defers.

**deliver.sh** runs as root, at load and every 15 s.
- **No console user**: exits 0 quietly and logs "waiting for a user to log in" once per boot (`kern.boottime` stored in `.nouser`).
- **Success**:
  1. Copies into the user's home from `dscl` and chowns to user:primary group, without touching parent folders.
  2. Writes the receipt `/Library/Application Support/snapdunk/<id>/delivered-<version>` (`user=`, `date=`, `version=`).
  3. Deletes the LaunchDaemons plist, the staged plist, `.lasterr`/`.nouser`, `userhome/` and `deliver.sh`.
  4. Runs `launchctl bootout system/com.snapdunk.<id>.deliver` as the **last** step.
- **Failure**: keeps everything, writes no receipt, and exits 1, so launchd retries in 15 s. The same error is logged at most every 10 min (`.lasterr`).
- Its output also goes to `/Library/Logs/snapdunk-<id>-deliver.log` (`StandardOutPath`/`StandardErrorPath` in the plist).

**.dmg** keeps the `/Users/<name>/` paths. The summary says: "In Jamf, tick 'Fill existing users' / 'Fill user templates' on this package."

**Summary screen** ("User home files" block, replacing the old `/Users` warning). These lines are verbatim from the spec:
- Current only: "N files → logged-in user. Install will FAIL if no user is logged in. Enable 'deliver to the first user who logs in' to defer instead."
- Current + defer: "N files → logged-in user now, or the first user to log in (one-time, self-removing)"
- FEU: "N files → all existing users"
- " + new user template" is added when FUT is on.
- Always: "pkg installs aren't transactional: a script failure is reported, but files already installed stay."

**README**: the "Files in user home folders" section covers each option, the failure rules, the deferral daemon (label, receipt, logs), and "Shared Macs: use Existing users + New users".

### Removing a saved project (separate commit)

This didn't exist before.
- **TUI**: in **Open saved project**, `d` (or Delete/Backspace) opens a confirmation showing the name, last modified date, size and path, with **Cancel** selected by default.
  - Delete moves the project folder to the invoking user's Trash (`~/.Trash`; the `SUDO_USER`'s home under sudo, chowned back to them) as `snapdunk project <name>`. A timestamp is added if that name already exists.
  - If the move fails, it asks "Permanently delete? y/N".
  - It then shows "Moved 'x' to Trash", refreshes the list, and the key help shows `d delete`.
  - The loaded project is refused.
- **Headless**: `snapdunk project list` (name, modified, size, stage) and `snapdunk project rm <name> [--yes]`.
  - Without `--yes` it prompts; a non-TTY without `--yes` errors out.
  - With the same Trash fallback, permanent delete is only offered on a TTY.
- **Safety**: the name must be a single path element that resolves to a direct child of the projects directory. Anything with `/`, `\` or `..` is rejected, as are symlinks and folders without `project.yaml`.

## Tests

```sh
make test                                       # go vet + go test ./... (Linux or macOS)
go test ./internal/build -run Golden -update    # regenerate goldens after an intended script change
# Optional: the generated-script tests under bash 3.2 (what macOS ships), via Docker:
printf 'FROM bash:3.2\nRUN ln -s /usr/local/bin/bash /usr/bin/bash\nENTRYPOINT ["/usr/local/bin/bash"]\n' | docker build -q -t bash:3.2bin -
printf '#!/bin/sh\nexec docker run --rm -i --user %s -v /tmp:/tmp -e SD_CONSOLE -e SD_USERS -e SD_HOMES -e SD_LOG -e SD_LOADED bash:3.2bin "$@"\n' "$(id -u):$(id -g)" > /tmp/bash32 && chmod +x /tmp/bash32
SNAPDUNK_TEST_BASH=/tmp/bash32 go test ./internal/build -count=1 -run 'Preinstall|Postinstall|Deliver' -v
# macOS:
make smoke
make trial-headless
```

`make trial-headless` now asserts:
- current-only: `userhome/Desktop/note.txt` is in the payload, there's no `Users/trialuser`, no `deliver.sh`, and Scripts has a preinstall and a postinstall
- current+defer: `deliver.sh` and the plist are in the payload, and nothing is in `LaunchDaemons/`

| Area | Tests |
|---|---|
| Goldens (`bash -n` + shellcheck-clean) | postinstall FEU+FUT, current-only, current+defer+FUT; preinstall current-only and current+defer; `deliver.sh`; the plist (`plutil -lint` when `plutil` exists, so on macOS CI) |
| Preinstall (stubbed) | nobody/`loginwindow`/`root`/`_mbsetupuser` → exit 1 before your preinstall; current+FUT still guarded; logged-in passes; non-boot volume aborts; defer and FEU → exit 0 with nobody |
| Postinstall (stubbed) | console user delivery and chown; SessionInfo user ignored; no user → exit 1 even if your script exits 0; FEU: one user's failure still fills the users before and after, then exits 1; FUT missing → exit 1; defer + logged in → files delivered, no daemon or plist or `deliver.sh` left; defer + nobody → plist in LaunchDaemons (644, root:wheel chown), bootstrap called, stage kept; broken deferral → exit 1 |
| `deliver.sh` (stubbed) | no user → exit 0, files kept, "waiting" logged once; success → receipt written, plist/script/userhome removed, **bootout is the last call**; failure → non-zero, files kept, no receipt, same error not re-logged within 10 min but logged again after |
| Export | pkg vs dmg stages; defer payload modes (0755/0644); current-only has no daemon files; nothing staged into `/Library/LaunchDaemons` |
| Settings / save | defaults; exclusivity incl. defer; summary lines per mode; YAML keys; round-trip with defer; **old project** (no `user_home`, or partial keys) loads with current user on |
| TUI | toggles (current↔existing, defer only with current); hidden fields skipped; delete dialog (Cancel default, Delete → Trash, open project refused) |
| Project removal | move to an injectable Trash dir; second removal doesn't overwrite; traversal and symlink and non-project rejection; open project refused; failed move leaves the project intact; CLI: non-TTY without `--yes` errors, prompt y/N, `--yes`, `list` |

### Verified (Linux sandbox)

- `go vet` and `go test ./...` pass (7 packages).
- shellcheck (`-S warning`) is clean on all 6 script goldens; the plist parses with Python's `plistlib`.
- All generated-script tests pass under bash 5 **and GNU bash 3.2.57** (Docker `bash:3.2`).
- TUI checked in tmux:
  - the `~` group row and the settings section, including the Defer row and toggling
  - the summary block
  - the delete dialog: Cancel by default, Delete moves to Trash, and the list refreshes
- `snapdunk project list` checked by hand.

### Unverified (needs a Mac)

- `make smoke` and `make trial-headless` (including the `pkgutil --expand` Scripts check, which handles both a folder and a gzipped cpio archive).
- `plutil -lint` (runs in `go test` on macOS).
- Real `scutil`/`dscl`/`ditto`/`chown`/`launchctl bootstrap|bootout` behaviour, and a daemon booting itself out as its last step.
- `/Library/User Template/Non_localized` on current macOS.
- Whether Jamf/Intune show the preinstall exit 1 as a failed install.
- The `log show --predicate 'process == "logger"'` line in the README. `/var/log/install.log` and `/Library/Logs/snapdunk-<id>-deliver.log` are the reliable places.

## Manual test on a Mac (second user)

```sh
make build
sudo sysadminctl -addUser sdtest -fullName "SD Test" -password 'sdtest-Pass1'

# A) Existing + New users
sudo ./bin/snapdunk            # New snapshot → … → Ready
echo hello > ~/Desktop/snapdunk-note.txt
#   Enter → note is under "👤 User home (~)" → n → untick Current user, tick Existing users + New users → export
sudo installer -pkg ~/Desktop/<Name>-1.0.pkg -target /
ls -l ~/Desktop/snapdunk-note.txt /Users/sdtest/Desktop/snapdunk-note.txt   # owned by you / sdtest:staff
ls -l "/Library/User Template/Non_localized/Desktop/"                        # root:wheel
sudo sysadminctl -addUser sdnew -fullName "SD New" -password 'sdnew-Pass1'   # log in as sdnew once, then:
ls -l /Users/sdnew/Desktop/snapdunk-note.txt

# B) Current user only (default), defer OFF
#   Export again with only "Current logged-in user only".
#   Logged in: installs into your home only.
#   At the login window (nobody logged in; install via MDM or `ssh … sudo installer …`): the install must FAIL,
#   with "no user is logged in … aborting install" in /var/log/install.log, and nothing laid down.

# C) Current user + defer ON
#   Export with "└ Defer" ticked; install at the login window (as in B):
sudo launchctl print system/com.snapdunk.<id>.deliver | head      # loaded
ls "/Library/Application Support/snapdunk/<id>/"                  # deliver.sh, userhome/, plist
#   Log in as sdtest → within ~15 s:
ls -l /Users/sdtest/Desktop/snapdunk-note.txt                     # sdtest:staff
cat "/Library/Application Support/snapdunk/<id>/delivered-1.0"   # user=sdtest, date=…
ls /Library/LaunchDaemons/com.snapdunk.<id>.deliver.plist         # gone
sudo launchctl print system/com.snapdunk.<id>.deliver             # "Could not find service"
cat /Library/Logs/snapdunk-<id>-deliver.log
#   Installing the defer package while logged in: delivered right away, and no daemon/plist/deliver.sh remains.

# D) Delete a project: snapdunk → Open saved project → d → Delete → it's in ~/.Trash.

# Clean up
sudo sysadminctl -deleteUser sdtest; sudo sysadminctl -deleteUser sdnew
sudo rm -rf "/Library/Application Support/snapdunk" "/Library/User Template/Non_localized/Desktop/snapdunk-note.txt"
```

🤖 Generated with [Claude Code](https://claude.com/claude-code)
