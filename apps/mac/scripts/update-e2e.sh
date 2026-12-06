#!/usr/bin/env bash
# End-to-end test of the Mac self-updater against a local feed (docs/dev/UPDATES.md).
#
#   apps/mac/scripts/update-e2e.sh [<packages dir>]
#
# Uses two signed test copies, Postern-0.9.0-test.1-mac.zip and Postern-0.9.0-test.2-mac.zip
# (built with `scripts/package.sh <version> <dir> --test --skip-engine` when they aren't in the
# folder yet). They have their own bundle id (app.postern.updatetest), so they never touch the
# real app's preferences, data or sign-in, and they are installed into a temporary folder, never
# /Applications. The feed is signed with the release key (~/.postern-release/update-signing.key,
# or POSTERN_UPDATE_KEY_PEM); nothing is uploaded anywhere.
#
# Four runs of test.1, each against a feed served by `python3 -m http.server`:
#   1. the manifest's sha512 was changed (the signature no longer matches): refused before any download
#   2. the package was changed after signing (same size, other bytes): downloaded, refused by its sha512
#   3. a correct feed: downloaded, checked, and installed by the Restart action (the test hook
#      POSTERN_UPDATE_TEST_RESTART=1 presses it); test.2 must then run from the same place.
#   4. test.1 run from its mounted disk image (read-only): it must offer the disk image instead.
set -euo pipefail

MAC_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PKG="${1:-$MAC_DIR/build/update-e2e-packages}"
V1=0.9.0-test.1 V2=0.9.0-test.2
ID=app.postern.updatetest
PORT="${POSTERN_E2E_PORT:-8765}"
KEY="${POSTERN_UPDATE_KEY_FILE:-$HOME/.postern-release/update-signing.key}"
TMP="$(mktemp -d "${TMPDIR:-/tmp}/postern-update-e2e.XXXXXX")"
TMP="$(cd "$TMP" && pwd -P)" # the real path, as the processes' command lines show it
APP="$TMP/Applications/Postern.app"
LOG="$TMP/updater.log"
PASS=0 FAILS=0
SERVER_PID=""

ok() { echo "  PASS  $*"; PASS=$((PASS + 1)); }
bad() { echo "  FAIL  $*"; FAILS=$((FAILS + 1)); }
app_pids() { pgrep -f "$APP/Contents/MacOS/Postern" || true; }
stop_app() { local p; for p in $(app_pids); do kill "$p" 2> /dev/null || true; done; sleep 1; }
stop_server() {
  if [ -n "$SERVER_PID" ]; then kill "$SERVER_PID" 2> /dev/null || true; wait "$SERVER_PID" 2> /dev/null || true; fi
  SERVER_PID=""
}
cleanup() {
  stop_app
  stop_server
  /System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -u "$APP" 2> /dev/null || true
  defaults delete "$ID" 2> /dev/null || true
  rm -f "$HOME/Library/Preferences/$ID.plist"
  rm -rf "$HOME/Library/Caches/$ID" "$HOME/Library/Saved Application State/$ID.savedState" "$HOME/Library/HTTPStorages/$ID" "$HOME/Library/WebKit/$ID"
  if [ "${KEEP:-0}" = 1 ]; then echo "kept $TMP"; else rm -rf "$TMP"; fi
}
trap cleanup EXIT

# --- the packages ----------------------------------------------------------------------------
for v in $V1 $V2; do
  [ -f "$PKG/Postern-$v-mac.zip" ] && [ -f "$PKG/Postern-$v.dmg" ] || "$MAC_DIR/scripts/package.sh" "$v" "$PKG" --test --skip-engine
done

# --- signing (the same message the release tooling signs) ------------------------------------
if [ -n "${POSTERN_UPDATE_KEY_PEM:-}" ]; then printf '%s\n' "$POSTERN_UPDATE_KEY_PEM" > "$TMP/key.pem"; KEY="$TMP/key.pem"; fi
[ -f "$KEY" ] || { echo "error: no signing key at $KEY" >&2; exit 1; }
cat > "$TMP/sign.swift" << 'EOF'
import CryptoKit
import Foundation
let a = CommandLine.arguments // <pem> <file name> <sha512 base64>
let pem = try! String(contentsOfFile: a[1], encoding: .utf8)
let der = Data(base64Encoded: pem.split(separator: "\n").filter { !$0.hasPrefix("-----") }.joined())!
let key = try! Curve25519.Signing.PrivateKey(rawRepresentation: der.suffix(32)) // PKCS#8 Ed25519: the seed is last
print(try! key.signature(for: Data("postern-update:v1\n\(a[2])\n\(a[3])".utf8)).base64EncodedString())
EOF
swiftc -O -o "$TMP/sign" "$TMP/sign.swift" 2> /dev/null
sha512() { openssl dgst -sha512 -binary "$1" | base64; }

