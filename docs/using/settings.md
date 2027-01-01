---
description: A tour of every Settings screen of the Postern web app, with each setting, what it does, its default, and whether it syncs to all devices or applies to one device.
sidebar: Settings reference
---

# Settings reference

This page goes through every screen under **Settings** in the web app, in the order of the
settings menu, and lists each setting with what it does and its default. The desktop and phone
apps show the same settings (the phone app shows fewer).

Open Settings with the gear at the bottom of the sidebar, `G` then `,`, or **Settings: …** in the
command palette.

## What syncs and what does not

| Kind | Where it is kept | Example |
|---|---|---|
| **Synced** | Your account on the Hub. A change appears on all your devices. | Theme, undo send, Screener, notification rules, shortcuts, mailboxes, identities, signatures, Spaces, tags, templates, rules. |
| **This device** | Your account on the Hub, separately for each device. | **Notifications in this browser**, **Sound**. |
| **This browser or app only** | Stored locally, not on the Hub. | The Space you have chosen, recent searches, which mailboxes are expanded in the sidebar. |

Most switches and choices save as soon as you change them. Text fields save when you leave them
or press `Enter` and say **Saved**. If saving fails, the setting goes back and you see **That
setting wasn't saved.** with the reason.

## You

### Account

**Your account: one sign-in for all your mailboxes, on every device.**

| Section | Settings |
|---|---|
| **Profile** | **Name**; **Sign-in email** (to change it, enter your **Current password**: **Needed to change the sign-in email.**). **Save**. |
| **Password** | **Current password**, **New password** (**At least 10 characters.**), **Change password**. **Changing it signs out your other devices.** |
| **Your data** | **Export settings → Download**: a file with your mailboxes (without passwords), identities, signatures, rules, templates and settings. |
| **Delete account** | **Delete account…** removes your account, mailbox sign-ins and settings from your Hub and signs out every device. Nothing is deleted at your mail providers. You confirm with your password. |

**Sign out…** signs this browser (or computer) out and removes the mail saved in it.

More about accounts and sign-in: [Users](../admin/users.md) and [Sign-in](../admin/sign-in.md).

### Security

| Section | What it does |
|---|---|
| **Two-step verification** | **Set up** adds a code from an authenticator app when you sign in with a password. You save recovery codes during setup. **Turn off…** removes it. |
| **Passkeys** | Sign in with Face ID, Touch ID, Windows Hello or a security key. **Add a passkey**, **Remove**. Passkeys only work when your Hub is opened over `https://`; in the desktop app they are managed in the web app (**Open web app**). |
| **Recent security activity** | Recent events of your account: sign-ins and failed sign-ins, devices paired or signed out, password, two-step and passkey changes, mailboxes added or removed, exports, and apps fetching mailbox sign-ins. |

### Devices

Every device you are signed in to, with **active now** or **last seen …** and **notifications on**
when it gets notifications. **This device** marks the one you are using.

- **Rename** a device.
- **Sign out…** ends its session now; the mail saved on it is removed the next time it connects.
- **Connect a device** shows a code to sign in a new phone or computer; see
  [Pairing](../apps/pairing.md).

## Mail

### Mailboxes

The mail accounts you connected. **Add mailbox** connects another one; see
[Connect mailboxes](../providers.md). For each mailbox:

