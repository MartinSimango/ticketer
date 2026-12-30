#!/usr/bin/env bash
# Builds the program for every platform into dist, each in an archive of its own
# with its licence and those of what others wrote in it, and the spec with its version.
# Needs apps/web/dist; see "make release-binaries".
set -euo pipefail
version=$1
cd "$(dirname "$0")/.."

rm -f dist/*.tar.gz dist/*.zip dist/*.dmg dist/*.exe dist/*.deb dist/*.rpm dist/spec.yaml dist/checksums.txt
mkdir -p dist
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# One for all files, so it also has what is only in the desktop app.
node release/licenses.mjs > "$tmp/THIRD_PARTY_LICENSES.txt"
cp LICENSE "$tmp/LICENSE"

for platform in macos-arm64 macos-amd64 linux-arm64 linux-amd64 windows-amd64; do
  os=${platform%-*} program=ticketer
  if [ "$os" = windows ]; then program=ticketer.exe; fi
  echo "ticketer $version for $platform"
  # -trimpath leaves out the paths of the computer that builds it, and -s -w
  # what only a debugger needs.
  CGO_ENABLED=0 GOOS=${os/macos/darwin} GOARCH=${platform#*-} go build -trimpath -tags webui \
    -ldflags "-s -w -X main.Version=$version" -o "$tmp/$program" ./cmd/ticketer
  if [ "$os" = windows ]; then
    (cd "$tmp" && zip -qX "$OLDPWD/dist/ticketer-$platform.zip" "$program" LICENSE THIRD_PARTY_LICENSES.txt)
    continue
  fi
  # COPYFILE_DISABLE: without the Mac's extended attributes.
  COPYFILE_DISABLE=1 tar -czf "dist/ticketer-$platform.tar.gz" -C "$tmp" ticketer LICENSE THIRD_PARTY_LICENSES.txt
done

go run ./release/spec "$version" > dist/spec.yaml
