-- mail-compose (automation): MailManager rules, phase C (docs/dev/RULES-PLAN.md
-- §3.5-3.7, docs/dev/rules/PHASE-C.md): rule jobs that call out (webhooks,
-- notifications, alert channel deliveries), raised alerts and alert channels.

-- Durable jobs that are not rule mail: a webhook POST, a rule notification,
-- one delivery of an alert or notification to one alert channel. The step
-- runner (or RecordAlert) inserts the row and kicks the worker; the worker
-- retries (1 m, 5 m, 30 m, 2 h, 6 h) and resumes after a restart. run_key
-- makes a re-run of the same evaluation (or alert) a no-op.
CREATE TABLE rule_jobs (
  id              TEXT PRIMARY KEY,              -- rjb_…
  user_id         TEXT NOT NULL,
  run_key         TEXT NOT NULL,
  kind            TEXT NOT NULL,                 -- webhook | notify | channel
  rule_id         TEXT NOT NULL DEFAULT '',
  target          TEXT NOT NULL DEFAULT '',      -- webhook URL, or the channel (ntfy | discord | gotify)
  payload         TEXT NOT NULL DEFAULT '{}',    -- JSON, depends on kind
  status          TEXT NOT NULL,                 -- waiting | running | done | failed
  attempts        INTEGER NOT NULL DEFAULT 0,
  next_attempt_at TEXT NOT NULL,
  error           TEXT NOT NULL DEFAULT '',
  created_at      TEXT NOT NULL,
  updated_at      TEXT NOT NULL,
  UNIQUE (user_id, run_key)
);
CREATE INDEX rule_jobs_due ON rule_jobs(status, next_attempt_at);
CREATE INDEX rule_jobs_updated ON rule_jobs(updated_at);

-- Alerts about rule mail (protocol Alert). One open row per condition
-- (dedupe_key): raising it again while it is open only counts it.
CREATE TABLE rule_alerts (
  id           TEXT PRIMARY KEY,                 -- alr_…
  user_id      TEXT NOT NULL,
  kind         TEXT NOT NULL,                    -- sending_paused | queue_needs_attention | mailbox_needs_signin | rule_failed
  message      TEXT NOT NULL,
  mailbox_id   TEXT NOT NULL DEFAULT '',
  rule_id      TEXT NOT NULL DEFAULT '',
  outbound_id  TEXT NOT NULL DEFAULT '',
  dedupe_key   TEXT NOT NULL,
  count        INTEGER NOT NULL DEFAULT 1,
  created_at   TEXT NOT NULL,
  last_at      TEXT NOT NULL,
  dismissed_at TEXT
);
CREATE INDEX rule_alerts_user ON rule_alerts(user_id, created_at);
CREATE UNIQUE INDEX rule_alerts_open ON rule_alerts(user_id, dedupe_key) WHERE dismissed_at IS NULL;

-- Where else alerts go (ntfy, Discord, Gotify). Secrets are sealed with the
-- user's vault key and never returned by the API.
CREATE TABLE rule_alert_channels (
  user_id         TEXT PRIMARY KEY,
  settings        TEXT NOT NULL DEFAULT '{}',    -- JSON: enabled flags, servers, topic
  ntfy_token      BLOB,
  discord_webhook BLOB,
  gotify_token    BLOB,
  updated_at      TEXT NOT NULL
);

-- Automatic replies: at most one per sender per mailbox per day.
CREATE INDEX rule_outbound_reply ON rule_outbound(user_id, mailbox_id, kind, created_at);

-- POST /rules/test reads the newest messages of a user (RecentMessageIDs).
CREATE INDEX mail_messages_received ON mail_messages(user_id, received_at, n);
