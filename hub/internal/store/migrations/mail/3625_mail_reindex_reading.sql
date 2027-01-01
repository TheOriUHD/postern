-- Search now finds Chinese, Japanese and Korean words inside a sentence, and
-- stored mail is read again with the better charset and attachment rules: the
-- background pass goes over every mailbox once more.
DELETE FROM mail.mail_reindex;
