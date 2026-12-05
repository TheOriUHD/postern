package clientmode

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"postern/hub/internal/app"
	"postern/hub/internal/config"
	"postern/hub/internal/ids"
	"postern/hub/internal/providers/devmail"
)

// trackingListener remembers every accepted connection so a "Hub outage"
// can cut all of them (including hijacked WebSockets).
type trackingListener struct {
	net.Listener
	mu    sync.Mutex
	conns map[net.Conn]struct{}
}

func (l *trackingListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		l.mu.Lock()
		l.conns[c] = struct{}{}
		l.mu.Unlock()
	}
	return c, err
}

func (l *trackingListener) cutAll() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for c := range l.conns {
		c.Close()
	}
	l.conns = map[net.Conn]struct{}{}
}

// TestOfflineIntegration runs the real Hub, the real engine and devmail
// in-process, takes the Hub away and checks that the device keeps working
// as a mail client (DIRECT-MODE.md §11): sending (immediate, undo, a send
// later that is due while the Hub is away), marks, rules after 2 minutes
// (fake clock), local notifications, offline re-authentication; then the Hub
// returns: the queue replays with client ids, the scheduled send is handed
// over and goes out once, credentials are upsynced.
func TestOfflineIntegration(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	dst := devmail.NewStore()
	devmail.Seed(dst, devmail.SeedOptions{PerAccount: 15})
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
	me, other := devmail.DefaultAccounts[0], devmail.DefaultAccounts[1]
	countIn := func(account, folder, subject string) int {
		u := dst.User(account)
		if u == nil {
			return 0
		}
		mb, err := u.Mailbox(folder)
		if err != nil {
			return 0
		}
		n := 0
		for _, m := range mb.Messages() {
			if m.Subject == subject {
				n++
			}
		}
		return n
	}
	deliver := func(subject string) {
		from := mail.Address{Name: "Billing", Address: "billing@vendor.test"}
		raw, _ := devmail.NewMessage(from, []mail.Address{{Address: me}}, nil, subject, "hello", "", "", time.Now())
		dst.Deliver(from.Address, []string{me}, raw, time.Now())
	}

	// The real Hub behind a switch.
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
	var down atomic.Bool
	handler := h.Server.Handler()
	hubSrv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			if hj, ok := w.(http.Hijacker); ok {
				if c, _, err := hj.Hijack(); err == nil {
					c.Close()
					return
				}
			}
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	tl := &trackingListener{Listener: hubSrv.Listener, conns: map[net.Conn]struct{}{}}
	hubSrv.Listener = tl
	hubSrv.Start()
	setDown := func(v bool) {
		down.Store(v)
		if v {
			tl.cutAll()
		}
	}
	defer func() {
		tl.cutAll()
		hubSrv.Close()
		cancel()
		wg.Wait()
		h.Close()
	}()

	hub := hubAPI{t: t, base: hubSrv.URL}
	var auth struct {
		Token string `json:"token"`
	}
	hub.must("POST", "/api/v1/setup", map[string]any{"name": "Pat", "email": "pat@example.test",
		"password": "correct-horse-battery-staple", "client": "ios", "deviceName": "Setup phone"}, &auth)
	hub.token = auth.Token
	var mbx struct {
		ID string `json:"id"`
	}
	hub.must("POST", "/api/v1/mailboxes", map[string]any{"kind": "password", "email": me, "displayName": "You",
		"username": me, "password": devmail.DefaultPassword,
		"imap": map[string]any{"host": "127.0.0.1", "port": port(iln), "security": "none"},
		"smtp": map[string]any{"host": "127.0.0.1", "port": port(sln), "security": "none"}}, &mbx)
	var login struct {
		Token string `json:"token"`
	}
	hub.must("POST", "/api/v1/auth/login", map[string]any{"email": "pat@example.test", "password": "correct-horse-battery-staple",
		"client": "ios", "deviceName": "Engine laptop"}, &login)

	var offset atomic.Int64 // fake clock for the rules fallback
	e, err := Start(ctx, Options{HubURL: hubSrv.URL, HubToken: login.Token, DataDir: t.TempDir(), Log: testLogger(),
		ProbeInterval: 200 * time.Millisecond, Now: func() time.Time { return time.Now().Add(time.Duration(offset.Load())) }})
	if err != nil {
		t.Fatalf("start engine: %v", err)
	}
	defer func() { e.cancel(); <-e.Done() }()
	select {
	case <-e.Synced():
	case <-time.After(20 * time.Second):
		t.Fatal("engine did not sync from the Hub")
	}
	eng := hubAPI{t: t, base: e.URL(), token: e.Token()}
	type thread struct {
		ID      string `json:"id"`
		Subject string `json:"subject"`
		InInbox bool   `json:"inInbox"`
	}
	inbox := func() []thread {
		var p struct {
			Threads []thread `json:"threads"`
		}
		code, b := eng.do("GET", "/api/v1/threads?view=inbox&limit=200", nil)
		if code != 200 || json.Unmarshal(b, &p) != nil {
			return nil
		}
		return p.Threads
	}
	waitFor(t, "engine inbox synced", 90*time.Second, func() bool { return len(inbox()) >= 5 })
	var idents struct {
		Identities []struct {
			ID string `json:"id"`
		} `json:"identities"`
	}
	eng.must("GET", "/api/v1/identities", nil, &idents)
	idn := idents.Identities[0].ID

	// ── The Hub goes away. ──
	setDown(true)
	waitFor(t, "engine offline", 15*time.Second, func() bool { return !e.HubOnline() })
	ws := dialLocalWS(t, e, e.Token())
	ws.expect(t, "hello")
	if st := ws.expect(t, "engine.status"); string(st["hubOnline"]) != "false" {
		t.Fatalf("status: %s", st["_raw"])
	}
	eng.must("GET", "/api/v1/identities", nil, &idents) // served locally
	newDraft := func(subject string) string {
		id := ids.New(ids.Draft)
		eng.must("POST", "/api/v1/drafts", map[string]any{"id": id, "identityId": idn, "to": []any{map[string]any{"email": other}},
			"cc": []any{}, "bcc": []any{}, "subject": subject, "html": "<p>" + subject + "</p>", "attachmentIds": []any{}}, nil)
		return id
	}
	type outboxItem struct {
		ID      string `json:"id"`
		Owner   string `json:"owner"`
		Subject string `json:"subject"`
		DraftID string `json:"draftId"`
		Status  string `json:"status"`
	}

	// Immediate send from the device.
	s1 := "Offline send " + ids.Token(4)
	d1 := newDraft(s1)
	var ob outboxItem
	eng.must("POST", "/api/v1/drafts/"+d1+"/send", map[string]any{"undoSeconds": 0}, &ob)
	if ob.Owner != "device" || ob.DraftID != d1 {
		t.Fatalf("send: %+v", ob)
	}
	waitFor(t, "delivered from the device", 20*time.Second, func() bool { return countIn(other, "INBOX", s1) == 1 })
	waitFor(t, "copy in Sent", 20*time.Second, func() bool { return countIn(me, "Sent", s1) == 1 })

	// Undo within the window.
	s2 := "Undone " + ids.Token(4)
	d2 := newDraft(s2)
	eng.must("POST", "/api/v1/drafts/"+d2+"/send", map[string]any{"undoSeconds": 30}, &ob)
	var items struct {
		Items []outboxItem `json:"items"`
	}
	eng.must("GET", "/api/v1/outbox", nil, &items)
	found := false
	for _, it := range items.Items {
		found = found || (it.ID == ob.ID && it.Owner == "device")
	}
	if !found {
		t.Fatalf("local outbox: %+v", items)
	}
	var back struct {
		ID string `json:"id"`
	}
	eng.must("POST", "/api/v1/outbox/"+ob.ID+"/cancel", nil, &back)
	if back.ID != d2 {
		t.Fatalf("cancel returned %+v", back)
	}
	var drafts struct {
		Drafts []struct {
			ID string `json:"id"`
		} `json:"drafts"`
	}
	eng.must("GET", "/api/v1/drafts", nil, &drafts)
	if len(drafts.Drafts) != 1 || drafts.Drafts[0].ID != d2 {
		t.Fatalf("drafts after undo: %+v", drafts)
	}

	// A send later due while the Hub is still away: the device sends it.
	s3 := "Due offline " + ids.Token(4)
	d3 := newDraft(s3)
	eng.must("POST", "/api/v1/drafts/"+d3+"/send", map[string]any{"sendAt": time.Now().Add(2 * time.Second).UTC().Format(time.RFC3339Nano), "undoSeconds": 0}, &ob)
	if ob.Owner != "device" {
		t.Fatalf("scheduled offline: %+v", ob)
	}
	waitFor(t, "due send from the device", 20*time.Second, func() bool { return countIn(other, "INBOX", s3) == 1 })

	// Marks are queued and applied locally.
	th := inbox()[0]
	var res struct {
		Results []struct {
			OK bool `json:"ok"`
		} `json:"results"`
	}
	eng.must("POST", "/api/v1/commands", map[string]any{"commands": []map[string]any{{"id": "snooze-1", "type": "thread.snooze",
		"threadIds": []string{th.ID}, "until": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}}}, &res)
	if !res.Results[0].OK {
		t.Fatalf("snooze offline: %+v", res)
	}
	for _, x := range inbox() {
		if x.ID == th.ID {
			t.Fatal("snoozed thread still in the inbox")
		}
	}

	// A rule made offline; new mail is announced locally, rules wait 2 min.
	ruleID := ids.New(ids.Rule)
	eng.must("POST", "/api/v1/rules", map[string]any{"id": ruleID, "name": "Offline rule", "enabled": true, "query": "subject:offrule",
		"mailboxIds": []any{}, "actions": map[string]any{"archive": true}, "stopProcessing": false}, nil)
	early := "offrule early " + ids.Token(4)
	deliver(early)
	for {
		n := ws.expect(t, "notification")
		if strings.Contains(string(n["notification"]), early) {
			break
		}
	}
	if countIn(me, "INBOX", early) != 1 || countIn(me, "Archive", early) != 0 {
		t.Fatal("rules ran before 2 minutes without the Hub")
	}
	offset.Store(int64(3 * time.Minute))
	late := "offrule late " + ids.Token(4)
	deliver(late)
	waitFor(t, "the device ran the rule", 20*time.Second, func() bool { return countIn(me, "Archive", late) == 1 })

	// Offline re-authentication (the password changed at the provider).
	dst.User(me).SetPassword("new-devpass")
	if code, b := eng.do("PUT", "/api/v1/mailboxes/"+mbx.ID+"/credentials", map[string]any{"password": "wrong"}); code != 422 {
		t.Fatalf("bad password accepted offline: %d %s", code, b)
	}
	eng.must("PUT", "/api/v1/mailboxes/"+mbx.ID+"/credentials", map[string]any{"password": "new-devpass"}, nil)

	// A send later that the Hub takes over when it is back.
	s4 := "Handed over " + ids.Token(4)
	d4 := newDraft(s4)
	eng.must("POST", "/api/v1/drafts/"+d4+"/send", map[string]any{"sendAt": time.Now().Add(15 * time.Second).UTC().Format(time.RFC3339Nano), "undoSeconds": 0}, &ob)
	if ob.Owner != "device" {
		t.Fatalf("scheduled: %+v", ob)
	}
	var info map[string]any
	eng.must("GET", "/api/v1/info", nil, &info)
	if info["hubOnline"] != false || info["pendingChanges"].(float64) < 5 {
		t.Fatalf("info offline: %v", info)
	}

	// ── The Hub comes back. ──
	setDown(false)
	waitFor(t, "queue drained", 30*time.Second, func() bool { return e.HubOnline() && e.PendingChanges() == 0 })
	var hubItems struct {
		Items []outboxItem `json:"items"`
	}
	waitFor(t, "send later handed over", 15*time.Second, func() bool {
		hub.must("GET", "/api/v1/outbox", nil, &hubItems)
		for _, it := range hubItems.Items {
			if it.Subject == s4 && it.Owner == "hub" && it.Status == "scheduled" {
				return true
			}
		}
		return false
	})
	waitFor(t, "the engine shows the Hub's item", 15*time.Second, func() bool {
		eng.must("GET", "/api/v1/outbox", nil, &items)
		hubOwned, local := false, false
		for _, it := range items.Items {
			hubOwned = hubOwned || (it.Subject == s4 && it.Owner == "hub")
			local = local || (it.Subject == s4 && it.Owner == "device")
		}
		return hubOwned && !local
	})
	var rules struct {
		Rules []struct {
			ID string `json:"id"`
		} `json:"rules"`
	}
	hub.must("GET", "/api/v1/rules", nil, &rules)
	if len(rules.Rules) != 1 || rules.Rules[0].ID != ruleID {
		t.Fatalf("rule on the Hub: %+v", rules)
	}
	var marks struct {
		Marks []struct {
			SnoozedUntil string `json:"snoozedUntil"`
		} `json:"marks"`
	}
	hub.must("GET", "/api/v1/marks", nil, &marks)
	if len(marks.Marks) == 0 || marks.Marks[0].SnoozedUntil == "" {
		t.Fatalf("snooze on the Hub: %+v", marks)
	}
	var hubDrafts struct {
		Drafts []struct {
			ID string `json:"id"`
		} `json:"drafts"`
	}
	hub.must("GET", "/api/v1/drafts", nil, &hubDrafts)
	if fmt.Sprint(hubDrafts.Drafts) != fmt.Sprintf("[{%s}]", d2) {
		t.Fatalf("Hub drafts: %+v (want only the undone %s)", hubDrafts, d2)
	}
	var vault struct {
		Mailboxes []struct {
			Password string `json:"password"`
		} `json:"mailboxes"`
	}
	hub.must("GET", "/api/v1/vault/mailboxes", nil, &vault)
	if len(vault.Mailboxes) != 1 || vault.Mailboxes[0].Password != "new-devpass" {
		t.Fatalf("credentials not upsynced: %+v", vault)
	}
	waitFor(t, "the Hub sends the handed-over message", 45*time.Second, func() bool { return countIn(other, "INBOX", s4) >= 1 })
	time.Sleep(2 * time.Second)
	for _, s := range []string{s1, s3, s4} {
		if n := countIn(other, "INBOX", s); n != 1 {
			t.Errorf("%q delivered %d times", s, n)
		}
	}
	if countIn(other, "INBOX", s2) != 0 {
		t.Error("the undone message was sent")
	}
}
