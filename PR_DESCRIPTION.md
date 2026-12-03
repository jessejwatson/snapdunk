# [B1-T03] User home files install to real users' homes + fix "p" on included folders

## Summary

### Part A: `p` on included folders

**Cause.** `p` (permissions) refused every tree node without its own snapshot entry. That includes the parent folders that give a new file its context, e.g. `/Users/me` or `/Library/Application Support` above a newly installed file. Those folders existed before the install, so they have no "after" entry, and `enterPerms` rejected them (`!n.HasEntry`). A second problem was hidden behind the first: `PlanFromTree` only emitted selected nodes, so even if the dialog had opened, an edit on such a folder would have been dropped at export.

**Fix.**
- `tree.Node.EditReason()` returns "" when a node is editable, or a sentence saying why it isn't (virtual group, deleted item, nothing inside is included). The TUI shows that sentence.
- The permissions dialog reads defaults from the live file (`StatEntry`) when the node has no snapshot entry.
- `PlanFromTree` emits a `PermOnly` item for an included context folder that carries a permission edit. Staging applies it to the staged copy of that folder without copying the folder's contents.
- Tests: `TestEditReason`, `TestPermOnContextFolder`.

### Part B: user home files

Anything under `/Users/<name>/` (not `/Users/Shared`) is grouped under a virtual **👤 User home (~)** node at the top of the tree. This covers the live system and, with `--root`, `<root>/Users/<name>/`.

**Settings → User home files.** This section only appears when such items exist.

| Option | Default |
|---|---|
| Current logged-in user only | **on** |
| Existing users (FEU) | off |
| New users (FUT) | off |

- *Current logged-in user only* and *Existing users* are mutually exclusive: ticking one unticks the other, and `Validate` rejects both.
- *New users* combines with either.
- The choice is saved in `project.yaml` (`package.user_home`).
- Headless: `snapdunk export --user-home current,existing,new,none` (default `current`).

**.pkg layout**
- User home files are staged at `/Library/Application Support/snapdunk/<identifier>/userhome/<path in home>`. The staged copy is kept by default; `REMOVE_STAGE=1` in the script removes it.
- Owner/group edits on these items are dropped, and the perms dialog says so. Mode edits apply.

**Generated preinstall** (only when there are user home files)
- Aborts with exit 1 before any payload is laid down when:
  - *Current user* is on and nobody is logged in, or
  - the target isn't the boot volume.
- Logs via `logger -t snapdunk`.

**Generated postinstall**
- **Console user**: `scutil <<< "show State:/Users/ConsoleUser"`. Empty, `root`, `loginwindow` or `_mbsetupuser` means nobody is logged in.
  - Never uses `$USER`, `whoami`, `$HOME` or `/dev/console`.
  - One deliberate deviation from the one-liner in the spec: awk matches the **top-level** `Name` key exactly (`$1 == "Name"`) and takes the first match. The literal `/Name :/` also matches `kCGSSessionUserNameKey : <user>` inside `SessionInfo`. With fast user switching, that can name a *different*, background user while the login window is showing. A test covers this.
- **Homes** come from `dscl . -read /Users/<u> NFSHomeDirectory`; the primary group from `id -gn`.
- **Copying**: `ditto` into each home, then `chown -R -h user:group`.
  - Missing intermediate folders are created with the staged folder's mode and owned by the user.
  - Existing folders are never touched.
  - The script refuses to write through symlinks.
- **FEU**: users with UID ≥ 501, skipping `_*`, `Shared`, `Guest`, and accounts whose home is empty, `/var/empty`, `/dev/null` or `/Users/Shared`.
- **FUT**: `/Library/User Template/Non_localized`, owned `root:wheel`. Falls back to `/System/Library/User Template` only if that's writable (pre-10.15).
- **Failure semantics**:
  - The script runs under `set -u` and counts every failed `mkdir`/`ditto`/`chown`, for any user and for FUT. "Nobody logged in" and "template folder missing" also count.
  - It doesn't stop at the first failed user.
  - It exits 1 at the end on any failure. An `EXIT` trap enforces this, so a user postinstall ending in `exit 0` can't hide the failure.
- **Logging**: `logger -t snapdunk` and stdout (`/var/log/install.log`).
- **Idempotent**: files are re-copied; folders are only created when missing.
- **Merging with your scripts**: the generated block runs first, between `# >>> snapdunk: … >>>` / `# <<< … <<<` markers. Your own pre/postinstall follows between `# >>> your postinstall …` markers. Non-sh/bash scripts ship as `<name>-user` and are exec'd with the same arguments.

**.dmg** keeps the `/Users/<name>/` paths. The summary says: "In Jamf, tick 'Fill existing users' / 'Fill user templates' on this package."

**Summary screen.** The old `/Users` warning is replaced by a "User home files" block:
- where the files go
- in current-user mode, "Only installs if a user is logged in at install time." followed by "Tick 'New users' too to cover accounts created later." (the second sentence is shown only while *New users* is off)
- "Package installs are not transactional: if user home delivery fails, the install is reported as failed to your MDM, but files already laid down by the package stay."
- the DMG/Jamf note

**README**: new section "Files in user home folders".

### Not in this PR yet

The spec #3 option "If no one is logged in, deliver to the first user who logs in" (a one-shot, self-removing LaunchDaemon) is waiting for the rest of the spec; the message was cut off.

## Tests

