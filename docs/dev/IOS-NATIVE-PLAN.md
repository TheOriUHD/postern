# Native iPhone, iPad and iPhone Duo app (`apps/ios`)

Started 2026-12-08. SwiftUI, iOS 26 and later. It shares **PosternKit** (the Mac app's mail
layer) and the Go engine xcframework, and keeps the look of the other Postern apps.

The Expo app (`apps/mobile`) stays for Android and stays in the App Store until this one
reaches parity. Until then this app's bundle id is `app.postern.native`, so both install side
by side.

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

## Still missing compared with the Expo app

- Push notifications (needs the final bundle id `app.postern` and its entitlements).
- Rich text while composing (drafts with formatting are kept until their text is changed).
- Signature editing, pairing by QR code, app lock, sender photos, Watch app embedding.
- Widgets and share extension, if wanted later.

## iPhone Duo

Checked 2026-12-08 in the iOS 27.2 Duo simulator, closed, open and half open. The system
`NavigationSplitView`, sheets and toolbars already do the right thing, so there is no
hinge-specific code: half open, the columns split at the hinge and a new message sits on one
side of it; closed, the toolbar runs down the side next to the camera.

Not checked: the tabletop posture (device rotated, half open), and a real device.

## Next

1. Push notifications and app lock.
2. Switch the bundle id to `app.postern`, embed the Watch app, ship it as the iPhone app.
3. Only if the tabletop posture needs it: `ArrangementView` / `onHingeChange`.
