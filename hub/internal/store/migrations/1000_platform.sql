-- Platform: users, authentication, devices, sessions, settings, admin.

CREATE TABLE users (
  id               TEXT PRIMARY KEY,
  email            TEXT NOT NULL UNIQUE,         -- normalized lowercase
  name             TEXT NOT NULL,
  role             TEXT NOT NULL CHECK (role IN ('admin', 'member')),
  password_hash    TEXT,                         -- Argon2id PHC string; NULL for SSO-only users
  totp_secret      BLOB,                         -- vault-sealed (user key), NULL when TOTP is off
  totp_pending     BLOB,                         -- vault-sealed secret between setup and enable
  totp_last_step   INTEGER NOT NULL DEFAULT 0,   -- last accepted TOTP time step (replay protection)
  oidc_subject     TEXT UNIQUE,                  -- "<issuer>#<sub>"
  webauthn_id      BLOB NOT NULL UNIQUE,         -- random WebAuthn user handle
  disabled         INTEGER NOT NULL DEFAULT 0,
  delete_requested INTEGER NOT NULL DEFAULT 0,   -- set by `hub admin delete-user`; the running Hub finishes it
  created_at       TEXT NOT NULL,
  updated_at       TEXT NOT NULL
);

CREATE TABLE recovery_codes (
  user_id   TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  code_hash TEXT NOT NULL,
  used_at   TEXT,
  PRIMARY KEY (user_id, code_hash)
);

-- One row per signed-in app installation.
CREATE TABLE devices (
  id           TEXT PRIMARY KEY,
  user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name         TEXT NOT NULL,
  client       TEXT NOT NULL,
  platform     TEXT NOT NULL DEFAULT '',
  user_agent   TEXT NOT NULL DEFAULT '',
  settings     TEXT NOT NULL DEFAULT '{}',       -- DeviceSettings overrides (JSON)
  created_at   TEXT NOT NULL,
  last_seen_at TEXT NOT NULL,
  last_ip      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX devices_user ON devices(user_id);

CREATE TABLE sessions (
  id           TEXT PRIMARY KEY,
  user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  device_id    TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  token_hash   TEXT NOT NULL UNIQUE,             -- ids.Hash(token); the token itself is never stored
  created_at   TEXT NOT NULL,
  last_seen_at TEXT NOT NULL,
  expires_at   TEXT NOT NULL
);
CREATE INDEX sessions_user ON sessions(user_id);
CREATE INDEX sessions_device ON sessions(device_id);
CREATE INDEX sessions_expires ON sessions(expires_at);

-- At most one push registration per device.
CREATE TABLE push_registrations (
  device_id  TEXT PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  kind       TEXT NOT NULL CHECK (kind IN ('webpush', 'relay', 'unifiedpush')),
  endpoint   TEXT NOT NULL,                      -- push endpoint URL, or the APNs/FCM token for relay
  platform   TEXT NOT NULL DEFAULT '',           -- ios | android (relay)
  p256dh     TEXT NOT NULL DEFAULT '',
  auth       TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE INDEX push_registrations_user ON push_registrations(user_id);

CREATE TABLE passkeys (
  id            TEXT PRIMARY KEY,
  user_id       TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  credential_id BLOB NOT NULL UNIQUE,
  name          TEXT NOT NULL,
  credential    BLOB NOT NULL,                   -- vault-sealed webauthn.Credential JSON
  created_at    TEXT NOT NULL,
  last_used_at  TEXT
);
CREATE INDEX passkeys_user ON passkeys(user_id);

-- Short-lived server-side state: passkey ceremonies, OIDC logins, app-login codes.
CREATE TABLE auth_flows (
  id         TEXT PRIMARY KEY,
  kind       TEXT NOT NULL,
  user_id    TEXT,
  data       TEXT NOT NULL,
  expires_at TEXT NOT NULL
);
CREATE INDEX auth_flows_expires ON auth_flows(expires_at);

CREATE TABLE pairing_codes (
  code_hash  TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  device_id  TEXT NOT NULL,
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  used_at    TEXT
);
CREATE INDEX pairing_codes_expires ON pairing_codes(expires_at);

CREATE TABLE pairing_claims (
  id              TEXT PRIMARY KEY,
  user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  poll_token_hash TEXT NOT NULL,
  client          TEXT NOT NULL,
  device_name     TEXT NOT NULL,
  user_agent      TEXT NOT NULL DEFAULT '',
  ip              TEXT NOT NULL DEFAULT '',
  status          TEXT NOT NULL CHECK (status IN ('pending', 'approved', 'denied', 'completed')),
  created_at      TEXT NOT NULL,
  expires_at      TEXT NOT NULL
);
CREATE INDEX pairing_claims_user ON pairing_claims(user_id);
CREATE INDEX pairing_claims_expires ON pairing_claims(expires_at);

CREATE TABLE invites (
  id         TEXT PRIMARY KEY,
  code       TEXT NOT NULL UNIQUE,
  email      TEXT,
  role       TEXT NOT NULL CHECK (role IN ('admin', 'member')),
  created_by TEXT,
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  used_at    TEXT,
  used_by    TEXT
);

CREATE TABLE security_events (
  id          TEXT PRIMARY KEY,
  user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  kind        TEXT NOT NULL,
  at          TEXT NOT NULL,
  device_name TEXT NOT NULL DEFAULT '',
  ip          TEXT NOT NULL DEFAULT '',
  detail      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX security_events_user_at ON security_events(user_id, at);

-- AccountSettings overrides (only keys the user changed; defaults are applied on read).
CREATE TABLE account_settings (
  user_id    TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  data       TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
