# Postern on Apple Watch: plan

**Status:** first version built (Dec 2026). The sources are in `apps/watch`, and the build, run and hand-over details are in `apps/watch/README.md`.

## Scope

A companion to the iPhone app that feels like Mail on the watch: quick to glance at, the system look, and the Digital Crown.

**In:**
- the unified Inbox;
- reading a conversation (newest message as plain text, older ones collapsed, pictures as an "open on iPhone" hint);
- Archive, Trash, Read/Unread, Star and Snooze, from swipes and an actions sheet;
- quick reply by dictation, Scribble or canned replies (the user's templates first), from the right identity, with undo;
- search;
- a Smart Stack widget and complications;
- Handoff to the iPhone;
- haptics, offline and signed-out states, and read-on-open as set.

**Out:** settings, rules, compose from scratch, multiple accounts or windows, attachments, and HTML rendering.

## Architecture

- **Its own Hub sign-in.** The watch talks to the Hub over HTTPS with a device token of its own ("Apple Watch" in Settings → Devices).
  - The iPhone asks for that sign-in with its own session: `POST /api/v1/devices/current/companions`, client kind `watchos`, capability `companionDevices`. It hands the token over with WatchConnectivity.
  - The companion session records its phone (`parentId`). It is never trusted for the credentials vault, has no recent sign-in, and ends with the phone's session.
  - Against a Hub without that route (0.7.x answers 405/404), the phone falls back to the pairing flow, playing both sides; the watch is then an `ios` device.
  - The token is kept only in the watch keychain. The phone keeps only the device id, to revoke it.
  - Signing out on the phone, or Disconnect, revokes the watch too.
- **Relay through the phone.** When the watch gets no answer from the Hub, it sends the same request through the phone.
  - The phone passes it on unchanged (with the watch's own token). It only does this for its own Hub's `/api/v1/` and for answers up to 60 KB.
  - The iPhone's direct mode (in-app engine) is not used for this: thread ids there are local, so the relay always goes to the Hub itself.
- **Shared code.**
  - `PosternWatchKit` holds the models, client, commands, text and link formats. It is compiled into both watch targets, and unit tested as a SwiftPM package.
  - Two files are copied from `apps/mac/PosternKit`, and `Models.swift` is a trimmed copy. Merging them into one package is a later, separate change, so the Mac app is not restructured now.
- **Packaging.**
  - The phone side is the local Expo module `apps/mobile/modules/watch-link`. It handles WCSession, the relay and the Handoff entry, and starts at launch through an app-delegate subscriber.
  - The phone also has `src/lib/watch.ts` and a Settings → Apple Watch screen.
  - `apps/mobile/plugins/withWatchApp.js` adds the watch app and its widget extension to the iOS project on `expo prebuild` and embeds them. `apps/watch/project.yml` builds the same sources on their own.
- **Ids:**
  - watch app `app.postern.watchkitapp` (WKCompanionAppBundleIdentifier `app.postern`);
  - widgets `app.postern.watchkitapp.widgets`;
  - app group `group.app.postern.watch` (shared by the app and its widgets);
  - Handoff activity `app.postern.conversation`.

## Hub notes

Gaps 1–4 below were found with the first version and are fixed by companion devices
(`POST /api/v1/devices/current/companions`, Dec 2026). They remain only against Hubs without the
`companionDevices` capability, where the phone still pairs the watch:

1. ~~No `watchos` client kind~~: the watch is a `watchos` device ("Apple Watch", watchOS), shown with its phone.
2. ~~Pairing a companion announces itself to every device~~: the companion route broadcasts nothing; no prompt anywhere.
3. ~~The watch session inherits trust~~: a companion is always untrusted and its kind is not a vault client; every vault route answers 403 (Go test `TestCompanionRefusedByVault`).
4. ~~Signing out an expired phone can't revoke the watch~~: the companion ends with its parent's session (revoked, signed out or expired), checked on every request and cleaned up by the Hub.

Still open:

5. **Snippets are empty until a body has been fetched**, so the first Inbox may show only subjects. A server-side snippet at sync time would help every client.

Decision: creating a companion asks for **no recent sign-in** (step-up). The phone's bearer session may already approve a pairing without one, and the companion can do strictly less than the phone. Browser sessions can't create companions, so a stolen web cookie can't mint a token.

## App Store notes

- The watch app ships **inside the iOS submission**. There is no separate App Store Connect app, and there is one build and one review.
- App Store Connect needs **Apple Watch screenshots** of their own, in at least one of the current sizes.
  - `apps/watch/scripts/screenshots.sh` makes 41 mm and 49 mm sets against the dev Hub with fake mail.
  - Use the sizes App Store Connect asks for at submission time, and replace the status-bar time.
- Before the first device or TestFlight build:
  - register `app.postern.watchkitapp` and `app.postern.watchkitapp.widgets` on the team;
  - register the app group `group.app.postern.watch` and add it to both;
  - automatic signing can create these once the keychain is unlocked.
- The watch app is a dependent companion (`WKRunsIndependentlyOfCompanionApp = NO`). It needs the iPhone app to set it up, which matches the review notes for a companion app.
- Privacy: the watch keeps a cached Inbox list (subjects, senders, snippets) and a widget snapshot on the watch. It collects nothing new, so no change to the privacy label is expected.
- Encryption: HTTPS only, like the iPhone app (`usesNonExemptEncryption: false`).

## Open decisions for the owner

- Should the watch be a dependent companion (now), or later also installable without the phone (`WKRunsIndependentlyOfCompanionApp`)? Independence would need sign-in on the watch itself (pairing code entry).
- Should the watch show mail from Spaces or a focused Inbox, or stay with the unified Inbox only (now)?
