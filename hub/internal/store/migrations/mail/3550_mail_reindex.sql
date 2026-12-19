-- Progress of the one-time attachment-text reindex of mail stored before
-- attachment contents were searchable: per mailbox, the highest message
-- number done, and whether the pass finished.
CREATE TABLE mail.mail_reindex (
  user_id    TEXT NOT NULL,
  mailbox_id TEXT NOT NULL,
  last_n     INTEGER NOT NULL DEFAULT 0,
  done       INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (user_id, mailbox_id)
) WITHOUT ROWID;
