# Native iPhone, iPad and iPhone Duo app (`apps/ios`)

Started 2026-12-08. SwiftUI, iOS 26 and later. It shares **PosternKit** (the Mac app's mail
layer) and the Go engine xcframework, and keeps the look of the other Postern apps.

It ships as `app.postern` and replaces the Expo app on iPhone and iPad as version 1.0.0, with
the watch app inside. The Expo app (`apps/mobile`) stays for Android; the App Store has it until
1.0.0 is released.

## Build

```sh
cd apps/ios && xcodegen && xcodebuild -project Postern.xcodeproj -scheme Postern \
  -destination 'platform=iOS Simulator,name=iPhone 18 Pro' -derivedDataPath build/dd build
```

The engine comes from `apps/mobile/scripts/build-engine.sh ios`.

## In

- Sign in at your Hub's own sign-in page.
- Mailboxes, Spaces, folders, tags; unified inbox with split and mailbox filters.
- Conversation view with attachments (Quick Look), remote-picture control.
- Swipe actions, multi-select, snooze, follow-up, move, tags, Undo.
- Compose, reply, forward, attachments, send later, undo send, drafts, scheduled.
- Search. `mailto:` links.
- Settings: mailboxes (add, with the iCloud steps; rename; remove), notifications (global and
  per mailbox, several at once), reading and writing, swipe actions, devices, sign out.
- Three columns on a wide screen, one at a time on a phone; iPhone Duo in all three postures.

## Parity checklist (inventory of the Expo app, 2026-12-09)

PosternKit already has the API calls and commands for most of this; the work is iOS UI and the
iOS-only plumbing.

Plumbing
- [x] Ship as `app.postern` (entitlements, usage texts, URL schemes `postern`, `mailclient`,
      `mailto`, privacy manifest, version above 0.9.4).
- [x] Take over the Expo app's sign-in on update: Keychain service `app:no-auth`, account
      `mailclient.session.v1`; engine data `Documents/engine/<hubKey>` moves to
      `Application Support/Postern/engine`; unsent text in `Documents/SQLite/ExpoSQLiteStorage`
      (keys `mailclient.compose.v1/…`).
- [x] Engine: restart it when its local socket died in the background; fall back to talking to
      the Hub directly when it can't start.

Push
- [x] Ask once, register the token (`POST /devices/current/push`), re-register on change.
- [x] Taps open the conversation (Message-ID lookup); Archive and Mark as Read actions.
- [x] Badge; clear notifications of mail read elsewhere; in-app note for new mail and failed send.
- [x] Notification service extension (sender picture; from `apps/mobile/plugins`).

Sign-in and security
- [x] App Lock with privacy cover; never show pairing or watch questions over it.
- [x] Pairing: scan QR or type a code, `postern://pair` links, approve other devices, show a code.
- [x] Demo without a Hub ("Try the demo", mentioned in the App Review notes).

Mail
- [x] Composing: bulleted lists, templates, signature off or edited per message, camera and videos.
      (The Expo app has no rich text, inline pictures or signature settings; the Mac does.)
- [x] Unsent text survives a killed app, including what the Expo app left unsent.
- [x] Invitations (RSVP), unsubscribe, screener banner, VIP, block, remote pictures, trackers.
- [x] Search filters and recent searches.
- [x] Sender pictures (contacts, site icons).
- [x] Settings: appearance, account name, security log, about, mailbox pause and sign in again.

Watch
- [x] Embed the watch app and widgets, phone side of WatchConnectivity, connect and disconnect,
      "Open on iPhone".

Widgets and a share extension are in neither app.

## iPhone Duo

Checked 2026-12-08 in the iOS 27.2 Duo simulator: closed, open, half open, tabletop (turned
upright), light and dark. There is no hinge-specific code, but `MailRoot` repairs four things
the system `NavigationSplitView` gets wrong:

- **Unfolding** never returns search or the conversation's bottom actions from the folded side
  toolbar. Both columns are taken out for a tenth of a second (`relaying`), which also resets
  their scroll position. Remove this once iOS does it itself; test by folding and unfolding.
- **Unfolding** can come back with the list column hidden.
- **Upright**, the list starts off screen. It slides in when nothing is open and out again after
  a pick, and returns as a column when the device is turned back.
- **A phone clears the picked place** on the way back to Mailboxes, so the list column follows
  `MailModel.shown`.

Not checked: a real device.

## Parity reached 2026-12-09

Tried in the simulators on iPhone 18 Pro, iPad Pro 11" (upright and landscape) and iPhone Duo
(closed, half open, open; an open conversation and a half-written reply survive folding), and a
paired watch. A Release build for devices succeeds.

Only a real device can show:

- Push: registration with the relay, taps and actions, the sender picture on a notification.
- Camera capture, picking a video, scanning a pairing QR code.
- Updating over the App Store's Expo app: still signed in, App Lock and unsent text kept.
- Watch: Open on iPhone, the widgets, and reaching a Hub through the phone.
- The fold on a real iPhone Duo.

## Before the release

1. A signed archive and upload (like `apps/mobile/scripts/appstore.sh`), then TestFlight on the
   owner's iPhone for the list above.
2. New iPhone and iPad screenshots from this app.
3. The 1.0.0 version page and review notes ([APP-STORE.md](APP-STORE.md#ios-100-the-native-app)).
   Nothing is submitted without the owner's go.

Later: scroll back to the open conversation after unfolding.
