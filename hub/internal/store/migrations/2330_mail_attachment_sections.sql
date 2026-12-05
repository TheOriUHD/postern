-- mail-core: attachments fetched on demand (data-path.md D-010). Owner: mail-core.
--
-- section: where the provider keeps a part whose body was left out of the
-- stored source (IMAP "2.1"). NULL = the part is in the stored source. Such
-- a part is downloaded when it is first opened and kept next to the body.
ALTER TABLE mail_attachments ADD COLUMN section TEXT;
