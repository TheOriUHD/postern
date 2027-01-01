#!/usr/bin/env bash
# The Windows self-updater end to end, driven from the Mac (where the update-signing key is):
#   1. syncs apps/windows and hub/ to the Windows machine and builds the Debug app (for the UI test
#      project) and two x64 installers, 0.9.0-test.1 and 0.9.0-test.2 (scripts/package.ps1);
#   2. signs the test feed here: latest-good.json (test.2) and latest-tampered.json (a test.3 whose
#      sha512 is the real test.2 file's, while the test serves a changed copy). Only the size and
#      sha512 come to the Mac and only the signed JSON goes back; the key never leaves this Mac;
#   3. runs InstalledUpdateTests on the Windows desktop (scripts/update-e2e.ps1 via desktop-run.ps1).
#
#   apps/windows/scripts/update-e2e.sh [ssh-host] [remote-dir]      (defaults atelier-win C:/build/postern)
# POSTERN_E2E_INSTANCE picks another dev Hub than 3 (dev-hub.ps1 -Instance) when its ports are taken.
# Screenshots end up in <remote-dir>\apps\windows\build\screenshots on the Windows machine.
set -euo pipefail
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
HOST="${1:-atelier-win}"
DEST="${2:-C:/build/postern}"
WIN="${DEST//\//\\}"
V1=0.9.0-test.1
V2=0.9.0-test.2
V3=0.9.0-test.3
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

"$HERE/sync-to-windows.sh" --with-hub "$HOST" "$DEST"
ssh "$HOST" "pwsh -NoProfile -File $WIN\\apps\\windows\\scripts\\build.ps1 -SkipTests"
for v in "$V1" "$V2"; do
  ssh "$HOST" "pwsh -NoProfile -File $WIN\\apps\\windows\\scripts\\package.ps1 -Version $v -OutDir $WIN\\e2e -Arch x64 -Summary $WIN\\e2e\\$v.json"
done

ssh "$HOST" "Get-Content -Raw $WIN\\e2e\\$V2.json" > "$TMP/v2.json"
node -e '
const fs = require("fs");
const [src, v2, v3, out] = process.argv.slice(1);
const e = JSON.parse(fs.readFileSync(src, "utf8"))["windows-x64-setup"];
fs.writeFileSync(out + "/good.json", JSON.stringify({ version: v2, files: { "windows-x64-setup": { file: `${v2}/${e.file}`, size: e.size, sha512: e.sha512 } } }));
fs.writeFileSync(out + "/tampered.json", JSON.stringify({ version: v3, files: { "windows-x64-setup": { file: `${v3}/Postern-${v3}-Setup-x64.exe`, size: e.size, sha512: e.sha512 } } }));
' "$TMP/v2.json" "$V2" "$V3" "$TMP"
node "$HERE/sign-test-feed.mjs" "$TMP/good.json" "$TMP/latest-good.json"
node "$HERE/sign-test-feed.mjs" "$TMP/tampered.json" "$TMP/latest-tampered.json"
scp -q "$TMP/latest-good.json" "$TMP/latest-tampered.json" "$HOST:$DEST/e2e/"

# Run in the remote PowerShell itself (not a nested pwsh -File), so '-Dir …' stays one argument.
ssh "$HOST" "& '$WIN\\apps\\windows\\scripts\\desktop-run.ps1' -Script '$WIN\\apps\\windows\\scripts\\update-e2e.ps1' -Arguments '-Dir $WIN\\e2e -Instance ${POSTERN_E2E_INSTANCE:-3}' -TimeoutSeconds 2400; exit \$LASTEXITCODE"
