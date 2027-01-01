---
description: Snooze, send later, undo send, templates and follow-up reminders in Postern, where each one runs, and what happens while your devices are off.
sidebar: Snooze, send later, follow-ups
---

# Snooze, send later and follow-ups

This page covers the features that act at a later time: snooze, send later, undo send and
follow-up reminders, plus templates. The short version: timers run on your Hub, so they work
while every device is off. The table at the end says exactly who does what.

## Picking a time

Snooze, send later and follow-ups all open the same time picker. It offers a few presets with
their exact date, and a field where you type a time in words. A preview shows what Postern
understood; press `Enter` to take it. If it cannot read the text it says **Couldn't understand
that time**.

Typed times that work include: `tomorrow 9am`, `friday at 5pm`, `next monday`, `in 3 days`,
`in 2 hours`, `dec 24 3pm`, `24 dec`, `2026-12-24`, `today 18:00`, `9:30am`, `noon`. A day without
a time means 8:00 in the morning. Times are in your device's time zone.

## Snooze

Snoozing takes a conversation out of your Inbox until the time you choose. Then it comes back to
the top of the Inbox as unread and you get a notification. A conversation you snoozed from
another place, such as Archive or a folder, comes back to the Inbox too.

Snooze with **Snooze** in the conversation toolbar, the clock on a row when you hover over it,
the selection bar, or `H`. The presets:

| Preset | Time | Offered |
|---|---|---|
| **Later today** | In about 3 hours, on the hour | Before 18:00, if it is still today |
| **This evening** | 18:00 today | Before 17:00 |
| **Tomorrow** | 8:00 tomorrow | Always |
| **This weekend** | Saturday 9:00 | Monday to Thursday |
| **Next week** | Monday 8:00 (at least two days away) | Always |
| **In a month** | 8:00, same day next month | Always |

Snoozed conversations are listed in **Snoozed**, with the time they come back. In an open
snoozed conversation the header says **Snoozed until …** with **Unsnooze**; **Change snooze**
in the toolbar picks a new time. Search for them with `is:snoozed`.

Snooze is a Postern feature: the messages stay where they are at your provider (still in the
inbox, for other mail programs). Postern keeps the snooze on your Hub, keyed by the message's
`Message-ID`, so every device shows the same state.

**When the time comes,** the Hub removes the snooze, puts the conversation at the top of the
Inbox and sends a notification titled **Snoozed: Sender** to your devices. This happens on the
Hub, so it works with every device off. If the Hub itself was off at that moment, it does all of
this as soon as it starts again.

## Send later

**Send later** is the arrow next to **Send** in the composer. It schedules the message instead of
sending it. The presets:

| Preset | Time | Offered |
|---|---|---|
| **This evening** | 18:00 today | Before 16:00 |
| **Tomorrow morning** | 8:00 tomorrow | Always |
| **Tomorrow afternoon** | 13:00 tomorrow | Always |
| **Monday morning** | 8:00 next Monday | Always |

On iPhone and iPad, tap the clock (**Send Later**) in the composer, choose a preset or **Pick a
time**, and tap **Schedule Send**. To change or drop the time before you close the composer, tap
the **Sends …** chip.

While a message waits for its undo time or its scheduled time, the iPhone can show a countdown on
the Lock Screen and in the Dynamic Island. It disappears once the time has passed.

The notice says **Scheduled for …**. Scheduled messages are listed under **Scheduled** in the
sidebar, which appears while there is one. Each has two buttons:

- **Send now**: sends it right away.
- **Stop and edit**: asks **Stop sending this message?** and puts it back in **Drafts** (**It goes
  back to Drafts, where you can change it and send it again.**).

