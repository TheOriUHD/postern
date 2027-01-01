---
description: Import mbox and .eml files into a folder of any connected mailbox, export a folder as an mbox file, and how to bring in Outlook .pst files.
sidebar: Import and export
---

# Import and export

**Settings → Import and export** copies old mail into one of your mailboxes and saves a folder as
a file. Imported messages are stored at your mail provider, in the folder you choose, so they
show up in every app and in any other mail program you use with that mailbox.

## Import

1. Choose the mailbox and the folder the messages go into. A new folder such as "Archive 2019"
   keeps them apart from your current mail.
2. Pick the files: one or more `.mbox` files, or any number of `.eml` files.
3. Postern uploads them to your Hub and stores the messages one by one. A progress bar shows how
   far it got, and at the end **Imported 1,234 messages (2 failed)**.

You can close the app once the upload has finished: your Hub keeps importing. **Cancel** stops
the import; messages stored until then stay in the folder.

What to know:

- **Formats.** mbox as written by Thunderbird, Apple Mail, Gmail's Google Takeout, mutt and
  most other programs (both mboxo and mboxrd), and single messages as `.eml`.
- **Read and unread.** Messages are imported as read unless the file marks them unread. mbox
  files keep this in the `Status` and `X-Status` lines (Thunderbird in `X-Mozilla-Status`), which
  also say whether a message was flagged or answered. Postern takes all three.
- **Dates.** Messages keep their original date.
- **Size.** Up to 50 MB per message and 20 GB per import. A message that is larger, or that the
  provider refuses, is counted as failed and the import goes on.
- **Duplicates.** Postern doesn't check whether a message is already in the folder: importing
  the same file twice stores the messages twice.
- **Speed.** Each message is a separate upload to your provider, and providers limit how fast a
  program may add mail, so a large import can take hours. Your other mail keeps syncing meanwhile.
- **Privacy.** The uploaded file is kept on your Hub only while the import runs, encrypted with
  your account's key like stored mail, and deleted when the import ends, is cancelled or the Hub
  restarts. A restart ends a running import; messages stored until then stay, so import only the
  rest or the whole file again (and remove the duplicates).

If your Hub restarts while an import runs, the app says so: what was imported stays in the folder,
so check it before importing again.

### From Apple Mail

Select the mailbox and choose **Mailbox → Export Mailbox**. Apple Mail saves a folder ending in
`.mbox` that holds a file called `mbox`. In the Mac, iPhone and iPad apps, pick that folder (or a
folder with several exports). In the web app and on Windows, open it and pick the file `mbox`
inside.

### Outlook .pst files

Postern doesn't import `.pst` files directly. A `.pst` is Outlook's internal database rather
than a mail format: reading it means rebuilding every message from Outlook's own fields, and the
libraries that can do that are unmaintained or need the whole file on disk at once. Convert it to
mbox first:

- **Thunderbird** (Windows): import the `.pst` with *Tools → Import → Import from Outlook*, then
  save the folders as mbox with the ImportExportTools NG add-on.
- **readpst** (Linux and macOS, part of `libpst`): `readpst -r -o out mail.pst` writes one mbox
  file per folder.
- If the mailbox is still on an Exchange or Microsoft 365 account, connect that account to
  Postern instead: its mail syncs without any file.

Then import the `.mbox` files as above.

## Export

**Export** saves a folder as one `.mbox` file named after the folder. The file contains every
message in the folder with its full original source, in the mboxrd format, with read, flagged and
answered state in `Status` and `X-Status` lines. Thunderbird, Apple Mail and most other mail
programs open it, and Postern imports it again.

Messages your Hub has only partly downloaded are fetched from the provider for the export. The
download link is valid for ten minutes and only for this folder.
