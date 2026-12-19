-- mail-compose (automation), batch 2I: when a rule runs.
-- trigger_kind: newMail | periodic | manual | send. interval_minutes and
-- folder_ids (JSON array) are for periodic rules, last_run_at is when a
-- periodic rule last ran. quick_step is the JSON QuickStepOptions of a
-- manual rule (NULL = not a Quick Step).
ALTER TABLE mail.automation_rules ADD COLUMN trigger_kind TEXT NOT NULL DEFAULT 'newMail';
ALTER TABLE mail.automation_rules ADD COLUMN interval_minutes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail.automation_rules ADD COLUMN folder_ids TEXT NOT NULL DEFAULT '[]';
ALTER TABLE mail.automation_rules ADD COLUMN last_run_at TEXT;
ALTER TABLE mail.automation_rules ADD COLUMN quick_step TEXT;

-- Where the "after I send mail" rules of a user have got to in the stored
-- messages (mail_messages.n of the last sent copy looked at).
CREATE TABLE mail.rule_trigger_state (
  user_id     TEXT PRIMARY KEY,
  sent_cursor INTEGER NOT NULL,
  updated_at  TEXT NOT NULL
);
