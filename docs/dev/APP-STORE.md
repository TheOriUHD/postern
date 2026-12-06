# App Store: the iPhone app (with the watch app inside)

Where the first submission of `app.postern` stands, and what is left. The Mac App Store build is
a separate step (`docs/dev/MAC-APP-PLAN.md`, step 7) and not covered here.

## Ready

| What | Where |
|---|---|
| Version 0.9.3, build 1, the same in the app, the notification service and the watch app and its widgets | `apps/mobile/app.json` (`version`; the plugins pass it on; `apps/mobile/ios` is generated from it), `apps/watch/project.yml` |
| iPhone screenshots, 6.9" (1320×2868) and 6.3" (1206×2622); iPad 13" (2064×2752) | `apps/mobile/store/ios/` |
| Apple Watch screenshots, Ultra 3 49 mm (422×514) and 41 mm (352×430), made-up people only | `apps/mobile/store/watch/`, from `apps/watch/scripts/screenshots.sh` against `dev-hub.sh` |
| Privacy manifest: no tracking, no collected data, reasons for UserDefaults, file timestamps, boot time | `apps/mobile/ios/Postern/PrivacyInfo.xcprivacy` (generated) |
| Usage texts: camera (pairing QR), photos (attachments), contacts (photos, stay on the device), Face ID (App Lock), local network (the Hub) | `apps/mobile/app.json` |
| Export compliance: `ITSAppUsesNonExemptEncryption` = false (HTTPS and the system's crypto only) | `apps/mobile/app.json` → `ios.config.usesNonExemptEncryption` |
| A way for App Review to use the app without a Hub: **Try the demo** on the welcome screen | mention it in the review notes |
| Privacy policy | https://postern.theoriginuhd.de/privacy/ (`apps/site/privacy/index.html`) |
| Push entitlement: `aps-environment` is `development` in the project; Xcode writes `production` when it exports for the App Store | nothing to do |

The watch's screenshots show the real time of day: watchOS simulators ignore
`simctl status_bar`. Take them again in the morning if 23:08 bothers you
(`apps/watch/scripts/dev-hub.sh start && apps/watch/scripts/screenshots.sh`, then copy
`1-inbox, 2-conversation, 4-actions, 6-reply, 7-search` of each size).

## Not ready: push for App Store users

App Store and TestFlight builds get their device tokens from Apple's **production** push
service, and only a relay that holds the project's APNs key (Key ID `2F2T52FY74`, team
`WG7XM5NA8P`) can reach them. Today one relay holds it: the one on the live Hub's container,
in **sandbox** mode for the developer build, reachable only from that Hub
(`127.0.0.1:8090`). Without a public production relay, people who install Postern from the
App Store get no notifications, whatever Hub they run. Review would most likely pass anyway
(the app works without push), but it is the first thing users would miss.

### Plan: the official relay as a Cloudflare Worker

The public relay runs on Cloudflare, like the update feed (`deploy/cloudflare`), not at
home: `deploy/cloudflare-relay`, Worker `postern-relay`, at
`https://postern-relay.theoriginuhd.de`.

- **Same API as `relay/`** (`docs/dev/CONTRACT.md`, "Push relay API"): `POST /v1/register`,
  `POST /v1/push`, `GET /healthz`, same limits, error codes and results, so a Hub needs no
  change beyond `POSTERN_RELAY_URL`.
- **State in D1** (`postern-relay`): the registered Hubs (id, SHA-256 of the secret, name,
  version, counters, disabled), the registration log for the limit per caller (hashed
  address, one hour), and the APNs provider token, shared by every Worker instance so Apple's
  20-minute refresh limit holds. No device tokens, no payloads, nothing logged about them.
- **APNs** through `fetch` (Cloudflare reaches Apple over HTTP/2), an ES256 provider token
  signed with WebCrypto, the same payload, headers, retry and error mapping as
  `relay/internal/apns`. Production (`APNS_SANDBOX=false`): TestFlight and App Store builds.
- **Limits**: registrations per caller per hour counted in D1 by `CF-Connecting-IP`; pushes
  per Hub per minute with Workers Rate Limiting.
- **Secrets**: the APNs key as a Worker secret (`APNS_KEY`); key id, team and topic as
  plain variables. FCM (Android) is not part of the first version: Android has no Firebase
  project yet, and the relay answers `platform_not_configured` like `relay/` does.
- **Tests**: `node --test`, D1 faked with `node:sqlite`, APNs faked; part of the release
  checks next to the feed Worker's.

Then: deploy (the owner's go; the APNs key goes up as a secret), point the live Hub at it,
install the TestFlight build on the owner's iPhone (the developer build only gets sandbox
pushes), and give the address in `docs/relay.md`. Whether a Hub uses the official relay by
default (empty `POSTERN_RELAY_URL` = the official one) or only when its owner sets it is a
separate decision: default-on is what App Store users expect, opt-in is what self-hosters
expect. App Privacy stays "Data Not Collected" only while the relay keeps nothing beyond
delivering a push.

## Not checked from here: App Store Connect

The listing ("Postern: Self-Hosted Mail") can only be checked in App Store Connect:
description, keywords, category (Productivity), age rating, support URL, privacy policy URL,
the App Privacy questionnaire ("Data Not Collected"), the review notes (point to **Try the
demo**), and the watch screenshots under the Apple Watch tab.

## Submitting

Archive in Xcode (`apps/mobile/ios/Postern.xcworkspace`, scheme Postern, Release, team
`WG7XM5NA8P`), upload to App Store Connect, test it through TestFlight, then submit. Nothing
is submitted without the owner's go.
