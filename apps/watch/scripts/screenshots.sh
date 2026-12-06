#!/bin/bash
# Builds the watch app for the simulator (no signing: ad-hoc), installs it on watch simulators and
# takes a screenshot of every screen against the dev Hub from scripts/dev-hub.sh.
#
#   apps/watch/scripts/dev-hub.sh start
#   apps/watch/scripts/screenshots.sh [simulator-udid …]      default: build/sims.txt
#
# Screenshots: build/screenshots/<size>-<screen>.png
set -euo pipefail

here="$(cd "$(dirname "$0")/.." && pwd)"
cd "$here"
# shellcheck disable=SC1091
source build/dev-hub.env
sims=("$@")
[ ${#sims[@]} -eq 0 ] && read -r -a sims < build/sims.txt
shots="$here/build/screenshots"
mkdir -p "$shots"
bundle=app.postern.watchkitapp

xcodegen -q
xcodebuild -project PosternWatch.xcodeproj -scheme PosternWatch -configuration Debug \
  -destination 'generic/platform=watchOS Simulator' -derivedDataPath build/DerivedData \
  CODE_SIGN_IDENTITY=- CODE_SIGNING_REQUIRED=YES CODE_SIGN_STYLE=Manual DEVELOPMENT_TEAM= build -quiet
app="build/DerivedData/Build/Products/Debug-watchsimulator/PosternWatch.app"

shot() { # udid name screen [offline]
  local udid=$1 name=$2 screen=$3 offline=${4:-0}
  xcrun simctl terminate "$udid" "$bundle" >/dev/null 2>&1 || true
  SIMCTL_CHILD_POSTERN_DEV_HUB_URL="$POSTERN_DEV_HUB_URL" \
  SIMCTL_CHILD_POSTERN_DEV_HUB_TOKEN="$POSTERN_DEV_HUB_TOKEN" \
  SIMCTL_CHILD_POSTERN_DEV_DEVICE_ID="$POSTERN_DEV_DEVICE_ID" \
  SIMCTL_CHILD_POSTERN_DEV_SCREEN="$screen" \
  SIMCTL_CHILD_POSTERN_DEV_OFFLINE="$offline" \
  SIMCTL_CHILD_POSTERN_DEV_SCROLL="${SCROLL:-}" \
    xcrun simctl launch "$udid" "$bundle" >/dev/null
  sleep "${WAIT:-6}"
  xcrun simctl io "$udid" screenshot --type=png "$shots/$name.png" >/dev/null 2>&1
  echo "  $name.png"
}

for udid in "${sims[@]}"; do
  size="$(xcrun simctl list devices | grep "$udid" | sed -E 's/.*\(([0-9]+mm)\).*/\1/; s/.*Postern Watch ([0-9]+mm).*/\1/' | head -1)"
  echo "$udid ($size)"
  xcrun simctl install "$udid" "$app"
  xcrun simctl status_bar "$udid" override --time "9:41" >/dev/null 2>&1 || true
  shot "$udid" "$size-1-inbox" inbox
  shot "$udid" "$size-2-conversation" conversation:0
  SCROLL=end shot "$udid" "$size-3-conversation-end" conversation:${LONG_ROW:-0}
  shot "$udid" "$size-4-actions" actions:0
  shot "$udid" "$size-5-snooze" snooze:0
  shot "$udid" "$size-6-reply" reply:0
  shot "$udid" "$size-7-search" "search:${SEARCH:-GitForge}"
  shot "$udid" "$size-8-offline" inbox 1
  shot "$udid" "$size-9-setup" setup
done
