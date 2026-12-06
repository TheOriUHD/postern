#!/usr/bin/env bash
# End-to-end test of the Linux app's updater (src/main/updater.ts), in Docker under Xvfb:
#
#   1. builds the AppImage and the .deb at version A and at version B (this machine's Docker architecture),
#   2. makes a feed for B, signed with the real update-signing key (scripts/release/make-feed.mjs),
#   3. in a Debian container: installs A's .deb, starts it, and expects it to find B, check the signature, download,
#      install it (as root: apt-get, no pkexec) and restart as B;
#      runs A's AppImage, and expects the file to be replaced by B's in place and B to start;
#      and with a feed whose signature is wrong, expects A to refuse it and stay A.
#
#   apps/desktop/scripts/update-e2e.sh [--keep]
#   apps/desktop/scripts/update-e2e.sh --publish-local <persist dir> [--feed-url http://host.docker.internal:8787]
#
# Without options the feed is served inside the container by python's http.server. With --publish-local the feed
# goes into wrangler dev's local bucket (scripts/release/publish-feed.mjs --local) and the app reads it through the
# Worker (deploy/cloudflare), which must be running: npx wrangler@4 dev --local --persist-to <dir> --ip 0.0.0.0. Needs Docker, the signing key (~/.postern-release/update-signing.key) and
# `pnpm install`. Cleans up its builds and the image unless --keep.
set -euo pipefail
DESKTOP="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ROOT="$(cd "$DESKTOP/../.." && pwd)"
A="${POSTERN_E2E_FROM:-0.9.0}"
B="${POSTERN_E2E_TO:-0.9.1}"
FEED_URL=""
PERSIST=""
KEEP=0
while [ $# -gt 0 ]; do
  case "$1" in
    --feed-url) FEED_URL="$2"; shift 2 ;;
    --publish-local) PERSIST="$2"; FEED_URL="${FEED_URL:-http://host.docker.internal:8787}"; shift 2 ;;
    --keep) KEEP=1; shift ;;
    *) echo "unknown argument $1" >&2; exit 2 ;;
  esac
done
# Under $HOME: Docker Desktop and Colima share the home folder with their VM, not /tmp.
WORK="${POSTERN_E2E_WORK:-$HOME/.postern-release/update-e2e}"
rm -rf "$WORK"
IMAGE=postern-update-e2e:local
case "$(docker info --format '{{.Architecture}}')" in
  aarch64|arm64) EB_ARCH=arm64 ;;
  x86_64|amd64) EB_ARCH=x64 ;;
  *) echo "unsupported Docker architecture" >&2; exit 1 ;;
esac
cleanup() {
  if [ "$KEEP" -eq 0 ]; then
    rm -rf "$WORK" "$DESKTOP/release"
    docker image rm -f "$IMAGE" >/dev/null 2>&1 || true
  else
    echo "kept $WORK and the image $IMAGE" >&2
  fi
}
trap cleanup EXIT

