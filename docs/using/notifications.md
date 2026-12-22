---
description: How Postern decides when to notify you, the account, per-mailbox and per-device notification settings, quiet hours, previews on phones, Web Push in browsers, desktop and mobile notifications.
sidebar: Notifications
---

# Notifications

Your Hub decides when new mail is worth a notification and delivers it to all your devices, so
every device follows the same rules. This page explains those rules, every notification setting,
and how notifications reach a browser, the desktop app and a phone.

## How the Hub decides

When a new message arrives in one of your inboxes, the Hub notifies you unless one of these is
true:

| Reason | Details |
|---|---|
| It is not new | Mail found while a mailbox downloads its history, mail moved back into a folder, or a copy of a message you were already told about (for example the same mail in two of your mailboxes). |
| It is not in an inbox | Mail in Spam, Trash, other folders, drafts, and mail you sent yourself. |
| It is already read | Read at the provider before the Hub saw it. |
| The sender is blocked | See [Block](inbox.md#pin-mute-and-vip). |
| The conversation is muted, snoozed or held in the Screener | |
| **Notify me about** says otherwise | **Nothing**, **VIPs only** and the sender is not a VIP, or **People only** and it is a newsletter or automated mail. |
| The mailbox's own setting says otherwise | **None**, **VIPs only** or **People only**. |
| Quiet hours | Unless the sender is a VIP. |

A [rule](../rules/steps.md) can override all of this for the mail it matches, with a notify step
that always or never notifies.

Each new message gets its own notification; a second message in a conversation doesn't replace
the first. When a lot of mail arrives at once, the first 9 messages notify one by one and one
more notification sums up the rest ("14 more new messages").

On iPhone and iPad the app icon shows the number of unread conversations in your Inbox, also
when the app is closed: each new-mail notification carries it. Reading mail elsewhere updates the number too.
While the Hub keeps only recent mail (you haven't used the web app for a while), the number is
updated when you open the app.

Besides new mail, the Hub notifies you when a snoozed conversation comes back, when a follow-up
reminder is due, and when a message could not be sent. These go to every device with
notifications on; **Notify me about**, the mailbox setting and quiet hours do not apply to them.

## Account settings (all devices)

Open **Settings → Notifications**. The section **What to notify** syncs to all your devices:

| Setting | Choices | Default |
|---|---|---|
| **Notify me about** | **All new mail**, **People only** (no newsletters or automated mail), **VIPs only**, **Nothing** | **All new mail** |
| **Quiet hours** | On or off, with a start and end time | Off, 22:00 to 07:00 |
| **Show sender and subject on phones** | On or off | On |

**Quiet hours** pause new-mail notifications between the two times, every day. The window can
run past midnight (22:00 to 07:00). Mail from VIPs still notifies. The times are in your own
time zone: every Postern app tells the Hub which time zone it is in when it starts, so the
hours follow you when you travel. Until an app has done that, the Hub uses its own time zone.

**Show sender and subject on phones** is about push to phones only: see
[Previews on phones](#previews-on-phones).

## Per mailbox

Each mailbox has its own **Notifications** setting in **Settings → Mailboxes**:

| Choice | Meaning |
|---|---|
| **Use my default** (default) | Follows **Notify me about**. |
| **All new mail** | Every new message of this mailbox, whatever the default says. |
| **People only** | No newsletters or automated mail. |
| **VIPs only** | Only VIP senders. |
| **None** | Never for this mailbox. |

Each mailbox can also have its own **Sound** (the default, a chime, bell or ping, or none).

Beyond the Inbox, you can be notified about new mail in a folder (turn it on in the folder's menu)
and about replies in one conversation (**Notify me about replies**).

Quiet hours apply to every mailbox. There is no separate setting per Space; to silence a group
of mailboxes, set each of them. To silence one conversation, mute it.

## Per device

The section **This device** applies only to the device you are using:

| Setting | What it does | Default |
|---|---|---|
| **Notifications in this browser** (web) / **Notifications on this computer** (desktop app) | Whether this device gets notifications at all. | On, once allowed |
| **Sound** | Plays a sound with each notification. | On |

A device with notifications off gets none, whatever the account settings say. Every device you
are signed in to is listed in **Settings → Devices**, with **notifications on** next to those that
get them.

## In the browser (Web Push)

In the web app, click **Turn on** next to **Notifications in this browser**. The browser asks for
permission; allow it.

- If your browser supports Web Push, you see **Notifications are on for this browser, even when
  Postern is closed.** Notifications then arrive even when no Postern tab is open, as long as the
  browser is running.
- If it does not, you see **Notifications are on while Postern is open.** They show only while a
  Postern tab is open.
- If you blocked notifications for the site, the row says **Blocked for this site. Allow
  notifications in your browser's site settings, then turn them on here.** and the button is
  disabled. Change it in the browser's site settings first.

Browsers allow Web Push only on secure pages: your Hub must be opened over `https://` (or
`http://localhost`). See [Reaching your Hub](../reach.md).

While Postern is the tab you are looking at, new mail shows as a short notice inside the app
instead of a system notification. When the tab is hidden, you get a system notification.

The Hub creates its own Web Push keys on first start; there is nothing to configure. A Web Push
message contains the sender, the subject and the first words, encrypted for your browser: the
browser's push service (Google, Mozilla or Apple) passes it on but cannot read it. **Show sender
and subject on phones** does not apply to browsers.

**Turn off** stops notifications for that browser and removes its push registration.

## In the desktop app

Turn on **Notifications on this computer** in **Settings → Notifications**. The desktop app
shows a system notification for new mail whenever its window is not the one you are working in,
also when it is on screen behind another app. Closing the main window keeps the app running, so
notifications keep arriving. While the Hub is unreachable, the desktop app notices new mail
itself and still notifies you.

The same section has **Default mail app** (open email links on this computer in Postern) and
**Desktop app options…** (menu bar or tray icon, opening at login, quick compose, spelling). See
[Desktop app](../apps/desktop.md).

## On phones

Phones get notifications through Apple's and Google's push services, which only accept pushes
sent with the app developer's keys. Your Hub hands them to a **push relay** that forwards them.
Without a relay configured on your Hub (`POSTERN_RELAY_URL`), phones get no push. Setting up the
relay, and what it can see, is explained in [Push relay](../relay.md).

Turn notifications on in the phone app's **Settings → Notifications**; the phone asks for
permission. The phone app shows the same account settings as the web app (its preview switch is
called **Show previews on phones**). See [iOS](../apps/ios.md) and [Android](../apps/android.md).

### Previews on phones

| **Show sender and subject on phones** | What the push contains |
|---|---|
| On (default) | The sender, the subject and the first words of the message. This text passes through the relay and Apple or Google. |
| Off | Only a generic title: **New mail**, **A snoozed conversation is back**, **Follow-up reminder** or **A message could not be sent**. No sender, subject or text leaves your Hub. The app fetches the details itself when you open it. |

The setting affects only push to phones. Browsers and the desktop app always show sender and
subject, because their notifications do not pass through Apple or Google in readable form. More in
[What the relay sees](../relay/what-it-sees.md).

## Alerts about rules

The same page has a section **Alerts about rules**, which sends warnings about rules (sending
paused, the sending queue needs you) to ntfy, Discord or Gotify. These are not mail notifications;
see [Rule alerts](../rules/alerts.md).

## When notifications do not arrive

| Symptom | What to check |
|---|---|
| No notifications anywhere | **Notify me about** is not **Nothing**; quiet hours; the mailbox's own setting; whether the conversation is muted or held in the Screener. |
| None in one browser | **Notifications in this browser** is on, the site is allowed in the browser's settings, and the Hub is opened over https. |
| Only while the tab is open | The browser has no Web Push, or the page is not secure. |
| None on the phone | `POSTERN_RELAY_URL` is set on the Hub, and the app has permission; see [Push relay](../relay.md). |
| At the wrong time of night | Quiet hours follow the Hub's time zone. |