| Setting | What it does | Default |
|---|---|---|
| Status line | Provider, state (for example live, downloading with a progress bar, paused, needs sign-in) and when it was last checked. **Technical details** shows the provider's error. | |
| **Color** | The mailbox colour for the spine, dots and the unread bar. | Assigned when added |
| **Sender name** | The name people see on mail you send from this mailbox. | From the mailbox |
| **Notifications** | **Use my default**, **All new mail**, **VIPs only**, **None**. See [Notifications](notifications.md#per-mailbox). | **Use my default** |

Buttons:

| Button | What it does |
|---|---|
| **Reconnect** | Shown when the mailbox needs you to sign in again. |
| **Pause** / **Resume** | Stops or restarts getting new mail for this mailbox. |
| **Download again…** | Fetches all mail of this mailbox again from the provider. Nothing is deleted, but it takes a while and uses data. |
| **Update sign-in** | Signs in again (Google, Microsoft), or takes a new password or API token. |
| **Remove…** | Removes the mailbox from Postern on all your devices. Nothing is deleted at the provider. |

All of this syncs.

### Identities

The addresses you send from, grouped by mailbox. Each has **Name**, **Reply-to** (optional), the
signature for new mail and the one for replies and forwards, and **Make default** or delete for
addresses that are not the default. **Add an address** adds an alias. Details in
[Compose](compose.md#identities-and-the-from-address). Synced.

### Signatures

Your signatures in one list: **New signature**, **Draw**, edit, rename, duplicate and delete, and
which addresses use each. Details in [Compose](compose.md#signatures). Synced.

### Digital signatures

Add an S/MIME certificate once and your mail is signed on every device and the web. See
[Signing your mail](compose.md#signing-your-mail).

### Spaces

Groups of mailboxes with their own Inbox and counts. **New space**, **Edit** (Name, Color,
Mailboxes), delete. See [Spaces](inbox.md#spaces). Synced; the chosen Space is per browser or app.

### Tags

One set of tags for all mailboxes: rename, colour, delete, and **New tag**. See [Tags](tags.md).
Synced.

### Senders

People you marked as **VIP**, **Blocked** or **Always show images**, and your Screener decisions
(**Let in**, **Screened out**). Search with **Search senders**, filter with **All**, **VIP**,
**Blocked**, **Always show images** and **Screener**. Each row has toggle buttons for VIP,
Blocked and Always show images, **Let in** or **Screen out** for a Screener decision, and
**Clear** to switch off VIP, Blocked and Always show images at once. Every change offers **Undo**.
Domains allowed with **Always load from example.com** are listed here too. Synced.

### Split inbox

| Setting | What it does | Default |
|---|---|---|
| **Split inbox** | Shows your Inbox as sections. | Off |
| **Tabs** | The built-in **People**, **Notifications** and **Newsletters** (each can be turned off), and your own tabs with a name and a search query (**Add tab**). | All three built-ins on |

See [Split inbox](inbox.md#split-inbox). Synced.

### Other mail screens

**Subscriptions** (see [Inbox](inbox.md#subscriptions)), **Import and export** (see [Import and
export](import-export.md)) and **Out of office** (see [Out of office](out-of-office.md)).

### Templates

Text you send often, with an optional `;shortcut`. **New template**, **Edit**, delete. See
[Templates](later.md#templates). Synced.

## Rules

These screens belong to rules, which run on your Hub. Each has its own page:

| Screen | What it is | Page |
|---|---|---|
| **Rules** | Your rules, in the order they run, with **New rule**, on/off, order, **Edit** and delete; below them **Limits and storage**. | [Rules](../rules.md), [Limits](../rules/limits.md) |
| **Rule activity** | What rules did or would have done, with Undo. | [Activity](../rules/activity.md) |
| **Captured mail** | Copies that rules kept. | [Captured mail](../rules/captured-mail.md) |
| **Sending queue** | Mail that rules redirect or forward, and what needs your attention. | [Sending queue](../rules/sending-queue.md) |

## App

### Notifications

| Setting | Scope | Default |
|---|---|---|
| **Notify me about**: **All new mail**, **People only**, **VIPs only**, **Nothing** | Synced | **All new mail** |
| **Quiet hours**, with start and end | Synced | Off, 22:00 to 07:00 |
| **Show sender and subject on phones** | Synced | On |
| **Notifications in this browser** / **Notifications on this computer** | This device | On, once allowed |
| **Sound** | This device | On |
| **Default mail app** (desktop app) | This computer | |
| **Desktop app options…** (desktop app) | This computer | |
| **Alerts about rules** | Synced | None set up |

Details in [Notifications](notifications.md) and [Rule alerts](../rules/alerts.md).

### Appearance

**Synced to all your devices.**

| Setting | Choices | Default |
|---|---|---|
| **Theme** | **Light**, **Dark**, **System** | **System** |
| **Accent color** | The colour of selected items and main buttons: eight swatches or your own colour. | Blue (`#3b6cf6`) |
| **Density** | **Comfortable**, **Compact** (more conversations on screen, one line each) | **Comfortable** |
| **Reading pane** | **Right**, **Bottom**, **Off** (the conversation replaces the list) | **Right** |
| **Mail list** | **Rows** (sender, subject and preview below each other), **Columns** (a table, see [Column layout](inbox.md#column-layout)) | **Rows** |
| **Above the message** | What stays in view while you scroll a message: **Scrolls with the message**, **Subject stays**, **Subject and sender stay**. For this device only. On Windows subject and sender always stay. | **Scrolls with the message** |
| **Fold messages you've read** | In a conversation, only the newest and unread messages open in full. | On |
| **Group messages into conversations** | On or off | On |
| **Preview lines** | Lines of message text under the subject | |
| **Sender pictures**, **Group by date** | On or off | On |
| **Time format** | **System**, **12-hour**, **24-hour** | **System** |

### Reading & sending

**Synced to all your devices.**

| Section | Setting | Choices | Default |
|---|---|---|---|
| **Reading** | **Mark as read** | **When opened**, **After 2 seconds**, **Only when I say so** | **When opened** |
| | **Pictures in messages** | **Ask every time**, **Load from people I know**, **Always load**. See [Remote images](inbox.md#remote-images). | **Load from people I know** |
| | **After archiving or deleting** | **Open the next (older) conversation**, **Open the previous (newer) conversation**, **Go back to the list** | Next (older) |
| | **Split inbox** | On or off (**Choose the tabs** opens Split inbox) | Off |
| | **Screener** | On or off. See [Screener](screener.md). | Off |
| | **Read receipts** (when a sender asks) | **Ask me**, **Never send** | **Ask me** |
| | **Suggest following up on mail without a reply** | On or off | On |
| **Privacy and safety** | **Remove tracking from links** | On or off | On |
| | **Report phishing to** | An address, optional | Empty |
| **Swiping** | **Swipe left** | **Archive**, **Move to Trash**, **Mark as read or unread**, **Star**, **Snooze**, **Nothing** | **Archive** |
| | **Swipe right** | The same | **Mark as read or unread** |
| | **Long swipe left**, **Long swipe right** | **Same as a short swipe**, or any action | **Same as a short swipe** |
| **Sending** | **Undo send** | **Off**, **5 seconds**, **10 seconds**, **20 seconds**, **30 seconds** | **10 seconds** |
| | **Default reply** | **Reply**, **Reply all**: what the reply box under a conversation starts | **Reply** |
| | **Send with** | `⌘/Ctrl+Enter`, or `Enter` (then `Shift+Enter` starts a new line) | `⌘/Ctrl+Enter` |
| | **Warn about recipients outside my organisation**, **Confirm before sending** | On or off | Off |
| | **Send and archive**, **Request read receipts for new messages** | On or off | Off |
| **Snooze times** | **Morning**, **Evening**, the weekend's day and time | | |
| **Where your mail is kept** | **Keep a full copy of my mail on my Hub** | On or off | Off |

Swiping works on touch screens and in the phone app; it does nothing with a mouse.

**Keep a full copy of my mail on my Hub.** The desktop and phone apps get mail straight from your
providers. The Hub only keeps a full copy of your mail while you use the web app: for 7 days after
your last visit it keeps everything up to date; after that it only watches your inboxes (enough
for notifications, rules, the Screener, snooze and follow-ups) and keeps the rest as it was, until
`POSTERN_HUB_MAIL_COPY_DAYS` (default 30) after your last visit, when it drops everything outside
the recent inbox. Coming back to the web app starts a catch-up. Turn the setting on to keep a
complete, current copy on the Hub at all times, for example for faster web searches after a break.
See [Configuration](../configuration.md).

### Keyboard shortcuts

**Single-key shortcuts** (default on), and every shortcut with **Change**, **Remove** and
**Reset**. Synced. See [Keyboard shortcuts](shortcuts.md).

### AI assist

Optional **Summarize**, **Translate** and **Draft with AI** with your own API key: pick a
**Provider** (also an OpenAI-compatible or local one) and a **Model**, enter the **API key** and
turn on **Show AI buttons**. Your Hub talks to the AI service, and nothing is sent unless you
press one of those buttons.

**Check new mail for scams** (default **Off**) is the one exception: when you turn it on, new mail
from people you don't know goes to your AI provider for a rating. See [A second opinion from
AI](reading.md#a-second-opinion-from-ai).

## Hub

### Admin

Shown only to Hub admins: the Hub's status, people and invites, sign-in with Google and
Microsoft, and the mailboxes on the Hub. See [Admin panel](../admin/admin-panel.md).
