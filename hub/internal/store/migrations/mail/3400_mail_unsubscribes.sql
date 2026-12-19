-- Lists the user unsubscribed from (Subscriptions view): one row per list
-- (sub_key "list:<List-Id>" or "from:<address>"), written when the engine
-- sent the request itself (one-click POST or the unsubscribe email).
CREATE TABLE mail.mail_unsubscribes (
  user_id    TEXT NOT NULL,
  sub_key    TEXT NOT NULL,
  method     TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY (user_id, sub_key)
) WITHOUT ROWID;
