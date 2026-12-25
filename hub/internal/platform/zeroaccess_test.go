package platform

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"postern/hub/internal/config"
	"postern/hub/internal/keykeep"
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

	// Turn it on: the device gets a fresh data key, not the one old backups hold.
	oldDEK, err := h.d.Vault.DataKey(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	var dk struct{ Key string }
	c.call(200, "POST", "/api/v1/account/encryption/key", map[string]any{"password": testPassword}, &dk)
	dek := b64d(t, dk.Key)
	if bytes.Equal(dek, oldDEK) {
		t.Fatal("turning it on kept the old data key")
	}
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
	// A restart of the process keeps it unlocked when systemd held the keys (keykeep).
	{
		mem := &memStore{}
		keykeep.NewWith(h.d.Vault, h.d.Log, mem).Save(ctx)
		if len(mem.data) == 0 || bytes.Contains(mem.data, gotDEK) {
			t.Fatalf("kept keys: %d bytes, sealed: %v", len(mem.data), !bytes.Contains(mem.data, gotDEK))
		}
		v, err := vault.Open(h.cfg.KeyFile, "", h.st)
		if err != nil {
			t.Fatal(err)
		}
		if !v.Locked(ctx, uid) {
			t.Fatal("a new process starts unlocked without the kept keys")
		}
		if n := keykeep.NewWith(v, h.d.Log, mem).Restore(ctx); n != 1 || v.Locked(ctx, uid) {
			t.Fatalf("restored %d, locked %v", n, v.Locked(ctx, uid))
		}
		// An orderly shutdown starts the clock: used right away, not after MaxAway.
		keykeep.NewWith(h.d.Vault, h.d.Log, mem).Stopping(ctx)
		for _, c := range []struct {
			away time.Duration
			want int
		}{{time.Minute, 1}, {keykeep.MaxAway + time.Minute, 0}} {
			vs, _ := vault.Open(h.cfg.KeyFile, "", h.st)
			k := keykeep.NewWith(vs, h.d.Log, mem)
			k.SetClock(func() time.Time { return time.Now().Add(c.away) })
			if n := k.Restore(ctx); n != c.want || vs.Locked(ctx, uid) != (c.want == 0) {
				t.Fatalf("%s after the shutdown: restored %d, locked %v", c.away, n, vs.Locked(ctx, uid))
			}
		}
		// Kept keys sealed by another Hub's key unlock nothing.
		other := &memStore{data: append([]byte(nil), mem.data...)}
		other.data[len(other.data)-1] ^= 1
		v2, _ := vault.Open(h.cfg.KeyFile, "", h.st)
		if n := keykeep.NewWith(v2, h.d.Log, other).Restore(ctx); n != 0 || !v2.Locked(ctx, uid) {
			t.Fatal("tampered kept keys unlocked the data")
		}
	}
	// What is written now can't be opened with the key old backups hold.
	sealed2, err := h.d.Vault.Seal(ctx, uid, []byte("new mail"), "test:2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := zakeys.Open(oldDEK, sealed2, "test:2"); err == nil {
		t.Fatal("the old data key opens new data")
	}
	if pt, err := zakeys.Open(gotDEK, sealed2, "test:2"); err != nil || string(pt) != "new mail" {
		t.Fatalf("new data with the new key: %q %v", pt, err)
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

// TestZeroAccessOff: a Hub with POSTERN_ZERO_ACCESS=0 doesn't let users turn it on.
func TestZeroAccessOff(t *testing.T) {
	h := newTestHub(t, func(c *config.Config) { c.ZeroAccess = false })
	c, _ := h.setupAdmin()
	var st Encryption
	c.call(200, "GET", "/api/v1/account/encryption", nil, &st)
	if st.Available || st.Enabled {
		t.Fatalf("%+v", st)
	}
	c.call(403, "POST", "/api/v1/account/encryption", map[string]any{}, nil)
}

// TestZeroAccessStartOver: password and recovery key both lost. An admin
// starts the account over: new keys, the encryption password is off, old
// sealed data can't be read, mailboxes ask to sign in again.
func TestZeroAccessStartOver(t *testing.T) {
	ctx := context.Background()
	h := newTestHub(t, func(c *config.Config) { c.ZeroAccess = true })
	admin, _ := h.setupAdmin()
	c, res := h.createMember(admin, "cy@example.com", "desktop")
	uid := res.User.ID
	sealed, err := h.d.Vault.Seal(ctx, uid, []byte("mailbox password"), "test:1")
	if err != nil {
		t.Fatal(err)
	}
	var dk struct{ Key string }
	c.call(200, "POST", "/api/v1/account/encryption/key", map[string]any{"password": testPassword}, &dk)
	dek := b64d(t, dk.Key)
	prm := fastParams()
	keys := zakeys.Derive(testPassword, prm)
	K, rec := zakeys.Random(32), zakeys.Random(32)
	enc := base64.StdEncoding.EncodeToString
	c.call(200, "POST", "/api/v1/account/encryption", map[string]any{
		"password": testPassword, "authKey": keys.AuthKey, "kdf": kdfOf(prm),
		"wrappedK":         enc(zakeys.Seal(keys.PwKey, K, zakeys.AADAccountKey(uid))),
		"wrappedKRecovery": enc(zakeys.Seal(rec, K, zakeys.AADAccountKeyRecovery(uid))),
		"recoveryAuth":     zakeys.RecoveryAuth(rec),
		"wrappedDek":       enc(zakeys.Seal(K, dek, zakeys.AADDataKey(uid))),
		"kcv":              enc(zakeys.KCV(dek)),
	}, nil)

	// A plain reset is refused and says how to start over.
	var e struct {
		Error struct{ Code string }
	}
	admin.call(409, "POST", "/api/v1/admin/users/"+uid+"/reset-password", nil, &e)
	if e.Error.Code != "start_over_needed" {
		t.Fatalf("code %q", e.Error.Code)
	}
	var out struct{ TemporaryPassword string }
	admin.call(200, "POST", "/api/v1/admin/users/"+uid+"/reset-password", map[string]any{"startOver": true}, &out)

	var st Encryption
	cl := h.client("desktop")
	var ar AuthResult
	cl.call(200, "POST", "/api/v1/auth/login", map[string]any{"email": "cy@example.com", "password": out.TemporaryPassword, "client": "desktop"}, &ar)
	cl.call(200, "GET", "/api/v1/account/encryption", nil, &st)
	if st.Enabled || st.Locked {
		t.Fatalf("after starting over: %+v", st)
	}
	if _, err := h.d.Vault.Open(ctx, uid, sealed, "test:1"); err == nil {
		t.Fatal("data sealed with the old key still opens")
	}
	if fresh, err := h.d.Vault.Seal(ctx, uid, []byte("x"), "test:2"); err != nil {
		t.Fatal(err)
	} else if pt, err := h.d.Vault.Open(ctx, uid, fresh, "test:2"); err != nil || string(pt) != "x" {
		t.Fatalf("new key: %q %v", pt, err)
	}
	// Survives a restart: the new key is wrapped by the master key.
	v, err := vault.Open(h.cfg.KeyFile, "", h.st)
	if err != nil {
		t.Fatal(err)
	}
	if v.Locked(ctx, uid) {
		t.Fatal("locked after starting over and a restart")
	}
}

// memStore stands in for systemd's file descriptor store.
type memStore struct{ data []byte }

func (m *memStore) Take(string) ([]byte, error) { return m.data, nil }
func (m *memStore) Put(_ string, d []byte) error {
	m.data = append([]byte(nil), d...)
	return nil
}
func (m *memStore) Remove(string) error { m.data = nil; return nil }
