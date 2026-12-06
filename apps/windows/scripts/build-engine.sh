#!/usr/bin/env bash
# Builds the Windows app's mail engine: the Hub binary (`postern-hub engine …` is its
# client mode, docs/dev/DIRECT-MODE.md §9), cross-compiled for Windows into
# apps/windows/engine/postern-hub.exe, where the app project picks it up.
#
# Usage:
#   apps/windows/scripts/build-engine.sh            # windows/amd64
#   apps/windows/scripts/build-engine.sh arm64      # windows/arm64
#   apps/windows/scripts/build-engine.sh --devmail  # also devmail.exe (fake mail server, development only)
#
# The engine does not need the embedded web app (--skip-web): the Windows app draws its own UI.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$HERE/../../.." && pwd)"
ARCH=amd64
DEVMAIL=0
for a in "$@"; do
  case "$a" in
    amd64 | arm64) ARCH="$a" ;;
    --devmail) DEVMAIL=1 ;;
    *) echo "usage: $0 [amd64|arm64] [--devmail]" >&2; exit 2 ;;
  esac
done

"$ROOT/scripts/build-hub.sh" --skip-web --target "windows/$ARCH" --out apps/windows/engine --name postern-hub
if [ "$DEVMAIL" -eq 1 ]; then
  echo "build-engine: devmail windows/$ARCH" >&2
  (cd "$ROOT/hub" && CGO_ENABLED=0 GOOS=windows GOARCH="$ARCH" go build -trimpath -o "$ROOT/apps/windows/engine/devmail.exe" ./cmd/devmail)
fi
