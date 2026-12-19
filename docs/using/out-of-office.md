---
description: Turn on an out-of-office reply per mailbox in Postern, with an optional start and end. It runs at Gmail, Outlook, Fastmail or your provider's Sieve, and on your Hub for mailboxes that have no responder of their own.
sidebar: Out of office
---

# Out of office

An out-of-office reply answers people who write to you while you are away. In Postern you set it
per mailbox, and it runs at your mail provider whenever the provider has a responder of its own.
So it keeps working when your Hub is off, and people get the same reply they would get from the
provider's own web mail. For mailboxes without such a responder (most plain IMAP accounts), your
Hub answers instead.

## Turning it on

Open **Settings → Out of office** for a list of your mailboxes, or the out-of-office section in a
mailbox's own settings. For each mailbox:

| Field | What it does |
|---|---|
| **Out of office** | On or off. |
| **Start**, **End** | Optional. Without a start it begins now; without an end it runs until you turn it off. Outside the range nothing is sent. |
| **Subject** | The subject of the reply. Empty means "Re: " and the subject of the message being answered. Outlook has no subject for automatic replies and ignores it. |
| **Message** | Plain text. Required while out of office is on. |
| **Message for people outside your organisation** | Outlook only. Empty means the same message for everyone. |
| **Only my contacts** (Gmail), **Only my organisation** (Outlook) | Answer only people in your Gmail contacts, or only people inside your organisation. |

While it is on, the mail list shows a slim banner such as "Out of office is on for
me@example.com until 9 Jan" with a **Turn off** button.

Every app shows the same settings: the web app, Mac, iPhone and iPad, and Windows.

## Where it runs

The line under the settings says where the reply comes from.

| Mailbox | Shown as | How it works |
|---|---|---|
| Gmail and Google Workspace | **Runs at Gmail** | Gmail's vacation responder, the same one as in Gmail's settings. |
| Outlook, Microsoft 365, Hotmail | **Runs at Outlook** | Outlook's automatic replies. With a start or end they are "scheduled". |
| Fastmail and other JMAP providers | **Runs at your mail provider** | The provider's vacation response. |
| IMAP with ManageSieve (Dovecot, mailbox.org, Posteo, many hosts) | **Runs at your mail provider (Sieve)** | A Sieve vacation rule in your active filter script. |
| Any other IMAP mailbox | **Postern's Hub answers for this mailbox** | Your Hub answers new mail in the Inbox. |

The provider's settings are the real ones. When you change the out-of-office in Gmail's or
Outlook's own settings, Postern shows that change the next time you open the page.

### Gmail and Outlook ask for a permission

Changing the responder needs a permission that Postern does not ask for when you add a Gmail or
Outlook mailbox ("manage your basic mail settings" at Google, "read and write your mailbox
settings" at Microsoft). When it is missing, Postern shows **Allow Postern to change mailbox
settings**. That button takes you to Google or Microsoft once to grant it; nothing is changed until
you have. The same permission lets Postern list the mailbox's
[server filters](../rules/server-filters.md).

### Sieve

For IMAP mailboxes Postern looks for ManageSieve on port 4190 of the IMAP server and signs in with
the mailbox's IMAP password. Mailboxes signed in with Google or Microsoft (OAuth) are not tried.
The connection is encrypted with STARTTLS unless the mailbox's IMAP is unencrypted too.

Postern never rewrites your own filters. It adds one block, marked with
`# BEGIN Postern out-of-office` and `# END Postern out-of-office`, to your active script, right
after its `require` lines, and changes only that block later. Without an active script it
creates a script named `postern` and activates it. If your script already has a vacation rule of
its own, Postern says so and leaves it alone: turn that one off at your provider first.

The reply goes out at most once every 4 days to each sender, from the addresses of the mailbox and
its identities. When the server's Sieve understands dates (the `date` and `relational`
extensions) the range is part of the rule; otherwise your Hub switches the rule on and off at the
start and end, within a minute.

## When your Hub answers

For a mailbox without a responder at the provider, your Hub answers new mail that arrives in the
Inbox while out of office is on. It sends the reply from the mailbox, like a reply you write
yourself, marked as an automatic reply (`Auto-Submitted: auto-replied`) and threaded with the
message it answers.

It does not answer:

- the same sender again within 4 days (saving the settings again starts afresh, so a new absence
  answers everyone once more)
- mailing lists, newsletters and other automated mail, delivery reports, or no-reply addresses
- mail from the mailbox itself, or mail another Postern rule sent
- mail in Spam or Trash, or mail filed away before it reached the Inbox
- mail older than two days that only now reaches Postern (for example after a paused mailbox
  resumes)

The replies go through the same queue as rule mail, with its limits, and show up on the
[sending queue](../rules/sending-queue.md) page as **Out of office**. Your Hub has to be running
and signed in to the mailbox for them to go out.

## Things to know

- Out of office is a Hub setting: to read or change it, your app needs to reach the Hub.
- A mailbox whose provider gains a responder later (for example ManageSieve turned on) keeps the
  Hub answering until you save the out-of-office settings again; then it moves to the provider.
- Rules have their own **Reply automatically** step (see [Steps](../rules/steps.md)) for
  answers to particular senders. For being away, use out of office.
