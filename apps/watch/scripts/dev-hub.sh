#!/bin/bash
# A throwaway local Hub with devmail for the watch app, and a watch sign-in made the way the
# iPhone makes one (apps/mobile/src/lib/watch.ts): a companion device of a signed-in "phone"
# (POST /devices/current/companions), or with PAIRING=1 (what the phone does with a Hub from
# before companion devices) a pairing code claimed as "Apple Watch" and approved by the phone.
# Never a real Hub or real credentials: everything lives in a temporary folder.
#
#   apps/watch/scripts/dev-hub.sh start    build + start, write build/dev-hub.env
#   apps/watch/scripts/dev-hub.sh stop     stop it and delete the folder
#   STORE=1 apps/watch/scripts/dev-hub.sh start    only a few short, tidy mails, for the App Store
#                                                  screenshots (takes ~3 minutes, so times differ)
#
# build/dev-hub.env holds POSTERN_DEV_HUB_URL / POSTERN_DEV_HUB_TOKEN / POSTERN_DEV_DEVICE_ID
# (the DEBUG hook in App/CredentialStore.swift) and PHONE_TOKEN (the "phone" session, for checks).
set -euo pipefail

here="$(cd "$(dirname "$0")/.." && pwd)"
repo="$(cd "$here/../.." && pwd)"
state="$here/build/dev-hub.env"
hub_port=48080; imap_port=41143; smtp_port=41025; ctl_port=41080
hub="http://127.0.0.1:$hub_port"
devmail="http://127.0.0.1:$ctl_port"

stop() {
  if [ -f "$state" ]; then
    # shellcheck disable=SC1090
    source "$state"
    kill "${HUB_PID:-}" "${DEVMAIL_PID:-}" 2>/dev/null || true
    [ -n "${WORK:-}" ] && [ -d "$WORK" ] && rm -rf "$WORK"
    rm -f "$state"
    echo "stopped"
  fi
}

if [ "${1:-start}" = "stop" ]; then stop; exit 0; fi
stop >/dev/null 2>&1 || true
mkdir -p "$here/build"
work="$(mktemp -d "${TMPDIR:-/tmp}/postern-watch-dev.XXXXXX")"

echo "building the Hub and devmail…"
(cd "$repo/hub" && go build -o "$work/postern-hub" ./cmd/hub && go build -o "$work/devmail" ./cmd/devmail)

seed=true
[ "${STORE:-0}" = "1" ] && seed=false
nohup "$work/devmail" --seed="$seed" --imap "127.0.0.1:$imap_port" --smtp "127.0.0.1:$smtp_port" --http "127.0.0.1:$ctl_port" >"$work/devmail.log" 2>&1 &
devmail_pid=$!
POSTERN_DEV=1 POSTERN_BACKUP_INTERVAL=0 nohup "$work/postern-hub" serve --data-dir "$work/hub" --listen "127.0.0.1:$hub_port" >"$work/hub.log" 2>&1 &
hub_pid=$!

wait_url() { for _ in $(seq 1 100); do curl -fsS "$1" >/dev/null 2>&1 && return 0; sleep 0.3; done; echo "no answer from $1" >&2; exit 1; }
wait_url "$devmail/accounts"
wait_url "$hub/api/v1/info"

