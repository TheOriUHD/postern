---
description: How search works in Postern, what it covers, every operator with examples, and where the search runs.
sidebar: Search
---

# Search

This page explains what a search covers, every operator you can type, and where the search
runs. Postern uses one query language for search, for custom split-inbox sections and for rule
queries, so everything here applies there too.

![A search limited to one mailbox, with "Search all mail instead"](../../apps/site/public/img/search.webp)

## Start a search

Click the search box at the top of the list, or press `/`. Type, then press `Enter`.

While you type, Postern suggests contacts, folders, tags and operators. Use the arrow keys to
highlight one and `Tab` to complete it; `Enter` searches for exactly what you typed unless you
highlighted a suggestion. With an empty box, the list shows your last eight **Recent searches**
(kept on this device only; **Clear** removes them). The command palette (`⌘K` / `Ctrl+K`) also offers **Search mail
for "…"**.

To end a search, click the **X** (**Clear search**) in the box; in the web app, pressing `Enter`
in an emptied box does the same. Both bring you back to the Inbox.

Results are conversations, newest first. The words you searched for are highlighted in the
subject and preview (only the words themselves, not operators or excluded `-words`). The list
loads 50 at a time; the count says **50+ results** while more can be loaded.

When your search has words in it and finds more than a handful of conversations, the best
matches come first as **Top results** (a match in the subject counts most, then the people,
then the text and attachments), followed by **All results**, newest first.

### Filters

Under the search box, filter buttons add operators for you, so you don't have to remember them:
**From**, **To**, **Date** (past week, month or year, or a range you pick), **Has attachment**
(any, or PDFs, documents, spreadsheets, presentations or pictures), **Unread**, **Folder** and
**Mailbox**. A filter in use shows its value; clear it to take its operator out of the query.

### Search on server

At the end of the results, **Search on server** asks your mail providers themselves (IMAP
SEARCH, Gmail, Microsoft, JMAP) for the same words, sender, recipient, subject and dates. Use it
for mail your copy can't search yet: old messages whose text was never downloaded, or a mailbox
that is still syncing. What it finds appears under **Found on the server** and is kept, so it
opens like any other conversation and its text becomes searchable. A mailbox whose provider
can't search, or didn't answer, is named under the results.

### Saved searches

