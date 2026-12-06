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

## Push for App Store users: the official relay

App Store and TestFlight builds get their device tokens from Apple's **production** push
service; only a relay with the project's APNs key (Key ID `2F2T52FY74`, team `WG7XM5NA8P`)
reaches them. That relay is the Cloudflare Worker `postern-relay` at
**https://postern-relay.theoriginuhd.de** (`deploy/cloudflare-relay/`, same API as `relay/`,
production APNs), live since 2026-12-06. The owner's Hub uses it; the old sandbox relay on the
Hub's container is stopped and disabled, so the developer build on the owner's iPhone gets no
pushes until TestFlight replaces it. Hubs use it only when their owner sets
`POSTERN_RELAY_URL` (`docs/relay.md`). App Privacy stays "Data Not Collected" while the relay
keeps nothing beyond delivering a push.

## App Review access: the demo Hub

App Review signs in to a real Hub with made-up mail: **https://postern-demo.theoriginuhd.de**
(`deploy/cloudflare-demo/`), a Cloudflare container with the released Hub and devmail. Every
start is a fresh demo (two mailboxes, `you@work.test` and `you@personal.test`, about 120
messages each, a new one every 20 minutes); the container has no internet access. The
sign-in is `appreview@example.com` with the password in the Worker secret `DEMO_PASSWORD`
(the owner's copy: `~/.private_keys/postern-app-review.txt`, never in the repository).

Review notes for App Store Connect (App Review Information → Notes):

> Postern is a mail client for people who run their own Postern Hub, a small server that
> connects to their mailboxes. We set up a demo Hub with made-up mail for the review.
>
> To sign in: on the welcome screen tap "Enter Hub address", enter
> postern-demo.theoriginuhd.de and tap Continue, then "Sign in with browser". Sign in on the
> Hub's page with the user name and password above. The demo has two mailboxes with sample
> mail; a new message arrives every 20 minutes. Sending works inside the demo only: mail to
> any address stays in the demo server.
>
> Without signing in, "Try the demo" on the welcome screen opens a built-in demo with sample
> mail on the device.
>
> Push notifications need the Hub's owner to turn on notifications in Settings →
> Notifications; the demo Hub cannot send pushes.

## App Store Connect (checked 2026-12-06)

Version record **0.9.3** (was 1.0; a build only attaches to the version with its own number).
Filled in: description, promotional text, keywords, support and marketing URLs, copyright,
iPhone (4), iPad (3) and Apple Watch (5, 49 mm) screenshots, contact details, App Review
sign-in (`appreview@example.com`, sign-in required) and the notes above. App Privacy: "Data
Not Collected" with the privacy policy URL.

Still open there: the reviewer password (the owner pastes it from
`~/.private_keys/postern-app-review.txt`; agents don't type passwords into Apple's site), the
**Publish** button on App Privacy, a build (none uploaded yet), and the China mainland
notices (only if China is in the availability list). The description's "Nothing goes through
our servers" predates the official relay: push notifications now pass through it.

## Submitting

Archive in Xcode (`apps/mobile/ios/Postern.xcworkspace`, scheme Postern, Release, team
`WG7XM5NA8P`), upload to App Store Connect, test it through TestFlight, then submit. Nothing
is submitted without the owner's go.
