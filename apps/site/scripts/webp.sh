#!/bin/sh
# Converts the raw screenshots (scripts/screenshots.mjs) into the WebP files the site and the
# project README use. Needs cwebp (brew install webp / apt install webp).
set -eu
cd "$(dirname "$0")/.."
raw=shots-raw
img=public/img
for f in inbox-light inbox-dark thread search rules queue; do
  cwebp -quiet -q 82 -m 6 "$raw/$f.png" -o "$img/$f.webp"
done
cwebp -quiet -q 82 -m 6 "$raw/phone.png" -o "$img/phone.webp"
