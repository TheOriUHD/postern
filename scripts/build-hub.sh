#!/usr/bin/env bash
# Build the Postern Hub: the web app embedded into one static Go binary.
#
# Usage:
#   scripts/build-hub.sh [--target os/arch[,os/arch...]] [--out DIR] [--name NAME]
#                        [--skip-web] [--web-only] [--version V]
#
#   (no flags)        Build the web app, embed it, build a native binary → hub/bin/postern-hub
#   --target LIST     Cross-compile, e.g. linux/amd64,linux/arm64,darwin/arm64,windows/amd64
#                     → hub/bin/postern-hub-<os>-<arch>[.exe]
#   --out DIR         Output directory (default hub/bin). A relative DIR is resolved
#                     against the repository root, so it works from any directory.
#   --name NAME       Output base name (default "postern-hub"). With exactly one target the
#                     binary is written as DIR/NAME[.exe] (no os/arch suffix).
#   --skip-web        Do not build or copy the web app (use what is already embedded)
#   --web-only        Only build the web app and copy it into hub/internal/webui/dist
#   --version V       Version string (default: git describe, else 0.0.0-dev)
#
# Environment: COMMIT and DATE override the commit hash and build date.
#
# Examples:
#   scripts/build-hub.sh
#   scripts/build-hub.sh --skip-web --target linux/amd64,linux/arm64
#   scripts/build-hub.sh --target darwin/arm64 --out apps/desktop/resources/hub --name hub --skip-web
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
HUB_DIR="$ROOT/hub"
WEB_DIR="$ROOT/apps/web"
EMBED_DIR="$HUB_DIR/internal/webui/dist"
VERSION_PKG="postern/hub/internal/version"

targets=""
out_dir=""
out_set=0
name="postern-hub"
name_set=0
skip_web=0
web_only=0
version=""

die() { echo "build-hub: error: $*" >&2; exit 1; }
log() { echo "build-hub: $*" >&2; }

usage() {
  sed -n '2,25p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
}

while [ $# -gt 0 ]; do
  case "$1" in
    --target|--targets) [ $# -ge 2 ] || die "$1 needs a value"; targets="$2"; shift 2 ;;
    --target=*|--targets=*) targets="${1#*=}"; shift ;;
    --out) [ $# -ge 2 ] || die "--out needs a value"; out_dir="$2"; out_set=1; shift 2 ;;
    --out=*) out_dir="${1#*=}"; out_set=1; shift ;;
    --name) [ $# -ge 2 ] || die "--name needs a value"; name="$2"; name_set=1; shift 2 ;;
    --name=*) name="${1#*=}"; name_set=1; shift ;;
    --version) [ $# -ge 2 ] || die "--version needs a value"; version="$2"; shift 2 ;;
    --version=*) version="${1#*=}"; shift ;;
    --skip-web) skip_web=1; shift ;;
    --web-only) web_only=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) die "unknown argument: $1 (see --help)" ;;
  esac
done

[ "$skip_web" -eq 1 ] && [ "$web_only" -eq 1 ] && die "--skip-web and --web-only cannot be combined"

# ── Web app ────────────────────────────────────────────────────────────────
build_web() {
  if [ ! -f "$WEB_DIR/package.json" ]; then
    log "warning: apps/web has no package.json yet; keeping the embedded placeholder web app"
    return 0
  fi
  command -v pnpm >/dev/null 2>&1 || die "pnpm is required to build the web app (or pass --skip-web)"
  log "building web app (pnpm --filter @postern/web build)"
  (cd "$ROOT" && pnpm --filter @postern/web build)
  if [ ! -f "$WEB_DIR/dist/index.html" ]; then
    log "warning: apps/web/dist/index.html not found after build; keeping the embedded placeholder"
    return 0
  fi
  mkdir -p "$EMBED_DIR"
  # Replace everything except .keep (tracked placeholder), then copy the build.
  find "$EMBED_DIR" -mindepth 1 -maxdepth 1 ! -name '.keep' -exec rm -rf {} +
  cp -R "$WEB_DIR/dist/." "$EMBED_DIR/"
  log "embedded web app → ${EMBED_DIR#"$ROOT"/}"
}

if [ "$skip_web" -eq 0 ]; then
  build_web
fi
if [ "$web_only" -eq 1 ]; then
  exit 0
fi

# ── Version info ───────────────────────────────────────────────────────────
if [ -z "$version" ]; then
  version="$(git -C "$ROOT" describe --tags --always --dirty 2>/dev/null || true)"
  version="${version#v}"
  [ -n "$version" ] || version="0.0.0-dev"
fi
commit="${COMMIT:-$(git -C "$ROOT" rev-parse --verify -q HEAD 2>/dev/null || true)}"
date="${DATE:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"
ldflags="-s -w -X ${VERSION_PKG}.Version=${version} -X ${VERSION_PKG}.Commit=${commit} -X ${VERSION_PKG}.Date=${date}"

command -v go >/dev/null 2>&1 || die "go is required"

# ── Output location ────────────────────────────────────────────────────────
if [ -z "$out_dir" ]; then
  out_dir="$HUB_DIR/bin"
fi
case "$out_dir" in
  /*) ;;
  *) out_dir="$ROOT/$out_dir" ;;
esac
mkdir -p "$out_dir"

build_one() {
  # $1 = GOOS, $2 = GOARCH, $3 = output file
  local goos="$1" goarch="$2" output="$3"
  log "go build ${goos}/${goarch} → ${output}"
  (cd "$HUB_DIR" && CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
    go build -trimpath -ldflags "$ldflags" -o "$output" ./cmd/hub)
  echo "$output"
}

if [ -z "$targets" ]; then
  goos="$(cd "$HUB_DIR" && go env GOOS)"
  goarch="$(cd "$HUB_DIR" && go env GOARCH)"
  ext=""
  [ "$goos" = "windows" ] && ext=".exe"
  build_one "$goos" "$goarch" "$out_dir/${name}${ext}"
else
  # Count targets to decide on naming.
  IFS=',' read -r -a target_list <<< "$targets"
  count=0
  for t in "${target_list[@]}"; do
    [ -n "$t" ] && count=$((count + 1))
  done
  [ "$count" -gt 0 ] || die "--target is empty"
  for t in "${target_list[@]}"; do
    [ -n "$t" ] || continue
    case "$t" in
      */*) ;;
      *) die "invalid target '$t' (expected os/arch, e.g. linux/amd64)" ;;
    esac
    goos="${t%%/*}"
    goarch="${t#*/}"
    ext=""
    [ "$goos" = "windows" ] && ext=".exe"
    if [ "$count" -eq 1 ] && { [ "$name_set" -eq 1 ] || [ "$out_set" -eq 1 ]; }; then
      # Single target with an explicit --name/--out: DIR/NAME[.exe]
      output="$out_dir/${name}${ext}"
    else
      output="$out_dir/${name}-${goos}-${goarch}${ext}"
    fi
    build_one "$goos" "$goarch" "$output"
  done
fi
log "done (version ${version})"
