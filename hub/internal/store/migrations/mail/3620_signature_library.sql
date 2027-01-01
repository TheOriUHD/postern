-- The signature library: one list per person; addresses refer to its ids
-- (mail_identities.signature_new / signature_reply). The identity's
-- signatures column keeps a copy of the entries the address uses or used, so
-- sending, prefill and older clients read what they always read.
CREATE TABLE mail.mail_signature_library (
  user_id    TEXT NOT NULL,
  id         TEXT NOT NULL,
  name       TEXT NOT NULL,
  html       TEXT NOT NULL,
  sort_order INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (user_id, id)
);
-- 0: the row still has signatures of its own, to be moved into the library.
ALTER TABLE mail.mail_identities ADD COLUMN signature_library INTEGER NOT NULL DEFAULT 0;
