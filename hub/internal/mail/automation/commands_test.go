package automation

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	gomail "github.com/emersion/go-message/mail"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
)

func (h *harness) listMsg(id, date string, lu *mailapi.ListUnsubscribe) {
	m := mailapi.Message{ID: id, ThreadID: "thr_news", MailboxID: "mbx_work", From: mailapi.Address{Email: "news@shop.test"},
		Subject: "Deals", Date: date, ListUnsubscribe: lu}
	h.core.AddMessage(user1, mailapi.Content{Message: m})
}

func errCode(err error) string {
	var he *httpx.Error
	if errors.As(err, &he) {
		return he.Code
	}
	return ""
}

func TestUnsubscribeOneClick(t *testing.T) {
	var hits atomic.Int32
	var gotBody, gotCT, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		b, _ := io.ReadAll(r.Body)
		gotBody, gotCT, gotMethod = string(b), r.Header.Get("Content-Type"), r.Method
		if r.Header.Get("Cookie") != "" {
			t.Error("cookies sent")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	h := newHarness(t, true) // POSTERN_DEV: private test server allowed
	h.listMsg("msg_old", "2026-10-01T00:00:00.000Z", &mailapi.ListUnsubscribe{URL: srv.URL + "/old", OneClick: true})
	h.listMsg("msg_new", "2026-11-01T00:00:00.000Z", &mailapi.ListUnsubscribe{URL: srv.URL + "/u?id=1", Mailto: "mailto:unsub@shop.test", OneClick: true})
	h.listMsg("msg_plain", "2026-11-02T00:00:00.000Z", nil)

	data, err := h.svc.HandleCommand(context.Background(), user1, mailapi.Command{ID: "c1", Type: "thread.unsubscribe", ThreadID: "thr_news"})
	if err != nil {
		t.Fatal(err)
	}
	if res := data.(UnsubscribeResult); res.Method != "oneclick" || res.URL != "" {
		t.Errorf("result: %+v", res)
	}
	if hits.Load() != 1 || gotMethod != "POST" || gotBody != "List-Unsubscribe=One-Click" || gotCT != "application/x-www-form-urlencoded" {
		t.Errorf("request: hits=%d %s %q %q", hits.Load(), gotMethod, gotBody, gotCT)
	}

	// A failing one-click endpoint falls back to the page, before any email.
	fail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer fail.Close()
	h.listMsg("msg_newest", "2026-11-03T00:00:00.000Z", &mailapi.ListUnsubscribe{URL: fail.URL, Mailto: "unsub@shop.test?subject=stop", OneClick: true})
	data, err = h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "thread.unsubscribe", ThreadID: "thr_news"})
	if err != nil || data.(UnsubscribeResult) != (UnsubscribeResult{Method: "url", URL: fail.URL}) {
		t.Errorf("fallback: %+v %v", data, err)
	}
	if sent := h.core.Adapter.Messages(); len(sent) != 0 {
		t.Errorf("an email was sent although the list has a page: %+v", sent)
	}
	if _, err := h.svc.HandleCommand(context.Background(), user2, mailapi.Command{Type: "thread.unsubscribe", ThreadID: "thr_news"}); errCode(err) != "not_found" {
		t.Errorf("foreign thread: %v", err)
	}
	if _, err := h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "bogus"}); errCode(err) != "invalid_request" {
		t.Errorf("unknown command: %v", err)
	}
}

