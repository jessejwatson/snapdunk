# [B1-T01] snapdunk prototype: full-screen TUI snapshot → edit → pkg/dmg export

Full snapdunk prototype: a full-screen TUI that snapshots the filesystem, diffs it, lets you curate the changes, and exports a `.pkg` and/or `.dmg` using Apple's tools. There is one commit per milestone (1–9), then follow-up commits for docs/CI/release config and for the final module path and release settings.

## Test it locally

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

# 2) headless smoke export of testdata/fixture to .pkg + .dmg (macOS)
make smoke

# 3) real run against the live system
sudo ./bin/snapdunk
```

## What's in it

1. **Scaffold**: Go module `github.com/jessejwatson/snapdunk`, Makefile, Bubble Tea/Lip Gloss shell with a coloured header and key-help footer, `--version`.
2. **Snapshot engine** (`internal/snapshot`)
   - Configurable roots and exclusions in `~/.config/snapdunk/config.yaml`, with `SUDO_USER`-aware `~`.
   - "New files only" and "New & modified" modes. Modified means size/mtime/inode, with an optional SHA-256 check.
   - Deletions are recorded for information only. Symlinks are recorded, never followed.
   - Live spinner and item count. `--root` overrides the scan roots.
3. **Flow**: welcome menu, a not-root warning that offers to quit, project name, mode, baseline scan → "Ready…" → second scan.
4. **Tree** (`internal/tree`)
   - Collapsible, arrows or hjkl, Space cascades include/exclude, `/` filter, selected-only toggle.
   - Noise (`com.apple.*` prefs, `.DS_Store`, crash reports) starts unticked.
   - NEW/MOD/DEL/ADD badges, and manual add by path.
5. **Permissions**: owner, group, octal mode or rwx toggles, apply to enclosed items, strip quarantine. Applied to the staged copy only.
6. **Settings**: identifier (default `com.snapdunk.<name>`), version, name, pre/postinstall in `$EDITOR`, scripts-only package, optional `productsign` identity, output folder (default `~/Desktop`), format.
7. **Export** (`internal/build`)
   - Stages into a temp root that mirrors absolute paths (`ditto` on macOS), then applies modes and owners.
   - `pkgbuild` runs with a component plist that sets `BundleIsRelocatable=false` for every `.app`, then `productbuild`, then `productsign` if an identity is set.
   - `hdiutil` builds the DMG.
   - A summary with file count, size and warnings comes first.
8. **Save/resume**: `~/Library/Application Support/snapdunk/projects/<name>/` holds `project.yaml`, both snapshots and `scripts/`. A reboot between snapshots works.
9. **Build from .app**: puts the bundle at `/Applications/<Name>.app` and reads its name, version and bundle id from an XML Info.plist.

Also included:
- `snapdunk export --root DIR`: headless packaging, used by the CI smoke test.
- `.github/workflows/ci.yml`: vet and race tests on ubuntu-latest and macos-latest. macOS also runs `make smoke`, a `.pkg` + `.dmg` export of `testdata/fixture`, checked with `pkgutil`/`hdiutil`.
- `.goreleaser.yaml`: darwin amd64 and arm64 on GitHub releases. The `brews` section targets `jessejwatson/homebrew-tap` with `skip_upload: true`, so the formula is generated into `dist/` for you to copy into the tap. The README covers install (`brew install jessejwatson/tap/snapdunk`) and has a Releasing section.

## Tests

Unit tests cover:
- snapshot diff (new, modified, deleted, symlinks, checksum)
- exclusion matching
- tree cascade and filter
- permission propagation, both resolution and staged modes
- argument construction for pkgbuild, productbuild, productsign and hdiutil, plus the full export command sequence through a fake runner

No Apple tool is executed in tests. `go build`, `go vet` and `go test -race` pass on Linux.

## Known limitations / follow-ups

- **Known gaps: pkgbuild/hdiutil only verified via macOS CI/manual run.** The prototype was developed on Linux. Real `ditto`, `pkgbuild`, `productbuild`, `productsign` and `hdiutil` execution and the `sudo` flow are only exercised by the macOS CI smoke job and the test commands above. Unit tests check their arguments without running them.
- GoReleaser's `brews` section is deprecated in newer GoReleaser releases in favour of `homebrew_casks`. It still works, but may print a deprecation warning.
- Uses Bubble Tea/Bubbles/Lip Gloss **v1**. Upstream now recommends v2 (`charm.land/...`), so a migration is possible later.
- Info.plist reading only handles XML plists. With a binary plist, version and identifier fall back to the defaults and can be edited.
- Notarisation is out of scope.

🤖 Generated with [Claude Code](https://claude.com/claude-code)
