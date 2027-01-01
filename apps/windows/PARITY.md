# Windows app parity checklist

This file lists everything the Postern web app (apps/web) can do. The native Windows app (WinUI 3, apps/windows) must do all of it. The Windows app is a front end on the local engine's HTTP API, which is the same API the web app uses (packages/protocol/src/index.ts, packages/core/src/api.ts, packages/core/src/outbox.ts). The engine runs in "engine" mode (`HubInfo.mode === "engine"`).

Legend:

- `[x]` done and verified in the running Windows app
- `[~]` built, but not yet verified in the running app (or only partly done)
- `[ ]` missing
- `[-]` not possible with the engine API (the reason is on the line)

Line format: `- [ ] <capability> — <web source file(s)> — <API endpoint or command type it uses>`

Notes that apply to every item:

- API base is `/api/v1`. Every non-GET request carries the header `X-MC-Client: desktop`. Apps authenticate with a Bearer token, not the `mc_session` cookie.
- All mail actions go through `POST /commands {commands:[{id,type,...}]}` (batched, 30 ms delay, max 100, retry backoff 2 s doubling to 60 s, persisted queue, rollback on rejection). The engine serves mail-core routes itself. Entity routes (identities, spaces, tags, splits, templates, drafts, outbox, uploads, marks, senders, rules, settings, devices, account, admin, alerts, ai) are proxied to the Hub, with an offline fallback for entity writes only.
- Paths in "web source" are relative to apps/web/src (features/...) or packages/core/src (core:...).
- "client-side" means the behaviour needs no API call.

## Status summary (2026-12-06, phase 3)

| Section | [x] | [~] | [ ] | [-] |
|---|---|---|---|---|
| 1. Mail list and navigation | 46 | 47 | 0 | 0 |
| 2. Thread and message actions | 61 | 33 | 1 | 0 |
| 3. Selection, bulk, undo | 18 | 16 | 0 | 0 |
| 4. Compose | 29 | 58 | 0 | 0 |
| 5. Search | 7 | 33 | 0 | 0 |
| 6. Palette and shortcuts | 8 | 57 | 0 | 0 |
| 7. Settings | 24 | 159 | 4 | 1 |
| 8. Notifications and everything else | 21 | 34 | 1 | 8 |
| **Total (666)** | **212** | **439** | **6** | **9** |

How the markers were checked:

- `[x]` means the item ran in the real app against the local dev Hub. Either a FlaUI UI test
  covered it (tests/Postern.UiTests), or a screenshot of it was reviewed in light and dark.
- Most `[~]` items are settings flows and editor details. They are built and compile, but
  no test has run them yet.
- All 5 remaining `[ ]` items have no UI in the web app either. They are defined in the API or
  the protocol but unused:
  - `message.flag` and `folder.markAllRead`
  - the space icon
  - the cache days and app lock device settings
  - contacts

## 1. Mail list and navigation

### 1.1 Views and sidebar

- [x] Inbox view — features/mail/Sidebar.tsx, core:views.ts — GET /threads?view=inbox — every UI test
- [x] Starred view — features/mail/Sidebar.tsx — GET /threads?view=starred — g s (MailActionTests.KeyboardShortcuts)
- [~] Snoozed view — features/mail/Sidebar.tsx — GET /threads?view=snoozed — listed in the sidebar; not opened in a test
- [x] Follow-ups view — features/mail/Sidebar.tsx — GET /threads?view=followups — screenshot followups-list-* with its empty state
- [x] Screener view, shown only when the Screener setting is on — features/mail/Sidebar.tsx — GET /threads?view=screener — appears when the setting is on (MailActionTests.Screener)
- [x] Drafts view (count = number of drafts) — features/mail/DraftsList.tsx — GET /drafts — "Drafts 18" in the sidebar, list header "18 drafts" (drafts-list-*)
- [x] Scheduled view, shown only when scheduled or failed outbox items exist (count = failed, else scheduled) — features/mail/ScheduledList.tsx — GET /outbox — MailActionTests.DraftsAndScheduled
- [x] Sent view — features/mail/Sidebar.tsx — GET /threads?view=sent — palette "Go to Sent" (KeyboardShortcuts)
- [~] All mail view — features/mail/Sidebar.tsx — GET /threads?view=all — listed; not opened in a test
- [~] Archive view — features/mail/Sidebar.tsx — GET /threads?view=archive — listed; not opened in a test
- [~] Spam view (no unread count) — features/mail/Sidebar.tsx — GET /threads?view=spam — listed without a count; not opened in a test
- [~] Trash view (no unread count) — features/mail/Sidebar.tsx — GET /threads?view=trash — listed without a count; not opened in a test
- [~] Per-mailbox inbox link (`?mailbox=<id>`) with unread badge — features/mail/Sidebar.tsx — GET /threads?view=inbox&mailbox= — mailbox entry with its unread count seen in every screenshot; opening it not UI-tested
- [~] Custom folder view per folder — features/mail/Sidebar.tsx — GET /threads?view=folder&folder=<id> (see core:views.ts) — folders listed under each mailbox; used as move and drop targets, the folder list itself not opened in a test
- [~] Tag view per tag — features/mail/Sidebar.tsx — GET /threads?view=tag&tag=<id> — tags listed with colour dots; a tag list not opened in a test
- [x] Unread counts for inbox, starred, snoozed, follow-ups, screener, and for folders and tags (not spam, drafts, trash) — features/mail/Sidebar.tsx, core:counts.ts — GET /counts?space&mailbox, plus client-side deltas from optimistic commands — Inbox, mailbox and folder counts in every screenshot; none for Spam, Trash; Drafts shows its item count
- [x] Brand header with the Hub name — features/mail/Sidebar.tsx — GET /info — in the sidebar footer ("Dev Hub · 127.0.0.1")
- [x] New message button in the sidebar — features/mail/Sidebar.tsx — client-side (opens composer) — ComposeTests
- [~] Space switcher menu: "All mailboxes", each space, "Edit spaces…" — features/mail/Sidebar.tsx — GET /spaces, client-side filter via `space` query parameter — spaces are sidebar entries (and palette "Switch to …", "Show all mailboxes"); no switcher menu or "Edit spaces…" entry
- [x] Favorites group (folders with `favorite`) — features/mail/Sidebar.tsx — GET /folders, GET /folder-prefs — folders marked favorite listed after the views with path · address as tooltip; opens the folder (MailActionTests.List_FavoritesAddMailboxAndRuleQueueLink, sidebar-favorites-light)
- [x] A small window gives way, never the mail: under 1100 the sidebar is a rail of icons (the menu button opens it over the list), under 840 (or a low window with the message below the list) a conversation opens in the list's place with Back, Esc and Alt+Left, search filters stay on one line — features/mail responsive layout — client-side, the stored settings stay — MailActionTests.List_NarrowWindowGivesTheMailTheRoom
- [x] Mailboxes group with a "+" button that opens the add-mailbox dialog — features/mail/Sidebar.tsx — GET /mailboxes — "+" (Add a mailbox) opens the add-mailbox dialog over the mail window (List_FavoritesAddMailboxAndRuleQueueLink, sidebar-add-mailbox-light)
- [~] Per-mailbox collapsible section; open state stored per mailbox (web uses localStorage `mc-mb-open-{id}`) — features/mail/Sidebar.tsx — client-side — chevron per mailbox; open state kept for the session only
- [x] Per-mailbox colour tab — features/mail/Sidebar.tsx — GET /mailboxes (`color`) — colour dot per mailbox and colour spine per row (screenshots)
- [~] Mailbox health badges: Reconnect (auth_error), download progress ring (backfilling or connecting), warning (degraded), Paused — features/mail/Sidebar.tsx — GET /mailboxes (`status`, `progress`, `paused`), engine.status over WebSocket — built from mailbox status; the dev mailboxes are always healthy, so not seen
- [~] System folders listed first (minus inbox and hidden), then custom folder tree built by `buildTree` (children under parent, ordered by sort order then name) — features/mail/Sidebar.tsx — GET /folders — system folders (each followed by the folders inside it), then the custom tree (FolderModelTests.SidebarOrder_*)
- [~] "Add your first mailbox" button when there are no mailboxes — features/mail/Sidebar.tsx — client-side — onboarding page when there are no mailboxes; not UI-tested (the dev account has mailboxes)
- [x] Tags group with colour dot and unread count — features/mail/Sidebar.tsx — GET /tags — screenshots
- [~] Hub link status line: "Hub offline · n changes waiting", "Syncing…" — features/mail/Sidebar.tsx — engine.status over WebSocket, `Outbox.pendingCount` — connection bar above the list; not shown in tests (Hub always reachable)
- [x] Mailbox that needs attention: a mark that explains the problem on click, with a button to fix it — features/mail/Sidebar.tsx — GET /mailboxes (status, statusMessage) — degraded and auth_error, flyout with "Sign in again" or the mailbox settings (light)
- [x] Conversation colors: row tint, Color submenu, rule action (capability `threadColor`) — features/mail/ThreadRow.tsx, settings/RuleEditor.tsx — thread.color — ThreadColorTests (Core tests), light and dark
- [x] "Rule mail needs you" link to the rule sending queue — features/mail/Sidebar.tsx — GET /rules/queue — "Rule mail needs you, N" above the account, opens Settings → rule sending queue (List_FavoritesAddMailboxAndRuleQueueLink with --dev-rule-attention)
- [x] Sidebar footer with avatar, user name and status line, plus a settings button — features/mail/Sidebar.tsx — GET /auth/session — name, Hub and settings button (screenshots)
- [~] Footer status text: "Offline. Changes are sent when you're back.", "n mailbox(es) need you to sign in again", "n mailbox(es) have trouble getting mail", "Downloading mail, pct% done", "Connecting…", "No mailboxes yet", "Up to date" — features/mail/Sidebar.tsx (`footerStatus`) — GET /mailboxes, WebSocket engine.status — a connection bar instead of the footer texts
- [~] Show or hide the sidebar — features/shell/Shell.tsx, lib/shortcuts.ts (mod+.) — client-side — Ctrl+. and the palette; not UI-tested
- [~] Resizable layout with reading pane right, bottom or off — features/shell/Shell.tsx — client-side, setting `readingPane` — Right, bottom and off verified (IntegrationTests.ReadingPane_BottomAndOff, light and dark); the split is not draggable yet.

### 1.2 List header

- [x] List title and subtitle ("n unread", "n conversations", "n results", "n+ results" for search) — features/mail/ThreadList.tsx — GET /counts, GET /threads — "Inbox · 11 unread", "Drafts · 18 drafts" (screenshots); search counts by code
- [x] Refresh button: checks for new mail (spinner after 300 ms, error "Couldn't check for new mail.") — features/mail/ThreadList.tsx, core:client.ts (`checkMail`, `refresh`) — POST /mailboxes/check {mailboxId?} — clicked by every test that waits for new mail
- [x] Select menu in the header (Select the first 10/25/50/100, Select visible, Select all) — features/mail/ThreadList.tsx — client-side, GET /threads pages — the select button (far right of the list header) opens a MenuFlyout; "the first n" and "all" load more pages first (up to 20 / 100 pages, spinner in the button meanwhile); paging and row ranges in Core ListModel (LoadUntil, IndexRanges, FullyVisible tests); verified in MultiSelect and List_ShiftXExtendsTheSelectionAndSelectAll (select-menu, select-menu-first, select-first-10)
- [~] Failed-sends banner "n message couldn't be sent. Review" linking to Scheduled — features/mail/ThreadList.tsx — GET /outbox — "Review" banner; no failed send in the tests
- [x] Mailbox filter chip "Only {email}" with clear — features/mail/ThreadList.tsx — client-side, `mailbox` query parameter — "Only {email}" chip from the spectrum or a sidebar mailbox, clears with one click (List_MailboxFilterChipAndUnreadSpectrum, list-filter-chip-*)
- [x] Unread spectrum by mailbox (inbox, no split, more than one mailbox) — features/mail/ThreadList.tsx — GET /counts — bands weighted by unread (min 4 %), legend names from ListModel.SpectrumNames, click filters (List_MailboxFilterChipAndUnreadSpectrum, list-spectrum-*; Core ListAndHighlightTests)
- [~] Split tabs: "Everything" plus enabled splits with unread counts, edge fades when scrolling; shown when the Split inbox setting is on and the view is inbox — features/mail/SplitTabs.tsx — GET /splits, GET /threads?split=<id> — SelectorBar tabs with unread counts from GET /counts, shown when splitInbox is on in the inbox; built, not run in a UI test (the dev Hub has split inbox off).
- [~] "Search all mail instead" link when a scoped search or mailbox filter is active — features/mail/ThreadList.tsx — client-side

### 1.3 Rows

- [~] Row height 82 (comfortable) or 40 (compact), per the Density setting — features/mail/ThreadRow.tsx — client-side — Density setting (compact rows); not screenshot-checked
- [x] Row spine of mailbox colours — features/mail/ThreadRow.tsx — GET /threads (`mailboxIds`) — screenshots
- [~] Unread dot that becomes a checkbox on hover — features/mail/ThreadRow.tsx — client-side — unread dot seen; checkboxes come with Select mode, not on hover
- [~] Sender label: participant names, "me" for own messages, "A … B, C" form for more than two participants — features/mail/ThreadRow.tsx — GET /threads (`participants`) — names seen; the "A … B, C" and "me" forms not checked
- [x] Message count badge — features/mail/ThreadRow.tsx — GET /threads (`messageCount`) — "2" on a two-message conversation (MessageMenu screenshot)
- [~] VIP crown — features/mail/ThreadRow.tsx — GET /threads (`isVip`) — a "VIP" chip on the sender line, before the date (Segoe Fluent has no crown), also "VIP" in the row's accessible name; built, not seen (no VIP sender on the dev Hub)
- [~] "Draft" chip — features/mail/ThreadRow.tsx — GET /threads (`hasDraft`)
- [~] Pin icon — features/mail/ThreadRow.tsx — GET /threads (`pinned`)
- [~] Mute icon — features/mail/ThreadRow.tsx — GET /threads (`muted`)
- [~] Follow-up bell — features/mail/ThreadRow.tsx — GET /threads (`followUpAt`)
- [x] Attachment clip — features/mail/ThreadRow.tsx — GET /threads (`hasAttachments`) — invitation row (screenshots)
- [~] Star toggle — features/mail/ThreadRow.tsx — command thread.flag — star icon on starred rows; starring is by menu, s and the reader bar, not a click on the row
- [~] Time column: list date, or the snoozed-until time in the Snoozed view — features/mail/ThreadRow.tsx, core:util/dates.ts — GET /threads (`snoozedUntil`) — list dates seen; the snoozed-until time not checked
- [~] Subject, snippet, and up to 2 tag chips (comfortable density only) — features/mail/ThreadRow.tsx — GET /threads (`tagIds`) — subject and snippet seen; tag chips not screenshot-checked
- [x] Search-term highlighting in sender, subject and snippet — features/mail/ThreadRow.tsx, core:searchModel.ts (`searchTerms`, `highlightParts`) — client-side — TextHighlighters on sender, subject, snippet (List_SearchWordsAreMarked, search-highlight-*; Core SearchTerms/HighlightParts tests)
- [x] Hover quick actions after 120 ms (which also prefetches the thread): Archive, Trash, Mark read/unread, Snooze, Star — features/mail/ThreadRow.tsx — commands thread.archive, thread.trash, thread.markRead, thread.snooze, thread.flag; GET /threads/{id} — buttons show on pointer enter, fetch ahead after 120 ms (used when opened), each action works (List_QuickActionsUnderThePointerFetchAheadAndPinnedSections, list-hover-actions-light)
- [~] Swipe actions on touch, left and right per setting (Archive, Move to Trash, Mark read/unread, Star, Snooze, Nothing); long press selects — features/mail/ThreadRow.tsx, settings `swipeLeft` `swipeRight` — client-side, then the matching command — SwipeControl per row with the swipeLeft/swipeRight actions; Mark read verified with injected touch (IntegrationTests.Swipe_RunsTheConfiguredAction). Long press to select not done.
- [x] Section headers "Pinned" and "Everything else" (inbox only, when pinned threads exist) — features/mail/ThreadList.tsx — GET /threads (`sortKey` with pinned prefix) — pseudo rows kept by ThreadCollection, not selectable (List_QuickActionsUnderThePointerFetchAheadAndPinnedSections, list-pinned-sections-light)
- [x] Row context menu or equivalent for the actions in group 2 — features/mail/ThreadRow.tsx — see group 2 — MailActionTests.ContextMenu (archive, star, snooze, move, new tag)