func TestUnsubscribeSSRFRefused(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer srv.Close()
	h := newHarness(t, false)
	h.svc.unsubscribeClient = guardedWithTLS(srv)
	// One-click to a loopback URL: refused, the client gets the URL to open itself.
	h.listMsg("msg_1", "2026-11-01T00:00:00.000Z", &mailapi.ListUnsubscribe{URL: srv.URL + "/u", OneClick: true})
	data, err := h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "thread.unsubscribe", ThreadID: "thr_news"})
	if err != nil {
		t.Fatal(err)
	}
	if res := data.(UnsubscribeResult); res.Method != "url" || res.URL != srv.URL+"/u" {
		t.Errorf("result: %+v", res)
	}
	if hits.Load() != 0 {
		t.Fatal("request reached a loopback server")
	}

	// The dialer guard also covers names that resolve to private addresses.
	client := guardedWithTLS(srv)
	url := strings.Replace(srv.URL, "127.0.0.1", "localhost.", 1)
	if _, err := client.Get(url); err == nil {
		t.Error("guarded client reached localhost")
	} else if !errors.Is(err, ErrBlockedAddress) && !strings.Contains(err.Error(), "no such host") {
		t.Errorf("unexpected error: %v", err)
	} else {
		t.Logf("dialer guard: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatal("dialer guard bypassed")
	}

	for addr, public := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true, "10.1.2.3": false, "172.20.0.1": false, "192.168.1.1": false,
		"127.0.0.1": false, "169.254.169.254": false, "100.64.0.1": false, "::1": false, "fe80::1": false,
		"fd00::1": false, "::ffff:127.0.0.1": false, "64:ff9b::a00:1": false, "64:ff9b::808:808": true, "0.0.0.0": false,
	} {
		if got := IsPublicAddr(netip.MustParseAddr(addr)); got != public {
			t.Errorf("IsPublicAddr(%s) = %v", addr, got)
		}
	}

	// No unsubscribe information.
	h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{ID: "msg_x", ThreadID: "thr_x", MailboxID: "mbx_work"}})
	if _, err := h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "thread.unsubscribe", ThreadID: "thr_x"}); errCode(err) != "invalid_request" {
		t.Errorf("no info: %v", err)
	}
}

func TestUnsubscribeMailtoSendsEmail(t *testing.T) {
	h := newHarness(t, false)
	// The list wrote to the home address: the request goes out from there.
	m := mailapi.Message{ID: "msg_list", ThreadID: "thr_news", MailboxID: "mbx_home", From: mailapi.Address{Email: "news@shop.test"},
		To: []mailapi.Address{{Email: "alice@gmail.com"}}, Subject: "Deals", Date: "2026-11-01T00:00:00.000Z",
		ListUnsubscribe: &mailapi.ListUnsubscribe{Mailto: "mailto:leave-42@lists.shop.test?body=please%20remove%20me"}}
	h.core.AddMessage(user1, mailapi.Content{Message: m})

	data, err := h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "thread.unsubscribe", ThreadID: "thr_news"})
	if err != nil {
		t.Fatal(err)
	}
	if res := data.(UnsubscribeResult); res.Method != "mailto_sent" || res.To != "leave-42@lists.shop.test" || res.URL != "" {
		t.Errorf("result: %+v", res)
	}
	sent := h.core.Adapter.Messages()
	if len(sent) != 1 || sent[0].From.Email != "alice@gmail.com" || strings.Join(sent[0].Recipients, ",") != "leave-42@lists.shop.test" {
		t.Fatalf("sent: %+v", sent)
	}
	r, err := gomail.CreateReader(bytes.NewReader(sent[0].Raw))
	if err != nil {
		t.Fatal(err)
	}
	if subj, _ := r.Header.Subject(); subj != "unsubscribe" {
		t.Errorf("subject %q, want the default", subj)
	}
	if r.Header.Get("Auto-Submitted") != "auto-generated" {
		t.Errorf("Auto-Submitted missing")
	}
	p, err := r.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(p.Body); !strings.Contains(string(b), "please remove me") {
		t.Errorf("body %q", b)
	}

	// Sending fails and there is no web page: an honest error, not "Unsubscribed".
	h.core.Adapter.SendErrs = []error{errors.New("smtp: 554 relay denied")}
	_, err = h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "thread.unsubscribe", ThreadID: "thr_news"})
	if errCode(err) != "provider_error" || !strings.Contains(err.Error(), "could not be sent") {
		t.Errorf("failed send: %v", err)
	}
}

func TestUnsubscribeWebPageOnlyHTTPS(t *testing.T) {
	h := newHarness(t, false)
	// A plain http page is not offered (outside dev Hubs); the email is sent instead.
	h.listMsg("msg_1", "2026-11-01T00:00:00.000Z", &mailapi.ListUnsubscribe{URL: "http://shop.test/u", Mailto: "leave@shop.test"})
	data, err := h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "thread.unsubscribe", ThreadID: "thr_news"})
	if err != nil || data.(UnsubscribeResult).Method != "mailto_sent" {
		t.Fatalf("http page: %+v %v", data, err)
	}
	// An https page wins over the email: nothing is sent.
	h.listMsg("msg_2", "2026-11-02T00:00:00.000Z", &mailapi.ListUnsubscribe{URL: "https://shop.test/u", Mailto: "leave@shop.test"})
	data, err = h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "thread.unsubscribe", ThreadID: "thr_news"})
	if err != nil || data.(UnsubscribeResult) != (UnsubscribeResult{Method: "url", URL: "https://shop.test/u"}) {
		t.Fatalf("https page: %+v %v", data, err)
	}
	if n := len(h.core.Adapter.Messages()); n != 1 {
		t.Errorf("sent %d emails, want 1", n)
	}
}

