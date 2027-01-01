-- Actions that can be taken back exactly (mail/restore.go): per command, what
-- each message looked like before and after it. Folder ids as JSON; the seen
-- columns are NULL when the command didn't change the read state. Pruned
-- after 30 days.
CREATE TABLE mail.mail_undo (
  user_id     TEXT NOT NULL,
  command_id  TEXT NOT NULL,
  message_id  TEXT NOT NULL,
  folders_before TEXT NOT NULL,
  folders_after  TEXT NOT NULL,
  seen_before INTEGER,
  seen_after  INTEGER,
  at          TEXT NOT NULL,
  PRIMARY KEY (user_id, command_id, message_id)
) WITHOUT ROWID;
CREATE INDEX mail.mail_undo_message ON mail_undo(user_id, message_id, at);
CREATE INDEX mail.mail_undo_at ON mail_undo(user_id, at);

-- The provider queue (mail/ops.go): started: a call to the provider began (a
-- retry, also after a restart, looks before it repeats a copy); parked: this
-- operation waits without holding up operations on other messages; refusals,
-- refused_at: how often and since when the server has been refusing it.
ALTER TABLE mail.mail_ops ADD COLUMN started INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail.mail_ops ADD COLUMN parked INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail.mail_ops ADD COLUMN refusals INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail.mail_ops ADD COLUMN refused_at TEXT NOT NULL DEFAULT '';

-- Moves into another mailbox (mail/crossmove.go), one row per message until
-- the copy is confirmed and the original is on its way to the trash, or it is
-- given up (failed = 1, kept until the command's notification went out).
CREATE TABLE mail.mail_moves (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id    TEXT NOT NULL,
  mailbox_id TEXT NOT NULL, -- where the original is
  command_id TEXT NOT NULL DEFAULT '',
  message_id TEXT NOT NULL,
  thread_id  TEXT NOT NULL DEFAULT '',
  folder_id  TEXT NOT NULL, -- the target folder
  copied     INTEGER NOT NULL DEFAULT 0,
  started_at TEXT NOT NULL DEFAULT '', -- last time the copy was begun
  attempts   INTEGER NOT NULL DEFAULT 0,
  refusals   INTEGER NOT NULL DEFAULT 0,
  refused_at TEXT NOT NULL DEFAULT '',
  failed     INTEGER NOT NULL DEFAULT 0,
  next_at    TEXT NOT NULL,
  last_error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX mail.mail_moves_message ON mail_moves(user_id, message_id);
CREATE INDEX mail.mail_moves_due ON mail_moves(next_at);

-- One-time repairs of stored data that have run (mail/copies.go).
CREATE TABLE mail.mail_heal (
  name    TEXT PRIMARY KEY,
  done_at TEXT NOT NULL
) WITHOUT ROWID;
