#!/usr/bin/env bash
# Tests install.sh in temporary home directories, with stand-ins for curl, uname
# and the program. Downloads nothing.
# shellcheck disable=SC2016 # the lines for the PATH are compared as they are
set -euo pipefail
script=$(cd "$(dirname "$0")/.." && pwd)/install.sh
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

fail() {
  echo "FAILED: $name: $*" >&2
  sed 's/^/  | /' "$tmp/out" >&2
  exit 1
}
says() { grep -qF -- "$1" "$tmp/out" || fail "it doesn't say: $1"; }
silent() { if grep -qF -- "$1" "$tmp/out"; then fail "it says: $1"; fi; }

# The stand-ins. A release is a directory, and curl copies from it.
mkdir "$tmp/bin" "$tmp/releases"
cat > "$tmp/bin/uname" <<'EOF'
#!/bin/sh
case $1 in -s) echo "$OS" ;; -m) echo "$ARCH" ;; esac
EOF
cat > "$tmp/bin/sysctl" <<'EOF'
#!/bin/sh
echo "${ROSETTA:-0}"
EOF
cat > "$tmp/bin/curl" <<'EOF'
#!/bin/sh
while [ $# -gt 1 ]; do
  if [ "$1" = -o ]; then out=$2; fi
  shift
done
echo "$1" >> "$RELEASES/requests"
cp "$RELEASES/${1#https://github.com/MartinSimango/ticketer/releases/}" "$out" 2>/dev/null || exit 22
EOF
chmod +x "$tmp/bin/"*

# program <file> <version>: a ticketer that knows its version and the daemon's,
# which is in the file daemon. Before 0.7.0 there was no --version. A restart
# starts this version, or AT_LOGIN if that is set, or fails if BROKEN is.
program() {
  cat > "$1" <<EOF
#!/bin/sh
daemon=\$HOME/daemon
case "$2 \$*" in
  0.[1-6].*" --version") echo "unknown flag: --version" >&2; exit 2 ;;
  *" --version") echo $2 ;;
  0.[1-6].*" version") echo $2 ;;
  *" version") echo "Command:  $2"; echo "Daemon:   not running" ;;
  *" daemon status --json")
    if [ ! -e "\$daemon" ]; then exit 4; fi
    echo "{\"state\":\"running\",\"version\":\"\$(cat "\$daemon")\",\"cli_version\":\"$2\"}" ;;
  *" daemon restart")
    echo restart >> "\$HOME/restarts"
    if [ -n "\$BROKEN" ]; then rm "\$daemon"; echo "ticketer: the disk is full" >&2; exit 1; fi
    echo "\${AT_LOGIN:-$2}" > "\$daemon"
    echo "Ticketer is running at" ;;
  *) exit 2 ;;