post() { # path json [token]
  if [ -n "${3:-}" ]; then
    curl -fsS -X POST "$hub$1" -H "Content-Type: application/json" -H "X-MC-Client: ios" -H "Authorization: Bearer $3" --data "$2"
  else
    curl -fsS -X POST "$hub$1" -H "Content-Type: application/json" -H "X-MC-Client: ios" --data "$2"
  fi
}
field() { python3 -c 'import json,sys; d=json.load(sys.stdin)
for k in sys.argv[1].split("."): d=d[k]
print(d)' "$1"; }

password="$(python3 -c 'import secrets; print(secrets.token_urlsafe(18))')"
admin="$(post /api/v1/setup "{\"hubName\":\"Watch Dev Hub\",\"name\":\"Pat Example\",\"email\":\"pat@example.test\",\"password\":\"$password\",\"client\":\"ios\",\"deviceName\":\"Setup\"}" | field token)"
for m in "work #2f5fe8" "personal #e8632f"; do
  set -- $m
  post /api/v1/mailboxes "{\"kind\":\"password\",\"email\":\"you@$1.test\",\"displayName\":\"Pat Example\",\"username\":\"you@$1.test\",\"password\":\"devpass\",\"color\":\"$2\",\"imap\":{\"host\":\"127.0.0.1\",\"port\":$imap_port,\"security\":\"none\"},\"smtp\":{\"host\":\"127.0.0.1\",\"port\":$smtp_port,\"security\":\"none\"}}" "$admin" >/dev/null
done
# The screenshot Hub keeps whole mail (previews), as it does while the web app is in use. Without this
# a Hub nobody opens in a browser keeps headers only, and rows have no preview line.
if [ "${STORE:-0}" = "1" ]; then
  curl -fsS -X PATCH "$hub/api/v1/settings" -H "Content-Type: application/json" -H "X-MC-Client: ios" \
    -H "Authorization: Bearer $admin" --data '{"account":{"hubMailCopy":"always"}}' >/dev/null
fi
post /api/v1/templates '{"name":"Got it","html":"<p>Got it, thanks!</p>"}' "$admin" >/dev/null || true

# Sent mail through devmail; prints its Message-ID.
send() { curl -fsS -X POST "$devmail/send" -H "Content-Type: application/json" --data "$1" | python3 -c 'import json,sys; print(json.load(sys.stdin)["messageId"])'; }

if [ "${STORE:-0}" = "1" ]; then
  # Names and subjects short enough to show whole on a 41 mm watch.
  send '{"from":"Ada Park <ada@example.test>","to":["you@personal.test"],"subject":"Trail photos","text":"Found the ones from Sunday. The ridge shot is my favourite."}' >/dev/null
  sleep 70
  send '{"from":"Railway <tickets@example.test>","to":["you@work.test"],"subject":"Your ticket","text":"To Hamburg, Friday 17:04. Seat 42."}' >/dev/null
  sleep 70
  first="$(send '{"from":"Maya Chen <maya@example.test>","to":["you@work.test"],"subject":"Lunch Friday?","text":"Try the new spot?"}')"
  sleep 70
  send "{\"from\":\"Leo Ward <leo@example.test>\",\"to\":[\"you@work.test\"],\"cc\":[\"Maya Chen <maya@example.test>\"],\"subject\":\"Re: Lunch Friday?\",\"inReplyTo\":\"$first\",\"text\":\"Count me in. I'll book a table for 12:30.\"}" >/dev/null
else
  # A conversation that shows what the watch does with replies, quotes and pictures.
  first="$(send '{"from":"Priya Raman <priya@example.test>","to":["you@work.test"],"subject":"Lunch on Friday?","text":"Hi Pat,\n\nShall we try the new place on Friday? I can book a table for 12:30.\n\nPriya"}')"
  sleep 1
  send "{\"from\":\"Kwame Mensah <kwame@example.test>\",\"to\":[\"you@work.test\"],\"cc\":[\"priya@example.test\"],\"subject\":\"Re: Lunch on Friday?\",\"inReplyTo\":\"$first\",\"html\":\"<div>Count me in! I&rsquo;ll bring the <b>slides</b> from Tuesday so we can go through them.</div><div><br></div><div>Here is the whiteboard from the meeting:</div><div><img src=\\\"https://example.test/whiteboard.jpg\\\" width=\\\"600\\\"></div><div>See you there,<br>Kwame</div><div class=\\\"gmail_quote\\\"><div>On Thu, Priya Raman &lt;priya@example.test&gt; wrote:</div><blockquote>Shall we try the new place on Friday?</blockquote></div>\"}" >/dev/null
fi

# The phone: an app sign-in like the one on the owner's iPhone.
phone="$(post /api/v1/auth/login "{\"email\":\"pat@example.test\",\"password\":\"$password\",\"client\":\"ios\",\"deviceName\":\"Dev iPhone\"}" | field token)"

# The watch hand-over, exactly as apps/mobile/src/lib/watch.ts does it: a companion of the phone,
# or the pairing flow when the Hub has no companion route (404).
companion_status=skipped
if [ "${PAIRING:-0}" != "1" ]; then
  companion_status="$(curl -sS -o "$work/companion.json" -w '%{http_code}' -X POST "$hub/api/v1/devices/current/companions" \
    -H "Content-Type: application/json" -H "X-MC-Client: ios" -H "Authorization: Bearer $phone" \
    --data '{"client":"watchos","deviceName":"Apple Watch"}')"
fi
if [ "${PAIRING:-0}" != "1" ] && [ "$companion_status" = "201" ]; then
  watch_token="$(field token < "$work/companion.json")"
  watch_device="$(field device.id < "$work/companion.json")"
  how="companion"
elif [ "${PAIRING:-0}" = "1" ] || [ "$companion_status" = "404" ] || [ "$companion_status" = "405" ]; then
code="$(post /api/v1/pairing '{}' "$phone" | field code)"
claim="$(post /api/v1/pairing/claim "{\"code\":\"$code\",\"client\":\"ios\",\"deviceName\":\"Apple Watch\"}")"
claim_id="$(echo "$claim" | field claimId)"
poll_token="$(echo "$claim" | field pollToken)"
post "/api/v1/pairing/claims/$claim_id/approve" '{}' "$phone" >/dev/null
auth="$(curl -fsS "$hub/api/v1/pairing/claims/$claim_id?pollToken=$poll_token" -H "X-MC-Client: ios")"
[ "$(echo "$auth" | field status)" = "approved" ] || { echo "pairing was not approved: $auth" >&2; exit 1; }
watch_token="$(echo "$auth" | field auth.token)"
watch_device="$(echo "$auth" | field auth.device.id)"
  how="pairing"
else
  echo "companion sign-in failed: HTTP $companion_status $(cat "$work/companion.json")" >&2; exit 1
fi

# Give the first sync a moment so the Inbox has mail when the watch opens.
for _ in $(seq 1 60); do
  n="$(curl -fsS "$hub/api/v1/threads?view=inbox&limit=1" -H "Authorization: Bearer $watch_token" | python3 -c 'import json,sys; print(len(json.load(sys.stdin).get("threads") or []))' 2>/dev/null || echo 0)"
  [ "$n" != "0" ] && break
  sleep 1
done

cat >"$state" <<EOF
WORK=$work
HUB_PID=$hub_pid
DEVMAIL_PID=$devmail_pid
HUB=$hub
DEVMAIL=$devmail
POSTERN_DEV_HUB_URL=$hub
POSTERN_DEV_HUB_TOKEN=$watch_token
POSTERN_DEV_DEVICE_ID=$watch_device
PHONE_TOKEN=$phone
EOF
chmod 600 "$state"
echo "dev Hub $hub (logs in $work), watch device $watch_device ($how); settings in build/dev-hub.env"
curl -fsS "$hub/api/v1/devices" -H "Authorization: Bearer $phone" | python3 -c 'import json,sys
ds=json.load(sys.stdin)["devices"]; names={d["id"]: d["name"] for d in ds}
for d in ds: print("  device:", d["name"], "·", d["client"], "·", d.get("platform",""), ("· with " + names.get(d["parentId"], "?")) if d.get("parentId") else "")'
# The watch never gets mailbox credentials.
echo "  vault with the watch's token: HTTP $(curl -sS -o /dev/null -w '%{http_code}' "$hub/api/v1/vault/mailboxes" -H "Authorization: Bearer $watch_token")"
