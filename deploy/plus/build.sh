#!/usr/bin/env bash
# Build a Postern+ server bundle: postern-plus and postern-hub for Linux, the
# portal, and these deploy files, as one tarball for install.sh.
#
# Usage: deploy/plus/build.sh [--arch amd64|arm64] [--out DIR]
#   → DIR/postern-plus-<version>-linux-<arch>.tar.gz (default DIR: dist/plus)
#
# On the server: tar xzf the bundle, then sudo ./postern-plus-bundle/install.sh
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
arch=amd64
out="$ROOT/dist/plus"
while [ $# -gt 0 ]; do
  case "$1" in
    --arch) arch="$2"; shift 2 ;;
    --out) out="$2"; shift 2 ;;
    -h|--help) sed -n '2,9p' "$0"; exit 0 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done
case "$out" in /*) ;; *) out="$ROOT/$out" ;; esac

version="$(git -C "$ROOT" describe --tags --always --dirty 2>/dev/null || echo 0.0.0-dev)"
version="${version#v}" # the tag is v0.12.0, the version 0.12.0, as in every other build
commit="$(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo unknown)"
date="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT
b="$stage/postern-plus-bundle"
mkdir -p "$b/bin" "$b/portal"

echo "==> Hub (with the web app) for linux/$arch"
"$ROOT/scripts/build-hub.sh" --target "linux/$arch" --out "$b/bin" --name postern-hub --version "$version"

echo "==> postern-plus for linux/$arch"
ldflags="-s -w -X postern/hub/internal/version.Version=${version} -X postern/hub/internal/version.Commit=${commit} -X postern/hub/internal/version.Date=${date}"
(cd "$ROOT/hub" && GOWORK=off CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags "$ldflags" -o "$b/bin/postern-plus" ./cmd/plus)

echo "==> Portal"
(cd "$ROOT" && pnpm -s --filter @postern/plus build)
cp -R "$ROOT/apps/plus/dist/." "$b/portal/"

cp "$ROOT/deploy/plus/"{install.sh,postern-plus-admin,postern-plus-dbus.conf,postern-plus-backup,postern-plus-restore-hub,postern-plus-update-hub,postern-plus-backup.service,postern-plus-backup.timer,backup.env.example,Caddyfile,postern-plus.service,postern-hub@.service,50-postern-plus.rules,journald-postern.conf,plus.env.example} "$b/"
echo "$version" > "$b/VERSION"

mkdir -p "$out"
tarball="$out/postern-plus-${version}-linux-${arch}.tar.gz"
# COPYFILE_DISABLE: no macOS metadata (._ files, xattr headers GNU tar warns about).
COPYFILE_DISABLE=1 tar -C "$stage" --no-xattrs -czf "$tarball" postern-plus-bundle 2>/dev/null || COPYFILE_DISABLE=1 tar -C "$stage" -czf "$tarball" postern-plus-bundle
echo "==> $tarball"
