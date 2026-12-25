# Postern for Windows

A native Windows front end (WinUI 3, C#, .NET 10) on the Postern mail engine. The engine is
the Hub binary in client mode (`postern-hub.exe engine`), run as a child process; the app
talks to it over its local HTTP and WebSocket API. Plan and reasoning:
[docs/dev/WINDOWS-APP-PLAN.md](../../docs/dev/WINDOWS-APP-PLAN.md).

Status: 0.9.0, ready for the launch. The app reads, acts on, searches and writes mail, and has
the web app's settings, command palette and keyboard shortcuts. It ships as a per-user installer
for x64 and ARM64 and updates itself ([Packaging and updates](#packaging-and-updates)). Each item
and its verification state is in [PARITY.md](PARITY.md) (counts at the top). It is tested on
Windows against a local dev Hub with fake mail: Core unit tests and FlaUI UI Automation tests that
drive the real app, in light and dark, and an end-to-end test of the installed app updating
itself. Not done yet: code signing (no certificate), ARM64 runs (it builds), MSIX for the Store,
and the remaining `[ ]` items in PARITY.md.

## Build

Needs on Windows 10 1809+ / 11 (x64 or ARM64): the .NET 10 SDK. Nothing else: the Windows
App SDK comes from NuGet and is bundled into the app (self-contained); WebView2 is part of
Windows 11 and current Windows 10. Visual Studio is optional.

The engine is Go and is built on macOS or Linux (or on Windows with Go installed):

```sh
apps/windows/scripts/build-engine.sh            # -> apps/windows/engine/postern-hub.exe (x64)
apps/windows/scripts/build-engine.sh --devmail  # also devmail.exe, the fake mail server for testing
apps/windows/scripts/build-engine.sh arm64      # ARM64
```

On Windows with Go: `apps\windows\scripts\build-engine.ps1`.

Then on Windows:

```powershell
.\apps\windows\scripts\build.ps1                 # Core tests + app (Debug, x64)
.\apps\windows\scripts\build.ps1 -Configuration Release -Platform ARM64
```

The app lands in `src\Postern.App\bin\<Platform>\<Configuration>\net10.0-windows10.0.19041.0\win-<arch>\Postern.exe`
with `engine\postern-hub.exe` next to it.

From a Mac, `scripts/sync-to-windows.sh [ssh-host]` copies this folder (without bin/obj) to
`C:\build\postern\apps\windows` on a Windows machine over SSH.

`Postern.Core` and its tests are plain `net10.0` and also build and run on macOS and Linux:

```sh
dotnet test apps/windows/tests/Postern.Core.Tests/Postern.Core.Tests.csproj
```

## Run

Start `Postern.exe`, enter the Hub's address, and sign in in the window that opens (the
Hub's own sign-in page). The app keeps the device token (DPAPI, current user) and the
engine's mail data in `%LOCALAPPDATA%\Postern`; logs are in `%LOCALAPPDATA%\Postern\logs`
(`app.log`, `mail.log` for the engine). "Sign out" in the account menu signs this device
out at the Hub and deletes the local data.

### With a local development Hub and fake mail

Never use a real Hub or real credentials for testing. `scripts/dev-hub.ps1` starts devmail
(fake IMAP/SMTP) and a Hub in development mode on `http://127.0.0.1:28080`, with data in
`apps\windows\devdata` (gitignored). On first run it creates a test admin
(`pat@example.test`, random password in `devdata\test-password.txt`), two mailboxes
(`you@work.test` blue, `you@personal.test` orange) and a space.

```powershell
.\apps\windows\scripts\dev-hub.ps1 -Test        # Core tests including the real-engine end-to-end test
.\apps\windows\scripts\dev-hub.ps1 -Smoke 40    # runs the Debug app against it for 40 s, prints the app log, exit 0 = OK
.\apps\windows\scripts\dev-hub.ps1 -Wait        # keeps it running: sign in from the app at http://127.0.0.1:28080
```

`-Smoke` needs an interactive desktop (a local or RDP session): WinUI cannot open a window
in an SSH session.

Debug builds accept these options. Release builds ignore them.

- `--dev-hub URL --dev-token-file FILE`: skip onboarding and use a test device token.
- `--dev-fake-scam rows|columns`: sample fake-mail warnings, AI screening and the column layout over
  the dev Hub's mail.
- `--dev-engine-file FILE`: the app writes its engine's address and token there, so tests can
  call the engine API. dev-hub.ps1 points it at `POSTERN_APP_DATA\dev-engine.json`.
- `--open TARGET`: open a screen at start. Examples: `compose`, `palette`, `shortcuts`,
  `conversation`, `settings:tags`, `settings:rules/new`, `settings:devices/pair`,
  `settings:mailboxes/add`.
- `--theme light|dark`: force the theme for this run. Unlike the theme in Settings, it is not saved.
- `--smoke-seconds N`: open the first conversation, log what is on screen, and exit.
- `--dev-mailbox-status EMAIL=STATUS[:PROGRESS]` (repeatable): show a mailbox with another
  status, for example `you@work.test=backfilling:0.42` or `you@work.test=auth_error`. The list's
  "Downloading your mail" and reconnect empty states need it, because devmail mailboxes are live.
- `--dev-rule-attention N`: show "Rule mail needs you" with N, without a rule waiting in the queue.

`POSTERN_APP_DATA` gives a run its own data folder.

#### Running GUI work over SSH: `desktop-run.ps1`

`scripts/desktop-run.ps1 -Script X.ps1 [-Arguments "..."] [-TimeoutSeconds N]` runs a script
on the desktop of the user who is signed in at the console. It needs no password and changes
no settings. It works like this:

1. It registers a one-off scheduled task with an interactive principal.
2. The task runs the script under `conhost --headless`, so no console window covers the app
   in screenshots.
3. It waits for the task and prints the log (`C:\build\desk\<id>.log`).
4. It removes the task.

`scripts/screenshot.ps1 -Out X.png [-Process Postern]` saves the screen or one window. It
must run on the desktop, through desktop-run.ps1.

#### `dev-hub.ps1` options

- `-Instance N` runs a second, independent dev Hub on ports +10·N, with data in `devdata-N`,
  so two runs don't collide.
- `-Shot FILE` takes a screenshot at the end of `-Smoke`.
- `-UiTest <filter|all>` runs `tests/Postern.UiTests` against the Hub.
- `-Shots DIR` sets where the tests save their screenshots. The default is
  `build\screenshots`, as `<name>-light.png` and `<name>-dark.png`.

### UI tests

The UI tests use FlaUI (UIA3). They start the Debug `Postern.exe` against the dev Hub, each
with its own data folder, and drive it the way a user would. The suites:

- SmokeTests
- MailActionTests: reader bar, context and message menus, multi-select, drag, keyboard
  shortcuts and palette, drafts and scheduled, screener, invite card. The `List_` tests
  (MailListTests.cs) cover the sidebar extras, filter chip and spectrum, search highlighting,
  quick actions, pinned sections, paging, scroll anchoring, empty states, Shift+X and avatars.
  The `Reading_` tests (ReadingTests.cs) cover the open conversation: position with Newer and
  Older, the error banner, skeleton and body error, wide mail fit, the fold, the reply bar,
  the reply written in the conversation, "Sending your reply…" and AI Summarize
- ComposeTests
- SettingsTests
- IntegrationTests: attachment thumbnails and preview, reading pane, swipe, search,
  notification, mailto
- UpdateTests: Settings › Updates and the sidebar's "Restart to update" against a local feed
- InstalledUpdateTests: the installed release updating itself (only with `POSTERN_E2E_DIR`, see
  [The updater](#the-updater))

Most tests run in light and dark. Run them from a Mac like this:

```sh
scripts/sync-to-windows.sh atelier-win
ssh atelier-win 'pwsh -NoProfile -File C:\build\postern\apps\windows\scripts\build.ps1 -SkipTests'
ssh atelier-win 'pwsh -NoProfile -File C:\build\postern\apps\windows\scripts\desktop-run.ps1 -Script C:\build\postern\apps\windows\scripts\dev-hub.ps1 -Arguments "-Instance 1 -UiTest all" -TimeoutSeconds 3600'
```

To run one suite or test, pass `-UiTest "FullyQualifiedName~MailActionTests"` instead of `all`.

A few things are dev-only:

- **Drag test hook.** WinUI does not start a drag and drop in an elevated process. The build
  machine's SSH session is elevated. For that case, Debug builds watch `dev-drop.txt` next
  to the engine file and drop the selected conversations on the sidebar item it names.
  `Drag_ConversationOntoArchiveAndAFolder` tries a real mouse drag first.
- **Paging hook.** Debug builds read `dev-paging.txt` next to the engine file before loading
  an older page of the list: `delay MS` slows it, `fail` fails it, `fail offline` fails it as a
  network error. The `List_Paging…` test writes and removes it.
- **Reading hook.** Debug builds read `dev-reading.txt` next to the engine file, one rule a
  line: `thread fail`, `thread fail offline`, `body delay MS`, `body fail`, `thumb fail`,
  `preview fail`. It breaks or slows opening a conversation, loading a message's text, a
  thumbnail or the preview. The `Reading_` tests write and remove it.
- **Startup theme.** It is stored in `desktop.json` (`"theme"`) and applied in the `App`
  constructor. Code-built brushes and collapsed parts then use the right theme from the
  first frame.

### Windows integration and the registry

The app is unpackaged, so it has no package identity. Because of that:

- The taskbar shows an overlay icon with the unread count, not a badge.
- The jump list (New message, Inbox) is a classic `ICustomDestinationList`.
- Notifications use the Windows App SDK AppNotificationManager, registered for an
  unpackaged app.

Everything Postern writes to the registry is under HKCU:

- `Software\Classes\Postern.mailto`: the mailto: handler.
- `Software\Postern\Capabilities` with its `URLAssociations`.
- `Software\RegisteredApplications\Postern`. With the previous two, this lists Postern
  under Settings → Default apps. The user picks the default there.
- `Software\Microsoft\Windows\CurrentVersion\Run\Postern`: written only while "Open
  Postern when you sign in" is on.
- The installer adds its uninstall entry,
  `Software\Microsoft\Windows\CurrentVersion\Uninstall\{C05536D6-CE25-4AFB-B64A-CD0B8292D342}_is1`.

`Postern.exe --unregister` removes the app's own entries (the uninstaller runs it).

Debug runs with `POSTERN_APP_DATA`, which includes every test run, write none of these. The
mailto test uses `--register-test` and test names, and removes them again.

### Editor

Compose, signatures and templates use a `contenteditable` in WebView2, not a RichEditBox.
RichEditBox round-trips only RTF. Mail, the Hub and the web app all need the same HTML that
the web composer produces (`Compose/DraftHtml.cs` is a port of `draftHtml.ts`).

## Packaging and updates

### The installer

`installer/Postern.iss` (Inno Setup 6.3+) makes a per-user installer: no admin rights, installed in
`%LOCALAPPDATA%\Programs\Postern`, a Start menu shortcut, an optional desktop shortcut, an entry in
Settings › Apps (with the icon, version and publisher "Postern") and an uninstaller. Uninstalling
runs `Postern.exe --unregister` and removes the HKCU keys listed above, the notification activator
(`Software\Classes\AppUserModelId\<path>` and its `CLSID`), the downloaded updates, and asks
whether to delete the data in `%LOCALAPPDATA%\Postern` too (silent: kept, unless `/REMOVEDATA=1`).
Neither the installer nor the app is code-signed (there is no certificate yet), so Windows
SmartScreen warns on the first download; both carry the publisher and product in their version
resources. The installer's `AppId` (`{C05536D6-CE25-4AFB-B64A-CD0B8292D342}`) must never change:
updates and uninstall find the installation by it.

```powershell
.\apps\windows\scripts\package.ps1 -Version 0.9.0 -OutDir C:\out    # both architectures
```

It builds, per architecture, the engine from `hub/` (Go, version, commit and date stamped), the app
in Release, self-contained (.NET and the Windows App SDK included; version in every assembly and in
`Postern.exe`'s version resource), and the installer, and writes `Postern-<version>-Setup-x64.exe`
and `Postern-<version>-Setup-arm64.exe` to `OutDir`. It prints `package: <target> <file> <size>
<sha512>` per installer (`-Summary file.json` also writes them as JSON). `-Arch x64` builds one.
The release tooling (`scripts/release`) calls exactly `-Version` and `-OutDir` over ssh; keep them.
The Windows machine needs the .NET 10 SDK, Go and Inno Setup (`winget install JRSoftware.InnoSetup`);
`scripts/sync-to-windows.sh --with-hub` copies `hub/` beside `apps/windows` for the engine build.

### The updater

Follows [docs/dev/UPDATES.md](../../docs/dev/UPDATES.md). `Postern.Core/Updates` has the rules
(manifest, semver, Ed25519 signature, download with size and sha512, byte-range resume), unit-tested
on any OS; `Postern.App/Services/Updates` runs them:

- It checks `<feed>/<channel>/latest.json` 8 seconds after the start and every 30 minutes while
  Settings › Updates › "Check for updates automatically" is on (default), and when "Check for
  updates" is pressed. The channel is Stable (default) or Beta; a prerelease is only offered on Beta.
  Feed: `https://updates.posternmail.app`, or `POSTERN_UPDATE_FEED` (an http(s) address).
- It verifies the entry's signature with the built-in public key **before** downloading
  `windows-<arch>-setup` into `%LOCALAPPDATA%\Postern\updates\<version>\`, then size and sha512.
  Anything else is refused and deleted. A newer release found while one waits replaces it.
- A ready update shows "Restart to update" in the sidebar, in Settings › Updates and in the
  notification area menu. It installs when Postern quits (the last window closes or Quit) or right
  away with "Restart to update": Postern starts the installer silently
  (`/VERYSILENT … /RELAUNCH=1`) as the process ends; the installer waits for Postern (named mutex
  `PosternAppRunning`) and its engine to exit, replaces the files and, after Restart, starts the new
  version. Its log is `logs\update-install.log`.
- Ed25519 comes from BouncyCastle (`BouncyCastle.Cryptography`): .NET 10 has no Ed25519 API; NSec
  would add libsodium as a native library per architecture. BouncyCastle is managed code, so the
  same check runs on x64, ARM64 and in the macOS test runs.
- Debug builds don't check unless `POSTERN_UPDATE_FEED` is set, and never run the installer.
- A copy that wasn't installed by the installer (no matching uninstall entry) says that a version
  is available and offers the download link instead.

Tests: `UpdateTests` in Postern.Core.Tests (vectors signed with the real key by
`scripts/sign-test-feed.mjs`), `UpdateTests` in Postern.UiTests (Settings › Updates against a local
feed, light and dark), and `InstalledUpdateTests`, which installs real test builds, updates through
Restart and through quitting, refuses a tampered package and a wrong signature, and uninstalls.
Run it from the Mac, where the signing key is (it never goes to Windows; only sizes and hashes come
back to be signed):

```sh
apps/windows/scripts/update-e2e.sh atelier-win C:/build/postern
```

## Structure

```
engine/                       postern-hub.exe, devmail.exe (built, gitignored)
installer/Postern.iss          the per-user installer (Inno Setup)
scripts/                      build-engine.sh/.ps1, build.ps1, package.ps1, dev-hub.ps1, desktop-run.ps1, screenshot.ps1,
                              sync-to-windows.sh, sign-test-feed.mjs, update-e2e.sh/.ps1
src/Postern.Core/             no UI; unit-tested
  Models/                     records matching packages/protocol (System.Text.Json, source-generated)
  Api/                        engine API client (PosternApiClient), Hub client (info, app-token)
  Auth/                       PKCE, /app-login URL and postern://auth redirect, edge headers, Hub address/ID
  Engine/                     engine sidecar: protocol, process, supervisor (ready line, restart, stop)
  Live/                       WebSocket live updates with reconnect and ping
  State/                      mailboxes, folders, spaces, tags kept current from /changes; list rules (ListModel)
  Rendering/                  message body HTML: CSP, URL rewriting, request allow list, quote fold
  Commands/                   mail commands, snooze presets, keyboard shortcut matching
  Compose/                    draft HTML (port of draftHtml.ts), addresses and mailto:, send rules, paste cleanup
  Search/                     search model (operators, suggestions, highlighting)
  Display/                    avatars (initials, colour from the address)
  Settings/                   settings sections, rule model, shortcut model, QR codes, texts
  Desktop/                    rules for the Windows integration (testable without Windows)
  Updates/                    update feed, manifest, semver, signature check, download
src/Postern.App/              WinUI 3 app (unpackaged, self-contained)
  Services/                   paths and logs, account store (DPAPI), session (engine + API + live)
  Services/Desktop/           tray, toasts, taskbar overlay and jump list, registry, desktop.json
  Services/Updates/           the updater and the installation (version, installer start)
  Views/                      onboarding, mail window (MailPage.*), compose, conversation window, Settings/
tests/Postern.Core.Tests/     xunit v3
tests/Postern.UiTests/        FlaUI UI tests (run through dev-hub.ps1 -UiTest)
  Fixtures/                   JSON captured from a real engine and dev Hub (devmail data)
```

## What works

See [PARITY.md](PARITY.md): `[x]` is verified in the running app, by a UI test or a
reviewed screenshot. `[~]` is built but not yet run. `[-]` is impossible with the engine API,
with the reason given. `[ ]` is missing.

## Next

1. The remaining `[ ]` items in PARITY.md, mainly:
   - the protocol commands the web UI doesn't use either (message.flag, folder.markAllRead)
   - settings without a web control (language, cache days, app lock)
2. UI tests for the `[~]` settings flows.
3. Code signing (a certificate, e.g. Azure Trusted Signing) for the installer and the app, and
   MSIX for the Store, which would also bring a taskbar badge and the WinRT jump list.
4. ARM64 test, accessibility pass, high-contrast themes.

## Updating the test fixtures

The fixtures are real engine answers. To capture new ones: build the Hub and devmail for
the host (`scripts/build-hub.sh --skip-web`, `go build ./cmd/devmail` in `hub/`), run
devmail and a Hub with `POSTERN_DEV=1` on loopback, set it up through `/api/v1/setup` and
`/api/v1/mailboxes` as `dev-hub.ps1` does, start `postern-hub engine` with a test device
token, and save the answers of the endpoints the tests read. Replace any token in them
with `test-token-not-real`. Never capture from a real Hub.
