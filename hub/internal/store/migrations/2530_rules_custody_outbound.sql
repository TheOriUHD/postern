-- mail-compose (automation): MailManager rules, phase B (docs/dev/RULES-PLAN.md
-- §3.3-3.6, docs/dev/rules/PHASE-B.md): custody store, staged outbound
-- queue for rule mail, sending pauses and bounce checks.

-- Copies of messages the Hub keeps for rules. The blob (vault-sealed, under
-- <BlobDir>/custody/<user>/…) was fsynced and read back with this sha256
-- before the row was committed; nothing is removed from a mailbox before
-- its row exists. Captures are kept until deleted; the other kinds expire
-- after the user's custodyRetentionDays (counted from created_at, never
-- while an unfinished rule_outbound row needs them).
CREATE TABLE mail_custody (
  id                 TEXT PRIMARY KEY,           -- cus_…
  user_id            TEXT NOT NULL,
  mailbox_id         TEXT NOT NULL,
  kind               TEXT NOT NULL,              -- redirect_source | capture | deleted | outgoing
  blob_path          TEXT NOT NULL,              -- relative to the blob dir
  sha256             TEXT NOT NULL,              -- hex, of the plain message bytes
  size               INTEGER NOT NULL,
  source_message_id  TEXT NOT NULL DEFAULT '',   -- the Postern message it was taken from
  original_folder_id TEXT NOT NULL DEFAULT '',
  seen               INTEGER NOT NULL DEFAULT 0,
  flagged            INTEGER NOT NULL DEFAULT 0,
  answered           INTEGER NOT NULL DEFAULT 0,
  message_id_header  TEXT NOT NULL DEFAULT '',
  subject            TEXT NOT NULL DEFAULT '',
  from_name          TEXT NOT NULL DEFAULT '',
  from_email         TEXT NOT NULL DEFAULT '',
  received_at        TEXT NOT NULL DEFAULT '',
  rule_id            TEXT NOT NULL DEFAULT '',
  rule_name          TEXT NOT NULL DEFAULT '',
  outbound_id        TEXT NOT NULL DEFAULT '',   -- the rule_outbound row that made it
  created_at         TEXT NOT NULL,
  restored_at        TEXT
);
CREATE INDEX mail_custody_user ON mail_custody(user_id, created_at, id);
CREATE INDEX mail_custody_created ON mail_custody(created_at);

-- Staged rule jobs. Sending kinds (redirect, forward) walk
--   pending → custody_saved → source_removed (redirect) → queued → sent → done,
-- custody kinds (capture, delete) pending → custody_saved → source_removed →
-- done, copy pending → done. Every transition is one conditional UPDATE
-- (WHERE stage = <previous>); a reconciler resumes each row from its stage
-- after a restart. run_key (StepContext.Key) makes a re-run of the same
-- evaluation a no-op.
CREATE TABLE rule_outbound (
  id              TEXT PRIMARY KEY,              -- rob_…
  user_id         TEXT NOT NULL,
  run_key         TEXT NOT NULL,
  kind            TEXT NOT NULL,                 -- redirect | forward | capture | delete | copy
  mailbox_id      TEXT NOT NULL,
  rule_id         TEXT NOT NULL DEFAULT '',
  rule_name       TEXT NOT NULL DEFAULT '',
  message_id      TEXT NOT NULL,                 -- source message (Postern id)
  source          TEXT NOT NULL DEFAULT '{}',    -- JSON snapshot of the source (folder, flags, from, subject, …)
  step            TEXT NOT NULL DEFAULT '{}',    -- JSON RuleStep
  recipients      TEXT NOT NULL DEFAULT '[]',    -- JSON string[]
  subject         TEXT NOT NULL DEFAULT '',      -- of the outgoing message
  stage           TEXT NOT NULL,
  status          TEXT NOT NULL,                 -- waiting | sending | paused | needs_attention | sent | restored | done | failed | skipped
  custody_id      TEXT NOT NULL DEFAULT '',
  out_message_id  TEXT NOT NULL DEFAULT '',      -- Message-ID of the rule mail (no brackets)
  attempts        INTEGER NOT NULL DEFAULT 0,
  next_attempt_at TEXT NOT NULL,
  send_started_at TEXT,                          -- set while a provider Send may be in flight (in-doubt after a crash)
  sent_at         TEXT,
  sent_ref        TEXT NOT NULL DEFAULT '',      -- JSON MessageRef of the provider's Sent copy, if reported
  error_class     TEXT NOT NULL DEFAULT '',      -- temporary | auth | rejected | limit | breaker
  error           TEXT NOT NULL DEFAULT '',
  bounce_at       TEXT,
  bounce_reason   TEXT NOT NULL DEFAULT '',
  created_at      TEXT NOT NULL,
  updated_at      TEXT NOT NULL,
  UNIQUE (user_id, run_key)
);
CREATE INDEX rule_outbound_due ON rule_outbound(stage, next_attempt_at);
CREATE INDEX rule_outbound_user ON rule_outbound(user_id, created_at, id);
CREATE INDEX rule_outbound_message ON rule_outbound(user_id, message_id);
CREATE INDEX rule_outbound_sent_mailbox ON rule_outbound(user_id, mailbox_id, sent_at);
CREATE INDEX rule_outbound_sent_rule ON rule_outbound(user_id, rule_id, sent_at);
CREATE INDEX rule_outbound_msgid ON rule_outbound(out_message_id);

-- A mailbox whose rule sending the circuit breaker paused.
CREATE TABLE rule_send_pause (
  mailbox_id TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL,
  until      TEXT NOT NULL,
  reason     TEXT NOT NULL DEFAULT ''
);

-- New mail that looks like a bounce of rule mail; a background pass reads
-- it and attaches it to the matching rule_outbound row.
CREATE TABLE rule_bounce_checks (
  message_id      TEXT PRIMARY KEY,
  user_id         TEXT NOT NULL,
  attempts        INTEGER NOT NULL DEFAULT 0,
  next_attempt_at TEXT NOT NULL,
  created_at      TEXT NOT NULL
);
