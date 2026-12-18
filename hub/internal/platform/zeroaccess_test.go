package platform

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"

	"postern/hub/internal/config"
	"postern/hub/internal/vault"
	"postern/hub/internal/zakeys"
)

func b64d(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func kdfOf(p zakeys.Params) map[string]any {
	return map[string]any{"kdf": "argon2id", "salt": base64.StdEncoding.EncodeToString(p.Salt), "t": p.T, "m": p.M, "p": p.P}
}

// fastParams keeps the tests quick (the Hub accepts m >= 32 MiB).
func fastParams() zakeys.Params {
	return zakeys.Params{Salt: zakeys.Random(16), T: 2, M: 32 << 10, P: 1}
}

// TestZeroAccessFlow walks the whole life of an encryption password: turn it
// on, sign in with the derived key, a restart that locks the data, unlock,
// change the password, recover with the recovery key, turn it off.
func TestZeroAccessFlow(t *testing.T) {
	ctx := context.Background()
	h := newTestHub(t, func(c *config.Config) { c.ZeroAccess = true })
	admin, _ := h.setupAdmin()
	c, res := h.createMember(admin, "bo@example.com", "desktop")
	uid := res.User.ID
	login := func(pw string, want int) *client {
		cl := h.client("desktop")
		var ar AuthResult
		cl.call(want, "POST", "/api/v1/auth/login", map[string]any{"email": "bo@example.com", "password": pw, "client": "desktop"}, &ar)
		cl.token = ar.Token
		return cl
	}
	restart := func() {
		v, err := vault.Open(h.cfg.KeyFile, "", h.st)
		if err != nil {
			t.Fatal(err)
		}
		h.d.Vault = v
	}

	// Something sealed for the user before.
	sealed, err := h.d.Vault.Seal(ctx, uid, []byte("mailbox password"), "test:1")
	if err != nil {
		t.Fatal(err)
	}

	// Turn it on.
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
	if !st.Enabled || st.Locked {
		t.Fatalf("after enabling: %+v", st)
	}
	c.call(409, "POST", "/api/v1/account/encryption", map[string]any{}, nil)
	// The old password endpoint and an admin reset can't touch it.
	c.call(409, "POST", "/api/v1/account/password", map[string]any{"currentPassword": keys.AuthKey, "newPassword": "something else entirely"}, nil)
	if _, err := h.p.resetPassword(ctx, uid, "temporary password 1", "", "", "test"); err == nil {
		t.Fatal("an admin reset went through")
	}

	// Signing in takes the derived key, not the password.
	var pre KDF
	h.client("desktop").call(200, "POST", "/api/v1/auth/prelogin", map[string]any{"email": "BO@example.com"}, &pre)
	if pre.Kdf != "argon2id" || pre.Salt != enc(prm.Salt) || pre.M != int(prm.M) {
		t.Fatalf("prelogin: %+v", pre)
	}
	var none KDF
	h.client("desktop").call(200, "POST", "/api/v1/auth/prelogin", map[string]any{"email": "nobody@example.com"}, &none)
	if none.Kdf != "none" {
		t.Fatalf("prelogin for an unknown address: %+v", none)
	}
	login(testPassword, 401)
	c = login(keys.AuthKey, 200)

	// A restart locks the data; the Hub can't open it, the API says so.
	restart()
	if _, err := h.d.Vault.Open(ctx, uid, sealed, "test:1"); !errors.Is(err, vault.ErrLocked) {
		t.Fatalf("open while locked: %v", err)
	}
	var si SessionInfo
	c.call(200, "GET", "/api/v1/auth/session", nil, &si)
	if !si.Locked || !si.User.ZeroAccess {
		t.Fatalf("session after restart: %+v", si)
	}
	// The device unlocks it from the wrapped values.
	c.call(200, "GET", "/api/v1/account/encryption", nil, &st)
	gotK, err := zakeys.Open(keys.PwKey, b64d(t, st.WrappedK), zakeys.AADAccountKey(uid))
	if err != nil {
		t.Fatal(err)
	}
	gotDEK, err := zakeys.Open(gotK, b64d(t, st.WrappedDEK), zakeys.AADDataKey(uid))
	if err != nil {
		t.Fatal(err)
	}
	c.call(403, "POST", "/api/v1/account/unlock", map[string]any{"key": enc(zakeys.Random(32))}, nil)
	c.call(204, "POST", "/api/v1/account/unlock", map[string]any{"key": enc(gotDEK)}, nil)
	if pt, err := h.d.Vault.Open(ctx, uid, sealed, "test:1"); err != nil || string(pt) != "mailbox password" {
		t.Fatalf("open after unlock: %q %v", pt, err)
	}

	// Change the password: only K is wrapped again.
	prm2 := fastParams()
	keys2 := zakeys.Derive("a new encryption password", prm2)
	c.call(200, "POST", "/api/v1/account/encryption/password", map[string]any{
		"password": keys.AuthKey, "authKey": keys2.AuthKey, "kdf": kdfOf(prm2),
		"wrappedK": enc(zakeys.Seal(keys2.PwKey, K, zakeys.AADAccountKey(uid))),
	}, nil)
	login(keys.AuthKey, 401)
	c = login(keys2.AuthKey, 200)

	// Forgot it: the recovery key.
	h.client("desktop").call(401, "POST", "/api/v1/auth/recover/begin", map[string]any{"email": "bo@example.com", "recoveryAuth": zakeys.RecoveryAuth(zakeys.Random(32))}, nil)
	var rb struct{ Token, WrappedKRecovery string }
	h.client("desktop").call(200, "POST", "/api/v1/auth/recover/begin", map[string]any{"email": "bo@example.com", "recoveryAuth": zakeys.RecoveryAuth(rec)}, &rb)
	k3, err := zakeys.Open(rec, b64d(t, rb.WrappedKRecovery), zakeys.AADAccountKeyRecovery(uid))
	if err != nil || string(k3) != string(K) {
		t.Fatalf("recovery unwrap: %v", err)
	}
	prm3 := fastParams()
	keys3 := zakeys.Derive("recovered password here", prm3)
	h.client("desktop").call(204, "POST", "/api/v1/auth/recover/finish", map[string]any{
		"token": rb.Token, "authKey": keys3.AuthKey, "kdf": kdfOf(prm3),
		"wrappedK": enc(zakeys.Seal(keys3.PwKey, k3, zakeys.AADAccountKey(uid))),
	}, nil)
	h.client("desktop").call(401, "POST", "/api/v1/auth/recover/finish", map[string]any{
		"token": rb.Token, "authKey": keys3.AuthKey, "kdf": kdfOf(prm3), "wrappedK": enc(zakeys.Seal(keys3.PwKey, k3, "x")),
	}, nil)
	c.call(401, "GET", "/api/v1/auth/session", nil, nil) // recovery signed every device out
	c = login(keys3.AuthKey, 200)

	// Turn it off: the Hub wraps the key with the master key again.
	c.call(200, "DELETE", "/api/v1/account/encryption", map[string]any{"password": keys3.AuthKey, "newPassword": "plain password again"}, &st)
	if st.Enabled {
		t.Fatalf("after disabling: %+v", st)
	}
	login(keys3.AuthKey, 401)
	login("plain password again", 200)
	restart()
	if pt, err := h.d.Vault.Open(ctx, uid, sealed, "test:1"); err != nil || string(pt) != "mailbox password" {
		t.Fatalf("open after turning it off and a restart: %q %v", pt, err)
	}
}

// TestZeroAccessOff: a Hub without POSTERN_ZERO_ACCESS doesn't let users turn it on.
func TestZeroAccessOff(t *testing.T) {
	h := newTestHub(t, nil)
	c, _ := h.setupAdmin()
	var st Encryption
	c.call(200, "GET", "/api/v1/account/encryption", nil, &st)
	if st.Available || st.Enabled {
		t.Fatalf("%+v", st)
	}
	c.call(403, "POST", "/api/v1/account/encryption", map[string]any{}, nil)
}
