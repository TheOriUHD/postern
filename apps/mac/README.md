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
| `POSTERN_DEV_HUB_URL`, `POSTERN_DEV_HUB_TOKEN` | Use this Hub and desktop device token instead of the browser sign-in (stored in the keychain like a normal sign-in). |
| `POSTERN_DEV_SIDEBAR=<view>` | Start in another list, for example `starred`. |
| `POSTERN_DEV_OPEN=<n>` | Open the n-th conversation of the list after loading. |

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
Postern/App/                 the App, menu commands, Settings
Postern/Onboarding/          the welcome window (Hub address, sign-in)
Postern/Main/                window model, sidebar, conversation list, conversation, mail web view
Postern/Support/             colours, dates, avatars, device name
Postern/Resources/           assets, generated Info.plist and entitlements
```

## What works

- The engine starts inside the App Sandbox (network client and server entitlements only),
  listens on `127.0.0.1`, syncs with the Hub and the mail servers, and keeps its database in
  the app's container. If the Hub revokes the device, the app signs out.
- Sign-in: Hub address, then the Hub's own sign-in page in an ephemeral
  `ASWebAuthenticationSession` (`postern://auth`, PKCE, Cloudflare Access headers if the Hub
  hands them over). The device token is kept in the keychain.
- Main window: `NavigationSplitView` with a source-list sidebar (Inbox, Starred, Snoozed,
  Follow-Ups, Screener when on, Sent, Archive, All Mail, Junk, Trash; Spaces; mailboxes in
  their colours with their folders; tags), unread badges, and a sync status line.
- Conversation list: sender, subject, two-line snippet, date, unread dot, mailbox colour bar,
  flag, attachment and draft markers, Split Inbox sections when the account uses them,
  paging, live updates.
- Reading pane: the conversation with collapsed and expanded messages, recipients, security
  warnings, remote images blocked until "Load Images", attachments listed. Bodies render in a
  `WKWebView` with JavaScript off, a CSP of `default-src 'none'` (images only from the engine
  and `data:`), no persistent website data, and links opened in the default browser (http,
  https, mailto only). Plain and simple mail follows light and dark mode; designed mail sits
  on a white sheet.
- Opening a conversation marks it read, as the account setting says.
- Toolbar and Message menu: Archive (⌃⌘A), Move to Trash (⌘⌫), Mark as Read/Unread (⇧⌘U),
  Flag (⇧⌘L), each disabled when it cannot apply. Mailbox menu: Go to Inbox … All Mail
  (⌘1–⌘6). Search Mail (⌥⌘F) searches through the engine.
- Settings: the Hub, the engine's state, Sign Out.

## What is next

- Step 4: reply, compose and send; snooze, move to folder, tags; open and Quick Look
  attachments (they are listed but cannot be opened yet).
- Step 1 leftovers outside this folder: a CI job that builds the macOS engine and a smoke test
  in a sandboxed test host.
- Pairing with a code from another device: the Hub gives a desktop client a cookie, not a
  token, when pairing, so this needs a Hub change first. Browser sign-in works.
- Unread counts per Space (the Hub's counts have none).
- Steps 5 to 7 as in the plan: notifications, Spotlight, Handoff, accessibility audit,
  localisation, App Store.