### 1.4 Paging, loading and errors

- [~] Page size 50 (server max 200); load more when the viewport is within 15 rows of the end — core:threadCache.ts (`setViewport`) — GET /threads?cursor&limit — incremental loading (ISupportIncrementalLoading) by cursor
- [x] "Loading older conversations" indicator — features/mail/ThreadList.tsx — client-side — footer with progress ring (List_PagingIndicatorErrorAndTryAgain, list-loading-older-*)
- [x] Paging error "Couldn't load older conversations(.| while offline.)" with Try again — features/mail/ThreadList.tsx — GET /threads — both messages and Try again (List_PagingIndicatorErrorAndTryAgain with the dev-paging.txt hook, list-paging-error-*)
- [~] First-load error: "You're offline and nothing from this list is saved on this device yet." or "Couldn't load these conversations. {reason}", with Try again — features/mail/ThreadList.tsx — GET /threads — "Couldn't load this list" with the reason; no Try again button (Refresh does it)
- [~] Skeleton rows (9) while loading — features/mail/ThreadList.tsx — client-side — a progress ring instead of skeleton rows
- [x] Scroll anchoring so rows added above do not move the view; changing place resets the scroll and clears the selection — features/mail/ThreadList.tsx — client-side — KeepItemsInView when scrolled, KeepScrollOffset at the top; a new place scrolls to the top and clears the selection (List_ScrollAnchoringAndANewPlaceStartsAtTheTop)
- [x] Revalidate the list after sync changes, WebSocket hints and on resume — core:threadCache.ts, core:sync — GET /sync/changes, WebSocket /ws — every action test sees the list follow the engine's change feed
- [~] Cached list works offline (list served from the local engine store) — core:threadCache.ts — engine-local GET /threads — the list comes from the local engine; offline not tested
- [~] Ordering follows server `sortKey` — core:threadCache.ts — GET /threads

### 1.5 Empty states

- [~] No mailboxes: "Add a mailbox to get started" with button — features/mail/EmptyStates.tsx — client-side — onboarding page; not UI-tested
- [x] Syncing: progress bar and "Downloading your mail" — features/mail/EmptyStates.tsx — GET /mailboxes (`progress`) — progress bar and "{email} is N% done." (List_EmptyStatesDownloadingReconnectAndSplit with --dev-mailbox-status, empty-downloading-*)
- [x] Reconnect: "This mailbox needs you to sign in again" with Reconnect — features/mail/EmptyStates.tsx — GET /mailboxes (`status`) — with Reconnect, which opens Settings → Mailboxes (List_EmptyStatesDownloadingReconnectAndSplit, empty-reconnect-*)
- [~] Filtered: "Nothing here" with "Show all mailboxes" — features/mail/EmptyStates.tsx — client-side — "Nothing here" for a mailbox's inbox; no "Show all mailboxes" button
- [x] Split: "All caught up here" — features/mail/EmptyStates.tsx — client-side — "Nothing new in this section." (List_EmptyStatesDownloadingReconnectAndSplit, empty-split-*)
- [~] Inbox zero: "Nothing left to sort", "Your inbox is clear." or "Every inbox is clear, all {n} of them." — features/mail/EmptyStates.tsx — client-side — web wording; not screenshot-checked (the dev inbox is never empty)
- [~] Per-view empty texts: Starred "No starred conversations", Snoozed "Nothing snoozed", Follow-ups "No follow-ups", Screener "No new senders waiting", Sent "Nothing sent yet", Archive "Archive is empty", All "No mail yet", Spam "No spam", Trash "Trash is empty", Search "No results" plus "Nothing matches “q”.", Folder "This folder is empty", Tag "Nothing tagged yet", Drafts "No drafts", Scheduled "Nothing scheduled" — features/mail/EmptyStates.tsx — client-side — web titles and sentences for every view; Follow-ups verified (followups-list-*)
- [~] Welcome screen with no mailboxes: provider tiles (Google, Microsoft, iCloud, Other) and "Connect a device" — features/mail/Welcome.tsx — client-side — onboarding page with provider choices; not UI-tested

### 1.6 Drafts and Scheduled lists

- [x] Drafts list; a row opens the composer — features/mail/DraftsList.tsx — GET /drafts — MailActionTests.DraftsAndScheduled
- [x] Delete a draft from the list with a 6 s undo — features/mail/DraftsList.tsx — DELETE /drafts/{id} — MailActionTests.DraftsAndScheduled (Undo brings it back)
- [~] Scheduled list: failed items first, then scheduled by send time — features/mail/ScheduledList.tsx — GET /outbox — scheduled items listed and verified; failed-first order by code only
- [x] Per-row "Send now" or "Try again" — features/mail/ScheduledList.tsx — POST /outbox/{id}/send-now — Send now verified
- [x] Per-row "Stop and edit" or "Edit" (confirm for non-failed items); reopens the draft — features/mail/ScheduledList.tsx — POST /outbox/{id}/cancel — confirm, then the draft opens again (verified)
- [~] Owner note for device-owned items: "Sends from this device · Will be handed to your Hub when it's reachable" — features/mail/ScheduledList.tsx — GET /outbox (`owner`)

### 1.7 Reading pane and thread navigation

- [~] Empty reading pane "Pick a conversation" with key hints — features/mail/ReadingPane.tsx — client-side — "Select a conversation to read it", without key hints
- [x] Reading pane layout right, bottom or off (off opens the thread full width) — features/shell/Shell.tsx — client-side, setting `readingPane` — Verified (IntegrationTests.ReadingPane_BottomAndOff, screenshots reading-pane-bottom/off-*).
- [x] Position "{at} of {of}" (total from counts or "450+") with Newer/Older buttons; Older may load more rows — features/mail/ThreadToolbar.tsx — GET /counts, GET /threads — "1 of N", Newer/Older, Older at the end of a page loads the next one (MailActionTests.Reading_PositionNewerOlderAndTheNeighboursFetchedAhead; reader-position-*)
- [~] Back to list — features/mail/ThreadToolbar.tsx — client-side — Back button when the reading pane is off (verified); no back button in the right/bottom layouts.
- [x] Neighbour threads prefetched — features/mail/ReadingPane.tsx — GET /threads/{id} — the conversations above and below are fetched ahead; Older uses the prefetched one (Reading_PositionNewerOlderAndTheNeighboursFetchedAhead)
- [x] Focused row (cursor) is separate from the selection; j/k move it, Enter opens it — features/mail/ThreadList.tsx — client-side — j/k move, Enter and o open the focused row (KeyboardShortcuts)
- [~] "This conversation is gone" state when the thread is not found — features/mail/ReadingPane.tsx — GET /threads/{id} (404 not_found)
- [x] Load error banner with Try again — features/mail/ReadingPane.tsx — GET /threads/{id} — "Couldn't open this conversation. {reason}" with Try again (Debug hook "thread fail"; MailActionTests.Reading_ErrorSkeletonBodyErrorFitAndFold, reader-error-light/dark)
- [x] Window title `(n) Place · Postern` — app/App.tsx — client-side, from counts — DesktopRules.WindowTitle (Core tests); seen as "(11) Inbox · Postern" in UI runs.
- [x] After archive/trash/spam/move from an open thread, go to next, previous or the list per the "After archiving or deleting" setting; Undo reopens it — features/mail/actions.ts (`afterRemoval`) — client-side — next conversation opens; Undo reopens the archived one (ReaderBar)

### Fake-mail warnings, AI screening and column layout (contract docs/dev/private/scam-check-and-columns.md)

Verified against a dev Hub with `--dev-fake-scam` (the real Hub part was still being built): tests/Postern.UiTests/ScamAndColumnsTests.cs.

- [~] Risk mark in rows and columns ("Possible scam" / "Suspicious") — ThreadSummary.risk (scamCheck)
- [~] Warning banner with the real address, reasons, AI line, Move to Spam, This is safe with Undo — thread.markSafe
- [~] Dangerous mail: remote pictures off, every web link asks first — GET /messages/{id}/body?remote=block
- [~] Sender line emphasises senderDomain; quiet AI line for "legit"
- [~] AI settings: Anthropic / OpenAI / other; "Check new mail for scams" — PUT /ai/config, settings.aiScreening
- [~] Message menu "Check with AI" — POST /ai/check (aiScreening)
- [~] Column layout: sort, reorder, resize, choose and reset columns, narrow fallbacks, pane bottom/right/off — settings listLayout, listColumns (listColumns); widths in %LOCALAPPDATA%\Postern\columns.json
- [~] Column header: the unread dots' own column (hollow circle), the held header lifts and the others make room; divider between list and message with limits, double-click resets (desktop.json `division`) — built, not run with a pointer yet
- [-] "Above the message" (what stays while scrolling) — subject, sender and tracker line always stay on Windows; only the message scrolls
- [~] "Mail list: Rows / Columns" in Settings → Appearance and the command palette
- [~] Sent view shows who the message went to — ThreadSummary.sentTo

## 2. Thread and message actions

### 2.1 Thread toolbar

- [x] Archive (or "Move to Inbox" when in Trash or Spam) — features/mail/ThreadToolbar.tsx, features/mail/actions.ts — commands thread.archive, thread.moveToInbox; toasts "Archived" / "Archived {n} conversations" / "Moved to Inbox" — reader bar, menu, e (ReaderBar, ContextMenu, KeyboardShortcuts)
- [x] Move to Trash — features/mail/actions.ts — command thread.trash; toast "Moved to Trash" — reader bar and # with Undo
- [~] Delete forever (Trash or Spam only, confirm first, no undo) — features/mail/actions.ts — command thread.delete; toast "Deleted forever"
- [x] Report spam / Not spam — features/mail/actions.ts — command thread.spam {spam}; toast "Reported as spam" — Report spam with Undo (ReaderBar)
- [x] Snooze / "Change snooze" — features/mail/SnoozePicker.tsx — command thread.snooze {until}; toast "Snoozed until {when}" — preset and date picker, with Undo (ReaderBar, ContextMenu)
- [~] Unsnooze ("Unsnooze" in the thread header) — features/mail/actions.ts — command thread.snooze {until:null}; toast "Back in your Inbox"
- [x] Move to folder — features/mail/FolderPicker.tsx — command thread.move {folderId}; toast "Moved to {folder}" — reader bar and menu, Undo (ReaderBar, ContextMenu)
- [x] Tag toggle — features/mail/TagPicker.tsx — command thread.tag {tagId, add}; toasts "Tagged {tag}" / "Removed the tag {tag}" — new tag from the row menu, removed from More → Tags (ContextMenu)
- [x] Star / unstar (no toast) — features/mail/actions.ts — command thread.flag {flagged} — reader bar, menu, s

### 2.2 More menu

- [x] Mark as unread (and Mark as read) — features/mail/actions.ts — command thread.markRead {read}; toast "Marked as unread" — reader bar and Shift+U; Mark as read by code
- [x] Pin / Unpin; toasts "Pinned to the top of your Inbox" / "Unpinned" — features/mail/actions.ts — command thread.pin {pinned} — with Undo (ReaderBar)
- [x] Set / Change follow-up; toast "Follow-up set for {when}. You'll be reminded if nobody replies." — features/mail/FollowUpPicker.tsx — command thread.followUp {at} — More → Follow up → In 3 days (ReaderBar)
- [x] Remove follow-up; toast "Follow-up removed" — features/mail/actions.ts — command thread.followUp {at:null} — the chip removes it (ReaderBar)
- [x] Mute / Unmute; toasts "Muted. New replies skip your Inbox." (mute also archives) / "Unmuted" — features/mail/actions.ts — command thread.mute {muted} — with Undo (ReaderBar)
- [x] Not spam / Report spam entries — features/mail/ThreadToolbar.tsx — command thread.spam
- [~] Delete forever… — features/mail/ThreadToolbar.tsx — command thread.delete
- [~] Print conversation: expand all messages, then print — features/mail/ThreadToolbar.tsx — client-side (`window.print` in web; use WebView2 print or a print dialog on Windows) — WebView2 print; not UI-tested
- [x] Open in new window — features/mail/ThreadToolbar.tsx — client-side — the conversation in its own window (ComposeTests.ConversationWindow_ShowsTheWholeConversation)

### 2.3 Thread header

- [x] Subject — features/mail/ThreadView.tsx — GET /threads/{id}
- [~] Tag chips with remove button — features/mail/ThreadView.tsx — command thread.tag {add:false} — chips built; removal tested through More → Tags
- [~] "Snoozed until … / Unsnooze" chip — features/mail/ThreadView.tsx — command thread.snooze
- [x] "Follow-up … (remove)" chip — features/mail/ThreadView.tsx — command thread.followUp — screenshot reader-chips; the chip removes it
- [~] Muted chip — features/mail/ThreadView.tsx — command thread.mute
- [~] Unsubscribe chip, shown when a message has `listUnsubscribe`; dialog "Unsubscribe and archive" — features/mail/UnsubscribeChip.tsx — command thread.unsubscribe {threadId}; result `{method:"oneclick"|"url"|"mailto_sent", url?, to?}` (engine order: one-click, https page, email); archived only after it worked; toast "Unsubscribed. You shouldn't get more mail from this list." — chip seen on the newsletter (reader-images-*); the dialog not UI-tested
- [~] Unsubscribe with method url: open the URL in the system browser; toast "The sender's unsubscribe page is open in a new tab. Finish there." — features/mail/UnsubscribeChip.tsx — command thread.unsubscribe, then client-side open of `url`
- [~] Unsubscribe error toast "Couldn't unsubscribe. {reason}" — features/mail/UnsubscribeChip.tsx — command thread.unsubscribe
- [~] Unsubscribe with method mailto_sent: the engine sent the email; note "Unsubscribe email sent to {to}. Archived." — Core Settings/SubscriptionModel.cs UnsubscribeOutcome — unit-tested
- [~] Settings → Subscriptions (web: features/settings/Subscriptions.tsx; also "Subscriptions" in the navigation pane): GET /api/v1/subscriptions?days=30; search, All / Still subscribed / Unsubscribed, tick rows or all; Unsubscribe… (dialog: Unsubscribe and archive / Unsubscribe), Archive all (n), Block, each with Undo where it can be undone — SubscriptionsPage.cs — model unit-tested; built, not clicked through on Windows
- [x] AI "Summarize" button, shown when the Hub has capability `ai` and the AI buttons setting is on — features/mail/ThreadView.tsx — POST /ai/summarize — hidden without the capability or with the setting off; the request and its error ("Couldn't summarize this conversation. {reason}", Try again) verified against the dev Hub (no AI provider there, so no summary text) (MailActionTests.Reading_AiSummarize_OnlyWithTheCapabilityAndTheSetting, reader-ai-*)
- [x] Screener banner "{name} is writing to you for the first time." with Allow / Screen out; toasts "{email} can reach your Inbox" / "{email} is screened out" (Undo re-allows) — features/mail/ScreenerBanner.tsx — command sender.screen {email, decision} — Screen out, Undo lets them in (and back out of Spam) (MailActionTests.Screener, light and dark)

### 2.4 Message cards

