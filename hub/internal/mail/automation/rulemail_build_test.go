package automation

import (
	"strings"
	"testing"

	"postern/hub/internal/mail/mailapi"
)

func TestBuildRedirectSender(t *testing.T) {
	raw := []byte("From: Ann <ann@example.com>\r\nTo: me@example.net\r\nCc: bo@example.com\r\nSubject: Hi\r\nDate: Mon, 01 Dec 2026 10:00:00 +0000\r\nDKIM-Signature: v=1; d=example.com\r\n\r\nBody stays.\r\n")
	me := mailapi.Address{Name: "Me", Email: "me@example.net"}
	row := func(from string) *obRow {
		return &obRow{
			Kind: kindRedirect, Recipients: []string{"fwd@example.org"}, Subject: "[REDIR] Hi", OutMessageID: "out1@postern",
			CreatedAt: "2026-12-19T10:00:00Z", Step: mailapi.RuleStep{Type: mailapi.StepRedirect, From: from},
			Source: obSource{From: mailapi.Address{Name: "Ann", Email: "ann@example.com"}},
		}
	}
	head := func(b []byte) string { h, _ := splitMessage(b); return string(h) }

	// From the mailbox (the default): plainly a mail from you, nothing points to the original sender.
	src := row("")
	src.Source.ReplyTo = []mailapi.Address{{Email: "list@example.com"}}
	mine := head(buildRedirect(raw, me, src, "pid"))
	for _, want := range []string{"From: Me <me@example.net>\r\n", "To: <fwd@example.org>\r\n"} {
		if !strings.Contains(mine, want) {
			t.Errorf("from the mailbox: missing %q in\n%s", want, mine)
		}
	}
	for _, not := range []string{"Reply-To", "Resent-", "ann@example.com", "list@example.com"} {
		if strings.Contains(mine, not) {
			t.Errorf("from the mailbox carries %q:\n%s", not, mine)
		}
	}

	// From the original sender: From unchanged, the mailbox in Resent-From.
	orig := buildRedirect(raw, me, row(mailapi.RedirectFromOriginal), "pid")
	h := head(orig)
	for _, want := range []string{"From: Ann <ann@example.com>\r\n", "Resent-From: Me <me@example.net>\r\n", "Resent-To: <fwd@example.org>\r\n",
		"Resent-Date: Sat, 19 Dec 2026 10:00:00 +0000\r\n", "Resent-Message-ID: <out1@postern>\r\n", "To: <fwd@example.org>\r\n"} {
		if !strings.Contains(h, want) {
			t.Errorf("from the original sender: missing %q in\n%s", want, h)
		}
	}
	for _, not := range []string{"Reply-To:", "Cc:", "DKIM-Signature", "me@example.net>\r\nTo"} {
		if strings.Contains(h, not) {
			t.Errorf("from the original sender: has %q:\n%s", not, h)
		}
	}
	if strings.Count(h, "\r\nFrom:")+strings.Count(h[:5], "From:") != 1 {
		t.Errorf("one From field expected:\n%s", h)
	}
	if !strings.HasSuffix(string(orig), "\r\n\r\nBody stays.\r\n") {
		t.Errorf("body changed: %q", orig)
	}
}
