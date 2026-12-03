# Homebrew formula template for snapdunk.
#
# Rendered by `make formula VERSION=vX.Y.Z`, which fills in @@TAG@@ and
# @@SHA256@@ from GitHub's auto-generated tag tarball and writes
# dist/snapdunk.rb. Copy that to Formula/snapdunk.rb in
# github.com/jessejwatson/homebrew-tap. After seeding, the
# .github/workflows/bump-tap.yml workflow rewrites `url` and `sha256` in the
# tap automatically for every new v* tag.
class Snapdunk < Formula
  desc "Snapshot an install and package the changes as a macOS .pkg or .dmg"
  homepage "https://github.com/jessejwatson/snapdunk"
  url "https://github.com/jessejwatson/snapdunk/archive/refs/tags/@@TAG@@.tar.gz"
  sha256 "@@SHA256@@"
  # TODO: no LICENSE file in the repository yet. Add one, then declare it here
  # (e.g. `license "MIT"`); `brew audit --strict` flags a missing license.

  livecheck do
    url :stable
    strategy :git
    regex(/^v?(\d+(?:\.\d+)+)$/i)
  end

  depends_on "go" => :build
  depends_on :macos

  def install
    ldflags = "-s -w -X github.com/jessejwatson/snapdunk/internal/version.Version=#{version}"
    system "go", "build", *std_go_args(ldflags:), "./cmd/snapdunk"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/snapdunk --version")
  end
end
