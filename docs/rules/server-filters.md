---
description: The filters a mailbox has at Gmail, Outlook, Fastmail or in Sieve run before Postern's rules. Postern lists them read-only on the Rules page, with a link to change them at the provider.
sidebar: Server filters
---

# Server filters

Your mail provider may have filters of its own: Gmail filters, Outlook inbox rules, or Sieve
scripts at Fastmail and other providers. They run on the provider's servers as mail arrives,
**before** Postern sees it. A server filter that skips the Inbox or files mail into a folder
means a Postern rule for new mail never sees that message in the Inbox.

So the Rules page shows them, per mailbox that has any: "This mailbox also has 3 server filters
(Gmail)". Expand the line for a read-only list with each filter's name, a one-line summary and
whether it is on, and **Manage at Gmail** or **Manage at Outlook** to change them there. Postern
does not change server filters.

| Mailbox | What is listed | Summary |
|---|---|---|
| Gmail, Google Workspace | Gmail filters | What it matches and does, for example "From boss@example.com → label Work, skip Inbox". |
| Outlook, Microsoft 365 | Inbox rules, in their order | Name, conditions and actions, for example "From boss@example.com → move to Work, stop processing more rules". |
| Fastmail and other JMAP providers with Sieve | Sieve scripts | How many rules the script has and the folders it files into. |
| IMAP with ManageSieve | Sieve scripts (the active one first) | As above. |
| Other mailboxes | Nothing | |

Summaries of Sieve scripts are rough: "4 rules; files into Lists, Receipts". Postern's own
[out-of-office](../using/out-of-office.md) block in a script is named as such.

## Permission

Gmail and Outlook show their filters only with an extra permission, the same one out of office
needs. Without it the Rules page shows **Allow Postern to read them**; the button takes you to
Google or Microsoft once to grant it.

## Moving to Postern rules

To bring Gmail filters or a Sieve script over as Postern rules, export them at the provider and
import the file (see [Importing rules](import.md)). Turn the server filter off afterwards, or both
will act on the same mail.
