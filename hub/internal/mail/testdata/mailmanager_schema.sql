-- MailManager's database schema: its migrations 1-3 (apps/server/src/db/migrations.ts),
-- applied in order. Used to build the fixture of the import-mailmanager tests.

-- migration 1
CREATE TABLE users (
  id TEXT PRIMARY KEY,
  username TEXT NOT NULL UNIQUE COLLATE NOCASE,
  display_name TEXT NOT NULL,
  password_hash TEXT NOT NULL,
  role TEXT NOT NULL CHECK (role IN ('admin','operator','viewer')),
  totp_secret_enc BLOB,
  totp_enabled INTEGER NOT NULL DEFAULT 0,
  recovery_codes TEXT,
  theme TEXT NOT NULL DEFAULT 'system',
  disabled INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  last_login_at INTEGER
);

CREATE TABLE sessions (
  id_hash TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  csrf_token TEXT NOT NULL,
  mfa_pending INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL
);
CREATE INDEX sessions_user ON sessions(user_id);

CREATE TABLE accounts (
  id TEXT PRIMARY KEY,
  provider TEXT NOT NULL CHECK (provider IN ('outlook','imap_password')),
  display_name TEXT NOT NULL,
  mailbox_address TEXT NOT NULL,
  login_identity TEXT NOT NULL,
  home_account_id TEXT,
  token_cache_enc BLOB,
  imap_host TEXT NOT NULL,
  imap_port INTEGER NOT NULL,
  imap_secure INTEGER NOT NULL,
  smtp_host TEXT NOT NULL,
  smtp_port INTEGER NOT NULL,
  smtp_secure INTEGER NOT NULL,
  password_enc BLOB,
  watched_folders TEXT NOT NULL DEFAULT '["INBOX"]',
  paused INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL DEFAULT 'connecting',
  status_detail TEXT,
  created_at INTEGER NOT NULL
);

CREATE TABLE folder_state (
  account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  folder TEXT NOT NULL,
  uid_validity TEXT NOT NULL,
  last_uid INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (account_id, folder)
);

CREATE TABLE processed (
  account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  folder TEXT NOT NULL,
  uid_validity TEXT NOT NULL,
  uid INTEGER NOT NULL,
  message_id TEXT,
  subject TEXT,
  from_addr TEXT,
  received_at INTEGER,
  processed_at INTEGER NOT NULL,
  trigger TEXT NOT NULL CHECK (trigger IN ('idle','poll','startup','manual')),
  status TEXT NOT NULL CHECK (status IN ('ok','skipped','error')),
  error TEXT,
  attempts INTEGER NOT NULL DEFAULT 1,
  PRIMARY KEY (account_id, folder, uid_validity, uid)
);
CREATE INDEX processed_message ON processed(account_id, message_id);
CREATE INDEX processed_time ON processed(processed_at);

