-- Platform: companion devices (an Apple Watch signed in through its iPhone,
-- POST /api/v1/devices/current/companions).
--
-- devices.parent_device_id: the device that created this companion. Revoking or
-- signing out the parent signs out its companions (the Hub does that
-- explicitly, so their WebSockets close and their change-log entries go; the
-- cascade is the backstop). A companion session is only valid while its parent
-- has a valid session. NULL for every other device.
ALTER TABLE devices ADD COLUMN parent_device_id TEXT REFERENCES devices(id) ON DELETE CASCADE;
CREATE INDEX devices_parent ON devices(parent_device_id);
