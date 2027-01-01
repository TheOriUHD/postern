---
description: Reading mail in Postern: folded quoted text, where links really lead, warnings about fake mail, the plain-text view, PGP and S/MIME signatures, winmail.dat, attached messages, downloading all attachments and translating a message.
sidebar: Reading mail
---

# Reading mail

This page covers what Postern does with a message when you open it: how it folds the quoted
history, shows where links lead, checks signatures and unpacks attachments that other mail
programs can't show. The [Inbox and conversations](inbox.md) page explains the list and the
actions.

## Quoted text

Replies usually repeat the whole earlier conversation below the new text. Postern folds that
history behind **Show quoted text**, so you read only what is new. Your Hub finds the start of
the quote when it cleans the message, for the common mail programs:

- Gmail, Apple Mail, Thunderbird, Yahoo, Proton Mail and Outlook (web and desktop);
- header lines such as "On 3 March 2026, Ann wrote:" or "Am 3. März 2026 schrieb Ann:" (also in
  French, Spanish, Italian, Dutch and other languages), Outlook's "-----Original Message-----"
  and "From: … Sent: …" blocks, and the German "Von: … Gesendet: …";
- in plain-text mail, lines starting with `>`.

The quote is folded only when it comes after the new text. A forwarded message without a note of
your own is shown in full, and text written between quoted lines stays visible. Signatures
(below a `-- ` line) are not folded.

## Links

Before you click a link, Postern shows where it really goes: hover over it (or long-press it on a
phone) to see the address, with the site's own domain in bold. Internationalised domains are
shown as `xn--…`, so a look-alike such as `pаypal.com` with a Cyrillic "а" can't pass for the
real one.

When the text of a link is itself an address that differs from where the link leads, for example
the text says `paypal.com` but the link opens `paypal.example-login.net`, clicking it asks first:
**Check this link**: "The link text shows paypal.com but it opens paypal.example-login.net."
Choose **Open …** only if you trust the site. The check compares the registrable domain, so a link
from `www.example.com` text to `login.example.com` is fine.

