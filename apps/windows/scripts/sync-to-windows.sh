#!/usr/bin/env bash
# Copies apps/windows (sources, scripts and the built engine; no bin/obj) to a Windows
# build machine over SSH, into C:\build\postern\apps\windows. Uses tar on both ends
# (Windows 10+ ships bsdtar), so nothing else is needed there.
#
#   apps/windows/scripts/sync-to-windows.sh [ssh-host] [remote-dir]
# Defaults: host atelier-win, dir C:/build/postern.
set -euo pipefail
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
APP="$(cd "$HERE/.." && pwd)"
HOST="${1:-atelier-win}"
DEST="${2:-C:/build/postern}"
ssh "$HOST" "New-Item -ItemType Directory -Force '$DEST/apps/windows' | Out-Null"
COPYFILE_DISABLE=1 tar -C "$APP" --exclude bin --exclude obj --exclude .vs --exclude TestResults -czf - . \
  | ssh "$HOST" "tar -xzf - -C '$DEST/apps/windows'"
echo "synced $APP -> $HOST:$DEST/apps/windows" >&2
