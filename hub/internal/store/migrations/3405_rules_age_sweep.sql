-- mail-compose (automation): rules whose query needs mail to be old enough
-- (older_than:) are also run by a periodic sweep. age_swept_at is the time
-- the last sweep covered: the next one handles the mail that grew old enough
-- since then (or since the rule was last changed).
ALTER TABLE automation_rules ADD COLUMN age_swept_at TEXT;
