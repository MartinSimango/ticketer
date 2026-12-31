#!/usr/bin/env bash
# Installs the ticketer program, or upgrades it:
#
#   curl -fsSL https://martinsimango.github.io/ticketer/install.sh | bash
#
# It downloads a release from GitHub, checks it, and puts it in ~/.ticketer/bin.
# Works with the bash 3.2 of macOS.
set -euo pipefail

usage() {
  cat <<'EOF'
Installs the ticketer program in ~/.ticketer/bin, or upgrades it.

Usage: install.sh [options]

  --version <version>  install this version, such as 0.2.0, instead of the latest
  --binary <file>      install this program instead of downloading one
  --no-modify-path     don't add ~/.ticketer/bin to the PATH in your shell's settings
  -h, --help           show this help

With curl, options go after "bash -s --":
  curl -fsSL https://martinsimango.github.io/ticketer/install.sh | bash -s -- --version 0.2.0
EOF
}

fail() {
  echo "ticketer install: $*" >&2
  exit 1
}

tmp="" new=""
cleanup() {
  if [ -n "$tmp" ]; then rm -rf "$tmp"; fi
  if [ -n "$new" ]; then rm -f "$new"; fi
}

# platform prints the part of a release file's name for this computer.
platform() {
  local os arch
  case $(uname -s) in
    Darwin) os=macos ;;
    Linux) os=linux ;;
    *) fail "there is no ticketer for $(uname -s), only for macOS and Linux" ;;
  esac
  case $(uname -m) in
    arm64 | aarch64) arch=arm64 ;;
    x86_64 | amd64) arch=amd64 ;;
    *) fail "there is no ticketer for $(uname -m) processors, only for x86_64 and arm64" ;;
  esac
  # A shell under Rosetta calls Apple silicon x86_64.
  if [ "$os" = macos ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || true)" = 1 ]; then
    arch=arm64
  fi
  echo "$os-$arch"
}

sha256() {
  if command -v sha256sum >/dev/null; then
    sha256sum "$1" | cut -d ' ' -f 1
  elif command -v shasum >/dev/null; then
    shasum -a 256 "$1" | cut -d ' ' -f 1
  else
    fail "sha256sum or shasum is needed to check the download"
  fi
}

# download puts a checked program in $tmp/ticketer. $1 is a version or "".
download() {
  local base file expected
  base=https://github.com/MartinSimango/ticketer/releases
  if [ -n "$1" ]; then base=$base/download/v$1; else base=$base/latest/download; fi
  file=ticketer-$(platform).tar.gz
  command -v curl >/dev/null || fail "curl is needed"
  command -v tar >/dev/null || fail "tar is needed"

  echo "Downloading $file${1:+ of version $1}"
  curl -fsSL --connect-timeout 15 --retry 2 -o "$tmp/checksums.txt" "$base/checksums.txt" ||
    fail "can't download $base/checksums.txt${1:+. Is $1 one of https://github.com/MartinSimango/ticketer/releases ?}"
  curl -fsSL --connect-timeout 15 --retry 2 -o "$tmp/$file" "$base/$file" || fail "can't download $base/$file"
  expected=$(awk -v file="$file" '$2 == file { print $1 }' "$tmp/checksums.txt")
  [ -n "$expected" ] || fail "checksums.txt doesn't have $file. Nothing was installed"
  [ "$(sha256 "$tmp/$file")" = "$expected" ] || fail "$file doesn't match its checksum. Nothing was installed"
  tar -xzf "$tmp/$file" -C "$tmp" ticketer
}

# add_to_path makes new shells find ~/.ticketer/bin.
add_to_path() {
  # shellcheck disable=SC2016 # the shell that reads the line expands it
  local shell file line='export PATH="$HOME/.ticketer/bin:$PATH"'
  shell=$(basename "${SHELL:-sh}")
  case $shell in
    zsh) file=${ZDOTDIR:-$HOME}/.zshrc ;;
    bash)
      file=$HOME/.bashrc
      # Terminals on a Mac start login shells, which read the first of these.
      if [ "$(uname -s)" = Darwin ]; then
        file=$HOME/.bash_profile
        if [ ! -e "$file" ] && [ -e "$HOME/.bash_login" ]; then file=$HOME/.bash_login; fi
        if [ ! -e "$file" ] && [ -e "$HOME/.profile" ]; then file=$HOME/.profile; fi
      fi
      ;;
    fish)
      file=${XDG_CONFIG_HOME:-$HOME/.config}/fish/config.fish
      # shellcheck disable=SC2016
      line='fish_add_path "$HOME/.ticketer/bin"'
      ;;
    *) file= ;;
  esac

  if [ -n "$file" ] && [ -e "$file" ] && grep -Fxq "$line" "$file"; then
    case ":$PATH:" in
      *":$HOME/.ticketer/bin:"*) ;;
      *) echo "Open a new terminal to use it." ;;
    esac
    return
  fi
  case ":$PATH:" in *":$HOME/.ticketer/bin:"*) return ;; esac

  if [ "$1" = yes ] && [ -n "$file" ] && mkdir -p "$(dirname "$file")" 2>/dev/null &&
    printf '\n# ticketer\n%s\n' "$line" 2>/dev/null >> "$file"; then
    echo "Added ~/.ticketer/bin to the PATH in $file. Open a new terminal to use it."
  else
    echo "The folder ~/.ticketer/bin is not on your PATH. Add this line to the settings of your shell${file:+, $file}:"
    echo
    echo "  $line"
  fi
}

