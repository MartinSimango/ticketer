#!/usr/bin/env bash
# Puts the Mac programs and the licences from the archives in dist where Tauri
# looks for them. For a universal app it wants a program for each architecture, and
# one with both.
set -euo pipefail
cd "$(dirname "$0")/.."

dir=src-tauri/binaries
mkdir -p "$dir"
rm -f "$dir"/ticketer-*-apple-darwin
rm -rf src-tauri/target/universal-apple-darwin/release/bundle # an older DMG

tar -xzOf dist/ticketer-macos-arm64.tar.gz ticketer > "$dir/ticketer-aarch64-apple-darwin"
tar -xzOf dist/ticketer-macos-amd64.tar.gz ticketer > "$dir/ticketer-x86_64-apple-darwin"
lipo -create "$dir/ticketer-aarch64-apple-darwin" "$dir/ticketer-x86_64-apple-darwin" \
  -output "$dir/ticketer-universal-apple-darwin"
chmod 755 "$dir"/ticketer-*-apple-darwin
for file in LICENSE THIRD_PARTY_LICENSES.txt; do
  tar -xzOf dist/ticketer-macos-arm64.tar.gz "$file" > "$dir/$file"
done
