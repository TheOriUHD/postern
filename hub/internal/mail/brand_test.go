package mail

import (
	"context"
	"testing"
	"time"

	"postern/hub/internal/mail/bimi"
)

func TestBrandLogos(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	now := e.clock.now()
	acct.Deliver("INBOX", msg("b1@x", "Statement", addr("Acme Bank", "alerts@acme.example"), now.Add(-time.Hour),
		authHeader(`mx.example.com; dkim=pass header.d=acme.example; dmarc=pass (p=REJECT) header.from=acme.example`)))
	acct.Deliver("INBOX", msg("b2@x", "Urgent", addr("Acme Bank", "alerts@acme.example"), now.Add(-30*time.Minute),
		authHeader(`mx.example.com; dmarc=fail header.from=acme.example`)))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect width="1" height="1"/></svg>`
	e.s.brandLookup = &bimi.Lookup{
		TXT: func(_ context.Context, n string) ([]string, error) {
			return map[string][]string{"_dmarc.acme.example": {"v=DMARC1; p=reject"},
				"default._bimi.acme.example": {"v=BIMI1; l=https://acme.example/l.svg"}}[n], nil
		},
		Fetch: func(context.Context, string, int64) ([]byte, error) { return []byte(svg), nil },
		Now:   time.Now,
	}
	b1, b2 := e.msgByHeader(userA, "b1@x"), e.msgByHeader(userA, "b2@x")
	detail := func(thread string) map[string]string {
		d, err := e.s.ThreadDetail(e.ctx, userA, thread)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, m := range d.Messages {
			if m.Brand != nil {
				out[m.ID] = m.Brand.Logo
			}
		}
		return out
	}
	if got := detail(b1.ThreadID); len(got) != 0 {
		t.Fatalf("logo before the lookup: %v", got)
	}
	for i := 0; ; i++ {
		if _, ok := e.s.loadBrand(e.ctx, "acme.example"); ok {
			break
		}
		if i > 200 {
			t.Fatal("lookup did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
	got := detail(b1.ThreadID)
	logo := got[b1.ID]
	if logo == "" {
		t.Fatalf("no logo on the authenticated message: %v", got)
	}
	if b2.ThreadID == b1.ThreadID && got[b2.ID] != "" || b2.ThreadID != b1.ThreadID && detail(b2.ThreadID)[b2.ID] != "" {
		t.Fatal("logo on mail that failed DMARC")
	}
	resp, body := e.do("GET", logo, "", nil)
	if resp.StatusCode != 200 || string(body) != svg || resp.Header.Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("logo: %d %q", resp.StatusCode, body)
	}
	if resp, _ := e.do("GET", logo+"x", "", nil); resp.StatusCode != 403 {
		t.Fatalf("bad signature: %d", resp.StatusCode)
	}
}
