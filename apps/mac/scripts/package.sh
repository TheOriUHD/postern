#!/usr/bin/env bash
# Builds the direct-download Mac app (configuration Direct: Developer ID, hardened runtime, no
# App Sandbox, with the self-updater), universal (arm64 + x86_64), notarizes and staples it, and
# writes the two release files:
#
#   <outdir>/Postern-<version>.dmg        the download (drag to Applications), signed, notarized, stapled
#   <outdir>/Postern-<version>-mac.zip    the update package (macos-universal-zip), made from the stapled app
#
# Usage:
#   apps/mac/scripts/package.sh <version> <outdir>            build, sign, notarize, wait, staple, write the files
#   apps/mac/scripts/package.sh <version> <outdir> --finish   Apple was slow: ask again and finish (resumes where it stopped)
#   apps/mac/scripts/package.sh <version> <outdir> --status   only ask Apple about the submission that waits
#
# Options:
#   --skip-engine   use the existing apps/mac/Engine.xcframework instead of building it fresh
#   --no-notarize   sign only (test builds); the files are written unstapled
#   --test          a test copy for the updater's end-to-end test: bundle id app.postern.updatetest
#                   (its own preferences and keychain item) and the test hooks compiled in.
#                   Implies --no-notarize. Never ship it.
#   --force         start over although a submission for this version is still with Apple
#
# Exit codes: 0 done, 1 failed, 2 Apple isn't done yet (run again with --finish later; nothing is lost).
#
# Environment:
#   APPLE_KEYCHAIN_PROFILE   notarytool keychain profile (default atelier-notary, the owner's login for team WG7XM5NA8P)
#   POSTERN_NOTARY_WAIT      seconds to wait for Apple per submission (default 2700; 0 asks once)
#   POSTERN_BUILD_NUMBER     CFBundleVersion (default: UTC date and time, yyyymmddHHMM)
#   POSTERN_DERIVED_DATA     derived data folder (default apps/mac/build/DerivedData-package)
#   POSTERN_PUSH_PROFILE     Developer ID provisioning profile for app.postern with Push Notifications
#                            (default ~/.postern-release/Postern_Direct_Push.provisionprofile). When it
#                            is there the app gets new-mail pushes while quit; without it, it builds
#                            as before, without push.
#
# Work files are kept in apps/mac/build/package/<version>/ (the state of the notarization is
# there too, so --finish works after a restart of the Mac; signed-only and test builds use
# <version>-signed/ and <version>-test/). Only one run at a time (apps/mac/build/package.lock). See README.md "Direct download and updates".
set -euo pipefail

MAC_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ROOT="$(cd "$MAC_DIR/../.." && pwd)"
TEAM="WG7XM5NA8P"
PROFILE="${APPLE_KEYCHAIN_PROFILE:-atelier-notary}"
WAIT="${POSTERN_NOTARY_WAIT:-2700}"
DERIVED="${POSTERN_DERIVED_DATA:-$MAC_DIR/build/DerivedData-package}"

say() { printf '==> %s\n' "$*"; }
fail() { printf '\nerror: %s\n\n' "$*" >&2; exit 1; }
usage() { sed -n '2,/^set -euo/p' "${BASH_SOURCE[0]}" | grep '^#' | sed 's/^# \{0,1\}//'; exit 1; }

# --- arguments -------------------------------------------------------------------------------
MODE=build SKIP_ENGINE=0 NOTARIZE=1 TEST=0 FORCE=0
POSITIONAL=()
for a in "$@"; do
  case "$a" in
    --finish) MODE=finish ;;
    --status) MODE=status ;;
    --skip-engine) SKIP_ENGINE=1 ;;
    --no-notarize) NOTARIZE=0 ;;
    --test) TEST=1 NOTARIZE=0 ;;
    --force) FORCE=1 ;;
    -h | --help) usage ;;
    -*) fail "unknown option $a" ;;
    *) POSITIONAL+=("$a") ;;
  esac
done
[ "${#POSITIONAL[@]}" -eq 2 ] || usage
VERSION="${POSITIONAL[0]#v}"
OUTDIR="${POSITIONAL[1]}"
# Semver: x.y.z with an optional prerelease (0.9.1-beta.1). Build metadata is not allowed here.
[[ "$VERSION" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$ ]] ||
  fail "\"$VERSION\" is not a version like 0.9.0 or 0.9.1-beta.1"
CORE="${VERSION%%-*}"
mkdir -p "$OUTDIR"
OUTDIR="$(cd "$OUTDIR" && pwd)"

