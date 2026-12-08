#!/usr/bin/env bash
# The App Store build of the iPhone and iPad app, with the notification service and the watch
# app inside, signed for team WG7XM5NA8P. The version comes from app.json.
#
#   apps/mobile/scripts/appstore.sh            archive and export a signed .ipa (nothing leaves the Mac)
#   apps/mobile/scripts/appstore.sh --upload   archive and upload to App Store Connect
#
# Run first: build-engine.sh ios, `npx expo prebuild -p ios`, `pod install`.
# Uploading does not submit anything for review.
# Output: apps/mobile/build/appstore/<version>/ (archive, export, logs).
set -euo pipefail

APP_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="$(node -p "require('$APP_DIR/app.json').expo.version")"
OUT="$APP_DIR/build/appstore/$VERSION"
rm -rf "$OUT" && mkdir -p "$OUT"

echo "==> Archiving Postern $VERSION"
xcodebuild -workspace "$APP_DIR/ios/Postern.xcworkspace" -scheme Postern -configuration Release \
  -destination 'generic/platform=iOS' -archivePath "$OUT/Postern.xcarchive" -allowProvisioningUpdates \
  DEVELOPMENT_TEAM=WG7XM5NA8P CODE_SIGN_STYLE=Automatic \
  archive >"$OUT/archive.log" 2>&1 || { grep -E "error:|error " "$OUT/archive.log" | head -20; exit 1; }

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
