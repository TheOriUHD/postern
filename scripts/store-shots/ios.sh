#!/bin/bash
# App Store pictures of the iPhone, iPad and iPhone Duo app, from the built-in demo.
#   scripts/store-shots/ios.sh <simulator udid> <set>     set: iphone | iphone-6.3 | ipad | duo-outer | duo-inner
# Build the app for the simulator first (Debug, -derivedDataPath apps/ios/build/DerivedData-shots). Turn the
# iPad to landscape, fold the Duo for duo-outer and open it for duo-inner, before you run this.
# Writes apps/ios/store/raw/<set>/; then run scripts/store-frames.py.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd); root=$(cd "$here/../.." && pwd)
u=$1; set=$2; out="$root/apps/ios/store/raw/$set"; tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; mkdir -p "$out"
app="$root/apps/ios/build/DerivedData-shots/Build/Products/Debug-iphonesimulator/Postern.app"
reply='compose:mailto:priya@northwind.studio?subject=Re%3A%20Q4%20planning%20%E2%80%94%20agenda%20and%20pre-reads&body=Hi%20Priya%2C%0A%0AI%27ve%20read%20all%20three.%20The%20retention%20numbers%20change%20my%20bet%20for%20Q4%2C%20so%20I%27ll%20bring%20a%20new%20one%20on%20Thursday.%0A%0ASee%20you%20there%2C%0AJordan'
display=(); case $set in duo-outer) display=(--display=1);; duo-inner) display=(--display=3);; esac
case $set in
  ipad) shots=(01-inbox=mailboxes "02-reply=$reply" 04-newsletter=thread:14);;
  duo-outer) shots=(01-inbox=inbox 03-mailboxes=mailboxes 04-newsletter=thread:14);;
  duo-inner) shots=(01-inbox=inbox 04-newsletter=thread:14);;
  *) shots=(01-inbox=inbox "02-reply=$reply" 03-mailboxes=mailboxes 04-newsletter=thread:14 05-search=search:photos);;
esac
python3 "$here/demo.py" "$tmp/demo.json"
xcrun simctl boot "$u" 2>/dev/null || true; xcrun simctl bootstatus "$u" >/dev/null
xcrun simctl install "$u" "$app"
xcrun simctl status_bar "$u" override --time 9:41 --dataNetwork wifi --wifiMode active --wifiBars 3 --cellularMode active --cellularBars 4 --batteryState discharging --batteryLevel 100
size=$(xcrun simctl ui "$u" content_size); xcrun simctl ui "$u" content_size large; xcrun simctl ui "$u" appearance light
# A freshly booted simulator is slow at first: start the app once before the first picture.
xcrun simctl launch "$u" app.postern >/dev/null; sleep 15
for s in "${shots[@]}"; do
  xcrun simctl terminate "$u" app.postern >/dev/null 2>&1 || true
  SIMCTL_CHILD_POSTERN_DEV_DEMO="$tmp/demo.json" SIMCTL_CHILD_POSTERN_DEV_SHOW="${s#*=}" \
    xcrun simctl launch "$u" app.postern -AppleLanguages '(en-US)' -AppleLocale en_US >/dev/null
  sleep 9
  xcrun simctl io "$u" screenshot ${display[@]+"${display[@]}"} --type=png "$tmp/shot.png" >/dev/null 2>&1
  # The iPad draws its window-resize handle in the bottom right corner: paint it out.
  fix=(); [ "$set" = ipad ] && [ "${s%%=*}" != 02-reply ] && fix=(-vf "drawbox=x=iw-90:y=ih-90:w=90:h=90:color=white:t=fill")
  ffmpeg -v error -y -i "$tmp/shot.png" ${fix[@]+"${fix[@]}"} -q:v 2 -pix_fmt yuvj444p "$out/${s%%=*}.jpg"; echo "${s%%=*}"
done
xcrun simctl ui "$u" content_size "$size"; xcrun simctl status_bar "$u" clear
