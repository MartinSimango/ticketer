#!/usr/bin/env bash
# Builds the desktop app of a version, with the program in src-tauri/binaries.
# CI=true keeps Tauri from arranging the DMG's window with AppleScript, which
# opens Finder and needs a permission.
set -euo pipefail
version=$1
shift
cd "$(dirname "$0")/../src-tauri"
CI=true exec pnpm dlx @tauri-apps/cli@2.12.3 build --config "{\"version\":\"$version\"}" "$@"
