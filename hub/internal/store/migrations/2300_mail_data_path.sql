-- mail-core: data path speed (docs/dev/app-map/data-path.md). Owner: mail-core.
--
-- Everything here keeps a derived value next to the rows it is derived from,
-- maintained by triggers, so no code path can forget to update it and reads
-- never scan a mailbox to answer a question about one folder or one thread.

-- ─── D-003: reconciling a message whose ref became invalid ───
-- Only stale rows are in the index, so the lookup by Message-ID per new
-- message costs nothing while a mailbox has none (the normal case).
CREATE INDEX mail_messages_stale ON mail_messages(mailbox_id, message_id_header) WHERE stale = 1;

-- ─── D-004: folder counters ───
-- total = messages in the folder, unread = of those not seen and not a draft.
ALTER TABLE mail_folders ADD COLUMN local_total INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mail_folders ADD COLUMN local_unread INTEGER NOT NULL DEFAULT 0;

UPDATE mail_folders SET
  local_total = (SELECT COUNT(*) FROM mail_message_folders mf JOIN mail_messages m ON m.id = mf.message_id
                 WHERE mf.folder_id = mail_folders.id),
  local_unread = (SELECT COUNT(*) FROM mail_message_folders mf JOIN mail_messages m ON m.id = mf.message_id
                  WHERE mf.folder_id = mail_folders.id AND m.seen = 0 AND m.draft = 0);

CREATE TRIGGER mail_message_folders_count_ai AFTER INSERT ON mail_message_folders
BEGIN
  UPDATE mail_folders SET
    local_total = local_total + (SELECT COUNT(*) FROM mail_messages m WHERE m.id = NEW.message_id),
    local_unread = local_unread + (SELECT COUNT(*) FROM mail_messages m WHERE m.id = NEW.message_id AND m.seen = 0 AND m.draft = 0)
  WHERE id = NEW.folder_id;
END;

CREATE TRIGGER mail_message_folders_count_ad AFTER DELETE ON mail_message_folders
BEGIN
  UPDATE mail_folders SET
    local_total = local_total - (SELECT COUNT(*) FROM mail_messages m WHERE m.id = OLD.message_id),
    local_unread = local_unread - (SELECT COUNT(*) FROM mail_messages m WHERE m.id = OLD.message_id AND m.seen = 0 AND m.draft = 0)
  WHERE id = OLD.folder_id;
END;

CREATE TRIGGER mail_messages_count_au AFTER UPDATE OF seen, draft ON mail_messages
WHEN (OLD.seen = 0 AND OLD.draft = 0) <> (NEW.seen = 0 AND NEW.draft = 0)
BEGIN
  UPDATE mail_folders SET
    local_unread = local_unread + (CASE WHEN NEW.seen = 0 AND NEW.draft = 0 THEN 1 ELSE -1 END)
  WHERE id IN (SELECT folder_id FROM mail_message_folders WHERE message_id = NEW.id);
END;

-- A message leaves its folders before it goes (while it can still be counted).
CREATE TRIGGER mail_messages_count_bd BEFORE DELETE ON mail_messages
BEGIN
  DELETE FROM mail_message_folders WHERE message_id = OLD.id;
END;

-- ─── D-015, D-034: folder and tag views ───
-- One row per (folder or tag, thread), ordered like the thread list, so a
-- page of a folder or tag view reads only that page. label_id is a folder id
-- or a tag id (their prefixes differ). Mirrors mail_threads.folder_ids,
-- tag_ids and sort_key.
CREATE TABLE mail_thread_labels (
  label_id  TEXT NOT NULL,
  sort_key  TEXT NOT NULL,
  thread_id TEXT NOT NULL,
  PRIMARY KEY (label_id, sort_key, thread_id)
) WITHOUT ROWID;
CREATE INDEX mail_thread_labels_thread ON mail_thread_labels(thread_id);

