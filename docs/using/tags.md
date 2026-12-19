---
description: Tags in Postern, one set for all your mailboxes: create, colour, apply, how they sync across devices and how they are stored as Gmail labels, Outlook categories or IMAP and JMAP keywords.
sidebar: Tags
---

# Tags

Tags mark conversations across all your mailboxes, for example "Clients" or "Receipts". This page
explains how to create and apply them, how they sync, and how they are stored at each mail
provider.

## One set of tags for all mailboxes

You have one list of tags, no matter how many mailboxes you connect. A tag can be on a
conversation in Gmail and on one in an IMAP mailbox at the same time. Each tag has a name and a
colour. The list (names, colours and order) is kept on your Hub and syncs to every device.

Tags appear:

- in the sidebar under **Tags**, each with its colour and number of unread conversations. Click
  one to list its conversations;
- on conversation rows, as coloured chips (up to two per row);
- in the conversation header, where **Remove the tag Clients** takes one off;
- in the command palette, under **Tags**.

## Create a tag

There are two ways:

- **Settings → Tags**: type a name in **New tag** (up to 60 characters) and click **Add**. It gets
  the next colour of the palette.
- While tagging: press `L` (or **Tag** in the toolbar), type a name that does not exist yet and
  choose **Create tag "Name"**. The new tag is put on the conversation at once.

Two tags cannot have the same name: **A tag with this name already exists**. Names are compared
without case, accents and punctuation, so "To do" and "to-do" count as the same.

## Change, colour and delete

In **Settings → Tags**:

| What | How |
|---|---|
| Rename | Click the name, type, press `Enter` or click elsewhere. |
| Colour | Click the colour dot and pick a colour. |
| Delete | The bin icon. Postern asks first: **It is taken off 3 conversations. The conversations themselves stay.** |

Each tag shows how many conversations carry it. Renaming a tag keeps it working at the provider:
an IMAP or JMAP keyword does not change (see below), and on Microsoft 365 and Outlook.com the
messages move to a category with the new name. A Gmail label keeps its old name in Gmail.
Deleting a tag also takes its label, category or keyword off the messages at the provider, so it
doesn't come back with the next sync (an emptied Gmail label stays in Gmail until you delete it
there).

## Apply and remove tags

| Where | How |
|---|---|
| Open conversation | **Tag** in the toolbar, or `L`. |
| Selected conversations | **More actions → Tag…** in the selection bar, or `L`. |
| Command palette | **Tag…** |
| Conversation header | **Remove the tag …** next to a tag. |

The tag picker (**Tag with…**) lists your tags; type to filter. Picking a tag puts it on, or
takes it off if every chosen conversation already has it. The notice says **Tagged Clients** or
**Removed the tag Clients**, with **Undo**.

A tag goes on every message of the conversation. [Rules](../rules.md) can tag mail as it arrives.

## Find tagged mail

Click the tag in the sidebar, or search with `tag:` (also `label:`):

```text
tag:Clients is:unread
label:"To do" older_than:2w
```

A search started from a tag's list searches only that tag. See [Search](search.md).

## How tags are stored at the provider

Tags are saved at your mail provider, so they survive a reinstall and other devices can read
them. Each provider stores them differently:

| Provider | Stored as | Notes |
|---|---|---|
| Gmail and Google Workspace | A Gmail label with the tag's name | An existing label with the same name is reused; otherwise Postern creates it. The label also shows up as a folder in Postern and in Gmail. |
| Microsoft 365 and Outlook.com | An Outlook category with the tag's name | Categories that you set in Outlook map to a Postern tag only if a tag with that name exists. |
| IMAP (iCloud, Yahoo, Fastmail over IMAP, other servers) | An IMAP keyword `$MC_` plus the tag's short form, for example `$MC_clients` | A keyword of this form found on a message creates the tag in Postern. |
| JMAP (Fastmail) | A keyword, as for IMAP | Tags made with an earlier version as a JMAP mailbox stay mailboxes. |

The short form is the tag name in lower case, with letters and digits kept and spaces, dots,
slashes and underscores turned into `-` ("To do" becomes `to-do`). It is fixed when the tag is
created and does not change when you rename the tag. (The `$MC_` prefix comes from Postern's
former name, MailClient.)

Some IMAP servers do not allow custom keywords. On those, the tag is not saved at the provider.

Other mail programs show Gmail labels and Outlook categories, but usually not IMAP keywords.

## Tags and offline devices

You can tag while your device is offline. The desktop and phone apps apply the tag at the
provider themselves, and a new tag is created on the Hub when it is reachable again.
