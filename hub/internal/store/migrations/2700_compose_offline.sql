-- mail-compose: offline-first devices (docs/dev/DIRECT-MODE.md §11.2).

-- Who sends an outbox item: "hub" on the Hub; on a device engine the local
-- outbox holds only the device's own items ("device").
ALTER TABLE compose_outbox ADD COLUMN owner TEXT NOT NULL DEFAULT 'hub';
CREATE INDEX compose_outbox_mid ON compose_outbox(user_id, message_id_header);
