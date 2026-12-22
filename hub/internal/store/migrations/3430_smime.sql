-- S/MIME signing certificates (docs/dev/SMIME.md). sealed holds the private key and
-- certificate chain: on the Hub with the user's data key, on a device (its cache of the
-- Hub's rows) with the device key.
CREATE TABLE smime_certs (
    id              TEXT PRIMARY KEY,
    user_id         TEXT NOT NULL,
    emails          TEXT NOT NULL, -- lowercase, space separated
    name            TEXT NOT NULL,
    issuer          TEXT NOT NULL,
    not_before      TEXT NOT NULL,
    not_after       TEXT NOT NULL,
    fingerprint     TEXT NOT NULL,
    sign_by_default INTEGER NOT NULL DEFAULT 1,
    sealed          BLOB NOT NULL,
    updated_at      TEXT NOT NULL
);
CREATE INDEX smime_certs_user ON smime_certs(user_id);
