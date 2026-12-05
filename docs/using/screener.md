---
description: The Screener holds mail from people writing to you for the first time until you let them in or screen them out. How it decides, what each choice does, and where held mail goes.
sidebar: Screener
---

# Screener

The Screener keeps mail from people who write to you for the first time out of your Inbox until
you decide about them. This page explains how it decides, what **Allow** and **Screen out** do,
and where held mail is.

## Turn it on

The Screener is off by default. Turn it on in **Settings → Reading & sending → Screener**
(**Holds mail from first-time senders until you let them in.**). The setting syncs to all your
devices. While it is on, **Screener** appears in the sidebar between **Follow-ups** and
**Drafts**, with the number of unread conversations waiting.

The Screener only acts on mail that arrives after you turn it on. Mail already in your Inbox
stays there.

## How it decides

The Screener runs on your Hub when new mail arrives, for all your mailboxes. A new message is
held when all of these are true:

- it arrived in an inbox (not Spam, not Trash, not a draft);
- it is new mail, not mail found while a mailbox downloads its history;
- you have never written to the sender;
- the sender is not a VIP;
- you have not decided about the sender yet, and this is the first message from that address
  Postern has seen (or an earlier one is still waiting in the Screener).

Everything else goes to your Inbox as usual. Senders are matched by email address.

A conversation stays held until you decide, or until you write to the sender: answering a held
conversation or writing a new message to that address lets them in by itself.

## What you see

Open **Screener** in the sidebar to see who is waiting. When nobody is, it says **No new senders
waiting** (**People who write to you for the first time wait here until you let them in.**).

Open a held conversation. A banner says **Anna Example is writing to you for the first time. Let
their mail into your Inbox?** with two buttons:

| Button | What happens |
|---|---|
| **Allow** | The sender is let in. All their held conversations move to your Inbox, and their future mail goes there directly. The notice says **anna@example.com can reach your Inbox**. |
| **Screen out** | The sender is blocked. Their mail in your inboxes is moved to Spam at the provider, and their future mail goes to Spam too. The notice says **anna@example.com is screened out** and offers **Undo**. |

Undo after **Screen out** (the notice's button, or `Z`) changes the decision to let the sender in.
It does not clear **Blocked**, and mail already moved to Spam stays there: unblock the sender in
**Settings → Senders** and use **Not spam** on their conversations if you want them back.

## Where held mail goes

Holding is a Postern feature. A held message stays where it is at your provider, in the inbox;
other mail programs still show it there. In Postern, a held conversation:

- is not in **Inbox**, and appears in **Screener** instead;
- is found by search and is listed in **All mail**;
- does not notify you.

Only **Screen out** moves mail at the provider (to Spam).

## Change a decision later

Every decision is listed in **Settings → Senders**. Choose **Screener** at the top to see only
those. Each sender shows **Let in** or **Screened out**, with a button to switch to the other
choice: **Screen out** or **Let in**. A decision cannot be removed, only changed. Screening out
also sets **Blocked**; letting a sender in again does not clear Blocked, so use the **Blocked**
button on the same row if their mail should leave Spam again.

## Turn it off

Turn off **Settings → Reading & sending → Screener** to stop holding new senders. The **Screener**
entry disappears from the sidebar. Decide about the senders still waiting before you turn it off,
so their conversations are back in your Inbox.

## Related

- [Inbox and conversations](inbox.md): VIP and Block.
- [Notifications](notifications.md): held mail never notifies.
