# Plan: a native Mac app

Status: proposal, nothing built yet. Written 2026-12-05.

## Goal

A Mac mail client that feels like it was made for macOS and can stand next to Apple Mail,
Mimestream and Spark. Sold through the Mac App Store on the same app record as the iPhone
app, and also offered as a signed download.

## Decision: SwiftUI and AppKit, not a web shell

| Option | Result | Verdict |
|---|---|---|
| Keep the Electron app (`apps/desktop`) and polish it | Works today, but it is the web app in a window. Mac App Store builds of Electron are possible and fragile. It never gets native lists, toolbars, menus, Quick Look, drag and drop or the system's text handling for free. | Stays as the app for Linux, and for Windows and Mac until the native apps ship. |
| iPad app on the Mac (Catalyst or "Designed for iPad") | A week of work. It is the phone layout stretched, which is what the iPad app is today. | No. |
| React Native macOS | Reuses the phone code, but the macOS port lags and the result looks like a ported phone app. | No. |
| **SwiftUI with AppKit where it matters** | Real three-column window, native toolbar and menus, multiple windows, system shortcuts, Spotlight, Handoff, share sheet. | **Yes.** |

The reason this is affordable: almost nothing about mail has to be written again. The Go
engine (`hub/engine`, already built with gomobile for the phone) is the mail client. It
syncs with the providers, keeps the local copy, sends, searches and talks to the Hub, and
exposes all of it as the same HTTP and WebSocket API the web app uses, on `127.0.0.1`.
gomobile can build that engine for macOS. The Mac app is therefore a native front end on an
API that exists and is tested.

## Architecture

```
apps/mac/                      Xcode project, Swift 6, macOS 15+
  Postern/                     the app target (SwiftUI lifecycle, AppKit views where needed)
  PosternKit/                  Swift package: API client, models, sync store
  Engine.xcframework           hub/engine built with `gomobile bind -target macos`
```

- **Engine in process.** `Engine.Start(config)` returns a local URL and token, as on the
  phone. Mail lives in the app's sandbox container. No separate Hub binary is bundled.
- **PosternKit.** Typed Swift client for the engine API, generated from or checked against
  `packages/protocol` so the three clients cannot drift. Live updates over the engine's
  WebSocket. State in `@Observable` stores, lists backed by the engine's paging.
- **Message view.** `WKWebView` with JavaScript off and the same Content Security Policy
  and cleaned HTML the other apps use (`docs/dev/mail-rendering-security.md`).
- **Composer.** `NSTextView` based rich text editor (native spell check, autocorrect,
  dictation, emoji, link and list formatting), exporting the HTML the engine sends.
- **Sign-in.** The Hub's browser sign-in through `ASWebAuthenticationSession`, plus pairing
  by code. Tokens in the Keychain.
- **Notifications.** While the app runs, from the engine's live events. When it does not,
  through APNs from the relay, which already serves the iPhone app (the Mac registers as
  one more device).

## What "phenomenal" means here

Scope for 1.0, in order of work:

1. **The window.** Sidebar (Inbox, Spaces, mailboxes with their colours, folders, tags),
   conversation list, reading pane. Native toolbar, full keyboard navigation, the app's
   existing shortcuts plus the Mac ones (`⌘N`, `⌘R`, `⇧⌘D`, `⌘F`, `⌘1…9`).
2. **Reading.** Conversation view, attachments with Quick Look and drag out to Finder,
   remote image control, Screener, snooze, tags, undo.
3. **Writing.** Compose in its own window, reply inline, send later, undo send, signatures,
   drag files in, From picker that follows the mailbox.
4. **Search.** Toolbar search with tokens (`from:`, `has:attachment`), scoped to the
   current mailbox with one step to all mail.
5. **System integration.** Default mail app and `mailto:`, menu bar extra with unread
   count, Dock badge, notifications with Archive and Reply, share extension, Spotlight
   indexing of subjects (opt-in), Handoff with the iPhone app.
6. **Settings.** Native settings window for the device; Hub-wide settings (rules, admin)
   open the Hub's web settings inside the app at first and move to native screens later.
7. **Polish pass.** Empty states, first-run, animation, VoiceOver, Dynamic Type sizes,
   light and dark, performance with 100k-message mailboxes.

Not in 1.0: the rule editor as native UI, iCloud sync of anything (the Hub does that).

## Mac App Store

- macOS is added as a **platform on the existing app record** ("Postern: Self-Hosted
  Mail", bundle ID `app.postern`). Same bundle ID means one listing and universal
  purchase. Each platform has its own version, screenshots, build and review, so the Mac
  app can be submitted with the iPhone app or later without holding it up.
- Requirements: App Sandbox with `com.apple.security.network.client` (the engine only
  dials out and listens on loopback, which needs `network.server` too), hardened runtime,
  Keychain access group shared with nothing else, user-selected file access for
  attachments. No private API. The Go engine is a static framework inside the bundle,
  which the sandbox allows.
- Also shipped as a notarized DMG for people who avoid the store: same code, different
  signing and updater. Decided 2026-12-06 (see below).

## Direct download (decided 2026-12-06)

- A third build configuration, **Direct**: Developer ID Application (team WG7XM5NA8P),
  hardened runtime, notarized and stapled, universal (arm64 + x86_64). Built by
  `apps/mac/scripts/package.sh <version> <outdir>`, which writes `Postern-<version>.dmg` (the
  download) and `Postern-<version>-mac.zip` (the update package) for the release tooling.
- **Not sandboxed.** A sandboxed app can't replace its own bundle; Sparkle gets around that
  with XPC services and an installer outside the sandbox. We follow Atelier instead: the
  Developer ID build has no App Sandbox and swaps its bundle with a small detached helper
  script; the App Store build (Release) stays sandboxed and Apple updates it. The cost: the
  direct build's engine data and preferences live in `~/Library` rather than a container.
- **Own updater, not Sparkle**, on the shared feed and signing scheme of `docs/dev/UPDATES.md`
  (Ed25519 via CryptoKit, `macos-universal-zip`, signature checked before downloading, code
  signature and Team ID of the new bundle checked before the swap). The updater is compiled
  only with `POSTERN_UPDATER` (Debug and Direct), never into the App Store build.
- Details and tests: `apps/mac/README.md`, "Direct download and updates".

## Order of work

| Step | Content | Proves |
|---|---|---|
| 1 | Engine for macOS: `-target macos` in the engine build script, CI job, smoke test that starts it in a sandboxed test host | The riskiest technical assumption |
| 2 | PosternKit: client, models, WebSocket, sign-in | Data layer without UI |
| 3 | The window: sidebar, list, reading pane, read-only | It looks and scrolls like a Mac app |
| 4 | Actions and compose | Daily use is possible |
| 5 | Search, notifications, system integration | Can replace Apple Mail |
| 6 | Settings, onboarding, polish, accessibility | Store quality |
| 7 | TestFlight for Mac, store assets, review | Release |

Each step ends with a build the owner can run. Steps 1 and 2 have no design risk and can
start at once; step 3 is where the look is decided and gets a design review before step 4.

## Open questions

- Minimum macOS version. Proposal: macOS 15, to use current SwiftUI list and toolbar APIs
  without workarounds.
- Whether the Mac app may also run without a Hub (direct to providers only). Proposal: no,
  same as the phone, the Hub stays the place where accounts are set up.
- The Windows app follows the same idea (native front end on the same engine). Its plan is
  written when the build machine is available.