INSERT OR IGNORE INTO mail_thread_labels(label_id, sort_key, thread_id)
  SELECT j.value, t.sort_key, t.id FROM mail_threads t, json_each(t.folder_ids) j WHERE j.value <> '';
INSERT OR IGNORE INTO mail_thread_labels(label_id, sort_key, thread_id)
  SELECT j.value, t.sort_key, t.id FROM mail_threads t, json_each(t.tag_ids) j WHERE j.value <> '';

CREATE TRIGGER mail_threads_labels_ai AFTER INSERT ON mail_threads
WHEN NEW.folder_ids <> '[]' OR NEW.tag_ids <> '[]'
BEGIN
  INSERT OR IGNORE INTO mail_thread_labels(label_id, sort_key, thread_id)
    SELECT value, NEW.sort_key, NEW.id FROM json_each(NEW.folder_ids) WHERE value <> ''
    UNION
    SELECT value, NEW.sort_key, NEW.id FROM json_each(NEW.tag_ids) WHERE value <> '';
END;

CREATE TRIGGER mail_threads_labels_au AFTER UPDATE OF folder_ids, tag_ids, sort_key ON mail_threads
WHEN OLD.folder_ids <> NEW.folder_ids OR OLD.tag_ids <> NEW.tag_ids OR OLD.sort_key <> NEW.sort_key
BEGIN
  DELETE FROM mail_thread_labels WHERE thread_id = OLD.id;
  INSERT OR IGNORE INTO mail_thread_labels(label_id, sort_key, thread_id)
    SELECT value, NEW.sort_key, NEW.id FROM json_each(NEW.folder_ids) WHERE value <> ''
    UNION
    SELECT value, NEW.sort_key, NEW.id FROM json_each(NEW.tag_ids) WHERE value <> '';
END;

CREATE TRIGGER mail_threads_labels_ad AFTER DELETE ON mail_threads
BEGIN
  DELETE FROM mail_thread_labels WHERE thread_id = OLD.id;
END;

-- ─── D-034: views with few matching threads ───
-- Without these the list walks every thread of the user to find a page.
CREATE INDEX mail_threads_snoozed_user ON mail_threads(user_id, sort_key DESC, id DESC)
  WHERE snoozed_until IS NOT NULL;
CREATE INDEX mail_threads_followup_user ON mail_threads(user_id, sort_key DESC, id DESC)
  WHERE follow_up_at IS NOT NULL;
CREATE INDEX mail_threads_archive ON mail_threads(user_id, sort_key DESC, id DESC)
  WHERE in_archive = 1 AND in_inbox = 0;
-- One inbox tab (category) without walking the other tabs' threads.
CREATE INDEX mail_threads_inbox_category ON mail_threads(user_id, category, pinned DESC, sort_key DESC, id DESC)
  WHERE in_inbox = 1 AND snoozed_until IS NULL AND screened = 0;

-- ─── D-014: search reads narrow indexes instead of every message row ───
-- from: filters are decided on the sender index alone.
DROP INDEX mail_messages_from;
CREATE INDEX mail_messages_from ON mail_messages(user_id, from_email, from_name, thread_id, deleting);
-- Full-text hits (rowids) resolve to their threads without touching the wide
-- message rows.
CREATE INDEX mail_messages_search ON mail_messages(n, user_id, deleting, thread_id);

-- ─── D-006, D-036: mailbox sync bookkeeping ───
-- bulk_since: when the running backfill or resync began (mail received after
--   it is new mail, not history).
-- full_sync_state / watch_since: the full-mode cursor kept while the Hub only
--   watches the inbox, and since when, so a return to the web app catches up
--   instead of starting over while the copy is still there.
ALTER TABLE mail_mailboxes ADD COLUMN bulk_since TEXT;
ALTER TABLE mail_mailboxes ADD COLUMN full_sync_state BLOB;
ALTER TABLE mail_mailboxes ADD COLUMN watch_since TEXT;
