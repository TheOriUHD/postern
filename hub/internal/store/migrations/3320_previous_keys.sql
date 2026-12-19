-- Zero-access: turning the encryption password on gives the user a fresh data
-- key, so old backups (holding the old key wrapped by the master key) can't
-- open what is written afterwards. Earlier keys stay readable for older data:
-- AES-GCM(current data key, JSON list of earlier keys), aad "previous-keys:<user>".
ALTER TABLE user_keys ADD COLUMN previous_keys BLOB;
