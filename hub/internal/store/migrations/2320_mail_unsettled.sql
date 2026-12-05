-- mail-core: new mail stored but not yet announced. Owner: mail-core.
--
-- On the Hub new mail is held back from the change feed until mute and the
-- automation rules ran (mail/notify.go). The ids are written here in the
-- transaction that stores the mail and removed in the one that announces it,
-- so a Hub that stops in between announces (and notifies) that mail at the
-- next sync step instead of never. Normally empty.
CREATE TABLE mail_unsettled (
  message_id TEXT PRIMARY KEY,
  mailbox_id TEXT NOT NULL,
  created_at TEXT NOT NULL
) WITHOUT ROWID;
CREATE INDEX mail_unsettled_mailbox ON mail_unsettled(mailbox_id);
