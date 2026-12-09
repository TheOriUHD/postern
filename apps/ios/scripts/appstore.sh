#!/usr/bin/env bash
# The App Store build of the native iPhone and iPad app, with the notification service and the
# watch app inside, signed for team WG7XM5NA8P. Version and build number come from project.yml.
#
#   apps/ios/scripts/appstore.sh            archive and export a signed .ipa (nothing leaves the Mac)
#   apps/ios/scripts/appstore.sh --upload   archive and upload to App Store Connect
#
# Run first when the engine changed: apps/mobile/scripts/build-engine.sh ios
# Uploading does not submit anything for review.
# Output: apps/ios/build/appstore/<version>/ (archive, export, logs).
set -euo pipefail

APP_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="$(awk -F'"' '/MARKETING_VERSION:/ {print $2; exit}' "$APP_DIR/project.yml")"
OUT="$APP_DIR/build/appstore/$VERSION"
rm -rf "$OUT" && mkdir -p "$OUT"
(cd "$APP_DIR" && xcodegen -q)

echo "==> Archiving Postern $VERSION"
xcodebuild -project "$APP_DIR/Postern.xcodeproj" -scheme Postern -configuration Release \
  -destination 'generic/platform=iOS' -derivedDataPath "$OUT/dd" -archivePath "$OUT/Postern.xcarchive" \
  -allowProvisioningUpdates COMPILER_INDEX_STORE_ENABLE=NO \
  archive >"$OUT/archive.log" 2>&1 || { grep -E "error:|error " "$OUT/archive.log" | head -20; exit 1; }
rm -rf "$OUT/dd"

DESTINATION=export
[ "${1:-}" = "--upload" ] && DESTINATION=upload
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