# others warns about other programs called ticketer on the PATH.
others() {
  local dir version seen=: IFS=:
  for dir in $PATH; do
    case $seen in *":$dir:"*) continue ;; esac
    seen=$seen$dir:
    if [ -f "$dir/ticketer" ] && [ -x "$dir/ticketer" ] && ! [ "$dir/ticketer" -ef "$1" ]; then
      # It can be any program, so show only what looks like a version.
      version=$("$dir/ticketer" version 2>/dev/null < /dev/null) || version=
      [[ $version =~ ^[0-9A-Za-z.+-]{1,40}$ ]] || version=unknown
      echo
      echo "WARNING: another ticketer is on your PATH: $dir/ticketer (version $version)"
      echo "It can run instead of this one. An old version doesn't see the tickets of the new one,"
      echo "and tries to start a daemon of its own. If you don't need it, remove it:"
      echo
      case $dir in
        /usr/bin | /bin) echo "  with your package manager, since it belongs to a package" ;;
        *) echo "  rm \"$dir/ticketer\"" ;;
      esac
    fi
  done
}

# start_hint says how to start the program $1 in this terminal, where another
# one, or none, can be the first on the PATH.
start_hint() {
  echo
  if [ "$(command -v ticketer || true)" -ef "$1" ]; then
    echo "To start:  ticketer daemon start && ticketer open"
  else
    echo "To start it in this terminal:"
    echo
    # shellcheck disable=SC2016 # the shell that reads the line expands it
    echo '  export PATH="$HOME/.ticketer/bin:$PATH"'
    echo "  ticketer daemon start && ticketer open"
    echo
  fi
  echo "Docs:      https://martinsimango.github.io/ticketer/"
}

# running tells what to do if the daemon still runs another version.
running() {
  local status version
  status=$("$1" daemon status --json 2>/dev/null) || return 0
  version=$(sed -nE 's/.*"version": ?"([^"]*)".*/\1/p' <<< "$status" | head -1)
  if [ -n "$version" ] && [ "$version" != "$2" ]; then
    echo "Ticketer $version is still running. To use the new one: ticketer daemon restart"
  fi
}

main() {
  local version="" binary="" modify_path=yes dir installed
  while [ $# -gt 0 ]; do
    case $1 in
      --version | --binary)
        [ -n "${2:-}" ] || fail "$1 needs a value"
        if [ "$1" = --version ]; then version=${2#v}; else binary=$2; fi
        shift
        ;;
      --no-modify-path) modify_path=no ;;
      -h | --help)
        usage
        exit 0
        ;;
      *) fail "unknown option $1. --help shows them all" ;;
    esac
    shift
  done
  [ -z "$version" ] || [ -z "$binary" ] || fail "use --version or --binary, not both"
  [[ $version =~ ^([0-9]+\.[0-9]+\.[0-9]+)?$ ]] || fail "$version isn't a version, such as 0.2.0"
  [ -z "$binary" ] || [ -f "$binary" ] || fail "there is no file $binary"
  [ -n "${HOME:-}" ] || fail "HOME isn't set"

  trap cleanup EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  if [ -z "$binary" ]; then
    tmp=$(mktemp -d)
    download "$version"
    binary=$tmp/ticketer
  fi

  # A rename replaces a program that is running without disturbing it. Before
  # that, see that this one runs here.
  dir=$HOME/.ticketer/bin
  if [ ! -d "$HOME/.ticketer" ]; then mkdir -m 700 "$HOME/.ticketer"; fi # it holds the tickets too
  mkdir -p "$dir"
  new=$dir/.ticketer.$$
  cp "$binary" "$new"
  chmod 755 "$new"
  installed=$("$new" version) || fail "the program doesn't run on this computer. Nothing was installed"
  mv -f "$new" "$dir/ticketer"
  new=

  echo "Installed Ticketer $installed in ~/.ticketer/bin"
  add_to_path "$modify_path"
  running "$dir/ticketer" "$installed"
  start_hint "$dir/ticketer"
  others "$dir/ticketer" # last, where it is seen
}

# On the last line, so that half a download does nothing.
main "$@"
