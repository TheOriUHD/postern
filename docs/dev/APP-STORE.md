# App Store: the iPhone app (with the watch app inside)

The iPhone, iPad and Watch app 0.9.3 is **in the App Store** (approved December 2026,
https://apps.apple.com/app/id6843372124). The sections below keep what the submission used. The
Mac App Store build is the next one: [Mac](#mac) at the end.

## Ready

| What | Where |
|---|---|
| Version 0.9.3, build 1, the same in the app, the notification service and the watch app and its widgets | `apps/mobile/app.json` (`version`; the plugins pass it on; `apps/mobile/ios` is generated from it), `apps/watch/project.yml` |
| iPhone screenshots, 6.9" (1320×2868) and 6.3" (1206×2622); iPad 13" landscape (2752×2064); iPhone Duo | `apps/ios/store/`, see [Store media](#store-media) |
| Apple Watch screenshots, Ultra 3 49 mm (422×514) and 41 mm (352×430), made-up people only | `apps/mobile/store/watch/`, from `apps/watch/scripts/screenshots.sh` against `STORE=1 dev-hub.sh` (`SEARCH=Friday`) |
| Privacy manifest: no tracking, no collected data, reasons for UserDefaults, file timestamps, boot time | `apps/mobile/ios/Postern/PrivacyInfo.xcprivacy` (generated) |
| Usage texts: camera (pairing QR), photos (attachments), contacts (photos, stay on the device), Face ID (App Lock), local network (the Hub) | `apps/mobile/app.json` |
| Export compliance: `ITSAppUsesNonExemptEncryption` = false (HTTPS and the system's crypto only) | `apps/mobile/app.json` → `ios.config.usesNonExemptEncryption` |
| A way for App Review to use the app without a Hub: **Try the demo** on the welcome screen | mention it in the review notes |
| Privacy policy | https://posternmail.app/privacy/ (`apps/site/src/content/privacy.en.html`) |
| Push entitlement: `aps-environment` is `development` in the project; Xcode writes `production` when it exports for the App Store | nothing to do |

The watch's screenshots show the real time of day: watchOS simulators ignore
`simctl status_bar`. Take them again in the morning if 23:08 bothers you
(`apps/watch/scripts/dev-hub.sh start && apps/watch/scripts/screenshots.sh`, then copy
`1-inbox, 2-conversation, 4-actions, 6-reply, 7-search` of each size).

## Push for App Store users: the official relay

App Store and TestFlight builds get their device tokens from Apple's **production** push
service; only a relay with the project's APNs key (Key ID `2F2T52FY74`, team `WG7XM5NA8P`)
reaches them. That relay is the Cloudflare Worker `postern-relay` at
**https://relay.posternmail.app** (`deploy/cloudflare-relay/`, same API as `relay/`,
production APNs), live since 2026-12-06. The owner's Hub uses it; the old sandbox relay on the
Hub's container is stopped and disabled, so the developer build on the owner's iPhone gets no
pushes until TestFlight replaces it. Hubs use it only when their owner sets
`POSTERN_RELAY_URL` (`docs/relay.md`). App Privacy stays "Data Not Collected" while the relay
keeps nothing beyond delivering a push.

## App Review access: the demo Hub

App Review signs in to a real Hub with made-up mail: **https://demo.posternmail.app**
(`deploy/cloudflare-demo/`), a Cloudflare container with the released Hub and devmail. Every
start is a fresh demo (two mailboxes, `you@work.test` and `you@personal.test`, about 120
messages each, a new one every 20 minutes); the container has no internet access. The
sign-in is `appreview@example.com` with the password in the Worker secret `DEMO_PASSWORD`
(the owner's copy: `~/.private_keys/postern-app-review.txt`, never in the repository).

Review notes for App Store Connect (App Review Information → Notes) say, for 1.0.0: on the welcome
screen enter `demo.posternmail.app` under "Hub address", tap "Sign In", sign in on the Hub's page
with the user name and password above; "Try the Demo" opens the built-in demo without signing in.
They also explain why there is no sign-up and what each permission is for. The page holds the full
text.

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

## iOS 0.9.4

Built and uploaded on 2026-12-08 with `apps/mobile/scripts/appstore.sh --upload` (per-mailbox
notifications, iCloud sign-in steps, `mailto:`). The version page has the headline screenshots
for iPhone and iPad, new promotional text, release notes, manual release and build 1. It is
**not submitted**.

## iOS 1.0.0: the native app

`apps/ios` replaces the Expo app under the same bundle id ([IOS-NATIVE-PLAN.md](IOS-NATIVE-PLAN.md)).
It needs iOS 26, so older phones stay on the last Expo version.

```sh
apps/ios/scripts/appstore.sh            # archive, nothing is uploaded
apps/ios/scripts/appstore.sh --upload   # upload to App Store Connect; submits nothing
```

The version and build number are `MARKETING_VERSION` and `CURRENT_PROJECT_VERSION` in
`apps/ios/project.yml`. Uploaded on 2026-12-09: build 1, and **build 2, the one to submit** (build 1
has placeholder demo mail and no unread counts in the demo). The built-in demo's mail
(`Resources/demo.json`) comes from `apps/ios/scripts/demo-data.sh`. New iPhone, iPad and iPhone Duo screenshots
of the native app are in `apps/ios/store/` (Duo: `duo-outer` 1398×2034, `duo-inner` 2853×2007; take
them with `xcrun simctl io <Duo> screenshot --display=1` closed and `--display=3` open).

**iOS 1.0.0 (build 2) was submitted for review on 2026-12-09** at the owner's request: new
screenshots (iPhone medium and large, iPhone Duo, iPad), release notes and review notes, **manual
release** (approval does not publish it). Checked before submitting, on a local Hub 0.9.3 set up
like the review demo: sign-in, sync, open, reply and send, snooze. The closed Duo screen has nearly
square corners on the hinge side; `store-frames.py` draws it that way.

The welcome screen differs from the Expo app's, so the sign-in paragraph of the review notes becomes:

> To sign in: on the welcome screen enter demo.posternmail.app under "Hub address" and tap
> "Sign In". Sign in on the Hub's page with the user name and password above. The demo has two
> mailboxes with sample mail; a new message arrives every 20 minutes. Sending works inside the
> demo only: mail to any address stays in the demo server.
>
> Without signing in, "Try the Demo" on the welcome screen opens a built-in demo with sample
> mail on the device.

## Mac

The same app record (`app.postern`, universal purchase) with macOS added as a platform. The
store build is the sandboxed Release configuration of `apps/mac`, without the self-updater:

```sh
apps/mac/scripts/appstore.sh 0.9.3            # archive and signed .pkg, nothing is uploaded
apps/mac/scripts/appstore.sh 0.9.3 --upload   # upload to App Store Connect
```

Checked 2026-12-08: the package is universal, signed for team `WG7XM5NA8P`, sandboxed
(network client and server, user-selected and Downloads files, print), carries the privacy
manifest and `ITSAppUsesNonExemptEncryption` = false, and has no updater code.

The first build (0.9.3) was uploaded on 2026-12-08. The same day the macOS platform was added
and filled in as **version 0.9.3**: texts, five screenshots, the build, review sign-in and notes,
manual release. On 2026-12-09 it became **version 0.9.4** (the same number as the Hub and desktop
release): build 0.9.4 (202612090725) with the Mac fixes since 0.9.3, new screenshots, and it was
**submitted for review** at the owner's request. Screenshots lock while a version waits for review: to
change them, "remove this version from review", swap them, and submit again.

2026-12-10: an automated check rejected 0.9.4 under 2.4.5 (Hardware Compatibility, macOS): it saw
`com.apple.security.network.server` without matching functionality. The entitlement is needed: the
in-app mail engine serves the app on 127.0.0.1 (a random port, a random token), and the sandbox blocks
binding that port without it. We replied to App Review with that explanation (it is also in the review
notes) and resubmitted the same build. If this comes back, the alternative is a Unix socket in the app
container instead of a loopback port, which needs no server entitlement.

The same day **iOS 1.0.0 was approved and released** by the owner: Ready for Distribution, live on the App Store. ("Pending Developer Release", yellow, is the approved-but-unreleased state.)

**2026-12-10: iOS 1.0.1 (build 3) submitted**, set to release automatically, to all users at once: QR
sign-in no longer ends in "Swift.CancellationError" (the first start ran in the pairing screen's
task, cancelled when the screen went away), the phone shows the code while waiting, a scanned code
asks the other device at once, the Reconnecting pill sits in the navigation bar. **Mac 0.9.5**
(build 202612101352) is uploaded but not submitted: 0.9.4 is still Waiting for Review, and only
one macOS version can be in flight. Submit 0.9.5 once 0.9.4 is through (or if it is rejected again).

**2026-12-25: Mac 0.11.1 submitted** (build 202612251558, automatic release) with five new
screenshots; the 0.10.0 submission was cancelled. The iPhone and iPad search and header artwork
was submitted the same day on its own. Once it is approved: live iOS version → Header and Search
Results → Browse Assets → Save. The new iPhone, iPad and Duo screenshots wait for the next iOS
version, because a live version's screenshots are locked.

## Store media

1. Raw shots, from debug builds with made-up mail and without taking the screen:
   `scripts/store-shots/mac.sh` → `apps/mac/store/raw/`, `scripts/store-shots/ios.sh` →
   `apps/ios/store/raw/`.
2. `scripts/store-frames.py` puts headlines around them and writes `apps/mac/store/`,
   `apps/ios/store/<set>/` and `apps/ios/store/creative/`. The wording is at the top of the file.
3. Look at every edge at full size before uploading. Watch screenshots stay unframed.

| Artwork (iPhone and iPad only) | Size | Keep text inside |
|---|---|---|
| `creative/search-result.png`, shown in search | 3840×2560 | 2168×1030 at (836, 765) |
| `creative/header.png`, top of the product page | 3840×1646 | 1646×661 at (1097, 493) |

The Mac has no such slot: search shows its first screenshots, so those have to work alone.

## Mac review notes

Review notes for the Mac version:

> Postern is a mail client for people who run their own Postern Hub, a small server that
> connects to their mailboxes. We set up a demo Hub with made-up mail for the review.
>
> To sign in: open Postern, enter demo.posternmail.app under "Hub address", click "Sign In…"
> and sign in on the Hub's page with the user name and password above. The demo has two mailboxes with
> sample mail; a new message arrives every 20 minutes. Mail sent to any address stays in the
> demo server.
>
> About the incoming-connections entitlement: the app's mail engine runs inside the app and
> serves the app's own interface on 127.0.0.1 only. Nothing listens on the network.

## Default mail app (iPhone, iPad)

The app registers `mailto:` and opens such a link as a new message. To be listed under
**Settings → Apps → Default Apps → Email**, it also needs Apple's managed entitlement
`com.apple.developer.mail-client`, which the Account Holder requests at
<https://developer.apple.com/contact/request/default-mail-client>. Apple requires the `mailto:`
scheme, sending to any recipient and receiving from any sender.

Requested on 2026-12-08; waiting for Apple's answer. Do not add the entitlement before Apple grants it: signing fails without a
profile that has it. Once granted, add it under `ios.entitlements` in `apps/mobile/app.json`,
run prebuild and ship a new build.
