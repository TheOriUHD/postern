# Push relay

Phones only accept push notifications signed with the **app developer's** credentials: Apple
Push Notification service (APNs) for iOS and Firebase Cloud Messaging (FCM) for Android. Your
Hub can't sign those itself, so it hands a tiny, content-free message to the **push relay**,
which forwards it to Apple or Google.

```
Hub ──"device X has news"──▶ Push relay ──▶ APNs / FCM ──▶ phone ──fetches mail──▶ Hub
```

The relay is optional. Without it, phones still update through background refresh, and Android
can use [UnifiedPush](#unifiedpush). Browsers and the desktop app don't need it at all.

## Using the official relay

Set the relay URL on your Hub and restart:

```sh
POSTERN_RELAY_URL=https://relay.example.org   # placeholder: the official URL is published with each release
```

The Hub registers itself on first use (`POST /v1/register`), receives a Hub ID and a secret,
and stores the secret encrypted (`secret:relay`). **Admin → Status** shows whether the relay is
configured and reachable. Then sign in with the mobile app and allow notifications.

## What the relay sees

| | Previews off | With "Show previews on mobile" (the default) |
|---|---|---|
| Device push token | yes (needed to deliver) | yes |
| Type (`mail` or `wake`), thread ID, badge count | yes | yes |
| Sender and subject | **no** | yes (`title` / `body`) |
| Message body, addresses, mailbox credentials | **never** | **never** |

The relay stores only registration data: a random Hub ID, the Hub name and version the Hub
sent, a **hash** of the Hub's secret, and a message counter with the time of the last push. It keeps no device list, no message history, and its
logs never include payloads or full device tokens. Apple and Google see what the relay forwards
to them.

`notifyPreviewOnMobile` is off by default. Users turn it on in their notification settings.

## Running your own relay

**Only useful if you also build the mobile apps yourself.** APNs and FCM tokens are tied to the
app that registered them: a relay with your own Apple key and Firebase project can only reach
apps signed with your bundle ID and your Firebase project. The official App Store and Play Store
apps can only be reached through the official relay.

### 1. Get APNs credentials (iOS)

1. In the Apple Developer portal, open **Certificates, Identifiers & Profiles → Keys** and
   create a key with **Apple Push Notifications service (APNs)** enabled.
2. Download the `.p8` file (you can only download it once). Note the **Key ID** and your
   **Team ID** (top right of the portal, or Membership details).
3. `APNS_TOPIC` is your iOS app's bundle ID.
4. Builds installed from Xcode with a development profile use the **sandbox** APNs servers
   (`APNS_SANDBOX=true`). TestFlight and App Store builds use **production** (the default).

### 2. Get FCM credentials (Android)

1. In the Firebase console, create a project (or use an existing one) and add your Android app
   with its package name.
2. **Project settings → Service accounts → Generate new private key.** This downloads a JSON
   file.
3. Make sure the **Firebase Cloud Messaging API (V1)** is enabled for the project (it is by
   default for new projects).
4. `FCM_PROJECT_ID` defaults to the `project_id` in that JSON file.

You can configure just one of APNs or FCM. Messages for an unconfigured platform fail with
`platform_not_configured`.

### 3. Run it

**Docker:**

```sh
docker run -d --name postern-relay --restart unless-stopped \
  -p 127.0.0.1:8090:8090 \
  -v postern-relay-data:/data \
  -v /srv/relay/secrets:/secrets:ro \
  -e APNS_KEY_FILE=/secrets/AuthKey_ABC123DEFG.p8 \
  -e APNS_KEY_ID=ABC123DEFG \
  -e APNS_TEAM_ID=TEAM123456 \
  -e APNS_TOPIC=app.postern \
  -e FCM_CREDENTIALS_FILE=/secrets/firebase-service-account.json \
  ghcr.io/theoriuhd/postern-relay:latest
```

To build the image yourself: `docker build -f relay/Dockerfile -t postern-relay .` from the
repository root.

**Binary:** `postern-relay` reads the same environment variables. Build it from source with
`cd relay && CGO_ENABLED=0 go build -trimpath -o postern-relay ./cmd/relay`.

Put it behind HTTPS (for example `caddy reverse-proxy --from relay.example.com --to 127.0.0.1:8090`)
and point your Hubs at it with `POSTERN_RELAY_URL=https://relay.example.com`.

Once your Hubs are registered, set `RELAY_REGISTRATION=closed` so nobody else can register.

### Configuration

| Variable | Default | Meaning |
|---|---|---|
| `RELAY_LISTEN` | `:8090` | Listen address. |
| `RELAY_DATA_DIR` | `./relay-data` (Docker: `/data`) | Holds `relay.db` (SQLite) with Hub registrations. |
| `RELAY_REGISTRATION` | `open` | `open`: any Hub may register. `closed`: no new registrations. |
| `RELAY_MAX_PUSH_PER_MINUTE` | `120` | Push messages per Hub per minute (each message in a batch counts). |
| `RELAY_MAX_REGISTER_PER_HOUR` | `10` | Registrations per client IP per hour. |
| `RELAY_TRUST_PROXY` | off | Use `X-Forwarded-For` for the per-IP limit. Only behind your own proxy. |
| `RELAY_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error`. |
| `RELAY_LOG_FORMAT` | `json` | `json` or `text`. |
| `APNS_KEY_FILE` | | Path to the APNs `.p8` key. |
| `APNS_KEY_ID` | | Key ID of that key. |
| `APNS_TEAM_ID` | | Apple Developer Team ID. |
| `APNS_TOPIC` | | iOS bundle ID. |
| `APNS_SANDBOX` | `false` | `true` uses `api.sandbox.push.apple.com` instead of `api.push.apple.com`. |
| `FCM_CREDENTIALS_FILE` | | Path to the Firebase service-account JSON. |
| `FCM_PROJECT_ID` | from the credentials file | Firebase project ID. |

Back up `relay.db`. If it's lost, Hubs can no longer authenticate and have to register again.

## API

The Hub talks to the relay over three endpoints (from [CONTRACT.md](dev/CONTRACT.md)):

**`POST /v1/register`**

```json
{ "hubName": "Smith Family Mail", "version": "1.0.0" }
```
→
```json
{ "hubId": "…", "hubSecret": "…" }
```

**`POST /v1/push`** with `Authorization: Bearer <hubSecret>`

```json
{
  "hubId": "…",
  "messages": [
    {
      "platform": "ios",
      "token": "<APNs or FCM device token>",
      "payload": { "type": "mail", "threadId": "thr_…", "badge": 3 },
      "collapseKey": "thr_…",
      "priority": "high"
    }
  ]
}
```
→
```json
{ "results": [ { "token": "…", "ok": true, "unregistered": false } ] }
```

- `payload` is a `RelayPushPayload`: `type` (`mail` | `wake`), and optionally `title`, `body`
  (only with previews on), `threadId`, `badge`. Titles over 256 and bodies over 1024 characters
  are shortened.
- Results come back in request order. `unregistered: true` means the token is dead (Apple
  `Unregistered` / `BadDeviceToken`, Google `UNREGISTERED`, or a token that can't be valid,
  e.g. a non-hex APNs token). The Hub then deletes that device's push registration.
- Failed messages carry an `error`: the provider's reason (e.g. `DeviceTokenNotForTopic`,
  `INVALID_ARGUMENT`) or one of the relay's own codes:

  | `error` | Meaning |
  |---|---|
  | `platform_not_configured` | No APNs (iOS) or FCM (Android) credentials on this relay. |
  | `rate_limited` | Over the per-Hub limit, or Apple/Google throttled the request. |
  | `provider_unavailable` | Apple/Google unreachable or 5xx (retried once). |
  | `provider_auth_failed` | The relay's FCM credentials were rejected. |
  | `invalid_message`, `invalid_token`, `payload_too_large` | The Hub sent something malformed. |

