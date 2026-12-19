-- Folder management (batch 1C): an optional colour per folder, kept with the
-- folder prefs (control plane, keyed by the deterministic folder id).
ALTER TABLE mail.mail_folder_prefs ADD COLUMN color TEXT NOT NULL DEFAULT '';
