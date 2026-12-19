package platform

import (
	"encoding/base64"
	"testing"

	"postern/hub/internal/config"
	"postern/hub/internal/zakeys"
)

// enableZeroAccess turns the encryption password on for c (signed in with
// testPassword) and returns the derived keys and the account key.
func enableZeroAccess(t *testing.T, c *client, uid string) (zakeys.Keys, []byte) {
	t.Helper()
	var dk struct{ Key string }
	c.call(200, "POST", "/api/v1/account/encryption/key", map[string]any{"password": testPassword}, &dk)
	dek := b64d(t, dk.Key)
	prm := fastParams()
	keys := zakeys.Derive(testPassword, prm)
	K, rec := zakeys.Random(32), zakeys.Random(32)
	enc := base64.StdEncoding.EncodeToString
	var st Encryption
	c.call(200, "POST", "/api/v1/account/encryption", map[string]any{
		"password": testPassword, "authKey": keys.AuthKey, "kdf": kdfOf(prm),
		"wrappedK":         enc(zakeys.Seal(keys.PwKey, K, zakeys.AADAccountKey(uid))),
		"wrappedKRecovery": enc(zakeys.Seal(rec, K, zakeys.AADAccountKeyRecovery(uid))),
		"recoveryAuth":     zakeys.RecoveryAuth(rec),
		"wrappedDek":       enc(zakeys.Seal(K, dek, zakeys.AADDataKey(uid))),
		"kcv":              enc(zakeys.KCV(dek)),
	}, &st)
	if !st.Enabled {
		t.Fatalf("not enabled: %+v", st)
	}
	return keys, K
}

func indexHolders(t *testing.T, h *testHub) map[string]bool {
	t.Helper()
	rows, err := h.st.R.Query(`SELECT holder FROM index_keys`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var s string
		rows.Scan(&s)
		out[s] = true
	}
	return out
}

// restartHub stops h and starts a Hub on the same data directory.
func restartHub(t *testing.T, h *testHub) *testHub {
	t.Helper()
	h.ts.Close()
	h.p.Close()
	h.st.Close()
	return newTestHubAt(t, h.cfg)
}

// TestIndexLock: with POSTERN_INDEX_LOCK, mail.db opens only when a user with
// an encryption password unlocks. Meanwhile signing in and unlocking work,
// everything else answers 423.
func TestIndexLock(t *testing.T) {
	h := newTestHub(t, func(c *config.Config) { c.ZeroAccess, c.IndexLock = true, true })
	admin, _ := h.setupAdmin()
	c, res := h.createMember(admin, "di@example.com", "desktop")
	uid := res.User.ID
	if got := indexHolders(t, h); !got["hub"] || len(got) != 1 {
		t.Fatalf("before anyone has an encryption password: %v", got)
	}
	admin.call(200, "PATCH", "/api/v1/settings", map[string]any{"account": map[string]any{"hubMailCopy": "always"}}, nil)

	keys, K := enableZeroAccess(t, c, uid)
	if got := indexHolders(t, h); got["hub"] || !got[uid] {
		t.Fatalf("after turning it on: %v", got)
	}

	// A restart: mail.db stays locked.
	h = restartHub(t, h)
	if h.st.MailOpen() {
		t.Fatal("mail.db opened without a user")
	}
	// Signing in works (hub.db), mail and settings answer 423 locked.
	admin2 := h.client("desktop")
	var ar AuthResult
	admin2.call(200, "POST", "/api/v1/auth/login", map[string]any{"email": "ada@example.com", "password": testPassword, "client": "desktop"}, &ar)
	admin2.token = ar.Token
	var e struct{ Error struct{ Code string } }
	admin2.call(423, "GET", "/api/v1/settings", nil, &e)
	if e.Error.Code != "locked" {
		t.Fatalf("code %q", e.Error.Code)
	}
	admin2.call(423, "GET", "/api/v1/admin/users", nil, nil)

	// The user's device unlocks: mail.db opens for everyone.
	c2 := c
	c2.h = h // same cookies, the restarted Hub
	var si SessionInfo
	c2.call(200, "GET", "/api/v1/auth/session", nil, &si)
	if !si.Locked {
		t.Fatalf("session: %+v", si)
	}
	var st Encryption
	c2.call(200, "GET", "/api/v1/account/encryption", nil, &st)
	dek, err := zakeys.Open(K, b64d(t, st.WrappedDEK), zakeys.AADDataKey(uid))
	if err != nil {
		t.Fatal(err)
	}
	c2.call(204, "POST", "/api/v1/account/unlock", map[string]any{"key": base64.StdEncoding.EncodeToString(dek)}, nil)
	if !h.st.MailOpen() {
		t.Fatal("mail.db still locked after the unlock")
	}
	var s Settings
	admin2.call(200, "GET", "/api/v1/settings", nil, &s)
	if s.Account.HubMailCopy != "always" {
		t.Fatalf("settings after the unlock: %+v", s.Account)
	}

	// Turning it off gives the index key back to the master key.
	c2.call(200, "DELETE", "/api/v1/account/encryption", map[string]any{"password": keys.AuthKey, "newPassword": "plain password again"}, &st)
	if got := indexHolders(t, h); !got["hub"] || got[uid] {
		t.Fatalf("after turning it off: %v", got)
	}
	h = restartHub(t, h)
	if !h.st.MailOpen() {
		t.Fatal("mail.db locked with nobody holding an encryption password")
	}
}

// TestIndexLockOff: without POSTERN_INDEX_LOCK the master key keeps the index
// key even when users have encryption passwords.
func TestIndexLockOff(t *testing.T) {
	h := newTestHub(t, func(c *config.Config) { c.ZeroAccess = true })
	admin, _ := h.setupAdmin()
	c, res := h.createMember(admin, "ed@example.com", "desktop")
	enableZeroAccess(t, c, res.User.ID)
	if got := indexHolders(t, h); !got["hub"] || len(got) != 1 {
		t.Fatalf("%v", got)
	}
	h = restartHub(t, h)
	if !h.st.MailOpen() {
		t.Fatal("locked")
	}
}
