---
description: The unified inbox and folders, Spaces, the split inbox, conversations, Smart From, everyday actions, bulk actions, unsubscribing, the Subscriptions view and how remote images load.
sidebar: Inbox and conversations
---

# Inbox and conversations

This page explains what you see in the mail screen of the web app and what each action does at
your mail provider. The desktop and phone apps show the same screens and follow the same rules.

![The unified inbox in the web app, with a message open beside the list](../../apps/site/public/img/inbox-light.webp)

## The unified inbox

**Inbox** shows the inbox of every connected mailbox in one list, newest first. A conversation
from a Gmail account and one from an IMAP server sit side by side. Nothing is copied between
mailboxes: each message stays in the mailbox it arrived in, and actions are carried out in that
mailbox.

The Inbox leaves out conversations that are:

- **snoozed** (they come back at the snooze time, see [Snooze, send later and follow-ups](later.md)),
- **held in the Screener** (see [Screener](screener.md)),
- **muted** (muting also archives them, see [Mute](#pin-mute-and-vip)).

**Pinned** conversations come first, under the heading **Pinned**; the rest follows under
**Everything else**.

Clicking a mailbox's address in the sidebar opens that mailbox's Inbox alone. The arrow next to
it shows or hides its folders, which start closed.

## Above the list

| Control | What it does |
|---|---|
| **All accounts** | With two or more mailboxes: narrows the list on screen to one of them. |
| Filter (**Filter the list**) | Shows only **Unread**, **Flagged**, **To me**, **Attachments** or **VIPs**; several at once if you like. On iPhone and iPad it is the button at the bottom left of the list. What is filtered shows as a tag above the mail; tap or click its **x** to take it off. |
| **Sort by** | Date, sender, subject or size, in either direction. The order syncs to all your devices. |
| **Mark all as read** | Marks every unread conversation of the list, also those not loaded yet. The notice offers **Undo**. |
| **Empty Trash** / **Empty Spam** | In Trash and Spam: deletes everything there for good, after asking. |

A list sorted by date has headings such as **Today** and **Yesterday** (turn them off with
**Settings → Appearance → Group by date**). **Settings → Appearance → Group messages into
conversations** turns conversations off, so every message has a row of its own. An action on an
open message (its buttons, the keyboard, VoiceOver) then acts on that message, not on the whole
conversation.

In **Sent**, a conversation is ordered and dated by your own newest message, not by the replies
that came after it, and opens at that message.

## Column layout

If you prefer one line per conversation in a table, like in a classic mail program, choose
**Settings → Appearance → Mail list → Columns**, or **View → Use Column Layout** on the Mac.

- Click a column's title to sort by it, and again to turn the order round. **From**, **Subject**,
  **Date** and **Size** can be sorted.
- Drag a title to move the column: it lifts, the others make room, and a tinted place shows where it
  will go. Drag its edge to change the width.
- The small circle at the left is the unread column.
- Right-click the titles to choose the columns, on the iPad with the button at their right end: flag,
  attachment, from, subject, tags, date, mailbox and size. **Reset columns** brings back the standard set.

Where the message opens is up to you, with rows as well as with columns: beside the list, below it or
in its place. Choose it under **Message position**: on the Mac in the **View** menu or the list's sort
menu, in the web and Windows apps in the list's sort menu, on the iPad (column layout only) under
**Layout** in the list's menu. It is the same setting as **Settings → Appearance → Reading pane**.

When the list gets narrow, **Mailbox**, then **Size** and **Tags** step aside so the subject stays
readable. Narrower still, the paperclip and the flag stand behind the subject. All come back with more
room. Beside a message the list stays a table: the divider between the two stops before either gets too
small, and a double-click (double-tap) on it brings back the usual division. Where both don't fit, the
message opens in the list's place.

The columns you choose and their order apply to all your devices, the widths only to this one. Phones
show the usual rows.

## What stays above a message

**Settings → Appearance → Above the message** says what stays in view while you scroll: **Scrolls with
the message** (the default), **Subject stays** (the subject and its mailbox labels) or **Subject and
sender stay** (also who wrote it, when, to whom and the tracker line; in a conversation each message's
header stays until the next one pushes it away). The choice is for this device only. On Windows subject
and sender always stay.

## Unified folders

The top of the sidebar lists views that combine all mailboxes:

| Entry | What it shows |
|---|---|
| **Inbox** | The inbox of every mailbox (see above). |
| **Starred** | Starred conversations (flagged at the provider), from any folder except Trash and Spam. |
| **Snoozed** | Conversations you snoozed, with the time they come back. |
| **Follow-ups** | Conversations with a follow-up reminder. |
| **Screener** | Mail from first-time senders waiting for your decision. Only shown while the Screener is on. |
| **Drafts** | Your Postern drafts, with a count. Drafts are kept on your Hub and follow you to every device. |
| **Scheduled** | Messages waiting to be sent later, and messages that could not be sent. Only shown when there is one. |
| **Sent** | Sent mail of every mailbox. |
| **All mail** | Everything except Trash and Spam. |
| **Archive** | Archived conversations (out of the Inbox). |
| **Spam** | Spam or junk of every mailbox. |
| **Trash** | Deleted mail of every mailbox. |

A number next to an entry counts **unread conversations** (bold). Drafts and Scheduled count
items instead. A red number next to Scheduled means messages that were not sent.

Below these come:

- **Favorites**: folders you marked as favourites, each with a dot in its mailbox's colour.
- **Mailboxes**: every mailbox with its folders. A warning sign means it needs attention: an
  icon you can click opens **Settings → Mailboxes** (for example to **Reconnect** a mailbox that
  needs you to sign in again), and a progress ring shows a mailbox that is still downloading.
- **Tags**: your tags, each with its unread count (see [Tags](tags.md)).

The line at the bottom of the sidebar says whether mail is **Up to date**, still downloading
(**Downloading mail, 40% done**), or whether a mailbox **needs you to sign in again**.

## Spaces

A **Space** is a group of mailboxes with its own unified inbox, folders, counts and search, for
example "Work" with two company mailboxes and "Personal" with the rest. A mailbox can be in
several Spaces.

**Create a Space:** open **Settings → Spaces** and click **New space**. Give it a **Name**
(up to 60 characters), pick a **Color**, tick the **Mailboxes** that belong to it and click
**Save**.

**Edit or delete:** in **Settings → Spaces**, click **Edit** next to a Space, or the bin icon to
delete it. Deleting a Space removes only the grouping; its mailboxes and their mail stay.

**Switch:** the Space switcher at the top of the sidebar shows the current Space (or
**All mailboxes**). Open it and pick a Space, **All mailboxes**, or **Edit spaces…**. The command
palette has the same choices (**Switch to Work**, **Show all mailboxes**).

While a Space is chosen, every list, count and search covers only its mailboxes, and the search
box says **Search Work**. If you were looking at a folder of a mailbox that is not in the new
Space, Postern goes to the Space's Inbox. The chosen Space is remembered per browser or app, not
synced: your phone can show "Personal" while your laptop shows "Work".

> [!NOTE]
> Spaces sync across your devices. Which Space is selected does not.

## Split inbox

The split inbox shows your Inbox with section buttons above the list (**Inbox sections**):
**Everything** and one button per section, each with its unread count. A section filters the
list; it does not move mail.

Turn it on in **Settings → Reading & sending → Split inbox**, or in **Settings → Split inbox**,
where you also choose the sections. There are three built-in sections, sorted automatically by
the Hub when mail arrives:

| Section | What goes there |
|---|---|
| **People** | Everything that is not one of the two below. |
| **Notifications** | Automatic mail: `Auto-Submitted` messages, senders such as `notifications@` or `alerts@`, no-reply senders with transactional subjects, verification codes, password resets, shipping notices. |
| **Newsletters** | Mailing lists and bulk mail (list and bulk-sender headers). |

You can turn each built-in section off. You can also add your own: type a **Tab name** and a
query written like a search (for example `from:@client.com`), then click **Add tab**. Every
[search operator](search.md#operators) works. A custom section can be renamed, changed, turned
off or deleted; deleting it only removes the button, its mail stays in your Inbox.

## Mailbox colours and the spine

Every mailbox has a colour, set in **Settings → Mailboxes → Color**. The colour appears:

- as the **spine**, a thin vertical bar at the left edge of each conversation in a list, with one
  segment per mailbox the conversation lives in (a conversation between two of your own
  mailboxes shows two segments). It is strong for unread conversations and faded for read ones;
- as a dot next to folders and in the **From** menu of the composer.

## When a mailbox has a problem

A mailbox that can't get mail shows a warning mark in the sidebar. Click or tap the mark: it says
what is wrong and offers the way to fix it, such as signing in again. Most problems, like a mail
server that can't be reached, go away by themselves; Postern keeps trying. More in
[Troubleshooting](../troubleshooting.md).

## Conversations

Postern groups messages into conversations. A message joins a conversation when the provider
says so (a Gmail thread, an Outlook conversation, a JMAP thread) or when its `Message-ID`,
`In-Reply-To` or `References` headers point to a message already in it. The header rule works
across mailboxes, so a conversation can contain messages from more than one of your mailboxes.
Copies of the same message in several folders are shown once.

A conversation row shows the sender (and how many messages it holds), the subject, the first
words, up to two tags and small icons: crown for a VIP sender, pin, muted, follow-up set,
attachment, star. Snoozed conversations show the time they come back instead of the date.

In the web app, a right click on a conversation (or the menu key, or `Shift+F10`) opens its actions.
On a link, a picture or selected text you get the browser's own menu.

You can color a conversation's whole row: open its context menu (right-click, or press and hold;
in the web app the **More** menu), choose **Color** and pick one of seven colors. **No color** takes it off again. A
[rule](../rules/steps.md#color) can do it for you, for example red for one customer and green for
invoices. The color syncs to all your apps.

![A three-message conversation](../../apps/site/public/img/thread.webp)

Open a conversation to read it. By default only the newest and unread messages open in full;
read ones are folded to one line. Click a folded message to open it. Turn this off with
**Settings → Appearance → Fold messages you've read**. Quoted text is hidden behind
**Show quoted text**.

Each message has its own menu: **Reply**, **Reply all**, **Forward**, **Mark as unread** (or
**Mark as unread from here** for an earlier message), **Copy sender address**, **Mark sender as
VIP**, **View source**, **Print conversation**, **Move this message to Trash** and **Block**
the sender.

The arrows **Newer** and **Older** in the toolbar move through the list; the position is shown as
**3 of 50**. Calendar invitations show a card with **Going**, **Maybe** and **Can't go**; see
[Calendar invitations](invites.md).

When a message is opened depends on **Settings → Reading & sending → Mark as read**: **When
opened** (default), **After 2 seconds**, or **Only when I say so**.

### Also in a conversation

- **React** to a message with an emoji (Gmail and Microsoft mailboxes). Gmail shows it as a
  reaction, other apps as a short email.
- **Clean up conversation** (three messages or more) moves the messages whose text is quoted in
  later ones to Trash, after asking.
- **Report phishing…** moves the mail to Spam. A Microsoft mailbox also reports it to Microsoft;
  for others you can set an address it is forwarded to (**Settings → Reading & sending → Report
  phishing to**).
- **Notify me about replies** notifies you about new replies in this conversation.
- A tick next to the sender (**Verified sender**) marks a company whose mail passed DMARC and
  whose published logo (BIMI) is confirmed by a certificate. A logo without one shows without the
  tick.

## No reply yet

At the top of the Inbox, **No reply yet** lists mail you sent a few days ago that nobody answered.
Set a reminder with **Remind me…** or hide the suggestion with **Dismiss suggestion**. Turn it off
with **Settings → Reading & sending → Suggest following up on mail without a reply**.

## Smart From

When you reply, Postern picks the address to reply from by itself. In this order it takes:

1. the address the original message was sent to (in To, Cc or Bcc, or in delivery headers such
   as `Delivered-To`), matching exactly, then with plus-addressing (`you+shop@example.com`
   matches `you@example.com`), then a catch-all domain of one of your addresses; when you reply
   to your own message, the address you sent it from;
2. the address you last used to write to these recipients, then to their company domain
   once you have written there at least three times (public services such as gmail.com do not count);
3. the default address of the mailbox the message is in;
4. your first address.

For a new message, steps 2 to 4 apply. If you pick an address yourself and you usually write to
that domain from another one, the composer warns **You usually write to example.com from
you@example.com.** with a **Switch** button. More in [Compose](compose.md#identities-and-the-from-address).

## Actions

These actions work on one conversation (the open one, or the one under the keyboard cursor) or
on every selected conversation. Each is sent to the mailbox the messages live in.

| Action | Where | What happens at the provider |
|---|---|---|
| **Archive** | toolbar, row (hover), `E` | Leaves the Inbox. Gmail removes the Inbox label; IMAP moves the messages to the Archive folder (created if the server has none); Microsoft and JMAP move them to the archive folder. |
| **Move to Trash** | toolbar, row, `#` | Moves to the mailbox's Trash. |
| **Delete forever** | toolbar in Trash and Spam | Deletes at the provider after you confirm; only what is in Trash or Spam, so a reply that arrived since stays. **They are removed from your mail provider too. This can't be undone.** |
| **Move to Inbox** | toolbar in Trash and Spam | Moves back to the Inbox. |
| **Report spam** / **Not spam** | **More actions**, `!` | Moves to Spam or back to the Inbox. |
| **Mark as read** / **Mark as unread** | row, **More actions**, `Shift+I`, `Shift+U` | Sets or clears the read flag. |
| **Star** / **Remove star** | toolbar, row, `S` | Sets or clears the flag (Gmail: Starred). |
| **Move to folder** | toolbar, `V` | Opens a folder picker; type to filter. In Gmail the conversation gets the folder's label and leaves the Inbox; its other labels stay. A folder of another mailbox copies the mail there and puts the originals in Trash. |
| **Tag** | toolbar, `L` | Opens the tag picker; see [Tags](tags.md). |
| **Snooze** | toolbar, row, `H` | See [Snooze](later.md#snooze). |

### Dragging mail

On a computer or an iPad you can also drag a conversation, or several selected ones, from the list
into the sidebar: onto **Inbox** or a mailbox (its Inbox), **Archive**, **Trash**, **Spam**,
**Starred**, a folder or a tag. Dragging mail out of **Spam** onto **Inbox** is the same as **Not
spam**. Drag onto the desktop or into another program to save the
newest message as an `.eml` file.

### Mail that landed in Spam by mistake

When you take mail out of **Spam**, with **Not spam**, **Move to Inbox** or by dragging, two things
happen:

- Your mail provider is told. What it learns from that is up to it: Gmail and many others use it for
  their filter, Microsoft learns nothing from it.
- Postern remembers the address. If later mail from exactly that address lands in Spam again, Postern
  moves it to the Inbox. It does so only when your provider confirmed that the mail really comes from
  there and Postern's own [checks](../security/mail-rendering.md#phishing-checks) don't call it a
  possible scam.

**Report spam** or blocking the sender takes this back. The Hub does this while it keeps a full copy of
your mail; otherwise your apps do it while they are open.

After you archive or delete the open conversation, Postern opens the next (older) one. Change
this in **Settings → Reading & sending → After archiving or deleting**: **Open the next (older)
conversation**, **Open the previous (newer) conversation**, or **Go back to the list**.

Most actions show a short notice with **Undo**. You can also press `Z` (or `⌘Z` / `Ctrl+Z`) to
undo the last action, up to 60 seconds after it, and up to 20 steps back. On iPhone and iPad,
**Undo** in the notice undoes that one action; there is no list of earlier steps.

Undo puts every message back where it was, your own replies included. A message you or another
device moved in the meantime stays where it is now.

Messages of a conversation that are already in Trash or Spam stay there when you archive, move or
snooze the rest of it.

If your mail server refuses a change, Postern keeps trying for about an hour, then takes the change
back and tells you. Changes to other messages are not held up. A move to another mailbox that fails
(for example because that mailbox is full) leaves the mail where it was, and you get one notice.

### Pin, mute and VIP

These are Postern features. They are kept on your Hub and synced to your devices, not stored at
the provider, so other mail programs do not see them.

- **Pin to the top of the Inbox** (`P`): the conversation stays above the rest of the Inbox.
- **Mute conversation** (`M`): archives the conversation, and new replies skip your Inbox and do
  not notify you. **Unmute** to stop.
- **Mark sender as VIP**: a crown marks their mail, **Notify me about → VIPs only** still
  notifies you about them, and VIPs pass quiet hours and the Screener.
- **Block**: future mail from that address goes to Spam, and it does not notify you. Unblock in
  **Settings → Senders**.

## Selecting several conversations

| How | Result |
|---|---|
| Click the checkbox at the left of a row (it appears on hover), or press `X` | Selects that conversation. |
| Shift-click a checkbox | Selects the range from the last one you clicked. |
| The select menu above the list (the box with an arrow) | **Select** the first **10**, **25**, **50** or **100**, **Select visible** (the rows on screen) or **Select all**, which loads the rest of the list first. |
| `⌘A` / `Ctrl+A` | Selects every loaded conversation. If the list has more, the web app offers **Select all 61 in Inbox** under the selection bar. |
| **All 50** in the selection bar | Selects every conversation loaded so far. |
| The **X** at the right of the selection bar, or `Esc` | Clears the selection. |

While conversations are selected, the selection bar takes the place of the list's title: the
actions on the left, the count and the **X** on the right.

The selection bar offers **Archive** (or **Move to Inbox** in Trash and Spam), **Move to Trash**
(or **Delete forever**), **Mark as read** / **Mark as unread**, **Snooze**, and under **More
actions**: **Star**, **Move to folder…**, **Tag…** and **Report spam** (or **Not spam**).
Keyboard shortcuts act on the whole selection.

A mark goes with its row: when you switch tabs, filter or search, or mail is moved on another
device, rows that are no longer listed lose their mark, so an action only reaches mail you can see.

## Unsubscribe

When a message carries a `List-Unsubscribe` header, the conversation header shows an
**Unsubscribe** button. It asks first. For mail in your Inbox you choose between **Unsubscribe and
archive**, which also archives the conversation, and **Unsubscribe only**. Mail anywhere else, such
as Trash, stays where it is. Then:

| What the sender offers | What Postern does | What you see |
|---|---|---|
| One-click unsubscribe (RFC 8058) over HTTPS | The Hub sends the unsubscribe request itself. | **Unsubscribed. You shouldn't get more mail from this list.** |
| A web page (HTTPS) | Opens the sender's page, where you finish. Nothing is sent for you. | **The sender's unsubscribe page is open in a new tab. Finish there.** |
| Only an email address | The Hub sends the unsubscribe email itself, from the mailbox the list mail arrived at, with the subject and text the list asks for (subject **unsubscribe** when it names none). | **Unsubscribe email sent to …** with the address |

When a list offers several, Postern uses them in this order: one-click first, then the web
page, then the email. Web pages must use HTTPS. The unsubscribe email is a normal message sent
through your mailbox, so your provider may keep a copy in Sent. The conversation is archived
only once the unsubscribe worked.

The Hub only contacts public internet addresses for one-click requests. If nothing works, for
example the one-click request fails and the email can't be sent, you see **Couldn't
unsubscribe.** with the reason, and nothing claims you were unsubscribed.

## Subscriptions

**Subscriptions** lists every mailing list and newsletter that wrote to you in the last year:
open it from the sidebar (web), from **Mail → Subscriptions** in the menu bar or the sidebar
(Mac), from the mailbox list (iPhone and iPad) or from the navigation (Windows). It is also in
**Settings → Subscriptions** on the web. Each row shows the list's name and address, how many
mails it sent in the last 30 days, when the last one came and which mailboxes it writes to.
The busiest lists come first.

For one list or a selection of several:

- **Unsubscribe** asks the sender to stop, as described above.
- **Unsubscribe and archive** also moves everything from it out of your Inbox.
- **Archive all** moves its conversations out of the Inbox and keeps you subscribed. You can
  undo it.
- **Block** sends its future mail to Spam. You can undo it, or unblock the sender later in
  **Settings → Senders**.

Lists you unsubscribed from show **Unsubscribed**. Postern groups a list by its `List-Id`
header, or by the sender's address when it has none, so a shop with two newsletters shows two
rows. A list that offers no way to unsubscribe can still be archived or blocked.

## Remote images

Pictures loaded from the internet can tell a sender when you opened a message. Postern removes
known tracking pixels from every message and decides per message whether the remaining remote
images load. Choose the rule in **Settings → Reading & sending → Pictures in messages**:

| Choice | Images load by themselves |
|---|---|
| **Ask every time** | Never. |
| **Load from people I know** (default) | From people you wrote to, senders and domains you allowed, your own mailbox domains, and established senders (see below). |
| **Always load** | Always. |

Under **Load from people I know**, an established sender is a company domain whose mail your
provider verified (DMARC, or a DKIM signature of that domain) and that has sent you at least 3
messages over at least 3 days, fewer than half of them in Spam. Images never load by themselves
for mail in Spam, mail marked **Suspicious** or **Possible scam**, or unknown people on
public mail services such as gmail.com. Images in mail you sent always load.

When images are held back, the message shows **Images are hidden so the sender can't see when
you read this.** with these buttons:

- **Load images**: only this message, this time.
- **Always load images from sender@example.com**: from now on for this sender.
- **Always load from example.com**: for every address at that company domain. Not offered for
  public mail services.

Allowed senders and domains are listed in **Settings → Senders** under **Always show images**,
where you can take them back.

**Where images are fetched from.** Images never load straight from the sender's server into your
browser. In the web app they go through your Hub's image proxy: the sender sees your Hub's
address, not your device's. The desktop and phone apps run the same proxy inside the app, so
there the request comes from the device's own internet connection. The proxy only fetches
public addresses, only serves real image files, and limits size and time. More in
[Mail rendering](../security/mail-rendering.md).
