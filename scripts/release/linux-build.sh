#!/usr/bin/env bash
# Runs on the Linux build machine (atelier-linux) for scripts/release/release.mjs, in a copy of the repo that
# release.mjs synced there. Builds everything Linux:
#   - the Hub and relay with GoReleaser: archives, .deb/.rpm, checksums.txt  → <out>/hub
#   - the Hub and relay images per architecture, loaded into this machine's Docker (release.mjs pushes them from here
#     after the "publish" question)                                         → <out>/images.txt (one tag per line)
#   - the Linux app (AppImage and .deb, x64 and arm64) with the Hub bundled   → <out>/linux
# Step logs go to <out>/logs.
#
#   scripts/release/linux-build.sh <version> dry|release <out>
# A release reads a GitHub token on stdin (GoReleaser wants one even though it publishes nothing).
set -euo pipefail
VERSION=$1 MODE=$2 OUT=$3
export PATH="/usr/local/go/bin:$HOME/.local/bin:$PATH" GOWORK=off
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"
if [ "$MODE" = release ]; then
  IFS= read -r GITHUB_TOKEN || true
  export GITHUB_TOKEN
fi
rm -rf "$OUT"
mkdir -p "$OUT/hub" "$OUT/linux" "$OUT/logs"
started=$SECONDS
note() { echo "  $* ($((SECONDS - started)) s)"; }
fail_with() { echo "✗ $1 failed; last lines of $2:" >&2; tail -25 "$2" >&2; exit 1; }

# pnpm 11 sometimes never exits after it pruned packages, although it printed "Done" (the 0.9.3 release waited
# 20 minutes on it): once "Done" is in the log it gets 20 s to exit, then it is stopped and the install counts.
install_log="$OUT/logs/install.log"
pnpm install --frozen-lockfile >"$install_log" 2>&1 &
pnpm_pid=$!
done_at=
while kill -0 "$pnpm_pid" 2>/dev/null; do
  if [ -z "$done_at" ] && grep -q '^Done in' "$install_log"; then done_at=$SECONDS; fi
  if [ -n "$done_at" ] && [ $((SECONDS - done_at)) -ge 20 ]; then
    kill "$pnpm_pid" 2>/dev/null || true
    echo "(pnpm did not exit 20 s after Done; stopped it)" >>"$install_log"
    break
  fi
  sleep 1
done
if ! wait "$pnpm_pid" && ! grep -q '^Done in' "$install_log"; then fail_with "pnpm install" "$install_log"; fi

# ── Hub and relay ────────────────────────────────────────────────────────────
if [ "$MODE" = dry ]; then args=(release --snapshot --clean "--skip=sign,sbom,docker,publish,announce,validate")
else args=(release --clean "--skip=sign,sbom,docker,publish,announce"); fi
POSTERN_VERSION="$VERSION" goreleaser "${args[@]}" >"$OUT/logs/hub-goreleaser.log" 2>&1 || fail_with GoReleaser "$OUT/logs/hub-goreleaser.log"
BIN="$OUT/bin"
mkdir -p "$BIN"
# shellcheck disable=SC2016 # JavaScript, not shell
node -e '
  const fs = require("fs"), path = require("path");
  const [out, bin] = process.argv.slice(1);
  for (const a of JSON.parse(fs.readFileSync("dist/artifacts.json", "utf8"))) {
    if (a.type === "Binary" && a.goos === "linux" && ["amd64", "arm64"].includes(a.goarch)) {
      const dest = path.join(bin, `${a.extra?.ID ?? a.extra?.Binary}-${a.goarch}`);
      fs.copyFileSync(a.path, dest); fs.chmodSync(dest, 0o755);
    }
    if (["Archive", "Linux Package", "Checksum"].includes(a.type)) fs.copyFileSync(a.path, path.join(out, a.name));
  }' "$OUT/hub" "$BIN"
rm -rf dist
for b in hub-amd64 hub-arm64 relay-amd64 relay-arm64; do [ -x "$BIN/$b" ] || { echo "✗ GoReleaser made no $b binary" >&2; exit 1; }; done
note "Hub: $(find "$OUT/hub" -mindepth 1 -maxdepth 1 | wc -l | tr -d ' ') files"

# ── images and the Linux app, side by side ─────────────────────────────────
images() {
  local commit; commit=$(git rev-parse HEAD)
  : >"$OUT/images.txt"
  for spec in "hub|ghcr.io/theoriuhd/postern-hub|deploy/docker/Dockerfile.goreleaser|postern-hub|Postern Hub" \
              "relay|ghcr.io/theoriuhd/postern-relay|relay/Dockerfile.goreleaser|postern-relay|Postern Push Relay"; do
    IFS='|' read -r name repo dockerfile binary title <<<"$spec"
    for arch in amd64 arm64; do
      local ctx="$OUT/image-context/$name-$arch" tag="$repo:$VERSION-$arch"
      rm -rf "$ctx"; mkdir -p "$ctx"
      install -m755 "$BIN/$name-$arch" "$ctx/$binary"
      docker buildx build --pull --load --platform "linux/$arch" -f "$ROOT/$dockerfile" -t "$tag" \
        --label "org.opencontainers.image.title=$title" --label "org.opencontainers.image.version=$VERSION" \
        --label "org.opencontainers.image.revision=$commit" --label "org.opencontainers.image.source=https://github.com/TheOriUHD/postern" \
        "$ctx" || return 1
      echo "$tag" >>"$OUT/images.txt"
    done
  done
  rm -rf "$OUT/image-context"
}
linux_app() {
  local desktop="$ROOT/apps/desktop"
  for pair in amd64:x64 arm64:arm64; do
    mkdir -p "$desktop/resources/hub/linux-${pair#*:}"
    install -m755 "$BIN/hub-${pair%%:*}" "$desktop/resources/hub/linux-${pair#*:}/hub"
  done
  rm -rf "$desktop/release"
  (cd "$desktop" && node scripts/dist.mjs --linux --x64 --arm64 --publish never --version "$VERSION") || return 1
  rm -rf "$desktop/resources/hub/linux-x64" "$desktop/resources/hub/linux-arm64"
  find "$desktop/release" -maxdepth 1 -type f \( -name '*.AppImage' -o -name '*.deb' \) -exec cp {} "$OUT/linux/" \;
  rm -rf "$desktop/release"
}
images >"$OUT/logs/images.log" 2>&1 &
img=$!
linux_app >"$OUT/logs/linux-app.log" 2>&1 &
app=$!
wait $img || fail_with "the images" "$OUT/logs/images.log"
note "images: $(tr '\n' ' ' <"$OUT/images.txt")"
wait $app || fail_with "the Linux app" "$OUT/logs/linux-app.log"
note "Linux app: $(cd "$OUT/linux" && printf '%s ' *)"
rm -rf "$BIN"