build() { # version → $WORK/<version>/
  rm -rf "$DESKTOP/release"
  (cd "$DESKTOP" && node scripts/dist.mjs --linux AppImage deb --"$EB_ARCH" --publish never --version "$1") >"$WORK/build-$1.log" 2>&1 \
    || { tail -20 "$WORK/build-$1.log"; exit 1; }
  mkdir -p "$WORK/$1"
  cp "$DESKTOP"/release/*.AppImage "$DESKTOP"/release/*.deb "$WORK/$1/"
  rm -rf "$DESKTOP/release"
  echo "built $1: $(ls "$WORK/$1" | tr '\n' ' ')"
}
mkdir -p "$WORK"
build "$A"
build "$B"

# B's feed, signed with the real key (the app only trusts that one), and a copy whose signatures are wrong.
node "$ROOT/scripts/release/make-feed.mjs" "$WORK/$B" --version "$B" --out "$WORK/feed" --no-image >/dev/null
node "$ROOT/scripts/release/verify-feed.mjs" "$WORK/feed" | tail -1
mkdir -p "$WORK/badfeed/stable"
cp -R "$WORK/feed/stable/$B" "$WORK/badfeed/stable/"
node -e '
const fs = require("fs");
const [src, dst] = process.argv.slice(1);
const m = JSON.parse(fs.readFileSync(src, "utf8"));
const sigs = Object.values(m.files).filter((e) => e.sig).map((e) => e.sig);
Object.values(m.files).forEach((e, i) => { if (e.sig) e.sig = sigs[(i + 1) % sigs.length]; });  // each entry gets another file'"'"'s signature
fs.writeFileSync(dst, JSON.stringify(m));
' "$WORK/feed/stable/latest.json" "$WORK/badfeed/stable/latest.json"
if [ -n "$PERSIST" ]; then
  node "$ROOT/scripts/release/publish-feed.mjs" "$WORK/feed" --version "$B" --local --persist-to "$PERSIST" | tail -1
fi

cat >"$WORK/Dockerfile" <<'EOF'
FROM debian:bookworm-slim
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      xvfb xauth python3 dbus-x11 ca-certificates curl \
 && rm -rf /var/lib/apt/lists/*
EOF
docker build -q -t "$IMAGE" "$WORK" >/dev/null

cat >"$WORK/inside.sh" <<'EOF'
#!/usr/bin/env bash
# Runs in the container. /work has A/, B/, feed/, badfeed/.
set -uo pipefail
A="$1"; B="$2"; FEED="$3"
fail() { echo "FAIL: $*"; for f in /tmp/*-out.log; do echo "--- $f"; tail -25 "$f"; done; exit 1; }
wait_log() { # file pattern seconds
  for _ in $(seq "$3"); do grep -q "$2" "$1" 2>/dev/null && return 0; sleep 1; done
  echo "--- $1"; tail -30 "$1" 2>/dev/null; return 1
}
export POSTERN_UPDATE_FIRST_CHECK_MS=2000 POSTERN_UPDATE_RESTART_WHEN_READY=1 ELECTRON_DISABLE_GPU=1
if [ -z "$FEED" ]; then
  (cd /work/feed && python3 -m http.server 8000 >/dev/null 2>&1 &)
  FEED=http://127.0.0.1:8000
fi
BAD=http://127.0.0.1:8001
(cd /work/badfeed && python3 -m http.server 8001 >/dev/null 2>&1 &)
sleep 1
curl -fsS "$FEED/stable/latest.json" | grep -q "\"version\": \"$B\"" || fail "the feed at $FEED doesn't offer $B"

echo "== .deb: install $A, expect it to update itself to $B"
apt-get update -qq >/dev/null && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq /work/A/*.deb >/dev/null 2>&1 || fail "installing $A's .deb"
[ "$(dpkg-query -W -f '${Version}' postern)" = "$A" ] || fail "dpkg doesn't list postern $A"
export HOME=/tmp/deb-home; mkdir -p $HOME
POSTERN_UPDATE_FEED="$FEED" xvfb-run -a /opt/Postern/postern --no-sandbox >/tmp/deb-out.log 2>&1 &
LOG=$HOME/.config/Postern/logs/desktop.log
wait_log $LOG "Postern $A (deb" 60 || fail "$A didn't start"
wait_log $LOG "downloading Postern $B" 60 || fail "$A didn't find $B"
wait_log $LOG "install finished (0)" 120 || fail "the .deb wasn't installed"
wait_log $LOG "Postern $B (deb" 60 || fail "$B didn't start after the update"
[ "$(dpkg-query -W -f '${Version}' postern)" = "$B" ] || fail "dpkg lists $(dpkg-query -W -f '${Version}' postern), not $B"
grep "\[update\]" $LOG | sed 's/^/   /'
pkill -f /opt/Postern/postern; sleep 2
echo "PASS deb: $A → $B"

echo "== AppImage: run $A, expect the file to be replaced by $B in place"
export HOME=/tmp/appimage-home; mkdir -p $HOME/Apps
cp /work/A/*.AppImage $HOME/Apps/Postern.AppImage; chmod +x $HOME/Apps/Postern.AppImage
want=$(python3 -c "import json,sys;m=json.load(open('/work/feed/stable/latest.json'));print([e['sha512'] for k,e in m['files'].items() if k.endswith('-appimage')][0])")
APPIMAGE_EXTRACT_AND_RUN=1 POSTERN_UPDATE_FEED="$FEED" xvfb-run -a $HOME/Apps/Postern.AppImage --no-sandbox >/tmp/appimage-out.log 2>&1 &
LOG=$HOME/.config/Postern/logs/desktop.log
wait_log $LOG "Postern $A (appimage" 90 || fail "$A's AppImage didn't start"
wait_log $LOG "Postern $B is ready" 120 || fail "$A didn't get $B"
wait_log $LOG "Postern $B (appimage" 90 || fail "$B didn't start from the replaced file"
have=$(python3 -c "import hashlib,base64;print(base64.b64encode(hashlib.sha512(open('$HOME/Apps/Postern.AppImage','rb').read()).digest()).decode())")
[ "$have" = "$want" ] || fail "the AppImage on disk isn't $B's"
[ -x $HOME/Apps/Postern.AppImage ] || fail "the replaced AppImage isn't executable"
[ "$(ls -A $HOME/Apps)" = "Postern.AppImage" ] || fail "left files beside the AppImage: $(ls -A $HOME/Apps)"
grep "\[update\]" $LOG | sed 's/^/   /'
pkill -f appimage_extracted; pkill -f Postern.AppImage; sleep 2
echo "PASS AppImage: $A → $B, replaced in place"

echo "== wrong signatures: $A must refuse $B"
export HOME=/tmp/bad-home; mkdir -p $HOME/Apps
cp /work/A/*.AppImage $HOME/Apps/Postern.AppImage; chmod +x $HOME/Apps/Postern.AppImage
before=$(sha512sum $HOME/Apps/Postern.AppImage)
APPIMAGE_EXTRACT_AND_RUN=1 POSTERN_UPDATE_FEED="$BAD" xvfb-run -a $HOME/Apps/Postern.AppImage --no-sandbox >/tmp/bad-out.log 2>&1 &
LOG=$HOME/.config/Postern/logs/desktop.log
wait_log $LOG "not signed with Postern's key" 90 || fail "the wrong signature wasn't refused"
grep -q "downloading Postern" $LOG && fail "it downloaded despite the wrong signature"
[ "$(sha512sum $HOME/Apps/Postern.AppImage)" = "$before" ] || fail "the AppImage changed"
grep "\[update\]" $LOG | sed 's/^/   /'
echo "PASS refused: $A stays $A"
EOF
chmod +x "$WORK/inside.sh"
mkdir -p "$WORK/A" "$WORK/B"
mv "$WORK/$A"/* "$WORK/A/"; mv "$WORK/$B"/* "$WORK/B/"
docker run --rm --add-host host.docker.internal:host-gateway -v "$WORK:/work" "$IMAGE" /work/inside.sh "$A" "$B" "$FEED_URL"
