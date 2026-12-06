#!/bin/bash
# UI tests (PosternUITests) against a throwaway local Hub with devmail. Never a real Hub or real
# credentials: everything lives in a temporary folder and is stopped at the end.
#
#   apps/mac/scripts/ui-test.sh                       all UI tests (light), screenshots to build/screenshots
#   apps/mac/scripts/ui-test.sh ScreenshotTour        one class (or Class/testMethod)
#
# Needs an unlocked, signed-in Mac session (the test runner is signed and drives the screen),
# Xcode, Go and python3. The first run asks once to let Xcode's runner control the computer
# (System Settings ▸ Privacy & Security ▸ Accessibility).
set -euo pipefail

here="$(cd "$(dirname "$0")/.." && pwd)"
repo="$(cd "$here/../.." && pwd)"
only="${1:-}"
work="$(mktemp -d "${TMPDIR:-/tmp}/postern-ui.XXXXXX")"
hub_port=38080; imap_port=31143; smtp_port=31025; ctl_port=31080
hub="http://127.0.0.1:$hub_port"
devmail="http://127.0.0.1:$ctl_port"
pids=()
cleanup() { for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done; }
trap cleanup EXIT

echo "building the Hub and devmail…"
(cd "$repo/hub" && go build -o "$work/postern-hub" ./cmd/hub && go build -o "$work/devmail" ./cmd/devmail)

"$work/devmail" --imap "127.0.0.1:$imap_port" --smtp "127.0.0.1:$smtp_port" --http "127.0.0.1:$ctl_port" >"$work/devmail.log" 2>&1 &
pids+=($!)
POSTERN_DEV=1 POSTERN_BACKUP_INTERVAL=0 "$work/postern-hub" serve --data-dir "$work/hub" --listen "127.0.0.1:$hub_port" >"$work/hub.log" 2>&1 &
pids+=($!)

wait_url() { for _ in $(seq 1 100); do curl -fsS "$1" >/dev/null 2>&1 && return 0; sleep 0.3; done; echo "no answer from $1" >&2; exit 1; }
wait_url "$devmail/accounts"
wait_url "$hub/api/v1/info"

post() { # path json [token] → response body
  if [ -n "${3:-}" ]; then
    curl -fsS -X POST "$hub$1" -H "Content-Type: application/json" -H "X-MC-Client: ios" -H "Authorization: Bearer $3" --data "$2"
  else
    curl -fsS -X POST "$hub$1" -H "Content-Type: application/json" -H "X-MC-Client: ios" --data "$2"
  fi
}
field() { python3 -c 'import json,sys; print(json.load(sys.stdin)[sys.argv[1]])' "$1"; }

password="$(python3 -c 'import secrets; print(secrets.token_urlsafe(18))')"
admin="$(post /api/v1/setup "{\"hubName\":\"UI Test Hub\",\"name\":\"Pat\",\"email\":\"pat@example.test\",\"password\":\"$password\",\"client\":\"ios\",\"deviceName\":\"Setup\"}" | field token)"
for m in "work #2f5fe8" "personal #e8632f"; do
  set -- $m
  post /api/v1/mailboxes "{\"kind\":\"password\",\"email\":\"you@$1.test\",\"displayName\":\"You\",\"username\":\"you@$1.test\",\"password\":\"devpass\",\"color\":\"$2\",\"imap\":{\"host\":\"127.0.0.1\",\"port\":$imap_port,\"security\":\"none\"},\"smtp\":{\"host\":\"127.0.0.1\",\"port\":$smtp_port,\"security\":\"none\"}}" "$admin" >/dev/null
done
post /api/v1/spaces '{"name":"Work","color":"#2f5fe8","mailboxIds":[]}' "$admin" >/dev/null
# Token sessions: "web" and "desktop" logins get a cookie, so the tests sign in as app clients.
login() { post /api/v1/auth/login "{\"email\":\"pat@example.test\",\"password\":\"$password\",\"client\":\"$1\",\"deviceName\":\"$2\"}" | field token; }
app_token="$(login ios "Mac UI test")"
api_token="$(login android "UI test runner")"

# Give the first sync a moment so the Inbox has mail when the app opens.
for _ in $(seq 1 60); do
  n="$(curl -fsS "$hub/api/v1/threads?view=inbox&limit=1" -H "Authorization: Bearer $api_token" | python3 -c 'import json,sys; d=json.load(sys.stdin); print(len(d.get("items", d.get("threads", [])) if isinstance(d, dict) else d))' 2>/dev/null || echo 0)"
  [ "$n" != "0" ] && break
  sleep 1
done

if [ -n "${POSTERN_UI_SETUP_ONLY:-}" ]; then
  echo "setup only: hub $hub, $(curl -fsS "$devmail/accounts" | head -c 200)"
  echo "app token: ${#app_token} chars, api token: ${#api_token} chars"
  exit 0
fi

shots="$here/build/screenshots"
mkdir -p "$shots"
echo "dev Hub $hub (logs in $work); running the UI tests…"
args=(-scheme PosternUITests -destination 'platform=macOS' -derivedDataPath "$here/build/DerivedData-ui")
[ -n "$only" ] && args+=("-only-testing:PosternUITests/$only")
cd "$here"
xcodegen -q
set +e
TEST_RUNNER_POSTERN_UI_HUB="$hub" \
TEST_RUNNER_POSTERN_UI_TOKEN="$app_token" \
TEST_RUNNER_POSTERN_UI_API_TOKEN="$api_token" \
TEST_RUNNER_POSTERN_UI_DEVMAIL="$devmail" \
TEST_RUNNER_POSTERN_UI_SHOTS="$shots" \
  xcodebuild test "${args[@]}" -resultBundlePath "$work/UITests.xcresult" 2>&1 | tee "$work/xcodebuild.log" | grep -E "Test Case|error:|TEST (SUCCEEDED|FAILED)"
status=${PIPESTATUS[0]}
set -e
echo "result bundle: $work/UITests.xcresult · screenshots: $shots"
exit "$status"
