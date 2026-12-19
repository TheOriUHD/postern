# Mac app parity with the web app (mail, outside Settings)

Every mail feature the web app (`apps/web`) has, and where the Mac app stands. Settings, Rules
and Hub administration are tracked by the Settings work and are not listed here.

**Seen** means it was exercised against a local development Hub with `devmail`. Each one was
run through the app's own code paths (the debug script runner `POSTERN_DEV_SCRIPT` or a
screenshot), and the result was checked in the list, in the Hub, or in the raw message on the
devmail IMAP server. **Built** means it is implemented and compiles, but it was not driven by
hand or by script. That mostly applies to pointer gestures (drag, swipe, hover, Quick Look
clicks), which the script runner cannot perform.

**UI test** in the notes names the `PosternUITests` test that drives a Built feature for real
(pointer, keys, menus) against the dev Hub (`scripts/ui-test.sh`). Those tests compile and are
written, but have not run yet: they need an unlocked Mac with working code signing. A feature
moves to Seen when its test has passed.

**Missing: none.** The last section lists what the engine API cannot do, and what the app does
instead.

## Lists and navigation

| Feature | Status | Notes |
|---|---|---|
| Inbox, Starred, Snoozed, Follow-Ups, Screener, Sent, Archive, All Mail, Junk, Trash | Seen | Sidebar with unread badges |
| Drafts list (local, from `/drafts`) | Seen | Sidebar row with count; open, discard |
| Scheduled / outbox list (send later, undo window) | Built | Send Now, Stop and Edit; the row only appears when something is pending |
| Spaces with unread counts (`/counts?space=`) | Seen | |
| Mailboxes in their colours, folder tree, folder unread counts | Seen | |
| Tags list with counts; new tag from the sidebar | Seen | |
| Split Inbox tabs | Built | Shown when the account uses Split Inbox |
| Pinned section at the top of the Inbox | Seen | Pin moved the conversation to the top |
| Paging, live updates from the WebSocket | Seen | |
| List density (compact / standard / comfortable), sender pictures on/off | Seen | View menu; default standard (one snippet line) |
| Mailbox colour marker, unread dot and weight, count, VIP, Draft, attachment, tag chips | Seen | |
| Empty states and loading skeletons | Seen | |
| Multiple windows and tabs, restored on relaunch | Seen (restore) / Built (tabs) | `WindowGroup`; ⌘T opens the place in a tab; the place is saved per window. UI test: `testTabsAndNewViewerWindow` |

## Search

| Feature | Status | Notes |
|---|---|---|
| Search with operators, scoped to the current list, or All Mail | Seen | Scope bar "Inbox / All Mail" |
| Suggestions from `/search/suggest` (operators, contacts), completing the last token | Built | |
| Match highlighting in rows | Seen | |

## Conversation actions

These are optimistic, with undo in the toast, in Edit ▸ Undo and with `z`. The list updates at
once, and the change is reverted if the Hub refuses it.

| Feature | Status | Notes |
|---|---|---|
| Archive, then Undo | Seen | Thread left the list and came back |
| Move to Trash, Junk / Not Junk, Move to Inbox | Seen (Junk) / Built (others) | |
| Delete forever (Trash, Junk) with confirmation | Built | UI test: `testDeleteForeverAsks` |
| Mark read / unread, star, pin, mute (mute archives) | Seen | |
| Snooze (presets, typed time "tomorrow 9am", date picker), unsnooze | Seen | Appeared in Snoozed |
| Follow-up reminder (presets, custom), remove | Seen | Appeared in Follow-Ups |
| Move to folder (filterable picker, toolbar menu) | Built | Recent folders first, every mailbox (other mailboxes copy the mail there), New Folder… in both. The toolbar button is in the customise palette, not the default set |
| Tags: add/remove, create and apply | Seen | IMAP keyword `$mc_clients` set on the message |
| Bulk actions on a multi-selection (⇧/⌘-click, Select All) | Seen | Multi-selection pane with actions |
| Mark unread from here, trash one message, VIP, block sender (confirmation) | Built | Per-message menu. UI test: `testScreenerVipAndBlock` |
| Unsubscribe and archive (confirmation; opens an http unsubscribe page when the method is url) | Built | UI test: `testUnsubscribeAsksAndCancels` |
| Screener: allow or screen out | Built | Banner in the conversation. UI test: `testScreenerVipAndBlock` |
| Calendar invite card with Going / Maybe / Can't Go | Built | UI test: `testInviteRSVP` |
| Swipe actions from the account's swipe settings | Built | UI test: `testSwipeLeftArchives` |
| Drag conversations onto folders, tags, Inbox, Archive, Trash, Junk, Snoozed, Starred | Built | Drop targets highlight. UI test: `testDragConversationOntoSidebarArchive` |
| Folder management: new folder/subfolder, rename, move (sheet or drag onto a folder/mailbox), colour, favorites section, hide/show hidden, delete with confirmation | Built | Sidebar context menus (FolderManagement.swift); cross-mailbox moves copy via the Hub. Not yet driven by a UI test |
| Context menus on rows, messages, attachments, sidebar | Built | UI test: `testContextMenuArchiveAndUndo`, `testAttachmentQuickLookSaveAndDragOut` |

