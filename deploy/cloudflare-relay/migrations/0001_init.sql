-- The relay's only state (docs/dev/APP-STORE.md). Same hubs table as relay/internal/store.
CREATE TABLE IF NOT EXISTS hubs (
  id           TEXT PRIMARY KEY,
  secret_hash  TEXT NOT NULL,
  name         TEXT NOT NULL DEFAULT '',
  version      TEXT NOT NULL DEFAULT '',
  created_at   TEXT NOT NULL,
  last_push_at TEXT NOT NULL DEFAULT '',
  pushes       INTEGER NOT NULL DEFAULT 0,
  disabled     INTEGER NOT NULL DEFAULT 0
);

-- Registrations of the last hour, per caller (SHA-256 of the address, deleted after an hour): the limit per caller.
CREATE TABLE IF NOT EXISTS register_log (
  caller TEXT NOT NULL,
  at     INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS register_log_caller ON register_log (caller, at);

-- The APNs provider token every Worker instance uses, so Apple sees one refresh every 40 minutes.
CREATE TABLE IF NOT EXISTS provider_token (
  id        INTEGER PRIMARY KEY CHECK (id = 1),
  jwt       TEXT NOT NULL,
  issued_at INTEGER NOT NULL
);
