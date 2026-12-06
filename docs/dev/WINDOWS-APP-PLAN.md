# Plan: a native Windows app

Status: 0.9.0 for the launch (`apps/windows`). The app reads, acts on, searches and writes mail, and has settings, the palette, shortcuts and Windows integration. It ships as a per-user installer (x64 and ARM64, not code-signed yet) and updates itself as `docs/dev/UPDATES.md` describes. MSIX for the Store and code signing are open. Per-feature state is in `apps/windows/PARITY.md`. Written 2026-12-05, updated 2026-12-06.

## Goal

A Windows mail client that feels like it was made for Windows 11 and can stand next to
the new Outlook, Thunderbird and eM Client. Offered in the Microsoft Store and as a signed
download.

## Decision: WinUI 3 (Windows App SDK) with C#, not a web shell

| Option | Result | Verdict |
|---|---|---|
| Keep the Electron app (`apps/desktop`) and polish it | Works today, but it is the web app in a window. No Mica, no real title bar integration, list and text controls are the browser's. 150 MB+ per install. | Stays for Linux, and for Windows until this app ships. |
| WPF | Mature and fast, but looks like Windows 7 unless restyled by hand. Mica and the Windows 11 controls come only from third-party libraries. Microsoft maintains it, it does not develop it. | No. |
| WinForms | Same, and worse for a modern list and reading pane. | No. |
| .NET MAUI | Cross-platform; on Windows it is WinUI 3 underneath with a layer of abstraction that hides much of what makes it feel native. We already have native apps on the other platforms. | No. |
| Avalonia / Uno Platform | Good cross-platform toolkits. Avalonia draws its own controls (looks close, never exact). Uno on Windows is WinUI 3 again, with more moving parts. | No; WinUI 3 directly is simpler. |
| React Native for Windows | Reuses the phone code. Microsoft uses it for parts of Office, but the result is a ported phone app and the toolkit lags WinUI. | No. |
| **WinUI 3 (Windows App SDK) with C# and .NET** | The Windows 11 controls and look (Mica, Fluent icons, NavigationView, InfoBar), own title bar, notifications with buttons, jump lists, `mailto:`, MSIX for the Store, plain installer possible. WebView2 for the message body. | **Yes.** |

The same reason as on the Mac makes this affordable: the Go engine is the mail client. On
Windows it runs as a **sidecar process**: the existing Hub binary in its client mode,
`postern-hub.exe engine` (docs/dev/DIRECT-MODE.md §9), the same way the Electron app uses
it today. It syncs, keeps the local copy, sends and searches, and serves the HTTP and
WebSocket API on `127.0.0.1`. The Windows app is a native front end on that API.

Versions chosen: .NET 10 (LTS), Windows App SDK 2.7 (current stable), Windows 10 1809
(`10.0.17763`) as the floor that Windows App SDK supports, target SDK `10.0.19041`.

## Architecture

```
apps/windows/
  Postern.Windows.sln
  engine/postern-hub.exe        built by scripts/build-engine.sh (gitignored)
  src/Postern.Core/             net10.0 class library, no UI, unit-tested on any OS
    Models/                     records for packages/protocol, System.Text.Json source-generated
    Api/                        typed engine API client, Hub client (info, app-token exchange)
    Auth/                       PKCE, app-login URL and redirect, edge headers, Hub address and ID
    Engine/                     sidecar supervisor: start, ready line, restart with backoff, stop
    Live/                       WebSocket live updates with reconnect
    State/                      navigation state (mailboxes, folders, spaces) applied from /changes
    Rendering/                  message body document: CSP, URL rewriting, resource allow list
  src/Postern.App/              WinUI 3 app (unpackaged for now), net10.0-windows
  tests/Postern.Core.Tests/     xunit v3; JSON fixtures captured from a real engine
```

- **Engine as a child process.** Started with `engine --hub … --data-dir … --listen
  127.0.0.1:<port>`, the device token in the environment, never on the command line. The
  app reads the `ready` line (local URL and a per-run token), restarts it with backoff if it
  exits, treats exit code 3 as "this device was signed out", and stops it by closing its
  stdin (it exits cleanly; killed only after a grace period). The port is remembered so the
  engine's origin stays stable. Same protocol as `apps/desktop/src/engine.ts`.
