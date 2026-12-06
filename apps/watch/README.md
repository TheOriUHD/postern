# Postern on Apple Watch

A small companion to the iPhone app: the unified Inbox on your wrist. You can read a conversation, reply by dictation, Scribble or a quick reply, and archive, trash, star, mark read or snooze. It also has a Smart Stack widget and complications. Settings, rules, compose from scratch and everything else stay on the iPhone and the Mac.

Plan and App Store notes: [docs/dev/WATCH-APP-PLAN.md](../../docs/dev/WATCH-APP-PLAN.md).

## Layout

| Path | What |
|---|---|
| `App/` | The watch app (SwiftUI, watchOS 11+, Swift 6 strict concurrency). |
| `App/AppModel.swift` | Everything the screens show: sign-in, Inbox, actions, reply, cache, widget snapshot, background refresh. |
| `App/PhoneLink.swift` | The watch's side of WatchConnectivity: receives the sign-in from the phone, asks for one, and relays Hub requests through the phone. |
| `App/CredentialStore.swift` | The watch's Hub sign-in, kept in the watch keychain. |
| `App/Views/` | Inbox, conversation, actions/snooze sheets, reply, setup, search. |
| `App/DevScreen.swift` | DEBUG only: opens a given screen at launch (used for screenshots). |
| `Widgets/` | WidgetKit extension: unread count and the newest sender (circular, rectangular, inline, corner). |
| `PosternWatchKit/` | Swift package with models, Hub client, commands, plain-text rendering, reply, snooze times and the WatchConnectivity formats. It is compiled straight into both targets and has unit tests (`swift test`). |
| `project.yml` | XcodeGen spec to build the watch app on its own. The `.xcodeproj` is generated and not checked in. |
| `scripts/dev-hub.sh` | A throwaway local Hub with fake mail (`hub/cmd/devmail`) and a watch sign-in made exactly the way the phone makes one: a companion, or with `PAIRING=1` the fallback pairing flow. It also shows that the vault refuses the watch's token. |
| `scripts/screenshots.sh` | Builds the app for the simulator, installs it and screenshots every screen into `build/screenshots/`. |

`JSON.swift` and `Names.swift` are copies of the Mac app's `apps/mac/PosternKit` files, marked as copies at the top. `Models.swift` is a trimmed copy of the Mac models. Keep them in step when the protocol changes. Sharing one package with the Mac app is a later step (see the plan).

## Build and run

You need Xcode with the watchOS SDK and a watchOS simulator runtime (`xcodebuild -downloadPlatform watchOS`), plus XcodeGen (`brew install xcodegen`).

```sh
cd apps/watch
swift test --package-path PosternWatchKit      # unit tests: models, client, commands, text, reply, snooze, link formats
xcodegen && open PosternWatch.xcodeproj         # or build from the command line:
xcodebuild -project PosternWatch.xcodeproj -scheme PosternWatch \
  -destination 'generic/platform=watchOS Simulator' build \
  CODE_SIGN_IDENTITY=- CODE_SIGN_STYLE=Manual DEVELOPMENT_TEAM=   # ad-hoc: needs no keychain
```

### Against a local dev Hub (never a real one)

```sh
apps/watch/scripts/dev-hub.sh start      # Hub on 127.0.0.1:48080, devmail, seeded mail, a watch sign-in
apps/watch/scripts/screenshots.sh        # every screen on the simulators in build/sims.txt
apps/watch/scripts/dev-hub.sh stop
```

In DEBUG builds the watch takes its sign-in from the environment when it has none in its keychain. Set these with `SIMCTL_CHILD_…` for `simctl launch`, or in the scheme: `POSTERN_DEV_HUB_URL`, `POSTERN_DEV_HUB_TOKEN`, `POSTERN_DEV_DEVICE_ID`. `dev-hub.sh` writes them to `build/dev-hub.env` (mode 600, git-ignored).

Other DEBUG switches:
- `POSTERN_DEV_SCREEN`: `inbox`, `conversation:N`, `actions:N`, `reply:N`, `snooze:N`, `search:words` or `setup`, where N is an Inbox row.
- `POSTERN_DEV_OFFLINE=1`: no network.
- `POSTERN_DEV_SCROLL=end`: open a conversation scrolled to its end.

`build/sims.txt` lists the simulator UDIDs to shoot. Create one 41 mm and one 49 mm watch with `xcrun simctl create`.

### Inside the iPhone app

