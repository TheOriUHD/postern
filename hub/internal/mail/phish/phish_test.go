package phish

import (
	"net/textproto"
	"strings"
	"testing"

	"postern/hub/internal/core"
)

func kinds(in Input) []string {
	ws := Check(in)
	out := []string{}
	for _, w := range ws {
		if w.Message == "" {
			panic("empty message for " + w.Kind)
		}
		out = append(out, w.Kind)
	}
	return out
}

func has(ks []string, k string) bool {
	for _, x := range ks {
		if x == k {
			return true
		}
	}
	return false
}

func TestCheckNonNil(t *testing.T) {
	if ws := Check(Input{}); ws == nil || len(ws) != 0 {
		t.Fatalf("Check(empty) = %#v", ws)
	}
}

func TestDisplayNameSpoof(t *testing.T) {
	cases := []struct {
		name, email string
		want        bool
	}{
		{"support@paypal.com", "attacker@evil.example", true},
		{"PayPal Support <service@paypal.com>", "x@phish.example", true},
		{"PayPal.com Security", "alerts@evil.example", true},
		{"Booking.com", "noreply@mailer.booking.com", false},
		{"alice@example.com", "alice@example.com", false},
		{"ALICE@Example.com", "alice@example.com", false},
		{"Alice Smith", "alice@example.com", false},
		{"J.R.R. Tolkien", "jrr@example.com", false},
		{"Node.js Weekly", "news@cooperpress.com", false},
		{"", "a@b.example", false},
	}
	for _, c := range cases {
		got := has(kinds(Input{From: core.Address{Name: c.name, Email: c.email}}), KindDisplayNameSpoof)
		if got != c.want {
			t.Errorf("name=%q email=%q: spoof=%v want %v", c.name, c.email, got, c.want)
		}
	}
}

func TestLookalikeDomain(t *testing.T) {
	known := []string{"acmecorp.com", "example.org"}
	mine := []string{"mydomain.net"}
	cases := []struct {
		email string
		want  bool
	}{
		{"ceo@acmec0rp.com", true},         // digit swap
		{"ceo@acrnecorp.com", true},        // rn → m
		{"ceo@acmecorp.co", true},          // edit distance 1
		{"billing@acmecrop.com", true},     // transposition
		{"x@аpple.com", true},              // Cyrillic а (IDN homoglyph)
		{"x@xn--pple-43d.com", true},       // same, punycode
		{"x@paypal.com-secure.xyz", true},  // embedded brand
		{"x@paypal.com.evil.net", true},    // embedded brand as subdomain
		{"x@rnydomain.net", true},          // lookalike of my own domain
		{"x@mail.acmecorp.com", false},     // subdomain of known
		{"x@acmecorp.com", false},          // exact
		{"x@mydomain.net", false},          // mine
		{"x@paypal.com", false},            // the brand itself
		{"x@totally-different.com", false}, // unrelated
		{"x@mail.com", false},              // freemail vs gmail.com
		{"x@ymail.com", false},
		{"x@gmail.com", false},
		{"x@exampie.org", true}, // i/l
	}
	for _, c := range cases {
		got := has(kinds(Input{From: core.Address{Email: c.email}, KnownDomains: append(known, "gmail.com"), MyDomains: mine}), KindLookalikeDomain)
		if got != c.want {
			t.Errorf("%s: lookalike=%v want %v", c.email, got, c.want)
		}
	}
}

func TestAuthFailed(t *testing.T) {
	mk := func(vals ...string) textproto.MIMEHeader {
		h := textproto.MIMEHeader{}
		for _, v := range vals {
			h.Add("Authentication-Results", v)
		}
		return h
	}
	cases := []struct {
		h    textproto.MIMEHeader
		want bool
		msg  string
	}{
		{mk("mx.google.com; dkim=pass header.i=@example.com; spf=pass; dmarc=pass (p=REJECT)"), false, ""},
		{mk("mx.example; dmarc=fail (p=reject) header.from=paypal.com"), true, "DMARC"},
		{mk("mx.example; spf=fail smtp.mailfrom=x; dkim=none"), true, "SPF and DKIM"},
		{mk("mx.example; spf=fail smtp.mailfrom=x"), true, "SPF and DKIM"},
		{mk("mx.example; spf=fail; dkim=pass header.d=example.com"), false, ""},
		{mk("mx.example; spf=softfail; dkim=none"), false, ""},
		{mk("mx.example; dmarc=none"), false, ""},
		{mk("a; spf=fail", "b; dkim=fail"), true, "SPF and DKIM"},
		{nil, false, ""},
	}
	for i, c := range cases {
		ws := Check(Input{From: core.Address{Email: "a@example.com"}, Headers: c.h})
		got := false
		for _, w := range ws {
			if w.Kind == KindAuthFailed {
				got = true
				if !strings.Contains(w.Message, c.msg) {
					t.Errorf("case %d message %q lacks %q", i, w.Message, c.msg)
				}
			}
		}
		if got != c.want {
			t.Errorf("case %d: auth_failed=%v want %v", i, got, c.want)
		}
	}
	h := textproto.MIMEHeader{}
	h.Set("Received-SPF", "fail (domain of x does not designate ...)")
	if !has(kinds(Input{From: core.Address{Email: "a@b.example"}, Headers: h}), KindAuthFailed) {
		t.Error("Received-SPF fail without DKIM should warn")
	}
}

