-- Core tables shared by every part of the Hub.

-- Append-only per-user change feed consumed by clients (/api/v1/sync/changes).
CREATE TABLE change_log (
  seq        INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id    TEXT NOT NULL,
  entity     TEXT NOT NULL,
  op         TEXT NOT NULL CHECK (op IN ('upsert', 'delete')),
  entity_id  TEXT NOT NULL,
  data       TEXT,
  created_at TEXT NOT NULL
);
CREATE INDEX change_log_user_seq ON change_log(user_id, seq);
CREATE INDEX change_log_created ON change_log(created_at);

-- Highest compacted sequence per user. Cursors at or below it are expired.
CREATE TABLE change_log_floor (
  user_id TEXT PRIMARY KEY,
  seq     INTEGER NOT NULL
);

-- Per-user data encryption keys, wrapped by the Hub master key.
CREATE TABLE user_keys (
  user_id     TEXT PRIMARY KEY,
  wrapped_key BLOB NOT NULL,
  created_at  TEXT NOT NULL
);

-- Hub-wide settings and secrets (secrets are stored vault-sealed).
CREATE TABLE kv (
  key        TEXT PRIMARY KEY,
  value      TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
