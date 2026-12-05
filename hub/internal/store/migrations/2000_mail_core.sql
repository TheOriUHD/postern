-- mail-core schema (migration range 2000-2499). Owner: mail-core.
-- Every table is scoped by user_id; no foreign keys to other subsystems.

CREATE TABLE mail_mailboxes (
  id                TEXT PRIMARY KEY,
  user_id           TEXT NOT NULL,
  email             TEXT NOT NULL,
  display_name      TEXT NOT NULL DEFAULT '',
  provider          TEXT NOT NULL,
  provider_label    TEXT NOT NULL DEFAULT '',
  color             TEXT NOT NULL DEFAULT '#3b6cf6',
  status            TEXT NOT NULL DEFAULT 'connecting',
  status_message    TEXT NOT NULL DEFAULT '',
  last_sync_at      TEXT,
  backfill_done     INTEGER NOT NULL DEFAULT 0,
  backfill_progress REAL NOT NULL DEFAULT 0,
  live_since        TEXT,                        -- when the initial backfill finished
  notify            TEXT NOT NULL DEFAULT 'default',
  sort_order        INTEGER NOT NULL DEFAULT 0,
  paused            INTEGER NOT NULL DEFAULT 0,
  config            TEXT NOT NULL DEFAULT '{}',  -- non-secret connection settings (JSON)
  credentials       BLOB,                        -- vault.Seal(JSON), aad "mailbox-cred:<id>"
  creds_version     INTEGER NOT NULL DEFAULT 0,
  sync_state        BLOB,                        -- adapter's opaque cursor
  caps              TEXT NOT NULL DEFAULT '{}',  -- last known provider.Caps (JSON)
  resyncing         INTEGER NOT NULL DEFAULT 0,
  last_error        TEXT NOT NULL DEFAULT '',
  last_error_at     TEXT,
  auth_notified     INTEGER NOT NULL DEFAULT 0,
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL
);
CREATE INDEX mail_mailboxes_user ON mail_mailboxes(user_id, sort_order);

CREATE TABLE mail_folders (
  id               TEXT PRIMARY KEY,
  user_id          TEXT NOT NULL,
  mailbox_id       TEXT NOT NULL,
  remote_id        TEXT NOT NULL,
  name             TEXT NOT NULL,
  path             TEXT NOT NULL,
  parent_remote_id TEXT NOT NULL DEFAULT '',
  role             TEXT NOT NULL DEFAULT 'custom',
  selectable       INTEGER NOT NULL DEFAULT 1,
  remote_total     INTEGER NOT NULL DEFAULT -1,
  remote_unread    INTEGER NOT NULL DEFAULT -1,
  favorite         INTEGER NOT NULL DEFAULT 0,
  hidden           INTEGER NOT NULL DEFAULT 0,
  sort_order       INTEGER NOT NULL DEFAULT 0,
  reset_at         TEXT,                         -- ResetFolder: refs invalid, reconciling by Message-ID
  created_at       TEXT NOT NULL,
  UNIQUE (mailbox_id, remote_id)
);
CREATE INDEX mail_folders_user ON mail_folders(user_id, mailbox_id);

