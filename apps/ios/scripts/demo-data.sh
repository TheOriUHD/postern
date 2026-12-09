#!/usr/bin/env bash
# Regenerates apps/ios/Resources/demo.json from the shared demo mail (demo-data.ts).
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
"$ROOT/node_modules/.bin/esbuild" "$ROOT/apps/ios/scripts/demo-data.ts" --bundle --platform=node --format=esm --log-level=warning --outfile="$TMP/demo-data.mjs"
node "$TMP/demo-data.mjs" "$ROOT/apps/ios/Resources/demo.json"
