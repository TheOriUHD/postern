#!/usr/bin/env bash
# The Mac App Store build: configuration Release (App Sandbox, no self-updater), universal,
# archived and exported with Xcode's automatic signing for team WG7XM5NA8P.
#
#   apps/mac/scripts/appstore.sh <version>            archive and export a signed .pkg (nothing leaves the Mac)
#   apps/mac/scripts/appstore.sh <version> --upload   archive and upload to App Store Connect
#
# Options: --skip-engine uses the existing Engine.xcframework.
# Environment: POSTERN_BUILD_NUMBER (default: UTC date and time, yyyymmddHHMM).
# Output: apps/mac/build/appstore/<version>/ (archive, export, logs).
set -euo pipefail

MAC_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ROOT="$(cd "$MAC_DIR/../.." && pwd)"
VERSION="" UPLOAD=0 SKIP_ENGINE=0
for a in "$@"; do
  case "$a" in
    --upload) UPLOAD=1 ;;
    --skip-engine) SKIP_ENGINE=1 ;;
    -*) echo "unknown option $a" >&2; exit 1 ;;
    *) VERSION="${a#v}" ;;
  esac
done
[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "usage: appstore.sh <x.y.z> [--upload] [--skip-engine]" >&2; exit 1; }
BUILD="${POSTERN_BUILD_NUMBER:-$(date -u +%Y%m%d%H%M)}"
OUT="$MAC_DIR/build/appstore/$VERSION"
rm -rf "$OUT" && mkdir -p "$OUT"

if [ "$SKIP_ENGINE" = 0 ]; then
  echo "==> Building the mail engine (universal)"
  BIND_DIR="$MAC_DIR/build/engine-bind" "$ROOT/apps/mobile/scripts/build-engine.sh" macos
fi
(cd "$MAC_DIR" && xcodegen -q)

echo "==> Archiving Postern $VERSION ($BUILD)"
xcodebuild -project "$MAC_DIR/Postern.xcodeproj" -scheme Postern -configuration Release \
  -destination 'generic/platform=macOS' -derivedDataPath "$MAC_DIR/build/DerivedData-appstore" \
  -archivePath "$OUT/Postern.xcarchive" -allowProvisioningUpdates -allowProvisioningDeviceRegistration \
  ARCHS="arm64 x86_64" ONLY_ACTIVE_ARCH=NO \
  MARKETING_VERSION="$VERSION" CURRENT_PROJECT_VERSION="$BUILD" \
  archive >"$OUT/archive.log" 2>&1 || { grep -E "error:|error " "$OUT/archive.log" | head -20; exit 1; }

DESTINATION=export
[ "$UPLOAD" = 1 ] && DESTINATION=upload
cat >"$OUT/ExportOptions.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>method</key><string>app-store-connect</string>
  <key>destination</key><string>$DESTINATION</string>
  <key>teamID</key><string>WG7XM5NA8P</string>
  <key>signingStyle</key><string>automatic</string>
  <key>manageAppVersionAndBuildNumber</key><false/>
</dict></plist>
PLIST

echo "==> Export ($DESTINATION)"
xcodebuild -exportArchive -archivePath "$OUT/Postern.xcarchive" -exportPath "$OUT/export" \
  -exportOptionsPlist "$OUT/ExportOptions.plist" -allowProvisioningUpdates \
  >"$OUT/export.log" 2>&1 || { grep -iE "error" "$OUT/export.log" | head -20; exit 1; }
echo "==> Done: $OUT"
