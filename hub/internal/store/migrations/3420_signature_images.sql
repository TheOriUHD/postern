-- Signature pictures (a logo, a photo, a handwritten signature) are uploads
-- of kind 'signature': identity signatures reference them by URL
-- (/api/v1/uploads/<id>), so they are kept when no draft refers to them.
ALTER TABLE compose_uploads ADD COLUMN kind TEXT NOT NULL DEFAULT '';