esac
EOF
  chmod +x "$1"
}
# release <directory> <version>
release() {
  local platform
  mkdir -p "$tmp/releases/$1" "$tmp/pack"
  program "$tmp/pack/ticketer" "$2"
  for platform in macos-arm64 macos-amd64 linux-arm64 linux-amd64; do
    echo "$platform" > "$tmp/pack/THIRD_PARTY_LICENSES.txt"
    tar -czf "$tmp/releases/$1/ticketer-$platform.tar.gz" -C "$tmp/pack" ticketer THIRD_PARTY_LICENSES.txt
  done
  (cd "$tmp/releases/$1" && if command -v sha256sum >/dev/null; then sha256sum ./*.gz; else shasum -a 256 ./*.gz; fi |
    sed 's|\./||' > checksums.txt)
}
release latest/download 0.7.0
release download/v0.2.0 0.2.0
release download/v0.6.0 0.6.0

# start <name>: a new home directory, whose name has a space.
start() {
  name=$1
  home=$tmp/home/$(tr -c 'a-z0-9\n' - <<< "$1") && home="$home dir"
  mkdir -p "$home"
  installed=$home/.ticketer/bin/ticketer
  rm -f "$tmp/releases/requests"
  OS=Darwin ARCH=arm64 ROSETTA=0 LOGIN_SHELL=/bin/zsh AT_LOGIN='' BROKEN='' EXTRA=''
}
# run [options]: as with curl | bash.
run() {
  env -i HOME="$home" SHELL="$LOGIN_SHELL" PATH="$tmp/bin:$EXTRA/usr/bin:/bin" TMPDIR="$tmp" OS="$OS" ARCH="$ARCH" \
    ROSETTA="$ROSETTA" RELEASES="$tmp/releases" AT_LOGIN="$AT_LOGIN" BROKEN="$BROKEN" bash -s -- "$@" < "$script" > "$tmp/out" 2>&1
}
has() { [ "$("$installed" --version 2>/dev/null || "$installed" version)" = "$1" ] || fail "it installed another version than $1"; }
nothing() { [ ! -e "$installed" ] || fail "it installed something"; }
no_leftovers() {
  [ "$(ls -A "$home/.ticketer/bin")" = ticketer ] || fail "left in bin: $(ls -A "$home/.ticketer/bin")"
  ! ls -d "$tmp"/tmp.* 2>/dev/null || fail "left a temporary directory"
}
posix='export PATH="$HOME/.ticketer/bin:$PATH"'

start "each system"
for system in "Darwin arm64 0 macos-arm64" "Darwin x86_64 0 macos-amd64" "Darwin x86_64 1 macos-arm64" \
  "Linux aarch64 0 linux-arm64" "Linux x86_64 0 linux-amd64"; do
  read -r OS ARCH ROSETTA want <<< "$system"
  rm -rf "$home/.ticketer" "$tmp/releases/requests"
  run || fail "$system"
  grep -qx ".*/latest/download/ticketer-$want.tar.gz" "$tmp/releases/requests" || fail "$system: it asked for $(cat "$tmp/releases/requests")"
  has 0.7.0
done

start "another system"
OS=FreeBSD
if run; then fail "it worked"; fi
says "no ticketer for FreeBSD"
OS=Linux ARCH=riscv64
if run; then fail "it worked"; fi
says "no ticketer for riscv64"
nothing

start "a first time, and again"
printf 'alias x=y' > "$home/.zshrc" # without a newline
run || fail "exit $?"
says "Installed Ticketer 0.7.0"
says "Open a new terminal"
[ "$(cat "$home/.zshrc")" = "alias x=y
# ticketer
$posix" ] || fail ".zshrc is: $(cat "$home/.zshrc")"
[ -z "$(find "$home/.ticketer" -maxdepth 0 -perm +077 2>/dev/null || find "$home/.ticketer" -maxdepth 0 -perm /077)" ] || fail "others can read ~/.ticketer"
no_leftovers
[ "$(HOME=$home PATH=/usr/bin:/bin bash -c 'eval "$(tail -1 "$HOME/.zshrc")"; command -v ticketer')" = "$installed" ] || fail "the PATH line doesn't work"
echo tickets > "$home/.ticketer/ticketer.db"
run --version v0.2.0 || fail "exit $?"
has 0.2.0
grep -q '/download/v0.2.0/checksums.txt' "$tmp/releases/requests" || fail "it didn't ask for 0.2.0"
[ "$(grep -cFx "$posix" "$home/.zshrc")" = 1 ] || fail "it added the line again"
[ "$(cat "$home/.ticketer/ticketer.db")" = tickets ] || fail "it changed the database"
no_leftovers

start "a wrong checksum"
run || fail "exit $?"
release bad 0.4.0
mv "$tmp/releases/latest" "$tmp/releases/good" && mkdir -p "$tmp/releases/latest"
mv "$tmp/releases/bad" "$tmp/releases/latest/download"
echo x >> "$tmp/releases/latest/download/ticketer-macos-arm64.tar.gz"
if run; then fail "it worked"; fi
says "doesn't match its checksum"
has 0.7.0
no_leftovers
: > "$tmp/releases/latest/download/checksums.txt"
if run; then fail "it worked"; fi
says "checksums.txt doesn't have"
has 0.7.0
rm -rf "$tmp/releases/latest" && mv "$tmp/releases/good" "$tmp/releases/latest"

start "a version that isn't there"
if run --version 9.9.9; then fail "it worked"; fi
says "Is 9.9.9 one of"
if run --version ../x; then fail "it worked"; fi
says "isn't a version"
nothing

start "half of the script"
head -c "$(($(wc -c < "$script") - 10))" "$script" > "$tmp/half"
HOME=$home bash "$tmp/half" > "$tmp/out" 2>&1 || true
[ -z "$(ls -A "$home")" ] || fail "it did something"

start "shells"
for case in "/bin/bash Darwin .bash_profile" "/bin/bash Linux .bashrc" "/usr/bin/fish Linux .config/fish/config.fish"; do
  read -r LOGIN_SHELL OS file <<< "$case"
  run || fail "exit $?"
  run || fail "exit $?"
  [ "$(grep -c '.ticketer/bin' "$home/$file")" = 1 ] || fail "$file is: $(cat "$home/$file")"
done
grep -qFx 'fish_add_path "$HOME/.ticketer/bin"' "$home/.config/fish/config.fish" || fail "the line for fish is wrong"
start "a Mac with only .profile"
LOGIN_SHELL=/bin/bash
touch "$home/.profile"
run || fail "exit $?"
grep -qFx "$posix" "$home/.profile" || fail "it isn't in .profile"
[ ! -e "$home/.bash_profile" ] || fail ".bash_profile would hide .profile"

start "an unknown shell"
LOGIN_SHELL=/bin/tcsh
run || fail "exit $?"
says "$posix"
[ "$(ls -A "$home")" = .ticketer ] || fail "it wrote more than .ticketer"

start "no-modify-path"
run --no-modify-path || fail "exit $?"
says "$posix"
[ ! -e "$home/.zshrc" ] || fail "it wrote .zshrc"

start "settings that can't be written"
touch "$home/.zshrc" && chmod 400 "$home/.zshrc"
if [ "$(id -u)" != 0 ]; then
  run || fail "exit $?"
  says "$posix"
  has 0.7.0
fi

start "on the PATH already"
EXTRA=$home/.ticketer/bin:
run || fail "exit $?"
silent "PATH"
silent "new terminal"
says "To start:  ticketer daemon start"

start "a program from a file"
program "$tmp/my ticketer" 1.2.3-dirty
run --binary "$tmp/my ticketer" || fail "exit $?"
has 1.2.3-dirty
[ -e "$tmp/my ticketer" ] || fail "it moved the file"
[ ! -e "$tmp/releases/requests" ] || fail "it downloaded something"
echo "not a program" > "$tmp/broken"
if run --binary "$tmp/broken"; then fail "it worked"; fi
says "doesn't run on this computer"
has 1.2.3-dirty
no_leftovers
if run --binary "$tmp/none"; then fail "it worked"; fi
says "there is no file"

start "another ticketer"
mkdir "$home/go"
program "$home/go/ticketer" 0.1.0
EXTRA=$home/go:
run || fail "exit $?"
says "another ticketer is on your PATH: $home/go/ticketer (version 0.1.0)"
[ "$(tail -1 "$tmp/out")" = "  rm \"$home/go/ticketer\"" ] || fail "the warning isn't last"
says '  export PATH="$HOME/.ticketer/bin:$PATH"'
[ -e "$home/go/ticketer" ] || fail "it deleted it"
EXTRA=$home/go:$home/go:$home/.ticketer/bin: # twice, and before the new one
run || fail "exit $?"
[ "$(grep -c WARNING "$tmp/out")" = 1 ] || fail "it doesn't warn once"
says "To start it in this terminal"
EXTRA=$home/.ticketer/bin:$home/go:
run || fail "exit $?"
says WARNING
says "To start:  ticketer daemon start"
# Any program can have this name.
printf '#!/bin/sh\ncat\nprintf "\\033[31mhello\\n"\nexit 1\n' > "$home/go/ticketer"
run || fail "exit $?"
says "$home/go/ticketer (version unknown)"
silent hello

start "a daemon that runs"
# daemon <before> <restarts> <after> [options]: installs while a daemon runs.
daemon() {
  local before=$1 restarts=$2 after=$3
  shift 3
  : > "$home/restarts"
  echo "$before" > "$home/daemon"
  run "$@" || fail "exit $?"
  [ "$(grep -c . "$home/restarts")" = "$restarts" ] || fail "it restarted $before: $(cat "$home/restarts")"
  [ "$(cat "$home/daemon")" = "$after" ] || fail "$before became $(cat "$home/daemon"), not $after"
}
for before in 0.1.0 0.6.0 0.6.10 v0.5.0-test 0.7.0-3-gabcdef; do
  daemon "$before" 1 0.7.0
  says "since $before is still running"
  says "Ticketer 0.7.0 is running now"
  silent WARNING
done
daemon 0.7.0 0 0.7.0
silent "running"
daemon 0.6.0 0 0.6.0 --no-restart
says "Ticketer 0.6.0 is still running. To use 0.7.0: ticketer daemon restart"
for before in 0.7.1 0.10.0 1.0.0 dev; do # newer, or nobody knows
  daemon "$before" 0 "$before"
  says "Ticketer $before is still running. To use 0.7.0: ticketer daemon restart"
done
daemon 0.2.0 1 0.6.0 --version 0.6.0 # without --version
has 0.6.0
says "Ticketer 0.6.0 is running now"
daemon 0.6.0 0 0.6.0 --version 0.2.0
says "Ticketer 0.6.0 is still running"

start "a daemon that another program starts at login"
AT_LOGIN=0.5.0
daemon 0.5.0 1 0.5.0
says "WARNING: Ticketer 0.5.0 is running, not 0.7.0"
says "ticketer daemon install"

start "a daemon that can't be restarted"
BROKEN=1
echo 0.6.0 > "$home/daemon"
run || fail "exit $?"
has 0.7.0
says "ticketer: the disk is full"
says "WARNING: Ticketer 0.7.0 is installed, but couldn't be restarted"

start "no daemon"
run || fail "exit $?"
[ ! -e "$home/restarts" ] || fail "it started one"
silent "running"

start "options"
run --help || fail "exit $?"
says "--no-modify-path"
says "--no-restart"
if run --nonsense; then fail "it worked"; fi
says "unknown option --nonsense"
if run --version; then fail "it worked"; fi
says "needs a value"
if run --version 0.2.0 --binary "$script"; then fail "it worked"; fi
says "not both"
nothing

echo "install.sh: all tests passed"
