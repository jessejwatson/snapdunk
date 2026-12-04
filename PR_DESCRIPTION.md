# [B1-T04] Scan the whole user home (Desktop etc.) + detect macOS privacy (TCC) blocks

## Summary

User report (v0.1.1): a file added to `~/Desktop` between snapshots was not picked up, although other changed files were.

### Cause

**(a) The scan roots: this is what the user hit.** The default roots were `/Applications`, `/Library`, `/usr/local`, `/opt`, `/private/etc` and `~/Library` (`internal/config/config.go`). Nothing outside `~/Library` in the home was ever walked, so `~/Desktop`, `~/Documents` and dotfiles were never scanned. Also, v0.1.x **writes the full default config to `~/.config/snapdunk/config.yaml` on first run**. So existing users have `~/Library` written out explicitly, and changing `Default()` alone would not have fixed it for them (see "Upgrading" below).

**(b) The silent privacy errors: a latent bug that (a) hid.** The walker did not crash on EPERM. It put the error text into `Snapshot.Errors`, capped at 200. Even so, the only thing the user saw was a single count on the Ready screen: "N paths could not be read (run with sudo to include them)". It had no folder names, showed nothing after the second snapshot, and gave the wrong advice for TCC, because sudo does not help there. Once (a) is fixed, `~/Desktop`, `~/Documents` and `~/Downloads` become TCC-protected scan targets, and without Full Disk Access their files would quietly vanish from the diff. This PR fixes both.

### 1. Default roots and home exclusions

- **Roots:** `~/Library` is replaced by `~`, the invoking user's whole home. Under sudo, `~` is `SUDO_USER`'s home from the user database (`os/user`), never `$HOME`. This logic was already in place and is unchanged.
- **New home exclusions** (`config.HomeExclude`, part of the default `exclude` list in the editable config):
  - `~/Library/Caches`, `~/Library/Logs`, `~/.Trash`
  - `~/Library/Containers/*/Data/Library/Caches`, `~/Library/Application Support/*/Cache*`
  - `~/Library/CloudStorage`, `~/Library/Mobile Documents`
  - `~/Library/Metadata`, `~/Library/Biome`, `~/Library/Saved Application State`, `~/Library/HTTPStorages`, `~/Library/WebKit`
  - `~/.cache`, `~/**/node_modules`, `~/.npm`, `~/.Spotlight-V100`, `~/**/.DS_Store`
- **Scoped to the home.** The patterns are `~/`-anchored on purpose. A bare `node_modules` would also drop `/usr/local/lib/node_modules`, which is where `npm -g` installs go. A test covers this.
- **New `**` pattern component** in the matcher: it matches any number of folders.
- **Exclusions never hide a scan root** (`Matcher.MatchUnder`, used by the walker). This bug was found by `make test` on macOS: `t.TempDir()` is under `/private/var/folders`, a default exclusion. Every path under a `--root` there matched the anchored pattern on its full path, so the scan held only the root (1 item), with no Desktop file and no denied paths.
  - Now a pattern only counts if the folder it matches is below the root; an explicit root wins over exclusions of itself or its ancestors.
  - Deeper matches still apply, e.g. `Caches` inside the root.
  - A trailing `**` matches nothing extra (`a/**` ≡ `a`).
  - This affects every scan: TUI, `snapshot` and `export`.
- **`--root` runs:** `~/` patterns also apply to `<root>/Users/*` (`config.ExpandPatterns` + `config.TrialHomes`). The trial folder's fake home is filtered like a real one, in the TUI, `snapshot` and `export`.
- **Config versioning and the 0.1.x upgrade** (rules from Michael):
  - New `config_version: 2`. A v2 file lists only what the user set: omitted `roots`/`exclude`/`noise` mean "use the built-in defaults", so future default changes reach users. Explicit lists are respected. The first-run file now holds only comments (syntax + the defaults, commented out) and `config_version: 2`.
  - A v1 file (no `config_version`, from 0.1.x) is upgraded **once**, list by list. The comparison ignores order and duplicates, and treats `~`, the expanded home, `$HOME` and `SUDO_USER`'s home as equal.
    - A `roots` or `exclude` list that still exactly matches the old default is dropped, so the new built-in default applies. The same goes for an untouched `noise` list.
    - An edited list is kept verbatim. One exception: if `roots` is upgraded (whole-home scanning starts) and `exclude` was edited, the user's entries stay as they are and the `~/` home exclusions are appended, deduplicated. The notice adds "added N home exclusions to your exclude list". If `roots` was edited, `exclude` isn't changed.
    - The original file is saved as `config.yaml.bak`, then the file is rewritten as v2.
    - A one-line notice naming the backup appears once: a TUI flash, or stderr for headless commands.
  - A v1 file with both `roots` and `exclude` edited is left byte-for-byte alone, with no `.bak`.
  - The upgrade is idempotent: the next load sees v2 and does nothing.
