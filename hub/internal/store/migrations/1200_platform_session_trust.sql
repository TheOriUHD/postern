-- Platform: how a session was established (hub-security audit HS-01/HS-02).
--
-- sessions.auth_at: when the user last proved a credential on this session
-- (password, passkey, SSO, TOTP; app sign-in inherits it from the browser
-- session that confirmed it). Sensitive account changes accept a recent
-- auth_at instead of the password. NULL = never (paired devices, sessions
-- from before this migration).
--
-- sessions.trusted: the session may read the mailbox credentials vault
-- (GET /api/v1/vault/mailboxes). Set for sign-ins with a credential, for app
-- sign-ins confirmed in the browser, and for devices paired by an approval
-- from a trusted app; never for devices approved from a browser session.
-- Existing sessions keep access.
ALTER TABLE sessions ADD COLUMN auth_at TEXT;
ALTER TABLE sessions ADD COLUMN trusted INTEGER NOT NULL DEFAULT 0;
UPDATE sessions SET trusted = 1;

-- Whether the approving session was a trusted app, copied to the paired device.
ALTER TABLE pairing_claims ADD COLUMN approver_trusted INTEGER NOT NULL DEFAULT 0;
