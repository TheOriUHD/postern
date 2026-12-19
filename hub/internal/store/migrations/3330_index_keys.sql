-- Zero-access, phase 3 (docs/dev/ZERO-ACCESS.md): the index key encrypts
-- mail.db. Stored wrapped: holder 'hub' with the master key (aad
-- "index-key:hub"), or a user id with that user's data key (aad
-- "index-key:<user>") on Hubs whose index opens only with users' passwords.
CREATE TABLE index_keys (
  holder     TEXT PRIMARY KEY,
  wrapped    BLOB NOT NULL,
  created_at TEXT NOT NULL
);
