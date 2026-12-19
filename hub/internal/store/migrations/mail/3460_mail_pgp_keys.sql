-- OpenPGP public keys learned from mail (Autocrypt headers, attached
-- application/pgp-keys parts), to check the signatures of later mail from
-- the same address. One row per key and address it was announced for.
CREATE TABLE mail.mail_pgp_keys (
  user_id     TEXT NOT NULL,
  email       TEXT NOT NULL,
  fingerprint TEXT NOT NULL,
  key_data    BLOB NOT NULL,
  source      TEXT NOT NULL,
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL,
  PRIMARY KEY (user_id, email, fingerprint)
) WITHOUT ROWID;