# A notarized build keeps its work (and the notarization state) apart from signed-only and test
# builds of the same version, so a quick unsigned run can never replace an app that is with Apple.
if [ "$TEST" = 1 ]; then WORK="$MAC_DIR/build/package/$VERSION-test"
elif [ "$NOTARIZE" = 0 ]; then WORK="$MAC_DIR/build/package/$VERSION-signed"
else WORK="$MAC_DIR/build/package/$VERSION"; fi
STATE="$WORK/notarization.state"
APP="$WORK/Postern.app"
ZIP_NAME="Postern-$VERSION-mac.zip"
DMG_NAME="Postern-$VERSION.dmg"

state_get() { [ -f "$STATE" ] && sed -n "s/^$1=//p" "$STATE" | tail -1 || true; }
state_set() { mkdir -p "$WORK"; echo "$1=$2" >> "$STATE"; }

[ "$(uname)" = Darwin ] || fail "Signing and notarizing a Mac app needs a Mac."

# One run at a time: runs share the derived data folder and the generated project.
LOCK="$MAC_DIR/build/package.lock"
mkdir -p "$MAC_DIR/build"
if ! mkdir "$LOCK" 2> /dev/null; then
  other=$(cat "$LOCK/pid" 2> /dev/null || true)
  if [ -n "$other" ] && kill -0 "$other" 2> /dev/null; then fail "Another package.sh is running (pid $other). Try again when it is done."; fi
  rm -rf "$LOCK"
  mkdir "$LOCK" || fail "Couldn't take $LOCK."
fi
echo $$ > "$LOCK/pid"
trap 'rm -rf "$LOCK"' EXIT

check_login() {
  xcrun notarytool history --keychain-profile "$PROFILE" > /dev/null 2>&1 ||
    fail "The notarization login \"$PROFILE\" doesn't work (a locked keychain or screen locks it too).
Unlock the Mac and run this again (with --finish if a submission is already with Apple)."
}

# Waits for one submission; returns 0 when accepted, 2 when Apple isn't done within $WAIT seconds.
wait_for() { # <submission id> <what>
  local id="$1" what="$2" start status
  start=$(date +%s)
  while :; do
    status=$(xcrun notarytool info "$id" --keychain-profile "$PROFILE" --output-format json 2> /dev/null |
      /usr/bin/python3 -c 'import json,sys; print(json.load(sys.stdin).get("status",""))' 2> /dev/null || echo "")
    case "$status" in
      Accepted) say "Apple accepted the $what ($id)."; return 0 ;;
      Invalid | Rejected)
        echo "Apple rejected the $what ($id):" >&2
        xcrun notarytool log "$id" --keychain-profile "$PROFILE" >&2 || true
        fail "Fix what the log says, then run: $0 $VERSION $OUTDIR --force" ;;
    esac
    if [ $(($(date +%s) - start)) -ge "$WAIT" ]; then
      cat << EOF

Apple is still working on the $what (submission $id, status: ${status:-unknown}).
Nothing is lost. When it is done, run:

  $0 $VERSION $OUTDIR --finish

EOF
      return 2
    fi
    printf '    %s: %s, waiting for Apple (%ss so far)\n' "$what" "${status:-unknown}" $(($(date +%s) - start))
    sleep 30
  done
}

submit() { # <file> → prints the submission id
  local out
  out=$(xcrun notarytool submit "$1" --keychain-profile "$PROFILE" --no-wait --output-format json) ||
    fail "Sending $(basename "$1") to Apple failed."
  printf '%s' "$out" | /usr/bin/python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])'
}

check() { # <label> <command…>: runs a check and prints ok/BAD
  local label="$1"; shift
  if out=$("$@" 2>&1); then echo "    ok   $label"; else echo "    BAD  $label: $(printf '%s' "$out" | tail -1)"; BAD=$((BAD + 1)); fi
}

# --- status ----------------------------------------------------------------------------------
if [ "$MODE" = status ]; then
  [ -f "$STATE" ] || fail "Nothing for $VERSION is with Apple."
  check_login
  for key in app_id dmg_id; do
    id=$(state_get $key)
    [ -n "$id" ] && xcrun notarytool info "$id" --keychain-profile "$PROFILE"
  done
  exit 0
fi

