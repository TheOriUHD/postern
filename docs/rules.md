# Rules

Rules act on new mail the moment it arrives. They run on your Hub, so they
keep working while your computer and phone are off. You find them in
**Settings → Rules**.

## What a rule is

A rule has three parts:

1. **Which mailboxes** it watches (all of them, or some).
2. **When it applies**: conditions, and exceptions that stop it.
3. **What it does**: one or more actions.

### Conditions

A rule applies when **all** of its conditions match (or **any** of them, if
you choose so), and none of its exceptions does. You can check:

- **Sender or recipient**: From, To, Cc, Reply-To or any recipient
  contains, does not contain, is, has the domain, or matches a pattern.
- **Subject, body or attachment name**: contains, starts with, ends with, is,
  or matches a pattern.
- **A header**: exists, does not exist, contains, is, matches a pattern.
- **Attachments**: has attachments or not.
- **Size**: larger or smaller than some KB.
- **Time received**: weekdays and a time window (a window like 22:00–06:00
  goes over midnight). The time zone is set under Limits.
- **Reply**: the message is a reply or not.
- **Automated**: newsletters, mailing lists and automatic replies.

Text comparisons ignore upper and lower case. Patterns use the
[RE2 syntax](https://github.com/google/re2/wiki/Syntax); Postern checks them
when you save the rule.

You can also use a search query (the same language as the search box), under
"Advanced".

### Actions

| Action | What happens |
|---|---|
| Move, archive, Trash, spam | The message goes to that folder |
| Mark as read or unread, star or remove the star, add a tag, put in a category | Changes on the message |
| Copy to a folder | A copy goes into another folder of the same mailbox |
| Delete | To Trash, or **for good**: then the Hub keeps a copy for a while (see "Captured mail") |
| Capture | The Hub keeps an encrypted copy and removes the message from the mailbox |
| Redirect | The message is sent on unchanged to up to 5 addresses, then removed from the mailbox. It comes from your mailbox, and replies go to the original sender. The subject gets `[REDIR]` in front (you can change or remove that) |
| Forward | A forward to up to 5 addresses, with your note, inline or as an attachment. The original stays |
| Automatic reply | A plain-text reply to the sender (see below) |
| Notify me | A notification on your phone and computer with your own text, and if you like also to your alert channels |
| Call a webhook | Postern sends a short message to a web address of yours (see below) |

A rule can have up to 10 actions, but only one that takes the message away
(redirect, capture, move or delete). That one always runs last.

**Loop guards.** Redirects and forwards never send on mail that a rule of
your Hub sent, automatic mail (`Auto-Submitted`, like out-of-office replies),
delivery reports (bounces, `MAILER-DAEMON`, `postmaster`) or mail that
already went through rules of three other Postern Hubs. The activity log
shows these as skipped. A rule cannot send to the addresses of the mailboxes
it runs on, including their aliases and `+tag` variants, written in any
case.

**Automatic replies** are never sent to automated mail, mailing lists,
newsletters, `no-reply` style addresses, delivery reports or mail that a rule
of your Hub sent. Each sender gets at most one automatic reply per mailbox in
24 hours, also after a restart of the Hub. The reply says it is automatic
(`Auto-Submitted: auto-replied`), so well-behaved programs on the other side
do not answer it.

**Webhooks** receive a small JSON document: the rule, the mailbox, the
sender, the subject, the Message-ID and when the mail arrived. The message
text and attachments are never sent. If your server does not answer or
answers with an error, Postern tries again after 1 minute, 5 minutes, 30
minutes, 2 hours and 6 hours. In rare cases (the Hub stopped just as it was
sending) a webhook arrives twice; the `deliveryId` field is the same both
times, so your server can ignore the second one.

Webhooks and alert channels only go to addresses on the internet. Addresses
in your home or office network (like `192.168.…`) are refused unless the
person who runs the Hub allows them with `POSTERN_RULES_ALLOW_LAN` (see
[configuration](configuration.md)). Addresses of the Hub's own machine are
always refused.

## Test mode

Every rule is either **Live** or in **Test** mode. In Test mode a rule does
nothing to your mail: it only writes into the activity log what it *would*
have done ("simulated"). New rules that send mail (redirect, forward,
automatic reply) start in Test mode. Watch the log for a few days, then
switch the rule to Live.

**Test against recent mail** in the rule editor shows which of your 50 newest
messages the rule matches and what it would do, without changing anything.

The **Activity** page lists every action of every rule, with filters. Many
actions can be undone there: moves, read and star changes, tags, Trash,
capture, delete for good, and a redirect.

## Limits

Rules that send mail stop at limits, so a mistake cannot flood anyone
(**Settings → Rules → Limits and storage**):

- per rule: 100 messages a day,
- per mailbox: 200 messages a day,
- more than 20 in one minute pauses all rule mail of that mailbox for 15
  minutes.

Automatic replies count too. When a limit is reached, nothing is lost: the
messages wait in the sending queue and go out by themselves when the limit
allows it, and you get an alert.

## The sending queue

Redirects, forwards and automatic replies go through the sending queue
(**Settings → Rules → Sending queue**). Each item passes through fixed steps,
and the Hub records every step. If the Hub stops in the middle, it carries on
where it stopped when it starts again.

If the Hub stopped while a message was being sent, or the mail server did
not answer after it got the message, Postern does not know whether it went
out. It then waits 10 minutes and asks your mail provider's Sent folder.
If the message is there, it counts as sent; if there is no trace of it, it
is sent again. If the Sent folder cannot tell (or cannot be read for 6
hours), the item waits for you with "We could not confirm whether this was
sent": check your Sent folder or ask a recipient, then **Retry** or
**Restore**. Postern asks rather than risk sending a message twice.

Captures, deletes for good and copies that cannot be done also show up in
the queue while they wait for you, with Retry and Restore (for a copy:
Cancel). They do not hold up other rules' actions on the same message.

If sending fails, Postern tries again after 1 minute, 5 minutes, 30 minutes,
2 hours and 6 hours. After that, or right away if the mailbox needs you to
sign in again, the item waits for you. Items that waited for a sign-in go
out by themselves once the mailbox works again.

- **Retry** sends it again now.
- **Change recipient** sends it to another address.
- **Restore** puts the message back into your mailbox (a redirect is then not
  sent). The item is closed first, so even if the Hub stops during the
  restore the message is never sent; the Hub finishes putting it back when it
  runs again.
- **Download** gives you the message as an `.eml` file.

A redirected message is never put back into your inbox by itself, and never
dropped: it waits until you decide. If a redirect bounces, the bounce is
taken out of your inbox and shown on the item.

After a redirect, the copy in your Sent folder is removed. Only that copy is
touched: if the message comes back into your mailbox (say the target
forwards to you), that copy stays. In Gmail the message only loses its Sent
label.

## Captured mail

Before a rule removes a message for good (redirect, capture, delete for
good), the Hub keeps an encrypted copy and checks it. Only then is the
message removed from the mailbox.

**Settings → Rules → Captured mail** lists these copies. You can read them,
download them as `.eml`, put them back into the mailbox (with their original
folder, flags and date) or delete them.

Captured messages stay until you delete them. Copies of redirected messages
and of messages deleted for good are kept for 30 days (you can change that
under Limits), counted from when the rule's action was finished. A copy is
never removed while it may still be needed: during the 14 days in which a
redirect can bounce, and as long as a bounced or stuck item waits for you.

## Alerts

Postern tells you when rule mail needs you:

- sending was paused by a limit or the minute limit,
- a message could not be sent after all retries, or bounced,
- a mailbox needs you to sign in again while rule mail waits,
- a rule action failed for good (for example a webhook that never answered).

Open alerts are shown at the top of the Rules page; dismiss them there. You
also get one notification on your devices per alert. One problem gives one
alert: if it happens again while the alert is still open, the alert says how
many times instead of sending more messages.

To get alerts elsewhere too, set up a channel in **Settings → Notifications
→ Alerts about rules**:

- **ntfy**: a server (ntfy.sh or your own), a topic, and an access token if
  your topic needs one.
- **Discord**: the webhook address of a channel (Channel settings →
  Integrations → Webhooks).
- **Gotify**: your server and an app token.

**Send test** sends a test message at once and tells you whether it arrived.
Tokens and webhook addresses are stored encrypted and are never shown again;
type a new one to replace it. If a channel cannot be reached, Postern tries
again later, like a webhook.

## Moving from MailManager

If you used MailManager, the person who runs your Hub can bring its rules
over:

```sh
postern-hub import-mailmanager /path/to/mailmanager.db --user you@example.com --dry-run
postern-hub import-mailmanager /path/to/mailmanager.db --user you@example.com
```

Stop the Hub first and start it again afterwards. `--user` can be left out
when the Hub has only one user. `--dry-run` only shows what would happen.
MailManager is only read, never changed.

- Each MailManager mailbox is matched to your Postern mailbox with the same
  address. Rules of mailboxes you have not added to Postern are skipped.
- **All rules arrive in Test mode**, also the ones that were live in
  MailManager.
- Conditions, exceptions and actions carry over. A rule for all mailboxes
  that moves or copies to a folder becomes one rule per mailbox. A rule
  without conditions gets "Header From exists" (every message).
- Skipped, with the reason in the report: rules that run a script (Postern
  does not run scripts; a webhook can often do the job), rules for unknown
  mailboxes, folders that don't exist in Postern, and patterns that RE2
  cannot read (for example look-aheads).
- Not imported: captured mail (MailManager encrypts it with its own key;
  download what you need there first), alert channels, the activity log and
  MailManager's users.
- Running the import again adds only what is new. Rules imported earlier are
  left as they are, also if you changed them in Postern.

Then run both side by side for a few days: Postern's rules in Test mode,
MailManager live. Compare Postern's activity log with MailManager's. When
they agree, switch Postern's rules to Live and stop MailManager's rules. Never
let both send the same redirect.
