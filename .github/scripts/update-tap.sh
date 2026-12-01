#!/bin/sh
# Writes Formula/skey.rb for TAG to the Homebrew tap and pushes it.
# Run after release.sh, from the same directory.
#
# Usage: .github/scripts/update-tap.sh TAG
# Needs HOMEBREW_TAP_TOKEN (push access to the tap) and GITHUB_REPOSITORY.
set -eu

tag=$1
version=${tag#v}
tarball="skey_${version}_darwin_all.tar.gz"
sha256=$(cut -d ' ' -f 1 "skey_${version}_checksums.txt")
repo_url="https://github.com/$GITHUB_REPOSITORY"
tap_dir=$(mktemp -d)

git clone --depth 1 \
  "https://x-access-token:$HOMEBREW_TAP_TOKEN@github.com/romanjoffee/homebrew-tap.git" "$tap_dir"
mkdir -p "$tap_dir/Formula"

cat > "$tap_dir/Formula/skey.rb" <<EOF
class Skey < Formula
  desc "Store secrets in the macOS Keychain instead of .env files"
  homepage "$repo_url"
  url "$repo_url/releases/download/$tag/$tarball"
  sha256 "$sha256"

  depends_on :macos

  def install
    bin.install "skey"
  end

  def caveats
    <<~TEXT
      To finish setting up skey, run once:
        skey setup
    TEXT
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/skey version")
  end
end
EOF

cd "$tap_dir"
git config user.name "github-actions[bot]"
git config user.email "41898282+github-actions[bot]@users.noreply.github.com"
git add Formula/skey.rb
git commit -m "skey $version"
git push
