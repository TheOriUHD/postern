package devmail

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
)

func TestSeedAndServe(t *testing.T) {
	srv, err := Start(Options{IMAPAddr: "127.0.0.1:0", SMTPAddr: "127.0.0.1:0", HTTPAddr: "127.0.0.1:0", Seed: true})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if !strings.Contains(srv.Banner(), "you@work.test") {
		t.Errorf("banner: %s", srv.Banner())
	}

	// Corpus shape.
	for _, acct := range DefaultAccounts {
		u := srv.Store.User(acct)
		total := 0
		for _, n := range u.MailboxNames() {
			m, _ := u.Mailbox(n)
			total += m.Len()
		}
		if total < 140 || total > 160 {
			t.Errorf("%s has %d messages", acct, total)
		}
		for _, role := range []imap.MailboxAttr{imap.MailboxAttrSent, imap.MailboxAttrDrafts, imap.MailboxAttrArchive, imap.MailboxAttrTrash, imap.MailboxAttrJunk} {
			if u.MailboxByRole(role) == nil {
				t.Errorf("%s lacks %s", acct, role)
			}
		}
	}
	work := srv.Store.User("you@work.test")
	inbox, _ := work.Mailbox("INBOX")
	var invite, threaded bool
	for _, m := range inbox.Messages() {
		raw, _ := inbox.Raw(imap.UID(m.UID))
		if bytes.Contains(raw, []byte("METHOD:REQUEST")) && bytes.Contains(raw, []byte("ATTENDEE")) && bytes.Contains(raw, []byte("you@work.test")) {
			invite = true
		}
		if bytes.Contains(raw, []byte("\r\nReferences: <")) {
			threaded = true
		}
	}
	if !invite || !threaded {
		t.Errorf("work inbox: invite=%v threaded=%v", invite, threaded)
	}
	// Cross-account thread: the same Message-ID lands in two accounts.
	ids := map[string]map[string]bool{}
	for _, acct := range DefaultAccounts {
		u := srv.Store.User(acct)
		for _, n := range u.MailboxNames() {
			m, _ := u.Mailbox(n)
			for _, info := range m.Messages() {
				if ids[info.MessageID] == nil {
					ids[info.MessageID] = map[string]bool{}
				}
				ids[info.MessageID][acct] = true
			}
		}
	}
	cross := 0
	for _, accts := range ids {
		if len(accts) > 1 {
			cross++
		}
	}
	if cross < 3 {
		t.Errorf("only %d messages span accounts", cross)
	}

	// IMAP: login, LIST with SPECIAL-USE, IDLE capability, fetch.
	c, err := imapclient.DialInsecure(srv.IMAPAddr, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Authenticate(sasl.NewPlainClient("", "you@side.test", DefaultPassword)); err != nil {
		t.Fatal(err)
	}
	caps := c.Caps()
	for _, want := range []imap.Cap{imap.CapIdle, imap.CapMove, imap.CapUIDPlus, imap.CapSpecialUse} {
		if !caps.Has(want) {
			t.Errorf("missing capability %s", want)
		}
	}
	list, err := c.List("", "*", &imap.ListOptions{ReturnSpecialUse: true}).Collect()
	if err != nil {
		t.Fatal(err)
	}
	var sawSent, sawUTF7 bool
	for _, l := range list {
		for _, a := range l.Attrs {
			if a == imap.MailboxAttrSent {
				sawSent = true
			}
		}
		if l.Mailbox == "Ideen & Entwürfe" {
			sawUTF7 = true
		}
	}
	if !sawSent || !sawUTF7 {
		t.Errorf("LIST: sent=%v utf7=%v %+v", sawSent, sawUTF7, list)
	}
	sel, err := c.Select("INBOX", nil).Wait()
	if err != nil || sel.NumMessages == 0 {
		t.Fatalf("select: %v %+v", err, sel)
	}
	bufs, err := c.Fetch(imap.SeqSetNum(1), &imap.FetchOptions{Envelope: true, BodyStructure: &imap.FetchItemBodyStructure{Extended: true}}).Collect()
	if err != nil || len(bufs) != 1 || bufs[0].Envelope == nil {
		t.Fatalf("fetch: %v", err)
	}
	if err := c.Login("you@side.test", "nope").Wait(); err == nil {
		t.Error("wrong password accepted")
	}

	// SMTP: deliver to a local account, drop external.
	sc, err := smtp.Dial(srv.SMTPAddr)
	if err != nil {
		t.Fatal(err)
	}
	if err := sc.Auth(sasl.NewPlainClient("", "you@work.test", DefaultPassword)); err != nil {
		t.Fatal(err)
	}
	before := inbox.Len()
	msg := "From: you@personal.test\r\nTo: you@work.test\r\nSubject: smtp smoke\r\nMessage-ID: <smoke@personal.test>\r\n\r\nhi\r\n"
	if err := sc.SendMail("you@personal.test", []string{"you@work.test", "someone@else.example"}, strings.NewReader(msg)); err != nil {
		t.Fatal(err)
	}
	_ = sc.Quit()
	if inbox.Len() != before+1 {
		t.Errorf("smtp delivery: %d -> %d", before, inbox.Len())
	}

	// HTTP API.
	base := "http://" + srv.HTTPAddr
	body, _ := json.Marshal(SendRequest{From: "Sam <sam@work.test>", To: []string{"you@work.test"}, Subject: "via http", Text: "hello", InReplyTo: "<smoke@personal.test>"})
	resp, err := http.Post(base+"/send", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	var sr struct {
		MessageID string   `json:"messageId"`
		Delivered []string `json:"delivered"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&sr)
	resp.Body.Close()
	if resp.StatusCode != 200 || len(sr.Delivered) != 1 || sr.MessageID == "" {
		t.Fatalf("/send: %d %+v", resp.StatusCode, sr)
	}
	if r, _ := http.Post(base+"/send", "text/plain", strings.NewReader("{}")); r.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("non-JSON POST accepted: %d", r.StatusCode)
	}
	resp, err = http.Get(base + "/messages?account=you@work.test&folder=INBOX")
	if err != nil {
		t.Fatal(err)
	}
	var infos []MessageInfo
	_ = json.NewDecoder(resp.Body).Decode(&infos)
	resp.Body.Close()
	if len(infos) != inbox.Len() || infos[len(infos)-1].Subject != "via http" {
		t.Errorf("/messages: %d entries, last %+v", len(infos), infos[len(infos)-1])
	}
	resp, err = http.Get(base + "/accounts")
	if err != nil {
		t.Fatal(err)
	}
	var accts []accountJSON
	_ = json.NewDecoder(resp.Body).Decode(&accts)
	resp.Body.Close()
	if len(accts) != 3 {
		t.Errorf("/accounts: %+v", accts)
	}
	fb, _ := json.Marshal(FlagsRequest{Account: "you@work.test", Folder: "INBOX", UID: infos[0].UID, Add: []string{`\Flagged`}})
	if r, err := http.Post(base+"/flags", "application/json", bytes.NewReader(fb)); err != nil || r.StatusCode != 200 {
		t.Errorf("/flags failed")
	}
	if r, err := http.Post(base+"/reset", "application/json", nil); err != nil || r.StatusCode != 200 {
		t.Fatalf("/reset failed")
	}
	inbox2, _ := srv.Store.User("you@work.test").Mailbox("INBOX")
	if inbox2.Len() != before {
		t.Errorf("reset did not restore the seed: %d vs %d", inbox2.Len(), before)
	}
}

func TestTrickle(t *testing.T) {
	srv, err := Start(Options{IMAPAddr: "127.0.0.1:0", SMTPAddr: "127.0.0.1:0", HTTPAddr: "-", Trickle: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		n := 0
		for _, u := range srv.Store.Users() {
			m, _ := u.Mailbox("INBOX")
			n += m.Len()
		}
		if n >= 2 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("trickle delivered nothing")
}

func TestIdleNotifiesOnDelivery(t *testing.T) {
	st := NewStore()
	CreateAccount(st, "a@x.test", "pw")
	ln, srv, err := ServeIMAP(st, "127.0.0.1:0", IMAPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	got := make(chan uint32, 4)
	c, err := imapclient.DialInsecure(ln.Addr().String(), &imapclient.Options{UnilateralDataHandler: &imapclient.UnilateralDataHandler{
		Mailbox: func(d *imapclient.UnilateralDataMailbox) {
			if d.NumMessages != nil {
				got <- *d.NumMessages
			}
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Login("a@x.test", "pw").Wait(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Select("INBOX", nil).Wait(); err != nil {
		t.Fatal(err)
	}
	idle, err := c.Idle()
	if err != nil {
		t.Fatal(err)
	}
	st.Deliver("b@y.example", []string{"a@x.test"}, []byte("Subject: x\r\n\r\ny\r\n"), time.Now())
	select {
	case n := <-got:
		if n != 1 {
			t.Errorf("EXISTS %d", n)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no EXISTS during IDLE")
	}
	_ = idle.Close()
	_ = idle.Wait()
}

// TestIdleSendsUpdateQueuedBeforeIdle covers the lost wake-up: an update
// queued after SELECT but before IDLE starts must still be sent during IDLE.
// SessionTracker.Idle never polled on entry, so this update was never sent.
func TestIdleSendsUpdateQueuedBeforeIdle(t *testing.T) {
	st := NewStore()
	CreateAccount(st, "a@x.test", "pw")
	ln, srv, err := ServeIMAP(st, "127.0.0.1:0", IMAPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	got := make(chan uint32, 4)
	c, err := imapclient.DialInsecure(ln.Addr().String(), &imapclient.Options{UnilateralDataHandler: &imapclient.UnilateralDataHandler{
		Mailbox: func(d *imapclient.UnilateralDataMailbox) {
			if d.NumMessages != nil {
				got <- *d.NumMessages
			}
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Login("a@x.test", "pw").Wait(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Select("INBOX", nil).Wait(); err != nil {
		t.Fatal(err)
	}
	st.Deliver("b@y.example", []string{"a@x.test"}, []byte("Subject: x\r\n\r\ny\r\n"), time.Now())
	idle, err := c.Idle()
	if err != nil {
		t.Fatal(err)
	}
	// The server is not waiting on anything: a missing EXISTS is a lost
	// update, not slowness, so the deadline only bounds a broken run.
	select {
	case n := <-got:
		if n != 1 {
			t.Errorf("EXISTS %d", n)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("update queued before IDLE was never sent")
	}
	_ = idle.Close()
	_ = idle.Wait()
}