func TestParseUnsubscribeMailto(t *testing.T) {
	for raw, want := range map[string]string{
		"mailto:a@x.test":                                "a@x.test|unsubscribe",
		"a@x.test?subject=stop%20it":                     "a@x.test|stop it",
		"MAILTO:a@x.test?to=b@x.test&subject=unsub":      "a@x.test,b@x.test|unsub",
		"mailto:a@x.test,a@x.test":                       "a@x.test|unsubscribe",
		"mailto:?subject=x":                              "",
		"mailto:not an address":                          "",
		"mailto:a@x.test,b@x.test,c@x.test,d@x.test":     "",
		"mailto:a@x.test?subject=a%0D%0ABcc:%20e@x.test": "a@x.test|a  Bcc: e@x.test",
		"https://x.test/u":                               "",
	} {
		got := ""
		if m, ok := ParseUnsubscribeMailto(raw); ok {
			got = strings.Join(m.To, ",") + "|" + m.Subject
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", raw, got, want)
		}
	}
}

// guardedWithTLS is NewGuardedClient trusting the test server's certificate.
func guardedWithTLS(srv *httptest.Server) *http.Client {
	c := NewGuardedClient(false, 5*time.Second)
	c.Transport.(*http.Transport).TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
	return c
}

const inviteICS = "BEGIN:VCALENDAR\r\n" +
	"VERSION:2.0\r\n" +
	"PRODID:-//Corp//Calendar//EN\r\n" +
	"METHOD:REQUEST\r\n" +
	"BEGIN:VTIMEZONE\r\n" +
	"TZID:Europe/Berlin\r\n" +
	"BEGIN:STANDARD\r\n" +
	"DTSTART:19701025T030000\r\n" +
	"TZOFFSETFROM:+0200\r\n" +
	"TZOFFSETTO:+0100\r\n" +
	"END:STANDARD\r\n" +
	"END:VTIMEZONE\r\n" +
	"BEGIN:VEVENT\r\n" +
	"UID:evt-123@corp.test\r\n" +
	"SEQUENCE:2\r\n" +
	"DTSTAMP:20261101T120000Z\r\n" +
	"DTSTART;TZID=Europe/Berlin:20261110T100000\r\n" +
	"DTEND;TZID=Europe/Berlin:20261110T110000\r\n" +
	"SUMMARY:Quarterly planning\r\n" +
	"LOCATION:Room 4\r\n" +
	"DESCRIPTION:Agenda attached\r\n" +
	"ORGANIZER;CN=Olga Organizer:mailto:olga@corp.test\r\n" +
	"ATTENDEE;CN=Alice;PARTSTAT=NEEDS-ACTION;RSVP=TRUE:mailto:Alice@ACME.test\r\n" +
	"ATTENDEE;CN=Dan;PARTSTAT=ACCEPTED:mailto:dan@corp.test\r\n" +
	"END:VEVENT\r\n" +
	"END:VCALENDAR\r\n"

func TestInviteReplyContent(t *testing.T) {
	rep, err := BuildInviteReply(inviteICS, "alice@acme.test", "Alice Smith", "accepted", t0)
	if err != nil {
		t.Fatal(err)
	}
	s := string(rep.ICS)
	for _, want := range []string{
		"METHOD:REPLY\r\n", "PRODID:-//Postern//Postern Hub//EN\r\n", "UID:evt-123@corp.test\r\n", "SEQUENCE:2\r\n",
		"DTSTAMP:20261108T090000Z\r\n", "DTSTART;TZID=Europe/Berlin:20261110T100000\r\n", "BEGIN:VTIMEZONE\r\n",
		"ORGANIZER;CN=Olga Organizer:mailto:olga@corp.test\r\n",
		"ATTENDEE;CN=Alice Smith;PARTSTAT=ACCEPTED:mailto:Alice@ACME.test\r\n",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("reply missing %q:\n%s", want, s)
		}
	}
	for _, unwanted := range []string{"dan@corp.test", "DESCRIPTION", "RSVP=TRUE", "METHOD:REQUEST"} {
		if strings.Contains(s, unwanted) {
			t.Errorf("reply must not contain %q", unwanted)
		}
	}
	if rep.OrganizerEmail != "olga@corp.test" || rep.Summary != "Quarterly planning" {
		t.Errorf("reply meta: %+v", rep)
	}
	if _, err := BuildInviteReply(strings.Replace(inviteICS, "METHOD:REQUEST", "METHOD:CANCEL", 1), "alice@acme.test", "", "accepted", t0); errCode(err) != "invalid_request" {
		t.Errorf("cancel answered: %v", err)
	}
	if _, err := BuildInviteReply(inviteICS, "alice@acme.test", "", "maybe", t0); err == nil {
		t.Error("bad response accepted")
	}
}

