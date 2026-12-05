-- mail-core: Message-IDs this user's account already had. Owner: mail-core.
--
-- The new-mail rule (mail/notify.go isNewMail) treats a message as new only
-- when the account never had it. While a message is stored, mail_messages
-- answers that; this table remembers it after the row is gone (watch mode
-- drops what leaves the inbox, a move by another client expunges it, a
-- mailbox is removed) and remembers what was notified. Only messages whose
-- Date is recent enough to ever count as new again are written, and rows
-- older than 7 days are pruned whenever rows are written, so the table holds
-- at most a few days of one user's incoming mail.
--
-- account is the mailbox's email address (lowercase), not its id: the same on
-- the Hub and on devices, and after a mailbox was removed and added again. A
-- copy that reaches a second account of the user is new to that account (its
-- rules run) but is notified once ('notified' rows are checked per user).
CREATE TABLE mail_known_ids (
  user_id  TEXT NOT NULL,
  mark_key TEXT NOT NULL, -- normalized Message-ID (mail_messages.mark_key)
  account  TEXT NOT NULL,
  reason   TEXT NOT NULL, -- 'removed' | 'notified'
  at       TEXT NOT NULL,
  PRIMARY KEY (user_id, mark_key, account, reason)
) WITHOUT ROWID;
CREATE INDEX mail_known_ids_at ON mail_known_ids(user_id, at);