CREATE TABLE rules (
  id TEXT PRIMARY KEY,
  account_id TEXT REFERENCES accounts(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1,
  mode TEXT NOT NULL CHECK (mode IN ('live','dry_run')),
  position INTEGER NOT NULL,
  definition TEXT NOT NULL,
  created_by TEXT,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE scripts (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  code TEXT NOT NULL,
  created_by TEXT,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE custody (
  id TEXT PRIMARY KEY,
  account_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('redirect_source','deleted','bounce','outbound_mime')),
  file_path TEXT NOT NULL,
  sha256 TEXT NOT NULL,
  size INTEGER NOT NULL,
  original_folder TEXT,
  original_flags TEXT,
  message_id TEXT,
  subject TEXT,
  from_addr TEXT,
  received_at INTEGER,
  created_at INTEGER NOT NULL,
  expires_at INTEGER,
  restored_at INTEGER
);
CREATE INDEX custody_expiry ON custody(expires_at);

CREATE TABLE outbound (
  id TEXT PRIMARY KEY,
  account_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('redirect','forward','reply','send')),
  rule_id TEXT,
  activity_id TEXT,
  source_custody_id TEXT,
  mime_custody_id TEXT,
  source_folder TEXT,
  source_uid INTEGER,
  envelope_from TEXT NOT NULL,
  envelope_to TEXT NOT NULL,
  subject TEXT NOT NULL DEFAULT '',
  tracking_id TEXT NOT NULL UNIQUE,
  stage TEXT NOT NULL CHECK (stage IN ('custody_saved','source_removed','queued','sent','done')),
  status TEXT NOT NULL CHECK (status IN ('queued','sending','sent','failed','bounced','cancelled')),
  keep_sent_copy INTEGER NOT NULL DEFAULT 1,
  attempts INTEGER NOT NULL DEFAULT 0,
  next_attempt_at INTEGER,
  last_error TEXT,
  smtp_message_id TEXT,
  sent_at INTEGER,
  sent_copy_removed_at INTEGER,
  sent_copy_status TEXT,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX outbound_due ON outbound(status, next_attempt_at);
CREATE INDEX outbound_account ON outbound(account_id, created_at);

CREATE TABLE activity (
  id TEXT PRIMARY KEY,
  ts INTEGER NOT NULL,
  account_id TEXT,
  rule_id TEXT,
  actor TEXT NOT NULL,
  action TEXT NOT NULL,
  message_id TEXT,
  subject TEXT,
  from_addr TEXT,
  result TEXT NOT NULL CHECK (result IN ('ok','dry_run','error','skipped')),
  detail TEXT NOT NULL DEFAULT '{}',
  undo TEXT,
  undone_at INTEGER,
  trigger TEXT
);
CREATE INDEX activity_ts ON activity(ts);
CREATE INDEX activity_rule ON activity(rule_id, ts);

CREATE TABLE alerts (
  id TEXT PRIMARY KEY,
  ts INTEGER NOT NULL,
  level TEXT NOT NULL CHECK (level IN ('info','warning','critical')),
  kind TEXT NOT NULL,
  account_id TEXT,
  message TEXT NOT NULL,
  dedupe_key TEXT NOT NULL,
  ack_at INTEGER
);
CREATE INDEX alerts_open ON alerts(ack_at, ts);

CREATE TABLE settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE counters (
  key TEXT PRIMARY KEY,
  count INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);

-- migration 2
CREATE TABLE custody_v2 (
  id TEXT PRIMARY KEY,
  account_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('redirect_source','deleted','bounce','outbound_mime','captured')),
  file_path TEXT NOT NULL,
  sha256 TEXT NOT NULL,
  size INTEGER NOT NULL,
  original_folder TEXT,
  original_flags TEXT,
  message_id TEXT,
  subject TEXT,
  from_addr TEXT,
  received_at INTEGER,
  created_at INTEGER NOT NULL,
  expires_at INTEGER,
  restored_at INTEGER,
  rule_id TEXT
);
INSERT INTO custody_v2 (id, account_id, kind, file_path, sha256, size, original_folder, original_flags, message_id,
  subject, from_addr, received_at, created_at, expires_at, restored_at)
SELECT id, account_id, kind, file_path, sha256, size, original_folder, original_flags, message_id,
  subject, from_addr, received_at, created_at, expires_at, restored_at FROM custody;
DROP TABLE custody;
ALTER TABLE custody_v2 RENAME TO custody;
CREATE INDEX custody_expiry ON custody(expires_at);
CREATE INDEX custody_kind ON custody(kind, created_at);

-- migration 3
CREATE TABLE accounts_v3 (
  id TEXT PRIMARY KEY,
  provider TEXT NOT NULL CHECK (provider IN ('outlook','gmail','imap_password')),
  display_name TEXT NOT NULL,
  mailbox_address TEXT NOT NULL,
  login_identity TEXT NOT NULL,
  home_account_id TEXT,
  token_cache_enc BLOB,
  imap_host TEXT NOT NULL,
  imap_port INTEGER NOT NULL,
  imap_secure INTEGER NOT NULL,
  smtp_host TEXT NOT NULL,
  smtp_port INTEGER NOT NULL,
  smtp_secure INTEGER NOT NULL,
  password_enc BLOB,
  watched_folders TEXT NOT NULL DEFAULT '["INBOX"]',
  paused INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL DEFAULT 'connecting',
  status_detail TEXT,
  created_at INTEGER NOT NULL
);
INSERT INTO accounts_v3 SELECT id, provider, display_name, mailbox_address, login_identity, home_account_id,
  token_cache_enc, imap_host, imap_port, imap_secure, smtp_host, smtp_port, smtp_secure, password_enc,
  watched_folders, paused, status, status_detail, created_at FROM accounts;
DROP TABLE accounts;
ALTER TABLE accounts_v3 RENAME TO accounts;
