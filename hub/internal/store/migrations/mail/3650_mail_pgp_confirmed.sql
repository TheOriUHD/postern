-- Whether a learned OpenPGP key came in mail that provably was the sender's.
-- Keys from before count as unconfirmed until such mail brings them again.
ALTER TABLE mail.mail_pgp_keys ADD COLUMN confirmed INTEGER NOT NULL DEFAULT 0;
