#!/usr/bin/env bash
# Builds the desktop app of a version for this kind of computer into dist, with
# the program and the licences of the archives there:
#
#   Mac      Ticketer.dmg, for Apple silicon and Intel
#   Linux    ticketer-linux-amd64.deb and ticketer-linux-x86_64.rpm, or those for ARM
#   Windows  Ticketer-setup.exe
#
# Other arguments are for Tauri. On Windows it runs in Git's Bash.
set -euo pipefail
version=$1
shift
cd "$(dirname "$0")/.."

dir=src-tauri/binaries
mkdir -p "$dir"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# unpack <platform> <target>: puts the program and the licences where Tauri looks
# for them.
unpack() {
  local suffix=
  if [ -f "dist/ticketer-$1.zip" ]; then
    suffix=.exe
    cp "dist/ticketer-$1.zip" "$tmp/program.zip"
    # Git's Bash has no unzip, and its tar can't read this. That of Windows can.
    (cd "$tmp" && /c/Windows/System32/tar.exe -xf program.zip)
  else
    tar -xzf "dist/ticketer-$1.tar.gz" -C "$tmp"
  fi
  mv "$tmp/ticketer$suffix" "$dir/ticketer-$2$suffix"
  mv "$tmp/LICENSE" "$tmp/THIRD_PARTY_LICENSES.txt" "$dir/"
}

# build <target> [option...]
build() {
  local target=$1
  shift
  rm -rf "src-tauri/target/$target/release/bundle" # older ones
  release/tauri.sh "$version" --target "$target" --config "{\"bundle\":{\"resources\":{\"binaries/LICENSE\":\"LICENSE\",\"binaries/THIRD_PARTY_LICENSES.txt\":\"THIRD_PARTY_LICENSES.txt\"}}}" "$@"
}

case $(uname -s)-$(uname -m) in
  Darwin-*)
    # For a universal app Tauri wants a program for each architecture, and one
    # with both.
    unpack macos-arm64 aarch64-apple-darwin
    unpack macos-amd64 x86_64-apple-darwin
    lipo -create "$dir/ticketer-aarch64-apple-darwin" "$dir/ticketer-x86_64-apple-darwin" \
      -output "$dir/ticketer-universal-apple-darwin"
    chmod 755 "$dir/ticketer-universal-apple-darwin"
    build universal-apple-darwin "$@"
    cp src-tauri/target/universal-apple-darwin/release/bundle/dmg/*.dmg dist/Ticketer.dmg
    ;;
  Linux-*)
    arch=$(uname -m) deb=arm64
    if [ "$arch" = x86_64 ]; then deb=amd64; fi
    unpack "linux-$deb" "$arch-unknown-linux-gnu"
    build "$arch-unknown-linux-gnu" "$@"
    cp "src-tauri/target/$arch-unknown-linux-gnu/release/bundle/deb"/*.deb "dist/ticketer-linux-$deb.deb"
    cp "src-tauri/target/$arch-unknown-linux-gnu/release/bundle/rpm"/*.rpm "dist/ticketer-linux-$arch.rpm"
    ;;
  MINGW*-x86_64 | MSYS*-x86_64)
    unpack windows-amd64 x86_64-pc-windows-msvc
    build x86_64-pc-windows-msvc "$@"
    cp src-tauri/target/x86_64-pc-windows-msvc/release/bundle/nsis/*-setup.exe dist/Ticketer-setup.exe
    ;;
  *)
    echo "release: there is no desktop app for this computer" >&2
    exit 1
    ;;
esac
