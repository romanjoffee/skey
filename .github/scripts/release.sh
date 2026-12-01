#!/bin/sh
# Builds a universal macOS skey binary for TAG, packages it, and uploads it
# to GitHub Releases.
#
# Usage: .github/scripts/release.sh TAG    (needs GH_TOKEN for the upload)
set -eu

tag=$1
version=${tag#v}
tarball="skey_${version}_darwin_all.tar.gz"
checksums="skey_${version}_checksums.txt"

for arch in arm64 amd64; do
  CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath \
    -ldflags "-s -w -X main.version=$tag" \
    -o "skey-$arch" ./cmd/skey
done
lipo -create -output skey skey-arm64 skey-amd64
./skey version

tar -czf "$tarball" skey
shasum -a 256 "$tarball" > "$checksums"

gh release create "$tag" --generate-notes "$tarball" "$checksums"
