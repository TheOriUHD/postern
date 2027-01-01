package platform

import (
	"context"
	"testing"
	"time"
)

// A device connects while a pairing request is made or answered: the list read
// for it must not go out after the news, or it takes the news back.
func TestPairingNewsFollowsTheListReadBefore(t *testing.T) {
	h := newTestHub(t, nil)
	admin, setup := h.setupAdmin()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ws := dialWS(t, h, admin.cookieHeader())
	defer ws.CloseNow()
	readWSType(t, ctx, ws, "pairing.open") // on connect

	// during runs change while a connecting device's list has been read but not sent.
	during := func(change func()) {
		t.Helper()
		read, send, sent, changed := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
		go func() {
			defer close(sent)
			h.p.sendOpenPairings(ctx, setup.User.ID, func(m wsPairingOpen) {
				close(read)
				<-send
				h.p.ws.sendUser(setup.User.ID, m, nil)
			})
		}()
		<-read
		go func() {
			defer close(changed)
			change()
		}()
		select {
		case <-changed:
			t.Error("the change was announced before the list read earlier")
		case <-time.After(300 * time.Millisecond):
		}
		close(send)
		<-sent
		<-changed
	}

	var pc PairingCode
	admin.call(200, "POST", "/api/v1/pairing", nil, &pc)
	var claim PairingClaim
	phone := h.client("android")
	during(func() {
		phone.call(200, "POST", "/api/v1/pairing/claim", map[string]any{"code": pc.Code, "client": "android", "deviceName": "Pixel"}, &claim)
	})
	if m := readWS(t, ctx, ws); m["type"] != "pairing.open" {
		t.Fatalf("first: %v", m)
	}
	if m := readWS(t, ctx, ws); m["type"] != "pairing.request" || m["claimId"] != claim.ClaimID {
		t.Fatalf("then the request: %v", m)
	}

	during(func() { admin.call(204, "POST", "/api/v1/pairing/claims/"+claim.ClaimID+"/approve", nil, nil) })
	if m := readWSType(t, ctx, ws, "pairing.open"); len(m["claimIds"].([]any)) != 1 {
		t.Fatalf("the list read before the answer: %v", m)
	}
	if m := readWSType(t, ctx, ws, "pairing.open"); len(m["claimIds"].([]any)) != 0 {
		t.Fatalf("after the answer: %v", m)
	}
}
