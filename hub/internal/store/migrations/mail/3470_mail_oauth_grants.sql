-- Extra OAuth permissions a Google / Microsoft mailbox granted on top of mail
-- access (batches 2I/2J): a space-separated list of "calendar" and
-- "mailSettings", recorded from the scopes the provider's token lists.
ALTER TABLE mail.mail_mailboxes ADD COLUMN oauth_grants TEXT NOT NULL DEFAULT '';
