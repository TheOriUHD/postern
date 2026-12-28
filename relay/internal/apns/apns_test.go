package apns_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/relay/internal/apns"
	"postern/relay/internal/push"
)

const token = "a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90"

type captured struct {
	proto   int
	path    string
	header  http.Header
	body    map[string]any
	jwt     string
	jwtHead map[string]any
	claims  map[string]any
}

// fakeAPNs is an HTTP/2 TLS server that records requests and answers from a
// queue of (status, reason) pairs (200 when the queue is empty).
type fakeAPNs struct {
	t       *testing.T
	ts      *httptest.Server
	pub     *ecdsa.PublicKey
	mu      sync.Mutex
	reqs    []captured
	replies []reply
}

type reply struct {
	status int
	reason string
}

func newFake(t *testing.T, pub *ecdsa.PublicKey, replies ...reply) *fakeAPNs {
	f := &fakeAPNs{t: t, pub: pub, replies: replies}
	f.ts = httptest.NewUnstartedServer(http.HandlerFunc(f.handle))
	f.ts.EnableHTTP2 = true
	f.ts.StartTLS()
	t.Cleanup(f.ts.Close)
	return f
}

func (f *fakeAPNs) handle(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	c := captured{proto: r.ProtoMajor, path: r.URL.Path, header: r.Header.Clone()}
	_ = json.Unmarshal(raw, &c.body)
	c.jwt = strings.TrimPrefix(r.Header.Get("authorization"), "bearer ")
	if parts := strings.Split(c.jwt, "."); len(parts) == 3 {
		h, _ := base64.RawURLEncoding.DecodeString(parts[0])
		cl, _ := base64.RawURLEncoding.DecodeString(parts[1])
		_ = json.Unmarshal(h, &c.jwtHead)
		_ = json.Unmarshal(cl, &c.claims)
	}
	if !apns.VerifyES256(f.pub, c.jwt) {
		f.t.Errorf("provider token signature does not verify")
	}
	f.mu.Lock()
	f.reqs = append(f.reqs, c)
	rep := reply{status: 200}
	if len(f.replies) > 0 {
		rep, f.replies = f.replies[0], f.replies[1:]
	}
	f.mu.Unlock()
	w.Header().Set("apns-id", "00000000-0000-0000-0000-000000000001")
	if rep.status != 200 {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(rep.status)
		_ = json.NewEncoder(w).Encode(map[string]string{"reason": rep.reason})
	}
}

func (f *fakeAPNs) requests() []captured {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]captured(nil), f.reqs...)
}

