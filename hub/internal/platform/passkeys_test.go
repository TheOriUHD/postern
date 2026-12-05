package platform

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
)

// ─── a tiny software authenticator (ES256, "none" attestation) ───

func cborHead(major byte, n uint64) []byte {
	switch {
	case n < 24:
		return []byte{major<<5 | byte(n)}
	case n < 1<<8:
		return []byte{major<<5 | 24, byte(n)}
	case n < 1<<16:
		return []byte{major<<5 | 25, byte(n >> 8), byte(n)}
	default:
		return []byte{major<<5 | 26, byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
	}
}

func cborInt(i int64) []byte {
	if i >= 0 {
		return cborHead(0, uint64(i))
	}
	return cborHead(1, uint64(-1-i))
}
func cborBytes(b []byte) []byte { return append(cborHead(2, uint64(len(b))), b...) }
func cborText(s string) []byte  { return append(cborHead(3, uint64(len(s))), s...) }
func cborMap(kv ...[]byte) []byte {
	out := cborHead(5, uint64(len(kv)/2))
	for _, b := range kv {
		out = append(out, b...)
	}
	return out
}

type softAuthenticator struct {
	key    *ecdsa.PrivateKey
	credID []byte
	user   []byte // user handle from registration
	count  uint32
	rpID   string
	origin string
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func newSoftAuthenticator(t *testing.T, rpID, origin string) *softAuthenticator {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 32)
	rand.Read(id)
	return &softAuthenticator{key: k, credID: id, rpID: rpID, origin: origin}
}

func (a *softAuthenticator) authData(attested bool) []byte {
	rp := sha256.Sum256([]byte(a.rpID))
	flags := byte(0x01 | 0x04) // UP | UV
	if attested {
		flags |= 0x40 // AT
	}
	a.count++
	out := append([]byte{}, rp[:]...)
	out = append(out, flags)
	out = binary.BigEndian.AppendUint32(out, a.count)
	if attested {
		out = append(out, make([]byte, 16)...) // AAGUID
		out = binary.BigEndian.AppendUint16(out, uint16(len(a.credID)))
		out = append(out, a.credID...)
		raw, err := a.key.PublicKey.Bytes() // 0x04 || X || Y
		if err != nil {
			panic(err)
		}
		x, y := raw[1:33], raw[33:65]
		out = append(out, cborMap(cborInt(1), cborInt(2), cborInt(3), cborInt(-7), cborInt(-1), cborInt(1),
			cborInt(-2), cborBytes(x), cborInt(-3), cborBytes(y))...)
	}
	return out
}

func (a *softAuthenticator) clientData(typ, challenge string) []byte {
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": challenge, "origin": a.origin, "crossOrigin": false})
	return b
}

// register answers navigator.credentials.create() options.
func (a *softAuthenticator) register(t *testing.T, opts map[string]any) map[string]any {
	pk := opts["publicKey"].(map[string]any)
	user, err := base64.RawURLEncoding.DecodeString(pk["user"].(map[string]any)["id"].(string))
	if err != nil {
		t.Fatalf("user.id: %v", err)
	}
	a.user = user
	cd := a.clientData("webauthn.create", pk["challenge"].(string))
	att := cborMap(cborText("fmt"), cborText("none"), cborText("attStmt"), cborMap(), cborText("authData"), cborBytes(a.authData(true)))
	return map[string]any{
		"id": b64(a.credID), "rawId": b64(a.credID), "type": "public-key",
		"response": map[string]any{"clientDataJSON": b64(cd), "attestationObject": b64(att)},
	}
}

// login answers navigator.credentials.get() options (discoverable).
func (a *softAuthenticator) login(t *testing.T, opts map[string]any) map[string]any {
	pk := opts["publicKey"].(map[string]any)
	cd := a.clientData("webauthn.get", pk["challenge"].(string))
	ad := a.authData(false)
	h := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, ad...), h[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, a.key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{
		"id": b64(a.credID), "rawId": b64(a.credID), "type": "public-key",
		"response": map[string]any{"clientDataJSON": b64(cd), "authenticatorData": b64(ad), "signature": b64(sig), "userHandle": b64(a.user)},
	}
}

func TestPasskeyCeremonies(t *testing.T) {
	h := newTestHub(t, nil)
	admin, setup := h.setupAdmin()
	auth := newSoftAuthenticator(t, "localhost", h.cfg.PublicURL)

	var begin struct {
		FlowID  string         `json:"flowId"`
		Options map[string]any `json:"options"`
	}
	admin.call(200, "POST", "/api/v1/account/passkeys/register/begin", nil, &begin)
	var pk Passkey
	admin.call(200, "POST", "/api/v1/account/passkeys/register/finish", map[string]any{
		"flowId": begin.FlowID, "credential": auth.register(t, begin.Options), "name": "YubiKey",
	}, &pk)
	if pk.ID == "" || pk.Name != "YubiKey" {
		t.Fatalf("passkey: %+v", pk)
	}
	var si SessionInfo
	admin.call(200, "GET", "/api/v1/auth/session", nil, &si)
	if si.User.PasskeyCount != 1 {
		t.Fatalf("passkeyCount: %d", si.User.PasskeyCount)
	}

	// Discoverable sign-in on a new device.
	phone := h.client("ios")
	phone.call(200, "POST", "/api/v1/auth/passkeys/login/begin", map[string]any{}, &begin)
	var res AuthResult
	phone.call(200, "POST", "/api/v1/auth/passkeys/login/finish", map[string]any{
		"flowId": begin.FlowID, "credential": auth.login(t, begin.Options), "client": "ios", "deviceName": "Phone",
	}, &res)
	if res.User.ID != setup.User.ID || res.Token == "" || res.Device.Name != "Phone" {
		t.Fatalf("passkey login: %+v", res)
	}
	// A replayed assertion (same flow) fails.
	if r := phone.raw("POST", "/api/v1/auth/passkeys/login/finish", map[string]any{
		"flowId": begin.FlowID, "credential": auth.login(t, begin.Options), "client": "ios",
	}, nil); r.StatusCode != 400 {
		t.Fatalf("replayed flow: %d %s", r.StatusCode, r.body)
	}
	// A signature counter going backwards is rejected (cloned authenticator).
	phone.call(200, "POST", "/api/v1/auth/passkeys/login/begin", map[string]any{}, &begin)
	auth.count = 0
	if r := phone.raw("POST", "/api/v1/auth/passkeys/login/finish", map[string]any{
		"flowId": begin.FlowID, "credential": auth.login(t, begin.Options), "client": "ios",
	}, nil); r.StatusCode != 401 {
		t.Fatalf("cloned authenticator: %d %s", r.StatusCode, r.body)
	}
	var events struct{ Events []SecurityEvent }
	admin.call(200, "GET", "/api/v1/account/security-events", nil, &events)
	if e := events.Events[0]; e.Kind != "login_failed" || !strings.Contains(e.Detail, "cloned") {
		t.Fatalf("clone event: %+v", e)
	}

	var list struct{ Passkeys []Passkey }
	admin.call(200, "GET", "/api/v1/account/passkeys", nil, &list)
	if len(list.Passkeys) != 1 || list.Passkeys[0].LastUsedAt == "" {
		t.Fatalf("list: %+v", list)
	}
	admin.call(204, "DELETE", "/api/v1/account/passkeys/"+pk.ID, nil, nil)
	if r := admin.raw("DELETE", "/api/v1/account/passkeys/"+pk.ID, nil, nil); r.StatusCode != 404 {
		t.Fatalf("delete twice: %d", r.StatusCode)
	}
	// After removal the credential no longer signs in.
	auth.count = 100
	phone.call(200, "POST", "/api/v1/auth/passkeys/login/begin", map[string]any{}, &begin)
	if r := phone.raw("POST", "/api/v1/auth/passkeys/login/finish", map[string]any{
		"flowId": begin.FlowID, "credential": auth.login(t, begin.Options), "client": "ios",
	}, nil); r.StatusCode != 401 {
		t.Fatalf("removed passkey: %d %s", r.StatusCode, r.body)
	}
}
