package compose

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/api"
	"postern/hub/internal/mail/compose/composetest"
	"postern/hub/internal/mail/mailapi"
)

const (
	user1 = "usr_alice"
	user2 = "usr_bob"
)

var t0 = time.Date(2026, 11, 8, 9, 0, 0, 0, time.UTC)

type harness struct {
	t     *testing.T
	env   *composetest.Env
	core  *composetest.Core
	clock *composetest.Clock
	svc   *Service
	srv   *httptest.Server
	// header is sent with every request (Accept-Language, X-MC-Time-Zone…).
	header http.Header
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	env := composetest.NewEnv(t, user1, user2)
	fc := composetest.NewCore()
	svc, err := New(env.Deps, fc)
	if err != nil {
		t.Fatal(err)
	}
	clock := composetest.NewClock(t0)
	svc.SetClock(clock)
	idn := 0
	svc.newID = func(prefix string) string {
		idn++
		return fmt.Sprintf("%s_test%04d", prefix, idn)
	}
	n := 0
	svc.newMessageID = func(domain string) string {
		n++
		return fmt.Sprintf("01jtestmsgid%04d@%s", n, domain)
	}
	svc.boundary = func(i int) string { return fmt.Sprintf("BOUNDARY-%d", i) }
	svc.userAgent = "Postern/test"
	srv := api.New(env.Deps.Config, env.Deps.Log, composetest.Auth{})
	svc.Routes(srv)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	// Alice: two mailboxes, aliases and a catch-all domain identity.
	fc.AddMailbox("mbx_work", "alice@acme.test")
	fc.AddMailbox("mbx_home", "alice@gmail.com")
	fc.AddIdentity(user1, mailapi.Identity{ID: "idn_work", MailboxID: "mbx_work", Email: "alice@acme.test", Name: "Alice Smith",
		SignatureHTML: "<b>Alice Smith</b><br>ACME", IsDefault: true, SortOrder: 2})
	fc.AddIdentity(user1, mailapi.Identity{ID: "idn_sales", MailboxID: "mbx_work", Email: "sales@acme.test", Name: "ACME Sales", SortOrder: 3})
	fc.AddIdentity(user1, mailapi.Identity{ID: "idn_home", MailboxID: "mbx_home", Email: "alice@gmail.com", Name: "Alice", IsDefault: true, SortOrder: 1})
	fc.AddIdentity(user2, mailapi.Identity{ID: "idn_bob", MailboxID: "mbx_bob", Email: "bob@example.org", Name: "Bob", IsDefault: true})
	fc.AddMailbox("mbx_bob", "bob@example.org")
	fc.SetFolder("mbx_work", "sent", "fld_sent", "Sent")
	return &harness{t: t, env: env, core: fc, clock: clock, svc: svc, srv: ts}
}

// do performs a JSON request as user and decodes the response into out (if non-nil).
func (h *harness) do(user, method, path string, body any, out any) int {
	h.t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			h.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, h.srv.URL+path, rd)
	req.Header.Set("X-MC-Client", "web")
	req.Header.Set("Content-Type", "application/json")
	if user != "" {
		req.Header.Set("X-Test-User", user)
	}
	for k, v := range h.header {
		req.Header[k] = v
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			h.t.Fatalf("%s %s: decode %q: %v", method, path, raw, err)
		}
	}
	return res.StatusCode
}

func (h *harness) upload(user, filename, contentType string, data []byte, inline bool) (int, mailapi.Upload, []byte) {
	h.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	hdr := make(map[string][]string)
	hdr["Content-Disposition"] = []string{fmt.Sprintf(`form-data; name="file"; filename=%q`, filename)}
	if contentType != "" {
		hdr["Content-Type"] = []string{contentType}
	}
	pw, _ := mw.CreatePart(hdr)
	pw.Write(data)
	if inline {
		mw.WriteField("inline", "1")
	}
	mw.Close()
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/uploads", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-MC-Client", "web")
	req.Header.Set("X-Test-User", user)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var up mailapi.Upload
	if res.StatusCode == 200 {
		if err := json.Unmarshal(raw, &up); err != nil {
			h.t.Fatal(err)
		}
	}
	return res.StatusCode, up, raw
}

func (h *harness) createDraft(user string, in mailapi.DraftInput) mailapi.Draft {
	h.t.Helper()
	var d mailapi.Draft
	if code := h.do(user, "POST", "/api/v1/drafts", in, &d); code != 200 {
		h.t.Fatalf("create draft: %d", code)
	}
	return d
}

func strp(s string) *string { return &s }

// runScheduler starts Run and returns a stop function.
func (h *harness) runScheduler() func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = h.svc.Run(ctx)
		close(done)
	}()
	return func() {
		cancel()
		<-done
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// settle waits until the scheduler is idle (blocked on a timer).
func (h *harness) settle() {
	h.t.Helper()
	waitFor(h.t, "scheduler idle", func() bool { return h.clock.Waiters() > 0 })
	time.Sleep(20 * time.Millisecond)
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
