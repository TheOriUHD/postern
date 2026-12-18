package zakeys

import (
	"encoding/base64"
	"testing"
)

// The same vectors are in packages/core/test/zeroaccess.test.ts: the Go and
// TypeScript sides must agree byte for byte.
func TestVectors(t *testing.T) {
	salt := make([]byte, 16)
	for i := range salt {
		salt[i] = byte(i)
	}
	rk := make([]byte, 32)
	for i := range rk {
		rk[i] = byte(i * 7)
	}
	key := make([]byte, 32)
	for i := range key {
		key[i] = 0x11
	}
	e := base64.StdEncoding.EncodeToString
	k := Derive("correct horse battery", Params{Salt: salt, T: 2, M: 32768, P: 1})
	for name, c := range map[string][2]string{
		"auth key":       {k.AuthKey, "zRtkup4eV3V4++WfalELwdaKoC4tJ2qsoxWa+tu3PTI="},
		"password key":   {e(k.PwKey), "4GwUaq9eLxgx8EWWW3Ff1dlRsNejIXbwzpCulBkE3+4="},
		"recovery proof": {RecoveryAuth(rk), "WCK0j04OrPXfjfFMX8TE1dL6rbeY7UxkMtnfiAhzi6Y="},
		"check value":    {e(KCV(key)), "5IM9P5hy9Q0PeMXrJqgfb4O1q0PTbIBQbnYmGoojH7w="},
		"recovery key":   {FormatRecoveryKey(rk), "AADQ-4FI4-EMVD-COB7-IZGV-IW3C-NFYH-O7UF-RSJZ-VINI-V63L-3RGL-2LMQ"},
	} {
		if c[0] != c[1] {
			t.Errorf("%s: %s, want %s", name, c[0], c[1])
		}
	}
	sealed, _ := base64.StdEncoding.DecodeString("AQeB28XLJ24pJd/k6gzcF9p2dUBUu71+wGA4bxw132yHFg==")
	if pt, err := Open(key, sealed, "dek:usr_1"); err != nil || string(pt) != "hello" {
		t.Fatalf("open: %q %v", pt, err)
	}
	if _, err := Open(key, sealed, "dek:usr_2"); err == nil {
		t.Fatal("opened with the wrong additional data")
	}
	if back, err := ParseRecoveryKey("aadq 4fi4 emvd cob7 izgv iw3c nfyh o7uf rsjz vini v63l 3rgl 2lmq"); err != nil || e(back) != e(rk) {
		t.Fatalf("parse: %v", err)
	}
}

func TestSealTo(t *testing.T) {
	dev := NewDeviceKey()
	pub, err := ParsePublicKey(dev.PublicKey().Bytes())
	if err != nil {
		t.Fatal(err)
	}
	box, err := SealTo(pub, []byte(`{"title":"Ada"}`), PurposePush)
	if err != nil {
		t.Fatal(err)
	}
	if pt, err := OpenSealed(dev, box, PurposePush); err != nil || string(pt) != `{"title":"Ada"}` {
		t.Fatalf("open: %q %v", pt, err)
	}
	if _, err := OpenSealed(dev, box, PurposePairing); err == nil {
		t.Fatal("opened a push box as a pairing box")
	}
	if _, err := OpenSealed(NewDeviceKey(), box, PurposePush); err == nil {
		t.Fatal("opened with another device's key")
	}
	if _, err := ParsePublicKey([]byte("short")); err == nil {
		t.Fatal("accepted a bad key")
	}
}
