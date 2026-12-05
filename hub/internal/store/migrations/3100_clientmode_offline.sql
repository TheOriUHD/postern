-- Device engine: offline-first write-behind (docs/dev/DIRECT-MODE.md §11.1).

-- Control-plane writes made while the Hub was unreachable (or while earlier
-- ones still wait), replayed in seq order. body is sealed with the engine's
-- key (it can carry drafts and mailbox credentials). entity/entity_id let the
-- engine coalesce (a delete cancels a pending create of the same id) and
-- apply the Hub's answer.
CREATE TABLE client_outbox (
  seq        INTEGER PRIMARY KEY AUTOINCREMENT,
  id         TEXT NOT NULL UNIQUE,
  method     TEXT NOT NULL,
  path       TEXT NOT NULL,
  body       BLOB,
  kind       TEXT NOT NULL DEFAULT '',
  entity     TEXT NOT NULL DEFAULT '',
  entity_id  TEXT NOT NULL DEFAULT '',
  attempts   INTEGER NOT NULL DEFAULT 0,
  last_error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE INDEX client_outbox_entity ON client_outbox(entity, entity_id);