# --- build -----------------------------------------------------------------------------------
build() {
  local identity
  identity=$(security find-identity -v -p codesigning | sed -n "s/.*\"\(Developer ID Application: .* ($TEAM)\)\"/\1/p" | head -1)
  [ -n "$identity" ] || fail "No \"Developer ID Application\" certificate for team $TEAM in the keychain."
  say "Signing as: $identity"
  [ "$NOTARIZE" = 1 ] && check_login
  command -v xcodegen > /dev/null || fail "xcodegen is missing: brew install xcodegen"

  if [ "$SKIP_ENGINE" = 0 ]; then
    say "Building the mail engine (universal)"
    BIND_DIR="$MAC_DIR/build/engine-bind" "$ROOT/apps/mobile/scripts/build-engine.sh" macos
  fi
  [ -d "$MAC_DIR/Engine.xcframework/macos-arm64_x86_64" ] ||
    fail "apps/mac/Engine.xcframework has no universal macOS slice; build it with apps/mobile/scripts/build-engine.sh macos"

  rm -rf "$WORK"
  mkdir -p "$WORK"
  (cd "$MAC_DIR" && xcodegen -q)

  local extra=()
  if [ "$TEST" = 1 ]; then
    extra+=(POSTERN_APP_ID=app.postern.updatetest 'SWIFT_ACTIVE_COMPILATION_CONDITIONS=$(inherited) POSTERN_UPDATER POSTERN_UPDATE_TEST_HOOKS')
  fi
  local push=0 pushprofile="${POSTERN_PUSH_PROFILE:-$HOME/.postern-release/Postern_Direct_Push.provisionprofile}"
  if [ "$TEST" = 0 ] && [ -f "$pushprofile" ]; then
    local decoded uuid
    decoded=$(security cms -D -i "$pushprofile" 2>/dev/null) || fail "Can't read the push profile $pushprofile"
    grep -q "aps-environment" <<<"$decoded" || fail "The profile $pushprofile has no Push Notifications."
    grep -q "WG7XM5NA8P.app.postern<" <<<"$decoded" || fail "The profile $pushprofile isn't for app.postern."
    uuid=$(/usr/libexec/PlistBuddy -c "Print :UUID" /dev/stdin <<<"$decoded")
    push=1
    say "With push (profile $uuid)"
  else
    say "Without push (no Developer ID push profile at $pushprofile)"
  fi
  say "Building Postern $VERSION (Direct, arm64 + x86_64)"
  xcodebuild -project "$MAC_DIR/Postern.xcodeproj" -scheme Postern -configuration Direct \
    -destination 'generic/platform=macOS' -derivedDataPath "$DERIVED" \
    ARCHS="arm64 x86_64" ONLY_ACTIVE_ARCH=NO \
    MARKETING_VERSION="$CORE" POSTERN_VERSION="$VERSION" \
    CURRENT_PROJECT_VERSION="${POSTERN_BUILD_NUMBER:-$(date -u +%Y%m%d%H%M)}" \
    DEVELOPMENT_TEAM="$TEAM" CODE_SIGN_STYLE=Manual CODE_SIGN_IDENTITY="$identity" \
    ${extra[@]+"${extra[@]}"} \
    build > "$WORK/xcodebuild.log" 2>&1 || { tail -30 "$WORK/xcodebuild.log" >&2; fail "xcodebuild failed (full log: $WORK/xcodebuild.log)"; }
  ditto "$DERIVED/Build/Products/Direct/Postern.app" "$APP"
  if [ "$push" = 1 ]; then
    # Xcode won't hand its own (Xcode-managed) profile to a manually signed build, so the
    # profile goes in here and the app itself (not its frameworks) is signed again with push.
    cp "$pushprofile" "$APP/Contents/embedded.provisionprofile"
    codesign --force --sign "$identity" --options runtime --timestamp \
      --entitlements "$MAC_DIR/Postern/Resources/Postern-Direct-Push.entitlements" "$APP" ||
      fail "Couldn't sign the app with push"
  fi

  say "Checking the build"
  BAD=0
  local bin="$APP/Contents/MacOS/Postern" kit="$APP/Contents/Frameworks/PosternKit.framework/PosternKit"
  check "signature valid (nested code, strict)" codesign --verify --deep --strict "$APP"
  check "signed by team $TEAM" sh -c "codesign -dv '$APP' 2>&1 | grep -q '^TeamIdentifier=$TEAM\$'"
  check "hardened runtime" sh -c "codesign -dv '$APP' 2>&1 | grep -q 'flags=.*runtime'"
  check "secure timestamp" sh -c "codesign -dvv '$APP' 2>&1 | grep -q '^Timestamp='"
  check "no App Sandbox, no get-task-allow" sh -c "! codesign -d --entitlements - '$APP' 2>/dev/null | grep -Eq 'app-sandbox|get-task-allow'"
  if [ "$push" = 1 ]; then
    check "push entitlement and its profile" sh -c "codesign -d --entitlements - '$APP' 2>/dev/null | grep -q aps-environment && [ -f '$APP/Contents/embedded.provisionprofile' ]"
  fi
  check "universal app (arm64 x86_64)" sh -c "lipo -archs '$bin' | grep -q 'x86_64 arm64\|arm64 x86_64'"
  check "universal PosternKit (arm64 x86_64)" sh -c "lipo -archs '$kit' | grep -q 'x86_64 arm64\|arm64 x86_64'"
  check "version $VERSION" sh -c "[ \"\$(/usr/libexec/PlistBuddy -c 'Print PosternVersion' '$APP/Contents/Info.plist')\" = '$VERSION' ]"
  [ "$BAD" = 0 ] || fail "$BAD check(s) failed."
}