- **Postern.Core.** A typed client for the engine API whose models follow
  `packages/protocol` field for field. Tests decode JSON captured from a real engine and fail
  if a field appears that the models do not know, so drift shows up.
- **Sign-in.** The Hub's browser sign-in (`/app-login` with PKCE, `client=desktop`) in a
  WebView2 window with its own profile; the `postern://auth` redirect is caught before it
  leaves the WebView. The code is exchanged for a device token. Access gateway headers
  (Cloudflare Access service tokens) are handled as in the desktop app. Tokens are stored
  with DPAPI (current user) in `%LOCALAPPDATA%\Postern`.
- **Message view.** WebView2 with scripts off, a strict Content Security Policy, every
  request filtered (only inline images and the engine's image proxy and attachment URLs),
  links opened in the default browser, context menu trimmed, downloads and permissions
  denied (`docs/dev/mail-rendering-security.md`).
- **Notifications.** While the app runs, from the engine's live events through
  `AppNotificationManager` (toasts with Archive, Mark read, Reply). When it does not run:
  a background start at sign-in (tray icon, see below); Windows has no push path the relay
  could use without WNS and a Store identity, which is an open question.

## Windows integration

| Feature | How | Needs |
|---|---|---|
| Mica backdrop | `MicaBackdrop` on the window | Windows 11 (falls back to solid on 10) |
| Own title bar | `ExtendsContentIntoTitleBar`, search box in the title bar with a passthrough region | nothing |
| Notifications with buttons | `AppNotificationManager` + `AppNotificationBuilder`, activation brings the app forward on the thread | works unpackaged (registers its own COM activator); packaged is simpler |
| `mailto:` / default mail app | MSIX: `windows.protocol` extension in the manifest. Unpackaged: registry under `HKCU\Software\Classes` plus a `RegisteredApplications` entry so it appears in Default apps | per install type |
| Jump list (New message, Inbox) | `Windows.UI.StartScreen.JumpList` | package identity (MSIX), otherwise skip |
| Taskbar badge with unread count | `BadgeNotificationManager` | package identity |
| Tray icon, start at sign-in | `Shell_NotifyIcon` via a small interop helper; MSIX `StartupTask` or a Run key | per install type |
| Single instance | `AppInstance.FindOrRegisterForKey`, redirect activation | nothing |

Package identity unlocks the jump list, badge and a simpler notification setup. That is a
strong reason to ship MSIX for both channels (see Distribution).

## Scope for 1.0, in order of work

1. **The window** (done as a first slice, read-only). Navigation (Inbox and the other
   views, Spaces, mailboxes with their colours and folders), conversation list with the
   mailbox colour on every row, reading pane. Live updates.
2. **Reading.** Mark read on open (with the same "a late answer does not undo it" rule as
   the web app), archive, delete, star, snooze, move, tags, Screener, undo. Keyboard
   shortcuts from the web app plus Windows ones (`Ctrl+N`, `Ctrl+R`, `Ctrl+Shift+R`,
   `Delete`, `Ctrl+Q` mark read, `Ctrl+E` search).
3. **Writing.** Compose in its own window, reply inline, send later, undo send, signatures,
   attachments by drag and drop and picker, From follows the mailbox. Rich text editing:
   decided, a `contenteditable` in WebView2 (see "Composer" below).
4. **Search.** Title bar search with tokens (`from:`, `has:attachment`), scope to the
   current mailbox or all mail.
5. **System integration.** Notifications with actions, default mail app and `mailto:`,
   tray icon and start at sign-in, jump list, badge, single instance, drag attachments out
   to Explorer.
6. **Settings.** Device settings native; Hub-wide settings open the Hub's web settings in a
   window at first.
7. **Polish.** Empty states, first-run, Narrator, keyboard-only use, high contrast, text
   scaling, light and dark, 100k-message mailboxes, high DPI and mixed-DPI monitors, ARM64.

Not in 1.0: offline compose queue beyond what the engine does, calendar.

## Distribution

**For the launch (0.9.0): a per-user Inno Setup installer and the app's own updater.** MSIX
stays the goal for the Store; the direct download doesn't wait for a certificate.

- `apps/windows/installer/Postern.iss`, built by `scripts/package.ps1 -Version <v> -OutDir <dir>`
  (the interface `scripts/release` calls): `Postern-<version>-Setup-x64.exe` and `-arm64.exe`.
  Installs to `%LOCALAPPDATA%\Programs\Postern` without admin rights; Start menu and optional
  desktop shortcut; uninstall entry; uninstall removes the HKCU registrations and asks about the
  data. Why Inno Setup and not MSIX, WiX or Velopack: per-user installs without elevation, one
  small script, silent mode for updates, and no certificate needed (a self-signed MSIX doesn't
  install for normal users; WiX's per-user MSI is awkward; Velopack brings its own update feed and
  signing format, while Postern's feed and signature are shared by every platform).
- The updater (`Services/Updates`) reads the shared feed, checks the Ed25519 signature before the
  download and sha512 after, and runs the installer silently on quit or "Restart to update".
- Not code-signed: SmartScreen warns on first download until a certificate exists (Azure Trusted
  Signing is the cheapest trusted option). Updates don't depend on it: the update signature is
  what the app trusts.

The longer-term options:

- **Microsoft Store**: MSIX, signed by the Store. Publisher name and app name reserved in
  Partner Center (one-time individual developer fee). Store review is light for a mail app.
  Updates through the Store.
- **Direct download**: the same MSIX, signed with our own certificate (Azure Trusted
  Signing is the cheapest trusted option; a self-signed MSIX does not install for normal
  users), installed through App Installer with an `.appinstaller` file for updates.
  Alternative if MSIX is a problem for some users: an unpackaged build with an installer
  (Velopack or Inno Setup), losing jump list and badge.
- **winget**: a manifest pointing at the direct download.
- The engine binary is inside the package. Self-contained .NET and Windows App SDK, so
  nothing else has to be installed; WebView2 ships with Windows 11 and current Windows 10.
- The app is still built **unpackaged** (plain `Postern.exe`, `WindowsAppSDKSelfContained`)
  because that is fastest to build and debug over SSH. Without package identity, it has
  these limits:
  - The taskbar shows an overlay icon with the unread count, not a badge.
  - The jump list is a classic `ICustomDestinationList`, not `Windows.UI.StartScreen.JumpList`.
  - Registration writes only to HKCU, and only these keys:
    - `Software\Classes\Postern.mailto`
    - `Software\Postern\Capabilities`
    - `Software\RegisteredApplications\Postern`
    - `...\CurrentVersion\Run\Postern`, only while "Open at sign-in" is on
  - Debug runs with `POSTERN_APP_DATA`, which includes all tests, write none of these keys.

  Adding a packaging project is still open.

## Order of work

| Step | Content | Proves |
|---|---|---|
| 1 | Engine sidecar on Windows: build script, supervisor, real-engine test | Done. The engine starts, syncs, serves the API and stops cleanly on Windows |
| 2 | Postern.Core: models, client, WebSocket, sign-in, tests against captured JSON | Done. 113 tests on Windows |
| 3 | The window, read-only: navigation, list, reading pane, onboarding | Done; screenshot-reviewed in light and dark |
| 4 | Actions and compose | Done (phase 2). UI tests in MailActionTests and ComposeTests |
| 5 | MSIX packaging, notifications, `mailto:`, tray, jump list | Notifications, `mailto:`, tray, jump list, single instance and open at sign-in are done, unpackaged. MSIX is open |
| 6 | Settings, polish, accessibility, ARM64 | Settings done (most flows built, some not run yet; see PARITY.md). Polish ongoing. Accessibility and ARM64 are open |
| 7 | Store listing, signing, direct download, winget | Direct download done for 0.9.0: per-user installer (x64, ARM64) and self-updater, tested end to end on Windows. Code signing, Store and winget are open |

## Phase 2 notes

- **Theme at startup.** The last theme is kept in `desktop.json` (`"theme"`) and set on
  `Application.RequestedTheme` in the `App` constructor. If it is set later, brushes built
  in code and collapsed parts of the window use the system theme, and a dark app shows
  light pieces. Debug `--theme` forces a theme for one run and does not save it.
- **Command palette.** It matches the web's command list:
  - conversation commands only when there is a target
  - "New message from {address}" per identity
  - every folder, tag, space and mailbox inbox
  - every settings section, "Add a mailbox…" and "Connect a device…"
  - theme, density and reading pane switches, saved to the account
  - "Check for new mail", "Open the Hub in your browser" and "Sign out"
  - a "Search mail for …" entry

  Keycaps are shown in the palette and in the shortcut help.
- **Dev-only hooks** (Debug builds only):
  - `--dev-engine-file` writes the engine's address and token for the tests.
  - `dev-drop.txt` is the drag test hook.
  - `--open` opens a screen at start, such as `settings:tags` or `compose`.
  - `--dev-mailbox-status` and `--dev-rule-attention` show mailbox states and rule queue
    counts that devmail cannot produce. `dev-paging.txt` slows or fails the list's next page.
- **List sections.** "Pinned" and "Everything else" are rows in the list's own collection
  (disabled, not selectable), not ListView grouping, because grouping does not work with
  incremental loading. The collection puts them right after every change.
- **Pointer input in UI tests.** On the build machine's desktop session, moving the cursor
  with SetCursorPos (FlaUI's `Mouse.MoveTo`) does not reach WinUI as pointer input. Hover
  tests move the mouse with absolute `SendInput` moves (`MoveReal` in MailListTests.cs).
- **Reading pane extras.** `dev-reading.txt` breaks or slows opening a conversation, a
  message's text, a thumbnail or the preview, for the error and skeleton tests.
  - Wide mail is scaled with a host script (`ExecuteScriptAsync`), which WebView2 runs even
    though scripts are off in the mail document.
  - The attachment preview is a ContentDialog: pictures as a BitmapImage, PDFs as page
    images from Windows.Data.Pdf, so no second web view.
  - The reply bar writes the reply inside the conversation, with the same ComposeWindow code
    hosted in the reading pane. Toolbar, menus and shortcuts still open a compose window.
  - A draft belongs to the open conversation when it answers one of its messages; its
    `threadId` can be stale, because the Hub can give a conversation a new id.
- **Single instance.** A second start hands over only to a Postern that is still running. If
  the registered one is gone (killed, crashed, or stuck while it exits), the new start opens
  normally instead of handing over to nobody.

## Open questions

- **Engine as a process or a DLL.** Today a sidecar process (simple, same as the Electron
  app, crashes cannot take the UI down). A `c-shared` DLL would save a process and the
  local port. Proposal: stay with the process.
- **GUI testing.** Solved without RDP. `scripts/desktop-run.ps1` runs a script on the
  console user's desktop:
  - It uses a one-off scheduled task with an interactive principal, so it needs no password
    and changes no settings.
  - The script runs under `conhost --headless`, so no console window is visible.
  - FlaUI UI tests (`tests/Postern.UiTests`) start the Debug app against a local dev Hub with
    fake mail (`dev-hub.ps1 -UiTest`) and save screenshots in light and dark.
  - WinUI does not start a drag and drop in an elevated process, so Debug builds have a
    file hook (`dev-drop.txt`) for the drag test.
- **Composer.** Decided: a `contenteditable` in WebView2, not `RichEditBox`. RichEditBox
  round-trips only RTF. Mail, the Hub and the web app all need the same HTML that the web
  composer produces. The Windows editor feeds `Compose/DraftHtml.cs` (a port of
  `draftHtml.ts`), so drafts look the same everywhere. The same editor is used for
  signatures and templates.
- **Notifications when the app is closed.** Background process from the tray, or WNS
  through the relay (needs a Store identity per install). Done: tray first. "Keep Postern
  running" hides the window on close, and "Open at sign-in" starts it with `--background`.
- **Minimum Windows version.** Proposal: Windows 10 1809 as Windows App SDK allows, with
  Mica only on Windows 11.
- **Store account**: who owns the Partner Center account and the publisher name.
- **Publisher name**: the installer and the binaries say "Postern" (company, publisher). A code
  signing certificate will carry the owner's legal name; the metadata can follow it then.
- **ARM64**: the installer builds; it has not run on ARM64 hardware yet.
