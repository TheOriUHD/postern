-- Senders whose mail the user took out of Spam: later mail from them is taken out too.
ALTER TABLE mail.mail_senders ADD COLUMN not_spam INTEGER NOT NULL DEFAULT 0;
