# [B1-T02] Homebrew: source-build formula, make formula, auto-bump tap on tag

## Summary

`brew install jessejwatson/tap/snapdunk` builds snapdunk from source, using GitHub's auto-generated tag tarball. GitHub Releases and goreleaser aren't used. Releasing means tagging on Forgejo; the GitHub mirror then updates the tap automatically.

- **`packaging/homebrew/snapdunk.rb`**: the formula template.
  - `url` is the GitHub tag tarball, plus `sha256`.
  - `depends_on "go" => :build` and `depends_on :macos`.
  - Builds with `std_go_args(ldflags:)` and `-X github.com/jessejwatson/snapdunk/internal/version.Version=#{version}`.
  - `livecheck` uses `url :stable`, `strategy :git` and a v-tag regex.
  - The `test` block asserts that `snapdunk --version` prints the version.
- **Version injection**:
  - `internal/version.Version` defaults to `dev` and is set by ldflags. `make build` sets it from `git describe --tags --always --dirty` (unchanged).
  - `--version` now prints just `snapdunk 0.1.0` when only the version is injected (the brew build). `make build` still adds commit and date.
- **`make formula VERSION=vX.Y.Z`**:
  - Downloads `https://github.com/jessejwatson/snapdunk/archive/refs/tags/vX.Y.Z.tar.gz`, computes its sha256, renders the template to `dist/snapdunk.rb` and prints it.
  - A 404 fails with: "tag vX.Y.Z not mirrored to GitHub yet (or the mirror is private)".
  - A bad or missing VERSION fails with a usage message.
  - `SHA256=<hex>` skips the download, for offline testing.
- **`.github/workflows/bump-tap.yml`**:
  - Runs on `v*` tag pushes, only when `github.server_url == 'https://github.com'`, and skips pre-release tags (containing `-`).
  - Uses `mislav/bump-homebrew-formula-action@v4` with:
    - `formula-name: snapdunk`, `formula-path: Formula/snapdunk.rb`, `homebrew-tap: jessejwatson/homebrew-tap`
    - the tag tarball as `download-url`
    - `create-pullrequest: false` and `create-branch: false`, so it commits directly to the tap's default branch
    - `COMMITTER_TOKEN` from secret `TAP_GITHUB_TOKEN`
  - `.forgejo/workflows/ci.yaml` is untouched.
- **Removed** `.goreleaser.yaml` and all goreleaser docs.
- **README**: new Install section and a rewritten Releasing section (how releases flow, one-time setup, each release, manual fallback).

## One-time setup (user)

1. **Tap repo**: create github.com/jessejwatson/homebrew-tap. It already exists and is reachable.
2. **Make the GitHub mirror public.** It is currently private, so the anonymous tarball URL returns 404 and Homebrew can't download it.
3. **Forgejo push mirror**: in Forgejo, open the repo → Settings → Repository → Mirror settings. Make sure it syncs on push and pushes tags.
4. **Token**:
   - Create a fine-grained GitHub token with *Contents: Read and write* on `jessejwatson/homebrew-tap` only.
   - Add it to the snapdunk **mirror** as the Actions secret `TAP_GITHUB_TOKEN`.
5. **Seed the tap**:
   ```sh
   git tag v0.1.0 && git push origin v0.1.0      # wait for the mirror to sync
   make formula VERSION=v0.1.0
   # in a homebrew-tap checkout:
   mkdir -p Formula && cp <snapdunk>/dist/snapdunk.rb Formula/snapdunk.rb
   git add Formula/snapdunk.rb && git commit -m "snapdunk 0.1.0" && git push
   ```
   The bump-tap run triggered by this first tag fails harmlessly if it runs before the formula is in the tap. Later tags are automatic.

Each release after that:

```sh
git tag vX.Y.Z && git push origin vX.Y.Z
```

Then verify:

```sh
brew update && brew upgrade snapdunk
brew test snapdunk
brew audit --strict jessejwatson/tap/snapdunk
```

## Test commands

```sh
make test                                          # go vet + go test
make build && ./bin/snapdunk --version             # → snapdunk <git describe> (<commit>, <date>)
make formula VERSION=v0.1.0 SHA256=$(printf x | shasum -a 256 | cut -c1-64)   # offline render → dist/snapdunk.rb
ruby -c dist/snapdunk.rb                           # syntax check
make formula VERSION=v0.1.0                        # real render; 404 message until the tag is on the public mirror
# after seeding the tap (macOS):
brew install jessejwatson/tap/snapdunk && brew test snapdunk && brew audit --strict jessejwatson/tap/snapdunk
```

### Verified so far (Linux sandbox)

- `go build`, `go vet` and `go test ./...` pass, including a new test for `internal/version`.
- `make build && ./bin/snapdunk --version` prints the `git describe` version.
- `make formula` handles all four cases correctly:
  - no VERSION → usage error
  - `VERSION=latest` → tag-format error
  - `VERSION=v0.1.0` → clear 404 "not mirrored to GitHub yet (or the mirror is private)" message
  - dummy `SHA256` → offline render
- `ruby -c` passes on the template and the rendered formula (Ruby 3.3).
- A brew-style build from a git-less source tarball (`go build -trimpath -ldflags "-s -w -X …Version=0.1.0"`) prints `snapdunk 0.1.0`, so the formula's `test` assertion passes.
- The workflow passes `actionlint` 1.7.12 and `yamllint`.

### Unverified / known gaps

- **No LICENSE in the repo.** The formula has a `# TODO` comment instead of a `license` line, so `brew audit --strict` will flag it. Add a LICENSE, then add `license "<SPDX>"` to the template and the tap formula.
- **Homebrew itself was not run**: no `brew install`, `brew audit` or `brew style` (no macOS or Homebrew in the sandbox). Run the brew commands above after seeding.
- **Action inputs**: checked against the action's README and `action.yml` (v4.2 is the latest tag). One thing is untested: whether a *fine-grained* token is enough. The action's docs recommend a classic token with `repo` + `workflow` scopes. Fine-grained Contents read/write should cover editing `Formula/snapdunk.rb`, and `create-pullrequest`/`create-branch: false` stop it from trying to fork. If the first run reports a permissions error, switch `TAP_GITHUB_TOKEN` to a classic token with `repo` scope.
- **Forgejo ignoring `.github/workflows`** relies on Forgejo reading `.forgejo/workflows` when that folder exists. The `github.server_url` guard covers it either way.

🤖 Generated with [Claude Code](https://claude.com/claude-code)
