#!/bin/bash
# App Store pictures of the Mac app, in the background: it never takes the screen or the mouse.
#   scripts/store-shots/mac.sh            builds the capture copy (app.postern.shots), then takes all
#   SKIP_BUILD=1 scripts/store-shots/mac.sh
# Writes apps/mac/store/raw/; then run scripts/store-frames.py. Screen Recording must be allowed for the terminal.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd); root=$(cd "$here/../.." && pwd); cd "$root/apps/mac"
out="$root/apps/mac/store/raw"; tmp=$(mktemp -d); mkdir -p "$out"
app="$PWD/build/DerivedData-shots/Build/Products/Debug/Postern.app"; bin="$app/Contents/MacOS/Postern"
data="$HOME/Library/Containers/app.postern.shots/Data"; log="$data/tmp/devscript.log"
stop() { pkill -f "$bin" || true; }
trap 'stop; rm -rf "$tmp"' EXIT
if [ -z "${SKIP_BUILD:-}" ]; then
  xcodebuild -quiet -project Postern.xcodeproj -scheme Postern -configuration Debug -destination 'platform=macOS,arch=arm64' \
    -derivedDataPath build/DerivedData-shots ONLY_ACTIVE_ARCH=YES POSTERN_APP_ID=app.postern.shots \
    CODE_SIGN_IDENTITY=- CODE_SIGN_STYLE=Manual DEVELOPMENT_TEAM= PROVISIONING_PROFILE_SPECIFIER= build
fi
swiftc -o "$tmp/window-id" "$here/window-id.swift"

# shoot <light|dark> <WxH> <POSTERN_DEV_SCRIPT steps>: a picture at every "shot <name>" step
shoot() {
  stop; sleep 1.5; mkdir -p "$data/tmp"; python3 "$here/demo.py" "$data/demo.json"; rm -f "$log"
  open -g -n "$app" --env POSTERN_DEV_DEMO="$data/demo.json" --env POSTERN_DEV_WINDOW="$2" --env POSTERN_DEV_APPEARANCE="$1" \
    --env POSTERN_DEV_LOG="$log" --env POSTERN_DEV_ACTIVE=1 --env POSTERN_DEV_NO_NOTIFICATION_PROMPT=1 --env "POSTERN_DEV_SCRIPT=$3" \
    --args -AppleShowScrollBars WhenScrolling -ApplePersistenceIgnoreState YES -AppleLanguages '(en-US)' -AppleLocale en_US
  local taken=0 n name window end=$(( $(date +%s) + 60 ))
  while [ "$(date +%s)" -lt $end ]; do
    n=$(grep -c SHOT "$log" 2>/dev/null || true)
    if [ "${n:-0}" -gt $taken ]; then
      taken=$((taken + 1)); name=$(grep SHOT "$log" | sed -n "${taken}s/.*SHOT //p"); sleep 1.2
      window=$("$tmp/window-id" "$(pgrep -f "$bin")" | sort -k3 -n | tail -1 | cut -d' ' -f1)
      screencapture -x -o -l"$window" "$out/$name.png"; echo "$name"
    fi
    if grep -q ' done$' "$log" 2>/dev/null && [ "$(grep -c SHOT "$log")" -eq $taken ]; then break; fi
    sleep 0.2
  done
  if grep -E 'unknown|failed' "$log"; then exit 1; fi
}

shoot light 1280x827 "wait 7; open 0; wait 2; shot store-1-inbox; open 14; wait 3; shot store-3-news; open 6; wait 2; shot store-4-invite; wait 2"
shoot light 1440x930 "wait 7; open 0; wait 2; replybox Hi Priya, I've read all three. The retention numbers change my bet for Q4, so I'll bring a new one on Thursday.; wait 2; shot store-2-reply; wait 2"
shoot dark 1280x827 "wait 7; open 0; wait 2; shot store-5-dark; wait 2"
