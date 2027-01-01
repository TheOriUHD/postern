---
description: The Postern app for iPhone, iPad and Apple Watch from the App Store, connecting, notifications through the official relay, App Lock, swipe actions, what iOS pauses in the background, and building it yourself with Xcode.
sidebar: iOS app
---

# iOS app

Postern for iPhone and iPad is built for quick triage with one hand: swipe actions, quick
replies, its own copy of your mail and an optional App Lock. This page covers getting the app,
connecting it, notifications and how it behaves in the background.

Like the desktop apps, the iOS app runs the mail engine inside the app ("direct mode", see
[Apps](../apps.md#direct-mode-and-through-your-hub)): it connects straight to your providers
and keeps working when your Hub is down.

## Get the app

Install Postern [from the App Store](https://apps.apple.com/app/id6843372124). It is free and
needs iOS or iPadOS 26 or later. The [Apple Watch app](#apple-watch) comes with it and needs
watchOS 11 or later. The App Store keeps the apps up to date.

For notifications while the app is closed, your Hub needs a push relay. The App Store app works
with the official one: whoever runs your Hub sets
`POSTERN_RELAY_URL=https://relay.posternmail.app` (see [How push works](../relay.md)). Then
continue with [Connect to your Hub](#connect-to-your-hub).

## Build the app

You don't need this to use Postern. Build the app yourself only to work on it, or to run your
own build. A build of your own can't use the official relay (see
[Push notifications for your own build](#push-notifications-for-your-own-build)), and it doesn't
update itself.

### What you need

- A Mac with **Xcode 26** or later.
- **Git**, **Go 1.27** or newer, and **XcodeGen** (`brew install xcodegen`).
- **gomobile**, which builds the mail engine as an iOS framework.
- For your own iPhone or iPad: a paid **Apple Developer Program** membership, because the app
  asks for capabilities such as push notifications. The simulator needs no account.

### Build and run

The app is native SwiftUI, in `apps/ios`. Build the mail engine first; the project doesn't build
without it.

```sh
git clone https://github.com/TheOriUHD/postern.git
cd postern
go install golang.org/x/mobile/cmd/gomobile@latest golang.org/x/mobile/cmd/gobind@latest
export PATH="$(go env GOPATH)/bin:$PATH"
gomobile init
apps/mobile/scripts/build-engine.sh ios
cd apps/ios
xcodegen
open Postern.xcodeproj
```

| Command | What it does |
|---|---|
| `apps/mobile/scripts/build-engine.sh ios` | Builds the mail engine with gomobile into `apps/mobile/modules/mail-engine/ios/Engine.xcframework` (device and simulator). |
| `xcodegen` | Writes `Postern.xcodeproj` from `apps/ios/project.yml`. |

In Xcode, choose the **Postern** scheme and a simulator, then **Run**.

> **Check:** the simulator opens Postern with **Scan QR Code** and **Try the Demo**.

> **If it did not work:** `build-engine.sh` stops with "gomobile not found" when `gomobile` is
> not on your `PATH`: run the `export PATH` line again. Run `xcodegen` again after a change to
> `project.yml`.

### Install it on your iPhone or iPad

1. Connect the device and turn on **Developer Mode** on it (**Settings → Privacy & Security →
   Developer Mode**) if iOS asks for it.
2. In `apps/ios/project.yml`, set `DEVELOPMENT_TEAM` to your team. If the bundle identifier
   `app.postern` isn't available to you, replace it (and the app group `group.app.postern`) with
   your own throughout the file.
3. Run `xcodegen` again, pick your device in Xcode, and **Run**.

### Push notifications for your own build

Apple delivers push notifications only to apps signed by the team whose key sent them. A build
you signed yourself therefore needs a [push relay](../relay.md) that has an APNs key from your
own Apple Developer account and your bundle identifier as its topic (`APNS_TOPIC`). Builds run
from Xcode get development push tokens, so that relay also needs `APNS_SANDBOX=true`. See
[Run your own relay](../relay/run-your-own.md).

Without a working relay the app still works; you only get no notifications while it is closed.

## Connect to your Hub

The first screen, **Welcome to Postern**, offers these ways in.

| Button | What happens |
|---|---|
| **Continue with Postern+** | Signs you in (or up) for a Hub [we run for you](https://posternmail.app/plus/), in the browser. |
| **Use my own Hub** | Opens the **Hub address** field. Type the address, for example `mail.example.com`, and tap **Sign In**. |
| **Scan QR Code** | Scan the code from **Settings → Devices → Connect a device** on a device that is already signed in, or in the web app. Fastest. See [Pairing a device](pairing.md). |
| **Try the Demo** | Sample mailboxes on the phone. Nothing is sent. |

With your own Hub:

1. The app checks the address. If the Hub hasn't been set up yet, it says so and offers to open
   it in your browser.
2. Your Hub's sign-in page opens in a secure browser sheet. Sign in with a passkey, your
   password (and two-step code), or single sign-on.
3. Tap **Allow and open the app**. The sheet closes and the app sets up your mail.

The app never sees your password: it receives a session through a one-time code protected with
PKCE.

A Hub behind Cloudflare Access works: the browser sheet first asks for your email address
(Cloudflare's code), then shows your Hub's page. Scanning the QR code from the web app skips
the email step.

### Unencrypted (HTTP) Hubs

**A typed Hub address** has to use HTTPS. Plain HTTP is accepted only for `localhost` and names
ending in `.localhost`, `.test` or `.local`.

**A QR code or a pairing code** can also name an HTTP Hub on your own network: a private IP
address (10.x, 172.16 to 31.x, 192.168.x, 100.64 to 127.x) or a single-word name. The app shows
the address and "Not encrypted (HTTP)" before it connects. iOS itself refuses plain HTTP to
other names, including `.lan`; those Hubs need HTTPS. See [HTTPS](../reach/https.md).

## Where your mail comes from

**Settings → About** shows under **Your mail** whether mail is loaded **On this device** (direct
mode) or **Through your Hub**, and says when your Hub **Can't be reached**. It also lists your
Hub's name, address and version, and the app's version and connection state, which helps when
you ask someone for help. While the Hub is away, the mail list shows a small **Hub offline**
pill.

## Notifications

Turn them on in **Settings → Notifications → Notifications on this device** and allow them when
iOS asks. The same screen has **Sound**, **Notify me about** (**All new mail**, **VIPs only**,
**People only**, **Off**), **Show sender and subject**, **Quiet hours** and a choice for each
mailbox. If you denied the permission, it says so; **Open iOS notification settings** takes you
there.

- New mail shows as a message from its sender, with the sender's picture, the subject and the
  first words.
- With **Show sender and subject** off, the sender and subject don't travel through the relay
  and Apple, and the notification only says "New mail". See
  [What the relay sees](../relay/what-it-sees.md).
- Press and hold a notification for **Archive**, **Mark as Read** and **Reply**. They work
  without opening the app, after Face ID, Touch ID or your passcode.
- When you read or archive mail elsewhere, its notifications are removed and the number on the
  app icon changes, also with the app closed.
- These choices (except **Sound** and whether this iPhone gets notifications) apply to all your
  devices. See [Notifications](../using/notifications.md).

## App Lock

**Settings → App Lock** asks for Face ID, Touch ID or your passcode when you open
Postern. It is a per-device setting and off by default.

- The lock covers the app before any mail is shown, and covers it in the app switcher. On iPad it
  covers every Postern window, also one opened while it is locked.
- **Lock** chooses when it locks again after you leave: immediately, after 1 (the default), 5 or
  15 minutes, or after an hour.
- After a cancelled prompt, tap **Unlock**. If Face ID or Touch ID doesn't recognise you, iOS
  offers your passcode; a failed unlock says "That didn't work. Try again."
- If you remove the device passcode, App Lock turns itself off: without a passcode it could never
  unlock again.
- A request to connect a new device waits until you unlock the app.

## Folders in Mailboxes

Tap the sliders next to **Accounts**, right above your mailboxes, to arrange their folders: the
star puts a folder into **Favorites**, the eye hides or shows it, and **New Folder** adds one. The
check mark in the same place ends it. The arrow at the end of a folder shows or hides the folders
inside it.

## Swipe actions

Swipe a conversation in a list to act on it. A full swipe does the action. Choose the actions
in **Settings → Swipe actions**, for **Swipe right** and **Swipe left**:

| Choice | Default |
|---|---|
| Archive | Swipe left |
| Trash | |
| Mark as read or unread | Swipe right |
| Star | |
| Snooze | |
| Nothing | |

The choices apply to Postern on all your devices.

## Buttons below a message

On iPhone, and on iPad in a narrow window, Archive, Trash, Move, Snooze and Reply sit below an open
message. Pick their look in **Settings → Appearance → Buttons Below a Message**:

- **Reply on its own** (default): four buttons on one bar, Reply beside it.
- **One bar**: all five on one bar.
- **Separate**: a circle for each.

The choice is kept on the device. In a wide window the buttons are at the top.

## Offline and in the background

In direct mode the app reads, searches, sends and organizes mail without your Hub, and syncs
the changes when it is back. See [Working offline](offline.md).

iOS pauses apps soon after you leave them. While Postern is paused:

- It keeps no connection to your providers or your Hub. When a push for new mail arrives, iOS
  wakes it for a moment to fetch that mail.
- New-mail notifications come from your Hub through the push relay. Your Hub watches your
  inboxes all the time, so these arrive within seconds. The preview (sender, subject, first
  lines) is encrypted for your phone: the relay and Apple see only "New mail", and the phone
  opens it before it shows the notification.
- Scheduled sends, snoozes, follow-ups and rules are run by your Hub, not by the phone.
- Mail written while offline waits in the phone's outbox until you open the app again.

When you open the app, it catches up at once. The app does not use iOS background refresh, so
without a push relay nothing new shows until you open it.

## Around the system

| | |
|---|---|
| Widgets | **Unread**, **Inbox** and **VIPs** on the Home Screen, Lock Screen and in StandBy, and a **New Message** control. |
| Send countdown | While a message waits to go out, on the Lock Screen and in the Dynamic Island. It goes away once the time has passed. |
| Share sheet, Siri, Shortcuts, Spotlight | Share text, links and files into a new message, and find and act on mail from the system. |
| iPad | Messages and drafts can open in windows of their own, with keyboard shortcuts and a command palette. On a wide screen (also an opened iPhone Duo) the actions of a conversation sit in the top bar; on a narrow one, along the bottom. |

## Apple Watch

Postern on Apple Watch shows your Inbox on your wrist. On the watch you can read a
conversation, reply by dictation or a quick reply, and archive, trash, star or snooze. It is
installed with the iPhone app and needs the phone to be signed in to your Hub (not the demo).

To connect it, tap **Connect** on the watch and confirm on the iPhone. You can also go to
**Settings → Apple Watch → Connect Apple Watch** on the phone. The watch gets its own sign-in
to your Hub, listed as "Apple Watch" next to your phone in **Settings → Devices**.

That sign-in is limited:
- It never receives your mailbox passwords.
- When you sign the phone out, the watch is signed out too.
- With Hubs before companion devices (no `companionDevices` capability), the phone pairs the
  watch instead. It then shows as an "iPhone or iPad" device named "Apple Watch", and you sign
  it out on its own.

When the watch can't reach your Hub, it goes through your iPhone.

## Lost your phone

Sign it out from **Settings → Devices** on another device. See
[Lost or stolen device](pairing.md#lost-or-stolen-device).
