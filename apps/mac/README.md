# Postern for Mac

The native macOS app: SwiftUI and AppKit on the same Go mail engine the phone uses
(`hub/engine`). The engine runs inside the app's sandbox, talks to the Hub and the mail
servers, and serves the Hub API on a loopback port. The app is a front end on that API.
See `docs/dev/MAC-APP-PLAN.md` for the plan. This folder covers steps 1 to 3: the engine in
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
  EmailDocument.swift        the HTML document a message body is shown in (CSP, dark mode, sizing)
PosternKit/Tests/            decoding tests on JSON shaped like the real API; sign-in, query, document tests
PosternUITests/              XCUITests that drive the app against a dev Hub (scripts/ui-test.sh)
Postern/App/                 the App, menu commands, Settings
Postern/Onboarding/          the welcome window (Hub address, sign-in)
Postern/Main/                window model, sidebar, conversation list, conversation, mail web view
Postern/Support/             colours, dates, avatars, device name; SystemIntegration (notifications,
                             mailto:, Dock badge, menu bar extra, quick-compose hot key, Handoff,
                             sign-in approval)
Postern/Resources/           assets, generated Info.plist and entitlements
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

## What is next

- A CI job that builds the macOS engine, and a smoke test in a sandboxed test host.
- Pairing with a code from another device. The Hub gives desktop clients a cookie when pairing, not a token, so this needs a Hub change first.
- A share extension (share a page or file into a new message): needs an app group and a shared keychain item.
- Steps 5 to 7 of the plan: Spotlight, a full accessibility audit, localisation, the App Store.
