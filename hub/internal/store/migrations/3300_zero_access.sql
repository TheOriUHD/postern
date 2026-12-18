-- Zero-access encryption (docs/dev/ZERO-ACCESS.md): a user data key can be
-- wrapped by the user's account key, which only their devices hold.

-- 'hub': wrapped with the master key (as before). 'account': wrapped with the
-- user's account key; the Hub only has the key while a device has unlocked it.
ALTER TABLE user_keys ADD COLUMN wrap TEXT NOT NULL DEFAULT 'hub' CHECK (wrap IN ('hub', 'account'));
-- HMAC-SHA256(key, "postern-kcv-v1"): checks a key a device sends to unlock.
ALTER TABLE user_keys ADD COLUMN kcv BLOB;

-- What a device needs to get from the password (or the recovery key) to the
-- account key. All of it is useless without the password.
CREATE TABLE user_encryption (
  user_id            TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  kdf                TEXT NOT NULL CHECK (kdf = 'argon2id'),
  salt               BLOB NOT NULL,
  kdf_t              INTEGER NOT NULL,
  kdf_m              INTEGER NOT NULL,           -- KiB
  kdf_p              INTEGER NOT NULL,
  wrapped_k          BLOB NOT NULL,              -- AES-GCM(pwKey, K), aad "account-key:<user>"
  wrapped_k_recovery BLOB NOT NULL,              -- AES-GCM(recoveryKey, K), aad "account-key-recovery:<user>"
  recovery_auth_hash TEXT NOT NULL,              -- Argon2id hash of the recovery key's auth value
  created_at         TEXT NOT NULL,
  updated_at         TEXT NOT NULL
);
