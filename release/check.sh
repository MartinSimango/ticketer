#!/usr/bin/env bash
# Checks the files in dist before they are released: that all are there and
# match their checksums, the architectures, and that every version is the one
# given. Runs the program for this computer, without Go, Node or the settings of
# this shell.
set -euo pipefail
version=$1
cd "$(dirname "$0")/../dist"
licence=$(cd .. && pwd)/LICENSE

fail() {
  echo "release check: $*" >&2
  exit 1
}

tmp=$(mktemp -d)
pid=
cleanup() {
  if [ -n "$pid" ]; then kill "$pid" 2>/dev/null || true; fi
  rm -rf "$tmp"
}
trap cleanup EXIT

expected="checksums.txt spec.yaml ticketer-linux-amd64.tar.gz ticketer-linux-arm64.tar.gz \
ticketer-macos-amd64.tar.gz ticketer-macos-arm64.tar.gz ticketer-windows-amd64.zip"
found=$(find . -type f ! -name notes.md | sed 's|^\./||' | LC_ALL=C sort | tr '\n' ' ')
[ "$found" = "$expected " ] || fail "dist has: $found"
[ "$(wc -l < checksums.txt)" -eq 6 ] || fail "checksums.txt doesn't have 6 lines"
shasum -a 256 -c checksums.txt

grep -qxF "  version: \"$version\"" spec.yaml || fail "spec.yaml has another version than $version"

# licences <file>: whether it is the one of these programs, and whole.
licences() {
  local part
  for part in "In the program ticketer" "modernc.org/sqlite v" "In the web UI, which is inside the program" "react-dom "; do
    grep -q "^$part" "$1" || fail "$1 lacks: $part"
  done
  cmp "$1" "$tmp/macos-arm64/THIRD_PARTY_LICENSES.txt" || fail "$1 differs from the one for macos-arm64"
}

for platform in macos-arm64 macos-amd64 linux-arm64 linux-amd64 windows-amd64; do
  mkdir "$tmp/$platform"
  if [ $platform = windows-amd64 ]; then
    archive=ticketer-$platform.zip program=ticketer.exe
    unzip -q "$archive" -d "$tmp/$platform"
  else
    archive=ticketer-$platform.tar.gz program=ticketer
    tar -xzf "$archive" -C "$tmp/$platform"
  fi
  held=$(ls -A "$tmp/$platform" | LC_ALL=C sort | tr '\n' ' ')
  [ "$held" = "LICENSE THIRD_PARTY_LICENSES.txt $program " ] || fail "$archive holds: $held"
  cmp "$tmp/$platform/LICENSE" "$licence"
  licences "$tmp/$platform/THIRD_PARTY_LICENSES.txt"
  kind=$(file -b "$tmp/$platform/$program")
  case $platform:$kind in
    macos-arm64:Mach-O*arm64*) ;;
    macos-amd64:Mach-O*x86_64*) ;;
    linux-arm64:ELF*aarch64*static*) ;;
    linux-amd64:ELF*x86-64*static*) ;;
    windows-amd64:PE32+*x86-64*) ;;
    *) fail "the program for $platform is: $kind" ;;
  esac
  echo "$archive: $kind"
done

# try <program>: runs it as its daemon, and asks it for its version, the spec and
# the web UI.
try() {
  local port=$((20000 + RANDOM % 20000)) page script
  local clean=(env -i PATH=/usr/bin:/bin HOME="$tmp/home" TICKETER_PORT="$port"
    TICKETER_DATA_DIR="$tmp/data" TICKETER_CONFIG_DIR="$tmp/config")
  local base=http://127.0.0.1:$port
  rm -rf "$tmp/home" "$tmp/data" "$tmp/config"
  mkdir "$tmp/home"

  [ "$("${clean[@]}" "$1" --version)" = "$version" ] || fail "$1 has another version than $version"
  "${clean[@]}" "$1" serve > "$tmp/log" 2>&1 &
  pid=$!
  curl -fs --retry 40 --retry-delay 1 --retry-connrefused -o "$tmp/health" "$base/health" ||
    fail "$1 doesn't answer: $(cat "$tmp/log")"
  grep -qF "\"version\":\"$version\"" "$tmp/health" || fail "/health says $(cat "$tmp/health")"
  grep -qF "\"pid\":$pid," "$tmp/health" || fail "another daemon answered on port $port"
  curl -fsS "$base/openapi.yaml" | cmp - spec.yaml || fail "the daemon serves another spec than spec.yaml"
  page=$(curl -fsS "$base/")
  script=$(sed -nE 's/.*<script[^>]* src="([^"]+)".*/\1/p' <<< "$page" | head -1)
  [ -n "$script" ] || fail "no web UI at /: $page"
  curl -fsS -o /dev/null "$base$script" || fail "the web UI's $script is missing"
  kill "$pid"
  wait "$pid" || fail "$1 failed when it was stopped"
  pid=
  echo "$1: version, /health, spec and web UI are right"
}

case $(uname -s)-$(uname -m) in
  Darwin-arm64) try "$tmp/macos-arm64/ticketer" ;;
  Darwin-x86_64) try "$tmp/macos-amd64/ticketer" ;;
  Linux-aarch64) try "$tmp/linux-arm64/ticketer" ;;
  Linux-x86_64) try "$tmp/linux-amd64/ticketer" ;;
  *) fail "there is no program for this computer" ;;
esac

echo "Ticketer $version is ready to release"
