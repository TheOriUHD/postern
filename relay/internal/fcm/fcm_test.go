package fcm_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/relay/internal/fcm"
	"postern/relay/internal/push"
)

const fcmToken = "fGcMtOkEn:APA91bH-example_token-0123456789abcdefghijklmnopqrstuvwxyz"

type fakeGoogle struct {
	t   *testing.T
	ts  *httptest.Server
	pub *rsa.PublicKey

	mu          sync.Mutex
	tokenCalls  int
	sends       []map[string]any
	sendAuth    []string
	sendReplies []sendReply
}

type sendReply struct {
	status    int
	apiStatus string
	errorCode string
}

func newFakeGoogle(t *testing.T, pub *rsa.PublicKey, replies ...sendReply) *fakeGoogle {
	f := &fakeGoogle{t: t, pub: pub, sendReplies: replies}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", f.token)
	mux.HandleFunc("POST /v1/projects/proj-1/messages:send", f.send)
	f.ts = httptest.NewServer(mux)
	t.Cleanup(f.ts.Close)
	return f
}

func (f *fakeGoogle) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	if r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
		f.t.Errorf("grant_type %q", r.Form.Get("grant_type"))
	}
	parts := strings.Split(r.Form.Get("assertion"), ".")
	if len(parts) != 3 {
		f.t.Fatalf("assertion is not a JWT")
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(f.pub, crypto.SHA256, sum[:], sig); err != nil {
		f.t.Errorf("assertion signature: %v", err)
	}
	var hdr, claims map[string]any
	h, _ := base64.RawURLEncoding.DecodeString(parts[0])
	c, _ := base64.RawURLEncoding.DecodeString(parts[1])
	_ = json.Unmarshal(h, &hdr)
	_ = json.Unmarshal(c, &claims)
	if hdr["alg"] != "RS256" || hdr["kid"] != "key-1" {
		f.t.Errorf("assertion header %v", hdr)
	}
	if claims["iss"] != "relay@proj-1.iam.gserviceaccount.com" || claims["scope"] != fcm.Scope || claims["aud"] != f.ts.URL+"/token" {
		f.t.Errorf("assertion claims %v", claims)
	}
	f.mu.Lock()
	f.tokenCalls++
	n := f.tokenCalls
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"access_token":"access-%d","expires_in":3599,"token_type":"Bearer"}`, n)
}

func (f *fakeGoogle) send(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	f.mu.Lock()
	f.sends = append(f.sends, body)
	f.sendAuth = append(f.sendAuth, r.Header.Get("Authorization"))
	rep := sendReply{status: 200}
	if len(f.sendReplies) > 0 {
		rep, f.sendReplies = f.sendReplies[0], f.sendReplies[1:]
	}
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if rep.status == 200 {
		fmt.Fprint(w, `{"name":"projects/proj-1/messages/0:1"}`)
		return
	}
	w.WriteHeader(rep.status)
	details := "[]"
	if rep.errorCode != "" {
		details = fmt.Sprintf(`[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":%q}]`, rep.errorCode)
	}
	fmt.Fprintf(w, `{"error":{"code":%d,"message":"x","status":%q,"details":%s}}`, rep.status, rep.apiStatus, details)
}

func newClient(t *testing.T, replies ...sendReply) (*fcm.Client, *fakeGoogle) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	f := newFakeGoogle(t, &key.PublicKey, replies...)
	c, err := fcm.New(fcm.Config{
		Credentials: fcm.Credentials{
			Type: "service_account", ProjectID: "proj-1", PrivateKeyID: "key-1",
			PrivateKey:  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
			ClientEmail: "relay@proj-1.iam.gserviceaccount.com",
			TokenURI:    f.ts.URL + "/token",
		},
		BaseURL: f.ts.URL, RetryDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c, f
}

func intp(v int) *int { return &v }

func TestSendMailDataAndNotification(t *testing.T) {
	c, f := newClient(t)
	out := c.Send(context.Background(), "hub_abc", push.Message{
		Platform: "android", Token: fcmToken, CollapseKey: "thr_9",
		Payload: push.Payload{Type: "mail", Title: "Grace", Body: "COBOL", ThreadID: "thr_9", Badge: intp(2)},
	})
	if !out.OK {
		t.Fatalf("send: %+v", out)
	}
	if len(f.sends) != 1 || f.sendAuth[0] != "Bearer access-1" {
		t.Fatalf("sends %d auth %v", len(f.sends), f.sendAuth)
	}
	msg := f.sends[0]["message"].(map[string]any)
	if msg["token"] != fcmToken {
		t.Errorf("token %v", msg["token"])
	}
	data := msg["data"].(map[string]any)
	want := map[string]any{"type": "mail", "hubId": "hub_abc", "threadId": "thr_9", "badge": "2", "title": "Grace", "body": "COBOL"}
	for k, v := range want {
		if data[k] != v {
			t.Errorf("data[%s] = %v, want %v", k, data[k], v)
		}
	}
	n := msg["notification"].(map[string]any)
	if n["title"] != "Grace" || n["body"] != "COBOL" {
		t.Errorf("notification %v", n)
	}
	a := msg["android"].(map[string]any)
	if a["priority"] != "HIGH" || a["collapse_key"] != "thr_9" {
		t.Errorf("android %v", a)
	}
	an := a["notification"].(map[string]any)
	if an["tag"] != "thr_9" || an["notification_count"] != float64(2) {
		t.Errorf("android.notification %v", an)
	}
}

func TestWakeIsDataOnly(t *testing.T) {
	c, f := newClient(t)
	out := c.Send(context.Background(), "hub", push.Message{Platform: "android", Token: fcmToken, Priority: "normal", Payload: push.Payload{Type: "wake"}})
	if !out.OK {
		t.Fatalf("send: %+v", out)
	}
	msg := f.sends[0]["message"].(map[string]any)
	if _, ok := msg["notification"]; ok {
		t.Error("wake must not carry a notification")
	}
	if msg["android"].(map[string]any)["priority"] != "NORMAL" {
		t.Error("priority should be NORMAL")
	}
}

func TestMailWithoutPreviewHasGenericTitle(t *testing.T) {
	b, err := fcm.BuildMessage("hub", push.Message{Token: fcmToken, Payload: push.Payload{Type: "mail"}})
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]map[string]any
	_ = json.Unmarshal(b, &v)
	n := v["message"]["notification"].(map[string]any)
	if n["title"] != push.DefaultAlertTitle {
		t.Errorf("title %v", n["title"])
	}
	if _, ok := v["message"]["data"].(map[string]any)["title"]; ok {
		t.Error("no preview title expected in data")
	}
}