More about how links are cleaned and opened: [Mail rendering security](../security/mail-rendering.md#links).

## Fake mail

Scam mail often carries a well-known name on a made-up address, such as "DHL Paket" from
`info@dhl.paket-status.x7kqz2.top`. Postern checks every message for this and marks it:

- **Possible scam** (red) in the mail list, and a banner in the message: it is probably not from
  who it says it is. Links and pictures stay off until you say the message is safe.
- **Suspicious** (orange): something is unusual, such as a sender you've never heard from with a
  made-up domain. Look twice before you click, pay or sign in.

The banner shows the address the message really came from, with the part that says who owns it in
bold (`x7kqz2.top` above; anyone can put `dhl` in front of their own domain), and what Postern
noticed. **Move to Spam** gets rid of it. **This is safe** removes the warning on all your devices.
Where the reading pane is low, the Windows app leaves the reasons out; **Why?** shows them.

No mark doesn't mean that a message is genuine: Postern never calls mail "safe". What is checked is
listed in [Mail rendering security](../security/mail-rendering.md#phishing-checks).

### A second opinion from AI

If you have set up [AI assist](settings.md#ai-assist), your AI provider can rate new mail as well.
This is off by default, and Postern's own checks never depend on it. Turn it on in **Settings → AI
assist → Check new mail for scams**:

| Choice | What happens |
|---|---|
| **Off** | Nothing is sent. |
| **Show a rating** | Mail the AI finds suspicious gets the same marks, with a score from 0 to 100 and a short reason. |
| **Show a rating and move scams to Spam** | Also moves mail to Spam when the AI is very sure (85 or more). |

Only mail from people you don't know is checked: not from anyone you have written to, marked as VIP
or let through the Screener, and not from your own domain. The Hub sends your provider the sender,
the subject, the names of attachments, where the links lead (without the parameters after the
address) and the first 6,000 characters of the text. At most 300 messages a day are checked.

Which model you choose matters. In our tests Claude Sonnet 5.6 and Opus 5.6 found every invented scam
and marked no genuine mail; the cheaper Haiku 5.5 found them too, but called about 1 in 20 genuine
mails suspicious, mostly real account and payment notices. If you choose no model, Postern uses Sonnet
5.6 for this check: about 0.6 cents per mail.

The AI can only add a warning, never remove one: a scam can contain text that tries to talk the AI
round. New mail is shown at once and rated a few seconds later, and arrives as usual when the
provider can't be reached. **Check with AI** in a message's menu asks about one message.

## Plain-text view

**Show as plain text** in a message's menu shows the message without any formatting, pictures
or remote content: its plain-text version when the sender included one, else the HTML converted
to text. **Show formatted** goes back. The choice lasts until you leave the conversation.

## Signed messages

Postern checks digital signatures made with OpenPGP (PGP/MIME and inline "BEGIN PGP SIGNED
MESSAGE") and S/MIME, and shows a badge next to the sender. The signature file itself
(`smime.p7s` or `signature.asc`) isn't listed as an attachment:

| Badge | Meaning |
|---|---|
| **Signed** | The signature is correct, the message was not changed, and the signer is the sender. |
| **Signature invalid** | The message was changed after it was signed, or the signature is broken. Be careful with it. |
| **Signature not trusted** | The signature is correct, but the certificate is self-signed, expired, not issued by a known authority, or belongs to another address than the sender's. Also when only a part of the message is signed (a mailing list added a footer, or somebody wrote text beside it), when it has several signatures, or when a PGP key isn't confirmed to be the sender's. |
| **Signed, key unknown** | A PGP signature for a key your Hub doesn't know yet. |

Click the badge for the details: PGP or S/MIME, the signer, the key or certificate fingerprint
and why a signature isn't trusted.

S/MIME certificates are checked against the authorities Mozilla trusts for email, which are built
into Postern, and then against those your Hub or device trusts itself.
PGP keys are learned from mail you receive: from the `Autocrypt` header that many mail programs
add, and from public keys attached to a message (`application/pgp-keys`). A key from an
Autocrypt header is only taken for the address the message comes from. A key counts as the sender's only
when it came in a message whose sender your mail server verified (DMARC or DKIM), because anyone can
make a key with somebody else's address in it. Keys are stored for your
account only, in the encrypted mail database on your Hub, and removed with your account.
Postern doesn't look keys up on key servers, and it doesn't decrypt encrypted mail.

## Encrypted messages

For an S/MIME or PGP encrypted message, Postern says that it is encrypted and can't open it.
Open it with a mail program that has your certificate (Apple Mail, Outlook) or your PGP key
(Thunderbird). The encrypted file stays listed, so you can save it.

## Attachments

A picture that the message never shows is listed as a file, even when the sender packed it
with the text. File names lose invisible characters, so a name can't pretend to end in
something else; a program named to look like a document gets a warning. Bounces and read
receipts show their text and the returned message, not the machine-readable parts.

Forwarding a meeting invitation sends its `invite.ics` along. Nothing is answered for you, and
the original event is not changed.

### winmail.dat

Outlook sometimes sends attachments packed in a file named `winmail.dat` (Microsoft's TNEF
format), which most mail programs can't open. Postern unpacks it: you see the files inside with
their real names, and when the message text itself is inside `winmail.dat`, Postern shows that
text.

### Attached messages

A message attached to another one (a forwarded message, or an `.eml` file) has **Open** next to
the download. It opens like a normal message, with its own sender, date, attachments and
signature, cleaned the same way and with remote images blocked until you allow them. Messages
inside attached messages open the same way.

### Download all

**Download all** saves every attachment of a message in one zip file named after the subject.
Files with the same name get " (2)", " (3)" added. Pictures placed inside the text are left out.

## Printing

Print and **Save as PDF** are always dark on white, whatever theme you use, and list the names
of the attached files.

## Translating a message

With an AI provider set up under **Settings → AI assist** (see [Settings](settings.md#ai-assist)), **Translate**
in the web and Windows apps translates the open message into your app's language, without the
quoted history. A bar says which language it was translated from; **Show original** goes back.
The text goes to the AI provider you configured, like the summaries do; nothing is stored.

The Mac, iPhone and iPad apps translate on the device with Apple's translation instead and send
nothing to your Hub or an AI provider. They offer it by themselves when a message is in another
language than the app's.
