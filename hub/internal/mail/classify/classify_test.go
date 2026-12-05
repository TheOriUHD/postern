package classify

import (
	"net/textproto"
	"testing"

	"postern/hub/internal/core"
)

func hdr(kv ...string) textproto.MIMEHeader {
	h := textproto.MIMEHeader{}
	for i := 0; i+1 < len(kv); i += 2 {
		h.Add(kv[i], kv[i+1])
	}
	return h
}

func TestCategory(t *testing.T) {
	cases := []struct {
		name    string
		from    string
		h       textproto.MIMEHeader
		subject string
		want    string
	}{
		{"plain person", "alice@example.com", nil, "Lunch tomorrow?", People},
		{"person with invoice subject", "bob@freelance.example", nil, "Invoice for October", People},
		{"auto-submitted", "alice@example.com", hdr("Auto-Submitted", "auto-replied"), "Out of office", Notifications},
		{"auto-submitted no", "alice@example.com", hdr("Auto-Submitted", "no"), "Hello", People},
		{"github notifications with list headers", "notifications@github.com",
			hdr("List-Id", "<repo.org.github.com>", "List-Unsubscribe", "<mailto:x@github.com>"), "[org/repo] Fix bug (#12)", Notifications},
		{"mailer daemon", "MAILER-DAEMON@mx.example.com", nil, "Undelivered Mail Returned to Sender", Notifications},
		{"noreply transactional", "no-reply@shop.example", hdr("List-Unsubscribe", "<https://shop.example/u>"), "Your order #12345 has shipped", Notifications},
		{"noreply marketing newsletter", "noreply@shop.example", hdr("List-Unsubscribe", "<https://shop.example/u>"), "Big autumn sale — 30% off", Newsletters},
		{"strong transactional from service", "team@service.example", nil, "Your verification code is 482913", Notifications},
		{"password reset", "accounts@service.example", hdr("List-Unsubscribe", "<https://x>"), "Reset your password", Notifications},
		{"list-id newsletter", "editor@weekly.example", hdr("List-Id", "Weekly <weekly.example>"), "Issue #42: Go generics", Newsletters},
		{"precedence bulk", "promo@brand.example", hdr("Precedence", "bulk"), "New arrivals", Newsletters},
		{"mailchimp headers", "hello@brand.example", hdr("X-Mc-User", "abc123"), "Our story", Newsletters},
		{"sendgrid", "hello@brand.example", hdr("X-SG-EID", "xyz"), "News", Newsletters},
		{"x-mailer esp", "hello@brand.example", hdr("X-Mailer", "MailerLite"), "Spring", Newsletters},
		{"noreply without list", "donotreply@bank.example", nil, "Statement available", Notifications},
		{"noreply plain", "noreply@app.example", nil, "Hi there", Notifications},
		{"precedence junk", "x@y.example", hdr("Precedence", "junk"), "Hello", Notifications},
		{"x-auto-response-suppress", "teams@corp.example", hdr("X-Auto-Response-Suppress", "All"), "You were mentioned", Notifications},
		{"automated sender weak subject", "orders@shop.example", nil, "Order update", Notifications},
		{"automated sender personal subject", "info@company.example", nil, "Meeting next week", People},
		{"plus address noreply", "no-reply+abc@svc.example", nil, "Welcome", Notifications},
		{"alerts", "alerts@monitoring.example", hdr("List-Unsubscribe", "<https://x>"), "CPU high", Notifications},
		{"empty", "", nil, "", People},
		{"reply from human with list (mailing list discussion)", "carol@example.org", hdr("List-Id", "<dev.lists.example.org>"), "Re: proposal", Newsletters},
	}
	for _, c := range cases {
		got := Category(core.Address{Email: c.from}, c.h, c.subject)
		if got != c.want {
			t.Errorf("%s: Category = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestNoreplyPatterns(t *testing.T) {
	yes := []string{"noreply", "no-reply", "no_reply", "no.reply", "donotreply", "do-not-reply", "do_not_reply", "dontreply", "mail-noreply", "noreply-12", "accounts.noreply"}
	no := []string{"alice", "replyall", "norepl", "noreplyx", "snoreply"}
	for _, l := range yes {
		if !noreplyLocal(l) {
			t.Errorf("%q should be noreply", l)
		}
	}
	for _, l := range no {
		if noreplyLocal(l) {
			t.Errorf("%q should not be noreply", l)
		}
	}
}