# make_feed <dir> <zip to serve> <sha512 in manifest> <sha512 signed>
make_feed() {
  local dir="$1" zip="$2" manifest_sha="$3" signed_sha="$4" name="Postern-$V2-mac.zip"
  mkdir -p "$dir/beta/$V2"
  cp "$zip" "$dir/beta/$V2/$name"
  local sig size
  sig=$("$TMP/sign" "$KEY" "$name" "$signed_sha")
  size=$(stat -f %z "$dir/beta/$V2/$name")
  # The disk image, for a copy that can't replace itself (a symlink: it is only listed, not changed).
  local dmg="Postern-$V2.dmg" dsha dsig dsize
  ln -sf "$PKG/$dmg" "$dir/beta/$V2/$dmg"
  dsha=$(sha512 "$PKG/$dmg"); dsig=$("$TMP/sign" "$KEY" "$dmg" "$dsha"); dsize=$(stat -f %z "$PKG/$dmg")
  cat > "$dir/beta/latest.json" << EOF
{
  "schema": 1,
  "version": "$V2",
  "date": "$(date -u +%Y-%m-%dT%H:%M:%SZ)",
  "notes": "https://postern.theoriginuhd.de/changelog/",
  "files": {
    "macos-universal-zip": { "file": "$V2/$name", "size": $size, "sha512": "$manifest_sha", "sig": "$sig" },
    "macos-universal-dmg": { "file": "$V2/$dmg", "size": $dsize, "sha512": "$dsha", "sig": "$dsig" },
    "hub-image": { "image": "ghcr.io/theoriuhd/postern-hub", "tag": "$V2" }
  }
}
EOF
}

serve() { # <dir>
  stop_server
  python3 -m http.server "$PORT" --bind 127.0.0.1 --directory "$1" > "$1.access.log" 2>&1 &
  SERVER_PID=$!
  for _ in $(seq 1 50); do curl -fs "http://127.0.0.1:$PORT/beta/latest.json" > /dev/null && return; sleep 0.1; done
  echo "error: the feed server didn't start" >&2; exit 1
}

install_v1() {
  rm -rf "$TMP/Applications"
  mkdir -p "$TMP/Applications"
  ditto -x -k "$PKG/Postern-$V1-mac.zip" "$TMP/Applications"
  defaults delete "$ID" 2> /dev/null || true
  rm -rf "$HOME/Library/Caches/$ID"
}

launch() { # extra env…
  : > "$LOG"
  open -g -n -a "$APP" --env POSTERN_UPDATE_FEED="http://127.0.0.1:$PORT" --env POSTERN_UPDATE_LOG="$LOG" "$@"
}

wait_log() { # <pattern> <seconds>
  local i
  for i in $(seq 1 $(($2 * 2))); do grep -q "$1" "$LOG" 2> /dev/null && return 0; sleep 0.5; done
  return 1
}

version_of() { /usr/libexec/PlistBuddy -c 'Print PosternVersion' "$APP/Contents/Info.plist" 2> /dev/null || echo "?"; }

GOOD_ZIP="$PKG/Postern-$V2-mac.zip"
GOOD_SHA=$(sha512 "$GOOD_ZIP")

# --- 1. signature doesn't match the manifest -------------------------------------------------
echo "1. manifest sha512 changed after signing"
install_v1
python3 - "$GOOD_SHA" > "$TMP/other-sha" << 'EOF'
import base64, sys
b = bytearray(base64.b64decode(sys.argv[1])); b[0] ^= 1; print(base64.b64encode(bytes(b)).decode())
EOF
make_feed "$TMP/feed1" "$GOOD_ZIP" "$(cat "$TMP/other-sha")" "$GOOD_SHA"
serve "$TMP/feed1"
launch
if wait_log "signed with Postern" 30; then ok "refused: $(grep -o "→ refused.*" "$LOG" | head -1)"; else bad "no refusal in the log"; cat "$LOG"; fi
sleep 2
if grep -q "\.zip" "$TMP/feed1.access.log"; then bad "the package was requested before the signature check"; else ok "the package was never requested (feed log: $(grep -c 'GET' "$TMP/feed1.access.log") request(s), all for latest.json)"; fi
[ "$(version_of)" = "$V1" ] && ok "still $V1" || bad "the app changed"
stop_app

