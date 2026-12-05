# Apps

Every app signs in to **your Hub** and gets the same mailboxes, settings, rules, drafts and
per-message state (snooze, pin, mute, follow-up).

- **Desktop and mobile** are real mail clients ("Connected directly"): they run the same mail
  engine as the Hub, fetch your mailbox logins from the Hub once (stored encrypted on the
  device), connect straight to Gmail, Outlook or IMAP and keep their own copy of your mail.
  They are **complete mail clients on their own**: if the Hub is unreachable they keep
  reading, receiving, sending (including undo and scheduled sends), and saving drafts, tags,
  rules, settings and snoozes; those changes sync to the Hub and your other devices when it's
  back ("Hub offline · N changes waiting"). Only signing in a *new* device, the web app, push
  to a sleeping phone and connecting Google need the Hub. The Hub logs every time a device
  fetches or updates logins (**Settings → Security**).
- **The web app** works "through your Hub": your browser can't reach mail servers, so the Hub
  keeps a full copy of your mail while you use it (up to date for 7 days after, deleted after 30).
- Revoke any device under **Settings → Devices**: its session ends and its local mail and
  logins are wiped the next time it connects.

- [Web](#web)
- [Desktop](#desktop)
- [Mobile](#mobile)
- [Per-device settings](#per-device-settings)

## Web

The web app is built into the Hub. Open your Hub's URL in a browser and sign in. It always
matches your Hub's version, so there's nothing to install or update.

- Sign in with a passkey, password + TOTP, or single sign-on (if your Hub has OIDC set up).
- Desktop notifications use Web Push, encrypted end to end to your browser. Allow
  notifications when the browser asks.
- Keyboard-first, with a command palette (`Ctrl/⌘ K`).

Passkeys and Web Push need HTTPS (or `localhost`). See
[self-hosting.md](self-hosting.md#https-and-passkeys).

## Desktop

Postern for **macOS, Windows and Linux** wraps the same web app in a native shell and adds
system integration: notifications, an unread badge, a tray icon, a `mailto:` handler, downloads
and an optional quick-compose shortcut that works from any app.

### Install

Download it from the releases page:

| OS | Formats |
|---|---|
| macOS | `.dmg`, `.zip` |
| Windows | Installer (`.exe`, NSIS) |
| Linux | AppImage, `.deb`, `.rpm` |

### Connect to your Hub

On first launch, the app asks for your Hub's address, e.g. `https://mail.example.com` or
`https://hub.your-tailnet.ts.net`.

1. It checks the address by asking the Hub for `/api/v1/info` and shows the Hub's name.
2. You sign in on your Hub's own sign-in page, in a small window attached to the connect
   screen, then approve the computer. Your password and single sign-on work as usual; if a
   passkey prompt doesn't appear in that window, use one of those instead. The window closes
   by itself once you have approved. **Cancel** on the connect screen stops a sign-in, and
   **Show Sign-in Window** brings the window back if it got lost.
3. Postern gets your mail straight from Gmail, Outlook or your mail server and keeps a copy
   on this computer. **Settings** shows "Connected directly · your Hub: …".
4. The app remembers the Hub. **Recent** on the connect screen lets you switch quickly. The ×
   next to an entry removes that Hub from this computer: after asking, it signs this computer
   out of it and deletes the mail kept here for it.

Tick **Don't keep mail on this computer** to use the app "through your Hub" instead (it then
shows the Hub's web app and stores no mail locally). If you switch a Hub to this later, the
app offers to delete the copy it kept before.

If you type an address without `https://`, the app adds it (or `http://` for `localhost`,
LAN addresses and single-word host names). Paths are ignored: a Hub always lives at the root
of its address.

If something is wrong, the connect screen says what, in plain words. **Details** under the
message shows the technical reason (an error name or a status code).

| Message | Meaning |
|---|---|
| Couldn't find *host* | The name doesn't resolve. Check the spelling, or connect Tailscale/your VPN. |
| Couldn't reach *host* | The Hub is down, the port is wrong, or you're not on the right network. |
| *host* didn't answer in time | The Hub is starting up or the network is slow. |
| Your Hub's certificate isn't trusted | Self-signed, expired or for another name. The app never lets you bypass this. Use a trusted certificate (Tailscale HTTPS, Let's Encrypt via Caddy or `POSTERN_TLS_DOMAIN`) or add your own CA to the system's trust store. |
| *host* isn't a Postern Hub | Something answered, but not a Hub (wrong port or path). |
| Your Hub is newer than this app / too old for this app | The Hub and the app are too far apart. Update the older one. |
| The port of *host* is blocked | Postern, like browsers, refuses a few ports (25, 110, 6000, …). Run the Hub on another port. |
| *host* asks for a password first | A web server in front of the Hub uses a browser password prompt (HTTP basic authentication). Postern can't sign in to that. Protect the Hub with Tailscale, a VPN or Cloudflare Access instead. |

Plain `http://` to anything other than this computer or a Tailscale address shows a warning
(your password and mail would cross the network unencrypted); you can still continue.

Development copies of the app show a `http://localhost:8080` shortcut on the connect screen.

To switch Hubs later: **File → Use a Different Hub…** (on macOS in the **Postern** menu).
Choosing the Hub you are already on simply takes you back to it.

Single sign-on (OIDC) runs inside the app: the window may visit your identity provider (over
HTTPS) during a sign-in that started on your Hub, then comes back. Google's own sign-in pages
(for adding a Gmail mailbox) and Microsoft's device-code page open in your browser.

### Starting, restarting and being offline

- **Starting.** The main window opens at once with the Postern logo while the app gets
  ready, and your mail appears in that same window, on the page you were on when you quit.
  Other windows you had open come back too. Clicking the Dock or tray icon during this time
  shows that window, never the connect screen.
- **If it can't start**, the window says why in plain words, with **Try again**, **Open Log
  Folder** and **Use a Different Hub…**. **Details** shows the technical reason.
- **If Postern has a problem while it runs**, it restarts itself in the background. Your
  windows stay exactly as they are: the open conversation, the place you scrolled to, a message
  you are writing. A small "Postern is restarting…" notice shows until it is back. If it
  stops several times in a row, the window says so and **Try again** starts it once more.
- **Through your Hub:** if the Hub can't be reached when a window loads (or a reverse proxy
  answers 502/503/504), the window shows an offline page. It retries on its own (after 5, 10,
  20, then every 30 seconds, and right away when the network comes back), or click **Try
  again**. **Use a Different Hub…** is there too.

### Menus and shortcuts

`⌘` on macOS, `Ctrl` on Windows and Linux.

| Action | Shortcut |
|---|---|
| New message | `⌘N` |
| New window | `⇧⌘N` |
| Print | `⌘P` |
| Reply / Reply All / Forward | `⌘R` / `⇧⌘R` / `⇧⌘F` |
| Search mail | `⌘F` |
| Find on the page / next / previous | `⌥⌘F` (`F3` on Windows and Linux) / `⌘G` / `⇧⌘G` |
| Command palette | `⌘K` |
| Show or hide the sidebar | `⌘.` |
| Go to Inbox | `⌘1` |
| Back / Forward | `⌘[` / `⌘]` (`Alt+←` / `Alt+→` on Windows and Linux) |
| Next / previous conversation | `⌥⌘↓` / `⌥⌘↑` on macOS; `J` / `K` everywhere |
| Zoom in / out / actual size | `⌘+` or `⌘=` / `⌘−` / `⌘0` |
| Settings | `⌘,` |

- `⌘R` replies, as in other mail apps. It never reloads the app; Reload exists only in
  development copies, on another key.
- Reply, Reply All and Forward are in the **Message** menu and act on the open conversation.
- The web app's own keyboard shortcuts work as well, and win where the two overlap.
- On Windows and Linux the menu bar appears when you press `Alt`.
- No shortcut on Windows or Linux uses `Ctrl+Alt`: that is how `AltGr` types characters such as
  `@`, `€` or `µ` on many keyboards.
- The zoom you choose is remembered.

**Quick compose from anywhere** (a new message while you are in another app) is off until you
turn it on, and the shortcut is yours to choose: open **Desktop App Options**, switch it on and
record a shortcut. Postern suggests `⌃⌥⌘M` on macOS and `Alt+Shift+M` on Windows and Linux,
and refuses shortcuts your computer or your typing needs (for example `⌥⌘M`, which is
"Minimize All" on a Mac, or `Ctrl+Alt` with a letter on Windows). If another app already uses
your choice, the options window says so.

### Desktop App Options

Settings that belong to this computer rather than to your account are in **Desktop App
Options…** (the **Postern** menu on macOS, the **File** menu on Windows and Linux, and the
tray icon's menu):

- quick compose from anywhere and its shortcut;
- the tray / menu bar icon, on or off;
- Windows and Linux: whether closing the window keeps Postern running;
- opening Postern when you log in (installed copies on macOS and Windows; on Windows also
  "in the background", without showing a window);
- spell checking, and on Windows and Linux the languages to check;
- the default mail app;
- the mail kept on this computer, per Hub, with its size and a way to remove a copy that is
  not in use;
- **Check for Updates…** and **Open Log Folder**.

### System integration

- **Notifications:** one native notification per new mail, whenever Postern is not the app
  in front (also when its window is visible behind another app). Clicking one brings
  Postern to the front and opens the conversation.
- **Unread badge:** on the Dock icon (macOS), as a taskbar overlay (Windows), and on the
  launcher icon where the Linux desktop supports it.
- **Tray / menu bar icon** with the unread count (next to the icon in the macOS menu bar, a dot
  on Windows/Linux) and quick actions: **New Message**, **Show Postern**, **Desktop App
  Options…**, **Use a Different Hub…**, **Quit**. You can turn the icon off in Desktop App
  Options.
- **Closing the main window keeps Postern running**, so notifications keep arriving. On
  macOS it stays in the Dock. On Windows and Linux it stays in the tray, and says so the first
  time; turn **Keep running when the window is closed** off in Desktop App Options if closing
  should quit. Without a tray icon (switched off, or a Linux desktop that has none), closing the
  window quits. **Window → Main Window** brings the window back; quit from the menu or the
  tray to stop Postern.
- **Default mail app:** choose **Default Mail App** in the menu (it has a check mark when
  Postern is the default), in Desktop App Options, or in **Settings → General**. `mailto:`
  links then open a new message in Postern.
  - macOS and Linux: it takes effect right away. If the system doesn't accept the change,
    Postern says so and you set it in the system's own settings.
  - Windows: the system wants you to confirm yourself. Postern opens *Settings → Default
    apps*; choose Postern there for email (the link type `MAILTO`).
  - A mail link clicked while you are not signed in brings Postern's window forward and
    opens the message as soon as you are connected.
- **Downloads:** attachments are saved straight to your Downloads folder, without a save
  panel and never over an existing file (a second `report.pdf` becomes `report (2).pdf`). The
  Dock or taskbar icon shows the progress, and a notification shows the file in its folder when
  you click it. PDF attachments preview inside the app.
- **Multiple windows:** **File → New Window** opens another window next to the current one, on
  the same page. The app remembers the size and position of its windows and reopens them at
  the next launch.
- **Links** in mail open in your default browser (only `http`, `https` and `mailto` links are
  ever handed to the system). Only your Hub's pages load inside the app. `mailto:` links inside
  Postern open the composer; right-click an address for **New Message to …** or **Copy
  Email Address**.
- **Right-click** also offers **Copy Image** and **Save Image As…** on pictures, the usual text
  commands, and on a Mac **Look Up**.
- **Spell checking** with suggestions in the right-click menu. A Mac checks the languages set
  in System Settings; on Windows and Linux choose them with **Spelling Languages** (right-click
  in a text field) or in Desktop App Options.

### Updates

Signed releases check for updates automatically and download them in the background. When one
is ready, a notification and the menu item **Restart to Update** install it right away;
otherwise it is installed the next time you quit. To turn the automatic check off, start the
app with the environment variable `POSTERN_DISABLE_UPDATES=1`.

Unsigned and development copies, and Linux packages other than the AppImage, don't update
themselves. **Check for Updates…** (the **Postern** menu on macOS, **Help** on Windows and
Linux, and Desktop App Options) is there in every copy: it tells you whether a newer version
exists and opens the download page.

### No server? Run a Hub on this computer

Builds that include a bundled Hub offer **"No server? Run a Hub on this computer"** on the
connect screen. The app then starts a Hub in the background and connects to it.

- It listens on `127.0.0.1` only, so other devices can't reach it. The app opens it as
  `http://localhost:<port>` (passkeys work there) and keeps the same port across launches, so
  you stay signed in.
- It runs while the app runs and stops when you quit, so mail syncs (and send later, snooze
  and rules run) only while Postern is open.
- If it stops unexpectedly, Postern starts it again and your windows stay as they are. After
  three stops in a row the window says so, and **Try again** starts it once more.
- Its data and key live in the app's data folder (see below).

This is great for trying Postern or for a single computer. When you want your phone too,
move to a real server: back up the data and key, restore them on the server
([self-hosting.md](self-hosting.md#backups-and-restore)), and connect the app to the server.

### Where the desktop app keeps its data

| | macOS | Windows | Linux |
|---|---|---|---|
| App data | `~/Library/Application Support/Postern` | `%APPDATA%\Postern` | `~/.config/Postern` |

Inside it:

- `desktop.json`: the Hub address, recent Hubs, window positions and what you chose in Desktop
  App Options;
- `hub-tokens.json`: this computer's sign-in to each Hub, encrypted with the system's key
  storage (Keychain, Windows data protection, or the Linux keyring);
- the mail kept on this computer, one folder per Hub. Remove a copy in **Desktop App
  Options** or with the × on the connect screen rather than by hand;
- `hub-data/` and `hub-key/hub.key`: the built-in Hub's data and master key, if you use it;
- `logs/`: what the app wrote down while it ran, for when something goes wrong:
  - `desktop.log`: the app itself (windows, sign-in, updates);
  - `mail.log`: getting and sending the mail kept on this computer;
  - `hub.log`: the built-in Hub, if you use it.

**Help → Open Log Folder** opens the `logs` folder; so do the **Open Log Folder** buttons on
the screens that report a problem, and Desktop App Options. Each log starts a new file once
it grows large (one older file is kept). Postern cuts sign-in secrets out of `desktop.log`
and `mail.log` before a line is written.

Signing out (or being revoked from **Settings → Devices** elsewhere) ends the session and
deletes the mail kept on this computer for that Hub. After signing out yourself, the connect
screen says "Signed out of …"; if your Hub ended the session, it says "You were signed out
of …".

## Mobile

Postern for **iOS and Android** is built for one-handed triage: swipe actions, quick
replies, an offline copy of your mail, and an optional biometric lock.

The app runs the mail engine **inside the app** and connects directly to your providers;
**Settings → About** shows "Connected directly". If the engine can't start (for example in
Expo Go during development, or an Android build without the engine library), the app falls
back to "Through your Hub" automatically and says why. While the app is in the background,
iOS pauses it: new-mail notifications come from your Hub (through the push relay), and the
app catches up the moment you open it. _(Verified on the iOS simulator; Android builds of the
engine are configured but not yet tested.)_

### Connect with a QR code

The fastest way, when another device is already signed in:

1. On the signed-in device (web or desktop), open **Settings → Devices** and add a device.
   It shows a QR code and a code like `K7QF-2M9X`, valid for 5 minutes.
2. On the phone, open Postern and scan the code (or scan it with the camera app).
3. The signed-in device asks: *"<phone name> wants to sign in"*. Check the name and approve.
4. The phone is signed in and downloads your setup within seconds.

The QR code contains your Hub's address and the one-time code
(`postern://pair?hub=…&code=…`). Nothing works without the approval on your other device.

### Connect with your Hub address

1. Enter your Hub's address in the app.
2. The app opens your Hub's sign-in page in the **system browser** (an in-app browser sheet on
   iOS, Custom Tabs on Android). Sign in with any method: passkey, password + TOTP, or SSO.
3. Confirm that the app may access your account. The browser hands control back to the app.

The app never sees your password; it receives a session token through a PKCE-protected
handoff.

### Notifications

- If your Hub has a **push relay** configured (`POSTERN_RELAY_URL`), new mail arrives as push
  notifications with sender, subject and the first line (that text passes through the relay
  and Apple/Google). Turn off **Show previews on mobile** and they say only that there's new
  mail; the app fetches details from your Hub. See [relay.md](relay.md).
- **Android without Google services:** the Hub can push straight to a
  [UnifiedPush](https://unifiedpush.org/) endpoint (for example ntfy), but the app does not
  register one yet: that needs a native UnifiedPush module and is planned.
- Without either, the app refreshes in the background as often as the OS allows.
- **Read elsewhere, gone here.** When a conversation is read or archived (in the app or on
  another device), its notification is removed from Notification Center the next time the app
  syncs; once nothing in the Inbox is unread, all mail notifications go.
- **Archive / Mark as Read on the notification.** The app registers a notification category
  `mail` with these two buttons (they run in the background, without opening the app). A
  notification shows them only when its payload names that category: APNs needs
  `"aps": { "category": "mail" }`. The push relay does not send it yet, so the buttons appear
  once it does. On Android, notifications that FCM draws itself (a `notification` message
  while the app is in the background) never carry app-defined buttons; that needs a data-only
  message that the app turns into a notification.

#### Android push: what a build needs (FCM)

Android notifications go through Firebase Cloud Messaging. The repository ships **no**
Firebase configuration, so an Android build made straight from it registers no push token
(turning on notifications fails with an error), and Android is not yet tested end to end.
To build an Android app with push:

1. In the [Firebase console](https://console.firebase.google.com/), create a project (or use
   the one your relay uses — it must be the same project) and add an Android app with the
   package name **`app.postern`** (`android.package` in `apps/mobile/app.json`; use your own if
   you change it).
2. Download **`google-services.json`** for that app and put it at
   `apps/mobile/google-services.json`. It identifies your Firebase project; don't commit it
   to a public fork if you'd rather keep the project ID private.
3. In `apps/mobile/app.json`, add `"googleServicesFile": "./google-services.json"` under
   `expo.android`.
4. Run `npx expo prebuild --platform android --clean`, then build (`npx expo run:android` or
   EAS). `Notifications.getDevicePushTokenAsync()` now returns an FCM token.
5. Give your **push relay** a service-account key of the same Firebase project
   (`FCM_CREDENTIALS_FILE`, see [relay.md](relay.md#2-get-fcm-credentials-android)), and
   point your Hub at the relay (`POSTERN_RELAY_URL`).
6. Check it end to end: sign in on the phone, turn on **Settings → Notifications**, send
   yourself a message, and confirm the notification arrives with the app in the background
   and after it was swiped away.

Until this is done for a release, ship Android without push (or iOS only) and say so.

#### Unencrypted (HTTP) Hubs

The app talks to a Hub over plain HTTP only when it is on this device or the local network
(localhost, 10.x, 172.16–31.x, 192.168.x, 100.64–127.x, `.local` / `.lan` / `.home.arpa` /
`.internal` names, single-word host names). Any other HTTP address asks first ("This Hub
isn't encrypted"), and a pairing link or QR code always shows which Hub it connects to before
anything is sent. On **Android** release builds, cleartext is limited by a network security
config (`apps/mobile/plugins/withLocalCleartextOnly.js`) to localhost, the emulator host and
those LAN **names**: Android can't allow IP ranges, so a Hub reached over HTTP by a LAN
**IP address** is blocked there. Give it HTTPS, or reach it by a `.local` / `.lan` name.
Debug builds allow cleartext everywhere (Metro runs on the developer's machine). On **iOS**,
App Transport Security allows plain HTTP only to IP addresses, single-word names and `.local`
names; other names need HTTPS.

### Lost your phone?

On any other device, open **Settings → Devices** and revoke it. Its session ends immediately,
and the app wipes its local cache the next time it connects.

## Per-device settings

Most settings sync across all your devices. These are per device (they start from synced
defaults):

| Setting | Default |
|---|---|
| Notifications on/off | on |
| Notification sound | on |
| Offline window (days of mail kept on the device) | 90 |
| Biometric app lock (mobile) | off |