- Limits: up to 100 messages per request and payloads up to 4 KB. The per-Hub rate limit is a
  token bucket (`RELAY_MAX_PUSH_PER_MINUTE`, refilled continuously): messages beyond it get
  `rate_limited`; when nothing is left, the whole request gets HTTP `429` with `Retry-After`.
- Other HTTP errors: `401` unknown Hub or wrong secret, `403` Hub disabled or registration
  closed, `400` malformed request. Bodies use the Hub's error shape
  `{"error":{"code","message"}}`.

**`GET /healthz`** → `200 {"ok":true,"apns":…,"fcm":…,"version":…}` when the relay and its
database are fine.

### What reaches the phone

| | iOS (APNs) | Android (FCM) |
|---|---|---|
| `mail` | Visible alert, `apns-push-type: alert`, `mutable-content: 1`, `thread-id`, sound, badge. Title "New mail" when the Hub sent no preview; the app's notification service extension can fetch details from the Hub. Priority 10 (5 for `priority: "normal"`). | `notification` (title "New mail" without a preview) plus `data`; high priority; `android.notification.tag` = collapse key, so a newer notification for the same thread replaces the older one. |
| `wake` | Silent background push: `content-available: 1`, `apns-push-type: background`, priority 5 (Apple's rule). | Data-only message (no notification). |
| Custom keys | `type`, `hubId`, `threadId` next to `aps` | `data`: `type`, `hubId`, `threadId`, `badge`, and `title`/`body` with previews (all strings) |
| Collapse | `apns-collapse-id` = `collapseKey` | `android.collapse_key` = `collapseKey` |
| Expiry | 24 h | 24 h (`ttl`) |

If **every** iOS push fails with `BadDeviceToken`, the relay is probably talking to the wrong
APNs environment: check `APNS_SANDBOX`. (Hubs delete tokens reported as `BadDeviceToken`.)

## Operating the relay

```sh
postern-relay check              # validate config, load the APNs key, fetch an FCM token
postern-relay hubs list          # registered Hubs, last push, message count
postern-relay hubs disable ID    # reject pushes from a Hub (abuse); `enable` undoes it
postern-relay hubs delete ID     # forget a Hub; it registers again on its next push
postern-relay version
```

These read the same environment variables as the server (`RELAY_DATA_DIR` in particular). In
Docker: `docker exec postern-relay postern-relay hubs list`.

Logs are JSON by default and contain Hub IDs, counts, HTTP status codes and provider reasons,
never payloads, secrets or device tokens (failed sends show an 8-character hash of the token
at debug level).

## UnifiedPush

The Hub can deliver to [UnifiedPush](https://unifiedpush.org/) endpoints (for example ntfy)
registered with `POST /api/v1/devices/current/push {"kind":"unifiedpush","endpoint":…}`; no relay
is involved. The official mobile app does not register one yet (it needs a native UnifiedPush
module), so for now this is for custom clients and a planned addition to the Android app.