func newKey(t *testing.T) (*ecdsa.PrivateKey, []byte) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return k, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func newClient(t *testing.T, f *fakeAPNs, keyPEM []byte) *apns.Client {
	t.Helper()
	c, err := apns.New(apns.Config{
		KeyPEM: keyPEM, KeyID: "KEYID12345", TeamID: "TEAMID1234", Topic: "app.postern",
		BaseURL: f.ts.URL, HTTPClient: f.ts.Client(), RetryDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func intp(v int) *int { return &v }

func TestSendMailAlertOverHTTP2(t *testing.T) {
	key, keyPEM := newKey(t)
	f := newFake(t, &key.PublicKey)
	c := newClient(t, f, keyPEM)

	out := c.Send(context.Background(), "hub_abc", push.Message{
		Platform: "ios", Token: token, CollapseKey: "thr_1", Priority: "high",
		Payload: push.Payload{Type: "mail", Title: "Ada Lovelace", Body: "Re: engines", ThreadID: "thr_1", Badge: intp(3)},
	})
	if !out.OK {
		t.Fatalf("send failed: %+v", out)
	}
	reqs := f.requests()
	if len(reqs) != 1 {
		t.Fatalf("got %d requests, want 1", len(reqs))
	}
	r := reqs[0]
	if r.proto != 2 {
		t.Errorf("protocol HTTP/%d, want HTTP/2", r.proto)
	}
	if r.path != "/3/device/"+token {
		t.Errorf("path %q", r.path)
	}
	for k, want := range map[string]string{
		"apns-topic":       "app.postern",
		"apns-push-type":   "alert",
		"apns-priority":    "10",
		"apns-collapse-id": "thr_1",
	} {
		if got := r.header.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if r.header.Get("apns-expiration") == "" {
		t.Error("apns-expiration missing")
	}
	if r.jwtHead["alg"] != "ES256" || r.jwtHead["kid"] != "KEYID12345" {
		t.Errorf("jwt header %v", r.jwtHead)
	}
	if r.claims["iss"] != "TEAMID1234" || r.claims["iat"] == nil {
		t.Errorf("jwt claims %v", r.claims)
	}
	aps, _ := r.body["aps"].(map[string]any)
	alert, _ := aps["alert"].(map[string]any)
	if alert["title"] != "Ada Lovelace" || alert["body"] != "Re: engines" {
		t.Errorf("alert %v", alert)
	}
	if aps["mutable-content"] != float64(1) || aps["badge"] != float64(3) || aps["thread-id"] != "thr_1" {
		t.Errorf("aps %v", aps)
	}
	if r.body["type"] != "mail" || r.body["hubId"] != "hub_abc" || r.body["threadId"] != "thr_1" {
		t.Errorf("custom keys %v", r.body)
	}
}

func TestMailWithoutPreviewUsesGenericTitle(t *testing.T) {
	body, pushType, prio, err := apns.BuildPayload("hub_x", push.Message{Payload: push.Payload{Type: "mail"}, Priority: "normal"})
	if err != nil {
		t.Fatal(err)
	}
	if pushType != "alert" || prio != "5" {
		t.Errorf("type %s prio %s", pushType, prio)
	}
	var n map[string]any
	_ = json.Unmarshal(body, &n)
	alert := n["aps"].(map[string]any)["alert"].(map[string]any)
	if alert["title"] != push.DefaultAlertTitle {
		t.Errorf("title %v", alert["title"])
	}
	if _, ok := alert["body"]; ok {
		t.Error("body should be omitted without a preview")
	}
}

func TestSealedMailHasCompleteGenericAlert(t *testing.T) {
	// The notification service extension decrypts this on the device. APNs
	// needs both alert keys to invoke that extension before presentation.
	body, pushType, prio, err := apns.BuildPayload("hub_x", push.Message{Payload: push.Payload{
		Type: "mail", Title: "New mail", Sealed: "AQID", ThreadID: "thr_1",
	}, Priority: "high"})
	if err != nil {
		t.Fatal(err)
	}
	if pushType != "alert" || prio != "10" {
		t.Fatalf("type %s prio %s", pushType, prio)
	}
	var n map[string]any
	if err := json.Unmarshal(body, &n); err != nil {
		t.Fatal(err)
	}
	aps := n["aps"].(map[string]any)
	alert := aps["alert"].(map[string]any)
	if alert["title"] != "New mail" || alert["body"] != "Open Postern to view your mail." || aps["mutable-content"] != float64(1) {
		t.Errorf("incomplete sealed alert: %v", aps)
	}
	if n["sealed"] != "AQID" || n["threadId"] != "thr_1" || n["senderEmail"] != nil || n["messageIdHeader"] != nil || alert["subtitle"] != nil {
		t.Errorf("sealed payload changed or exposed preview metadata: %v", n)
	}
}

func TestWakeIsBackgroundPush(t *testing.T) {
	key, keyPEM := newKey(t)
	f := newFake(t, &key.PublicKey)
	c := newClient(t, f, keyPEM)
	out := c.Send(context.Background(), "hub_abc", push.Message{
		Platform: "ios", Token: token, Payload: push.Payload{Type: "wake", Badge: intp(0)},
	})
	if !out.OK {
		t.Fatalf("send failed: %+v", out)
	}
	r := f.requests()[0]
	if r.header.Get("apns-push-type") != "background" || r.header.Get("apns-priority") != "5" {
		t.Errorf("headers %v", r.header)
	}
	aps := r.body["aps"].(map[string]any)
	if aps["content-available"] != float64(1) || aps["alert"] != nil || aps["badge"] != float64(0) {
		t.Errorf("aps %v", aps)
	}
}

func TestErrorMapping(t *testing.T) {
	cases := []struct {
		name         string
		replies      []reply
		ok           bool
		unregistered bool
		err          string
		requests     int
	}{
		{"unregistered 410", []reply{{410, "Unregistered"}}, false, true, "Unregistered", 1},
		{"bad device token", []reply{{400, "BadDeviceToken"}}, false, true, "BadDeviceToken", 1},
		{"topic mismatch is not unregistered", []reply{{400, "DeviceTokenNotForTopic"}}, false, false, "DeviceTokenNotForTopic", 1},
		{"rate limited", []reply{{429, "TooManyRequests"}}, false, false, push.ErrRateLimited, 1},
		{"expired provider token retried", []reply{{403, "ExpiredProviderToken"}}, true, false, "", 2},
		{"5xx retried once", []reply{{503, "ServiceUnavailable"}}, true, false, "", 2},
		{"5xx twice gives up", []reply{{500, "InternalServerError"}, {500, "InternalServerError"}}, false, false, push.ErrUnavailable, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			key, keyPEM := newKey(t)
			f := newFake(t, &key.PublicKey, tc.replies...)
			c := newClient(t, f, keyPEM)
			out := c.Send(context.Background(), "hub_abc", push.Message{Platform: "ios", Token: token, Payload: push.Payload{Type: "mail"}})
			if out.OK != tc.ok || out.Unregistered != tc.unregistered || (!tc.ok && out.Err != tc.err) {
				t.Errorf("outcome %+v, want ok=%v unregistered=%v err=%q", out, tc.ok, tc.unregistered, tc.err)
			}
			if n := len(f.requests()); n != tc.requests {
				t.Errorf("%d requests, want %d", n, tc.requests)
			}
		})
	}
}

func TestProviderTokenCachedAndRefreshedAfterExpiry(t *testing.T) {
	key, keyPEM := newKey(t)
	f := newFake(t, &key.PublicKey, reply{200, ""}, reply{200, ""}, reply{403, "ExpiredProviderToken"})
	c := newClient(t, f, keyPEM)
	m := push.Message{Platform: "ios", Token: token, Payload: push.Payload{Type: "mail"}}
	for i := 0; i < 3; i++ {
		if out := c.Send(context.Background(), "hub", m); !out.OK {
			t.Fatalf("send %d: %+v", i, out)
		}
	}
	reqs := f.requests()
	if len(reqs) != 4 {
		t.Fatalf("%d requests, want 4", len(reqs))
	}
	if reqs[0].jwt != reqs[1].jwt || reqs[1].jwt != reqs[2].jwt {
		t.Error("provider token should be reused while fresh")
	}
	if reqs[3].jwt == reqs[2].jwt {
		t.Error("provider token should be replaced after ExpiredProviderToken")
	}
}

func TestPayloadTooLarge(t *testing.T) {
	_, _, _, err := apns.BuildPayload("hub", push.Message{Payload: push.Payload{Type: "mail", Body: strings.Repeat("€", 1500)}})
	if err == nil {
		t.Fatal("expected payload_too_large")
	}
}

func TestSandboxHost(t *testing.T) {
	_, keyPEM := newKey(t)
	c, err := apns.New(apns.Config{KeyPEM: keyPEM, KeyID: "K", TeamID: "T", Topic: "x", Sandbox: true})
	if err != nil {
		t.Fatal(err)
	}
	if c.Host() != apns.SandboxURL {
		t.Errorf("host %s", c.Host())
	}
	c, _ = apns.New(apns.Config{KeyPEM: keyPEM, KeyID: "K", TeamID: "T", Topic: "x"})
	if c.Host() != apns.ProductionURL {
		t.Errorf("host %s", c.Host())
	}
}

func TestRejectsBadKeys(t *testing.T) {
	if _, err := apns.ParseKey([]byte("not pem")); err == nil {
		t.Error("expected error for non-PEM key")
	}
	k, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(k)
	if _, err := apns.ParseKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})); err == nil {
		t.Error("expected error for a P-384 key")
	}
}
