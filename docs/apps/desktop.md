---
description: The Postern desktop apps for Mac, Windows and Linux, where to download them, signing in, updates, where they keep their files, the Linux app's menus and options and its built-in Hub, and building them from source.
sidebar: Desktop apps
---

# Desktop apps

Postern has a desktop app for each system. Each one is a real mail client: it gets your mail
straight from your providers, keeps a copy on the computer and keeps working when your Hub is
down. All three update themselves.

| System | The app | Needs |
|---|---|---|
| [Mac](#mac) | A native app (SwiftUI), signed by the developer and notarized by Apple. | macOS 15 or later, Apple silicon or Intel. |
| [Windows](#windows) | A native app (WinUI 3), installed per user. The installer is not code-signed yet. | Windows 10 version 1809 or later, or Windows 11; x64 or ARM64. |
| [Linux](#linux) | The web app in a desktop window (Electron), with its own mail engine, a tray icon, notifications and a `mailto:` handler. | A `.deb` for Debian and Ubuntu, or an AppImage for any distribution; x86-64 or ARM64. |

Download them from [posternmail.app/download](https://posternmail.app/download/). The same
files are on Postern's download server, `https://updates.posternmail.app`, and attached to each
[release on GitHub](https://github.com/TheOriUHD/postern/releases). The Mac app is also
[on the Mac App Store](https://apps.apple.com/app/id6843372124), which updates it there.

## Mac

### Install

1. Download `Postern-<version>.dmg` from the [download page](https://posternmail.app/download/).
   One disk image works on Apple silicon and Intel.
2. Open it and drag **Postern** to **Applications**.
3. Open Postern. The app is signed and notarized, so macOS opens it like any other app.

Keep Postern in **Applications**: it replaces itself there when it updates.

### Sign in

The first start shows **Welcome to Postern**. Type your Hub's address in **Hub address**, for
example `https://mail.example.com`, and choose **Sign In…**. Your Hub's own sign-in page opens
in a window; sign in as usual. The app then gets your mailbox sign-ins from the Hub and starts
downloading your mail. The sign-in is kept in your login keychain.

The Mac app always keeps mail on the Mac and fetches it directly from your providers; it has no
"through your Hub" mode.

### On the Mac

- Notifications for new mail with **Archive**, **Mark as Read** and **Reply**, a Dock badge with
  the unread count, and an optional menu bar icon.
- `mailto:` links open a new message once Postern is your default mail app.
- An optional keyboard shortcut that starts a new message from any app.
- Approving another device's sign-in, wherever you are in the app.
- Handoff of the open conversation between your Macs.

### Settings › This Mac

| Section | What is there |
|---|---|
| **Hub** | The Hub's address, who you are signed in as, and **Sign Out…**. Signing out removes this Mac from your Hub and deletes the mail stored on it. |
| **Mail engine** | Its status and the changes still waiting for the Hub. |
| **Startup** | **Open at login**, **Show in the menu bar**, the **Dock badge** and the **Quick compose shortcut**. |
| **Updates** | The version, **Check for updates automatically**, the channel (**Stable** or **Beta**) and **Check for Updates…**. |

### Updates on the Mac

Postern checks at start and every 30 minutes, and whenever you choose **Postern › Check for
Updates…**. It downloads a new version in the background, checks its signature, and installs it
when you quit Postern or choose **Restart to Update** (in the sidebar and the app menu). A copy
that can't replace itself, for example one started from the disk image, saves the new disk
image to your Downloads folder instead. See [Updates](../updates.md).

### Where the Mac app keeps its files

| What | Where |
|---|---|
| The mail kept on this Mac | `~/Library/Application Support/Postern/engine` |
| Preferences | `~/Library/Preferences/app.postern.plist` |
| The sign-in | Your login keychain |

To remove Postern, sign out in **Settings › This Mac**, then drag Postern from Applications to
the Trash.

## Windows

### Install

1. Download `Postern-<version>-Setup-x64.exe`, or `-Setup-arm64.exe` for Windows on ARM, from
   the [download page](https://posternmail.app/download/).
2. Run it. It installs Postern for your user account, in `%LOCALAPPDATA%\Programs\Postern`,
   and needs no administrator rights.
3. The installer isn't code-signed yet. If Windows shows **Windows protected your PC**, choose
   **More info**, then **Run anyway**.

### Sign in

Start Postern, enter your Hub's address, and sign in in the window that opens (your Hub's own
sign-in page). The app keeps its sign-in protected by Windows for your user only, fetches your
mail directly from your providers and keeps a copy on the computer. **Sign out** in the account
menu signs this computer out at the Hub and deletes the mail kept on it.

### On Windows

- Notifications for new mail, an unread count on the taskbar button (or none: **Settings ›
  Notifications**), a notification-area icon and a jump list with **New message**, **Inbox** and
  the conversations you opened last (left out while App Lock is on).
- **App Lock** (**Settings › Security › On this computer**): Postern hides your mail until you
  unlock it with Windows Hello (face, fingerprint or PIN), after the time you choose in the
  background, whenever Windows locks or sleeps, and at start. **Lock Postern** in the command
  palette locks it at once. It's the same setting as App Lock on your iPhone and Mac for this device.
- **Hide from screenshots and screen sharing** and **Encrypt mail on this computer** (the copy
  of your mail is encrypted with a key only your Windows account can open; useful without
  BitLocker), in the same place.
- **New message from anywhere**: a keyboard shortcut (Win+Alt+N or another you pick) that opens a
  new message whichever app you're in; off until you turn it on in **Settings › Notifications**.
- Attachments such as Word, Excel, PowerPoint and text files open in a preview window with
  Windows' own previewers (the ones File Explorer uses), when Windows has one for the type.
- Postern can be the default mail app: Postern registers for `mailto:` and you pick it under
  Windows **Settings › Default apps**.
- **Open Postern when you sign in to Windows**, in Postern's **Settings › Notifications**.

### Updates on Windows

Postern checks 8 seconds after it starts and every 30 minutes while **Settings › Updates ›
Check for updates automatically** is on, and when you press **Check for updates**. It downloads
the new installer in the background and checks its signature. **Restart to update** (in the
sidebar, in **Settings › Updates** and in the notification-area menu) installs it right away;
otherwise it installs when you quit Postern. The channel is **Stable** or **Beta**. A copy that
wasn't installed with the installer only tells you about a new version and links to the
download. See [Updates](../updates.md).

### Where the Windows app keeps its files

| What | Where |
|---|---|
| The sign-in, the mail kept on this computer, settings | `%LOCALAPPDATA%\Postern` |
| Logs | `%LOCALAPPDATA%\Postern\logs`: `app.log` for the app, `mail.log` for the mail engine |

To remove Postern, use **Settings › Apps › Installed apps › Postern › Uninstall**. The
uninstaller asks whether to delete the data in `%LOCALAPPDATA%\Postern` too.

## Linux

The Linux app shows the same interface as the [web app](web.md) and adds what a desktop app
needs: native notifications, an unread badge, a tray icon, a `mailto:` handler, downloads,
spell checking and an optional quick-compose shortcut that works from any app. It can also run
a Hub on your computer if you have no server.

### Install

Download the file for your computer from the [download page](https://posternmail.app/download/):

| System | File | How |
|---|---|---|
| Debian, Ubuntu | `Postern-<version>-amd64.deb` or `-arm64.deb` | `sudo apt install ./Postern-*.deb` in the folder you saved it to. |
| Any distribution | `Postern-<version>-x86_64.AppImage` or `-arm64.AppImage` | `chmod +x Postern-*.AppImage`, then open it. |

### Connect to your Hub

On the first start the app shows **Connect to your Hub**.

1. Type your Hub's address in **Hub address**, for example `https://mail.example.com` or
   `https://hub.tailnet-1234.ts.net`, and click **Connect**.
2. The app reads `/api/v1/info` from that address to check that a Hub answers.
3. A sign-in window opens with your Hub's own sign-in page. Sign in as usual (password, single
   sign-on, or a passkey where the window offers it), then click **Allow and open the app**.
   If you signed in a while ago, the Hub first asks for your password (or to sign in again)
   before it allows a new device.
4. The window closes by itself. The app gets your mailbox sign-ins from the Hub and starts
   downloading your mail. The first start takes a little while.

> **Check:** **Settings** shows "Your Hub:" with your Hub's address and **Connected** at the top.

> **If it did not work:** the connect screen says what went wrong (see the table below).
> **Details** under the message shows the technical reason.

On the connect screen:

- **Cancel** stops a sign-in that is in progress. **Show Sign-in Window** brings the sign-in
  window back if it got hidden behind another window. A sign-in that isn't finished within 15
  minutes is cancelled.
- **Don't keep mail on this computer** connects "through your Hub" instead: the app shows the
  Hub's web app and stores no mail on the computer. If you switch a Hub to this later, the app
  offers to delete the copy it kept before (**Remove Copy**).
- **Recent** lists the Hubs you used. Click one to connect again. The **×** next to an entry
  removes that Hub from this computer: after asking, it signs the computer out of that Hub and
  deletes the mail kept for it. Anything not yet sent from this computer, such as messages
  written while offline, is lost.
- **How to set up a Hub** opens the setup guide. Development builds also show a
  `http://localhost:8080` shortcut.

#### How the app reads the address

- Without a scheme, the app adds `https://`, or `http://` for `localhost`, LAN addresses and
  single-word host names (a `.ts.net` name always gets `https://`).
- Only the scheme, host and port count. A path is dropped: a Hub always lives at the root of
  its address.
- Plain `http://` to anything other than this computer or a Tailscale address shows **This
  connection isn't encrypted**, because your password and mail would cross the network
  unprotected. **Connect anyway** continues.
- A Hub behind Cloudflare Access works: the sign-in window first shows Cloudflare's own page
  (an email code), then your Hub's. If the Hub has a service token set
  (`POSTERN_ACCESS_CLIENT_ID`, `POSTERN_ACCESS_CLIENT_SECRET`), the app receives it at sign-in
  and sends it with every request. See [Cloudflare](../reach/cloudflare.md).

#### Messages on the connect screen

| Message | Meaning and what to do |
|---|---|
| Couldn't find *host* | The name doesn't resolve. Check the spelling, or connect Tailscale or your VPN. |
| Couldn't reach *host* | The Hub isn't running, the port is wrong, or the computer is on another network. A Hub uses port 8080 unless set up otherwise. |
| *host* didn't answer in time | The Hub is starting, or the network is slow. Try again in a moment. |
| You're offline | The computer has no network. |
| Your Hub's certificate isn't trusted | Self-signed, expired or for another name. The app never skips this check. Use a certificate from Let's Encrypt or Tailscale (see [HTTPS](../reach/https.md)), or add your own certificate authority to the computer's trusted certificates. |
| *host* isn't a Postern Hub | Something answered, but without the Hub's API (wrong port or path). |
| *host* asks for a password first | A web server in front of the Hub uses a browser password prompt (HTTP basic authentication). The app can't sign in to that. Protect the Hub with Tailscale, a VPN or Cloudflare Access instead. |
| *host* answered with an error | The Hub or a proxy in front of it answered with an HTTP error. **Details** shows the status code. |
| The port of *host* is blocked | Like browsers, the app refuses a few ports, such as 25, 110 or 6000. Run the Hub on another port. |
| Your Hub is newer than this app / Your Hub is too old for this app | The API versions differ. Update the older side. See [Version compatibility](../apps.md#version-compatibility). |
| This copy of Postern can't keep mail on this computer | The build has no mail engine (only a build from source without `bundle-hub`). Tick **Don't keep mail on this computer**, or rebuild with `bundle-hub`. |

#### Switch Hubs

**File → Use a Different Hub…** (also in the tray menu) opens the connect screen. Choosing the Hub you are already on takes you back to it.

#### Sign-in pages outside the app

Single sign-on runs inside the sign-in window: it may visit your identity provider over HTTPS
and then come back. Google's sign-in (when you add a Gmail mailbox) and Microsoft's device-code
page open in your browser instead.

### Starting, restarting and being offline

- **Starting.** The main window opens at once with the Postern logo while the app gets ready.
  Your mail then appears in the same window, on the page you were on when you quit, and other
  windows you had open come back too.
- **If it can't start,** the window says why, with **Try again**, **Open Log Folder** and **Use
  a Different Hub…**. Examples: "This computer's disk is full", "The mail kept on this computer
  is damaged", "Another copy of Postern may still be running on this computer", "Postern is
  taking too long to start" (not ready after 30 seconds).
- **If the app's background process stops while it runs,** Postern restarts it. Your windows
  stay as they are, including a message you are writing, and a "Postern is restarting…" strip
  shows until it is back. If it keeps stopping, the window says "Postern keeps stopping" and
  **Try again** starts it once more.
- **Hub unreachable, mail on this computer.** Mail keeps working. The settings header and the
  sidebar say **Hub offline**, with the number of changes waiting. See
  [Working offline](offline.md).
- **Hub unreachable, through your Hub.** The window shows an offline page. It retries by itself
  after 5, 10 and 20 seconds, then every 30 seconds, and at once when the network comes back.
  **Try again** retries now. A proxy answering 502, 503 or 504 counts as unreachable.

### Menus and shortcuts

| Action | Menu | Shortcut |
|---|---|---|
| New message | File → New Message | `Ctrl+N` |
| New window | File → New Window | `Ctrl+Shift+N` |
| Print | File → Print… | `Ctrl+P` |
| Settings | File → Settings | `Ctrl+,` |
| Search mail | Edit → Find → Search Mail | `Ctrl+F` |
| Find on the page | Edit → Find → Find on Page… | `F3` |
| Find next / previous | Edit → Find | `Ctrl+G` / `Ctrl+Shift+G` |
| Command palette | View → Command Palette… | `Ctrl+K` |
| Show or hide the sidebar | View → Show or Hide Sidebar | `Ctrl+.` |
| Zoom in / out / actual size | View | `Ctrl++` or `Ctrl+=` / `Ctrl+-` / `Ctrl+0` |
| Back / forward | Go | `Alt+←` / `Alt+→` |
| Inbox | Go → Inbox | `Ctrl+1` |
| Next / previous conversation | Go | `J` / `K` |
| Reply / Reply All / Forward | Message | `Ctrl+R` / `Ctrl+Shift+R` / `Ctrl+Shift+F` |

- `Ctrl+R` replies, as in other mail apps. It never reloads the app.
- Reply, Reply All and Forward act on the open conversation.
- The web app's own keyboard shortcuts work too and win where they overlap. See
  [Keyboard shortcuts](../using/shortcuts.md).
- The menu bar appears when you press `Alt`.
- No shortcut uses `Ctrl+Alt`: on many keyboards that is how `AltGr` types characters such as
  `@`, `€` or `µ`.
- The zoom level is remembered.
- **Window → Main Window** brings the main window back after you closed it.
- **Help** has **Postern Documentation**, **Setting Up a Hub**, **Report an Issue**, **Open
  Log Folder**, **Check for Updates…** and About.

#### Quick compose from anywhere

A shortcut that opens a new message while you are in another app. It is off until you turn it
on, and you choose the key: open **Desktop App Options**, switch on **Start a new message from
any app** and click **Record Shortcut**. Postern suggests `Alt+Shift+M`. It refuses keys your
typing needs, such as `Ctrl+Alt` with a letter. If another app already uses your choice, the
options window says so.

### Desktop App Options

Settings that belong to this computer rather than to your account. Open **Desktop App
Options…** from the **File** menu, the tray menu, or **Settings → Notifications** in the app.

| Section | Option | What it does |
|---|---|---|
| Quick compose from anywhere | Start a new message from any app, Shortcut | See [above](#quick-compose-from-anywhere). |
| In the background | Show Postern's icon near the clock | The tray icon with the unread count and **New Message**. Some Linux desktops have no place for it. |
| | Keep running when the window is closed | Closing the window leaves Postern in the tray, so new mail is still announced. Needs the tray icon. |
| | Open Postern when you log in | Not offered on Linux: add Postern to your desktop's startup apps yourself. |
| Writing | Check spelling while typing | Choose every language you write in. |
| Email links | Default mail app | Makes Postern open `mailto:` links. See [System integration](#system-integration). |
| Mail on this computer | One row per Hub | The size of the mail kept for each Hub, "in use now" or "not in use", and **Remove…** for a copy that is not in use. |
| About | Version, updates, Logs | **Check for Updates…**, **Check for updates automatically**, **Get beta versions** and **Open Log Folder**. |

### System integration

- **Notifications.** One native notification per new mail whenever Postern is not the window
  you are working in, also when its window is visible behind another app. Clicking one brings
  Postern to the front and opens the conversation. **Settings → Notifications → Notifications
  on this computer** and **Sound** switch them for this computer.
- **Unread badge** on the launcher icon where the Linux desktop supports it.
- **Tray icon** with a dot for unread mail. Its menu: **New Message**, **Show Postern**, **Desktop App Options…**,
  **Use a Different Hub…**, **Quit Postern**.
- **Closing the main window keeps Postern running,** so notifications keep arriving. It stays
  in the tray and says so the first time. Without a tray icon (switched off, or a desktop
  without one), closing the window quits.
- **Default mail app.** Choose **Default Mail App** in the menu (it has a check mark when
  Postern is the default), in Desktop App Options, or in **Settings → Notifications**. Then
  `mailto:` links open a new message in Postern. It takes effect right away. If the system
  refuses, Postern says so and you set it in the system's own settings.
  - A mail link clicked while you are not signed in brings Postern forward and opens the
    message as soon as you are connected.
- **Downloads.** Attachments are saved straight to your Downloads folder, never over an
  existing file (a second `report.pdf` becomes `report (2).pdf`). The launcher icon shows the
  progress where the desktop supports it, and a notification shows the file in its folder when you click it. PDF
  attachments open in a preview inside the app.
- **Several windows.** **File → New Window** opens another window on the same page. Window
  sizes and positions are remembered, and open windows come back at the next start.
- **Links** in mail open in your default browser. Only `http`, `https` and `mailto` links are
  ever handed to the system, and only your Hub's pages load inside the app. Right-click an
  address for **New Message to …** or **Copy Email Address**.
- **Right-click** also offers **Copy Image** and **Save Image As…** on pictures, the usual text
  commands, and **Spelling Languages** in text fields.

### Updates

The `.deb` and the AppImage from the download page update themselves. Postern checks 15 seconds
after it starts and every 30 minutes, downloads a new version in the background and checks its
signature:

- **AppImage:** the new AppImage replaces the old file. It starts with **Restart to Update**, or
  the next time you open Postern.
- **`.deb`:** **Restart to Update** installs the new package. Your system asks for your
  password, then Postern starts again.

**Restart to Update to** *version* appears in the **Help** menu and in a notification when an
update is ready. **Check for updates automatically** and **Get beta versions** are in the About
section of Desktop App Options. Starting the app with `POSTERN_DISABLE_UPDATES=1` also turns
the automatic checks off. See [Updates](../updates.md).

These copies don't update themselves, and the About section of Desktop App Options says why:

| Copy | Says |
|---|---|
| A copy installed some other way, or built from source | This copy wasn't installed from Postern's AppImage or .deb, so it doesn't update itself. |
| Started with `POSTERN_DISABLE_UPDATES=1` | Automatic updates are switched off on this computer. |
| Development copies (`pnpm --filter @postern/desktop dev`) | This is a development copy. |

**Check for Updates…** (**Help** and Desktop App Options) works in every copy: when it can't
update itself, it tells you about a newer version and offers **Open Download Page**.

### No server? Run a Hub on this computer

The `.deb` and the AppImage include a Hub, and so does every build from source made with
`bundle-hub`. They show **No server? Run a Hub on this computer** at the bottom of the connect screen. The app then starts a Hub in
the background and connects to it. On first use you run the Hub's setup in the app window,
like on a server.

- The Hub listens on `127.0.0.1` only, on a free port the app picks (and keeps across starts, so
  you stay signed in). The app opens it as `http://localhost:<port>`, where passkeys work.
  Other devices can't reach it.
- The app shows the Hub's web app, so this Hub keeps a full copy of your mail.
- It runs while the app runs and stops when you quit. Mail syncs, and scheduled sends, snoozes
  and rules run, only while Postern is open. The Hub also stops when the app is killed or
  crashes: the app holds a pipe to it, and the Hub runs with `POSTERN_EXIT_ON_STDIN_CLOSE=1`,
  which makes it stop when that pipe closes.
- If it stops unexpectedly, the app starts it again (after 1, 2, then 3 seconds) and your
  windows stay as they are, with "Your Hub on this computer is restarting…" on top. After three
  stops in a row the window says so, and **Try again** starts it once more.
- Its data and key live in the app's data folder: `hub-data/` and `hub-key/hub.key`. Its log is
  `logs/hub.log`.

This is a good way to try Postern or to use it on one computer. Phones can't connect to it.
When you want other devices, move to a server: [back up](../admin/backups.md) the data and key,
restore them on the server, and connect the app to the server's address.

#### Run Hub commands against the built-in Hub

The app has no menu for Hub commands such as `doctor` or `backup`, but the bundled program is
the normal `postern-hub` and accepts every [command](../reference/cli.md). Point it at the
app's folders with `--data-dir` and `--key-file`. Quit Postern first for `restore` and
`rotate-key`. From the `.deb`:

```sh
APP=/opt/Postern/resources/hub/hub
DATA="$HOME/.config/Postern"
"$APP" doctor --data-dir "$DATA/hub-data" --key-file "$DATA/hub-key/hub.key"
"$APP" backup --data-dir "$DATA/hub-data" --key-file "$DATA/hub-key/hub.key" --out "$HOME/postern-backup"
```

An AppImage keeps the program inside the image: run the AppImage with `--appimage-extract` to
unpack it, then use `squashfs-root/resources/hub/hub`.

`doctor` warns that `POSTERN_PUBLIC_URL` is not set. That is expected for the built-in Hub.

### Data folder and logs

The data folder is `~/.config/Postern`. Copies installed before the rename to Postern keep using their old `MailClient` folder until a
`Postern` folder exists.

| Inside | What |
|---|---|
| `desktop.json` | The Hub address, recent Hubs, window positions and your Desktop App Options. |
| `hub-tokens.json` | This computer's sign-in to each Hub, encrypted with the Linux keyring. Without a keyring the sign-in isn't saved, and you sign in again after each restart; the connect screen says so. |
| `engine/<host>-<hash>/` | The mail kept on this computer, one folder per Hub. Remove a copy in Desktop App Options or with the **×** on the connect screen, not by hand. |
| `hub-data/`, `hub-key/hub.key` | The built-in Hub's data and master key, if you use it. |
| `logs/desktop.log` | The app itself: windows, sign-in, updates. |
| `logs/mail.log` | Getting and sending the mail kept on this computer. |
| `logs/hub.log` | The built-in Hub, if you use it. |

**Help → Open Log Folder** opens `logs`, and so do the **Open Log Folder** buttons on screens
that report a problem and in Desktop App Options. Each log starts a new file once it reaches
10 MB, and one older file is kept. Postern removes sign-in secrets from `desktop.log` and
`mail.log` before a line is written.

### Signing out

Signing out (**Settings → Account → Sign out…**), or being signed out from **Settings → Devices** on another
device, ends this computer's session and deletes the mail kept on it for that Hub. The connect
screen then says "Signed out of …" or, if your Hub ended the session, "You were signed out of
…". If the app can't read its saved sign-in (for example when the keyring is locked or was
reset), it says "Your saved sign-in couldn't be read" and asks you to sign in again.

### Uninstalling

1. For each Hub, remove it with the **×** under **Recent** on the connect screen. This signs
   the computer out of the Hub and deletes the mail kept for it. Skipping this leaves the
   device in **Settings → Devices** on the Hub, where you can sign it out instead.
2. Remove the app: `sudo apt remove postern` for the `.deb`, or delete the AppImage.
3. Uninstalling keeps the data folder. Delete it yourself (see
   [Data folder and logs](#data-folder-and-logs)) to remove everything, including the built-in
   Hub's data and key. Back them up first if you still need that Hub.

### Developer tools

Development copies have **View → Toggle Developer Tools** and a reload item. In a packaged
build, start the app with `POSTERN_DEVTOOLS=1` to get the same items, for example:

```sh
POSTERN_DEVTOOLS=1 /opt/Postern/postern
```

## Build the desktop app

You don't need to build anything to use Postern: the downloads above are the released apps. To
build one yourself:

- **Linux app:** see [Build from source and development](../development.md#desktop-app). A
  copy you build doesn't update itself.
- **Mac app:** Xcode 16, XcodeGen, Go and gomobile. The steps are in
  [apps/mac/README.md](../../apps/mac/README.md).
- **Windows app:** the .NET 10 SDK on Windows, and Go for the mail engine. The steps are in
  [apps/windows/README.md](../../apps/windows/README.md).