```sh
make test                                   # go vet + go test ./... (Linux or macOS)
go test ./internal/build -run Golden -update   # regenerate goldens after an intended script change
# optional: run the generated-script tests under bash 3.2 (what macOS ships), via Docker:
printf 'FROM bash:3.2\nRUN ln -s /usr/local/bin/bash /usr/bin/bash\nENTRYPOINT ["/usr/local/bin/bash"]\n' | docker build -q -t bash:3.2bin -
printf '#!/bin/sh\nexec docker run --rm -i --user %s -v /tmp:/tmp -e SD_CONSOLE -e SD_USERS -e SD_HOMES -e SD_LOG bash:3.2bin "$@"\n' "$(id -u):$(id -g)" > /tmp/bash32 && chmod +x /tmp/bash32
SNAPDUNK_TEST_BASH=/tmp/bash32 go test ./internal/build -count=1 -run 'Preinstall|Postinstall' -v
# macOS:
make smoke
make trial-headless      # now also asserts userhome/Desktop/note.txt in the payload, no Users/trialuser, and pre/postinstall in Scripts
```

New and changed tests:

| Test | What it covers |
|---|---|
| `tree`: `TestUserHomeGrouping`, `TestUserHomeTrialBaseOnlyWhenGiven`, `TestRefreshHomesAfterManualAdd`, `TestEditReason`; `build`: `TestPermOnContextFolder` | grouping for the live and `--root` bases; why a node can't be edited; perms on a context folder reach the stage |
| `build`: `TestRemapUserHome` | path remapping, owner dropped / mode kept, `/Users/Shared` untouched |
| `TestUserHomeScriptGolden`, `TestConsoleUserScriptGolden` | goldens for FEU+FUT postinstall, current-user postinstall, current-user preinstall; `bash -n`; checks no `$USER`/`whoami`/`$HOME`/`/dev/console` |
| `TestPreinstallGuard` | nobody / `loginwindow` / `root` / `_mbsetupuser` → exit 1 before your preinstall runs; logged-in user passes; non-boot volume aborts; FEU needs no console user |
| `TestPostinstallConsoleUser` | file delivered into the home from `dscl`; created folder and file chowned `alice:staff`; home not re-owned; the `SessionInfo` user name is ignored |
| `TestPostinstallNoUserFails` | no user → exit 1 even though your postinstall runs and ends with `exit 0` |
| `TestPostinstallFEUPartialFailure` | one user's symlinked Desktop is refused, the other user is still filled, and the script exits 1; system accounts are skipped |
| `TestPostinstallTemplateMissingFails` | FUT with no template folder → exit 1 (Linux only) |
| `TestMergePostinstall`, `TestExportUserHome` | merge order and markers, pkg vs dmg stages, staged `~/Library` mode, preinstall present |
| `TestUserHomeTargetsExclusive`, `tui`: `TestToggleHomeExclusive`, `TestSettingsSkipsHiddenHomeFields` | defaults; FEU vs current-user exclusivity; hidden fields skipped in navigation |
| `project`: `TestRoundTrip` | `user_home` saved and loaded |
| `cmd`: `TestParseUserHome` | `--user-home` parsing |

The bash tests stub `scutil`, `dscl`, `id`, `ditto`, `chown`, `stat` and `logger` on the script's PATH and redirect the staging folder to a temp dir.

### Verified (Linux sandbox)

- `go vet` and `go test ./...` pass.
- `shellcheck -S warning` is clean on all three goldens.
- All script tests pass under bash 5 **and GNU bash 3.2.57** (Docker `bash:3.2`).
- TUI checked in tmux:
  - the `~` group row
  - `p` on a context folder
  - the settings section, shown only with user home items, with exclusivity when toggling
  - the summary block
- Headless `export` on a `--root` trial prints the user-home info lines and rejects `--user-home current,existing`. It stops at "requires macOS" as expected.

### Unverified (needs a Mac)

- `make trial-headless`: the new payload and `pkgutil --expand` Scripts checks. The Scripts check handles both a folder and a gzipped cpio archive.
- Real `scutil` / `dscl` / `ditto` / `chown` behaviour, and `/Library/User Template/Non_localized` on current macOS (the path is from Apple's layout since 10.15; not checked on macOS 15/26).
- Whether Jamf/Intune show the preinstall exit 1 as a failed install with the logged reason.

## Manual test on a Mac (second user)

```sh
make build
# 1) Create a second user (System Settings → Users & Groups, or):
sudo sysadminctl -addUser sdtest -fullName "SD Test" -password 'sdtest-Pass1'
# 2) Capture a home file in the TUI:
sudo ./bin/snapdunk                         # New snapshot → … → Ready
mkdir -p ~/Desktop && echo hello > ~/Desktop/snapdunk-note.txt
#    Enter → the note is under "👤 User home (~)" → n → User home files:
#    tick "Existing users" + "New users" → Enter → Enter (export to ~/Desktop)
# 3) Install and check both homes:
sudo installer -pkg ~/Desktop/<Name>-1.0.pkg -target /
ls -l ~/Desktop/snapdunk-note.txt /Users/sdtest/Desktop/snapdunk-note.txt   # owned by you / by sdtest:staff
ls -l "/Library/User Template/Non_localized/Desktop/"                       # template copy, root:wheel
grep snapdunk /var/log/install.log | tail
# 4) FUT: create a new user and check it got the file:
sudo sysadminctl -addUser sdnew -fullName "SD New" -password 'sdnew-Pass1'
#    log in as sdnew once (creates the home from the template), then:
ls -l /Users/sdnew/Desktop/snapdunk-note.txt
# 5) Current-user mode: re-export with only "Current logged-in user only" ticked, then
sudo installer -pkg ~/Desktop/<Name>-1.0.pkg -target /    # logged in → only your home gets it
#    At the login window (or over SSH with nobody logged in), the same install must FAIL in the preinstall:
#    "no user is logged in … aborting install" in /var/log/install.log, and nothing is installed.
# Clean up
sudo sysadminctl -deleteUser sdtest; sudo sysadminctl -deleteUser sdnew
```

🤖 Generated with [Claude Code](https://claude.com/claude-code)