make_zip() { # the update package, from the (stapled) app
  rm -f "$WORK/$ZIP_NAME"
  ditto -c -k --keepParent "$APP" "$WORK/$ZIP_NAME"
}

make_dmg() {
  local stage="$WORK/dmg"
  rm -rf "$stage" "$WORK/$DMG_NAME"
  mkdir -p "$stage"
  ditto "$APP" "$stage/Postern.app"
  ln -s /Applications "$stage/Applications"
  hdiutil create -quiet -volname "Postern" -srcfolder "$stage" -fs HFS+ -format ULFO -ov "$WORK/$DMG_NAME"
  rm -rf "$stage"
  codesign --sign "$(codesign -dvv "$APP" 2>&1 | sed -n 's/^Authority=\(Developer ID Application: .*\)/\1/p' | head -1)" \
    --timestamp "$WORK/$DMG_NAME"
}

deliver() {
  cp "$WORK/$DMG_NAME" "$WORK/$ZIP_NAME" "$OUTDIR/"
  echo
  for f in "$DMG_NAME" "$ZIP_NAME"; do
    printf '  %s  %s bytes  sha512 %s\n' "$OUTDIR/$f" "$(stat -f %z "$OUTDIR/$f")" "$(openssl dgst -sha512 -binary "$OUTDIR/$f" | base64)"
  done
}

if [ "$MODE" = build ]; then
  if [ -f "$STATE" ] && [ "$(state_get stage)" != done ] && [ "$FORCE" = 0 ]; then
    fail "Postern $VERSION is already with Apple ($(state_get app_id) $(state_get dmg_id)). Run with --finish to collect it, or --force to start over."
  fi
  build
  if [ "$NOTARIZE" = 0 ]; then
    make_zip
    make_dmg
    deliver
    echo
    echo "Signed, not notarized$([ "$TEST" = 1 ] && echo ' (test copy, bundle id app.postern.updatetest)'). Don't publish it."
    exit 0
  fi
  say "Sending the app to Apple"
  ditto -c -k --keepParent "$APP" "$WORK/notarize.zip"
  state_set app_id "$(submit "$WORK/notarize.zip")"
  state_set stage app
  say "Submission $(state_get app_id). Apple usually takes a few minutes."
else
  [ -f "$STATE" ] || fail "Nothing for $VERSION is with Apple. Run without --finish first."
  [ -d "$APP" ] || fail "$APP is gone; run again with --force."
  check_login
fi

# --- notarize, staple, package (resumable) ---------------------------------------------------
if [ "$(state_get stage)" = app ]; then
  wait_for "$(state_get app_id)" "app" || exit $?
  xcrun stapler staple -q "$APP"
  rm -f "$WORK/notarize.zip"
  make_zip
  make_dmg
  say "Sending the disk image to Apple"
  state_set dmg_id "$(submit "$WORK/$DMG_NAME")"
  state_set stage dmg
fi
if [ "$(state_get stage)" = dmg ]; then
  wait_for "$(state_get dmg_id)" "disk image" || exit $?
  xcrun stapler staple -q "$WORK/$DMG_NAME"
  state_set stage done
fi

say "Final checks"
BAD=0
check "app: signature valid" codesign --verify --deep --strict "$APP"
check "app: Gatekeeper accepts it (notarized Developer ID)" spctl --assess --type execute "$APP"
check "app: ticket stapled" xcrun stapler validate -q "$APP"
check "disk image: Gatekeeper accepts it" spctl --assess --type open --context context:primary-signature "$WORK/$DMG_NAME"
check "disk image: ticket stapled" xcrun stapler validate -q "$WORK/$DMG_NAME"
check "update zip: holds the stapled app" sh -c "unzip -l '$WORK/$ZIP_NAME' | grep -q 'Postern.app/Contents/CodeResources'"
[ "$BAD" = 0 ] || fail "$BAD check(s) failed."
deliver
echo
echo "Postern $VERSION is signed, notarized and stapled."
