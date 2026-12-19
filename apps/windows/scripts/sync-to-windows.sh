#!/usr/bin/env bash
# Copies apps/windows (sources, scripts and the built engine; no bin/obj) to a Windows build
# machine over SSH, into <dir>\apps\windows, and the shared compose fixtures (tests/compose-html,
# which the Core tests read) into <dir>\tests\compose-html. With --with-hub it also copies hub/ (the engine's Go
# sources, without hub/bin) to <dir>\hub, which scripts/package.ps1 builds the engine from.
# Uses tar on both ends (Windows 10+ ships bsdtar), so nothing else is needed there.
#
#   apps/windows/scripts/sync-to-windows.sh [--with-hub] [ssh-host] [remote-dir]
# Defaults: host atelier-win, dir C:/build/postern.
set -euo pipefail
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
APP="$(cd "$HERE/.." && pwd)"
ROOT="$(cd "$APP/../.." && pwd)"
WITH_HUB=0
ARGS=()
for a in "$@"; do
  case "$a" in
    --with-hub) WITH_HUB=1 ;;
    *) ARGS+=("$a") ;;
  esac
done
HOST="${ARGS[0]:-atelier-win}"
DEST="${ARGS[1]:-C:/build/postern}"
ssh "$HOST" "New-Item -ItemType Directory -Force '$DEST/apps/windows' | Out-Null"
COPYFILE_DISABLE=1 tar -C "$APP" --exclude bin --exclude obj --exclude .vs --exclude TestResults --exclude build/package -czf - . \
  | ssh "$HOST" "tar -xzf - -C '$DEST/apps/windows'"
echo "synced $APP -> $HOST:$DEST/apps/windows" >&2
ssh "$HOST" "New-Item -ItemType Directory -Force '$DEST/tests/compose-html' | Out-Null"
COPYFILE_DISABLE=1 tar -C "$ROOT/tests/compose-html" -czf - . | ssh "$HOST" "tar -xzf - -C '$DEST/tests/compose-html'"
if [ "$WITH_HUB" -eq 1 ]; then
  ssh "$HOST" "New-Item -ItemType Directory -Force '$DEST/hub' | Out-Null"
  COPYFILE_DISABLE=1 tar -C "$ROOT/hub" --exclude ./bin -czf - . | ssh "$HOST" "tar -xzf - -C '$DEST/hub'"
  echo "synced $ROOT/hub -> $HOST:$DEST/hub" >&2
fi
