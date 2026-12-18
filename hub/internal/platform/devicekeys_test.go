package platform

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"postern/hub/internal/zakeys"
)

// A sealed push says only "New mail"; the device opens the preview.
func TestSealedPushPreview(t *testing.T) {
	dev := zakeys.NewDeviceKey()
	pl := RelayPushPayload{Type: "mail", Title: "Ada Lovelace", Subtitle: "Engines", Body: "The notes are done", SenderEmail: "ada@example.test",
		ThreadID: "thr_1", MessageIDHeader: "<m1@example.test>"}
	out := sealFor(pl, "New mail", dev.PublicKey().Bytes())
	if out.Title != "New mail" || out.Subtitle != "" || out.Body != "" || out.SenderEmail != "" || out.MessageIDHeader != "" || out.ThreadID != "thr_1" || out.Sealed == "" {
		t.Fatalf("readable fields leaked: %+v", out)
	}
	box, _ := base64.StdEncoding.DecodeString(out.Sealed)
	pt, err := zakeys.OpenSealed(dev, box, zakeys.PurposePush)
	if err != nil {
		t.Fatal(err)
	}
	var got sealedPreview
	if err := json.Unmarshal(pt, &got); err != nil || got.Title != "Ada Lovelace" || got.Body != "The notes are done" || got.MessageIDHeader != "<m1@example.test>" {
		t.Fatalf("preview: %+v %v", got, err)
	}
	// No key, or a wake push: unchanged.
	if sealFor(pl, "New mail", nil) != pl {
		t.Fatal("changed a push for a device without a key")
	}
	if w := (RelayPushPayload{Type: "wake"}); sealFor(w, "x", dev.PublicKey().Bytes()) != w {
		t.Fatal("sealed a wake push")
	}
}

// The approving device passes the account key sealed to the new device's key;
// the Hub only relays it, and keeps the new device's key for its pushes.
func TestPairingPassesAccountKey(t *testing.T) {
	h := newTestHub(t, nil)
	admin, _ := h.setupAdmin()

	admin.call(400, "PUT", "/api/v1/devices/current/key", map[string]any{"publicKey": "AAAA"}, nil)
	own := zakeys.NewDeviceKey()
	admin.call(204, "PUT", "/api/v1/devices/current/key", map[string]any{"publicKey": base64.StdEncoding.EncodeToString(own.PublicKey().Bytes())}, nil)

	var pc PairingCode
	admin.call(200, "POST", "/api/v1/pairing", nil, &pc)
	phoneKey := zakeys.NewDeviceKey()
	phone := h.client("android")
	phone.call(400, "POST", "/api/v1/pairing/claim", map[string]any{"code": pc.Code, "client": "android", "deviceName": "Pixel", "publicKey": "bm9wZQ=="}, nil)
	admin.call(200, "POST", "/api/v1/pairing", nil, &pc)
	var claim PairingClaim
	phone.call(200, "POST", "/api/v1/pairing/claim", map[string]any{"code": pc.Code, "client": "android", "deviceName": "Pixel",
		"publicKey": base64.StdEncoding.EncodeToString(phoneKey.PublicKey().Bytes())}, &claim)

	accountKey := zakeys.Random(32)
	box, err := zakeys.SealTo(phoneKey.PublicKey(), accountKey, zakeys.PurposePairing)
	if err != nil {
		t.Fatal(err)
	}
	admin.call(400, "POST", "/api/v1/pairing/claims/"+claim.ClaimID+"/approve", map[string]any{"sealedAccountKey": "AQID"}, nil)
	admin.call(204, "POST", "/api/v1/pairing/claims/"+claim.ClaimID+"/approve", map[string]any{"sealedAccountKey": base64.StdEncoding.EncodeToString(box)}, nil)

	var st PairingClaimStatus
	phone.call(200, "GET", "/api/v1/pairing/claims/"+claim.ClaimID+"?pollToken="+url.QueryEscape(claim.PollToken), nil, &st)
	if st.Status != "approved" || st.SealedAccountKey == "" {
		t.Fatalf("poll: %+v", st)
	}
	got, _ := base64.StdEncoding.DecodeString(st.SealedAccountKey)
	k, err := zakeys.OpenSealed(phoneKey, got, zakeys.PurposePairing)
	if err != nil || string(k) != string(accountKey) {
		t.Fatalf("account key did not arrive: %v", err)
	}
	var stored []byte
	if err := h.d.Store.R.QueryRow(`SELECT public_key FROM devices WHERE id = ?`, st.Auth.Device.ID).Scan(&stored); err != nil || string(stored) != string(phoneKey.PublicKey().Bytes()) {
		t.Fatalf("device key not stored: %v", err)
	}
}

// App sign-in through the browser: the page seals the account key to the
// app's device key; app-token hands it to the app and keeps the device key.
func TestAppLoginPassesAccountKey(t *testing.T) {
	h := newTestHub(t, nil)
	admin, _ := h.setupAdmin()
	verifier := strings.Repeat("v3rifier-", 6)
	sum := sha256.Sum256([]byte(verifier))
	appKey := zakeys.NewDeviceKey()
	pub := base64.StdEncoding.EncodeToString(appKey.PublicKey().Bytes())
	accountKey := zakeys.Random(32)
	box, _ := zakeys.SealTo(appKey.PublicKey(), accountKey, zakeys.PurposePairing)
	body := map[string]any{"redirectUri": "postern://auth", "state": "s", "codeChallenge": base64.RawURLEncoding.EncodeToString(sum[:]),
		"codeChallengeMethod": "S256", "client": "ios", "deviceName": "iPhone"}

	body["sealedAccountKey"] = base64.StdEncoding.EncodeToString(box)
	admin.call(400, "POST", "/api/v1/auth/app-code", body, nil) // a sealed key without the device key
	body["publicKey"] = pub
	u, _ := url.Parse(admin.appLoginRedirect(body))
	var res AuthResult
	app := h.client("ios")
	app.call(200, "POST", "/api/v1/auth/app-token", map[string]any{"code": u.Query().Get("code"), "codeVerifier": verifier}, &res)
	got, _ := base64.StdEncoding.DecodeString(res.SealedAccountKey)
	if k, err := zakeys.OpenSealed(appKey, got, zakeys.PurposePairing); err != nil || string(k) != string(accountKey) {
		t.Fatalf("account key: %v (%+v)", err, res)
	}
	var stored []byte
	if err := h.d.Store.R.QueryRow(`SELECT public_key FROM devices WHERE id = ?`, res.Device.ID).Scan(&stored); err != nil || string(stored) != string(appKey.PublicKey().Bytes()) {
		t.Fatalf("device key not stored: %v", err)
	}
}