- **Bare `~` in `roots`:** YAML parses an unquoted `~` as null, and yaml.v3 silently drops it from a `[]string`. In `roots`, snapdunk now reads it as the home.

### 2. Permission errors are never silent

- **What the walker records:** every EPERM/EACCES path goes into a new `Snapshot.Denied []Denial{Path, TCC}` field, with no cap. `TCC` is true for EPERM ("Operation not permitted"), the macOS privacy block. EACCES means plain permissions. Other errors still go to `Errors`.
- **Grouping** (`internal/privacy`, `privacy.GroupDenied`): denied paths are grouped by top-level folder of the scan root, or of the user home for `<root>/Users/<name>/…`. Groups use two levels under `Library` (e.g. `~/Library/Mail`), and the home is shown as `~`.
- **Warning screen** after each snapshot, when anything was denied:
  - Example text: "macOS blocked access to 3 folders (~/Desktop, ~/Documents, ~/Downloads). Files there won't be detected. Grant Full Disk Access to Terminal in System Settings → Privacy & Security → Full Disk Access, then restart it."
  - Plain permission errors get their own paragraph, which advises sudo only when not root.
  - Keys:
    - **Enter/c:** continue anyway.
    - **o:** opens `x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles`. It is only offered for privacy blocks; under sudo it runs `open` as `SUDO_USER`.
    - **q:** quit.
- **Terminal app name:**
  - From `TERM_PROGRAM`: Apple_Terminal → Terminal, iTerm.app → iTerm, WezTerm, ghostty → Ghostty, vscode → Visual Studio Code. Other values are shown as-is.
  - `sudo` usually strips `TERM_PROGRAM`, and inside tmux it says "tmux". In those cases snapdunk walks the parent processes (`ps -o ppid=,comm=`) to find the first `….app/Contents/MacOS/…`.
  - Fallback: "your terminal app".

### 3. Preflight before the first snapshot (macOS)

Before the baseline, snapdunk tries to list:

- `~/Desktop`
- `~/Library/Safari`. If Safari was never run, and only as root, it uses `/Library/Application Support/com.apple.TCC` instead.

If either is denied, the same warning appears **before** scanning. Esc goes back, and the check runs again on the next Enter in case access was granted meanwhile. The preflight is skipped with `--root` and on other OSes; it is wired through `tui.Options.Preflight` so it can be tested.

### 4. Ready screen

The Ready screen:

- lists the scanned roots, with `~` marked "your home folder"
- has a one-line hint: "Need another location? Edit ~/.config/snapdunk/config.yaml"
- with `--root`, says the config roots aren't used
- names the denied folders in one line

### 5. Headless

- `snapdunk snapshot` prints the grouped summary, the warning text and the settings URL to stderr, then exits 0.
- `--strict` makes it exit **2**. Implemented with an `exitCode` error that `exitErr` honours.
- `snapdunk export` prints the summary too, without `--strict`.

### 6. Tests

