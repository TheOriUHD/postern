-- mail-core: offline-first devices (docs/dev/DIRECT-MODE.md §11). Owner: mail-core.

-- When the stored credentials were obtained (device upsync keeps the newest:
-- PUT /api/v1/vault/mailboxes/{id} with an older obtainedAt is ignored).
ALTER TABLE mail_mailboxes ADD COLUMN creds_obtained_at TEXT NOT NULL DEFAULT '';
