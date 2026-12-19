---
description: When a rule runs — on new mail, every so often over your folders, on mail you send, or only when you run it as a Quick Step or on a folder — and which steps run in each case.
sidebar: When rules run
---

# When rules run

Most rules act on new mail as it arrives. In the rule editor, **Runs** offers three more
choices. The rule list shows the choice under each rule.

| Runs | API value | What it acts on |
|---|---|---|
| **When new mail arrives** (default) | `newMail` | Each new message, once, right after the Hub stored it. See [Rules](../rules.md#where-and-when-rules-run). |
| **Every so often** | `periodic` | Mail already in chosen folders, on a schedule. |
| **When I send mail** | `send` | Mail you send, once its copy is in Sent. |
| **When I run it** | `manual` | Mail you pick, or a whole folder, only when you run the rule. Can be a Quick Step. |

Rules that run every so often, on mail you send, or when you run them never run on new mail.

## Every so often

The Hub runs the rule over the mail in its folders at a fixed interval.

- **Every**: 15 minutes at the least, once a week (10,080 minutes) at the most. The default is
  every hour. The Hub checks once a minute which rules are due.
- **In folders**: up to 50 folders. Without a choice, the rule runs over the Inbox of each
  mailbox it watches. The folders must belong to the rule's mailboxes.
- Each run looks at the newest 10,000 messages of those folders. A message is handled once:
  later runs skip the mail a run already acted on. When you change the rule, it looks at all of
  them again with the new settings.
- The rule list shows when the rule last ran.

This is the place for clean-ups such as "archive newsletters older than 2 weeks", with an
[Age](conditions.md#age) condition.

Because the mail is already there, steps that send mail, call out or delete for good don't run:
redirect, forward, reply, capture, web address, notification and **Delete for good**. Their
entries in the activity log say "Doesn't run on mail that's already there". **Category** and
**Notification** in the simple actions only apply to mail as it arrives and are skipped with
"Only for mail as it arrives". Everything else runs, as on new mail; a rule in Test mode only
writes what it would do into the [activity log](activity.md), as always.

The activity log shows these entries with **Every so often** as the trigger.

## When I send mail

The rule runs once for each message you send from Postern or any other mail program, as soon as
the Hub sees its copy in the Sent folder (within about a minute). Conditions look at your
message: **Address → To** is whom you sent it to. Mail that was already sent when you saved the
rule is not handled.

Every step can run except redirect, capture, **Delete for good** and **Reply**: those say "Doesn't
run on mail you sent" in the activity log. Forward is allowed, for example to send a copy of every
offer to your CRM. The activity log shows these entries with **When I send mail** as the trigger.

Older-than [age](conditions.md#age) conditions are refused here, since sent mail is never old.

## When I run it

The rule does nothing by itself. It needs no condition and no search: with none, it acts on
everything you run it on. A rule that sends mail is Live right away, as it only runs when you
ask.

### Quick Steps

A rule you run yourself can be a **Quick Step**: a button in the toolbar above a conversation,
with an icon and, optionally, a keyboard shortcut numbered 1 to 9. A shortcut number belongs to
one Quick Step; saving another with the same number says which Quick Step already uses it.

Running a Quick Step on selected conversations:

- Tag, read, star and moves (archive, move, Spam, Trash) act on the whole conversation, like the
  buttons in the toolbar. They can be undone from the activity log.
- Steps that act on one message (forward, reply, redirect, copy, capture, delete, web address)
  act on the newest message in the conversation that is not from you. **Mark as unread** and
  **Unstar** act on every message.
- Conditions still apply: a conversation whose newest message doesn't match is left alone.
- Up to 1,000 conversations, or 2,000 single messages, at a time.

You can run a Quick Step as often as you like; each run acts again. In Test mode a Quick Step only
writes what it would do into the activity log, and the app says so.

### Run on a folder

Running a rule on a folder runs any rule over the newest 10,000 messages
in it, optionally with its subfolders. It works like **Every so often**: steps that send, call
out or delete for good don't run, and the app lists them before you start ("Forward and Delete for
good won't run on mail that's already there"). The folder must belong to one of the rule's
mailboxes.

### On a phone or computer without the Hub

When an app runs a Quick Step while your Hub is away, only the steps that change a message run
(tag, move, mark, star, Trash). The app tells you which steps were left out.

## For developers

`POST /api/v1/rules/{id}/run` runs a rule. Send exactly one of:

| Field | Meaning |
|---|---|
| `threadIds` | Conversations (up to 1,000) |
| `messageIds` | Single messages (up to 2,000) |
| `folderId` (+ `includeSubfolders`) | A folder, newest 10,000 messages |

The answer is `{"matched": 3, "simulated": true, "notRun": ["forward", "delete.permanent"]}`:
`matched` counts conversations, `simulated` is set when the rule is in Test mode, and `notRun`
lists the steps that did not run (`delete.permanent` for **Delete for good**, `category` and
`notify` for the simple actions that only apply to arriving mail). Errors:

| Status | Message |
|---|---|
| 400 | Choose conversations (threadIds), messages (messageIds) or a folder (folderId) |
| 400 | This rule doesn't run on the mailbox of that folder |
| 404 | Rule or folder not found |

The rule fields are `trigger`, `intervalMinutes`, `folderIds`, `lastRunAt` (read-only) and
`quickStep` (`{"toolbar": true, "shortcut": 3, "icon": "forward"}`, only on `manual` rules;
`null` removes it).
