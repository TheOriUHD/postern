-- Platform: last web-app (browser cookie session) use per user, read by
-- mail-core through core.ActivityReader to pick watch or full mode
-- (docs/dev/DIRECT-MODE.md §7). Written at most every few minutes per user.
CREATE TABLE user_web_activity (
  user_id     TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  last_web_at TEXT NOT NULL
);
