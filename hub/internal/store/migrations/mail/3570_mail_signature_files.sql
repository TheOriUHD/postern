-- A detached signature (smime.p7s, signature.asc) is the message's signature,
-- not a file: no attachment row, and no paperclip when it was the only "file".
UPDATE mail.mail_messages SET has_attachments = 0,
    attachment_names = CASE WHEN lower(attachment_names) IN ('smime.p7s', 'signature.asc') THEN '' ELSE attachment_names END
  WHERE has_attachments = 1
    AND id IN (SELECT message_id FROM mail.mail_attachments WHERE lower(content_type) IN
      ('application/pkcs7-signature', 'application/x-pkcs7-signature', 'application/pgp-signature'))
    AND NOT EXISTS (SELECT 1 FROM mail.mail_attachments a WHERE a.message_id = mail_messages.id AND a.inline = 0
      AND lower(a.content_type) NOT IN ('application/pkcs7-signature', 'application/x-pkcs7-signature', 'application/pgp-signature'));
UPDATE mail.mail_threads SET has_attachments = 0
  WHERE has_attachments = 1
    AND id IN (SELECT m.thread_id FROM mail.mail_messages m JOIN mail.mail_attachments a ON a.message_id = m.id
      WHERE lower(a.content_type) IN ('application/pkcs7-signature', 'application/x-pkcs7-signature', 'application/pgp-signature'))
    AND NOT EXISTS (SELECT 1 FROM mail.mail_messages m WHERE m.thread_id = mail_threads.id AND m.has_attachments = 1 AND m.deleting = 0);
DELETE FROM mail.mail_attachments WHERE lower(content_type) IN
  ('application/pkcs7-signature', 'application/x-pkcs7-signature', 'application/pgp-signature');