## Reading

| Feature | Status | Notes |
|---|---|---|
| Conversation view, folded history ("N earlier messages") | Seen | |
| Header: mailbox and tag chips (remove on hover), snoozed / follow-up / muted / pinned chips | Seen | |
| Per-message hover bar: Reply, Reply All, Forward, More | Built | Also VoiceOver actions on the message header. UI test: `testHoverBarAndVoiceOverActions` |
| Remote pictures: Load Pictures, Always from sender, Always from domain | Built | The account's setting (block / known senders / always) applies to open messages when it changes; "Always" reloads that sender's other messages. UI test: `testPicturesBannerAndAlwaysLoad` |
| Pictures that are not loaded show as a quiet box with their alt text | Seen | Pictures that fail to load (blocked by the sender's server, offline) now become the same box instead of a broken frame. Unit tests: `BlockedImageTests` |
| Designed mail on a light card with soft edges in dark mode, plus a per-message "Show in Dark" toggle and a View menu default | Seen (card) / Built (toggle) | UI test: `testDarkToggleOnDesignedMail` |
| Security warnings, trackers-blocked note | Built | |
| Attachments: thumbnails (`?thumb=`), Quick Look, Open, Save to Downloads, Save As, Save All, drag to Finder, Copy | Seen (strip and thumbnail) / Built (actions) | UI test: `testAttachmentQuickLookSaveAndDragOut` |
| View source, Save as .eml, Copy | Built | View ▸ Message Source (⌥⌘U). UI test: `testPrintAndSourceAndDarkToggle` |
| Print conversation | Built | ⌘P; prints the text only, so nothing remote loads. UI test: `testPrintAndSourceAndDarkToggle` |

## Writing

| Feature | Status | Notes |
|---|---|---|
| New message in its own window (⌘N) | Seen | |
| Inline reply under the conversation, pop out to a window | Seen | |
| Reply, Reply All, Forward with the Hub's quote and headers (In-Reply-To, References) | Seen | Checked in the raw message on devmail |
| Rich text: bold, italic, underline, strike, lists, quote level, links, clear formatting; Format menu | Built | `NSTextView`; the HTML is the draft layout the web app writes |
| Format bar (style: body / heading / subheading, B I U S, text colour, lists, quote, link, clear), hidden until shown | Built | "Aa" in the toolbar or Format ▸ Show Format Bar (⇧⌘T), remembered. Headings and colours are written as `<h2>`/`<h3>` and `<span style="color:#hex">`. Unit tests: `RichTextStyleExportTests`. UI test: `testAutocompleteFormatBarAndSend` |
| Native spell check | Built | |
| Recipients as tokens with contact autocomplete (`/contacts`); Cc / Bcc | Seen (tokens) / Built (autocomplete) | UI test: `testAutocompleteFormatBarAndSend` |
| From: identities; Smart From suggestion; signature swap | Seen (From) / Built (rest) | Signature picker in the From row (None, each identity's signature, "Edited" after a hand change). UI test: `testSignaturePicker` |
| Attach files (button, menu, drag, paste); inline images | Seen (files) | The MIME parts were checked on devmail. Files sit in a tray under the header (count, total size, picture previews, remove on hover). UI test: `testPasteImageShowsTheTray` |
| Autosave (1.2 s), 409 conflict "Keep mine / Use other", recreate after 404 | Seen (autosave) / Built (conflict) | UI test: `testDraftChangedOnAnotherDeviceShowsTheConflict` |
| Send with undo (account's undo-send seconds): Undo reopens the draft | Seen | The message never reached devmail |
| Send later (presets and custom), Remind me if nobody replies | Built | UI test: `testSendLaterAndRemindMenus`, `testRemindMeFromTheConversation` |
| Checks before sending: no recipient, invalid address, failed upload, "attached" with nothing attached, no subject | Built | |
| Templates (`;shortcut` + Tab) | Built | UI test: `testTemplateShortcut` |
| Discard with undo | Built | |

## Keyboard and commands

| Feature | Status | Notes |
|---|---|---|
| Single-key shortcuts and g-sequences, with the account's custom keys, and "off" | Seen (as actions) / Built (key monitor) | j k o u / e # ! s h H p m v l I U z r a f c, g i/s/z/t/d/e/a/,. UI test: `testSingleKeysAndGoSequences` |
| Command palette ⌘K (actions, places, tags, search) | Seen | |
| Keyboard shortcut help (?, ⌘/) | Built | |
| Menu bar: File, Edit (Undo names the action), View, Mailbox, Message, Format | Built | Apple Mail's key equivalents |
| Toolbar customisation | Built | View ▸ Customize Toolbar. The default set is Apple Mail's: New Message; Archive, Trash, Junk; Reply, Reply All, Forward; Star; More. Move, Tag, Snooze, Read, Pin, Mute, Palette and Get Mail are in the palette. UI test: `testToolbarCustomisationSheetOpens`, `testDefaultToolbarIsTheShortSet` |

## On the Mac

The web app's browser notifications, `mailto:` handler and device approval, as a Mac app does them.

| Feature | Status | Notes |
|---|---|---|
| Notifications for new mail: the Hub decides whether (notify mode, VIPs, quiet hours, mailbox and rule settings); the app decides how | Built | A system notification when no Postern window is in front and this device's notifications are on (sound per the device setting); an in-app notice with Open otherwise. Grouped by conversation; the mailbox shows when there are several. UI test: `testNewMailWhileInFrontIsAToastThatOpensIt` |
| Notification actions: Archive, Mark as Read, Reply (typed in the notification), and a click opens the conversation | Built | The conversation is found by Message-ID (`/threads/lookup`), since thread ids differ per device |
| Dock badge: unread in Inbox, or off | Built | Settings ▸ This Mac |
| Menu bar extra: unread count, the newest unread mail, New Message, Get New Mail | Built | Off by default; Settings ▸ This Mac. UI test: `testMenuBarExtra` |
| Quick compose from any app with a global shortcut | Built | Off by default; ⌃⌥⌘N, changeable in Settings ▸ This Mac |
| `mailto:` links open a filled New Message; "Make Postern the default mail app" | Built | Unit tests: `MailtoTests`. UI test: `testMailtoOpensAFilledMessage` |
| Sign-in approval for a new device, shown wherever you are (its own window, or a notification) | Built | Deny is the default key; asks for the password when the Hub wants it. UI test: `testSignInRequestIsAskedAnywhere` |
| Handoff of the open conversation to another Mac | Built | Carries the Message-ID; the other Mac finds the conversation itself |
| Share extension (share a page or file into a new message) | Next | Needs an app group and a shared keychain item |
| VoiceOver: labelled rows (unread, sender, subject, date, starred, files), message headers with Reply / Forward actions, attachments with Quick Look / Save actions | Built | Accessibility identifiers on the parts the UI tests drive |

## What the engine and Hub API cannot do, and what the app does instead

- **Message headers on their own.** There is no `/messages/{id}/headers`. The app shows the
  full source from `/messages/{id}/raw` instead.
- **Send-with-draft in one call.** The engine's send takes only
  `{sendAt, undoSeconds, followUpAt}`, so the app saves the draft with `PUT /drafts/{id}`
  first, then sends.
- **Empty Trash / Junk in one step.** There is no bulk endpoint. `thread.delete` works per
  thread and only in Trash or Junk, so the app offers Delete Forever on a selection
  (Select All, then Delete).
- **Uploads while the Hub is offline.** Uploads go through the Hub (503 offline). The
  attachment shows as failed with Retry.
- **Unsubscribe by mail (`mailto:` method).** The engine sends it itself and returns the method.
  The app only opens `http(s)` pages and never composes the unsubscribe mail.
