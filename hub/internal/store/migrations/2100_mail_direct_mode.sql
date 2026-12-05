-- mail-core: direct mode (docs/dev/DIRECT-MODE.md §4, §5, §7). Owner: mail-core.

-- Per-message state keyed by the normalized Message-ID header (lowercase, no
-- <>). Messages without a Message-ID use "id:<message id>". Thread state
-- (pinned, muted, screened, snoozed_until, follow_up_at on mail_threads) is
-- derived from the marks of the thread's messages. Rows without state are
-- deleted.
CREATE TABLE mail_marks (
  user_id           TEXT NOT NULL,
  message_id_header TEXT NOT NULL,
  id                TEXT NOT NULL,
  pinned            INTEGER NOT NULL DEFAULT 0,
  muted             INTEGER NOT NULL DEFAULT 0,
  screened          INTEGER NOT NULL DEFAULT 0,
  snoozed_until     TEXT,
  follow_up_at      TEXT,
  follow_up_set_at  TEXT,
  updated_at        TEXT NOT NULL,
  PRIMARY KEY (user_id, message_id_header)
) WITHOUT ROWID;
CREATE INDEX mail_marks_snoozed ON mail_marks(snoozed_until) WHERE snoozed_until IS NOT NULL;
CREATE INDEX mail_marks_followup ON mail_marks(follow_up_at) WHERE follow_up_at IS NOT NULL;
CREATE INDEX mail_marks_muted ON mail_marks(user_id) WHERE muted = 1;

-- The mark key of every message (see above), for lookups by Message-ID.
ALTER TABLE mail_messages ADD COLUMN mark_key TEXT NOT NULL DEFAULT '';
UPDATE mail_messages SET mark_key = CASE WHEN message_id_header = '' THEN 'id:' || id ELSE lower(message_id_header) END;
CREATE INDEX mail_messages_mark ON mail_messages(user_id, mark_key);

-- Per-sender decisions (contact statistics stay in mail_contacts).
CREATE TABLE mail_senders (
  user_id      TEXT NOT NULL,
  email        TEXT NOT NULL,                    -- lowercase
  id           TEXT NOT NULL,
  vip          INTEGER NOT NULL DEFAULT 0,
  blocked      INTEGER NOT NULL DEFAULT 0,
  allow_images INTEGER NOT NULL DEFAULT 0,
  screening    TEXT NOT NULL DEFAULT 'none',
  updated_at   TEXT NOT NULL,
  PRIMARY KEY (user_id, email)
) WITHOUT ROWID;

-- Folder favorites / hidden / order keyed by the deterministic folder id
-- (kept even while no folder row with that id exists).
CREATE TABLE mail_folder_prefs (
  user_id    TEXT NOT NULL,
  folder_id  TEXT NOT NULL,
  mailbox_id TEXT NOT NULL DEFAULT '',
  favorite   INTEGER NOT NULL DEFAULT 0,
  hidden     INTEGER NOT NULL DEFAULT 0,
  sort_order INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (user_id, folder_id)
) WITHOUT ROWID;

-- The Hub's mail copy (DIRECT-MODE.md §7): which mode a mailbox's sync
-- state belongs to, "full" (all folders, bodies) or "watch" (inbox headers of
-- the last 7 days).
ALTER TABLE mail_mailboxes ADD COLUMN sync_mode TEXT NOT NULL DEFAULT 'full';
