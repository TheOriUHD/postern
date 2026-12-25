-- Row colour of a conversation in the mail list (0-6, the flag colours), set by a rule or by hand.
ALTER TABLE mail.mail_marks ADD COLUMN thread_color INTEGER;
ALTER TABLE mail.mail_threads ADD COLUMN thread_color INTEGER;