- [~] Collapsed message row: avatar, name, snippet, date; click expands — features/mail/MessageCard.tsx — GET /threads/{id} — collapsed rows with name, snippet, date (screenshot); no avatar
- [~] Expanded header: avatar, name, VIP mark, email, "to {names} +n", mailbox via-dot — features/mail/MessageCard.tsx — GET /threads/{id} — name, address, To and date; no avatar, VIP mark or via-dot
- [x] Avatar from initials with a colour derived from the address — components/ui.tsx — client-side — initials and hsl colours from the address in the message header and the message list (List_Avatars, reader-avatars-*; Core Avatar tests)
- [~] Trackers-blocked tooltip (count of blocked trackers) — features/mail/MessageCard.tsx — GET /messages/{id}/body (`trackersBlocked`)
- [~] Reply button on each message — features/mail/MessageCard.tsx — client-side, opens composer with POST /compose/prefill — reply icon beside the date (screenshots); the menu entries are what was tested
- [x] Message menu: Reply — features/mail/MessageMenu.tsx — POST /compose/prefill {mode:"reply"} — MailActionTests.MessageMenu
- [x] Message menu: Reply all — features/mail/MessageMenu.tsx — POST /compose/prefill {mode:"replyAll"} — MailActionTests.MessageMenu
- [x] Message menu: Forward — features/mail/MessageMenu.tsx — POST /compose/prefill {mode:"forward"} — MailActionTests.MessageMenu
- [x] Message menu: Mark as unread (from here) — features/mail/MessageMenu.tsx — command message.markRead {messageIds, read:false} — MailActionTests.MessageMenu
- [~] Message menu: Copy sender address; toast "Address copied" — features/mail/MessageMenu.tsx — client-side (clipboard)
- [~] Message menu: Mark sender as VIP / Remove VIP; toasts "{email} is now a VIP" / "{email} is no longer a VIP" — features/mail/MessageMenu.tsx — command sender.vip
- [x] Message menu: View source (dialog with Try again on failure) — features/mail/MessageMenu.tsx — GET /messages/{id}/raw — MailActionTests.MessageMenu
- [~] Message menu: Print conversation — features/mail/MessageMenu.tsx — client-side
- [x] Message menu: Move this message to Trash; toast "Message moved to Trash" — features/mail/MessageMenu.tsx — command message.trash — MailActionTests.MessageMenu ("Message moved to Trash")
- [~] Message menu: Block {email} (hidden for own messages); toast "Blocked {email}. Their mail goes to Spam from now on." — features/mail/MessageMenu.tsx — command sender.block
- [x] Security warnings banner "Be careful with this message." (every warning except first_time_sender) — features/mail/MessageCard.tsx — GET /messages/{id} (`warnings`) — "Be careful with this message" seen (MessageMenu failure screenshot)
- [x] Remote-images banner "Images are hidden so the sender can't see when you read this." with "Load images" — features/mail/RemoteImagesBanner.tsx — GET /messages/{id}/body?remote=load — compact strip with Show images (reader-images-light/dark)
- [~] "Always load images from {sender}"; toast "Images from {email} will always load" — features/mail/RemoteImagesBanner.tsx — command sender.allowImages {email, allow} — link seen in the strip; not clicked in a test
- [~] "Always load from {domain}" (only for company domains, not free-mail domains); toast "{domain} will always load" — features/mail/RemoteImagesBanner.tsx — command sender.allowImages with email "@domain" — shown for a company domain (reader-images-*); not clicked in a test
- [x] Body loading skeleton — features/mail/MessageBody.tsx — client-side — three pulsing bars while the body loads (Debug hook "body delay"; Reading_ErrorSkeletonBodyErrorFitAndFold, reader-skeleton-light/dark)
- [x] Body error "This message's content isn't available from your mail provider." or "Couldn't load this message. {reason}" with Try again — features/mail/MessageBody.tsx — GET /messages/{id}/body — "Couldn't load this message." with Try again (Debug hook "body fail"; Reading_ErrorSkeletonBodyErrorFitAndFold, reader-body-error-light/dark); the unavailable wording by code
- [x] HTML body rendering of engine-sanitised HTML in an isolated surface (web: shadow root or sandboxed iframe; Windows: WebView2 with scripts off) — features/mail/MessageBody.tsx — GET /messages/{id}/body — WebView2 with scripts off (reader-images-*)
- [x] Plain-text body rendering when there is no HTML — features/mail/MessageBody.tsx — GET /messages/{id}/body — test messages (reader-open-*)
- [x] Dark mode adaptation of mail HTML, with a light "paper" tone for designed mail — features/mail/MessageBody.tsx — client-side — plain mail follows dark; the designed newsletter keeps its light paper (reader-images-dark)
- [~] Links open in the system browser; `mailto:` links open the composer (parsed by `parseMailto`: to, cc, bcc, subject, body) — features/mail/MessageBody.tsx, core:util/mailto.ts — client-side
- [x] Blocked images show a placeholder — features/mail/MessageBody.tsx — GET /messages/{id}/body?remote=block — alt text in place of the blocked logo (reader-images-*)
- [~] Quoted text folds behind a "…" toggle — features/mail/MailBody.tsx — client-side — same markers as the web ([data-quote], .gmail_quote, blockquote[type=cite], not when the quote comes first, e.g. a forward without a note); checkbox and CSS because scripts are off in the reader; Core test Build_HtmlFoldsQuotedHistoryWithoutScript; not seen on a quoted message yet
- [x] Width fit/zoom so wide mail fits the pane — features/mail/MessageBody.tsx — client-side — a 1400 px wide mail is zoomed to the pane width (host script; scripts in the mail stay off) (Reading_ErrorSkeletonBodyErrorFitAndFold, reader-fit-light/dark)
- [x] Fold of runs of 3 or more read, collapsed messages into "{n} earlier message(s)" (not when showAll) — features/mail/ThreadView.tsx — client-side — "3 earlier messages" in a five-message conversation; a click unfolds (Reading_ErrorSkeletonBodyErrorFitAndFold, reader-fold-light/dark)
- [~] Initial expansion: last message plus unread ones; all messages when the Conversation view setting is off — features/mail/ThreadView.tsx — client-side, setting `conversationView` — last message expanded (screenshots); the Conversation view setting not checked
- [~] Mark read on open per setting (immediately, after 2 seconds, never) — features/mail/ThreadView.tsx — command thread.markRead, setting `markReadOnOpen` — immediately (default) verified in ReaderBar; the delayed and never modes by code
- [x] Sending replies shown inline: "Sending your reply to {names}…" — features/mail/ThreadView.tsx — GET /outbox, client-side — "Sending your reply to Tess Tester…" until sent (MailActionTests.Reading_ReplyBarInlineReplyAndSending, reply-sending-light/dark)
- [x] Reply bar: "Reply…" or "Reply all…" per the Default reply setting, "Continue your draft…" if a thread draft exists, secondary Reply all/Reply and Forward buttons — features/mail/ReplyBar.tsx — GET /drafts, POST /compose/prefill — follows the setting when it changes elsewhere; continues the kept draft (Reading_ReplyBarInlineReplyAndSending, reply-bar-*)

### 2.5 Attachments