**While your devices are off:** a scheduled message is sent by your Hub at the chosen time. The
desktop and phone apps hand a scheduled message to the Hub as soon as they can reach it. If the
Hub cannot be reached when you schedule, the app keeps the message (**Will be handed to your Hub
when it's reachable**) and hands it over later; if the send time comes and the Hub is still
unreachable, the app sends it itself, as long as it is running. Each message has one sender at a
time and is never sent twice.

### When a send fails

If the provider refuses the message for a reason that may pass (a connection problem, a rate
limit), the Hub tries again after 1, 5, 15 and 30 minutes, five tries in all. A provider that
names a wait time is respected. A permanent refusal (for example a rejected address) stops
at once.

A message that could not be sent stays under **Scheduled** with **Not sent** and the reason
(**Your mail provider didn't accept it.**). The mail list shows a banner, **1 message couldn't be
sent.** with **Review**, and the Hub sends a notification **Message not sent** with the subject
(on phones with previews off: **A message could not be sent**). Choose
**Send now** to try again or **Stop and edit** to change it.

A message that is still waiting after a failed try says **Not sent yet** with the reason and when it
is tried again. Where a message may already have arrived, **Try again** asks before it sends it a
second time.

If the connection to the provider breaks off, or the Hub stops, while a message is being handed over,
nobody told the Hub whether it went out. The Hub then looks for it in your Sent folder: found, it counts
as sent; clearly not there after ten minutes, it is sent. With mail servers that don't file sent mail
themselves the folder proves nothing, so the message says that it may already have been delivered and
waits for you. It is never sent twice by itself.

## Undo send

Every message waits a short time before it goes out, so you can take it back. While it waits, the
notice says **Sending…** with **Undo**. Undo, or `Z`, brings the message back into the composer:
**Not sent. Your message is open again.** For a scheduled message: **Not scheduled any more. Your
message is open again.** Once it has gone out: **Too late to undo: the message has already gone
out.**

Set the wait in **Settings → Reading & sending → Undo send**:

| Choice | Wait |
|---|---|
| **Off** | None, it goes out at once. |
| **5 seconds** | 5 s |
| **10 seconds** | 10 s (default) |
| **20 seconds** | 20 s |
| **30 seconds** | 30 s |

The waiting happens where the message is sent from, not in the browser tab: from the web app, the
Hub sends it after the wait even if you close the tab. The desktop and phone apps send the
message themselves, directly to your provider, after the wait; they keep working without the Hub.

## Follow-up reminders

A follow-up reminder brings a conversation back if nobody replies by a certain time.

Set one in two places:

- **When sending:** **Remind me** in the composer, next to Send (**Remind me if nobody replies
  by…**). The button then shows the time. The reminder starts when the message is sent.
- **On any conversation:** **More actions → Set a follow-up…** or `Shift+H` (**Remind me if nobody
  has replied by…**). **Change follow-up…** and **Remove the follow-up** change it later.

The presets are **Tomorrow**, **In 3 days**, **In a week** and **In 2 weeks**, each at 8:00.

Conversations with a reminder are listed in **Follow-ups** and show a bell in lists. The
conversation header says **Follow-up …** with the time.

**When a reply arrives** in the conversation after you set the reminder, the reminder is removed
by itself, and nothing happens at the time. Automatic replies don't count: an out-of-office
message, an auto-reply or a delivery report keeps the reminder.

**When the time comes without a reply,** the Hub moves the conversation back to the Inbox (also
at the provider, if it was archived), puts it at the top, and sends a notification **No reply yet:
Subject**. This runs on the Hub and works with every device off.

## Templates

Templates are text you send often. Create them in **Settings → Templates** with **New template**:

| Field | What it is |
|---|---|
| **Name** | How the template is listed. |
| **Shortcut** | Optional. A word (at least two letters, digits, `-` or `_`) you type after `;` to insert the template, for example `thanks` for `;thanks`. |
| **Subject (optional)** | Used as the subject when the message has none yet. |
| **Text** | The template itself, with formatting. Pictures from your computer cannot go in; copy them from a web page. |

Insert a template while writing:

- Type `;` and the shortcut, for example `;thanks`, at the start of a line or after a space, then
  press `Tab` or `Enter`. The shortcut is replaced by the template.
- Or click **Insert template** in the composer toolbar and pick one. The menu shows each
  template's shortcut.

Templates are kept on your Hub and synced to every device. Deleting a template does not change
messages you already wrote with it.

## Where each one runs

| Feature | Runs on | Devices off | Hub off |
|---|---|---|---|
| Snooze wake-up | Hub | Works. | Runs when the Hub starts again. A running desktop or phone app also brings the conversation back and notifies while the Hub is unreachable. |
| Follow-up reminder | Hub | Works. | Same as snooze. |
| Send later | Hub (a device only while the Hub is unreachable) | Works. | A running desktop or phone app sends it at the time. Otherwise it goes out when the Hub is back (late). |
| Undo send wait | Hub for the web app; the device for the desktop and phone apps | Web app: the Hub sends. | Desktop and phone apps send directly. The web app needs the Hub. |
| Templates, drafts | Stored on the Hub, synced | Not affected. | Apps use their synced copy; changes sync later. |

Notifications for snooze wake-ups and follow-up reminders go to every device with notifications
turned on. **Notify me about** and quiet hours apply only to new mail, not to these reminders
(see [Notifications](notifications.md)). For more on how the apps work without the Hub, see
[Offline and direct mode](../apps/offline.md).
