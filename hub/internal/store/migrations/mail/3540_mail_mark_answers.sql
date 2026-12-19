-- Answers that sync across devices as part of a message's mark: the answer to
-- a read-receipt request ('sent' or 'declined') and whether the "no reply
-- yet" suggestion for a conversation (its newest message) was dismissed.
ALTER TABLE mail.mail_marks ADD COLUMN receipt_state TEXT NOT NULL DEFAULT '';
ALTER TABLE mail.mail_marks ADD COLUMN nudge_dismissed INTEGER NOT NULL DEFAULT 0;