- [x] Attachment list header "{n} attachment(s) · about {size}" ("about" when `sizeEstimated`) — features/mail/Attachments.tsx — GET /threads/{id} — "2 attachments · 16 KB" verified (IntegrationTests.Attachments_ThumbnailsPreviewOpenAndSaveAll).
- [x] Inline attachments and calendar attachments (when an invite is shown) are hidden from the list — features/mail/Attachments.tsx — client-side — Inline parts and the invite .ics (when the invite card shows) are left out.
- [x] Image attachments shown as thumbnails in a grid; thumbnail size chosen by pixel density from 64, 128, 256, 512, 1024 — features/mail/Attachments.tsx — GET /attachments/{id}?thumb=<px> — 132 px tiles; the size asked for follows the screen's scale (IntegrationTests.Attachments_ThumbnailsPreviewOpenAndSaveAll, attachments-light/dark)
- [x] Non-image attachments shown as file rows — features/mail/Attachments.tsx — client-side — Tiles with type icon, name and size.
- [x] Preview lightbox for image/* and application/pdf (PDF in a frame) with a Download button — features/mail/AttachmentLightbox.tsx — GET /attachments/{id} — a click previews pictures and PDFs (pages rendered by Windows.Data.Pdf) with Open, Download and Close; other files open in their Windows app (Attachments_ThumbnailsPreviewOpenAndSaveAll, attachment-preview-*)
- [x] For other types: "This file can't be shown here. Download it to open it." — features/mail/AttachmentLightbox.tsx — client-side — shown when a preview can't be drawn (Debug hook "preview fail"; Attachments_ThumbnailsPreviewOpenAndSaveAll, attachment-preview-failed-*)
- [x] Download an attachment — features/mail/Attachments.tsx — GET /attachments/{id}?download=1 — Save as… (context menu) and Save all (folder dialog, verified saving 2 of 2); drag a tile out to Explorer. Dialogs use the Windows App SDK pickers (the old WinRT pickers fail when the app runs elevated).
- [x] "Open {name}" in the default app (desktop bridge `openAttachment`) — features/mail/Attachments.tsx, lib/desktop.ts — GET /attachments/{id}?download=1, then open the saved file — Open (in the preview, or a click on a file that has no preview): cached under %LOCALAPPDATA%\Postern\attachments (cleaned after 2 days) and launched; verified (.png opened in Paint).

### 2.6 Calendar invites

- [x] Invite card: date tile, summary, "Canceled" chip for method CANCEL, when-text (all-day aware, 12 h or 24 h), location, "n invited · n going · organized by" — features/mail/InviteCard.tsx — GET /messages/{id} (`invite`) — MailActionTests.Invite (invite-card-light/dark)
- [x] RSVP buttons Going / Maybe / Can't go, shown for method REQUEST when not canceled, with the pressed state from `myStatus` — features/mail/InviteCard.tsx — command invite.respond {messageId, response: accepted|tentative|declined} — Maybe answered and stays pressed (Invite)

### 2.7 Snooze and follow-up time pickers

- [x] Snooze preset "Later today": now + 3 h with minutes zeroed; only if the hour is before 18, still the same day, and at least 2 h away — core:util/snooze.ts — client-side — menu-snooze-* (with "13:00", no repeated "today")
- [x] Snooze preset "This evening": 18:00; only if the hour is before 17 — core:util/snooze.ts — client-side — menu-snooze-*
- [x] Snooze preset "Tomorrow": 08:00 — core:util/snooze.ts — client-side — used in ReaderBar and ContextMenu
- [~] Snooze preset "This weekend": Saturday 09:00; only Monday to Thursday — core:util/snooze.ts — client-side — left out on a Saturday as it should be (menu-snooze-*); shown Monday to Thursday by Core tests
- [x] Snooze preset "Next week": the next Monday that is at least 2 days away, 08:00 — core:util/snooze.ts — client-side — menu-snooze-*
- [x] Snooze preset "In a month": same day next month, 08:00 — core:util/snooze.ts — client-side — menu-snooze-*
- [x] Presets in the past or redundant are left out — core:util/snooze.ts — client-side — Core tests; "This weekend" left out on Saturday (menu-snooze-*)
- [x] Natural-language time input (`parseSnooze`): "tomorrow 9am", "friday at 5pm", "next monday", "in 3 days", "in 2 hours", "dec 24 3pm", "2026-12-24", "today 18:00", "9:30am"; a day without a time defaults to 08:00; past dates are rejected with "Couldn't understand that time" — core:util/snooze.ts, features/mail/WhenPicker.tsx — client-side — SnoozeParser (Core tests); "banana" is refused and "tomorrow 9am" snoozes to 09:00 (MailActionTests.ReaderBar_EveryActionWithUndo, light; snooze-picker-light, snooze-picker-typed-light)
- [~] When picker UI: text field with placeholder "Try “tomorrow 9am” or “next monday”", live preview, Enter picks, Up/Down move the active preset, optional "Remove" link — features/mail/WhenPicker.tsx — client-side — text field, live preview, presets and Enter verified for snooze (ReaderBar_EveryActionWithUndo; snooze-picker-light); the "Remove" link (the web uses it in the composer only) is not built
- [x] Follow-up presets "Tomorrow", "In 3 days", "In a week", "In 2 weeks", all at 08:00; prompt "Remind me if nobody has replied by…" — features/mail/FollowUpPicker.tsx — command thread.followUp — In 3 days used (ReaderBar)
- [x] Send-later presets: "This evening" (18:00, only if before 16:00), "Tomorrow morning" (08:00), "Tomorrow afternoon" (13:00), "Monday morning" (08:00) — features/compose/SendLater.tsx — POST /drafts/{id}/send {sendAt} — Tomorrow morning used (DraftsAndScheduled)

### 2.8 Move and tag pickers

- [x] Move-to-folder picker: folders grouped by mailbox with a mailbox colour dot; excludes non-selectable folders and roles drafts, sent, all, starred; matches on path plus mailbox email; empty state "No folder with that name" — features/mail/FolderPicker.tsx — GET /folders, command thread.move — folders by mailbox (menu-move-*); searchable picker (thread.move key, "Search folders…" in the menu) with Recent on top, every mailbox ("copies the mail there" for others) and New folder “name”
- [x] Tag picker: toggle existing tags (check mark when all selected threads have it) — features/mail/TagPicker.tsx — GET /tags, command thread.tag — ContextMenu, More → Tags
- [x] Tag picker: type a name to create ("Create tag “{name}”") with a colour from the swatches; empty state "No tags yet. Type a name to create one." — features/mail/TagPicker.tsx — POST /tags — "New tag…" (ContextMenu)
- [~] Tag colour swatches: #e0623f, #d9467a, #8b5cf6, #4b63e6, #0ea5e9, #169873, #65a30d, #c98a06, #64748b — core:util/colors.ts (`COLOR_SWATCHES`) — client-side

### 2.9 Sender commands

- [~] Mark sender VIP / remove VIP — features/mail/MessageMenu.tsx, features/settings/Senders.tsx — command sender.vip {email, vip}
- [~] Block / unblock a sender — features/mail/MessageMenu.tsx — command sender.block {email, blocked}
- [~] Always load images from a sender or a whole domain (email starting with "@") — features/mail/RemoteImagesBanner.tsx — command sender.allowImages {email, allow}
- [x] Screener decision allow or block — features/mail/ScreenerBanner.tsx — command sender.screen {email, decision} — MailActionTests.Screener

### 2.10 Failure handling and sync of actions

- [x] Optimistic apply of every command to lists, counts and thread detail (overlays) — core:outbox.ts — client-side — rows leave and come back at once in every action test
- [~] Failed command rolls back with toast "Couldn't {verb}, so it was put back. {reason}" (verbs: archive, moveToInbox, trash, markRead, flag, move, snooze, followUp, spam, tag, pin, mute, delete) — features/mail/actions.ts — POST /commands (rejected result)
- [~] Queue persists across restarts and retries with backoff while offline — core:outbox.ts — POST /commands
- [~] A late thread answer does not undo a confirmed change (cursor settle via `awaitSync`) — core:outbox.ts — GET /sync/changes
- [ ] Unused by the web UI but defined in the protocol: message.flag, folder.markAllRead — packages/protocol/src/index.ts — commands message.flag, folder.markAllRead (optional for Windows)

## 3. Selection, bulk actions, undo snackbar and undo logic

### 3.1 Selection

- [x] Click opens a conversation — features/mail/ThreadList.tsx — client-side
- [x] Ctrl+click toggles a row in the selection — features/mail/ThreadList.tsx — client-side — MailActionTests.MultiSelect
- [~] Shift+click extends the selection from the anchor (`extendSelection`) — features/mail/ThreadList.tsx, lib/ui.ts — client-side — ListView extended selection
- [x] Shift+X extends the selection by key — lib/shortcuts.ts — client-side — Shift + the select key extends from the anchor (List_ShiftXExtendsTheSelectionAndSelectAll; Core ExtendSelection test)
- [~] Gutter checkbox per row — features/mail/ThreadRow.tsx — client-side — Select mode shows a checkbox on every row (verified)
- [x] Select menu: the first n, visible, all — features/mail/ThreadList.tsx — client-side — header select menu, plus Ctrl+A for the loaded rows (List_ShiftXExtendsTheSelectionAndSelectAll, MultiSelect)
- [x] x toggles selection of the focused row; mod+a selects all — lib/shortcuts.ts — client-side — MailActionTests.KeyboardShortcuts, MultiSelect
- [x] Esc clears the selection first, then closes the open thread — lib/shortcuts.ts — client-side — MailActionTests.KeyboardShortcuts
- [x] Enter opens the focused row — lib/shortcuts.ts — client-side — MailActionTests.KeyboardShortcuts
- [~] Changing place clears the selection — lib/ui.ts — client-side

### 3.2 Bulk bar

- [x] Flipped header while several are selected: actions on the left; "All N", "{n} selected" and the X (Esc) on the right, the X where the select button was — features/mail/BulkBar.tsx — client-side — bulk-selection-*, select-first-10
- [x] "All {n}" selects every loaded conversation, shown while not all are selected — features/mail/BulkBar.tsx — client-side — link before the count, tooltip "Select all {n} (loaded)" (List_ShiftXExtendsTheSelectionAndSelectAll, bulk-select-all-link-light)
- [x] Bulk Archive, or Move to Inbox when in Trash or Spam — features/mail/BulkBar.tsx — commands thread.archive, thread.moveToInbox; toast "Archived {n} conversations" — "Archived 2 conversations" with Undo (MultiSelect)
- [~] Bulk Move to Trash, or Delete forever in Trash and Spam with confirm "Delete {n} conversation(s) forever?" — features/mail/BulkBar.tsx — commands thread.trash, thread.delete
- [~] Bulk Mark read / unread; toast "Marked {n} as read/unread" — features/mail/BulkBar.tsx — command thread.markRead
- [~] Bulk Snooze — features/mail/BulkBar.tsx — command thread.snooze
- [~] Bulk More menu: Star — features/mail/BulkBar.tsx — command thread.flag
- [~] Bulk More menu: Move to folder… — features/mail/BulkBar.tsx — command thread.move
- [~] Bulk More menu: Tag… — features/mail/BulkBar.tsx — command thread.tag
- [~] Bulk More menu: Report spam / Not spam — features/mail/BulkBar.tsx — command thread.spam
- [~] Palette and keyboard actions target the selection first, then the open thread, then the focused row — features/palette/commands.ts — client-side

### 3.3 Undo snackbar

- [x] One shared toast id `mail-action`, shown 6000 ms with an "Undo" button; plain notes shown 3000 ms — features/mail/actions.ts — client-side — one undo bar with Undo (undo-bar-light/dark)
- [x] Toast texts for every action (see group 2 for the full list) — features/mail/actions.ts — client-side — checked by every action test
- [x] Clicking Undo reverses the action and, if the thread had been open, reopens it — features/mail/actions.ts — enqueues the inverse command — Undo reopens the archived conversation (ReaderBar)
- [x] Toast stays above the list and is keyboard reachable — app/App.tsx — client-side — opaque bar over the list, Undo clicked by tests

### 3.4 Undo logic

- [~] Undo stack, window 60 000 ms, max 20 steps; entries pushed in the same tick form one step — lib/undo.ts — client-side — CommandRunner (Core tests)
- [x] z (or mod+z) undoes the latest step, last entry first; toast "Undone: {what}" or "Nothing to undo" (2 s) — lib/undo.ts, lib/shortcuts.ts — client-side — z and Ctrl+Z (KeyboardShortcuts, ReaderBar)
- [x] Undoing dismisses the undo toasts — lib/undo.ts — client-side
- [x] `inverseOf` computes the reverse command for archive, moveToInbox, trash, spam, move, snooze, followUp, tag, pin, mute, multi-thread markRead, sender.vip, sender.block — core:outbox.ts — enqueues the inverse with `undoable:false` — archive, trash, spam, move, snooze, pin, mute, tag undone in tests
- [x] Restore location logic (`restoreLocation`): undo goes back via moveToInbox, thread.move to the original folder, or thread.archive — core:outbox.ts — commands thread.moveToInbox, thread.move, thread.archive — Undo of a move goes back to the Inbox (ReaderBar)
- [~] `handle.undo()` cancels the queued command if it has not been sent yet, otherwise sends the inverse — core:outbox.ts — POST /commands
- [~] Undo labels: Archived, Moved to Inbox, Moved to Trash, Reported as spam / Moved to Inbox, Moved, Snoozed / Unsnoozed, Follow-up set / removed, Tagged / Tag removed, Pinned / Unpinned, Muted / Unmuted, Marked as VIP / Removed from VIPs, Blocked / Unblocked — core:outbox.ts (`undoLabel`) — client-side
- [~] Not undoable: thread.flag, single-thread markRead, thread.delete, message.markRead, sender.allowImages, invite.respond, unsubscribe; sender.screen has its own Undo — core:outbox.ts — client-side
- [~] Compose actions push undo entries: "Sending" / "Scheduled send" (take back) and "Draft discarded" — features/compose — client-side, POST /outbox/{id}/cancel — send Undo verified (ComposeTests); "Draft discarded" by code

## 4. Compose

### 4.1 Windows and modes

- [x] New message — features/compose/ComposeHost.tsx — client-side — ComposeTests
- [x] Reply — features/compose/ComposeHost.tsx — POST /compose/prefill {mode:"reply", messageId} — ComposeTests, MessageMenu
- [x] Reply all — features/compose/ComposeHost.tsx — POST /compose/prefill {mode:"replyAll"} — MessageMenu
- [x] Forward — features/compose/ComposeHost.tsx — POST /compose/prefill {mode:"forward"} — MessageMenu
- [x] Open a saved draft (from Drafts, Scheduled, or "Continue your draft…") — features/compose/ComposeHost.tsx — GET /drafts — from Drafts (DraftsAndScheduled)
- [~] Docked compose windows: at most 3 by width (`floor((width-20)/452)`, 1 when the width is 760 or less) — features/compose/ComposeHost.tsx — client-side — a new message opens in the reading pane, on a card at the lower right or in its own window (DesktopSettings.ComposePlace); a second one gets its own window
- [~] Minimized compose window — features/compose/ComposeWindow.tsx — client-side — Windows minimize
- [~] Full-screen compose; Tab is trapped inside it — features/compose/ComposeWindow.tsx — client-side — Windows maximize
- [x] Inline compose within the thread for replies — features/compose/InlineCompose.tsx — client-side — the reply is written under the conversation (no subject field), kept as a draft when another conversation opens, then sent from there (Reading_ReplyBarInlineReplyAndSending, reply-inline-light/dark)
- [~] `openCompose({draftId, initial, prefill, threadId, full})` reuses an existing window for the same draft or the same reply — features/compose/ComposeHost.tsx — client-side
- [x] Window title: subject, or "Forward" / "Reply" / "New message" — features/compose/ComposeWindow.tsx — client-side — tests find compose windows by their subject title
- [x] Esc closes the window (keeps it as a draft) or leaves full screen — features/compose/ComposeWindow.tsx — client-side — Esc keeps the draft (DraftsAndScheduled)
- [~] Minimize, Full screen and Close buttons — features/compose/ComposeWindow.tsx — client-side — the window's own caption buttons
- [~] "New message from {email}" for each identity (palette) — features/palette/commands.ts — client-side — palette entries per sender address; not UI-tested
- [x] Open the composer from a `mailto:` link, with to, cc, bcc, subject, body — core:util/mailto.ts, lib/desktop.ts (`onMailto`) — client-side; registering as default mail handler is OS-side — mailto: start is handed to the running Postern and opens compose (verified).

### 4.2 Fields

- [~] From picker grouped by mailbox, listing identities, with a "suggested" hint — features/compose/FromPicker.tsx — GET /identities
- [~] Smart From: choose the identity that fits the recipients; hint "You usually write to {domain} from {email}. Switch"; stops auto-switching once the user picks From — features/compose/FromPicker.tsx — POST /compose/identity {to, mailboxId}
- [x] To field — features/compose/RecipientField.tsx — client-side
- [~] Cc and Bcc fields revealed by a "Cc/Bcc" button; shown automatically when they have content — features/compose/ComposeWindow.tsx — client-side
- [x] Subject field — features/compose/ComposeWindow.tsx — client-side
- [~] Recipient chips; invalid ones are marked — features/compose/RecipientField.tsx — client-side
- [~] Enter, comma, semicolon or Tab commit a chip — features/compose/RecipientField.tsx — client-side
- [~] Backspace turns the last chip back into text; arrow keys move between chips — features/compose/RecipientField.tsx — client-side
- [~] Pasting a list splits on `,`, `;` and newlines (`parseAddressList`) — features/compose/RecipientField.tsx, core:util/address.ts — client-side
- [~] Chip actions: edit and remove — features/compose/RecipientField.tsx — client-side
- [~] Contact autocomplete (150 ms debounce, 8 results) showing name, VIP star and chosen address — features/compose/ContactLookup.tsx — GET /contacts?q&limit=8

### 4.3 Prefill, reply and forward

- [x] Instant local prefill: recipients from `replyRecipients`, subject prefix, identity via `pickIdentity`, in-reply-to and references headers — core:compose/localPrefill.ts — client-side — Reply opens with the recipients (ComposeTests)
- [x] Server prefill merged over the local one (quote HTML, to, cc, identity, headers) — features/compose/prefill.ts — POST /compose/prefill {mode, messageId} — Reply shows the quoted original (ComposeTests)
- [x] Subject prefixes "Re:" and "Fwd:" with stripping of re/aw/sv/antw/vs/ref/odp/rif/res/atb/ynt and fwd/fw/wg/tr/rv/enc/doorst — core:compose/localPrefill.ts — client-side — "Re: …" and "Fwd: …" windows (MessageMenu)
- [~] Reply to a message you sent keeps the original recipients; Reply all removes your own addresses — core:compose/localPrefill.ts — client-side — ComposeRules (Core tests)
- [~] Forward with original attachments ("The original attachments will be included. Leave them out") — features/compose/ComposeWindow.tsx — POST /compose/prefill (`includeOriginalAttachments`)
- [~] Quote loading and failed states with Retry — features/compose/ComposeWindow.tsx — POST /compose/prefill
- [~] Sending a forward is blocked until the quote loaded: "The message you are forwarding has not loaded. Load it first." — features/compose/ComposeWindow.tsx — client-side
- [~] Draft HTML layout `[user text][signature div mc-signature][quote div mc-quote | mc-forward]` — core:compose/draftHtml.ts — client-side — DraftHtml (Core tests)
- [~] Signature controls: "Signature left off this message" with Undo, "Edit the signature for this message", "Leave the signature off", "Add my signature" — features/compose/SignatureBar.tsx — client-side, GET /identities (`signatureHtml`)
- [~] Quote controls: "Edit quoted text", "Remove" (toast "Quoted text removed" with Undo), "The quoted text is now part of your message" (Undo) — features/compose/QuoteBar.tsx — client-side

### 4.4 Editor

- [x] Rich text editor (web: TipTap StarterKit; Windows needs an equivalent that emits and reads the same HTML) — features/compose/Editor.tsx — client-side — WebView2 contenteditable editor writing the same HTML as the web composer
- [~] Bold (Ctrl+B) — features/compose/Editor.tsx — client-side
- [~] Italic (Ctrl+I) — features/compose/Editor.tsx — client-side
- [~] Underline (Ctrl+U) — features/compose/Editor.tsx — client-side
- [~] Strikethrough — features/compose/Editor.tsx — client-side
- [~] Bulleted list — features/compose/Editor.tsx — client-side
- [~] Numbered list — features/compose/Editor.tsx — client-side
- [~] Quote (blockquote) — features/compose/Editor.tsx — client-side
- [x] Headings levels 2 and 3 (configured in the editor) — features/compose/Editor.tsx — client-side — ComposeTests.Editor_MarkdownAndLinksWhileTyping (## and ### and Ctrl+Alt+2/3 write <h2>/<h3>) + screenshot compose-markdown-*
- [~] Link dialog "Paste or type a link" with `normalizeLink` (https:, mailto:, tel: kept; bare domain gets https://; email gets mailto:; other schemes refused with "That is not a link."), Apply, Remove link, Cancel — features/compose/LinkDialog.tsx, core:util/link.ts — client-side — a link dialog exists; the web wording and normalizeLink not checked
- [x] Autolink while typing — features/compose/Editor.tsx — client-side — ComposeTests.Editor_MarkdownAndLinksWhileTyping (example.com, mailto and https links get href/target/rel like TipTap's Link; vendored linkifyjs 4.4.0, the web's own linkifier) + screenshot compose-markdown-*
- [x] Markdown shortcuts while typing — features/compose/Editor.tsx — client-side — ComposeTests.Editor_MarkdownAndLinksWhileTyping (StarterKit's input rules: **bold**, *italic*, ~~strike~~, `code`, > quote, - and 3. lists, ---, ```; the saved draft HTML equals the web composer's) + screenshot compose-markdown-*
- [~] Inline images (no base64 data URLs) using `cid:` references — features/compose/Editor.tsx — POST /uploads?inline=1
- [~] Placeholder "Write your message…" — features/compose/Editor.tsx — client-side
- [~] Format bar toggle, remembered (web: `mc-compose-format`) — features/compose/ComposeWindow.tsx — client-side
- [x] Templates menu ("Templates — or type ;shortcut") — features/compose/TemplatesMenu.tsx — GET /templates — ComposeTests.Templates_FromTheMenuAndBySemicolonShortcut + screenshot compose-templates-menu-* (the button shows when there are templates; ";shortcut" follows the name, as this WinUI build doesn't draw a menu item's right-hand accelerator text)
- [x] Typing `;shortcut` shows a hint; Tab or Enter applies the template; a template subject is applied when the subject is empty — features/compose/Editor.tsx — GET /templates — ComposeTests.Templates_FromTheMenuAndBySemicolonShortcut (hint "Insert template <name> Tab", Tab applies, the shortcut goes, the empty subject takes the template's) + screenshot compose-template-hint-*
- [~] "Send with" setting changes the send key: Ctrl+Enter or Enter — features/compose/Editor.tsx — setting `sendShortcut`
- [~] Paste or drop of files attaches them; all-image pastes become inline pictures — features/compose/Editor.tsx — POST /uploads
- [x] "Draft a reply with AI", shown when the Hub has capability `ai` and the AI buttons setting is on — features/compose/ComposeWindow.tsx — POST /ai/draft — ComposeTests.AiDraft_OnlyWithTheCapabilityAndTheSetting: hidden without capability `ai` (dev Hub), on a new message and with the setting off; shown on a reply with the Debug-only --dev-capability ai; the click reaches the dev Hub's POST /ai/draft and its error shows as "Couldn't write a draft" (screenshots compose-ai-button-*, compose-ai-error-*). Inserting a successful AI draft is not exercised (no AI provider on the dev Hub).

### 4.5 Attachments

- [~] Attach files button (file picker) — features/compose/Attachments.tsx — POST /uploads (multipart, field `file`)
- [~] Drag-and-drop overlay "Drop files to attach" — features/compose/ComposeWindow.tsx — POST /uploads — dropping files attaches them; no overlay text
- [~] Per-file chip with remove button — features/compose/Attachments.tsx — client-side, DELETE of the upload is not needed (drafts carry the list)
- [~] Upload spinner "Uploading" — features/compose/Attachments.tsx — POST /uploads
- [~] Sending while files upload is queued: "Sends when the files are uploaded. Cancel" — features/compose/ComposeWindow.tsx — client-side
- [~] Upload failure: "Not sent: a file could not be attached…" — features/compose/ComposeWindow.tsx — POST /uploads
- [~] Inline images displayed from the upload — features/compose/Editor.tsx — GET /uploads/{id}

### 4.6 Pre-send checks and sending

- [~] "Add at least one recipient." when To, Cc and Bcc are empty — features/compose/ComposeWindow.tsx — client-side — ComposeRules (Core tests)
- [~] Invalid address check — features/compose/ComposeWindow.tsx — client-side
- [~] "Forgot an attachment?" when the text mentions an attachment but none is attached (`mentionsAttachment`) — features/compose/ComposeWindow.tsx, core:util/attachmentHint.ts — client-side
- [~] "Send without a subject?" — features/compose/ComposeWindow.tsx — client-side
- [~] Confirm buttons "Send anyway" and "Go back" — features/compose/ComposeWindow.tsx — client-side
- [x] Send — features/compose/send.ts — POST /drafts/{id}/send {sendAt, undoSeconds, followUpAt, draft, baseUpdatedAt}; with capability `sendWithDraft` the draft goes in the same request, otherwise it is saved first (PUT /drafts/{id}) — NewMessage lands in Sent (ComposeTests)
- [~] Ctrl+Enter sends (or Enter, per the Send with setting) — features/compose/ComposeWindow.tsx — client-side
- [x] "Sending…" toast with Undo for the Undo send seconds (Off, 5, 10, 20, 30; default 10) — features/compose/send.ts — setting `undoSendSeconds`, POST /drafts/{id}/send {undoSeconds} — ComposeTests
- [x] Undo send: cancels the outbox item and reopens the draft ("Not sent. Your message is open again."); "Not scheduled any more…"; "Too late to undo: the message has already gone out." — features/compose/send.ts — POST /outbox/{id}/cancel — ComposeTests
- [x] Send later popover with the When picker; toast "Scheduled for {when}" with an 8 s undo window — features/compose/SendLater.tsx — POST /drafts/{id}/send {sendAt} — Tomorrow morning (DraftsAndScheduled)
- [~] Follow-up reminder "Remind me if nobody replies" — features/compose/FollowUpToggle.tsx — POST /drafts/{id}/send {followUpAt}
- [~] Failed send keeps the composer open with "Not sent. … Your message is still here." and "Send again" — features/compose/send.ts — POST /drafts/{id}/send
- [~] Sent notice "Sent" (2.5 s); failure notice "Couldn't send “{subject}”" with an Edit action — features/compose/send.ts, features/notify.tsx — GET /outbox, WebSocket notification sendFailed

### 4.7 Drafts

- [x] Autosave to the server 1200 ms after the last change (`AUTOSAVE_MS`) — features/compose/useDraft.ts — POST /drafts, PUT /drafts/{id} — "Saved" appears and the draft is in Drafts (DraftsAndScheduled)
- [~] Local copy written 300 ms after the last change — features/compose/useDraft.ts — client-side
- [~] Client-generated draft ids (offline first) — features/compose/useDraft.ts — POST /drafts
- [~] Retry after failure with waits 3, 8, 20, 45, 60 s — features/compose/useDraft.ts — PUT /drafts/{id}
- [x] Save state indicator "Saving…", "Saved", "Not saved" — features/compose/ComposeWindow.tsx — client-side — "Saved" in the compose title bar
- [~] Conflict banner on 409: "This draft was changed on another device. Which version do you want to keep?" with Keep mine / Use the other version — features/compose/ConflictBanner.tsx — PUT /drafts/{id} with `baseUpdatedAt`, 409 `details.draft`
- [x] Local copy recovery at start ("Picked up where you left off…"), copies owner-scoped and expiring — features/compose/useDraft.ts — client-side — ComposeTests.UnsavedText_ComesBackAfterACrash_OnlyForItsWriter (copy every 300 ms under %LOCALAPPDATA%\Postern\compose-drafts, 30-day expiry, another user's copies dropped, restored window saved to the Hub and the copy removed) + LocalDraftsTests + screenshot compose-restored-*
- [~] Multi-window claim of a draft so two windows do not edit the same draft (web: BroadcastChannel) — features/compose/useDraft.ts — client-side — one window per draft in this app
- [~] Close: an empty draft is deleted ("Empty draft deleted"), otherwise "Saved to Drafts" — features/compose/ComposeWindow.tsx — DELETE /drafts/{id}
- [~] Discard with a 6 s undo ("Draft discarded" / "Draft is back"), then delete — features/compose/ComposeWindow.tsx — DELETE /drafts/{id} — "Draft discarded" with Undo
- [x] Drafts list from the server — features/mail/DraftsList.tsx — GET /drafts

## 5. Search

### 5.1 Search box

- [x] Search box in the list header with placeholder "Search all mail", "Search {space}" or "Search {place}" — features/search/SearchBar.tsx — client-side — In the title bar; "Search all mail", "Search {place}" or "Search {space}".
- [x] Focus the box with "/" (key hint shown) — lib/shortcuts.ts — client-side — KeyboardShortcuts
- [~] Enter submits; the list takes focus after submit — features/search/SearchBar.tsx — GET /threads?view=search&q= — Enter submits (verified); focus stays in the box.
- [~] Clear button — features/search/SearchBar.tsx — client-side
- [~] Esc closes suggestions, then clears the text, then leaves the box — features/search/SearchBar.tsx — client-side
- [x] Scope: a search from sent, archive, trash, spam or drafts becomes `in:<view>`; starred becomes `is:starred`; snoozed becomes `is:snoozed`; a folder becomes `in:<folderId>` (quoted folder path in the box); a tag becomes `tag:<id>` (tag name in the box); queries that already hold in/is/tag/mailbox/space are not scoped — core:searchModel.ts (`searchScope`, `unscopedQuery`) — client-side — SearchModel.ScopedQuery (Core tests).
- [x] Search results use view `search` with `q` and `mailbox` — core:threadCache.ts — GET /threads?view=search&q&mailbox&space — IntegrationTests.Search
- [~] Result count "n results" / "n+ results" / "No results" — features/mail/ThreadList.tsx — GET /threads
- [~] "Search all mail instead" removes the scope — features/mail/ThreadList.tsx — client-side
- [x] Search highlighting of free-text terms and from/to/cc/subject values — core:searchModel.ts — client-side — from/to/cc/subject values and free words, quoted phrases, longest first (Core ListAndHighlightTests; List_SearchWordsAreMarked)

### 5.2 Suggestions and recent searches

- [x] Local operator suggestions by prefix (up to 4) — features/search/SearchBar.tsx, core:util/query.ts — client-side — Verified ("fr" offers from:).
- [x] Server suggestions (debounced 140 ms; kinds contact, folder, tag, operator; list capped at 8) — features/search/SearchBar.tsx — GET /search/suggest?q= — Verified (from:sam offers Sam Chen; screenshot search-suggestions-*).
- [~] Recent searches (6) shown when the box is empty (web: localStorage `mc-recent-searches`) — features/search/SearchBar.tsx — client-side — Stored in desktop.json (6, newest first; Core tests); shown on click or Tab into an empty box; not UI-tested.
- [~] Arrow keys move through suggestions; Tab completes; Enter applies the highlighted suggestion and also submits if it is complete (does not end in ":") — features/search/SearchBar.tsx — client-side — Arrows and Enter (AutoSuggestBox); an operator suggestion keeps the box open for its value; Tab does not complete.

### 5.3 Search operators (parsed by the engine; the app only types them)

- [~] from: — core:util/query.ts (`SEARCH_OPERATORS`) — GET /threads?q= — passed to the engine as typed
- [~] to: — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] cc: — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] subject: — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] has:attachment — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] has:invite — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] has:link — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] filename: — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] is:unread — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] is:starred — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] is:vip — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] is:snoozed — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] is:pinned — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] in: — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] mailbox: — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] space: — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] tag: — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] category: — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] after: — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] before: — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] newer_than: — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] older_than: — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] larger: — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] smaller: — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] list: — core:util/query.ts — GET /threads?q= — passed to the engine as typed
- [~] Also accepted by the engine per the protocol docs: is:read, is:muted, quoted phrases, "-" negation, OR, parentheses — packages/protocol/src/index.ts — GET /threads?q= — passed to the engine as typed

## 6. Command palette and keyboard shortcuts

### 6.1 Palette dialog

- [x] Open the palette with Ctrl+K — features/palette/CommandPalette.tsx — client-side — KeyboardShortcuts
- [~] Input placeholder "Type a command or search…"; empty result "No matching commands" — features/palette/CommandPalette.tsx — client-side — same placeholder; typed text always offers "Search mail for “…”", so the list is never empty
- [~] Word-prefix filtering — features/palette/CommandPalette.tsx — client-side
- [~] "Search mail for “{q}”" group when text is typed; runs the search — features/palette/CommandPalette.tsx — GET /threads?view=search
- [~] Group order: Conversation, Compose, Navigation, Go to, Folders, Tags, Spaces, App — features/palette/CommandPalette.tsx — client-side
- [x] Each command shows its current shortcut — features/palette/CommandPalette.tsx — client-side — keycaps in palette-*

### 6.2 Conversation commands (shown only when a target exists: selection, open thread, or focused row)

- [~] Archive (thread.archive) — features/palette/commands.ts — command thread.archive — listed only with a target; runs the same code as its key
- [~] Move to Trash (thread.trash) — features/palette/commands.ts — command thread.trash — listed only with a target; runs the same code as its key
- [~] Report spam (thread.spam) — features/palette/commands.ts — command thread.spam — listed only with a target; runs the same code as its key
- [~] Star or unstar (thread.star) — features/palette/commands.ts — command thread.flag — listed only with a target; runs the same code as its key
- [~] Snooze… (thread.snooze) — features/palette/commands.ts — command thread.snooze — listed only with a target; runs the same code as its key
- [~] Set a follow-up… (thread.followUp) — features/palette/commands.ts — command thread.followUp — listed only with a target; runs the same code as its key
- [~] Pin or unpin (thread.pin) — features/palette/commands.ts — command thread.pin — listed only with a target; runs the same code as its key
- [~] Mute (thread.mute) — features/palette/commands.ts — command thread.mute — listed only with a target; runs the same code as its key
- [~] Move to folder… (thread.move) — features/palette/commands.ts — command thread.move — listed only with a target; runs the same code as its key
- [~] Tag… (thread.tag) — features/palette/commands.ts — command thread.tag — listed only with a target; runs the same code as its key
- [~] Mark as read (thread.read) — features/palette/commands.ts — command thread.markRead — listed only with a target; runs the same code as its key
- [~] Mark as unread (thread.unread) — features/palette/commands.ts — command thread.markRead — listed only with a target; runs the same code as its key

### 6.3 Compose commands

- [~] Reply (thread.reply), only when a thread is open — features/palette/commands.ts — POST /compose/prefill
- [~] Reply all (thread.replyAll), only when a thread is open — features/palette/commands.ts — POST /compose/prefill
- [~] Forward (thread.forward), only when a thread is open — features/palette/commands.ts — POST /compose/prefill
- [~] New message (compose.new) — features/palette/commands.ts — client-side
- [~] "New message from {email}" for each identity — features/palette/commands.ts — GET /identities

### 6.4 Navigation commands

- [~] Next conversation (nav.next) — features/palette/commands.ts — client-side — listed (palette-*); the same code as its key
- [~] Previous conversation (nav.prev) — features/palette/commands.ts — client-side — listed (palette-*); the same code as its key
- [~] Open conversation (nav.open) — features/palette/commands.ts — client-side — listed (palette-*); the same code as its key
- [~] Back to list (nav.back) — features/palette/commands.ts — client-side — listed (palette-*); the same code as its key
- [~] Search mail (nav.search) — features/palette/commands.ts — client-side — listed (palette-*); the same code as its key
- [~] Select conversation (select.toggle) — features/palette/commands.ts — client-side — listed (palette-*); the same code as its key
- [~] Select all (select.all) — features/palette/commands.ts — client-side — listed (palette-*); the same code as its key
- [~] Clear selection (select.none), no default key — features/palette/commands.ts — client-side

### 6.5 Go to commands

- [x] Go to Inbox, Starred, Snoozed, Follow-ups, Screener, Drafts, Scheduled, Sent, Archive, All mail, Spam, Trash (go.inbox … go.trash) — features/palette/commands.ts — client-side navigation — "Go to Sent" run from the palette (KeyboardShortcuts)
- [~] "Inbox of {email}" per mailbox — features/palette/commands.ts — client-side navigation
- [~] One entry per visible custom folder ("{path}") — features/palette/commands.ts — GET /folders
- [~] One entry per tag — features/palette/commands.ts — GET /tags
- [~] Spaces: "Show all mailboxes" and "Switch to {space}" per space — features/palette/commands.ts — GET /spaces

### 6.6 App commands

- [~] Open settings (go.settings) — features/palette/commands.ts — client-side
- [~] "Settings: {section}" for each section (admin section only for admins), with keywords — features/palette/commands.ts — client-side — every visible section (admin only for admins)
- [~] Add a mailbox… — features/palette/commands.ts — client-side
- [~] Desktop app options… (only when a desktop bridge exists) — features/palette/commands.ts, lib/desktop.ts — client-side — the Windows options live in Settings → Notifications
- [~] Connect a device… — features/palette/commands.ts — POST /pairing
- [~] Theme: dark, light, match system — features/palette/commands.ts — PATCH /settings {account:{theme}}
- [~] Density toggle — features/palette/commands.ts — PATCH /settings {account:{density}}
- [~] Reading pane: right, bottom, off — features/palette/commands.ts — PATCH /settings {account:{readingPane}}
- [~] Show or hide the sidebar (app.sidebar) — features/palette/commands.ts — client-side — palette entry and Ctrl+.; not UI-tested
- [~] Undo the last action (app.undo) — features/palette/commands.ts — client-side
- [~] Keyboard shortcuts help (app.help) — features/palette/commands.ts — client-side
- [~] Command palette (app.palette) — features/palette/commands.ts — client-side — Ctrl+K; not listed inside the palette itself
- [~] Sign out (app.signOut) — features/palette/commands.ts — see group 7 sign-out — asks first, like the account menu
- [~] Settings changes from the palette apply at once, roll back on failure with "That setting wasn't saved. {reason}" — features/palette/commands.ts — PATCH /settings

### 6.7 Default keyboard shortcuts

- [x] Navigation: j next, k previous, o open, u back to list, / search, x select toggle, Ctrl+A select all — lib/shortcuts.ts — client-side — j, k, o, /, x, Ctrl+A verified; u by code
- [~] Conversation: e archive, # trash, ! spam, s star, h snooze, Shift+H follow-up, p pin, m mute, v move, l tag, Shift+I mark read, Shift+U mark unread, z undo (alternative Ctrl+Z) — lib/shortcuts.ts — commands as in group 2 — e, #, s, Shift+U, z, Ctrl+Z verified; the rest by code
- [~] Compose: r reply, a reply all, f forward, c new message, Ctrl+Enter send (global, not rebindable, follows "Send with") — lib/shortcuts.ts — client-side
- [~] Go to (two-key sequences, 900 ms window): g i inbox, g s starred, g z snoozed, g t sent, g d drafts, g e archive, g a all mail, g , settings — lib/shortcuts.ts — client-side — g s and g i verified
- [~] App: Ctrl+K palette (global), ? help, Ctrl+. sidebar (alternative Ctrl+\) — lib/shortcuts.ts — client-side — Ctrl+K and ? verified; Ctrl+. by code
- [x] Fixed keys: Enter opens the highlighted conversation; Esc clears the selection, then closes the conversation — lib/shortcuts.ts — client-side — KeyboardShortcuts
- [~] Single-key shortcuts can be switched off (`shortcuts: "off"`); Ctrl combinations stay — lib/shortcuts.ts — setting `shortcuts`
- [x] Shortcuts are ignored while typing in fields and overlays, except global ones — lib/shortcuts.ts — client-side — typing in the palette and search box runs no shortcuts
- [~] List-needing actions are ignored in Drafts, Scheduled and Settings — lib/shortcuts.ts — client-side
- [~] Custom bindings per action (`customShortcuts`): a plain key may start a two-key sequence, Ctrl/Alt combinations complete at once, Esc cancels recording, conflicts are refused with the reason — lib/shortcuts.ts, features/settings/Shortcuts.tsx — PATCH /settings {account:{customShortcuts}} — Settings → Keyboard shortcuts
- [x] Shortcuts help dialog (`?`): groups Navigation, Conversation, Compose, Go to, App, with fixed keys and "Change them in Settings" — features/palette/ShortcutsHelp.tsx — client-side — shortcut-help-* with keycaps

### 6.8 Desktop menus

- [x] Message menu: archive, trash, spam, move, star, pin, tag, read, unread, snooze, follow-up, mute — lib/desktopMenu.ts — client-side commands (Windows: menu bar or equivalent) — Windows has no menu bar: the row context menu and the reader bar carry these (ContextMenu, ReaderBar)
- [~] Go menu: starred, snoozed, follow-ups, screener, drafts, scheduled, sent, archive, all mail, spam, trash — lib/desktopMenu.ts — client-side — sidebar, palette and g-keys; the jump list offers Inbox and New message
- [~] View menu: reading pane right, bottom, off; density; keyboard shortcuts on/off — lib/desktopMenu.ts — PATCH /settings — palette entries and Settings
- [~] Fixed commands: compose, search, settings, go to inbox, toggle sidebar, command palette, next thread, previous thread, reply, reply all, forward — lib/desktopMenu.ts — client-side — palette, keys, jump list

## 7. Settings

### 7.1 Settings shell

- [x] Sections list: You (Account, Security, Devices); Mail (Mailboxes, Identities and signatures, Spaces, Tags, Senders, Split inbox, Templates); Rules (Rules, Rule activity, Captured mail, Sending queue); App (Notifications, Appearance, Reading and sending, Keyboard shortcuts, AI assist); Hub (Admin, admin only) — features/settings/sections.ts — client-side — Section list, search box and Hub line verified in light and dark.
- [x] Settings load and save: account settings and device settings in one request — core:api.ts — GET /settings, PATCH /settings {account, device} — Load and save both verified: a switch saved with PATCH /settings was still changed after a restart.
- [~] "Hub offline" banner on settings that need the Hub — features/settings/HubOffline.tsx — engine.status, responses 503 `provider_error` — Built (Loader shows it when the Hub answers 503); not seen with the Hub away.

### 7.2 Account

- [~] Profile: name and sign-in email; changing the email needs the current password — features/settings/Account.tsx — PATCH /account — Shown with the loaded values; saving not run.
- [~] Change password: current password and new password (at least 10 characters); other devices are signed out — features/settings/Account.tsx — POST /account/password — Built; not run.
- [~] Export settings (file download) — features/settings/Account.tsx — GET /account/export — Settings → Account
- [~] Delete account with password confirm — features/settings/Account.tsx — DELETE /account — Built; not run.
- [~] Sign out with a confirm dialog; in engine mode it says the mail saved on this computer is removed and warns about unsent changes — features/settings/Account.tsx, lib/signout.ts — POST /auth/logout, then delete local engine data — Built; not run.

### 7.3 Security

- [x] Two-step verification: Set up (QR code and key) — features/settings/Security.tsx — POST /account/totp/setup — QR code and key shown from the Hub.
- [~] Two-step verification: confirm with a code, then a recovery codes dialog with Copy and "I saved them" — features/settings/Security.tsx — POST /account/totp/enable — Built; not run (needs a TOTP code).
- [~] Two-step verification: Turn off (password) — features/settings/Security.tsx — POST /account/totp/disable — Built; not run.
- [x] Passkeys: list — features/settings/Security.tsx — GET /account/passkeys — Empty list shown.
- [-] Passkeys: add (WebAuthn begin/finish, name from the device name) — features/settings/Security.tsx — [-] POST /account/passkeys/register/begin and /finish need a browser WebAuthn ceremony over https; in engine mode the web app only shows "Manage passkeys in the web app at {hub}" with an Open web app button — Native app opens {hub}/settings/security in the browser, the list reloads when the window is active again.
- [~] Passkeys: remove with confirm — features/settings/Security.tsx — DELETE /account/passkeys/{id} — Built; not run (no passkey on the dev Hub).
- [x] Recent security activity list (limit 50), including vault_access events — features/settings/Security.tsx — GET /account/security-events?limit=50

### 7.4 Devices

- [x] Device list with icon, "This device" chip, "active now" or "last seen", "notifications on" — features/settings/Devices.tsx — GET /devices
- [~] Rename a device — features/settings/Devices.tsx — PATCH /devices/{id} — Built; not run.
- [~] Sign out a device with confirm — features/settings/Devices.tsx — DELETE /devices/{id} — Built; not run.
- [x] Connect a device (disabled when the Hub is offline): dialog with QR code, code `xxxx-xxxx`, countdown with expiry, Copy link, "New code", "No app yet?" links — features/settings/PairDevice.tsx — POST /pairing — Dialog with QR code, code, countdown, Copy link, New code and app links shown (also --open settings:devices/pair).
- [~] Approve or deny a pairing request from another device: dialog "Sign in on {name}?" with the code to compare, Deny focused first, Approve; `reauth_required` asks for the password — features/settings/PairingApprovals.tsx — WebSocket `pairingRequest`, POST /pairing/claims/{id}/approve and /deny — PairingApprovalDialog opens over the main window on the WebSocket `pairing.request` (AppSession.PairingRequested); not triggered in a test (needs a second device claiming a code).

### 7.5 Mailboxes

- [x] Mailbox card: colour swatch, email, provider label, status text (Up to date, Downloading mail pct%, Connecting…, Having trouble…, The sign-in no longer works…, Paused…, Checking…), "checked {when}" — features/settings/Mailboxes.tsx — GET /mailboxes
- [~] Technical details (`statusMessage`) — features/settings/Mailboxes.tsx — GET /mailboxes — Built; not seen (no failing mailbox).
- [~] Progress bar while backfilling — features/settings/Mailboxes.tsx — GET /mailboxes (`progress`), WebSocket engine.status — Built; not seen.
- [~] Colour — features/settings/Mailboxes.tsx — PATCH /mailboxes/{id} {color} — Shown; change not run.
- [~] Sender name — features/settings/Mailboxes.tsx — PATCH /mailboxes/{id} {displayName} — Shown; change not run.
- [~] Notifications select (Use my default, All new mail, VIPs only, None) — features/settings/Mailboxes.tsx — PATCH /mailboxes/{id} {notify} — Shown; change not run.
- [~] Pause / Resume — features/settings/Mailboxes.tsx — PATCH /mailboxes/{id} {paused} — Built; not run.
- [~] Mailbox order (`sortOrder`) — features/settings/Mailboxes.tsx — PATCH /mailboxes/{id} {sortOrder} — Move up/down in the row menu; not run.
- [~] Download again… (confirm) — features/settings/Mailboxes.tsx — POST /mailboxes/{id}/resync — Built; not run.
- [~] Remove… (confirm) — features/settings/Mailboxes.tsx — DELETE /mailboxes/{id} — Built; not run.
- [~] Reconnect button for auth_error, opens the reconnect dialog (also reachable by `?reconnect=<id>`) — features/settings/ReconnectDialog.tsx — see below — Built (also settings:mailboxes/reconnect:<id>); not seen.
- [~] Reconnect Gmail or Microsoft — features/settings/ReconnectDialog.tsx — POST /mailboxes/oauth/start {provider, loginHint, mailboxId}; the auth URL opens in the system browser — Built; not run.
- [~] Reconnect password mailbox (password) and JMAP mailbox (API token) — features/settings/ReconnectDialog.tsx — PUT /mailboxes/{id}/credentials — Built; not run.
- [x] Add mailbox: provider tiles (Google "Gmail, Google Workspace", Microsoft "Outlook, Microsoft 365", iCloud, WEB.DE, GMX, Yahoo, Fastmail, Other "T-Online, IONOS, any IMAP") — features/settings/AddMailbox.tsx — client-side
- [~] Add mailbox: email entry then provider discovery (45 s timeout) — features/settings/AddMailbox.tsx — POST /mailboxes/discover — Built; not run.
- [~] Add mailbox: choose auth method (oauth, oauth_device, app password) with a "Recommended" mark — features/settings/AddMailbox.tsx — POST /mailboxes/discover result — Built; not run.
- [~] Add Google or Microsoft mailbox by OAuth: "Finish signing in to {provider} in your browser", waiting state, "Open the sign-in page again" — features/settings/AddMailbox.tsx — POST /mailboxes/oauth/start {provider: gmail|microsoft, loginHint, returnTo}; [-] the provider redirect returns to `GET /api/v1/oauth/callback/{google|microsoft}` on the Hub, which redirects to the web app with `?mailboxAdded=<id>` or `?mailboxError=`; the native app must detect completion by polling GET /mailboxes instead — Built (system browser, polls GET /mailboxes); not run.
- [~] Add Microsoft mailbox by device code: show the user code with Copy code, "Open microsoft.com/devicelogin", poll every `interval` seconds, expired and error states — features/settings/AddMailbox.tsx — POST /mailboxes/oauth/device/start, GET /mailboxes/oauth/device/{flowId} — Built; not run.
- [~] Add a password mailbox: link to create an app password (`appPasswordUrl`), display name, optional server settings (username, IMAP and SMTP host, port, security none|ssl|starttls), "Checking the connection…" — features/settings/AddMailbox.tsx — POST /mailboxes {kind:"password"} — Built; not run. A POST longer than the app's 60 s HTTP timeout falls back to polling GET /mailboxes.
- [~] Add a JMAP mailbox: API token, "Create a token" link, session URL — features/settings/AddMailbox.tsx — POST /mailboxes {kind:"jmap"} — Built; not run.
- [~] Add-mailbox errors: auth_failed, provider_error, not_configured (admin hint), Hub unreachable — features/settings/AddMailbox.tsx — POST /mailboxes — Built; not run.
- [~] Add a password mailbox offline in engine mode (Google needs the Hub) — features/settings/AddMailbox.tsx — engine-local POST /mailboxes — Built; not run.
- [~] Post-add sync progress: "{email} is connected", pct% downloaded, "Add another" / "Done" — features/settings/SyncProgress.tsx — GET /mailboxes, WebSocket engine.status — Built; not run.
- [~] Opening the dialog with a preset provider or email — features/settings/AddMailbox.tsx — client-side — --open settings:mailboxes/add opens it; preset email not wired from other screens.
- [~] Toasts after OAuth: "Mailbox connected. Your mail is downloading now.", "{email} is connected again.", "Couldn't connect the mailbox. {reason}" — features/mail/Mail.tsx — GET /mailboxes (web reads `?mailboxAdded` / `?mailboxError`) — Shown in the add dialog flow; the main window has no equivalent hook yet.

### 7.6 Identities and signatures

- [x] List identities per mailbox with the default marked and "Make default" — features/settings/Identities.tsx — GET /identities, PATCH /identities/{id}
- [~] Delete an identity with confirm (every mailbox keeps at least one) — features/settings/Identities.tsx — DELETE /identities/{id} — Built; not run.
- [~] Edit name and Reply-to (validated) — features/settings/Identities.tsx — PATCH /identities/{id} — Built; not run.
- [~] Signature rich-text editor with "Save signature" and "Not saved yet" — features/settings/Identities.tsx — PATCH /identities/{id} (`signatureHtml`) — WebView2 editor shown; saving not run. No unsaved-signature warning when the window closes.
- [~] Several signatures per address (Hub with `signatures`): add, rename, delete and edit each (pictures and drawing included), "Save signatures"; "For new messages" / "For replies and forwards" (None or one of them) and "In replies, put the signature" above or below the quoted text, saved when picked; older Hubs keep the one signature editor. Composer: new mail gets the new-mail signature, replies and forwards the reply one, switching the sender swaps it for the kind of message, below-the-quote drafts keep [text][quote][signature], and More → Signature picks any of the sender's signatures or none — protocol signatureFor, features/settings/Identities.tsx — PATCH /identities/{id} (`signatures`, `signatureNewId`, `signatureReplyId`, `signaturePlacement`) — IdentitySignatures, DraftHtml (Core tests); app builds, not yet run against a Hub.
- [~] Signature pictures: "Add picture…" (PNG/JPEG/GIF as they are, BMP/WebP/HEIC/TIFF turned into PNG), pasted or dropped picture files, "Draw signature…" (pen, touch, mouse; Undo, Clear, "Upload an image instead"; 2× transparent PNG), click a picture and Delete or "Remove picture"; shown through the API, saved as `<img src="/api/v1/uploads/upl_…">`; the composer shows them in the signature and keeps that src in the draft — features/settings/SignaturePad.tsx, signaturePictures.ts — POST /uploads (`signature=picture|handwriting`), GET /uploads/{id} — SignaturePictures, SignatureInk, UploadSignaturePictureAsync (Core tests); app builds, not yet run against a Hub.
- [~] Signature library (capability `signatureLibrary`): Settings → Signatures with a preview per signature, name and used-by; New (starting points), Draw, Rename, Duplicate, Delete with Undo; editor with "Used by" and "Use for all addresses"; two library pickers per address; the compose window's signature menu lists the whole library — features/settings/Signatures.tsx — /signatures, PATCH /identities/{id} — SignatureLibrary (Core tests); app not yet built or run.
- [~] Add an address (alias, name) — features/settings/Identities.tsx — POST /identities — Built; not run.

### 7.7 Spaces

- [x] List with colour swatch and mailbox names — features/settings/Spaces.tsx — GET /spaces
- [~] New space / Edit dialog: name, colour (colour picker), mailbox multi-select — features/settings/Spaces.tsx — POST /spaces, PATCH /spaces/{id} — Built; not run.
- [~] Delete space with confirm — features/settings/Spaces.tsx — DELETE /spaces/{id} — Built; not run.
- [ ] Space `icon` field exists in the protocol (no UI control found in the web app) — packages/protocol/src/index.ts — POST /spaces — No control on Windows either, same as the web.

### 7.7a Signing certificates (docs/dev/SMIME.md)

- [~] Add a .p12 / .pfx file with its password; the Hub's error shown as it is — features/settings/Certificates.tsx — POST /smime — SigningTests (route); not run in the app
- [~] List with address, name, issuer, valid until; warning from 30 days before expiry and when expired; empty state — features/settings/Certificates.tsx — GET /smime
- [~] "Sign my messages" switch and remove with confirm — features/settings/Certificates.tsx — PATCH / DELETE /smime/{id}
- [~] "Signed" toggle next to From, only for an address with a certificate; `sign` saved with the draft only when changed — features/compose/Composer.tsx — drafts `sign` — SigningTests

### 7.8 Tags

- [x] Tag list with inline name save — features/settings/Tags.tsx — PATCH /tags/{id} — Renamed in place in a UI test.
- [~] Tag colour — features/settings/Tags.tsx — PATCH /tags/{id} — Shown; change not run.
- [x] Delete tag with confirm ("taken off n conversations") — features/settings/Tags.tsx — DELETE /tags/{id} — Confirm and delete run in a UI test.
- [x] Add a tag "New tag" (max 60 characters) — features/settings/Tags.tsx — POST /tags

### 7.9 Senders

- [~] Search box — features/settings/Senders.tsx — GET /senders — Shown; the dev Hub has no sender entries.
- [~] Filter chips with counts: All, VIP, Blocked, Always show images, Screener — features/settings/Senders.tsx — client-side — Shown; no entries to count.
- [~] Per-row toggles VIP, Blocked, Always show images — features/settings/Senders.tsx — commands sender.vip, sender.block, sender.allowImages — Built; not run (no entries).
- [~] Screener row buttons "Let in" and "Screen out" — features/settings/Senders.tsx — command sender.screen — Built; not run.
- [~] Clear a sender entry — features/settings/Senders.tsx — commands sender.* — Built; not run.
- [~] Every change shows a 6 s undo toast — features/settings/Senders.tsx — client-side — Built (snackbar Undo and Ctrl+Z); not run.

### 7.10 Split inbox

- [~] Split inbox on/off switch — features/settings/Splits.tsx — PATCH /settings {account:{splitInbox}} — Shown; change not run.
- [x] Tab list: built-in categories (people, notifications, newsletters, sorted automatically) and custom tabs — features/settings/Splits.tsx — GET /splits
- [~] Rename a tab inline — features/settings/Splits.tsx — PATCH /splits/{id} — Built; not run.
- [~] Edit a tab's query inline (search syntax) — features/settings/Splits.tsx — PATCH /splits/{id} — Built; not run.
- [~] Enable/disable a tab — features/settings/Splits.tsx — PATCH /splits/{id} — Shown; change not run.
- [~] Delete a tab with confirm — features/settings/Splits.tsx — DELETE /splits/{id} — Built; not run.
- [~] Add a tab (name up to 40 characters, query such as `from:@client.com`) — features/settings/Splits.tsx — POST /splits — Built; not run.

### 7.11 Templates

- [x] Template list — features/settings/Templates.tsx — GET /templates — Empty list shown.
- [~] New / Edit dialog: name, shortcut, optional subject, rich-text body — features/settings/Templates.tsx — POST /templates, PATCH /templates/{id} — Dialog with the rich-text editor opens; saving not run.
- [~] Delete with confirm — features/settings/Templates.tsx — DELETE /templates/{id} — Built; not run.

### 7.12 Rules (needs Hub capability `rules`; rules run on the Hub)

- [x] Rule list: name, "Test" chip, match summary, "matched n times", "last {when}" — features/settings/rules/RulesList.tsx — GET /rules — Empty list shown.
- [~] Enable/disable switch — features/settings/rules/RulesList.tsx — PATCH /rules/{id} — Built; not run.
- [~] Move up/down (swap `sortOrder`) — features/settings/rules/RulesList.tsx — PATCH /rules/{id} — Built; not run.
- [~] Delete with confirm — features/settings/rules/RulesList.tsx — DELETE /rules/{id} — Built; not run.
- [x] Rule editor: name — features/settings/rules/RuleEditor.tsx — POST /rules, PATCH /rules/{id} — Editor opens as a sub-page (also --open settings:rules/new); typing works.
- [~] Mode Live or Test (a rule with sending steps starts in Test) — features/settings/rules/RuleEditor.tsx — POST /rules — Built; not run.
- [~] "In mailboxes": All or chosen mailbox chips — features/settings/rules/RuleEditor.tsx — POST /rules — Built; not run.
- [~] Match "all of these match" or "any of these matches" — features/settings/rules/RuleEditor.tsx — POST /rules — Built; not run.
- [~] Conditions (max 20), Address: from, to, cc, reply_to, any_recipient with contains, not_contains, equals, domain, regex — features/settings/rules/ConditionEditor.tsx — POST /rules — Built; not run.
- [~] Conditions, Text: subject, body, attachment_name with contains, not_contains, equals, starts_with, ends_with, regex — features/settings/rules/ConditionEditor.tsx — POST /rules — Built; not run.
- [~] Conditions, Header: name plus exists, not_exists, contains, equals, regex — features/settings/rules/ConditionEditor.tsx — POST /rules — Built; not run.
- [~] Conditions, Attachments yes/no — features/settings/rules/ConditionEditor.tsx — POST /rules — Built; not run.
- [~] Conditions, Size larger/smaller in KB (1 to 1 000 000) — features/settings/rules/ConditionEditor.tsx — POST /rules — Built; not run.
- [~] Conditions, Time received (days plus from/to HH:MM, may wrap midnight) — features/settings/rules/ConditionEditor.tsx — POST /rules — Built; not run.
- [~] Conditions, Is a reply — features/settings/rules/ConditionEditor.tsx — POST /rules — Built; not run.
- [~] Conditions, Sent automatically — features/settings/rules/ConditionEditor.tsx — POST /rules — Built; not run.
- [~] "Except when" exceptions (max 20) — features/settings/rules/RuleEditor.tsx — POST /rules — Built; not run.
- [~] Advanced: match with a search query — features/settings/rules/RuleEditor.tsx — POST /rules (`query`) — Built; not run.
- [~] Steps in order with add menu, move up/down and remove — features/settings/rules/StepEditor.tsx — POST /rules — Built; not run.
- [~] Step Archive — features/settings/rules/StepEditor.tsx — POST /rules — Built; not run.
- [~] Step Move to folder — features/settings/rules/StepEditor.tsx — POST /rules — Built; not run.
- [~] Step Copy to folder — features/settings/rules/StepEditor.tsx — POST /rules — Built; not run.
- [~] Step Move to Spam — features/settings/rules/StepEditor.tsx — POST /rules — Built; not run.
- [~] Step Delete (Trash, or "Delete for good" with a custody copy) — features/settings/rules/StepEditor.tsx — POST /rules — Built; not run.
- [~] Step Capture (Hub only) — features/settings/rules/StepEditor.tsx — POST /rules — Built; not run.
- [~] Step Mark as read / Mark as unread — features/settings/rules/StepEditor.tsx — POST /rules — Built; not run.
- [~] Step Star / Remove star — features/settings/rules/StepEditor.tsx — POST /rules — Built; not run.
- [~] Step Tag — features/settings/rules/StepEditor.tsx — POST /rules — Built; not run.
- [~] Step Inbox tab (people, notifications, newsletters) — features/settings/rules/StepEditor.tsx — POST /rules — Built; not run.
- [~] Step Notify me (always, never) — features/settings/rules/StepEditor.tsx — POST /rules — Built; not run.
- [~] Step Send a notification (message text; also alert channels; Hub only) — features/settings/rules/StepEditor.tsx — POST /rules — Built; not run.
- [~] Step Redirect (to, subject prefix; Hub only) — features/settings/rules/StepEditor.tsx — POST /rules — Built; not run.
- [~] Step Forward (to, comment, as attachment, keep sent copy; Hub only) — features/settings/rules/StepEditor.tsx — POST /rules — Built; not run.
- [~] Step Reply automatically (text, keep sent copy; at most once a day per sender; Hub only) — features/settings/rules/StepEditor.tsx — POST /rules — Built; not run.
- [~] Step Call a web address (webhook URL; the payload has no message text; Hub only) — features/settings/rules/StepEditor.tsx — POST /rules — Built; not run.
- [~] Terminal steps (take the message out of its folder) may appear only once and run last; "Only one" and "Conflicts" labels — features/settings/rules/StepEditor.tsx — client-side validation — Built; not run.
- [~] "Skip the rules below this one" (`stopProcessing`) — features/settings/rules/RuleEditor.tsx — POST /rules — Built; not run.
- [~] Live test panel "Test against recent mail" (debounced 450 ms; last 50 messages; "Show all n messages"; "Can't tell yet" for undecided) — features/settings/rules/RuleTest.tsx — POST /rules/test — Built; not run.
- [~] Save — features/settings/rules/RuleEditor.tsx — POST /rules, PATCH /rules/{id} — Built; not run.
- [~] "Save and apply to mail I already have" (simulated in Test mode) — features/settings/rules/RuleEditor.tsx — POST /rules/{id}/apply — Built; not run.
- [~] Field-level server errors shown at the field (`parseFieldError`) — features/settings/rules/RuleEditor.tsx — 4xx responses of POST /rules — Built; not run.

### 7.13 Rule activity

- [x] Activity list, paged by 50 with "Show older" — features/settings/rules/Activity.tsx — GET /rules/activity — Empty list shown.
- [~] Filter by rule and by outcome (Done, Simulated, Skipped, Failed) — features/settings/rules/Activity.tsx — GET /rules/activity — Built; not run.
- [~] "Test" chip on simulated entries — features/settings/rules/Activity.tsx — GET /rules/activity — Built; not run.
- [~] Undo per reversible entry; shows "Undone {when}" — features/settings/rules/Activity.tsx — POST /rules/activity/{id}/undo — Built; not run.

### 7.14 Captured mail

- [x] Filter (All, Captured, Redirected, Deleted for good) and paged list — features/settings/rules/Captured.tsx — GET /rules/captured — Empty list shown.
- [~] Reader dialog (from, to, cc, received, mailbox, text) — features/settings/rules/Captured.tsx — GET /rules/captured/{id} — Built; not run.
- [~] Restore to mailbox — features/settings/rules/Captured.tsx — POST /rules/captured/{id}/restore — Built; not run.
- [~] Download .eml — features/settings/rules/Captured.tsx — GET /rules/captured/{id}/eml — Built; not run.
- [~] Delete with confirm — features/settings/rules/Captured.tsx — DELETE /rules/captured/{id} — Built; not run.
- [~] "Kept until {date}" and "Not available on this Hub yet" (501) — features/settings/rules/Captured.tsx — GET /rules/captured — Built; not run.

### 7.15 Sending queue (rule mail)

- [x] Filter (Needs you n, Not sent yet, All) — features/settings/rules/Queue.tsx — GET /rules/queue — Empty list shown.
- [~] Row with stage list (custody saved, taken out, ready to send, sent, done) and status (Waiting, Sending, Paused, Needs you, Sent, Put back) — features/settings/rules/Queue.tsx — GET /rules/queue — Built; not run.
- [~] Error class messages, bounce text, "n tries / next try" — features/settings/rules/Queue.tsx — GET /rules/queue — Built; not run.
- [~] Retry — features/settings/rules/Queue.tsx — POST /rules/queue/{id}/retry — Built; not run.
- [~] Change recipient — features/settings/rules/Queue.tsx — POST /rules/queue/{id}/recipients — Built; not run.
- [~] Cancel copy / Restore to mailbox (confirm) — features/settings/rules/Queue.tsx — POST /rules/queue/{id}/restore — Built; not run.
- [~] Download .eml — features/settings/rules/Queue.tsx — GET /rules/queue/{id}/eml — Built; not run.
- [~] "Sign in to {mailbox} again" link — features/settings/rules/Queue.tsx — client-side — Built; not run.
- [~] "Needs your attention" alerts, dismissable — features/settings/rules/OpenAlerts.tsx — GET /alerts, POST /alerts/{id}/dismiss — Built; not run.

### 7.16 Rule limits

- [~] Limits form: per rule per day, per mailbox per day, pause-after per minute, pause for minutes, keep removed mail days, activity log days, time zone select — features/settings/rules/RuleLimits.tsx — GET /rules/settings, PUT /rules/settings — Loaded values shown; saving not run. Time zones come from the zones Windows knows.

### 7.17 Notifications settings

- [~] Notify me about: All new mail, VIPs only, Nothing — features/settings/Notifications.tsx — PATCH /settings {account:{notifyMode}} — Built; not run.
- [~] Quiet hours: enable, start (default 22:00), end (default 07:00) — features/settings/Notifications.tsx — PATCH /settings {account:{quietHours}} — Built; not run.
- [~] "Show sender and subject on phones" — features/settings/Notifications.tsx — PATCH /settings {account:{notifyPreviewOnMobile}} — Built; not run.
- [~] This device: notifications on this computer — features/settings/Notifications.tsx — PATCH /settings {device:{notifications}} — Built; not run.
- [~] This device: Sound — features/settings/Notifications.tsx — PATCH /settings {device:{sound}} — Built; not run.
- [~] Default mail app (on Windows opens Default apps settings) — features/settings/Notifications.tsx, lib/desktop.ts — client-side (OS) — Opens ms-settings:defaultapps; Postern registers itself as a mail client (HKCU Postern.mailto, Capabilities, RegisteredApplications), so it is in the list. mailto: start verified in IntegrationTests.Mailto_IsRegisteredAndOpensCompose; picking it as default is a user step.
- [~] Desktop app options — features/settings/Notifications.tsx, lib/desktop.ts (`openDesktopOptions`) — client-side — Settings → Notifications → "This device": keep running in the tray, open at sign-in (HKCU Run), stored in desktop.json; built; not UI-tested (tray and sign-in start can't be automated here).
- [~] Alerts about rules: ntfy (server, topic, optional token), Discord (webhook), Gotify (server, token); enable; secret is write-only with "Remove it" — features/settings/Notifications.tsx — GET /alerts/channels, PUT /alerts/channels — Built; not run.
- [~] Send test alert — features/settings/Notifications.tsx — POST /alerts/channels/test — Built; not run.

### 7.18 Appearance

- [~] Theme: Light, Dark, System — features/settings/Appearance.tsx — PATCH /settings {account:{theme}} — Built; not run.
- [~] Accent colour swatches #3b6cf6, #4b63e6, #7a5af8, #d9467a, #e0623f, #169873, #0e7490, #17181c, plus a custom picker (default #3b6cf6) — features/settings/Appearance.tsx — PATCH /settings {account:{accent}} — Built; not run.
- [~] Density: comfortable, compact — features/settings/Appearance.tsx — PATCH /settings {account:{density}} — Built; not run.
- [~] Reading pane: Right, Bottom, Off — features/settings/Appearance.tsx — PATCH /settings {account:{readingPane}} — Built; not run.
- [~] "Fold messages you've read" (conversation view) — features/settings/Appearance.tsx — PATCH /settings {account:{conversationView}} — Built; not run.
- [~] Time format: System, 12-hour, 24-hour — features/settings/Appearance.tsx — PATCH /settings {account:{timeFormat}} — Built; not run.
- [~] Language: Settings → Account → Language, the account's `language` (System, English, Deutsch; synced) and under it "Language on this PC" (Same as your account, System, English, Deutsch; desktop.json); applied at start, with a restart notice — features/settings/General.tsx LanguageSection — PATCH /settings {account:{language}} — Built; not run. Resolution: Core AppLanguage (AppLanguageTests).

### 7.19 Reading and sending

- [~] Mark as read: When opened, After 2 seconds, Only when I say so — features/settings/Reading.tsx — PATCH /settings {account:{markReadOnOpen}} — Built; not run.
- [~] Pictures in messages: Ask every time, Load from people I know, Always load — features/settings/Reading.tsx — PATCH /settings {account:{remoteImages}} — Built; not run.
- [~] After archiving or deleting: next older, previous newer, back to list — features/settings/Reading.tsx — PATCH /settings {account:{afterArchive}} — Built; not run.
- [~] Split inbox switch — features/settings/Reading.tsx — PATCH /settings {account:{splitInbox}} — Built; not run.
- [~] Screener switch — features/settings/Reading.tsx — PATCH /settings {account:{screener}} — Built; not run.
- [~] Swipe left action (Archive, Move to Trash, Mark as read or unread, Star, Snooze, Nothing; default Archive) — features/settings/Reading.tsx — PATCH /settings {account:{swipeLeft}} — Built; not run.
- [~] Swipe right action (same options; default Mark as read or unread) — features/settings/Reading.tsx — PATCH /settings {account:{swipeRight}} — Built; not run.
- [~] Undo send: Off, 5, 10, 20, 30 seconds (default 10) — features/settings/Reading.tsx — PATCH /settings {account:{undoSendSeconds}} — Built; not run.
- [~] Default reply: Reply or Reply all — features/settings/Reading.tsx — PATCH /settings {account:{defaultReply}} — Built; not run.
- [~] Send with: Ctrl+Enter or Enter — features/settings/Reading.tsx — PATCH /settings {account:{sendShortcut}} — Built; not run.
- [~] "Keep a full copy of my mail on my Hub" (auto, always) — features/settings/Reading.tsx — PATCH /settings {account:{hubMailCopy}} — Built; not run.
- [ ] Device setting: cache days — features/settings/Reading.tsx — PATCH /settings {device:{cacheDays}} — No control in the web app either.
- [ ] Device setting: app lock — features/settings/Reading.tsx — PATCH /settings {device:{appLock}} — No control in the web app either.

### 7.20 Keyboard shortcuts settings

- [~] "Single-key shortcuts" switch — features/settings/Shortcuts.tsx — PATCH /settings {account:{shortcuts}} — Built; not run.
- [~] Per-action recorder with Change, Remove, Reset and conflict messages — features/settings/Shortcuts.tsx — PATCH /settings {account:{customShortcuts}} — Built; not run.
- [~] Send row that follows "Send with"; fixed keys listed — features/settings/Shortcuts.tsx — client-side — Built; not run.

### 7.21 AI assist (needs Hub capability `ai`)

- [~] "Show AI buttons" switch — features/settings/Ai.tsx — PATCH /settings {account:{aiEnabled}} — The dev Hub has no `ai` capability: the page shows "isn't turned on for your Hub" (verified); the switch is built.
- [~] AI service: Provider (Anthropic, or OpenAI-compatible/local), Model, Web address (OpenAI-compatible only), API key (write-only, `hasKey`), Save — features/settings/Ai.tsx — GET /ai/config, PUT /ai/config — Built; not run (no `ai` capability on the dev Hub).
- [x] Summarize a thread — features/mail/ThreadView.tsx — POST /ai/summarize — see 2.1: Reading_AiSummarize_OnlyWithTheCapabilityAndTheSetting; request and error path verified, no summary text without an AI provider on the dev Hub
- [x] Draft with AI — features/compose/ComposeWindow.tsx — POST /ai/draft — same as Compose "Draft a reply with AI": ComposeTests.AiDraft_OnlyWithTheCapabilityAndTheSetting; the request and its error path verified against the dev Hub, a successful draft's insertion not exercised (no AI provider there)

### 7.22 Admin (admin accounts only)

- [x] Status panel: version, running for, people, database, mail storage, free disk, web address, https, phone notifications, last backup — features/settings/Admin.tsx — GET /admin/status
- [~] Your Hub: name — features/settings/Admin.tsx — PATCH /admin/settings — Built; not run.
- [~] New accounts: By invite or Closed — features/settings/Admin.tsx — PATCH /admin/settings — Built; not run.
- [~] People list with role chips — features/settings/Admin.tsx — GET /admin/users — Built; not run.
- [~] Reset password (confirm; temporary password dialog) — features/settings/Admin.tsx — POST /admin/users/{id}/reset-password — Built; not run.
- [~] Enable / Disable a person (confirm) — features/settings/Admin.tsx — PATCH /admin/users/{id} {disabled} — Built; not run.
- [~] Change role Member/Admin — features/settings/Admin.tsx — PATCH /admin/users/{id} {role} — Built; not run.
- [~] Invite someone: optional email and role; "Invite ready" with copy link; expires in 7 days — features/settings/Admin.tsx — POST /admin/invites — Built; not run.
- [~] Open invites list with copy link and revoke — features/settings/Admin.tsx — GET /admin/invites, DELETE /admin/invites/{id} — Built; not run.
- [~] Sign-in with Google (client ID, secret, redirect URI with copy, steps; "Set in the Hub's configuration" when set by environment) — features/settings/Admin.tsx — GET /admin/providers, PUT /admin/providers/google — Built; not run.
- [~] Sign-in with Microsoft (client ID, tenant; same environment state) — features/settings/Admin.tsx — PUT /admin/providers/microsoft — Built; not run.
- [~] Mailboxes on your Hub: sync health table (mailbox, owner, status, messages, behind by, technical details) — features/settings/Admin.tsx — GET /admin/sync-health — Built; not run.
- [~] Not used by the web UI: delete user — core:api.ts (`admin.deleteUser`) — DELETE /admin/users/{id} (optional) — In the person's ⋯ menu; not run.

## 8. Notifications and everything else

### 8.1 Notifications

- [x] Receive notification events (kinds mail, followup, snooze, sendFailed, system) — features/notify.tsx — WebSocket `notification` message — WebSocket notification → AppSession.Notified.
- [x] System notification when the window is not focused and notifications are enabled and permitted: title, body, silent when Sound is off, subtitle = mailbox email — features/notify.tsx, lib/notifyRules.ts, lib/desktop.ts (`notify`) — WebSocket `notification`, setting `device.notifications` and `device.sound` — Windows App SDK notification with sender, subject, mailbox, Archive / Mark read / Reply buttons, silent when Sound is off; verified for new mail while minimized (IntegrationTests.NewMail_WhileAway_RaisesAWindowsNotification, screenshot notification-toast.png).
- [~] In-app toast when the window is visible, with an "Open" action; sendFailed shows an error toast for 5 s — features/notify.tsx — WebSocket `notification` — Notice with Open in the mail window; not UI-tested.
- [x] No notification when neither applies — lib/notifyRules.ts (`notifyChannel`) — client-side — DesktopRules.Channel (Core tests).
- [~] Notification click opens the thread: resolve by Message-ID header, retry up to 4 s, fall back to `threadId`; "That message isn't on this device yet. Try again in a moment." — features/notify.tsx, lib/desktop.ts (`onNotificationClick`) — GET /threads/lookup?messageIdHeader — Built (lookup with 4 s retry, threadId fallback, same wording); clicking a toast can't be automated here.
- [x] Respect notify mode (all, VIPs only, none), per-mailbox notify setting and quiet hours — lib/notifyRules.ts — settings `notifyMode`, `quietHours`, mailbox `notify` — Decided by the Hub before it sends the event (hub notifyDecision); the app doesn't filter twice.
- [-] Web push registration — lib/push.ts — [-] service worker `webPush`; POST /devices/current/push with kind `webpush` is browser-only. The Windows app can register kind `unifiedpush` or `relay` if the Hub supports it, or rely on the local engine's WebSocket while running (to confirm) — service-worker web push is browser-only; the Windows app gets notification events over the engine WebSocket while it runs (tray keeps it running)
- [-] Unregister push on sign-out — lib/push.ts — DELETE /devices/current/push — no push registration to remove (see above)

### 8.2 Badge, title and tray

- [x] Unread badge from the inbox unread count on the taskbar icon (desktop bridge `setBadge`) — lib/desktop.ts — GET /counts — Taskbar overlay icon (ITaskbarList3; badges need package identity), seen in notification-toast.png; tray tooltip too.
- [x] Window title `(n) Place · Postern` — app/App.tsx — client-side
- [-] Menu commands sent to the app (desktop bridge `setMenuCommands`, `onCommand`) — lib/desktop.ts — client-side — no Electron-style menu bridge; the palette, jump list and tray cover it
- [~] Resume handling after sleep (`onResume`): reconnect WebSocket, pull changes, retry queue, revalidate lists — lib/desktop.ts, core:sync — GET /sync/changes, WebSocket /ws — reconnect on resume; not tested
- [~] App status (`getAppStatus`) and "change Hub" (`changeHub`) — lib/desktop.ts — client-side — "Use a different Hub" on the unreachable page; status in Settings

### 8.3 Sync and connection

- [x] Bootstrap on first start — core:sync — GET /sync/bootstrap — "bootstrap in 50 ms" in the log of every run
- [x] Incremental sync from a cursor — core:sync — GET /sync/changes?cursor&limit — new mail and changes show up in every action test
- [x] WebSocket connection with `{type:"auth", token}` first message; handles `hello`, `engine.status`, `changes`, `notification`, `pairingRequest` — core:sync/ws.ts — WebSocket /ws — live changes and the notification test
- [~] Poll every 45 s when the WebSocket is not live — core:sync — GET /sync/changes
- [x] Apply changes to threads, messages, counts, folders, tags, mailboxes, settings — core:sync — GET /sync/changes
- [~] Engine info and capabilities (`ai`, `rules`, `sendWithDraft`, etc.) — core:api.ts — GET /info
- [~] Engine health check — apps/windows — GET /healthz
- [x] Local sign-in token exchange with the engine — core:api.ts — GET /auth/local?token — the app signs in to its own engine on every start (log "engine ready")
- [~] Connection pill: "You're offline. Changes are sent when you're back." / "Can't reach your Hub. Changes are sent when it's back." (shown after 20 s of connecting; dismissable) — features/shell/ConnectionPill.tsx — WebSocket state — connection bar; the Hub is always reachable in tests
- [~] Hub unreachable splash "Can't reach your Hub" with retry steps 5, 10, 20, 30, 60 s, "Try again now", "Use a different Hub" — features/shell/Unreachable.tsx — GET /info
- [~] Engine signed-out splash "This computer is signed out." with "Sign in again" — features/shell/SignedOut.tsx — GET /auth/session
- [~] Restarting notice "Postern is restarting…" — features/shell/Restarting.tsx — engine.status
- [~] Error boundaries per pane so a failure in one pane does not blank the app — components/ErrorBoundary.tsx — client-side — unhandled errors are logged instead of closing the app
- [~] Offline behaviour: reads from the local store, writes queued — core:outbox.ts — engine-local routes

### 8.4 Sign-in and account lifecycle

- [~] Sign in through the Hub's own sign-in page in a window and keep a device token (Windows: DPAPI) — apps/windows — POST /auth/app-code (browser session), POST /auth/app-token (PKCE); [-] app-code is a browser-session endpoint, the Windows app must open the Hub page in WebView2 and complete the PKCE exchange — browser sign-in with PKCE and a DPAPI-protected token; tests use a token file (--dev-token-file)
- [~] Sign in by connecting from a signed-in device (pairing): enter or scan code, poll until approved or denied — features/auth/PairPage.tsx — POST /pairing/claim, GET /pairing/claims/{id}?pollToken (poll every 2 s)
- [-] Password sign-in with TOTP or recovery code (web login page; not shown in engine mode) — features/auth/LoginPage.tsx — POST /auth/login — not shown in engine mode (the Hub's own page handles it)
- [-] Passkey sign-in — features/auth/LoginPage.tsx — [-] POST /auth/passkeys/login/begin and /finish need a browser WebAuthn ceremony over https
- [-] OIDC sign-in — features/auth/LoginPage.tsx — [-] GET /auth/oidc/start redirects to the identity provider and sets a cookie; needs a browser
- [-] First-run setup (create the admin account) — features/auth/SetupPage.tsx — POST /setup (Hub only; not shown in engine mode) — Hub only
- [-] Accept an invite: look up the code and register — features/auth/InvitePage.tsx — GET /auth/invites/{code}, POST /auth/register — done on the Hub's page in the browser
- [~] App login page with PKCE and password re-confirm — features/auth/AppLoginPage.tsx — POST /auth/app-code, POST /auth/app-token
- [x] Session check on start — core:api.ts — GET /auth/session
- [~] Sign out: remove the token and delete local engine data (`%LOCALAPPDATA%\Postern`) — apps/windows, features/settings/Account.tsx — POST /auth/logout — asks first; not UI-tested (it would end the test account's session)
- [~] Vault: native device sessions fetch mailbox credentials from the Hub — core:api.ts — GET /vault/mailboxes ([-] 403 for browser sessions; native only)

### 8.5 Time, language and display

- [x] Date formats `formatListDate`, `formatFullDate`, `formatFutureDate`, `formatTime`, honouring 12 h and 24 h — core:util/dates.ts — client-side — list, reader and picker dates in the system locale (German on the build machine)
- [~] Locale from the `language` setting (or this PC's override) or the system — lib/i18n.ts — client-side — Localizer at start
- [x] Accent colour and theme applied to the whole app, including derived accent tones — lib/theme.ts — client-side — light and dark sweeps; the app theme is set at start so code-built parts follow it
- [~] Density affects list rows and spacing — lib/theme.ts — client-side
- [x] Avatars from initials with a colour from the address — components/ui.tsx — client-side — same Avatar as the reading pane and account button (List_Avatars, reader-avatars-*)
- [~] Copy-to-clipboard toasts such as "Address copied" — components/ui.tsx — client-side
- [x] Confirm dialogs for destructive actions — components/ui.tsx — client-side — "Stop and edit" confirm (DraftsAndScheduled)
- [~] Contacts lookup used by compose autocomplete — core:api.ts — GET /contacts?q&limit
- [x] Mark sender, tag and folder data refreshed from sync — core:sync — GET /sync/changes — a new tag shows in the sidebar and the reader (ContextMenu)
- [x] Keyboard focus management and accessible names for lists, dialogs and toasts — all features — client-side — every UI test drives the app through UI Automation names and AutomationIds

### 8.6 Folders, marks and misc API use

- [~] Folder list and per-folder prefs (favorite, hidden, sort order, color) from the server — core:api.ts — GET /folders, bootstrap folderPrefs, change feed folderPref — Favorites section, hidden folders left out (shown dimmed with "Show hidden folders"), colour tints the folder icon (MailState / FolderStateTests)
- [~] Favorite / hide / color a folder — features/mail/FolderMenu.tsx — PATCH /folders/{id} {favorite, hidden, color} — sidebar folder menu (right-click, Shift+F10); mailbox menu: Inbox in Favorites, Show hidden folders; built, not UI-tested
- [~] Create, rename, move and delete a folder — features/mail/FolderMenu.tsx, folderModel.ts — POST /folders, PUT /folders/{id}, DELETE /folders/{id} — New folder / New subfolder / New folder in Inbox, Rename…, Move to… (valid parents and Top level), Delete folder… (names subfolders and what happens to the mail per Mailbox.folderDelete), drag a folder onto a folder or its mailbox to nest it; the open folder follows an IMAP rename's new id (FolderModel in Core tests; dialogs not UI-tested)
- [~] Marks (engine-only use): read and post — core:api.ts — GET /marks, POST /marks — the engine handles marks
- [ ] Contacts get/update (defined, not used by the web UI) — core:api.ts — GET /contacts/{id}, PATCH /contacts/{id} — not used by the web UI either
- [~] Resync of a mailbox after a failure — features/settings/Mailboxes.tsx — POST /mailboxes/{id}/resync — Settings → Mailboxes
- [x] Default mail app / mailto handler registration on Windows — lib/desktop.ts — client-side (OS) — HKCU registration at start (not in test data folders; test names with --register-test, verified and cleaned by IntegrationTests.Mailto_IsRegisteredAndOpensCompose); "Choose default mail app" opens Windows Settings.
- [~] Export settings — features/settings/Account.tsx — GET /account/export — Settings → Account
- [~] Open attachment and downloads save to a user-chosen or Downloads folder — lib/desktop.ts — GET /attachments/{id}?download=1, GET /messages/{id}/raw, GET /rules/captured/{id}/eml, GET /rules/queue/{id}/eml — Attachments (open, Save as, Save all) and "Save as .eml" use a chosen folder or file through the Windows App SDK pickers; captured/queue .eml not checked here.

### 8.7 Windows integration (no web counterpart)

- [x] One Postern per user: a second start (shortcut, mailto: link, jump list task, notification) hands over to the running one and exits — AppInstance.FindOrRegisterForKey("main"; Debug test runs with POSTERN_APP_DATA get "main-<hash of the data folder>") — verified with a mailto: start in IntegrationTests.Mailto_IsRegisteredAndOpensCompose
- [~] Notification buttons Archive, Mark read (POST /commands) and Reply (compose reply window); body click opens the thread in the main window — built; the toast's buttons render (notification-toast.png), pressing them can't be automated here
- [~] Tray icon (Shell_NotifyIcon) with Open Postern, New message, Quit; "Keep Postern running in the background" hides the window on close — built; not UI-tested
- [~] "Open Postern when you sign in to Windows" (HKCU Run value, written only when the user turns it on; starts with --background) — built; switched off in test runs
- [x] Jump list tasks New message (--compose) and Inbox (--inbox) via ICustomDestinationList (Windows.UI.StartScreen.JumpList needs package identity) — log "taskbar: jump list set" and a "Recent" category of the last opened conversations (--thread ID), left out while App Lock is on
- [x] App Lock with Windows Hello (UserConsentVerifierInterop for the window), device setting `appLock` (iOS/Mac), "Lock" after 0/1/5/15/60 min in the background, on Windows lock/sleep and at start; other windows hidden while locked — DesktopGuard, AppLock, DesktopNativeTests.Desktop_AppLock
- [x] Screen-capture exclusion (SetWindowDisplayAffinity WDA_EXCLUDEFROMCAPTURE on every Postern window), encrypted local mail index (engine POSTERN_CACHE_KEY, key kept with DPAPI), global "New message" shortcut (RegisterHotKey, off by default), taskbar badge Inbox/Off
- [x] Attachments with a Windows preview handler (IPreviewHandler, as Explorer's preview pane) open in a preview window; pictures and PDFs keep Postern's own viewer; programs, scripts and web pages never
- [x] "Mark all as read" on a sidebar row's right-click menu
- [-] Windows Search integration: would need a protocol handler and indexer registration that unpackaged apps can't do cleanly, and would put mail text in the system index; Postern's own search covers it
- [~] Pairing request from the engine opens the approval dialog over the main window — built; triggered by the WebSocket pairing request
- [~] Zero-access (docs/dev/ZERO-ACCESS.md, phase 2): P-256 device key (DPAPI, Services/KeyStore.cs) registered with PUT /devices/current/key at every start; `device_key` on the app-login URL and the account key from `sealedAccountKey` kept with DPAPI; the key goes to the engine as POSTERN_ACCOUNT_KEY (and PUT /engine/account-key when the engine still reports locked); pairing approvals seal it to the new device's `publicKey`; "Unlock your mail" asks for the password on `account.locked` / a locked hello / 423 (POST /engine/unlock); sign-out deletes both keys — sealed-box vectors in ZeroAccessTests (shared with Go and TypeScript); dialogs not run on Windows yet
- [~] Accent colour (setting `accent`, default #2f5fe8) recolours the app's accent brushes — seen in the log ("accent: … (n brushes)"); other accents not screenshot-checked

