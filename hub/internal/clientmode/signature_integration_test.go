package clientmode

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"

	"postern/hub/internal/app"
	"postern/hub/internal/config"
	"postern/hub/internal/ids"
	"postern/hub/internal/providers/devmail"
)

// TestIntegrationSignaturePictureDirectSend: a handwritten signature is
// uploaded through the engine (to the Hub), the identity's signature refers
// to it, and a message the device sends itself (direct mode) carries the
// picture as a related cid: part, not a link to the Hub.
func TestIntegrationSignaturePictureDirectSend(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dst := devmail.NewStore()
	devmail.Seed(dst, devmail.SeedOptions{PerAccount: 1})
	iln, isrv, err := devmail.ServeIMAP(dst, "127.0.0.1:0", devmail.IMAPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer isrv.Close()
	sln, ssrv, err := devmail.ServeSMTP(dst, "127.0.0.1:0", devmail.SMTPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer ssrv.Close()
	port := func(l net.Listener) int {
		_, p, _ := net.SplitHostPort(l.Addr().String())
		n, _ := strconv.Atoi(p)
		return n
	}
	cfg, _, err := config.Load([]string{"--data-dir", t.TempDir(), "--dev", "--log-level", "error"})
	if err != nil {
		t.Fatal(err)
	}
	h, err := app.Build(ctx, cfg, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, fn := range []func(context.Context) error{h.Platform.Run, h.Mail.Run} {
		wg.Add(1)
		go func(fn func(context.Context) error) { defer wg.Done(); _ = fn(ctx) }(fn)
	}
	hubSrv := httptest.NewServer(h.Server.Handler())
	defer func() { hubSrv.CloseClientConnections(); hubSrv.Close(); cancel(); wg.Wait(); h.Close() }()
	hub := hubAPI{t: t, base: hubSrv.URL}
	var auth struct{ Token string }
	hub.must("POST", "/api/v1/setup", map[string]any{"hubName": "H", "name": "Pat", "email": "pat@example.test",
		"password": "correct-horse-battery-staple", "client": "ios", "deviceName": "Setup"}, &auth)
	hub.token = auth.Token
	me, other := devmail.DefaultAccounts[0], devmail.DefaultAccounts[1]
	hub.must("POST", "/api/v1/mailboxes", map[string]any{"kind": "password", "email": me, "displayName": "You",
		"username": me, "password": devmail.DefaultPassword,
		"imap": map[string]any{"host": "127.0.0.1", "port": port(iln), "security": "none"},
		"smtp": map[string]any{"host": "127.0.0.1", "port": port(sln), "security": "none"}}, nil)
	var login struct{ Token string }
	hub.must("POST", "/api/v1/auth/login", map[string]any{"email": "pat@example.test", "password": "correct-horse-battery-staple",
		"client": "ios", "deviceName": "Phone"}, &login)
	e, err := Start(ctx, Options{HubURL: hubSrv.URL, HubToken: login.Token, DataDir: t.TempDir(), Log: testLogger()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.cancel(); <-e.Done() }()
	select {
	case <-e.Synced():
	case <-time.After(20 * time.Second):
		t.Fatal("engine did not sync from the Hub")
	}
	eng := hubAPI{t: t, base: e.URL(), token: e.Token()}

	// Upload a drawing through the engine (proxied to the Hub).
	img := image.NewNRGBA(image.Rect(0, 0, 600, 200))
	for x := 100; x < 500; x++ {
		for y := 98; y < 104; y++ {
			img.Set(x, y, color.NRGBA{10, 10, 40, 255})
		}
	}
	var pngBuf, body bytes.Buffer
	png.Encode(&pngBuf, img)
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "signature.png")
	fw.Write(pngBuf.Bytes())
	mw.WriteField("signature", "handwriting")
	mw.Close()
	req, _ := http.NewRequest("POST", e.URL()+"/api/v1/uploads", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+e.Token())
	req.Header.Set("X-MC-Client", "ios")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("upload: %d %s", res.StatusCode, raw)
	}
	var up struct {
		ID, ContentID string
		Width, Height int
	}
	json.Unmarshal(raw, &up)
	if up.Width == 0 || up.ContentID == "" {
		t.Fatalf("upload: %s", raw)
	}

	var idents struct {
		Identities []struct{ ID, Email, SignatureHTML string }
	}
	eng.must("GET", "/api/v1/identities", nil, &idents)
	idn := idents.Identities[0].ID
	sig := `<p>Pat</p><img src="/api/v1/uploads/` + up.ID + `" width="` + strconv.Itoa(up.Width) + `" height="` + strconv.Itoa(up.Height) + `" alt="Handwritten signature">`
	eng.must("PATCH", "/api/v1/identities/"+idn, map[string]any{"signatureHtml": sig}, nil)
	waitFor(t, "signature mirrored", 20*time.Second, func() bool {
		eng.must("GET", "/api/v1/identities", nil, &idents)
		return strings.Contains(idents.Identities[0].SignatureHTML, up.ID)
	})

	subject := "Signed " + ids.Token(4)
	did := ids.New(ids.Draft)
	eng.must("POST", "/api/v1/drafts", map[string]any{"id": did, "identityId": idn, "to": []any{map[string]any{"email": other}},
		"cc": []any{}, "bcc": []any{}, "subject": subject, "html": "<p>Hello</p>", "attachmentIds": []any{}}, nil)
	var ob struct{ Owner string }
	eng.must("POST", "/api/v1/drafts/"+did+"/send", map[string]any{"undoSeconds": 0}, &ob)
	if ob.Owner != "device" {
		t.Fatalf("not sent by the device: %+v", ob)
	}
	var msg string
	waitFor(t, "delivered", 30*time.Second, func() bool {
		mb, err := dst.User(other).Mailbox("INBOX")
		if err != nil {
			return false
		}
		for _, m := range mb.Messages() {
			if m.Subject == subject {
				b, _ := mb.Raw(imap.UID(m.UID))
				msg = string(b)
				return true
			}
		}
		return false
	})
	if strings.Contains(msg, "/api/v1/uploads") {
		t.Errorf("Hub URL in the sent message:\n%s", msg)
	}
	if !strings.Contains(msg, "multipart/related") || !strings.Contains(msg, "cid:"+up.ContentID) || !strings.Contains(msg, "Content-Id: <"+up.ContentID+">") {
		t.Errorf("signature picture not sent as a related part:\n%.3000s", msg)
	}
}