func TestLinkMismatch(t *testing.T) {
	cases := []struct {
		links []Link
		want  bool
	}{
		{[]Link{{"www.paypal.com", "https://evil.example/login"}}, true},
		{[]Link{{"https://mybank.com/login", "http://198.51.100.7/x"}}, true},
		{[]Link{{"news.example.com", "https://example.com/a"}}, false},
		{[]Link{{"example.com", "https://www.example.com/"}}, false},
		{[]Link{{"Click here", "https://evil.example"}}, false},
		{[]Link{{"support@paypal.com", "mailto:x@evil.example"}}, false},
		{[]Link{{"paypal.com", "mailto:x@evil.example"}}, false},
		{[]Link{{"+1 555", "tel:+1555"}}, false},
		{[]Link{{"report.pdf", "https://files.example/report.pdf"}}, false}, // .pdf is not a TLD
		{[]Link{{"(example.org)", "https://example.org/x"}}, false},
		{[]Link{{"https://github.com/acme", "https://github.com/acme"}, {"amazon.com", "https://amaz0n-deals.example/"}}, true},
		{nil, false},
	}
	for i, c := range cases {
		got := has(kinds(Input{From: core.Address{Email: "a@example.com"}, Links: c.links}), KindLinkMismatch)
		if got != c.want {
			t.Errorf("case %d %+v: mismatch=%v want %v", i, c.links, got, c.want)
		}
	}
}

func TestFirstTimeSenderAndOrder(t *testing.T) {
	h := textproto.MIMEHeader{}
	h.Set("Authentication-Results", "mx; dmarc=fail")
	ws := Check(Input{
		From:         core.Address{Name: "security@paypal.com", Email: "x@paypa1.com"},
		Headers:      h,
		FirstTime:    true,
		Links:        []Link{{"paypal.com", "https://evil.example"}},
		KnownDomains: nil,
	})
	want := []string{KindDisplayNameSpoof, KindLookalikeDomain, KindAuthFailed, KindLinkMismatch, KindFirstTimeSender}
	if len(ws) != len(want) {
		t.Fatalf("warnings = %+v", ws)
	}
	for i, w := range ws {
		if w.Kind != want[i] {
			t.Fatalf("warning %d = %s, want %s", i, w.Kind, want[i])
		}
	}
	if !strings.Contains(ws[4].Message, "x@paypa1.com") {
		t.Fatalf("first-time message = %q", ws[4].Message)
	}
	if has(kinds(Input{From: core.Address{Email: "a@example.com"}}), KindFirstTimeSender) {
		t.Fatal("first time not requested")
	}
}

func TestSkeletonAndDistance(t *testing.T) {
	if skeleton("rnicrosoft.com") != skeleton("microsoft.com") {
		t.Error("rn→m")
	}
	if skeleton("vvalmart.com") != skeleton("walmart.com") {
		t.Error("vv→w")
	}
	if damerauLevenshtein("abcd", "abdc") != 1 || damerauLevenshtein("kitten", "sitting") != 3 || damerauLevenshtein("", "ab") != 2 {
		t.Error("damerau-levenshtein")
	}
}