**Save search** (next to the results) keeps the query under a name in the sidebar's **Saved
searches** section, with its number of unread conversations, on every device. A saved search
is a live folder: it always shows all mail that matches now (like Apple Mail's smart mailboxes
or Outlook's search folders). Right-click one (long-press on iPhone and iPad) to rename it,
change its search, delete it, or show it as a tab of the [split inbox](inbox.md#split-inbox)
instead.

### Attachments

**Attachments** in the sidebar lists every file in your mail, across all mailboxes, newest
first. Filter it by kind (pictures, PDFs, documents, spreadsheets, presentations, archives),
by sender or by file name. Open or save a file, forward it in a new message, or jump to the
message it came with. Pictures in signatures and logos are left out, and so are Trash and Spam.

## What a search covers

| Where you search from | What is searched |
|---|---|
| Inbox, All mail, or a search | All mail (everything except Trash and Spam). |
| Sent, Archive, Trash, Spam, Drafts, Starred, Snoozed | Only that view: Postern puts `in:sent`, `in:archive`, `in:trash`, `in:spam`, `in:drafts`, `is:starred` or `is:snoozed` in front of your words. |
| A folder | Only that folder (`in:` with the folder). |
| A tag | Only that tag (`tag:`). |
| A mailbox's Inbox, or a list narrowed with **All accounts** | Only that mailbox. |
| Any of these inside a Space | Only the Space's mailboxes. |

The search box says what it will search: **Search Sent**, **Search Work** (a Space), or
**Search all mail**. The added operator is visible in the query, so you can remove it. If your
query already names a place (`in:`, `is:`, `tag:`, `mailbox:` or `space:`), nothing is added.

When a search is limited to one place, the results show **Search all mail instead**. It runs the
same words without the place (and without the mailbox filter). Inside a Space it still covers
only that Space; switch to **All mailboxes** in the sidebar to search everything.

Trash and Spam are left out unless the query asks for them with `in:trash` or `in:spam`.

## Words and phrases

| You type | Matches |
|---|---|
| `invoice` | Messages with a word starting with "invoice" (invoice, invoices, invoiced) in the subject, the sender's name or address, the recipients, the text, an attachment name or the text inside an attachment (PDF, Word, Excel, PowerPoint, OpenDocument, text files and attached e-mails). |
| `invoice march` | Messages containing both words, anywhere. |
| `"march invoice"` | The exact phrase. Inside quotes, `\"` is a quote and `\\` a backslash. |

Words match from their start: `voice` does not find "invoice". Case and accents do not matter
(`cafe` finds "Café"), also with `from:`, `to:`, `subject:` and `filename:`. Punctuation
separates words. Chinese, Japanese and Korean words are found anywhere in a sentence.

## Combining terms

| Syntax | Meaning | Example |
|---|---|---|
| space or `AND` | Both must match. | `from:anna invoice` |
| `OR` or `\|` | Either may match. Write `OR` in capitals. | `from:anna OR from:ben` |
| `-` or `NOT` | Must not match. | `invoice -paid`, `NOT is:read` |
| `( )` | Grouping. | `(from:anna OR from:ben) has:attachment` |
| `{ }` | Any of these (a short form of OR). | `{from:anna from:ben}` |
| `operator:( )` | Applies the operator to every word inside. | `subject:(budget draft)` = `subject:budget subject:draft` |

`OR` binds tighter than the space: `a b OR c` means `a AND (b OR c)`, as in Gmail. Search is
forgiving: a missing closing bracket or quote is closed for you, and a stray `OR` at the end is
ignored. An unknown `word:value` (for example `foo:bar`) is searched as plain text.

## Operators

Operator names are not case-sensitive. A value with spaces goes in quotes: `subject:"quarterly
report"`.

### People and text

| Operator | Matches | Examples |
|---|---|---|
| `from:` | Sender name or address contains the value. A value starting with `@` matches the end of the address (a domain). | `from:anna`, `from:anna@example.com`, `from:@example.com` |
| `to:` | Any recipient (To, Cc or Bcc) contains the value; `@domain` matches recipients at that domain. | `to:ben`, `to:@example.com` |
| `cc:` | A Cc recipient. | `cc:carla@example.com` |
| `bcc:` | A Bcc recipient (only visible on mail you sent). | `bcc:me@example.com` |
| `subject:` | The subject contains the value (anywhere in a word). | `subject:invoice`, `subject:"Q3 report"` |
| `body:` | Only the message's text contains the word or phrase (not the subject, the people or attachments). | `body:password`, `body:"see you"` |
| `filename:` | An attachment name contains the value. | `filename:pdf`, `filename:contract` |
| `list:` | The mailing-list ID (`List-Id` header) contains the value; angle brackets are ignored. | `list:news.example.com` |

### State

| Operator | Values (aliases in brackets) |
|---|---|
| `is:` | `unread`, `read`, `starred` (`flagged`), `pinned`, `muted`, `vip`, `snoozed`, `answered` (`replied`), `draft` |
| `has:` | `attachment` (`attachments`), `pdf`, `document` (`doc`: Word, OpenDocument, RTF, Pages), `spreadsheet` (`sheet`: Excel, OpenDocument, CSV, Numbers), `presentation` (`slides`: PowerPoint, OpenDocument, Keynote), `image` (`picture`), `invite` (`invites`, a calendar invitation), `link` (`links`) |
| `category:` | `people` (`person`, `primary`), `notifications` (`notification`), `newsletters` (`newsletter`): the [split inbox](inbox.md#split-inbox) section |

Examples: `is:unread has:attachment`, `is:vip -is:read`, `category:newsletters older_than:1m`.

An unknown value is an error, for example **Unknown value "big" for is: (try unread, read,
starred, pinned, muted, vip or snoozed)**.

### Places

| Operator | Values | Examples |
|---|---|---|
| `in:` | `inbox`, `sent`, `archive` (`archived`), `trash` (`bin`), `spam` (`junk`), `drafts` (`draft`), `all` (everything except Trash and Spam), or a folder by name or path | `in:sent`, `in:"Clients/Acme"`, `in:Receipts` |
| `mailbox:` | A mailbox by its address | `mailbox:you@example.com` |
| `space:` | A Space by name (not case-sensitive) | `space:Work` |
| `tag:` (also `label:`) | A tag by name | `tag:Clients`, `label:"To do"` |

A folder name that matches folders in several mailboxes finds all of them. A name that matches
nothing finds nothing.

### Dates

| Operator | Matches | Examples |
|---|---|---|
| `after:` (also `newer:`) | Received on or after that day, from midnight. | `after:2026-01-01` |
| `before:` (also `older:`) | Received before that day (the day itself is not included). | `before:2026-02-01` |
| `newer_than:` | Received within the last period. | `newer_than:7d` |
| `older_than:` | Received longer ago than the period. | `older_than:1y` |

Dates are written `2026-01-31`, `2026/01/31`, `2026-1-31`, `2026/1/31` or `2026.01.31`. A full
timestamp such as `2026-01-31T09:00:00Z` and Unix seconds also work. Days start at midnight in
the Hub's time zone (the device's, in the desktop and phone apps).

Periods are a number with a unit: `h` hours, `d` days, `w` weeks, `m` months, `y` years. A bare
number means days (`newer_than:3` = 3 days).

A month of January: `after:2026-01-01 before:2026-02-01`.

Errors: **Invalid date "31.01." for after: (use YYYY-MM-DD)**, **Invalid age "soon" for
newer_than: (use e.g. 7d, 2w, 3m or 1y)**.

### Size

| Operator | Matches | Examples |
|---|---|---|
| `larger:` | Messages bigger than the size. | `larger:5M`, `larger:500K` |
| `smaller:` | Messages smaller than the size. | `smaller:100K` |

Sizes are a number (decimals allowed) with an optional `K`, `M` or `G`, counted in steps of
1024; `KB`, `MB`, `MiB` are accepted too. A plain number is bytes. Example: `larger:1.5M`.
Error: **Invalid size "huge" for larger: (use e.g. 500K or 5M)**.

## Examples

| Query | Finds |
|---|---|
| `from:@example.com has:attachment newer_than:30d` | Attachments from anyone at example.com in the last 30 days. |
| `in:sent to:anna` | Mail you sent to Anna. |
| `from:anna -is:answered` | Mail from Anna you have not replied to (the provider's answered flag). |
| `subject:(invoice OR receipt) after:2026-01-01 -in:archive` | Invoices or receipts this year that are not archived. |
| `larger:10M older_than:1y` | Big old mail, for cleaning up. |
| `is:unread category:people space:Work` | Unread personal mail in the Work Space. |
| `"order confirmation" in:trash` | A phrase in Trash. |

## Where the search runs

Postern searches the copy of your mail that the app is connected to. Your search goes to the mail
provider only when you choose **Search on server**.

| App | Searches |
|---|---|
| Web app | The Hub's copy of your mail. |
| Desktop and phone apps | The app's own copy on the device. This also works when the Hub is unreachable. |

The full text index holds the subject, sender, recipients, attachment names, the first 256 KB
of each message's text, and up to 256 KB of text from inside its attachments (64 KB per file;
files over 25 MB, encrypted PDFs and pictures are not read). Until a message's body has been downloaded, only its first line is
indexed. The Hub downloads bodies ahead of time for the last 30 days
(`POSTERN_BODY_CACHE_DAYS`, see [Configuration](../configuration.md)); older bodies are
downloaded when you open the message, and become searchable then. Searches on sender, subject,
dates, size and the other operators cover every message that has synced.

> [!NOTE]
> The Hub keeps a full copy of your mail only while you use the web app (and for 7 days after),
> unless you turn on **Settings → Reading & sending → Keep a full copy of my mail on my Hub**.
> When you come back to the web app after a long break, the Hub catches up first, and search
> results fill in as it does.

## Limits

- No fuzzy matching and no word endings in the middle of words: `voice` does not find "invoice"
  (except with `subject:`, `from:`, `to:` and `filename:`, which match anywhere).
- Only the first 256 KB of a message's text is searched.
- Mail that has not synced yet (a mailbox still downloading) is not found.
- Recent searches stay on the device. Saved searches are kept on your Hub.
- Text inside attachments is read only from files the Hub (or the app) has downloaded; large
  attachments that are fetched only when you open them are searchable by name.
