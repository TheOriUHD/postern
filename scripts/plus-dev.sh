#!/usr/bin/env bash
# Run Postern+ locally: the service on http://localhost:8790 with the local
# provisioner (real Hub processes on 127.0.0.1:8800–8899), the log mailer
# (sign-up codes appear in this log), the fake payment provider and the dev clock.
#
# Usage: scripts/plus-dev.sh [--fresh]   (--fresh deletes data/plus-dev first)
# PLUS_DEV_PORT and PLUS_DEV_DATA change the port and the data folder (scripts/plus-e2e.py).
# Builds hub/bin/postern-hub, hub/bin/postern-plus, apps/plus/dist and apps/web/dist when they're missing
# or older than their sources. Hot reload for the portal: pnpm --filter @postern/plus dev
# (http://localhost:5190, proxies to this service).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
DATA="${PLUS_DEV_DATA:-$ROOT/data/plus-dev}"
PORT="${PLUS_DEV_PORT:-8790}"
if [ "${1:-}" = "--fresh" ]; then
  rm -rf "$DATA"
fi

newer() { # newer TARGET DIR...: true if TARGET is missing or a file in DIR is newer
  local t="$1"; shift
  [ ! -e "$t" ] && return 0
  [ -n "$(find "$@" -newer "$t" -type f \( -name '*.go' -o -name '*.ts' -o -name '*.tsx' -o -name '*.css' -o -name 'go.mod' \) -print -quit 2>/dev/null)" ]
}

if newer hub/bin/postern-hub hub/internal hub/cmd/hub hub/go.mod; then
  echo "==> building postern-hub"
  (cd hub && GOWORK=off go build -o bin/postern-hub ./cmd/hub)
fi
if newer hub/bin/postern-plus hub/internal hub/cmd/plus hub/go.mod; then
  echo "==> building postern-plus"
  (cd hub && GOWORK=off go build -o bin/postern-plus ./cmd/plus)
fi
if newer apps/plus/dist/index.html apps/plus/src packages/core/src; then
  echo "==> building the portal"
  pnpm -s --filter @postern/plus build
fi
if newer apps/web/dist/index.html apps/web/src packages/core/src; then
  echo "==> building the web app (served by the local Hubs)"
  pnpm -s --filter @postern/web build
fi

mkdir -p "$DATA"
export POSTERN_PLUS_ENV=development
export POSTERN_PLUS_LISTEN="127.0.0.1:$PORT"
export POSTERN_PLUS_URL="http://localhost:$PORT"
export POSTERN_PLUS_LOCAL_PORTS="${POSTERN_PLUS_LOCAL_PORTS:-8800-8899}"
export POSTERN_PLUS_DATA_DIR="$DATA"
export POSTERN_PLUS_WEB_DIR="$ROOT/apps/plus/dist"
export POSTERN_PLUS_EXTRA_ORIGINS=http://localhost:5190
export POSTERN_PLUS_PROVISIONER=local
export POSTERN_PLUS_HUB_BIN="$ROOT/hub/bin/postern-hub"
export POSTERN_PLUS_LOCAL_HOST=localhost
export POSTERN_PLUS_HUB_RELAY_URL=
export POSTERN_PLUS_HUB_WEB_DIR="$ROOT/apps/web/dist"
export POSTERN_PLUS_MAILER=log
# Free and invite-only, like production; POSTERN_PLUS_BILLING=fake tries the paid flows.
export POSTERN_PLUS_BILLING="${POSTERN_PLUS_BILLING:-off}"
export POSTERN_PLUS_BETA_CODES="${POSTERN_PLUS_BETA_CODES:-DEV-ACCESS}"
export POSTERN_PLUS_LOG_LEVEL="${POSTERN_PLUS_LOG_LEVEL:-info}"
exec "$ROOT/hub/bin/postern-plus" serve
