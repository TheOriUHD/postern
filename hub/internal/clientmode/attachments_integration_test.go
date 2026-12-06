package clientmode

import (
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/app"
	"postern/hub/internal/config"
	"postern/hub/internal/providers/devmail"
)

// TestIntegrationAttachmentOnlyMail delivers mail that is (mostly) attachments
// to devmail and opens each one on the engine the way the phone does (the
// thread, then its body) as soon as it arrives. What the phone ends up with
// (the thread detail, plus the message changes the feed brings afterwards)
// must list the attachments, the same ones the Hub lists for the web.
func TestIntegrationAttachmentOnlyMail(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dst := devmail.NewStore()
	devmail.Seed(dst, devmail.SeedOptions{PerAccount: 5})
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
	email := devmail.DefaultAccounts[0]
	hub.must("POST", "/api/v1/mailboxes", map[string]any{"kind": "password", "email": email, "displayName": "You",
		"username": email, "password": devmail.DefaultPassword,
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

	type att struct {
		Filename, ContentType string
		Inline                bool
	}
	type message struct {
		ID          string
		BodyState   string
		Attachments []att
	}
	listed := func(atts []att) string {
		var out []string
		for _, a := range atts {
			if !a.Inline {
				out = append(out, a.Filename)
			}
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}
	findThread := func(api hubAPI, subject string) string {
		var id string
		waitFor(t, "thread "+subject, 60*time.Second, func() bool {
			var p struct {
				Threads []struct{ ID, Subject string }
			}
			api.must("GET", "/api/v1/threads?view=inbox&limit=50", nil, &p)
			for _, th := range p.Threads {
				if th.Subject == subject {
					id = th.ID
					return true
				}
			}
			return false
		})
		return id
	}

	for _, c := range attachmentMails() {
		subject := "Attachments: " + c.name
		var cur struct{ Cursor int64 }
		eng.must("GET", "/api/v1/sync/bootstrap", nil, &cur)
		dst.Deliver("sender@example.test", []string{email}, []byte(strings.ReplaceAll(
			"From: Sender <sender@example.test>\nTo: "+email+"\nSubject: "+subject+"\nMIME-Version: 1.0\n"+c.mime, "\n", "\r\n")), time.Now())

		// The phone opens it right away: the thread, then the body.
		tid := findThread(eng, subject)
		var d struct{ Messages []message }
		eng.must("GET", "/api/v1/threads/"+tid, nil, &d)
		m := d.Messages[0]
		if code, b := eng.do("GET", "/api/v1/messages/"+m.ID+"/body", nil); code != 200 {
			t.Fatalf("%s: body %d %s", c.name, code, b)
		}
		// What it holds: the detail, then what the feed brought.
		phone := func() string {
			got := m
			for _, ch := range localChanges(t, e, cur.Cursor) {
				if ch.Entity == "message" && ch.ID == m.ID && ch.Op == "upsert" {
					_ = json.Unmarshal(ch.Data, &got)
				}
			}
			return listed(got.Attachments)
		}
		waitFor(t, c.name+" attachments on the phone", 10*time.Second, func() bool { return phone() == c.want })

		// The web lists the same attachments once the Hub has the body.
		htid := findThread(hub, subject)
		var hd struct{ Messages []message }
		hub.must("GET", "/api/v1/threads/"+htid, nil, &hd)
		hub.must("GET", "/api/v1/messages/"+hd.Messages[0].ID+"/body", nil, nil)
		hub.must("GET", "/api/v1/threads/"+htid, nil, &hd)
		if got := listed(hd.Messages[0].Attachments); got != c.want {
			t.Fatalf("%s: the Hub lists %q, want %q", c.name, got, c.want)
		}
	}
}

func attachmentMails() []struct{ name, mime, want string } {
	const pdf = "JVBERi0xLjQKJSVFT0YK"
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	return []struct{ name, mime, want string }{
		{"pdf only", "Content-Type: multipart/mixed; boundary=b\n\n--b\nContent-Type: application/pdf; name=a.pdf\nContent-Disposition: attachment; filename=a.pdf\nContent-Transfer-Encoding: base64\n\n" + pdf + "\n--b--\n", "a.pdf"},
		{"pdf as the whole message", "Content-Type: application/pdf; name=top.pdf\nContent-Disposition: attachment; filename=top.pdf\nContent-Transfer-Encoding: base64\n\n" + pdf + "\n", "top.pdf"},
		{"image only", "Content-Type: multipart/mixed; boundary=b\n\n--b\nContent-Type: image/png; name=IMG_1.png\nContent-Disposition: inline; filename=IMG_1.png\nContent-Transfer-Encoding: base64\n\n" + png + "\n--b--\n", "IMG_1.png"},
		{"unnamed inline image only", "Content-Type: multipart/mixed; boundary=b\n\n--b\nContent-Type: image/png\nContent-Disposition: inline\nContent-Transfer-Encoding: base64\n\n" + png + "\n--b--\n", "attachment-1.png"},
		{"text and pdf", "Content-Type: multipart/mixed; boundary=b\n\n--b\nContent-Type: text/plain; charset=utf-8\n\nSee attached.\n--b\nContent-Type: application/pdf; name=c.pdf\nContent-Disposition: attachment; filename=c.pdf\nContent-Transfer-Encoding: base64\n\n" + pdf + "\n--b--\n", "c.pdf"},
		{"forwarded message", "Content-Type: multipart/mixed; boundary=b\n\n--b\nContent-Type: message/rfc822\nContent-Disposition: attachment\n\nFrom: x@example.test\nSubject: Inner\n\nInner body\n--b--\n", "Inner.eml"},
		{"inline pdf without content-id", "Content-Type: multipart/mixed; boundary=b\n\n--b\nContent-Type: application/pdf; name=e.pdf\nContent-Disposition: inline; filename=e.pdf\nContent-Transfer-Encoding: base64\n\n" + pdf + "\n--b--\n", "e.pdf"},
	}
}
