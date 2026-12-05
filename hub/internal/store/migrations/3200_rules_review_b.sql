-- mail-compose (automation): fixes from the rule mail review
-- (docs/dev/rules/REVIEW-B.md).

-- #1: a kept copy expires custodyRetentionDays after the rule job that used
-- it finished (not after it was made), and never while a job may still need
-- it (bounce watch window, a bounce waiting for the user).
ALTER TABLE mail_custody ADD COLUMN finished_at TEXT;
-- #6: a restore in progress (lease). Set before the import, cleared when it
-- failed; restored_at is set only after the import succeeded. A lease left by
-- a crash is resumed by the worker once it is older than the lease time.
ALTER TABLE mail_custody ADD COLUMN restoring_at TEXT;
CREATE INDEX mail_custody_restoring ON mail_custody(restoring_at) WHERE restoring_at IS NOT NULL;
UPDATE mail_custody SET finished_at = (SELECT o.updated_at FROM rule_outbound o
  WHERE o.user_id = mail_custody.user_id AND o.custody_id = mail_custody.id AND o.stage = 'done' LIMIT 1)
  WHERE kind != 'capture';

-- #5: automatic requeues of auth-class failures once the mailbox works again.
ALTER TABLE rule_outbound ADD COLUMN auto_retries INTEGER NOT NULL DEFAULT 0;

-- #13: the worker's due queries read open rows only.
CREATE INDEX rule_outbound_open ON rule_outbound(next_attempt_at) WHERE stage != 'done';
CREATE INDEX rule_outbound_lane ON rule_outbound(mailbox_id, next_attempt_at) WHERE stage != 'done';
CREATE INDEX rule_outbound_attention ON rule_outbound(user_id, status, created_at);
CREATE INDEX rule_outbound_auth ON rule_outbound(mailbox_id) WHERE status = 'needs_attention' AND error_class = 'auth';
-- #1/#14: which rows still need a kept copy.
CREATE INDEX rule_outbound_custody ON rule_outbound(user_id, custody_id);

-- #8: a bounce on a row still in stage 'sent' left it stuck; it is made due
-- again so its cleanup runs (it keeps waiting for the user afterwards).
UPDATE rule_outbound SET next_attempt_at = updated_at WHERE stage = 'sent' AND status = 'needs_attention';
