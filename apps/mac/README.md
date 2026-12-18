# Postern for Mac

The native macOS app: SwiftUI and AppKit on the same Go mail engine the phone uses
(`hub/engine`). The engine runs inside the app's sandbox, talks to the Hub and the mail
servers, and serves the Hub API on a loopback port. The app is a front end on that API.
The App Store build is sandboxed; the download from the website is a Developer ID build without
the sandbox that updates itself ([Direct download and updates](#direct-download-and-updates)). See `docs/dev/MAC-APP-PLAN.md` for the plan. This folder covers steps 1 to 3: the engine in
a sandboxed app, the data layer, and a read-only three-column window.

## Build and run

You need Xcode 16 or later, [XcodeGen](https://github.com/yonaskolb/XcodeGen) (`brew install
xcodegen`), Go, and gomobile (see `docs/apps/ios.md` for the gomobile setup).

```sh
apps/mobile/scripts/build-engine.sh macos      # builds apps/mac/Engine.xcframework
cd apps/mac
xcodegen                                       # writes Postern.xcodeproj from project.yml
xcodebuild -scheme Postern -configuration Debug -destination 'platform=macOS' \
  -derivedDataPath build/DerivedData -allowProvisioningUpdates build
open build/DerivedData/Build/Products/Debug/Postern.app
```

Tests (PosternKit, Swift Testing):

```sh
xcodebuild -scheme Postern -destination 'platform=macOS' -derivedDataPath build/DerivedData test
```

Signing is automatic with the team in `project.yml`; an Apple Development certificate in
Xcode is enough. No provisioning profile is needed: the app uses no capability that needs
one (the sign-in is kept in the login keychain, not the data-protection keychain).

`Engine.xcframework`, `Postern.xcodeproj` and `build/` are generated and gitignored.

### Against a local dev Hub

Never point a development build at a Hub with real mail. A local Hub with `devmail`:

```sh
cd hub
go build -o /tmp/postern-dev/postern-hub ./cmd/hub
go build -o /tmp/postern-dev/devmail ./cmd/devmail
/tmp/postern-dev/devmail &                     # IMAP :1143, SMTP :1025, HTTP :1080
POSTERN_DEV=1 /tmp/postern-dev/postern-hub --data-dir /tmp/postern-dev/hub --listen 127.0.0.1:18080
```

Set the Hub up in the browser at `http://127.0.0.1:18080`, add the devmail mailboxes, then in
Postern enter `http://127.0.0.1:18080` and sign in. Plain `http` is accepted only for
`localhost`, `127.0.0.1` and `.test`, `.local` and `.localhost` names.

Debug builds also read these environment variables (not compiled into Release):

| Variable | Effect |
|---|---|
| `POSTERN_DEV_HUB_URL`, `POSTERN_DEV_HUB_TOKEN` | Use this Hub and device token instead of the browser sign-in (stored in the keychain like a normal sign-in). |
| `POSTERN_DEV_KEYCHAIN_SERVICE=env` | Take the sign-in from the two variables above only; nothing is read from or written to the keychain (your own sign-in stays untouched, and it works while the keychain is locked). |
| `POSTERN_DEV_NO_NOTIFICATION_PROMPT=1` | Don't ask for notification permission (the system alert would cover the window in UI tests). |
| `POSTERN_DEV_SIDEBAR=<view>` | Start in another list, for example `starred`. |
| `POSTERN_DEV_OPEN=<n>` | Open the n-th conversation of the list after loading. |
| `POSTERN_DEV_SCRIPT="step;step…"` | Run actions after loading (see `Postern/Support/DevScript.swift`: `open 0;do thread.archive;undo;compose a@x.test|Hi|Text;send;shot name` …). Each step is logged to `tmp/devscript.log` in the app's container. |

## Structure

```
project.yml                  XcodeGen: app, PosternKit framework, unit tests
Engine.xcframework           gomobile static library (generated)
PosternKit/Sources/
  EngineHost.swift           starts and stops the Go engine; data under Application Support/Postern/engine/<hub>
  APIClient.swift            typed async client for /api/v1 (engine or Hub), no redirects followed
  Models.swift, JSON.swift   API types, decoded leniently the way the Hub writes them
  LiveUpdates.swift          the engine's WebSocket (/api/v1/ws): auth, ping, reconnect with backoff
  MailStore.swift            @Observable account state: bootstrap, change feed, counts, commands
  ThreadListStore.swift      one paged list, kept current from the change feed
  ThreadDetailStore.swift    one open conversation and its message bodies
  AppSession.swift           signed out / starting / ready / failed; keychain; sign-out and revocation
  HubSignIn.swift            app-login with PKCE, redirect parsing, code exchange
  Keychain.swift             the stored sign-in
  ZeroAccess.swift           the device key, sealed boxes (push previews, the account key), the account key
  EmailDocument.swift        the HTML document a message body is shown in (CSP, dark mode, sizing)
  UpdateFeed.swift           the update manifest, semver, the Ed25519 signature check (direct build only)
  Updater.swift              the self-updater: check, download, verify, stage, swap on quit or Restart (direct build only)
PosternKit/Tests/            decoding tests on JSON shaped like the real API; sign-in, query, document, update tests
PosternUITests/              XCUITests that drive the app against a dev Hub (scripts/ui-test.sh)
Postern/App/                 the App, menu commands, Settings; Updates.swift (Check for Updates…, direct build only)
Postern/Onboarding/          the welcome window (Hub address, sign-in)
Postern/Main/                window model, sidebar, conversation list, conversation, mail web view
Postern/Support/             colours, dates, avatars, device name; SystemIntegration (notifications,
                             mailto:, Dock badge, menu bar extra, quick-compose hot key, Handoff,
                             sign-in approval)
Postern/Resources/           assets, generated Info.plist; Postern.entitlements (sandbox: Debug, App Store),
                             Postern-Direct.entitlements (Developer ID: none)
scripts/package.sh           the signed, notarized download: Postern-<version>.dmg and Postern-<version>-mac.zip
scripts/update-e2e.sh        the self-updater end to end against a local feed
```

## What works

The mail side matches the web app. [PARITY.md](PARITY.md) lists every feature, marks what was
checked against a development Hub, and notes what the engine API cannot do.

- The engine runs inside the App Sandbox, syncs with the Hub and mail servers, and keeps its
  database in the app's container. Sign-in uses the Hub's page in `ASWebAuthenticationSession`.
- Mail windows (`WindowGroup`, tabs, the place restored per window): sidebar with counts and
  drop targets, Drafts and Scheduled, Spaces, mailboxes, folders, tags; the conversation list
  with density and avatar options, swipe actions, context menus, multi-selection and drag; the
  reading pane with a hover action bar, attachment thumbnails, Quick Look, drag-out, invites,
  the Screener, remote-picture choices and the designed-mail card.
- Every conversation action is optimistic, undoable from the toast, Edit ▸ Undo or `z`, and
  reverted when the Hub refuses it (`Commands.swift` ports `inverseOf` from packages/core).
- Compose in its own window or inline: an `NSTextView` rich editor producing the web's draft
  HTML (`DraftHTML.swift`, `RichTextHTML.swift`), token recipients with autocomplete,
  identities and signatures, attachments and inline images, autosave with conflict handling,
  send later, reminders, and undo send.
- Single-key shortcuts and g-sequences (honouring custom keys), the ⌘K palette, a full menu bar,
  a customisable toolbar (Apple Mail's short default set).
- On the Mac: notifications with Archive / Mark as Read / Reply, `mailto:` and "default mail
  app", Dock badge, an optional menu bar extra and quick-compose shortcut, sign-in approval
  from anywhere, Handoff of the open conversation between Macs.

## Tests

```sh
# Unit tests (no signing needed):
xcodebuild -scheme Postern -destination 'platform=macOS' CODE_SIGNING_ALLOWED=NO test -only-testing:PosternKitTests
# UI tests against a throwaway dev Hub with devmail (needs an unlocked Mac and code signing):
scripts/ui-test.sh                    # all; v3-*.png screenshots go to build/screenshots
scripts/ui-test.sh ScreenshotTour     # one class, or Class/testMethod
```

`scripts/ui-test.sh` builds the Hub and devmail into a temporary folder, sets up a test admin
with two devmail mailboxes, signs in two test devices (one for the app, one for "another
device" changes), runs the `PosternUITests` scheme and stops everything. The first run asks to
let Xcode's test runner control the computer.

## Direct download and updates

The app is built in three configurations (`project.yml`):

| Configuration | For | App Sandbox | Updater | Signing |
|---|---|---|---|---|
| Debug | development | yes | compiled in, checks by itself only when `POSTERN_UPDATE_FEED` is set | Apple Development (automatic) |
| Release | the App Store | yes | **not compiled in** (`POSTERN_UPDATER` is off) | App Store (automatic) |
| Direct | the download from the website | **no** | yes | Developer ID Application, hardened runtime, notarized |

**Why the direct build has no App Sandbox.** An app in the sandbox can't replace its own bundle:
Sparkle does it with XPC services and an installer launched outside the sandbox, which is a lot
of machinery to carry for one feature. Like Atelier, the Developer ID build is not sandboxed
and replaces itself with a small helper script, and the App Store build stays sandboxed and is
updated by Apple. What the direct build gives up: the engine's data is in
`~/Library/Application Support/Postern/engine` (not in a container) and the preferences in
`~/Library/Preferences/app.postern.plist`; the sign-in stays in the login keychain. Hardened
runtime stays on, with no exceptions. The first start of a Developer ID copy on a Mac where a
development copy saved a sign-in asks once for keychain access (the item belongs to the other
signature); "Always Allow" or signing in again settles it.

**New mail while Postern is quit** comes as a push through the relay, like on iPhone (the
Mac registers as `platform: "macos"`; the Hub hands it to the relay as an APNs device and
skips it while the app's own connection is up). Push needs a provisioning profile: the
Release build gets it from the App Store profile (`Postern-AppStore.entitlements`); the
Direct build only when a Developer ID provisioning profile for `app.postern` with Push
Notifications is at `~/.postern-release/Postern_Direct_Push.provisionprofile` (or
`POSTERN_PUSH_PROFILE`), and builds without push otherwise. Debug has no push.

**Zero-access** ([docs/dev/ZERO-ACCESS.md](../../docs/dev/ZERO-ACCESS.md)). At every sign-in the
app makes a P-256 device key (Secure Enclave when the build may use the data-protection keychain,
else a key in the login keychain), sends its public half with the sign-in (`device_key`) and
registers it (`PUT /devices/current/key`). The Hub's page seals the account key to it; the app
keeps that key in the keychain and gives it to the engine, which unlocks a locked Hub by itself.
Without it (a passkey or single sign-on sign-in, or a sign-in from before device keys) the mail
window asks for the password once (the engine derives the keys on the Mac; the Hub never sees it). Approving another device's
sign-in sends the account key along, sealed to that device. Sign-out deletes both keys. Pushes
to a device with a key carry only "New mail" and a sealed preview: macOS shows them as they
come while Postern is quit (there is no notification service extension on the Mac yet), and
the app replaces them with the real preview once it runs.

### Building the download

```sh
apps/mac/scripts/package.sh 0.9.0 dist/                # engine, build, sign, notarize, wait, staple
apps/mac/scripts/package.sh 0.9.0 dist/ --finish       # Apple was slow: collect it later (exit code 2 meant "still waiting")
apps/mac/scripts/package.sh 0.9.0 dist/ --status       # just ask Apple
```

It writes `Postern-<version>.dmg` (the app and an Applications link; signed, notarized, stapled)
and `Postern-<version>-mac.zip` (the update package, `ditto -c -k --keepParent` of the stapled
app) and checks both with `codesign`, `spctl` and `stapler`. The version is semver: `MARKETING_VERSION`
gets its x.y.z, Info.plist's `PosternVersion` the whole version (`0.9.1-beta.1`), which is what
the updater compares. It needs the "Developer ID Application" certificate of team WG7XM5NA8P in
the login keychain and the notarization login `atelier-notary` (`APPLE_KEYCHAIN_PROFILE` for
another); a locked screen locks the keychain too. The app is sent to Apple first, then the disk
image made from the stapled app; each waits up to 45 minutes (`POSTERN_NOTARY_WAIT`), and the
state is kept in `build/package/<version>/`, so `--finish` resumes after a restart. Other flags:
`--skip-engine`, `--no-notarize`, `--test` (below), `--force`.

### How the updater works

It follows `docs/dev/UPDATES.md`: at start and every 30 minutes (Settings ▸ This Mac ▸ Updates:
"Check for updates automatically", channel Stable or Beta; a beta build starts on Beta) and from
Postern ▸ Check for Updates…, it reads `<feed>/<channel>/latest.json`. The `macos-universal-zip`
entry's Ed25519 signature is checked with the built-in public key before anything is downloaded,
the size and sha512 after. The zip is unpacked into `~/Library/Caches/app.postern/Updates`; the new
bundle must have the same bundle id, the version the manifest names, and a valid code signature
(nested code included) from the same Team ID as the running app. Then it waits: the sidebar and
the app menu offer **Restart to Update**, and quitting installs it too. A detached `/bin/sh`
helper waits for the app to end, moves the old bundle aside, the new one in (and the old one back
if that fails), removes the quarantine flag and, on Restart, opens it. A copy that can't replace
itself (run from the disk image, translocated, in a folder it can't write, or sandboxed) offers the
disk image instead, checked the same way and saved to Downloads.

The feed is `https://updates.posternmail.app`; `POSTERN_UPDATE_FEED` overrides it in every
build that has the updater (packages must be signed with the release key whatever the feed).
`POSTERN_UPDATE_LOG=<file>` writes each step to a file (Debug and test builds).

### Testing it

```sh
xcodebuild -scheme Postern -destination 'platform=macOS' -derivedDataPath build/DerivedData-launch \
  CODE_SIGNING_ALLOWED=NO test -only-testing:PosternKitTests/UpdateTests
apps/mac/scripts/update-e2e.sh                # builds 0.9.0-test.1 and -test.2 with --test if needed
```

`package.sh --test` builds a signed, unnotarized copy with its own bundle id
(`app.postern.updatetest`: its own preferences, caches and keychain item, so it never reads the
real app's sign-in) and a test hook (`POSTERN_UPDATE_TEST_RESTART=1` presses Restart to Update
as soon as an update is ready). `update-e2e.sh` installs test.1 into a temporary folder (never
`/Applications`), serves feeds signed with `~/.postern-release/update-signing.key` from
`python3 -m http.server`, and checks that a manifest whose sha512 doesn't match its signature is
refused before the package is requested, that a package changed after signing is refused by its
sha512, that a good update is installed by Restart (test.2 then runs from the same place), and
that a copy run from the disk image offers the disk image.

## What is next

- A CI job that builds the macOS engine, and a smoke test in a sandboxed test host.
- Pairing with a code from another device. The Hub gives desktop clients a cookie when pairing, not a token, so this needs a Hub change first.
- A share extension (share a page or file into a new message): needs an app group and a shared keychain item.
- Steps 5 to 7 of the plan: Spotlight, a full accessibility audit, localisation, the App Store.
