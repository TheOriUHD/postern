-- Search depth (batch 2H): saved searches are splits shown in the sidebar
-- (placement 'sidebar') instead of as inbox tabs; the attachments view lists
-- a user's files across all mailboxes.
ALTER TABLE mail.mail_splits ADD COLUMN placement TEXT NOT NULL DEFAULT 'inbox';
CREATE INDEX mail.mail_attachments_user ON mail_attachments(user_id, inline);
