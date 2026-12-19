-- Signature pictures (a logo, a photo, a handwritten signature) are uploads
-- of kind 'signature': identity signatures reference them by URL
-- (/api/v1/uploads/<id>), so they are kept when no draft refers to them.
ALTER TABLE compose_uploads ADD COLUMN kind TEXT NOT NULL DEFAULT '';

-- Several signatures per identity: one for new mail, one for replies and
-- forwards, and where it goes in a reply (above or below the quote).
-- signatures is a JSON array of {id, name, html}; '' means "not migrated
-- yet": the single signature_html becomes the one signature for both.
ALTER TABLE mail_identities ADD COLUMN signatures TEXT NOT NULL DEFAULT '';
ALTER TABLE mail_identities ADD COLUMN signature_new TEXT NOT NULL DEFAULT '';
ALTER TABLE mail_identities ADD COLUMN signature_reply TEXT NOT NULL DEFAULT '';
ALTER TABLE mail_identities ADD COLUMN signature_placement TEXT NOT NULL DEFAULT '';
