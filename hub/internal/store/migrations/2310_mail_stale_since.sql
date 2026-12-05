-- mail-core: unmatched leftovers of a folder reset. Owner: mail-core.

-- When a message's ref became invalid (stale = 1): at a folder reset (the
-- server changed UIDVALIDITY) or after the engine moved it to another folder.
-- A stale message is matched again by Message-ID when its folder is synced.
-- Once a reset folder has been re-read completely, messages that were stale
-- since before that reset and found no match no longer exist there: they are
-- removed (mail/sink.go: dropUnmatchedStale). Messages that went stale later
-- (a move made meanwhile) are left to the normal matching. NULL = stale since
-- before this column existed.
ALTER TABLE mail_messages ADD COLUMN stale_since TEXT;