-- n is the stable integer key used as the FTS rowid.
CREATE TABLE mail_messages (
  n                  INTEGER PRIMARY KEY,
  id                 TEXT NOT NULL UNIQUE,
  user_id            TEXT NOT NULL,
  mailbox_id         TEXT NOT NULL,
  thread_id          TEXT NOT NULL,
  ref_key            TEXT NOT NULL,
  remote_id          TEXT NOT NULL,
  folder_remote_id   TEXT NOT NULL DEFAULT '',
  provider_thread_id TEXT NOT NULL DEFAULT '',
  message_id_header  TEXT NOT NULL DEFAULT '',
  in_reply_to        TEXT NOT NULL DEFAULT '',
  refs               TEXT NOT NULL DEFAULT '[]',
  from_name          TEXT NOT NULL DEFAULT '',
  from_email         TEXT NOT NULL DEFAULT '',   -- lowercase
  to_json            TEXT NOT NULL DEFAULT '[]',
  cc_json            TEXT NOT NULL DEFAULT '[]',
  bcc_json           TEXT NOT NULL DEFAULT '[]',
  reply_to_json      TEXT NOT NULL DEFAULT '[]',
  subject            TEXT NOT NULL DEFAULT '',
  date               TEXT NOT NULL,
  received_at        TEXT NOT NULL,
  snippet            TEXT NOT NULL DEFAULT '',
  seen               INTEGER NOT NULL DEFAULT 0,
  flagged            INTEGER NOT NULL DEFAULT 0,
  answered           INTEGER NOT NULL DEFAULT 0,
  draft              INTEGER NOT NULL DEFAULT 0,
  keywords           TEXT NOT NULL DEFAULT '[]',
  size               INTEGER NOT NULL DEFAULT 0,
  has_attachments    INTEGER NOT NULL DEFAULT 0,
  has_link           INTEGER NOT NULL DEFAULT 0,
  has_invite         INTEGER NOT NULL DEFAULT 0,
  attachment_names   TEXT NOT NULL DEFAULT '',   -- lowercase, newline separated
  headers            TEXT NOT NULL DEFAULT '{}',
  list_id            TEXT NOT NULL DEFAULT '',   -- lowercase List-Id without brackets
  list_unsub         TEXT,
  category           TEXT NOT NULL DEFAULT 'people',
  category_override  TEXT NOT NULL DEFAULT '',
  outgoing           INTEGER NOT NULL DEFAULT 0, -- sent from one of the user's own addresses
  in_inbox           INTEGER NOT NULL DEFAULT 0,
  in_sent            INTEGER NOT NULL DEFAULT 0,
  in_drafts          INTEGER NOT NULL DEFAULT 0,
  in_trash           INTEGER NOT NULL DEFAULT 0,
  in_spam            INTEGER NOT NULL DEFAULT 0,
  in_archive         INTEGER NOT NULL DEFAULT 0,
  warnings           TEXT NOT NULL DEFAULT '[]',
  invite             TEXT,
  invite_status      TEXT NOT NULL DEFAULT '',
  body_state         TEXT NOT NULL DEFAULT 'fetchable',
  stale              INTEGER NOT NULL DEFAULT 0,  -- ref invalid (UIDVALIDITY reset / moved); reconciled by Message-ID
  deleting           INTEGER NOT NULL DEFAULT 0,  -- permanent delete queued at the provider (hidden)
  created_at         TEXT NOT NULL,
  updated_at         TEXT NOT NULL,
  UNIQUE (mailbox_id, ref_key)
);
CREATE INDEX mail_messages_thread ON mail_messages(thread_id, mailbox_id);
CREATE INDEX mail_messages_msgid ON mail_messages(user_id, message_id_header);
CREATE INDEX mail_messages_from ON mail_messages(user_id, from_email);
CREATE INDEX mail_messages_bodies ON mail_messages(mailbox_id, body_state, received_at);

CREATE TABLE mail_message_folders (
  message_id TEXT NOT NULL,
  folder_id  TEXT NOT NULL,
  PRIMARY KEY (message_id, folder_id)
) WITHOUT ROWID;
CREATE INDEX mail_message_folders_folder ON mail_message_folders(folder_id, message_id);

CREATE TABLE mail_message_tags (
  message_id TEXT NOT NULL,
  tag_id     TEXT NOT NULL,
  PRIMARY KEY (message_id, tag_id)
) WITHOUT ROWID;
CREATE INDEX mail_message_tags_tag ON mail_message_tags(tag_id, message_id);