func TestInviteRespondSendsReply(t *testing.T) {
	h := newHarness(t, false)
	m := mailapi.Message{ID: "msg_inv", ThreadID: "thr_inv", MailboxID: "mbx_work", From: mailapi.Address{Name: "Olga", Email: "olga@corp.test"},
		To: []mailapi.Address{{Email: "team@acme.test"}}, Cc: []mailapi.Address{{Email: "alice@acme.test"}}, Subject: "Invitation: Quarterly planning",
		MessageIDHeader: "inv-1@corp.test"}
	h.core.AddMessage(user1, mailapi.Content{Message: m, ICS: inviteICS})

	data, err := h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "invite.respond", MessageID: "msg_inv", Response: "tentative"})
	if err != nil {
		t.Fatal(err)
	}
	if d := data.(InviteActionResult); d.Status != "tentative" || !d.Sent || d.Calendar != "unsupported" {
		t.Errorf("data: %+v", d)
	}
	if h.core.InviteStatus["msg_inv"] != "tentative" {
		t.Errorf("status not recorded: %v", h.core.InviteStatus)
	}
	sent := h.core.Adapter.Messages()
	if len(sent) != 1 || strings.Join(sent[0].Recipients, ",") != "olga@corp.test" || sent[0].From.Email != "alice@acme.test" {
		t.Fatalf("sent: %+v", sent)
	}
	r, err := gomail.CreateReader(bytes.NewReader(sent[0].Raw))
	if err != nil {
		t.Fatal(err)
	}
	if subj, _ := r.Header.Subject(); subj != "Tentatively accepted: Quarterly planning" {
		t.Errorf("subject: %q", subj)
	}
	if r.Header.Get("In-Reply-To") != "<inv-1@corp.test>" {
		t.Errorf("in-reply-to: %q", r.Header.Get("In-Reply-To"))
	}
	var cal, text string
	for {
		p, err := r.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(p.Body)
		ct := p.Header.Get("Content-Type")
		switch {
		case strings.HasPrefix(ct, "text/calendar"):
			if !strings.Contains(ct, "method=REPLY") {
				t.Errorf("calendar content type: %q", ct)
			}
			cal = string(b)
		case strings.HasPrefix(ct, "text/plain"):
			text = string(b)
		}
	}
	if !strings.Contains(cal, "PARTSTAT=TENTATIVE") || !strings.Contains(cal, "METHOD:REPLY") {
		t.Errorf("calendar part: %q", cal)
	}
	if !strings.Contains(text, "Alice Smith has tentatively accepted the invitation: Quarterly planning") {
		t.Errorf("text part: %q", text)
	}
	_ = base64.StdEncoding

	// Errors.
	h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{ID: "msg_noics", ThreadID: "thr_n", MailboxID: "mbx_work"}})
	if _, err := h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "invite.respond", MessageID: "msg_noics", Response: "accepted"}); errCode(err) != "invalid_request" {
		t.Errorf("no ics: %v", err)
	}
	if _, err := h.svc.HandleCommand(context.Background(), user2, mailapi.Command{Type: "invite.respond", MessageID: "msg_inv", Response: "accepted"}); errCode(err) != "not_found" {
		t.Errorf("foreign: %v", err)
	}

	// Own event: status recorded, nothing sent.
	own := strings.Replace(inviteICS, "mailto:olga@corp.test", "mailto:alice@acme.test", 1)
	h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{ID: "msg_own", ThreadID: "thr_o", MailboxID: "mbx_work", To: []mailapi.Address{{Email: "alice@acme.test"}}}, ICS: own})
	data, err = h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "invite.respond", MessageID: "msg_own", Response: "accepted"})
	if err != nil || data.(InviteActionResult).Sent || h.core.Adapter.SentCount() != 1 {
		t.Errorf("own event: %v %v sends=%d", data, err, h.core.Adapter.SentCount())
	}
}
