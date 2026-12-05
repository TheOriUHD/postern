-- Device engine (direct mode, internal/clientmode). These tables are used only
-- by `hub engine` / the mobile library; in a Hub database they stay empty.

-- Control-plane entities mirrored from the Hub feed that mail-core does not
-- own (user, device, settings, deviceSettings, rule, template, draft, outbox).
-- data is the protocol JSON exactly as received from the Hub.
CREATE TABLE client_mirror (
  entity     TEXT NOT NULL,
  id         TEXT NOT NULL,
  data       TEXT NOT NULL,
  pos        INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (entity, id)
);

-- Engine state: Hub cursor, cached principal, Hub info, sealed local token.
CREATE TABLE client_state (
  key        TEXT PRIMARY KEY,
  value      TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

-- Hub vault entries (VaultMailbox JSON), sealed with the engine's local key so
-- mail keeps working while the Hub is unreachable. rotated_refresh holds a
-- sealed OAuth refresh token returned by the provider after a refresh;
-- rotated_base is ids.Hash of the Hub refresh token it replaced.
CREATE TABLE client_vault (
  mailbox_id      TEXT PRIMARY KEY,
  sealed          BLOB NOT NULL,
  hub_updated_at  TEXT NOT NULL,
  rotated_refresh BLOB,
  rotated_base    TEXT,
  updated_at      TEXT NOT NULL
);
