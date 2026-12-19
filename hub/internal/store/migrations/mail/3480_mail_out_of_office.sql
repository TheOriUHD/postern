-- Out-of-office per mailbox (mail/outofoffice.go). via says where it runs:
-- gmail | graph | jmap | sieve (the provider is the source of truth; this
-- row is a copy of what Postern last set, used for the range edges of Sieve
-- servers without "date" and to show the settings while the provider asks
-- for a permission) or hub (the Hub answers new Inbox mail itself).
-- Times are RFC 3339 UTC, '' = open.
CREATE TABLE mail.mail_out_of_office (
  user_id          TEXT NOT NULL,
  mailbox_id       TEXT NOT NULL,
  via              TEXT NOT NULL,
  enabled          INTEGER NOT NULL DEFAULT 0,
  start_at         TEXT NOT NULL DEFAULT '',
  end_at           TEXT NOT NULL DEFAULT '',
  subject          TEXT NOT NULL DEFAULT '',
  message          TEXT NOT NULL DEFAULT '',
  external_message TEXT NOT NULL DEFAULT '',
  contacts_only    INTEGER NOT NULL DEFAULT 0,
  applied_active   INTEGER NOT NULL DEFAULT 0, -- sieve: the script was last written answering
  updated_at       TEXT NOT NULL,
  PRIMARY KEY (user_id, mailbox_id)
) WITHOUT ROWID;

-- Senders the Hub's own out-of-office answered (one answer per sender and
-- mailbox every 4 days; cleared when the settings change).
CREATE TABLE mail.mail_out_of_office_replied (
  user_id    TEXT NOT NULL,
  mailbox_id TEXT NOT NULL,
  sender     TEXT NOT NULL,
  replied_at TEXT NOT NULL,
  PRIMARY KEY (user_id, mailbox_id, sender)
) WITHOUT ROWID;
