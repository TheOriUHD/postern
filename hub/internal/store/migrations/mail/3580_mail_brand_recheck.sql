-- Verified logos could not be recognised before: look every known sender up
-- again when its mail is next opened. The logo stays until then.
UPDATE mail.mail_bimi SET checked_at = '2000-01-01T00:00:00.000Z';
