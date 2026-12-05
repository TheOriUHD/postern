---
description: Every keyboard shortcut of the Postern web app, how to change or turn them off, and the command palette.
sidebar: Keyboard shortcuts
---

# Keyboard shortcuts and command palette

Postern can be used entirely from the keyboard. This page lists every shortcut of the web app,
explains how to change them, and describes the command palette. The desktop app has the same
shortcuts plus its menus; see [Desktop app](../apps/desktop.md) for the menu shortcuts.

Press `?` anywhere to see all shortcuts in the app, in your own key bindings.

## How to read the keys

- `⌘` on macOS, `Ctrl` on Windows and Linux. The tables write this as `⌘/Ctrl`.
- `G` then `I` means: press `G`, let go, then press `I` within about a second.
- Letters are shown in capitals but typed without Shift, unless the table says `Shift`.
- `#`, `!` and `?` are the characters, however your keyboard layout types them.

Shortcuts work when you are not typing in a text field. The ones marked "anywhere" also work
while typing.

## Navigation

| Action | Keys |
|---|---|
| Next conversation | `J` |
| Previous conversation | `K` |
| Open conversation | `O` |
| Open the highlighted conversation | `Enter` (fixed) |
| Back to list | `U` |
| Search | `/` |
| Select conversation | `X` |
| Select all | `⌘/Ctrl+A` |
| Clear the selection, then close the conversation | `Esc` (fixed) |

## Conversation

These act on the selected conversations, or else on the open one, or else on the one under the
keyboard cursor.

| Action | Keys |
|---|---|
| Archive | `E` |
| Move to Trash | `#` |
| Report spam | `!` |
| Star or unstar | `S` |
| Snooze | `H` |
| Set a follow-up | `Shift+H` |
| Pin or unpin | `P` |
| Mute | `M` |
| Move to folder | `V` |
| Tag | `L` |
| Mark as read | `Shift+I` |
| Mark as unread | `Shift+U` |
| Undo the last action | `Z` or `⌘/Ctrl+Z` |

Undo works for 60 seconds after an action and goes back up to 20 steps. It says what it undid
(**Undone: Archived**) or **Nothing to undo**.

## Compose

| Action | Keys |
|---|---|
| Reply | `R` |
| Reply all | `A` |
| Forward | `F` |
| New message | `C` |
| Send | `⌘/Ctrl+Enter` (anywhere), or `Enter` if you chose it |

The Send key follows **Settings → Reading & sending → Send with** and cannot be changed in the
shortcut settings. Inside the composer:

| Action | Keys |
|---|---|
| Bold, italic, underline | `⌘/Ctrl+B`, `⌘/Ctrl+I`, `⌘/Ctrl+U` |
| Insert a template | `;` and its shortcut, then `Tab` or `Enter` |
| Close and keep as draft | `Esc` |

## Go to

| Action | Keys |
|---|---|
| Go to Inbox | `G` then `I` |
| Go to Starred | `G` then `S` |
| Go to Snoozed | `G` then `Z` |
| Go to Sent | `G` then `T` |
| Go to Drafts | `G` then `D` |
| Go to Archive | `G` then `E` |
| Go to All mail | `G` then `A` |
| Open settings | `G` then `,` |

## App

| Action | Keys |
|---|---|
| Command palette | `⌘/Ctrl+K` (anywhere) |
| Keyboard shortcuts | `?` |
| Show or hide the sidebar | `⌘/Ctrl+.` or `⌘/Ctrl+\` |

## In lists and pickers

- In the search box: arrow keys move through suggestions, `Tab` completes one, `Enter` searches.
- In the snooze, send-later and follow-up picker: arrow keys pick a preset, `Enter` takes it or
  the time you typed.
- In the folder and tag pickers: type to filter, arrow keys and `Enter` to choose.

## Change shortcuts

Open **Settings → Keyboard shortcuts**. Every action is listed with its keys and three buttons:

| Button | What it does |
|---|---|
| **Change** | Records new keys. Press a key or a combination; for a two-key sequence press a second key within about a second. `Esc` or a click elsewhere cancels. |
| **Remove** | Leaves the action without a shortcut. |
| **Reset** | Goes back to the default keys (only shown after a change). |

Keys that another action already uses are refused: **is used by "Archive". Press other keys, or
Esc to cancel.** A key that starts a sequence (such as `G`) cannot also be a shortcut of its own.
`Enter` and `Esc` are fixed (**Always this key.**). If two actions still share keys from an older
version, the list says **Also used by "…": only one of them works. Change one.**

Your shortcuts are saved in your account and apply on every device.

## Turn off single-key shortcuts

**Settings → Keyboard shortcuts → Single-key shortcuts** turns off every shortcut without `⌘` or
`Ctrl`. Use it with a screen reader or keyboard tools that use the same keys. Shortcuts with `⌘`
or `Ctrl` (the command palette, select all, the sidebar, Send) keep working.

## Command palette

Press `⌘/Ctrl+K` to open the command palette (**Type a command or search…**). Type a few letters
of any word in a command; every word you type must appear. `Enter` runs the highlighted command,
`Esc` closes the palette. Each command shows its shortcut, if it has one.

The palette holds:

| Group | Commands |
|---|---|
| **Conversation** | Archive, Move to Trash, Report spam, Star or unstar, Snooze…, Set a follow-up…, Pin or unpin, Mute, Move to folder…, Tag…, Mark as read, Mark as unread, Select conversation, Select all, Clear selection, Undo the last action |
| **Compose** | New message, New message from you@example.com (one per address), Reply, Reply all, Forward |
| **Navigation** | Next conversation, Previous conversation, Open conversation, Back to list, Search mail |
| **Go to** | Go to Inbox, Starred, Snoozed, Follow-ups, Screener, Drafts, Scheduled, Sent, All mail, Archive, Spam, Trash; Inbox of you@example.com (one per mailbox); Open settings; Settings: Notifications (one per settings section) |
| **Folders** | Every folder, by path |
| **Tags** | Every tag |
| **Spaces** | Show all mailboxes, Switch to Work (one per Space) |
| **App** | Theme: dark, Theme: light, Theme: match system, Density: compact or comfortable, Reading pane: right, bottom or off, Show or hide the sidebar, Keyboard shortcuts, Add a mailbox…, Connect a device…, Sign out, and in the desktop app Desktop app options… |

Conversation commands are offered only where a conversation list is on screen.
When you type, the palette also offers **Search mail for "what you typed"**.
