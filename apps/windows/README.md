# Postern for Windows

A native Windows front end (WinUI 3, C#, .NET 10) on the Postern mail engine. The engine is
the Hub binary in client mode (`postern-hub.exe engine`), run as a child process; the app
talks to it over its local HTTP and WebSocket API. Plan and reasoning:
[docs/dev/WINDOWS-APP-PLAN.md](../../docs/dev/WINDOWS-APP-PLAN.md).

Status: first slice, **read-only**. It builds and its data layer is tested on Windows
against a real engine. The window itself has not yet been looked at on a real desktop
(see "Not checked yet").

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
in an SSH session. Debug builds accept `--dev-hub URL --dev-token-file FILE` (skip
onboarding with a test device token) and `--smoke-seconds N` (open the first
conversation, log what is on screen, exit). Release builds ignore them.

## Structure

```
engine/                       postern-hub.exe, devmail.exe (built, gitignored)
scripts/                      build-engine.sh/.ps1, build.ps1, dev-hub.ps1, sync-to-windows.sh
src/Postern.Core/             no UI; unit-tested
  Models/                     records matching packages/protocol (System.Text.Json, source-generated)
  Api/                        engine API client (PosternApiClient), Hub client (info, app-token)
  Auth/                       PKCE, /app-login URL and postern://auth redirect, edge headers, Hub address/ID
  Engine/                     engine sidecar: protocol, process, supervisor (ready line, restart, stop)
  Live/                       WebSocket live updates with reconnect and ping
  State/                      mailboxes, folders, spaces, tags kept current from /changes
  Rendering/                  message body HTML: CSP, URL rewriting, request allow list
src/Postern.App/              WinUI 3 app (unpackaged, self-contained)
  Services/                   paths and logs, account store (DPAPI), session (engine + API + live)
  Views/                      onboarding, sign-in window, status page, mail window
tests/Postern.Core.Tests/     xunit v3
  Fixtures/                   JSON captured from a real engine and dev Hub (devmail data)
```

## What works

Verified on Windows (build machine, over SSH):

- The engine sidecar starts, syncs the fake mail, serves the API and WebSocket, and stops
  cleanly when its stdin closes (`EngineEndToEndTests`).
- The API client, models and live updates decode the engine's real JSON; a test fails if
  the engine sends a field the models do not know.
- Supervisor: restart with backoff, signed-out exit, data dir in use, busy port, timeouts.
- Sign-in pieces: PKCE, redirect parsing, edge header rules, Hub IDs identical to the
  desktop app's.
- Message body document: CSP, `/api/` URLs made absolute, request allow list, size limit.
- The app compiles with no warnings.

Written, compiled, not yet seen running (needs a desktop):

- Onboarding: Hub address, check, "not set up yet" with a link, sign-in in a WebView2
  window, errors in plain words, cancel.
- Mail window: Mica, own title bar with search, navigation (Inbox, Starred, Snoozed, Sent,
  Archive, Spam, Trash; Spaces; mailboxes with colour dot, unread count and folders),
  conversation list with the mailbox colour bar on every row and incremental loading,
  reading pane with all messages of a conversation, "Show images", attachment saving,
  live updates, refresh (F5), search (Ctrl+F), engine restart and offline banners, sign out.
- Read-only: opening a conversation does not mark it read; there are no action buttons.

## Not checked yet

Everything visual: the window, Mica, title bar and search box hit area, layout of the
three columns, colours (accent `#2f5fe8`), light and dark, the sign-in window, the body
WebView2 actually rendering mail, saving an attachment, high DPI. First thing to do on a
real desktop: `.\apps\windows\scripts\dev-hub.ps1 -Smoke 40`, then `-Wait` and click
through it.

## Next

1. Run it on a desktop and fix what shows up; design review of the window.
2. Actions: mark read on open, archive, delete, star, snooze, move, undo; keyboard shortcuts.
3. Compose and reply.
4. MSIX packaging, notifications with actions, `mailto:`, tray, jump list, single instance.
5. Settings, accessibility, ARM64 test, Store and signed download.

## Updating the test fixtures

The fixtures are real engine answers. To capture new ones: build the Hub and devmail for
the host (`scripts/build-hub.sh --skip-web`, `go build ./cmd/devmail` in `hub/`), run
devmail and a Hub with `POSTERN_DEV=1` on loopback, set it up through `/api/v1/setup` and
`/api/v1/mailboxes` as `dev-hub.ps1` does, start `postern-hub engine` with a test device
token, and save the answers of the endpoints the tests read. Replace any token in them
with `test-token-not-real`. Never capture from a real Hub.
