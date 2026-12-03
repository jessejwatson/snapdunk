# snapdunk

A full-screen, keyboard-driven terminal app for macOS that does what Jamf Composer does:

1. **Snapshot** the filesystem.
2. **Install** your software.
3. **Snapshot** again and see exactly what changed.
4. **Curate** the changes in a collapsible tree: tick or untick items, edit owner, group and mode, add extra paths, add pre/postinstall scripts.
5. **Export** a `.pkg` (`pkgbuild` + `productbuild`, optionally `productsign`) and/or a `.dmg` (`hdiutil`).

snapdunk calls Apple's own tools for packaging. It does not write package formats itself.

> Status: prototype. Not yet released; the Homebrew install below works once the first release is published to the tap.

## Install

### From source

Requires Go 1.24+ and macOS for exporting. Everything else also runs on Linux.

```sh
git clone https://github.com/jessejwatson/snapdunk.git
cd snapdunk
make build                   # → ./bin/snapdunk
./bin/snapdunk --version
sudo install -m 755 bin/snapdunk /usr/local/bin/snapdunk   # optional
```

### Homebrew (after the first release)

```sh
brew install jessejwatson/tap/snapdunk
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
make trial-headless                  # scan → simulated install → scan → export → verify payload
make trial-headless NO_INFOPLIST=1   # same, with a malformed app (exports with a warning)

# 3) real run against the live system
sudo ./bin/snapdunk
```

`--root DIR` can be given more than once. It replaces the configured scan roots, so the whole flow works without sudo, and on Linux up to the export step. On Linux, export stops with "requires macOS".

## Using it

```
snapdunk [--root DIR]...                              open the TUI
snapdunk snapshot --root DIR --out before.json.gz     baseline snapshot, no TUI
snapdunk export --root DIR [--baseline before.json.gz] [flags]
                                                      package the changes (or, without
                                                      --baseline, everything) — see -h
snapdunk --version
```

| Screen | Keys |
|---|---|
| Welcome | ↑/↓ move, Enter select: **New snapshot** / **Build from a .app** / **Open saved project** |
| Mode | New files only, or New & modified (size/mtime/inode). `c` adds SHA-256 checksums |
| Ready | Install your software, then press Enter for the second snapshot. Your progress is saved, so you can quit and reboot here |
| Tree | ↑↓/jk move · ←→/hl fold · Space include/exclude (cascades) · `/` filter · `s` selected only · `a` add a path · `p` permissions · `E`/`C` expand/collapse all · `w` save · `n` package settings |
| Permissions | owner, group, octal mode or rwx toggles, apply to enclosed items, strip `com.apple.quarantine`. Changes apply to the **staged copy only**, never to the live system |
| Settings | name, identifier (default `com.snapdunk.<name>`), version, signing identity (blank = unsigned), output folder (default `~/Desktop`), format pkg / dmg / both, scripts-only package. Enter on Preinstall/Postinstall opens `$EDITOR` |
| Summary | file count, size and warnings (e.g. files under `/Users`). Enter exports |

Badges: `NEW`, `MOD`, `DEL` (deletions are shown for information only and are never packaged) and `ADD` (added by hand). Common noise starts unticked: `com.apple.*` preference churn, `.DS_Store` and crash reports.

### Running as root

Without sudo, snapdunk warns you and offers to quit, because it can't read much of `/Library` or `/private/etc`. Under `sudo`, it still uses **your** `~/Library`, config, projects folder and Desktop (via `SUDO_USER`), and gives created files back to you.

### Default scan roots and exclusions

Roots: `/Applications`, `/Library`, `/usr/local`, `/opt`, `/private/etc` and the invoking user's `~/Library`.

Excluded: caches, logs, `/private/var/folders`, swap (`/private/var/vm`), `.Spotlight-V100`, `.fseventsd`, `.DocumentRevisions-V100`, `.DS_Store`, `.Trashes`, Time Machine (`Backups.backupdb`, `.MobileBackups`, `com.apple.TimeMachine.*`), `/Volumes`, and snapdunk's own state.

Symlinks are recorded but never followed.

Everything is editable in `~/.config/snapdunk/config.yaml`, which is written with the defaults on first run:

```yaml
roots: [/Applications, /Library, /usr/local, /opt, /private/etc, ~/Library]
exclude: [Caches, Logs, /private/var/folders, ...]   # never recorded
noise: [Preferences/com.apple.*, .DS_Store, DiagnosticReports, ...]  # shown but unticked
checksum: false
```

Pattern syntax:
- `name` matches any path component, and everything under it.
- `a/b` matches consecutive components anywhere in the path.
- `/a/b` is anchored at `/`.
- Each component supports `*`, `?` and `[...]` globs.
- `~` means your home folder.

### Projects (save/resume)

Each session is a folder under `~/Library/Application Support/snapdunk/projects/<name>/` (on Linux: `~/.local/share/snapdunk/projects`). It contains:
- `project.yaml`: settings, mode, roots, your tree choices and permission edits
- `before.json.gz` and `after.json.gz`: the two snapshots
- `scripts/`: preinstall and postinstall

A reboot between the two snapshots is fine: choose **Open saved project**.

### How export works

1. Included items are copied into a temp staging root that mirrors absolute paths, using `ditto` on macOS so xattrs, ACLs and resource forks are kept. Owner/mode edits and quarantine stripping are then applied to that staged copy.
2. **PKG**: `pkgbuild --root <stage> --install-location / --ownership preserve|recommended` runs with a component plist that sets `BundleIsRelocatable=false` for every `.app`. Then `productbuild`, then `productsign` if you set an identity.
   - `preserve` is used under sudo, `recommended` otherwise.
3. **DMG**: `hdiutil create -srcfolder <stage> -format UDZO`.

**App bundles are packaged whole.** If anything inside a `.app` is selected, the whole bundle is copied from disk, because a partial bundle is invalid. Permission edits inside the bundle still apply. Only bundles with `Contents/Info.plist` go into the component plist; a malformed "app" is packaged as plain files, with a warning.

Every command and its full output go to **`<output folder>/snapdunk-build.log`**. When an export fails, the TUI shows that path along with the full, wrapped error.

Notarisation is out of scope for now.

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
internal/snapshot   scan, exclusion matcher, diff, snapshot storage
internal/tree       tree model, cascade/filter, permission edits
internal/build      plan, staging, pkgbuild/productbuild/productsign/hdiutil commands
internal/project    save/load sessions
internal/tui        Bubble Tea screens
testdata/fixture    tiny tree used by the CI smoke export
```

CI (`.github/workflows/ci.yml`) runs vet and tests on Ubuntu and macOS. On macOS it also runs `make smoke`, which exports `testdata/fixture` to a `.pkg` and a `.dmg`.

## Releasing

Releases use GoReleaser (`.goreleaser.yaml`). It builds darwin amd64 and arm64, publishes a GitHub release on `jessejwatson/snapdunk`, and generates the Homebrew formula **without uploading it** (`skip_upload: true`).

```sh
git tag v0.1.0 && git push origin v0.1.0
GITHUB_TOKEN=... goreleaser release --clean
# copy the generated formula into the tap repo (github.com/jessejwatson/homebrew-tap)
cp dist/homebrew/Formula/snapdunk.rb ../homebrew-tap/Formula/snapdunk.rb
cd ../homebrew-tap && git add Formula/snapdunk.rb && git commit -m "snapdunk v0.1.0" && git push
```

After that, `brew install jessejwatson/tap/snapdunk` installs the release.
