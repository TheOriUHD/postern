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

The relay code is ready for it: open registration with a limit per caller
(`RELAY_REGISTRATION=open`, `RELAY_MAX_REGISTER_PER_HOUR`), a push limit per Hub, no stored
messages, and with `RELAY_CLIENT_IP_HEADER=CF-Connecting-IP` it counts the real caller behind
Cloudflare.

What it takes (needs the owner's go, it is a public service):

1. **Where it runs.** Either next to the live Hub on the homelab, published through the
   existing Cloudflare Tunnel as its own hostname (no Access policy: other people's Hubs must
   reach it), or as a Cloudflare Container. The homelab is the interim choice for the Hub
   too; a relay outage only delays notifications, mail is not lost.
2. **Production mode.** `APNS_SANDBOX=false`, `RELAY_TRUST_PROXY=true`,
   `RELAY_CLIENT_IP_HEADER=CF-Connecting-IP`. The developer build on the owner's iPhone then
   stops getting pushes; install the TestFlight build instead (same bundle ID, production
   tokens).
3. **The address in the docs and on the Hub.** `docs/relay.md` says there is no official
   relay yet; it gets the address, and `docs/relay/what-it-sees.md` stays the statement of
   what passes through. Whether a Hub uses the official relay by default (empty
   `POSTERN_RELAY_URL` = the official one) or only when its owner sets it is a separate
   decision: default-on is what App Store users expect, opt-in is what self-hosters expect.
4. **App Privacy answers** stay "Data Not Collected" only if the relay keeps nothing beyond
   delivering a push: it does not log payloads today, keep it that way.

## Not checked from here: App Store Connect

The listing ("Postern: Self-Hosted Mail") can only be checked in App Store Connect:
description, keywords, category (Productivity), age rating, support URL, privacy policy URL,
the App Privacy questionnaire ("Data Not Collected"), the review notes (point to **Try the
demo**), and the watch screenshots under the Apple Watch tab.

## Submitting

Archive in Xcode (`apps/mobile/ios/Postern.xcworkspace`, scheme Postern, Release, team
`WG7XM5NA8P`), upload to App Store Connect, test it through TestFlight, then submit. Nothing
is submitted without the owner's go.
