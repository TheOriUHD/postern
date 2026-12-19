-- Batches 2E/2K: "notify me about replies" (a mark, cached on the thread
-- like muted), per-folder notifications, a sound per mailbox, and the BIMI
-- brand logos of sender domains.
ALTER TABLE mail.mail_marks ADD COLUMN notify_replies INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail.mail_threads ADD COLUMN notify_replies INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail.mail_folder_prefs ADD COLUMN notify INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail.mail_mailboxes ADD COLUMN sound TEXT NOT NULL DEFAULT 'default';

-- One row per sender domain (registrable domain): its BIMI logo (SVG, ""
-- when it has none), whether a Verified Mark Certificate backs it, and when
-- it was looked up (rows are refreshed after a day, failures after an hour).
CREATE TABLE mail.mail_bimi (
  domain     TEXT PRIMARY KEY,
  svg        BLOB,
  verified   INTEGER NOT NULL DEFAULT 0,
  checked_at TEXT NOT NULL
) WITHOUT ROWID;
