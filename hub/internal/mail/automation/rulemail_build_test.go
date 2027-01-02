package automation

import (
	"net/mail"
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

func TestBuildRedirectAddressSpecials(t *testing.T) {
	raw := []byte("From: \"Smith, John\" <john@corp.com>\r\nTo: me@example.net\r\nSubject: Hi\r\n\r\nBody\r\n")
	row := func(from string) *obRow {
		return &obRow{
			Kind: kindRedirect, Recipients: []string{"fwd@example.org"}, Subject: "Hi", OutMessageID: "out1@postern",
			CreatedAt: "2026-12-19T10:00:00Z", Step: mailapi.RuleStep{Type: mailapi.StepRedirect, From: from},
			Source: obSource{From: mailapi.Address{Name: "Smith, John", Email: "john@corp.com"},
				ReplyTo: []mailapi.Address{{Name: "Müller, Hans", Email: "hans@corp.com"}, {Name: "a <b>", Email: "list@corp.com"}}},
		}
	}
	head := func(b []byte) string { h, _ := splitMessage(b); return string(h) }
	me := mailapi.Address{Name: "Doe, Jane", Email: "jane@example.net"}

	mine := head(buildRedirect(raw, me, row(""), "pid"))
	if !strings.Contains(mine, "From: \"Doe, Jane\" <jane@example.net>\r\n") {
		t.Errorf("from the mailbox: name not quoted:\n%s", mine)
	}

	h := head(buildRedirect(raw, me, row(mailapi.RedirectFromOriginal), "pid"))
	for _, want := range []string{"From: \"Smith, John\" <john@corp.com>\r\n", "Resent-From: \"Doe, Jane\" <jane@example.net>\r\n"} {
		if !strings.Contains(h, want) {
			t.Errorf("from the original sender: missing %q in\n%s", want, h)
		}
	}
	var replyTo string
	for _, l := range strings.Split(h, "\r\n") {
		if strings.HasPrefix(l, "Reply-To: ") {
			replyTo = strings.TrimPrefix(l, "Reply-To: ")
		}
	}
	list, err := mail.ParseAddressList(replyTo)
	if err != nil || len(list) != 2 || list[0].Name != "Müller, Hans" || list[0].Address != "hans@corp.com" ||
		list[1].Name != "a <b>" || list[1].Address != "list@corp.com" {
		t.Errorf("reply-to %q parses as %v, %v", replyTo, list, err)
	}
}