func TestAccessTokenCached(t *testing.T) {
	c, f := newClient(t)
	m := push.Message{Platform: "android", Token: fcmToken, Payload: push.Payload{Type: "mail"}}
	for i := 0; i < 3; i++ {
		if out := c.Send(context.Background(), "hub", m); !out.OK {
			t.Fatal(out)
		}
	}
	if f.tokenCalls != 1 {
		t.Errorf("token endpoint called %d times, want 1", f.tokenCalls)
	}
}

func TestErrorMapping(t *testing.T) {
	cases := []struct {
		name         string
		replies      []sendReply
		ok           bool
		unregistered bool
		err          string
		sends        int
		tokenCalls   int
	}{
		{"unregistered", []sendReply{{404, "NOT_FOUND", "UNREGISTERED"}}, false, true, "UNREGISTERED", 1, 1},
		{"invalid argument is not unregistered", []sendReply{{400, "INVALID_ARGUMENT", "INVALID_ARGUMENT"}}, false, false, "INVALID_ARGUMENT", 1, 1},
		{"quota", []sendReply{{429, "RESOURCE_EXHAUSTED", "QUOTA_EXCEEDED"}}, false, false, push.ErrRateLimited, 1, 1},
		{"401 refreshes the access token", []sendReply{{401, "UNAUTHENTICATED", ""}}, true, false, "", 2, 2},
		{"503 retried", []sendReply{{503, "UNAVAILABLE", "UNAVAILABLE"}}, true, false, "", 2, 1},
		{"sender id mismatch", []sendReply{{403, "PERMISSION_DENIED", "SENDER_ID_MISMATCH"}}, false, false, "SENDER_ID_MISMATCH", 1, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, f := newClient(t, tc.replies...)
			out := c.Send(context.Background(), "hub", push.Message{Platform: "android", Token: fcmToken, Payload: push.Payload{Type: "mail"}})
			if out.OK != tc.ok || out.Unregistered != tc.unregistered || (!tc.ok && out.Err != tc.err) {
				t.Errorf("outcome %+v, want ok=%v unregistered=%v err=%q", out, tc.ok, tc.unregistered, tc.err)
			}
			if len(f.sends) != tc.sends || f.tokenCalls != tc.tokenCalls {
				t.Errorf("sends=%d tokenCalls=%d, want %d/%d", len(f.sends), f.tokenCalls, tc.sends, tc.tokenCalls)
			}
		})
	}
}

func TestTokenEndpointFailure(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":"invalid_grant"}`)
	}))
	defer ts.Close()
	c, err := fcm.New(fcm.Config{Credentials: fcm.Credentials{
		ProjectID: "p", PrivateKey: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		ClientEmail: "x@p.iam.gserviceaccount.com", TokenURI: ts.URL,
	}, BaseURL: ts.URL, RetryDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.AccessToken(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "invalid_grant") {
		t.Errorf("err = %v", err)
	}
	out := c.Send(context.Background(), "hub", push.Message{Platform: "android", Token: fcmToken, Payload: push.Payload{Type: "mail"}})
	if out.OK || out.Err != push.ErrAuth {
		t.Errorf("outcome %+v", out)
	}
}

func TestNewValidates(t *testing.T) {
	if _, err := fcm.New(fcm.Config{Credentials: fcm.Credentials{Type: "authorized_user"}}); err == nil {
		t.Error("expected error for non service account credentials")
	}
	key, _ := rsa.GenerateKey(rand.Reader, 1024)
	pk := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	if _, err := fcm.New(fcm.Config{Credentials: fcm.Credentials{PrivateKey: pk, ClientEmail: "a@b"}}); err == nil {
		t.Error("expected error without a project id")
	}
	c, err := fcm.New(fcm.Config{Credentials: fcm.Credentials{PrivateKey: pk, ClientEmail: "a@b"}, ProjectID: "my proj"})
	if err != nil {
		t.Fatalf("PKCS#1 key should be accepted: %v", err)
	}
	if c.ProjectID() != "my proj" {
		t.Error("project id override")
	}
}

func TestSealedMailIsDataOnly(t *testing.T) {
	b, err := fcm.BuildMessage("hub", push.Message{Token: fcmToken, Priority: "high",
		Payload: push.Payload{Type: "mail", Title: "New mail", Sealed: "AQID", ThreadID: "t1"}})
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]map[string]any
	_ = json.Unmarshal(b, &v)
	if _, ok := v["message"]["notification"]; ok {
		t.Error("a sealed mail push must not carry a notification")
	}
	if an := v["message"]["android"].(map[string]any); an["notification"] != nil || an["priority"] != "HIGH" {
		t.Errorf("android block: %v", an)
	}
	if v["message"]["data"].(map[string]any)["sealed"] != "AQID" {
		t.Error("sealed missing from data")
	}
}
