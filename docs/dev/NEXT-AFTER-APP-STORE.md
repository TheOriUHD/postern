# After the first App Store version

Decided 2026-12-07: the first App Store version (iPhone and iPad app 0.9.3 with the watch app)
ships without the two items below. Both are going to happen; this page keeps the plan so
nothing is rediscovered.

## 1. iPhone Duo: a really good version

Today nothing in the app is Duo-specific: no posture handling, no two-screen layout, no hinge
awareness. The app is portrait-only (`apps/mobile/app.json`, `orientation`) and has an iPad
layout (`supportsTablet`), so a basic version already runs on the Duo's large inner screen.
App Store Connect has an iPhone Duo screenshot slot, empty for now.

Estimate: a decent version in a few days, a really good one in one to two weeks.

- **Open (large inner screen):** the iPad two-pane layout (list left, message right), tuned to
  the Duo's aspect ratio.
- **Half open (laptop posture):** list on top and message below, or message on top and compose
  or keyboard below. This is what makes it feel made for the device.
- **Closed (small outer screen):** the phone layout. Closing and opening keeps the place in the
  inbox (selected thread, scroll position, an open draft).
- **Smaller pieces:** keep content off the hinge, allow rotation (portrait-only today), drag and
  drop between panes, Duo screenshots.
- **Testing:** the iOS simulator has Duo postures (`mcp__Claude_Code_iOS_Simulator__control`,
  `set_posture`); hardware is not needed for most of it.

### Started 2026-12-08

**Toolchain.** The Duo APIs are iOS 27.1: `ArrangementView` (split and overlay layouts across
the hinge), `ReservedRegion` (fold and camera) and `onHingeChange`, with toolbars moving to a
vertical bar on builds made with the 27.1 SDK
([Apple forums](https://developer.apple.com/forums/thread/847644)). This Mac had Xcode 27.0
and the iOS 26.4 simulator, so neither the SDK nor a Duo simulator was there yet.

**Open choice: what "native" means.**

- *SwiftUI app* replacing the Expo app on iPhone and iPad. `apps/mac/PosternKit` (API, models,
  stores, engine host; AppKit only in `RichTextHTML.swift` and `Updater.swift`) can be shared,
  and the watch app is already SwiftUI. It is a rewrite to the Expo app's feature set (about
  20,000 lines of TypeScript), and the Expo app stays for Android.
- *Adapt the Expo app*: much less work, but the Duo APIs have to be bridged one by one.

## 2. The Mac App Store

The native Mac app (`apps/mac`) already ships as a signed, notarized download with its own
update feed (`updates.posternmail.app`). The Mac App Store build is separate and not done: a
sandboxed Release build on the same app record as the iPhone app, updated by Apple instead of
the feed. The plan and the sandbox constraints are in `MAC-APP-PLAN.md`, "Mac App Store"
(step 7 there).

## Also open

- Android (needs a Firebase project; the official relay has no FCM yet, `deploy/cloudflare-relay/`).
- Whether Hubs use the official relay by default (opt-in today, `docs/relay.md`).