The shipped watch app is built inside the iPhone app's Xcode project. `apps/mobile/plugins/withWatchApp.js` (in `app.json`) runs on `expo prebuild`. It:
- copies `App/`, `Widgets/` and the kit sources into `ios/PosternWatch/`;
- adds the watch app target (`<bundle id>.watchkitapp`) and the widget extension (`….watchkitapp.widgets`);
- embeds the watch app in the iPhone app ("Embed Watch Content").

`project.yml` and the plugin carry the same build settings; change both together. After a change in `apps/watch`, run `expo prebuild` again (or copy the changed files into `ios/PosternWatch/`).

## How the watch signs in

The watch has its own device sign-in on the Hub, listed as "Apple Watch" (client kind `watchos`) next to its phone in Settings → Devices and revocable there like any other device.

1. On the watch, **Connect** sends `setup.request` to the phone over WatchConnectivity. In the phone app you can also use Settings → Apple Watch → Connect Apple Watch.
2. The phone (`apps/mobile/src/lib/watch.ts`) asks its Hub for a companion sign-in with its own session: `POST /devices/current/companions` with `{"client":"watchos","deviceName":"Apple Watch"}`.
   - Nothing is announced to other devices.
   - The companion never gets mailbox credentials.
   - The Hub signs it out together with the phone (revoked, signed out or expired).

   A Hub from before companion devices answers 405/404. The phone then runs the ordinary pairing flow and plays both sides:
   1. `POST /pairing` with its own token;
   2. `POST /pairing/claim` as `client: "ios"`, `deviceName: "Apple Watch"`;
   3. `POST /pairing/claims/{id}/approve`;
   4. polls `GET /pairing/claims/{id}` for the watch's token.

   It does not show its own "Connect a new device?" prompt for that claim.
3. The phone sends `setup.credentials` with the Hub address, the token, the gateway (Cloudflare Access) headers and the device id. It uses `sendMessage`, or `transferUserInfo` when the watch is away. The watch stores them in its keychain.
4. The phone keeps only the watch's device id. When you disconnect, or sign out on the phone, it revokes that device and sends `setup.signOut`. The phone's application context (`phone.state`) also tells the watch whether the phone is signed in, so a watch whose phone signed out drops its sign-in too.

The watch talks to the Hub directly. When it gets no answer at all, it sends the request to the phone (`relay`). The phone passes it on with the watch's own token. It only does this for the Hub the phone is signed in to, under `/api/v1/`, and only for answers up to 60 KB. When neither way works, the Inbox shows "Offline" with the time of the cached list, or "Can't Reach Your Hub".

Message formats: `PosternWatchKit/Sources/PosternWatchKit/WatchLink.swift`. The phone side is `apps/mobile/modules/watch-link/ios/WatchLinkHub.swift`.

## What works (verified in the simulator against the dev Hub)

- **Inbox:** unified Inbox with sender, subject, preview, mailbox colour bar and unread dot. Crown scrolling, pull to refresh, load more, and a cached list when offline.
- **Conversation:** the newest message as plain text, with quotes and signatures' quoted tails removed and links shortened. Older messages are collapsed and expand on tap. Pictures and attachments become an "Open on iPhone" hint.
- **Actions:**
  - Swipe actions follow the account's swipe settings, plus a "More" sheet with Reply, Archive, Trash, Read/Unread and Star.
  - Snooze offers later today, tomorrow and next week.
  - Changes are optimistic with haptics, and undone if the Hub refuses.
  - Read-on-open honours `markReadOnOpen`: immediately, after a delay, or never.
- **Reply:**
  - Dictation or Scribble through the system text field, or a quick reply: your templates first (short plain-text ones), then built-in ones.
  - The reply goes out from the right identity through the Hub's reply prefill, with an Undo toast for the account's undo-send time.
- **Search:** search, through the Hub.
- **Setup, signed-out and offline states.**
- **Widgets:** Smart Stack widget and complications from a snapshot the app writes.
- **Notification actions:** the watch registers the same "mail" category (Archive, Mark as Read) as the phone.
- **Handoff:** an open conversation is offered to the iPhone, which opens it through `postern://thread/lookup`.

## What's next

- Try the hand-over, relay, Handoff and notification actions on a real iPhone and watch. They can't be tried in the simulator here; see the plan for exactly what is untested.
- Register the app group `group.app.postern.watch` and the two watch bundle ids on the team before the first device build.
- Share `PosternKit` with the Mac app as a package instead of copying.
- Custom notification long-look, only if the mirrored notifications prove too plain.