| Test | Covers |
|---|---|
| `config.TestDefaultRootsIncludeHome` | `~` is a default root and resolves to the invoking user's home |
| `config.TestHomeExclusions` | Every noisy path in the spec is excluded. Desktop/Documents/Downloads, prefs, Application Support data, dotfiles, `/usr/local/lib/node_modules` and system `Cache` folders are kept |
| `config.TestTrialHomes` | `~/` exclusions apply under `<root>/Users/*` |
| `config.TestUntouchedV1Upgraded` | An untouched v1 file (reordered, home written out) gets upgraded: `.bak` equals the original, the notice names it, the file holds only `config_version: 2`. A second load is a no-op: no notice, no new `.bak`, file unchanged |
| `config.TestEditedV1Untouched` / `TestV1UpgradedListByList` | Edited v1 (roots + exclude): the file isn't rewritten and there's no `.bak`. Roots untouched + exclude edited: roots upgraded, user entries kept in order, home exclusions appended once (deduplicated, incl. a home path written out), N in the notice, idempotent. Roots edited + exclude untouched: exclude upgraded, roots kept |
| `config.TestV2WithoutListsUsesDefaults` / `TestV2ExplicitListsRespected` / `TestFirstRunWritesV2WithoutLists` | v2 semantics, first-run file |
| `config.TestSudoUserHomeCountsAsTilde` / `TestLoadBareTildeRoot` | home spellings compare equal; `- ~` in roots |
| `snapshot.TestMatcherDoubleStar` | `**` |
| `snapshot.TestMatchUnderRootInsideExclusion` / `TestScanRootUnderExcludedPrefix` | A root under an excluded prefix (anchored or bare name) is still scanned; `Caches`/`node_modules` below it are still excluded. Fails on Linux without the fix (1 entry, like the Mac run) |
| `snapshot.TestScanRecordsDenied` | chmod 000 folders end up in `Denied` (EACCES, not TCC), not in `Errors`, and survive save/load. Skipped as root |
| `privacy.TestGroupDenied` / `…TrialHome` / `TestWarningText` / `TestTerminalApp` / `TestPreflight` / `TestProbes` | grouping, exact warning text, terminal names incl. the sudo/tmux fallback, preflight with chmod 000 |
| `tui.TestPreflightWarnsBeforeFirstSnapshot` / `…SkippedWithRootOverride` / `TestWarningAfterEachSnapshot` / `TestNoWarningWhenNothingDenied` | Screen flow: preflight → `o` → esc → continue → scanning. Warning after the baseline → Ready (roots + hint), and after the second snapshot → tree |
| `main.TestSnapshotStrict` / `TestWarnDenied` | Also excludes the temp dir's parent, so Linux reproduces the macOS `/private/var/folders` case. Exit 0 vs. 2. The Desktop file is recorded; `Library/Caches` under `--root` is never scanned. Stderr text |
| `make trial-headless` | Adds home noise (`Library/Caches`, `node_modules`) under `Users/trialuser` and asserts it's not in the payload; the Desktop note still is. A chmod 000 folder gives exit 0 + stderr warning, and exit 2 with `--strict` (skipped as root) |

## Verified (Linux sandbox)

- `go build ./...`, `go vet ./...`, `go test ./...`: all pass.
- `GOOS=darwin go vet ./...` and a darwin/amd64 build: pass.
- The non-macOS part of `trial-headless`, run by hand:
  - After `trial-install`, `snapshot --root` records `Users/trialuser/Desktop/note.txt` and no `Library/Caches` or `node_modules` entries.
  - With a locked folder, it exits 0 with the warning, and 2 with `--strict`.
- TUI in tmux with `--root` and a chmod 000 folder: the warning screen wraps, the Ready screen lists roots, and the `--root` hint shows.

## Not verified (needs a Mac)

- Real TCC behaviour: EPERM on `~/Desktop` without Full Disk Access, the preflight probes, `o` opening the Full Disk Access pane (incl. under sudo), and the terminal-name detection via `ps`.
- `make trial-headless`, because it needs `pkgutil`/`hdiutil`.
- How long a whole-home scan takes on a real, full home.

## Manual test on a Mac

1. In System Settings → Privacy & Security → Full Disk Access, turn **off** your terminal app and restart it.
2. Run `sudo ./bin/snapdunk` → New snapshot → name → Enter on the mode. Expected: the warning appears **before** scanning and names Terminal/iTerm.
   - Press `o`: the Full Disk Access pane opens.
   - Press Enter: the scan runs, and the warning lists `~/Desktop`, `~/Documents`, `~/Downloads`, `~/Library/Mail`, … Continue, and the Ready screen lists the roots incl. `~`.
3. Quit. Turn Full Disk Access **on** for the terminal, restart it, and run `sudo ./bin/snapdunk` again: there is no warning.
4. Take the baseline, then `echo hi > ~/Desktop/snapdunk-test.txt`, then Enter. Expected: `~/Desktop/snapdunk-test.txt` shows under 👤 User home.
5. Headless:
   - `./bin/snapdunk snapshot --root ~ --out /tmp/b.json.gz; echo $?` without Full Disk Access prints the summary and exits 0.
   - Add `--strict` and it exits 2.
6. **0.1.x config upgrade.** Before testing, keep the existing 0.1.x `~/.config/snapdunk/config.yaml` (no `config_version`, roots ending in `~/Library`); `cp` it aside if you want. Run `sudo ./bin/snapdunk` once.
   - Expected: the footer flashes "Updated …/config.yaml: snapdunk now scans your whole home folder (was only ~/Library). Old file saved as …/config.yaml.bak."
   - `config.yaml.bak` equals the old file, and `config.yaml` holds comments + `config_version: 2` with no `roots:` line (built-in defaults).
   - Confirm `~` is in the roots: New snapshot → after the baseline, the Ready screen's "Scanned:" list shows `~  (your home folder…)`. Headless: `./bin/snapdunk snapshot --root ~ …` isn't affected; use the TUI.
   - Run it again: no notice, and the `.bak` is not rewritten.

🤖 Generated with [Claude Code](https://claude.com/claude-code)
