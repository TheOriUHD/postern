#!/bin/sh
# Starts the App Review demo Hub from nothing: devmail (fake mailboxes you@work.test and
# you@personal.test, filled with made-up mail, a new message every DEMO_TRICKLE), then the Hub on a
# private port to create the reviewer's account and add both mailboxes, then the Hub on :8080 for
# the world. Every container start is a fresh demo; nothing is kept.
#
# DEMO_EMAIL / DEMO_PASSWORD: the reviewer's sign-in (the password is a Worker secret).
set -eu

: "${DEMO_EMAIL:?}" "${DEMO_PASSWORD:?}"
export POSTERN_DATA_DIR=/data POSTERN_KEY_FILE=/key/hub.key POSTERN_BACKUP_INTERVAL=0 \
  POSTERN_UPDATE_FEED=off POSTERN_LOG_FORMAT=json
private=http://127.0.0.1:8081

devmail --imap 127.0.0.1:1143 --smtp 127.0.0.1:1025 --http 127.0.0.1:1080 \
  --per-account "${DEMO_PER_ACCOUNT:-120}" --days 30 --trickle "${DEMO_TRICKLE:-20m}" &

POSTERN_LISTEN=127.0.0.1:8081 postern-hub serve &
hub=$!

wait_for() { i=0; until curl -fsS -o /dev/null "$1"; do i=$((i + 1)); [ $i -lt 150 ] || { echo "demo: no answer from $1" >&2; exit 1; }; sleep 0.2; done; }
wait_for http://127.0.0.1:1080/accounts
wait_for $private/api/v1/info

post() { # path json [token]
  curl -fsS -X POST "$private$1" -H 'Content-Type: application/json' -H 'X-MC-Client: ios' \
    ${3:+-H "Authorization: Bearer $3"} --data "$2"
}

token=$(post /api/v1/setup "$(jq -n --arg e "$DEMO_EMAIL" --arg p "$DEMO_PASSWORD" \
  '{hubName: "Postern Demo", name: "Pat Example", email: $e, password: $p, client: "ios", deviceName: "Demo setup"}')" | jq -r .token)

for m in "work #2f5fe8" "personal #e8632f"; do
  # shellcheck disable=SC2086 # split into the domain and the colour
  set -- $m
  post /api/v1/mailboxes "$(jq -n --arg d "$1" --arg c "$2" '{kind: "password", email: "you@\($d).test",
    displayName: "Pat Example", username: "you@\($d).test", password: "devpass", color: $c,
    imap: {host: "127.0.0.1", port: 1143, security: "none"}, smtp: {host: "127.0.0.1", port: 1025, security: "none"}}')" "$token" >/dev/null
done
post /api/v1/templates '{"name":"Got it","html":"<p>Got it, thanks!</p>"}' "$token" >/dev/null || true

# Let the first sync finish so the inbox is full when the reviewer signs in.
i=0
until [ "$(curl -fsS "$private/api/v1/threads?view=inbox&limit=1" -H "Authorization: Bearer $token" | jq '.threads | length')" != 0 ]; do
  i=$((i + 1)); [ $i -lt 120 ] || break; sleep 0.5
done
sleep 3

kill "$hub"; wait "$hub" 2>/dev/null || true
echo "demo: ready"
POSTERN_LISTEN=0.0.0.0:8080 exec postern-hub serve
