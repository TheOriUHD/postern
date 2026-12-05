-- mail-compose (automation): rules and AI assist configuration.

CREATE TABLE automation_rules (
  id              TEXT PRIMARY KEY,
  user_id         TEXT NOT NULL,
  name            TEXT NOT NULL,
  enabled         INTEGER NOT NULL,
  query           TEXT NOT NULL,
  mailbox_ids     TEXT NOT NULL, -- JSON array; empty = every mailbox
  actions         TEXT NOT NULL, -- JSON RuleActions
  stop_processing INTEGER NOT NULL,
  sort_order      INTEGER NOT NULL,
  match_count     INTEGER NOT NULL DEFAULT 0,
  last_matched_at TEXT,
  created_at      TEXT NOT NULL,
  updated_at      TEXT NOT NULL
);
CREATE INDEX automation_rules_user ON automation_rules(user_id, sort_order);

-- Bring-your-own-key AI configuration. api_key is vault-sealed (aad "ai-key:<user_id>").
CREATE TABLE automation_ai_config (
  user_id    TEXT PRIMARY KEY,
  provider   TEXT NOT NULL,
  model      TEXT NOT NULL,
  base_url   TEXT NOT NULL,
  api_key    BLOB,
  updated_at TEXT NOT NULL
);