CREATE TABLE mail_attachments (
  id           TEXT PRIMARY KEY,
  user_id      TEXT NOT NULL,
  message_id   TEXT NOT NULL,
  part         INTEGER NOT NULL,
  filename     TEXT NOT NULL DEFAULT '',
  content_type TEXT NOT NULL DEFAULT 'application/octet-stream',
  size         INTEGER NOT NULL DEFAULT 0,
  inline       INTEGER NOT NULL DEFAULT 0,
  content_id   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX mail_attachments_message ON mail_attachments(message_id, part);

CREATE TABLE mail_threads (
  id               TEXT PRIMARY KEY,
  user_id          TEXT NOT NULL,
  subject          TEXT NOT NULL DEFAULT '',
  snippet          TEXT NOT NULL DEFAULT '',
  participants     TEXT NOT NULL DEFAULT '[]',
  last_from        TEXT NOT NULL DEFAULT '{"email":""}',
  message_count    INTEGER NOT NULL DEFAULT 0,
  unread_count     INTEGER NOT NULL DEFAULT 0,
  draft_count      INTEGER NOT NULL DEFAULT 0,
  last_message_at  TEXT NOT NULL DEFAULT '',
  sort_key         TEXT NOT NULL DEFAULT '',
  bumped_at        TEXT,
  mailbox_ids      TEXT NOT NULL DEFAULT '[]',
  folder_ids       TEXT NOT NULL DEFAULT '[]',
  tag_ids          TEXT NOT NULL DEFAULT '[]',
  flagged          INTEGER NOT NULL DEFAULT 0,
  has_attachments  INTEGER NOT NULL DEFAULT 0,
  in_inbox         INTEGER NOT NULL DEFAULT 0,
  in_sent          INTEGER NOT NULL DEFAULT 0,
  in_trash         INTEGER NOT NULL DEFAULT 0,
  in_spam          INTEGER NOT NULL DEFAULT 0,
  in_archive       INTEGER NOT NULL DEFAULT 0,
  in_all           INTEGER NOT NULL DEFAULT 0,  -- has a message outside trash/spam
  pinned           INTEGER NOT NULL DEFAULT 0,
  muted            INTEGER NOT NULL DEFAULT 0,
  snoozed_until    TEXT,
  follow_up_at     TEXT,
  follow_up_set_at TEXT,
  category         TEXT NOT NULL DEFAULT 'people',
  is_vip           INTEGER NOT NULL DEFAULT 0,
  screened         INTEGER NOT NULL DEFAULT 0,
  updated_at       TEXT NOT NULL
);
CREATE INDEX mail_threads_inbox ON mail_threads(user_id, pinned DESC, sort_key DESC, id DESC)
  WHERE in_inbox = 1 AND snoozed_until IS NULL AND screened = 0;
CREATE INDEX mail_threads_sort ON mail_threads(user_id, sort_key DESC, id DESC);
CREATE INDEX mail_threads_flagged ON mail_threads(user_id, sort_key DESC, id DESC) WHERE flagged = 1;
CREATE INDEX mail_threads_sent ON mail_threads(user_id, sort_key DESC, id DESC) WHERE in_sent = 1;
CREATE INDEX mail_threads_trash ON mail_threads(user_id, sort_key DESC, id DESC) WHERE in_trash = 1;
CREATE INDEX mail_threads_spam ON mail_threads(user_id, sort_key DESC, id DESC) WHERE in_spam = 1;
CREATE INDEX mail_threads_snoozed ON mail_threads(snoozed_until) WHERE snoozed_until IS NOT NULL;
CREATE INDEX mail_threads_followup ON mail_threads(follow_up_at) WHERE follow_up_at IS NOT NULL;

-- Threading keys: "p:<mailboxId>:<providerThreadId>" and "m:<message-id>".
CREATE TABLE mail_thread_keys (
  user_id   TEXT NOT NULL,
  key       TEXT NOT NULL,
  thread_id TEXT NOT NULL,
  PRIMARY KEY (user_id, key)
) WITHOUT ROWID;
CREATE INDEX mail_thread_keys_thread ON mail_thread_keys(thread_id);

-- Full-text index (rowid = mail_messages.n). Contentless: text is not stored.
CREATE VIRTUAL TABLE mail_fts USING fts5(
  subject, sender, recipients, body, attachments,
  content = '', contentless_delete = 1,
  tokenize = 'unicode61 remove_diacritics 2'
);

CREATE TABLE mail_contacts (
  id                TEXT PRIMARY KEY,
  user_id           TEXT NOT NULL,
  name              TEXT NOT NULL DEFAULT '',
  vip               INTEGER NOT NULL DEFAULT 0,
  blocked           INTEGER NOT NULL DEFAULT 0,
  allow_images      INTEGER NOT NULL DEFAULT 0,
  screening         TEXT NOT NULL DEFAULT 'none',
  known             INTEGER NOT NULL DEFAULT 0,  -- the user wrote to them
  message_count     INTEGER NOT NULL DEFAULT 0,
  sent_count        INTEGER NOT NULL DEFAULT 0,
  last_contacted_at TEXT,
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL
);
CREATE INDEX mail_contacts_user ON mail_contacts(user_id);

CREATE TABLE mail_contact_emails (
  user_id    TEXT NOT NULL,
  email      TEXT NOT NULL,                      -- lowercase
  contact_id TEXT NOT NULL,
  PRIMARY KEY (user_id, email)
) WITHOUT ROWID;
CREATE INDEX mail_contact_emails_contact ON mail_contact_emails(contact_id);

CREATE TABLE mail_identities (
  id             TEXT PRIMARY KEY,
  user_id        TEXT NOT NULL,
  mailbox_id     TEXT NOT NULL,
  email          TEXT NOT NULL,
  name           TEXT NOT NULL DEFAULT '',
  signature_html TEXT NOT NULL DEFAULT '',
  reply_to       TEXT NOT NULL DEFAULT '',
  is_default     INTEGER NOT NULL DEFAULT 0,
  sort_order     INTEGER NOT NULL DEFAULT 0,
  created_at     TEXT NOT NULL
);
CREATE INDEX mail_identities_user ON mail_identities(user_id, sort_order);

CREATE TABLE mail_spaces (
  id          TEXT PRIMARY KEY,
  user_id     TEXT NOT NULL,
  name        TEXT NOT NULL,
  color       TEXT NOT NULL DEFAULT '',
  icon        TEXT NOT NULL DEFAULT '',
  mailbox_ids TEXT NOT NULL DEFAULT '[]',
  sort_order  INTEGER NOT NULL DEFAULT 0,
  created_at  TEXT NOT NULL
);
CREATE INDEX mail_spaces_user ON mail_spaces(user_id, sort_order);

CREATE TABLE mail_tags (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL,
  name       TEXT NOT NULL,
  slug       TEXT NOT NULL,
  color      TEXT NOT NULL DEFAULT '',
  sort_order INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  UNIQUE (user_id, slug)
);

-- How a tag is represented in one mailbox (Gmail label remote id, IMAP/JMAP keyword, Graph category).
CREATE TABLE mail_tag_remotes (
  tag_id     TEXT NOT NULL,
  mailbox_id TEXT NOT NULL,
  kind       TEXT NOT NULL,                      -- label | keyword
  remote     TEXT NOT NULL,
  PRIMARY KEY (tag_id, mailbox_id)
) WITHOUT ROWID;
CREATE INDEX mail_tag_remotes_mailbox ON mail_tag_remotes(mailbox_id, remote);

CREATE TABLE mail_splits (
  user_id    TEXT NOT NULL,
  id         TEXT NOT NULL,
  name       TEXT NOT NULL,
  builtin    INTEGER NOT NULL DEFAULT 0,
  query      TEXT NOT NULL DEFAULT '',
  enabled    INTEGER NOT NULL DEFAULT 1,
  sort_order INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  PRIMARY KEY (user_id, id)
) WITHOUT ROWID;

-- Durable provider operation queue (per-mailbox FIFO).
CREATE TABLE mail_ops (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id    TEXT NOT NULL,
  mailbox_id TEXT NOT NULL,
  command_id TEXT NOT NULL DEFAULT '',
  kind       TEXT NOT NULL,
  payload    TEXT NOT NULL,
  revert     TEXT NOT NULL DEFAULT '{}',
  attempts   INTEGER NOT NULL DEFAULT 0,
  next_at    TEXT NOT NULL,
  last_error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE INDEX mail_ops_mailbox ON mail_ops(mailbox_id, id);

-- Idempotency of client commands.
CREATE TABLE mail_commands (
  user_id    TEXT NOT NULL,
  id         TEXT NOT NULL,
  result     TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY (user_id, id)
) WITHOUT ROWID;
CREATE INDEX mail_commands_created ON mail_commands(created_at);

-- Follow-ups requested for sent mail whose thread is not known yet.
CREATE TABLE mail_pending_followups (
  user_id           TEXT NOT NULL,
  message_id_header TEXT NOT NULL,
  at                TEXT NOT NULL,
  set_at            TEXT NOT NULL,
  created_at        TEXT NOT NULL,
  PRIMARY KEY (user_id, message_id_header)
) WITHOUT ROWID;

-- OAuth flows (Google redirect with PKCE, Microsoft device code).
CREATE TABLE mail_oauth_flows (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL,
  kind       TEXT NOT NULL,                      -- google | microsoft
  state_hash TEXT NOT NULL DEFAULT '',
  data       BLOB,                               -- vault-sealed JSON (verifier, returnTo, ...)
  status     TEXT NOT NULL DEFAULT 'pending',
  mailbox_id TEXT NOT NULL DEFAULT '',
  message    TEXT NOT NULL DEFAULT '',
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX mail_oauth_flows_state ON mail_oauth_flows(state_hash);

-- Message-IDs reported through Core.OnSent (contacts are counted once).
CREATE TABLE mail_sent_log (
  user_id           TEXT NOT NULL,
  message_id_header TEXT NOT NULL,
  created_at        TEXT NOT NULL,
  PRIMARY KEY (user_id, message_id_header)
) WITHOUT ROWID;

-- Counts: unread inbox messages per mailbox.
CREATE INDEX mail_messages_inbox_unread ON mail_messages(user_id, mailbox_id, thread_id)
  WHERE in_inbox = 1 AND seen = 0 AND draft = 0 AND deleting = 0;
-- Thread counts per view without touching the table rows.
CREATE INDEX mail_threads_counts ON mail_threads(user_id, in_inbox, screened, category, unread_count)
  WHERE snoozed_until IS NULL;
