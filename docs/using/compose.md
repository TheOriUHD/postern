---
description: Writing, replying and forwarding in Postern, choosing the From address, signatures, attachments and their size limit, drafts on every device, formatting and address suggestions.
sidebar: Compose
---

# Compose, reply and forward

This page covers writing mail: the composer, replies and forwards, which address a message goes
out from, signatures, attachments, drafts and formatting. Sending later, undo send, templates and
follow-up reminders have their own page: [Snooze, send later and follow-ups](later.md).

## Write a new message

Click **New message** at the top of the sidebar, or press `C`. The composer opens in the corner
of the window. Its title bar has:

| Button | What it does |
|---|---|
| **Minimize** | Folds the window to a bar at the bottom. The draft is saved first. |
| **Full screen** / **Exit full screen** | Covers the app with the composer. |
| **Close and keep as draft** (`Esc`) | Closes the window. The message stays in **Drafts**. |

You can have several composer windows open; each is its own draft.

The fields are **From**, **To**, **Subject** and the message. **Cc/Bcc** next to From shows the
**Cc** and **Bcc** fields.

Send with **Send** or `⌘Enter` (macOS) / `Ctrl+Enter`. In **Settings → Reading & sending → Send
with** you can choose `Enter` instead; then `Shift+Enter` starts a new line.

Before sending, Postern checks two things and asks before it goes on:

- **Forgot an attachment?** **Your message mentions an attachment, but nothing is attached.**
- **Send without a subject?** **Messages without a subject are easy to miss.**

Choose **Send anyway** or go back to the message. A message without any recipient is not sent:
**Add at least one recipient.** An entry that is not an address is marked in the field (**Not an
email address**) and stops the send: **"anna@" is not an email address. Fix or remove it.**

