#!/usr/bin/env bash
# Installs the .deb in dist on this computer, starts the app on a virtual screen,
# and checks that it shows the web UI of its own daemon. Then installs the
# packages in containers of other distributions. For a computer that is thrown
# away, with Ubuntu and Docker. The picture is in screenshots/.
set -euo pipefail
version=$1
cd "$(dirname "$0")/.."
arch=$(uname -m) deb=arm64
if [ "$arch" = x86_64 ]; then deb=amd64; fi

fail() {
  echo "release check: $*" >&2
  exit 1
}

# others: in the containers, that all it needs is there. In the background, since
# they take a while.
others() {
  local try="[ \"\$(ticketer --version)\" = $version ] && ldd /usr/bin/ticketer-desktop > /tmp/needs && ! grep 'not found' /tmp/needs"
  local run=(docker run --rm -v "$PWD/dist:/dist:ro")
  "${run[@]}" debian:12 sh -ec "apt-get -qq update && apt-get -qq install -y /dist/ticketer-linux-$deb.deb >/dev/null && $try"
  "${run[@]}" fedora:43 sh -ec "dnf -q -y install /dist/ticketer-linux-$arch.rpm >/dev/null && $try"
  "${run[@]}" opensuse/tumbleweed sh -ec "zypper -q -n install --allow-unsigned-rpm /dist/ticketer-linux-$arch.rpm >/dev/null && $try"
}
others > others.log 2>&1 &
others=$!

sudo apt-get -qq update
sudo apt-get -qq install -y desktop-file-utils xvfb imagemagick "./dist/ticketer-linux-$deb.deb" > /dev/null
[ "$(command -v ticketer)" = /usr/bin/ticketer ] || fail "the ticketer command is $(command -v ticketer)"
[ "$(ticketer --version)" = "$version" ] || fail "the package has version $(ticketer --version)"
desktop-file-validate /usr/share/applications/Ticketer.desktop

tmp=$(mktemp -d)
export HOME=$tmp TICKETER_DATA_DIR=$tmp/data TICKETER_CONFIG_DIR=$tmp/config DISPLAY=:77
export TICKETER_PORT=$((20000 + RANDOM % 20000))
Xvfb :77 -screen 0 1280x860x24 > /dev/null 2>&1 &
xvfb=$!
mkdir -p screenshots
cleanup() {
  import -window root "screenshots/linux-$deb.png" || true
  kill "${app:-}" 2> /dev/null || true
  ticketer daemon stop > /dev/null 2>&1 || true
  kill "$xvfb" "$others" 2> /dev/null || true
}
trap cleanup EXIT

ticketer daemon start
ticketer project create WEB "Web App"
ticketer ticket create WEB "Installed on Linux" --status todo
: > "$tmp/app.log"
before=$(wc -l < "$TICKETER_DATA_DIR/logs/ticketer.log")
ticketer-desktop > "$tmp/app.log" 2>&1 &
app=$!
# The web UI asks for the columns once it runs in the app's window.
asked() {
  tail -n "+$((before + 1))" "$TICKETER_DATA_DIR/logs/ticketer.log" > "$tmp/new.log"
  grep -qF 'projects/{project}/columns' "$tmp/new.log"
}
for _ in $(seq 60); do
  if asked; then break; fi
  kill -0 "$app" || fail "the app has quit: $(cat "$tmp/app.log")"
  sleep 1
done
asked || fail "the app doesn't show the web UI: $(cat "$tmp/app.log")"
sleep 3 # for the picture
echo "The app from the .deb shows the web UI"

if ! wait "$others"; then
  cat others.log
  fail "a package doesn't work on another distribution"
fi
echo "The packages work on Debian, Fedora and openSUSE"
