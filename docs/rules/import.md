---
description: Bring your filters over from Gmail, a Sieve script (Fastmail, Proton, Roundcube, Dovecot) or Thunderbird, and your Thunderbird signatures — what is converted, what is left out, and how folders are matched.
sidebar: Import rules
---

# Import rules from another mail program

**Settings → Rules → Import** turns the filters you have elsewhere into Postern rules. You see
every rule before anything is saved, and each imported rule starts in [Test mode](test-mode.md),
so it only writes what it would do into the activity log until you switch it to Live.

## What you can import

| From | File | Where to get it |
|---|---|---|
| Gmail | `mailFilters.xml` | Gmail → Settings → **Filters and Blocked Addresses** → select all → **Export** |
| Sieve | a `.sieve` or text file | Fastmail, Proton, Roundcube, Dovecot and others: export or copy the script from the filter settings |
| Thunderbird filters | `msgFilterRules.dat` | In your Thunderbird profile folder, under `ImapMail/<server>/` or `Mail/<server>/` |
| Thunderbird signatures | `prefs.js` | In your Thunderbird profile folder |

Postern recognises the format by itself. Files up to 2 MB, and up to 500 filters at a time.

## How it works

1. Choose the file, and the mailbox the rules are for. A mailbox is needed when the filters
   move mail into folders and you have more than one mailbox.
2. Postern shows the rules it would create, the filters it can't bring over and why, and any
   warning (for example "The folder “Receipts” will be created").
3. Choose **Import**. Folders that don't exist yet are created in the mailbox. The rules are
   added at the end of your rule list, on and in Test mode.

Nothing is saved before step 3.

## How filters are converted

**Folders and labels.** Postern looks for the folder by its full path, then with `.` read as a
folder separator (`INBOX.Receipts` → `Receipts` in the Inbox), and matches Inbox, Sent, Trash,
Spam and Archive by their role. Gmail labels become folders: a filter that labels and skips the
Inbox moves the mail there, a filter that only labels keeps it in the Inbox and copies it.

**Gmail.** From, To, Subject, "Has the words", "Doesn't have", attachments and size become
conditions or a search. Star, mark as read, delete, forward and categories carry over. "Never
send it to Spam", "Always mark as important" and canned responses have no counterpart and are
mentioned as warnings.

**Sieve.** `if`, `elsif` and `else` become separate rules: a later branch gets the earlier ones as
exceptions. `header`, `address`, `envelope`, `exists`, `size` and `body` tests convert, with
`:is`, `:contains`, `:matches` and `:regex`. `fileinto`, `redirect`, `discard`, `stop` and the
`\Seen` and `\Flagged` flags carry over. Rules named by Roundcube (`# rule:[Name]`) keep their
name. `vacation` is left out: set it under **Settings → Out of office**. A disabled rule
(`if false`) is not imported.

**Thunderbird.** Each filter keeps its name and its on/off state. Filters that run on new mail,
after sending, periodically or by hand get the same [trigger](triggers.md); "Age in days is
greater than" on new mail becomes a periodic rule. Tags, priority and reply templates are left
out with a warning.

**What is left out.** A filter that mixes "all of" and "any of" in a way rules can't express, a
filter that applies to all mail, and a filter with nothing Postern can do are listed with the
reason.

## Signatures

Importing a Thunderbird `prefs.js` brings the signature of each identity to the Postern address
with the same email. Postern only fills in signatures that are empty; a signature you already set
is never replaced. A signature kept in a separate file is not read: the preview names the file so
you can paste it yourself.

## For developers

`POST /api/v1/rules/import` with `{"content": "...", "filename": "mailFilters.xml", "format":
"gmail|sieve|thunderbird|thunderbird-prefs" (optional), "mailboxId": "...", "dryRun": true,
"signatures": true}`. The answer lists `format`, `rules`, `created`, `skipped` (`name`, `reason`),
`warnings` (`name`, `message`) and `signatures` (`email`, `name`, `html`, `applied`). In a dry run,
folders that would be created have an empty folder id. Errors: 400 "The file is empty", 400 "This
doesn't look like a Gmail filter export, a Sieve script or a Thunderbird filter file", 400
"Choose the mailbox these rules are for: they move mail into folders", 413 "The file is too big:
2 MB at most". The import runs on the Hub; the apps pass it through.
