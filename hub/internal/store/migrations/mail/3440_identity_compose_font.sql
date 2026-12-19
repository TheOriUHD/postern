-- Default compose font per identity (docs/dev/COMPOSE-HTML.md §5): a font
-- key from §4 ('' = the app's default) and a size in px (0 = normal). The
-- Hub wraps the user's text in them when it sends.
ALTER TABLE mail.mail_identities ADD COLUMN compose_font TEXT NOT NULL DEFAULT '';
ALTER TABLE mail.mail_identities ADD COLUMN compose_font_size INTEGER NOT NULL DEFAULT 0;
