-- Fake-mail warnings: an AI model's answer (JSON AiCheck) and "This is safe"
-- live on the message's mark, shared by all devices; the conversation caches
-- the highest risk ('', 'suspicious', 'dangerous').
ALTER TABLE mail.mail_marks ADD COLUMN ai_check TEXT NOT NULL DEFAULT '';
ALTER TABLE mail.mail_marks ADD COLUMN marked_safe INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail.mail_threads ADD COLUMN risk TEXT NOT NULL DEFAULT '';
