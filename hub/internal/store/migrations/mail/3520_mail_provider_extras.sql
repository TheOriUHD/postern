-- Optional provider access (Mailbox.extras), provider address books, Microsoft
-- shared mailboxes and Outlook reactions.

-- OAuth scopes the mailbox's sign-in has (space-separated, as the provider
-- listed them in the token response); '' = not recorded (the mail scopes only).
ALTER TABLE mail.mail_mailboxes ADD COLUMN oauth_scopes TEXT NOT NULL DEFAULT '';
-- A Microsoft shared or delegated mailbox: the mailbox whose sign-in opens it.
ALTER TABLE mail.mail_mailboxes ADD COLUMN shared_via TEXT NOT NULL DEFAULT '';
-- IMAP/JMAP address book: '' = not looked for yet, 'none' = none found,
-- 'jmap' = the JMAP account's contacts, otherwise the CardDAV URL.
ALTER TABLE mail.mail_mailboxes ADD COLUMN contacts_source TEXT NOT NULL DEFAULT '';
ALTER TABLE mail.mail_mailboxes ADD COLUMN contacts_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail.mail_mailboxes ADD COLUMN contacts_synced_at TEXT;
ALTER TABLE mail.mail_mailboxes ADD COLUMN contacts_error TEXT NOT NULL DEFAULT '';
-- Opaque sync cursor of the address book (Google sync tokens).
ALTER TABLE mail.mail_mailboxes ADD COLUMN contacts_cursor TEXT NOT NULL DEFAULT '';

-- One provider address-book entry (read-only copy). data: JSON of the card.
CREATE TABLE mail.mail_provider_contacts (
  mailbox_id TEXT NOT NULL,
  remote_id  TEXT NOT NULL,
  user_id    TEXT NOT NULL,
  source     TEXT NOT NULL,                      -- google | microsoft | carddav
  name       TEXT NOT NULL DEFAULT '',
  data       TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (mailbox_id, remote_id)
) WITHOUT ROWID;
CREATE INDEX mail.mail_provider_contacts_user ON mail_provider_contacts(user_id);

CREATE TABLE mail.mail_provider_contact_emails (
  user_id    TEXT NOT NULL,
  email      TEXT NOT NULL,                      -- lowercase
  mailbox_id TEXT NOT NULL,
  remote_id  TEXT NOT NULL,
  PRIMARY KEY (mailbox_id, remote_id, email)
) WITHOUT ROWID;
CREATE INDEX mail.mail_provider_contact_emails_email ON mail_provider_contact_emails(user_id, email);

-- Outlook reactions of a Microsoft message (Graph extended properties).
CREATE TABLE mail.mail_outlook_reactions (
  message_id TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL,
  count      INTEGER NOT NULL,
  own        TEXT NOT NULL DEFAULT ''
) WITHOUT ROWID;

-- Sending for someone else (Microsoft shared mailboxes): '' | sendAs | onBehalf.
ALTER TABLE mail.mail_identities ADD COLUMN delegation TEXT NOT NULL DEFAULT '';