# --- 2. package changed after signing --------------------------------------------------------
echo "2. package bytes changed after signing (same size)"
install_v1
cp "$GOOD_ZIP" "$TMP/tampered.zip"
python3 - "$TMP/tampered.zip" << 'EOF'
import sys
p = sys.argv[1]; b = bytearray(open(p, 'rb').read()); b[len(b) // 2] ^= 0xFF; open(p, 'wb').write(bytes(b))
EOF
make_feed "$TMP/feed2" "$TMP/tampered.zip" "$GOOD_SHA" "$GOOD_SHA"
serve "$TMP/feed2"
launch
if wait_log "download of $V2 failed" 60; then ok "refused after download: $(grep -o "download of .*" "$LOG" | head -1)"; else bad "no refusal in the log"; cat "$LOG"; fi
grep -q "GET /beta/$V2/" "$TMP/feed2.access.log" && ok "the package was downloaded (signature was valid) and then rejected" || bad "the package wasn't downloaded"
[ "$(version_of)" = "$V1" ] && ok "still $V1" || bad "the app changed"
[ -z "$(ls -A "$HOME/Library/Caches/$ID/Updates" 2> /dev/null)" ] && ok "nothing left staged" || bad "a staged update is left: $(ls "$HOME/Library/Caches/$ID/Updates")"
stop_app

# --- 3. a good update, installed by Restart --------------------------------------------------
echo "3. good update, Restart to Update"
install_v1
make_feed "$TMP/feed3" "$GOOD_ZIP" "$GOOD_SHA" "$GOOD_SHA"
serve "$TMP/feed3"
launch --env POSTERN_UPDATE_TEST_RESTART=1
OLD_PID=""
for _ in $(seq 1 20); do OLD_PID=$(app_pids | head -1); [ -n "$OLD_PID" ] && break; sleep 0.5; done
echo "     $V1 running as pid ${OLD_PID:-?}"
wait_log "handed over $V2" 90 && ok "staged and handed over: $(grep -o "state: ready.*" "$LOG" | head -1)" || { bad "not handed over"; cat "$LOG"; }
NEW_PID=""
for _ in $(seq 1 60); do
  NEW_PID=$(app_pids | grep -vx "${OLD_PID:-x}" | head -1 || true)
  [ -n "$NEW_PID" ] && [ "$(version_of)" = "$V2" ] && break
  sleep 0.5
done
if kill -0 "${OLD_PID:-0}" 2> /dev/null; then bad "$V1 (pid $OLD_PID) is still running"; else ok "$V1 (pid $OLD_PID) quit"; fi
[ "$(version_of)" = "$V2" ] && ok "the bundle at $APP is now $V2" || bad "the bundle is $(version_of)"
[ -n "$NEW_PID" ] && ok "$V2 started again by itself as pid $NEW_PID ($(ps -o command= -p "$NEW_PID" | sed "s|$TMP|\$TMP|"))" || bad "the new version didn't start"
codesign --verify --deep --strict "$APP" && ok "the installed bundle's signature is valid" || bad "the installed bundle's signature is broken"
[ ! -e "$APP.previous" ] && ok "no backup left beside it" || bad "$APP.previous is left"
[ -z "$(xattr -p com.apple.quarantine "$APP" 2> /dev/null)" ] && ok "no quarantine flag" || bad "quarantine flag set"
stop_app

# --- 4. run from the disk image --------------------------------------------------------------
echo "4. run from the disk image (read-only)"
MNT="$TMP/mnt"
mkdir -p "$MNT"
hdiutil attach -quiet -nobrowse -readonly -mountpoint "$MNT" "$PKG/Postern-$V1.dmg"
BEFORE=$(grep -c "mac.zip" "$TMP/feed3.access.log" || true)
: > "$LOG"
open -g -n -a "$MNT/Postern.app" --env POSTERN_UPDATE_FEED="http://127.0.0.1:$PORT" --env POSTERN_UPDATE_LOG="$LOG"
if wait_log "state: available(version: \"$V2\")" 30; then ok "offers the disk image: $(grep -o "state: available.*" "$LOG" | head -1)"; else bad "didn't offer the disk image"; cat "$LOG"; fi
sleep 2
[ "$(grep -c "mac.zip" "$TMP/feed3.access.log" || true)" = "$BEFORE" ] && ok "nothing downloaded by itself" || bad "it downloaded the zip"
for p in $(pgrep -f "$MNT/Postern.app/Contents/MacOS/Postern" || true); do kill "$p" 2> /dev/null || true; done
sleep 1
hdiutil detach -quiet "$MNT" || hdiutil detach -quiet -force "$MNT" || true

echo
echo "$PASS passed, $FAILS failed."
[ "$FAILS" = 0 ]
