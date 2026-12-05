-- mail-compose: uploads, drafts, outbox, templates, Smart From history.

-- Files uploaded for drafts. The bytes live vault-sealed under
-- <BlobDir>/uploads/<user_id>/<id>; unreferenced uploads are removed after 24 h.
CREATE TABLE compose_uploads (
  id           TEXT PRIMARY KEY,
  user_id      TEXT NOT NULL,
  filename     TEXT NOT NULL,
  content_type TEXT NOT NULL,
  size         INTEGER NOT NULL,
  content_id   TEXT,
  created_at   TEXT NOT NULL
);
CREATE INDEX compose_uploads_user ON compose_uploads(user_id, created_at);

-- Drafts. state 'queued' means the draft sits in the outbox (hidden from
-- /drafts until the send is canceled; deleted once sent).
CREATE TABLE compose_drafts (
  id             TEXT PRIMARY KEY,
  user_id        TEXT NOT NULL,
  state          TEXT NOT NULL DEFAULT 'draft' CHECK (state IN ('draft', 'queued')),
  identity_id    TEXT,
  thread_id      TEXT,
  data           TEXT NOT NULL, -- JSON: recipients, subject, html, text, reply/forward metadata
  created_at     TEXT NOT NULL,
  updated_at     TEXT NOT NULL,
  last_device_id TEXT
);
CREATE INDEX compose_drafts_user ON compose_drafts(user_id, state, updated_at);

CREATE TABLE compose_draft_uploads (
  draft_id  TEXT NOT NULL REFERENCES compose_drafts(id) ON DELETE CASCADE,
  upload_id TEXT NOT NULL REFERENCES compose_uploads(id) ON DELETE CASCADE,
  position  INTEGER NOT NULL,
  PRIMARY KEY (draft_id, upload_id)
);
CREATE INDEX compose_draft_uploads_upload ON compose_draft_uploads(upload_id);

-- Outbox: undo window, send later, retries. message_id_header is fixed when
-- the item is created so retries reuse the same Message-ID.
-- submit_started_at is persisted right before the provider call; an item found
-- in 'sending' with it set after a restart may have been delivered and is
-- never re-sent automatically.
CREATE TABLE compose_outbox (
  id                TEXT PRIMARY KEY,
  user_id           TEXT NOT NULL,
  draft_id          TEXT NOT NULL,
  identity_id       TEXT NOT NULL,
  mailbox_id        TEXT NOT NULL,
  subject           TEXT NOT NULL,
  to_json           TEXT NOT NULL,
  status            TEXT NOT NULL CHECK (status IN ('scheduled', 'sending', 'sent', 'failed', 'canceled')),
  send_at           TEXT NOT NULL,
  is_undo_window    INTEGER NOT NULL DEFAULT 0,
  error             TEXT,
  attempts          INTEGER NOT NULL DEFAULT 0,
  message_id_header TEXT NOT NULL,
  follow_up_at      TEXT,
  submit_started_at TEXT,
  sent_at           TEXT,
  sent_message_id   TEXT,
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL
);
CREATE INDEX compose_outbox_user ON compose_outbox(user_id, status, send_at);
CREATE INDEX compose_outbox_due ON compose_outbox(status, send_at);
CREATE UNIQUE INDEX compose_outbox_active_draft ON compose_outbox(draft_id)
  WHERE status IN ('scheduled', 'sending', 'failed');

CREATE TABLE compose_templates (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL,
  name       TEXT NOT NULL,
  shortcut   TEXT,
  subject    TEXT,
  html       TEXT NOT NULL,
  sort_order INTEGER NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX compose_templates_user ON compose_templates(user_id, sort_order);

-- Smart From memory: which identity the user last wrote to a recipient with.
CREATE TABLE compose_sent_history (
  user_id      TEXT NOT NULL,
  email        TEXT NOT NULL, -- lowercased recipient address
  domain       TEXT NOT NULL, -- lowercased recipient domain
  identity_id  TEXT NOT NULL,
  use_count    INTEGER NOT NULL,
  last_used_at TEXT NOT NULL,
  PRIMARY KEY (user_id, email, identity_id)
);
CREATE INDEX compose_sent_history_domain ON compose_sent_history(user_id, domain);
