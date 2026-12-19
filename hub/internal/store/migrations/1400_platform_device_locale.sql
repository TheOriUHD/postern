-- The language (Accept-Language) and IANA time zone each device last sent, so text the Hub
-- writes on its own (notifications, security warnings) follows the user's language when the
-- account's language is "system", and reply/forward dates use the user's time zone.
ALTER TABLE devices ADD COLUMN locale TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN time_zone TEXT NOT NULL DEFAULT '';