After **Send**, the message waits for the undo time before it goes out (10 seconds by default),
and the notice says **Sending…** with **Undo**. See [Undo send](later.md#undo-send).

## Reply and forward

In an open conversation:

| Action | Button | Key |
|---|---|---|
| Reply to the sender | **Reply** | `R` |
| Reply to everyone | **Reply all** | `A` |
| Forward | **Forward** | `F` |

The box under the conversation (**Reply…** or **Reply all…**) starts a quick reply right there.
Which one it starts is set in **Settings → Reading & sending → Default reply**. A reply has no
subject field unless you open it full size; the subject becomes "Re: …". If you already have a
draft for that conversation, Postern opens it (**Continue your draft…**) instead of a new one.

A reply quotes the message you answer. Quoted text is folded behind **Show quoted text**; you can
open it to edit it (**Edit quoted text**). If the original cannot be loaded you see **The message
you are answering could not be loaded. Your reply can still go out, without the quoted text.**

A forward includes the original message, and its attachments: **The original attachments will be
included.** Click **Leave them out** to forward the text only. Each original attachment can be up
to 50 MB; a bigger one stops the send with **The attachment "…" is too large to forward.**

To answer one earlier message of a conversation, use that message's own menu: **Reply**,
**Reply all** or **Forward**.

## Identities and the From address

An **identity** is an address you send from, with its own name, reply-to address and signatures.
Every mailbox has at least one identity, its own address. Add more in **Settings → Identities** with **Add an address** (for example an alias such as `info@example.com`). Your mail
provider must accept mail sent from that address through this mailbox; if it does not, the send
fails with the provider's error.

For each identity you can set:

| Setting | What it does |
|---|---|
| **Name** | The name people see next to the address. |
| **Reply-to** | Optional. Replies to your messages go to this address instead. |
| **Signature for new mail** / **For replies and forwards** | Which of your [signatures](#signatures) goes under the text, or **None**. **In replies, put the signature** above or below the quoted text. |
| **Make default** | The address used for the mailbox when nothing else decides. |

The mailbox's own sender name is set in **Settings → Mailboxes → Sender name**.

The **From** menu in the composer lists every address, each with its mailbox's colour. Postern picks one for you with **Smart From**, marked **suggested** in the menu:

1. For a reply or forward, the address the original was sent to (also with plus-addressing or a
   catch-all domain), or the address you sent it from when you answer your own message.
2. The address you last used to write to these recipients, then to their company domain once you have written there at least three times.
3. The default identity of the mailbox (the one the original is in, or the one you are viewing).
4. Your first identity.

You can always pick another one. If you pick an address and you usually write to the
recipient's domain from a different one, Postern says **You usually write to example.com from
you@example.com.** with a **Switch** button.

## Signatures

You keep one list of signatures in **Settings → Signatures**, and each address picks from it. The
same signature can serve several addresses; editing it changes it everywhere it is used.

- **New signature** starts from **Name and closing line**, **Company** (name, role, company,
  phone, website, legal line), **Handwritten** or **Empty**. All of it is ordinary text to change.
- **Draw** opens a sheet of white paper to sign with a finger, a pen or the mouse; a photo or
  scan of your signature works too. **Add picture** puts in a logo.
- **Used by** in the editor lists every address with **New mail** and **Replies and forwards**,
  and **Use for all addresses**.
- The list shows each signature as recipients see it, with the addresses that use it. **Rename…**,
  **Duplicate** and **Delete…** are in its menu. Deleting says which addresses used it; they have
  no signature there afterwards, and **Undo** brings it back.

You can also pick an address's signatures on its own page under **Settings → Identities**. There is
room for 100 signatures. The list needs a Hub with this feature; with an older Hub each address
keeps its own signatures under **Settings → Identities & signatures**. An older app on a newer Hub
keeps working: it shows the signatures an address uses, and what it edits changes the same
signature everywhere. What it removes is only taken off that address.

In the composer the signature appears under your text, after a dash. Two buttons sit beside it:

- **Edit the signature for this message**: changes it for this message only.
- **Leave the signature off this message**: removes it. **More options → Add my signature**
  brings it back.

The composer's signature menu lists all your signatures, the address's own first, and **No
signature**. Switching the From address switches the signature too, unless you changed it for this
message.

## Signing your mail

A digital signature (S/MIME) shows the people you write to that a message is really from you and
was not changed on the way. It does not encrypt anything.

1. Get an email certificate for your address from a certificate provider. You get a `.p12` or
   `.pfx` file and a password.
2. On any device, or the web, open **Settings → Digital signatures**, add the file and type the
   password.

That is all. Mail from that address is now signed wherever you write it, also when it is sent
later. A **Signed** switch next to **From** turns signing off for one message.

- Your Hub keeps the certificate encrypted and passes it to the apps you signed in to, so they
  can sign even when the Hub is unreachable.
- When a certificate expires, add the new one; it replaces the old one.
- Apple Mail, Outlook and Thunderbird show the signature. Personal Gmail usually shows it only as
  an attachment named `smime.p7s`. Mailing lists that add a footer can make it show as broken.
- Reactions, read receipts, automatic replies and mail sent by rules are not signed.

## Attachments

Attach files in any of these ways:

- **Attach files** (the paperclip) and pick files.
- Drag files onto the composer (**Drop files to attach**).
- Paste files. Pasted pictures go into the text as inline images.

Each file is uploaded to your Hub while you keep writing; the file shows **Uploading** until it is
done. If you press Send before that, the message waits: **Sends when the files are uploaded.**
Remove a file with its **Remove** button.

The size limit is per file and is set on the Hub with `POSTERN_MAX_UPLOAD_MB` (default 25 MB). A
bigger file is refused with **Couldn't attach file.pdf** and **It's too large.** Your mail provider
has its own limit on the size of a whole message (often around 25 MB) and may refuse a message
that is bigger. See [Configuration](../configuration.md).

## Drafts on every device

Everything you write is a draft until it is sent. Postern saves it on your Hub about a second
after you stop typing; the composer shows **Saving…**, then **Saved**. Drafts follow you to
every device: open **Drafts** on another device and click **Edit** to continue there.

Drafts are kept by Postern on your Hub. They are not written to the Drafts folder at your mail
provider, so other mail programs do not see them. (Drafts that other programs saved at the
provider are found with the search `in:drafts`.)

Until the Hub confirms a save, the browser keeps its own copy of the text, so a reload, a crash
or a lost connection does not cost you anything. If the Hub cannot be reached, the composer says
**Not saved yet.** and **Your text is kept on this device, and saving is tried again by itself.**
After a reload it reopens with **Picked up where you left off: this message was still open when
Postern was last closed.**

If the same draft was changed on another device meanwhile, Postern asks: **This draft was changed
on another device. Which version do you want to keep?** Choose **Keep mine** or **Use the other
version**.

In the **Drafts** list, deleting a draft offers **Undo** for a few seconds before it is gone for good.

**Discard draft** (under **More options**) deletes it; the notice offers **Undo** for a few
seconds. A draft you close without writing anything is deleted by itself (**Empty draft
deleted**).

## Formatting

Messages are written as formatted text (HTML); Postern adds a plain-text version when sending.
The formatting bar is always there under the text (in a narrow window, **More formatting** holds
the rest). It has fonts and sizes, text and highlight colours, bold, italic, underline,
strikethrough, lists, alignment, indent, quotes, code, links, tables and emoji.

| Format | Key |
|---|---|
| **Bold** | `⌘B` / `Ctrl+B` |
| **Italic** | `⌘I` / `Ctrl+I` |
| **Underline** | `⌘U` / `Ctrl+U` |

**Link** asks for an address (**Paste or type a link**); **Remove link** takes it off again.
Addresses you type are turned into links by themselves.

You can also type Markdown-style shortcuts at the start of a line: `- ` or `* ` for a bulleted
list, `1. ` for a numbered list, `> ` for a quote, `## ` and `### ` for headings, and `**bold**`
or `*italic*` around words.

**Make plain text** turns a message into plain text; **More options → Make rich text** switches
back. Each address can have its own font and size for new messages (**Settings → Identities →
Font**).

## Before and after sending

- **Recipient warnings:** **Settings → Reading & sending** can warn about recipients outside your
  organisation and ask you to confirm before every send.
- **Send and archive:** turned on in the same place, a reply or forward gets a second button that
  archives the conversation once the message has gone out.
- **Read receipts:** **More options → Request read receipt** asks the recipient for one. Whether
  they send it is up to them. Postern never sends a receipt by itself.
- **Large files:** a Gmail or Microsoft mailbox can put a file that is too big to attach into your
  Google Drive or OneDrive and send a link instead (**Share as a link**), once you have allowed it.
- **Other addresses:** **Find addresses…** in **Settings → Identities** looks up the
  aliases your provider knows. Microsoft accounts can also add a shared mailbox in **Settings →
  Mailboxes**.

## Address suggestions

When you type in **To**, **Cc** or **Bcc**, Postern suggests people after a short pause. The
suggestions come from the mail in your mailboxes: people you wrote to and people who wrote to
you. People you wrote to, wrote to often, or marked as VIP (marked **VIP**) come first, then the
ones you were in touch with most recently. Pick one with the arrow keys and `Enter`, or with a
click.

You can paste several addresses at once, separated by commas, semicolons or new lines. Remove a
recipient with its **Remove** button or `Backspace`.

In the desktop and phone apps, suggestions come from the copy of your mail on that device.