func TestAuthFailedIgnoresForgedLowerHeaders(t *testing.T) {
	from := core.Address{Email: "billing@paypal.com"}
	// The receiving provider says DMARC failed; the sender added a fake
	// "pass" further down. The real failure must still warn.
	h := textproto.MIMEHeader{}
	h.Add("Authentication-Results", "mx.google.com; dkim=fail header.d=paypal.com; spf=fail smtp.mailfrom=paypal.com; dmarc=fail (p=REJECT) header.from=paypal.com")
	h.Add("Authentication-Results", "mx.attacker.example; dkim=pass header.d=paypal.com; spf=pass; dmarc=pass header.from=paypal.com")
	if !has(kinds(Input{From: from, Headers: h}), KindAuthFailed) {
		t.Fatal("a forged lower dmarc=pass cancelled the provider's dmarc=fail")
	}
	// Even a forged header that copies the provider's authserv-id can't
	// override a method the provider already reported.
	h = textproto.MIMEHeader{}
	h.Add("Authentication-Results", "mx.google.com; dmarc=fail header.from=paypal.com")
	h.Add("Authentication-Results", "mx.google.com; dmarc=pass header.from=paypal.com")
	if !has(kinds(Input{From: from, Headers: h}), KindAuthFailed) {
		t.Fatal("a second header with the same authserv-id overrode dmarc=fail")
	}
	// Separate headers from the same receiver (SPF and DKIM milters) are
	// combined.
	h = textproto.MIMEHeader{}
	h.Add("Authentication-Results", "mx.example.org; spf=fail smtp.mailfrom=paypal.com")
	h.Add("Authentication-Results", "mx.example.org; dkim=pass header.d=paypal.com")
	if has(kinds(Input{From: from, Headers: h}), KindAuthFailed) {
		t.Fatal("a DKIM pass from the same receiver should count")
	}
	// A DKIM pass from a different authserv-id doesn't.
	h = textproto.MIMEHeader{}
	h.Add("Authentication-Results", "mx.example.org; spf=fail smtp.mailfrom=paypal.com")
	h.Add("Authentication-Results", "evil.example; dkim=pass header.d=paypal.com")
	if !has(kinds(Input{From: from, Headers: h}), KindAuthFailed) {
		t.Fatal("a DKIM pass from another authserv-id cancelled the SPF failure")
	}
	// A forged Received-SPF below the provider's can't cancel either.
	h = textproto.MIMEHeader{}
	h.Add("Received-SPF", "fail (mx.example.org: domain does not designate)")
	h.Add("Received-SPF", "pass (forged)")
	if !has(kinds(Input{From: from, Headers: h}), KindAuthFailed) {
		t.Fatal("a forged lower Received-SPF pass cancelled the real failure")
	}
}

func TestReplyToMismatch(t *testing.T) {
	addr := func(e string) []core.Address { return []core.Address{{Email: e}} }
	list := textproto.MIMEHeader{}
	list.Set("List-Id", "<news.example.com>")
	cases := []struct {
		name    string
		in      Input
		want    bool
		mention string
	}{
		{"other org", Input{From: core.Address{Email: "ceo@acme.com"}, ReplyTo: addr("ceo.acme@gmail.com")}, true, "ceo.acme@gmail.com"},
		{"same org subdomain", Input{From: core.Address{Email: "a@acme.com"}, ReplyTo: addr("support@help.acme.com")}, false, ""},
		{"same address", Input{From: core.Address{Email: "a@acme.com"}, ReplyTo: addr("A@acme.com")}, false, ""},
		{"no reply-to", Input{From: core.Address{Email: "a@acme.com"}}, false, ""},
		{"mailing list", Input{From: core.Address{Email: "a@acme.com"}, ReplyTo: addr("list@lists.example.org"), Headers: list}, false, ""},
		{"known reply domain", Input{From: core.Address{Email: "a@acme.com"}, ReplyTo: addr("b@partner.com"), KnownDomains: []string{"partner.com"}}, false, ""},
		{"own domain", Input{From: core.Address{Email: "a@acme.com"}, ReplyTo: addr("me@mine.org"), MyDomains: []string{"mine.org"}}, false, ""},
		{"contact form", Input{From: core.Address{Email: "noreply@shop.example"}, ReplyTo: addr("visitor@gmail.com")}, false, ""},
	}
	for _, c := range cases {
		ws := Check(c.in)
		got := false
		for _, w := range ws {
			if w.Kind == KindReplyToMismatch {
				got = true
				if !strings.Contains(w.Message, c.mention) {
					t.Errorf("%s: message %q lacks %q", c.name, w.Message, c.mention)
				}
			}
		}
		if got != c.want {
			t.Errorf("%s: reply_to_mismatch=%v want %v", c.name, got, c.want)
		}
	}
}
