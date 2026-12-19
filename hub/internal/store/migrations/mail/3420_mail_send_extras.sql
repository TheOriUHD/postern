-- Send and archive, read receipts, template files, reactions, "no reply yet"
-- nudges (protocol capabilities sendAndArchive, readReceipts,
-- templateAttachments, reactions, nudges).

-- Archive the replied-to / forwarded conversation once the item is sent.
ALTER TABLE mail.compose_outbox ADD COLUMN archive INTEGER NOT NULL DEFAULT 0;

-- Files that belong to a template (kept by upload housekeeping while the
-- template exists; POST /templates/{id}/use copies them for a draft).
CREATE TABLE mail.compose_template_uploads (
  template_id TEXT NOT NULL,
  upload_id   TEXT NOT NULL,
  position    INTEGER NOT NULL,
  PRIMARY KEY (template_id, upload_id)
) WITHOUT ROWID;
CREATE INDEX mail.compose_template_uploads_upload ON compose_template_uploads(upload_id);

-- The user's answer to a sender's read-receipt request: "sent" | "declined".
CREATE TABLE mail.mail_read_receipts (
  user_id     TEXT NOT NULL,
  message_id  TEXT NOT NULL,
  state       TEXT NOT NULL,
  answered_at TEXT NOT NULL,
  PRIMARY KEY (user_id, message_id)
) WITHOUT ROWID;

-- Reaction mails (Gmail's email-reaction format) seen when a body was
-- stored: message_id reacts with emoji to the message whose Message-ID is
-- target_mid.
CREATE TABLE mail.mail_reactions (
  user_id    TEXT NOT NULL,
  message_id TEXT NOT NULL,
  target_mid TEXT NOT NULL,
  emoji      TEXT NOT NULL,
  from_email TEXT NOT NULL,
  from_name  TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (user_id, message_id)
) WITHOUT ROWID;
CREATE INDEX mail.mail_reactions_target ON mail_reactions(user_id, target_mid);

-- "No reply yet" suggestions the user dismissed; last_message_at is the
-- thread's newest message then (a newer message brings the thread back).
CREATE TABLE mail.mail_nudge_dismissals (
  user_id         TEXT NOT NULL,
  thread_id       TEXT NOT NULL,
  last_message_at TEXT NOT NULL,
  PRIMARY KEY (user_id, thread_id)
) WITHOUT ROWID;
