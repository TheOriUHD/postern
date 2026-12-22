-- The Sent view is ordered by the newest message the user sent in each
-- conversation, not by replies that came later, and opens at that message.
ALTER TABLE mail.mail_threads ADD COLUMN sent_at TEXT NOT NULL DEFAULT '';
ALTER TABLE mail.mail_threads ADD COLUMN sent_message_id TEXT NOT NULL DEFAULT '';
ALTER TABLE mail.mail_threads ADD COLUMN sent_snippet TEXT NOT NULL DEFAULT '';
-- Of the copies of one message, the one thread views show (inbox, then stored body).
UPDATE mail.mail_threads SET (sent_at, sent_message_id, sent_snippet) =
  (SELECT m.received_at, m.id, m.snippet FROM mail.mail_messages m
    WHERE m.thread_id = mail_threads.id AND m.in_sent = 1 AND m.draft = 0 AND m.deleting = 0
    ORDER BY m.received_at DESC, m.in_inbox DESC, (m.body_state = 'available') DESC, m.n LIMIT 1)
  WHERE in_sent = 1 AND EXISTS (SELECT 1 FROM mail.mail_messages m
    WHERE m.thread_id = mail_threads.id AND m.in_sent = 1 AND m.draft = 0 AND m.deleting = 0);
UPDATE mail.mail_threads SET sent_at = last_message_at WHERE in_sent = 1 AND sent_at = '';
CREATE INDEX mail.mail_threads_sent_at ON mail_threads(user_id, sent_at DESC, id DESC) WHERE in_sent = 1;
