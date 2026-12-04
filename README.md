# snapdunk

A full-screen, keyboard-driven terminal app for macOS that does what Jamf Composer does:

1. **Snapshot** the filesystem.
2. **Install** your software.
3. **Snapshot** again and see exactly what changed.
4. **Curate** the changes in a collapsible tree: tick or untick items, edit owner, group and mode, add extra paths, add pre/postinstall scripts.
5. **Export** a `.pkg` (`pkgbuild` + `productbuild`, optionally `productsign`) and/or a `.dmg` (`hdiutil`).

snapdunk calls Apple's own tools for packaging. It does not write package formats itself.

> Status: prototype. `brew install` works once the first tag has been released to the tap (see [Releasing](#releasing)).

## Install

```sh
brew install jessejwatson/tap/snapdunk
snapdunk --version
```

Homebrew builds snapdunk from source: the formula downloads the release tag's source tarball from GitHub and runs `go build`, so Go is pulled in as a build-only dependency. Upgrade with `brew update && brew upgrade snapdunk`.

### From source

Requires Go 1.24+ and macOS for exporting. Everything else also runs on Linux.

```sh
git clone https://github.com/jessejwatson/snapdunk.git
cd snapdunk
make build                   # → ./bin/snapdunk, version from `git describe`
./bin/snapdunk --version
sudo install -m 755 bin/snapdunk /usr/local/bin/snapdunk   # optional
```

## Test it locally

Copy and paste this block. It runs the unit tests, builds, does a **no-sudo trial run** against a throwaway folder, a headless smoke export, and then a **real run with sudo**:

```sh
# 0) unit tests + build
make test && make build && ./bin/snapdunk --version

# 1) no-sudo trial (scans only /tmp/snapdunk-trial via --root)
make trial
#    In the TUI: New snapshot → name it → pick a mode → wait for "Ready".
#    In a SECOND terminal (same folder), simulate an install:
make trial-install
#    Back in the TUI press Enter, then: curate the tree → n (settings) → Enter (summary) → Enter (export).
#    The .pkg lands on ~/Desktop. Inspect it with: pkgutil --payload-files ~/Desktop/<Name>-1.0.pkg

# 2) headless checks (macOS): fixture export, and the trial flow without the TUI
make smoke
make trial-headless                  # scan → simulated install → scan → export → verify payload, user home staging and scripts
make trial-headless NO_INFOPLIST=1   # same, with a malformed app (exports with a warning)

# 3) real run against the live system
sudo ./bin/snapdunk
```

`--root DIR` can be given more than once. It replaces the configured scan roots, so the whole flow works without sudo, and on Linux up to the export step. On Linux, export stops with "requires macOS".

## Using it

```
snapdunk [--root DIR]...                              open the TUI
snapdunk snapshot --root DIR --out before.json.gz     baseline snapshot, no TUI
                  [--strict]                          (--strict: exit 2 if folders were unreadable)
snapdunk project list | rm <name> [--yes]             list / delete saved projects (to the Trash)
snapdunk export --root DIR [--baseline before.json.gz] [--user-home current,new] [flags]
                                                      package the changes (or, without
                                                      --baseline, everything) — see -h
snapdunk --version
```

| Screen | Keys |
|---|---|
| Welcome | ↑/↓ move, Enter select: **New snapshot** / **Build from a .app** / **Open saved project** (`d` deletes a project) |
| Mode | New files only, or New & modified (size/mtime/inode). `c` adds SHA-256 checksums |
| Privacy | Shown before the first snapshot and after each one if macOS blocked folders (see [macOS privacy / Full Disk Access](#macos-privacy--full-disk-access)). `o` opens System Settings, Enter continues anyway, `q` quits |
| Ready | Install your software, then press Enter for the second snapshot. Lists the scanned roots. Your progress is saved, so you can quit and reboot here |
| Tree | ↑↓/jk move · ←→/hl fold · Space include/exclude (cascades) · `/` filter · `s` selected only · `a` add a path · `p` permissions · `E`/`C` expand/collapse all · `w` save · `n` package settings. Files under `/Users/<name>/` are grouped under **👤 User home (~)** at the top |
| Permissions | owner, group, octal mode or rwx toggles, apply to enclosed items, strip `com.apple.quarantine`. Changes apply to the **staged copy only**, never to the live system. Works on any included folder, including parent folders that existed before. For user home items, owner/group are ignored (each copy belongs to its target user) |
| Settings | name, identifier (default `com.snapdunk.<name>`), version, signing identity (blank = unsigned), output folder (default `~/Desktop`), format pkg / dmg / both, scripts-only package, **User home files** targets (only shown when there are any). Enter on Preinstall/Postinstall opens `$EDITOR` |
| Summary | file count, size, where user home files go, and warnings. Enter exports |

Badges: `NEW`, `MOD`, `DEL` (deletions are shown for information only and are never packaged) and `ADD` (added by hand). Common noise starts unticked: `com.apple.*` preference churn, `.DS_Store` and crash reports.

### Running as root

Without sudo, snapdunk warns you and offers to quit, because it can't read much of `/Library` or `/private/etc`. Under `sudo`, it still uses **your** `~/Library`, config, projects folder and Desktop (via `SUDO_USER`), and gives created files back to you.

### Default scan roots and exclusions

Roots: `/Applications`, `/Library`, `/usr/local`, `/opt`, `/private/etc` and the invoking user's **whole home folder** (`~`: Desktop, Documents, Library, dotfiles…). Under sudo, `~` is `SUDO_USER`'s home, looked up in the user database, not `$HOME`.

Excluded: caches, logs, `/private/var/folders`, swap (`/private/var/vm`), `.Spotlight-V100`, `.fseventsd`, `.DocumentRevisions-V100`, `.DS_Store`, `.Trashes`, Time Machine (`Backups.backupdb`, `.MobileBackups`, `com.apple.TimeMachine.*`), `/Volumes`, and snapdunk's own state.

In your home, these noisy or huge places are also excluded: `~/Library/Caches`, `~/Library/Logs`, `~/.Trash`, `~/Library/Containers/*/Data/Library/Caches`, `~/Library/Application Support/*/Cache*`, `~/Library/CloudStorage`, `~/Library/Mobile Documents` (iCloud Drive), `~/Library/Metadata`, `~/Library/Biome`, `~/Library/Saved Application State`, `~/Library/HTTPStorages`, `~/Library/WebKit`, `~/.cache`, `~/.npm`, `node_modules` anywhere in your home, `.Spotlight-V100` and `.DS_Store`. With `--root DIR`, the `~/` exclusions also apply to `DIR/Users/*`.

**Upgrading from 0.1.x.** Older versions scanned only `~/Library`, so a file added to `~/Desktop` was missed. They also wrote every default list into `config.yaml` (a "version 1" file without `config_version`). On the next start snapdunk checks that file once:
- Each of `roots` and `exclude` that still **exactly** matches the old default (order doesn't matter; `~`, `/Users/you` and, under sudo, your home are treated as the same) is upgraded: it is left out of the file, so the new built-in default applies. For `roots`, that means your whole home (`~`) is now scanned.
- **Lists you edited are kept as written.** One exception: if your roots are upgraded (so your whole home is now scanned) but you had edited your exclusions, your entries are kept and the home exclusions above are appended (no duplicates), and the notice says how many were added. If you edited your roots, add `"~"` yourself to scan your whole home; your exclusions are then not changed.
- If anything was upgraded, the original file is saved as `config.yaml.bak`, the file is rewritten once as version 2, and a one-line notice naming the backup is shown. If you edited both lists, the file isn't touched.

Symlinks are recorded but never followed.

Everything is editable in `~/.config/snapdunk/config.yaml`. On first run it is written with only `config_version: 2` and the defaults shown as comments. **A list you leave out uses the built-in defaults**, so improvements in new snapdunk versions reach you automatically. A list you add replaces that default entirely:

```yaml
config_version: 2
# roots, exclude and noise omitted = built-in defaults
roots: [/Applications, /Library, /usr/local, /opt, /private/etc, "~", /srv]   # explicit: used as is
exclude: [Caches, Logs, /private/var/folders, ..., "~/Library/CloudStorage", "~/**/node_modules", ...]   # never recorded
noise: [Preferences/com.apple.*, .DS_Store, DiagnosticReports, ...]  # shown but unticked
checksum: false
```

Pattern syntax:
- `name` matches any path component, and everything under it.
- `a/b` matches consecutive components anywhere in the path.
- `/a/b` is anchored at `/`.
- Each component supports `*`, `?` and `[...]` globs. A `**` component matches any number of folders (`~/**/node_modules`).
- Exclusions apply only **below** a scan root. A root that lies inside an excluded folder is still scanned, e.g. `--root` under `/private/var/folders` or inside a `Caches` folder; patterns matching deeper paths still apply.
- `~` means your home folder. Quote it on its own (`"~"`): a bare `~` is "null" in YAML, though in `roots` snapdunk reads it as your home anyway.

The **Ready** screen (after the baseline) lists the roots that were scanned, so you can see what's covered. Need another location? Add it to `roots` in `~/.config/snapdunk/config.yaml`.

### macOS privacy / Full Disk Access

macOS privacy protection (TCC) guards `~/Desktop`, `~/Documents`, `~/Downloads`, iCloud Drive, Mail, Safari, Messages and more. **Even as root**, reading them fails with "Operation not permitted" unless the app you run snapdunk in (Terminal, iTerm, VS Code…) has **Full Disk Access**. Files in those folders would then silently be missing from the diff, so snapdunk never hides these errors:

- **Before the first snapshot** it tries to read `~/Desktop` and `~/Library/Safari` (or, as root, `/Library/Application Support/com.apple.TCC` if Safari was never used). If macOS blocks either, it warns you *before* scanning, so you don't waste a snapshot. Not done with `--root`.
- **After each snapshot** it lists every folder it could not read, grouped by top-level folder, for example: "macOS blocked access to 3 folders (~/Desktop, ~/Documents, ~/Downloads). Files there won't be detected. Grant Full Disk Access to Terminal in System Settings → Privacy & Security → Full Disk Access, then restart it." Plain permission errors (without sudo) are listed separately.
- Press `o` to open the Full Disk Access pane, `enter` to continue anyway (those folders stay out of both snapshots), or `q` to quit.

To fix it: System Settings → Privacy & Security → Full Disk Access → turn on your terminal app (add it with `+` if it isn't listed) → **quit and reopen the terminal app**, then run snapdunk again. The app name comes from `TERM_PROGRAM` (Terminal, iTerm, WezTerm, Ghostty, Visual Studio Code); under sudo, from the parent `.app`. If neither works, the message says "your terminal app".

Headless: `snapdunk snapshot` prints the same summary to stderr and still exits 0. Add `--strict` to exit with status 2 instead (for scripts and CI). `snapdunk export` prints the summary too.

### Projects (save/resume)

Each session is a folder under `~/Library/Application Support/snapdunk/projects/<name>/` (on Linux: `~/.local/share/snapdunk/projects`). It contains:
- `project.yaml`: settings, mode, roots, your tree choices and permission edits
- `before.json.gz` and `after.json.gz`: the two snapshots
- `scripts/`: preinstall and postinstall

A reboot between the two snapshots is fine: choose **Open saved project**.

**Deleting a project.** In **Open saved project**, press `d` (or Delete/Backspace) on a project. A dialog shows its name, last modified date and size, with Cancel selected by default. Choose Delete to move the project folder to your Trash (`~/.Trash`, or the invoking user's Trash under sudo). If it can't be moved, snapdunk asks "Permanently delete? y/N". The project that is currently open can't be deleted. Headless:

```sh
snapdunk project list
snapdunk project rm <name>          # asks first; use --yes in scripts (required without a terminal)
```

### How export works

1. Included items are copied into a temp staging root that mirrors absolute paths, using `ditto` on macOS so xattrs, ACLs and resource forks are kept. Owner/mode edits and quarantine stripping are then applied to that staged copy.
2. **PKG**: `pkgbuild --root <stage> --install-location / --ownership preserve|recommended` runs with a component plist that sets `BundleIsRelocatable=false` for every `.app`. Then `productbuild`, then `productsign` if you set an identity.
   - `preserve` is used under sudo, `recommended` otherwise.
3. **DMG**: `hdiutil create -srcfolder <stage> -format UDZO`.

**App bundles are packaged whole.** If anything inside a `.app` is selected, the whole bundle is copied from disk, because a partial bundle is invalid. Permission edits inside the bundle still apply. Only bundles with `Contents/Info.plist` go into the component plist; a malformed "app" is packaged as plain files, with a warning.

Files in user home folders are handled differently; see the next section.

Every command and its full output go to **`<output folder>/snapdunk-build.log`**. When an export fails, the TUI shows that path along with the full, wrapped error.

Notarisation is out of scope for now.

### Files in user home folders

A path in `/Users/<name>/` belongs to whoever captured it, so packaging it at that literal path would be wrong on every other Mac. snapdunk groups these items under **👤 User home (~)** in the tree. With `--root`, `<root>/Users/<name>/` counts too. `/Users/Shared` is not a home and keeps its absolute path.

In **Package settings → User home files** (shown only when there are such items), pick where the files go when the `.pkg` installs:

| Option | Default | What it does |
|---|---|---|
| Current logged-in user only | on | The user logged in at install time. If nobody is logged in (login window, Setup Assistant/enrollment), **the install fails** in the preinstall, before anything is laid down |
| └ If no one is logged in, deliver to the first user who logs in | off | Only with *Current logged-in user only*. Instead of failing, the install succeeds and a one-time daemon delivers the files to the first user who logs in, then removes itself |
| Existing users | off | Every local account with UID ≥ 501 and a real home (Composer's "Fill existing users"). Can't be combined with *Current logged-in user only* |
| New users | off | `/Library/User Template/Non_localized`, so accounts created later get the files (Composer's "Fill user template"). Combines with any option above |

**Shared Macs** (labs, carts): use **Existing users + New users**.

Headless: `snapdunk export --user-home current,defer,new` (values `current`, `defer`, `existing`, `new`, `none`; default `current`). The choice is saved in `project.yaml` under `package.user_home` (`currentUser`, `deferToFirstLogin`, `existingUsers`, `newUsers`). Projects saved before this setting existed load with *Current logged-in user only*.

**How the `.pkg` does it**

1. The files are installed to `/Library/Application Support/snapdunk/<identifier>/userhome/<path inside the home>`, owned by root. This staged copy is kept after install, so a reinstall or a manual rerun can fill users again (`REMOVE_STAGE=1` in the generated script removes it). The deferred-delivery daemon removes it once it has delivered.
2. A generated **preinstall** aborts the install (exit 1) when *Current logged-in user only* is on, deferral is off and nobody is logged in. Ticking *New users* doesn't change that. It also aborts when the target isn't the boot volume.
3. A generated **postinstall** copies the files into each target home with `ditto`, then `chown -R`s them to that user and their primary group (`id -gn`).
   - The scripts run as root, so they never use `$USER`, `whoami` or `$HOME`. The console user comes from `scutil` (`State:/Users/ConsoleUser`); `root`, `loginwindow` and `_mbsetupuser` count as nobody. Each home comes from `dscl … NFSHomeDirectory`.
   - Missing intermediate folders are created and owned by the user. Existing folders, and their ownership, are never changed. The script refuses to write through symlinks.
   - Owner/group edits on user home items are ignored; mode edits apply.
   - It is idempotent: files are copied again on reinstall.
4. Your own preinstall/postinstall (Settings) runs **after** the generated block, in the same script, between `# >>> your postinstall` / `# <<< your postinstall <<<` markers. Scripts in another language (zsh, python…) ship next to it as `postinstall-user` and are run from it.

**Failures.** Any failed `mkdir`, `ditto` or `chown`, for any user or for the template, is logged. The postinstall keeps going for the other users, then exits non-zero, even if your own postinstall ends with `exit 0`. Your MDM then reports the install as failed.

> **pkg installs aren't transactional:** a script failure is reported, but files already installed stay. That includes the staged copy and any homes that were already filled.

**Deferred delivery** (*deliver to the first user who logs in*):
- The package also installs `/Library/Application Support/snapdunk/<identifier>/deliver.sh` (root:wheel 755) and the daemon plist next to it.
- **Someone is logged in at install time:** the postinstall delivers to them right away and deletes both files. No daemon is left behind.
- **Nobody is logged in:** the postinstall copies the plist to `/Library/LaunchDaemons/com.snapdunk.<identifier>.deliver.plist` (root:wheel 644) and runs `launchctl bootstrap system` on it. The daemon's label is `com.snapdunk.<identifier>.deliver`. It runs `deliver.sh` as root at load and every 15 s.
  - While nobody is logged in, `deliver.sh` exits quietly. It logs "waiting for a user to log in" once per boot.
  - When a user logs in, it copies the files into their home (from `dscl`) and chowns them to that user. It then writes the receipt `/Library/Application Support/snapdunk/<identifier>/delivered-<version>` (user and time), deletes the daemon plist, `deliver.sh` and `userhome/`, and finally boots itself out.
  - On failure it keeps everything, writes no receipt, exits non-zero, and retries 15 s later. The same error is logged at most every 10 minutes (`.lasterr` in the same folder).

**Logs.** The postinstall's output goes to `/var/log/install.log` (lines start with `snapdunk:`). Every script also logs with `logger -t snapdunk` to the unified log. The deferred-delivery daemon's output goes to `/Library/Logs/snapdunk-<identifier>-deliver.log`.

```sh
grep snapdunk /var/log/install.log
cat /Library/Logs/snapdunk-<identifier>-deliver.log
sudo launchctl print system/com.snapdunk.<identifier>.deliver     # while deferred
log show --last 1d --predicate 'process == "logger"' | grep snapdunk
```

**DMG.** The `.dmg` keeps the `/Users/<name>/…` paths. In Jamf, tick *Fill existing users* / *Fill user templates* on the package.

## Development

```sh
make test     # go vet + go test (runs on Linux; Apple tools are never executed in tests)
make build
make run ARGS="--root /tmp/somewhere"
```

Layout:

```
cmd/snapdunk        main, flags, headless `export` subcommand
internal/config     config file, invoking user's home under sudo
internal/privacy    unreadable-folder grouping, Full Disk Access warning and preflight
internal/snapshot   scan, exclusion matcher, diff, snapshot storage
internal/tree       tree model, cascade/filter, permission edits
internal/build      plan, staging, pkgbuild/productbuild/productsign/hdiutil commands
internal/project    save/load sessions
internal/tui        Bubble Tea screens
testdata/fixture    tiny tree used by the CI smoke export
```

CI (`.forgejo/workflows/ci.yaml`) runs vet and tests on Ubuntu and macOS. On macOS it also runs `make smoke`, which exports `testdata/fixture` to a `.pkg` and a `.dmg`.

## Releasing

How releases flow:
- Forgejo (`origin`) is the source of truth. Its push mirror copies branches and tags to github.com/jessejwatson/snapdunk.
- There are no GitHub Releases or prebuilt binaries. The Homebrew formula in github.com/jessejwatson/homebrew-tap builds from GitHub's auto-generated tag tarball (`/archive/refs/tags/vX.Y.Z.tar.gz`).
- When a `v*` tag reaches the GitHub mirror, `.github/workflows/bump-tap.yml` runs there. It uses [mislav/bump-homebrew-formula-action](https://github.com/mislav/bump-homebrew-formula-action) to rewrite `url` and `sha256` in the tap's `Formula/snapdunk.rb` and commits directly to the tap's default branch.
- Forgejo's CI only reads `.forgejo/workflows`, so the bump workflow never runs there.

### One-time setup

1. **Create the tap repository** github.com/jessejwatson/homebrew-tap, with a default branch and an empty `Formula/` folder (it can come with step 5).
2. **Make the GitHub mirror public** (github.com/jessejwatson/snapdunk → Settings → Danger Zone → Change visibility). Homebrew downloads the tag tarball anonymously, so a private mirror gives 404.
3. **Check the Forgejo push mirror**: in Forgejo, open the repo → Settings → Repository → Mirror settings. The push mirror to GitHub must have "Sync when commits are pushed" enabled and must push tags as well as branches.
4. **Create the tap token**:
   - In GitHub, go to Settings → Developer settings → Fine-grained tokens. Repository access: *only* `jessejwatson/homebrew-tap`. Permissions: Contents = Read and write (Metadata = Read is added automatically).
   - Add the token to the **snapdunk mirror**: Settings → Secrets and variables → Actions → New repository secret, named `TAP_GITHUB_TOKEN`.
5. **Seed the tap** with the first version:
   ```sh
   git tag v0.1.0 && git push origin v0.1.0     # on Forgejo; wait for the mirror to sync
   make formula VERSION=v0.1.0                  # downloads the GitHub tarball → dist/snapdunk.rb
   cd ../homebrew-tap && mkdir -p Formula
   cp ../snapdunk/dist/snapdunk.rb Formula/snapdunk.rb
   git add Formula/snapdunk.rb && git commit -m "snapdunk 0.1.0" && git push
   ```
   If `make formula` reports "tag not mirrored to GitHub yet", wait for the mirror to sync, or check steps 2 and 3.

   The v0.1.0 tag push also triggers `bump-tap` on the mirror. If the tap has no formula yet, that run fails harmlessly; seeding fixes it, and later tags work automatically.

### Each release

```sh
git tag vX.Y.Z && git push origin vX.Y.Z        # on Forgejo — that's it
```

The mirror syncs the tag, `bump-tap` updates the tap, and users pick it up:

```sh
brew update && brew upgrade snapdunk            # or: brew install jessejwatson/tap/snapdunk
brew test snapdunk
brew audit --strict jessejwatson/tap/snapdunk
```

- **Pre-release tags** (with a `-`, e.g. `v0.2.0-rc1`) are skipped by the workflow.
- **Manual fallback** (e.g. the workflow failed): run `make formula VERSION=vX.Y.Z` and commit `dist/snapdunk.rb` to the tap as `Formula/snapdunk.rb`.

## License

MIT. See [LICENSE](LICENSE). Copyright (c) 2026 Jesse Watson.
