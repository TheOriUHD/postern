package sanitize

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// quoted returns the visible text inside the element marked data-quote, how
// many elements carry the mark, and the text outside it.
func quoted(t *testing.T, out string) (inside string, marks int, outside string) {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	var in, outB strings.Builder
	var rec func(n *html.Node, q bool)
	rec = func(n *html.Node, q bool) {
		if n.Type == html.ElementNode {
			for _, a := range n.Attr {
				if a.Key == "data-quote" {
					marks++
					q = true
				}
			}
			if n.Data == "style" {
				return
			}
		}
		w := &outB
		if q {
			w = &in
		}
		if n.Type == html.TextNode {
			w.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			rec(c, q)
		}
		if n.Type == html.ElementNode && n.Data != "a" && n.Data != "b" && n.Data != "span" && n.Data != "font" {
			w.WriteString(" ") // block ends and <br>
		}
	}
	rec(doc, false)
	return collapseSpace(in.String()), marks, collapseSpace(outB.String())
}

func TestQuoteMarkingHTML(t *testing.T) {
	cases := []struct {
		name        string
		html        string
		wantInside  string // prefix of the folded text; "" = nothing folded
		wantOutside string // the visible text left
	}{
		{
			name:       "gmail en",
			html:       `<div dir="ltr">Sounds good.</div><br><div class="gmail_quote"><div dir="ltr" class="gmail_attr">On Tue, Mar 3, 2026 at 10:00 AM Ann &lt;ann@x.com&gt; wrote:<br></div><blockquote class="gmail_quote" style="margin:0px 0px 0px 0.8ex">Lunch?</blockquote></div>`,
			wantInside: "On Tue, Mar 3, 2026 at 10:00 AM Ann <ann@x.com> wrote: Lunch?", wantOutside: "Sounds good.",
		},
		{
			name:       "gmail de with signature",
			html:       `<div dir="ltr">Passt.<br clear="all"><br><span class="gmail_signature_prefix">-- </span><br><div dir="ltr" class="gmail_signature">Bob<br>Firma GmbH</div></div><br><div class="gmail_quote gmail_quote_container"><div dir="ltr" class="gmail_attr">Am Di., 3. März 2026 um 10:00 Uhr schrieb Ann &lt;<a href="mailto:ann@x.com">ann@x.com</a>&gt;:<br></div><blockquote class="gmail_quote">Mittag?</blockquote></div>`,
			wantInside: "Am Di., 3. März 2026 um 10:00 Uhr schrieb Ann", wantOutside: "Passt. -- Bob Firma GmbH",
		},
		{
			name:       "apple mail",
			html:       `<html><body><div>Yes!</div><div><br><blockquote type="cite"><div>On 3. Mar 2026, at 10:00, Ann &lt;ann@x.com&gt; wrote:</div><br><div><div>Lunch?</div></div></blockquote></div></body></html>`,
			wantInside: "On 3. Mar 2026, at 10:00, Ann <ann@x.com> wrote: Lunch?", wantOutside: "Yes!",
		},
		{
			name:       "apple mail header outside the blockquote (de)",
			html:       `<div>Ja.</div><div><br><div>Am 03.03.2026 um 10:00 schrieb Ann &lt;ann@x.com&gt;:</div><br><blockquote type="cite"><div>Mittag?</div></blockquote></div>`,
			wantInside: "Am 03.03.2026 um 10:00 schrieb Ann <ann@x.com>: Mittag?", wantOutside: "Ja.",
		},
		{
			name:       "thunderbird",
			html:       `<p>Fine by me.</p><div class="moz-cite-prefix">On 03.03.26 10:00, Ann wrote:<br></div><blockquote type="cite" cite="mid:x@y"><p>Lunch?</p></blockquote>`,
			wantInside: "On 03.03.26 10:00, Ann wrote: Lunch?", wantOutside: "Fine by me.",
		},
		{
			name:       "thunderbird german, older form",
			html:       `<p>Gut.</p><div class="moz-cite-prefix">Ann &lt;ann@x.com&gt; schrieb am 03.03.2026 um 10:00:<br></div><blockquote type="cite"><p>Mittag?</p></blockquote>`,
			wantInside: "Ann <ann@x.com> schrieb am 03.03.2026 um 10:00: Mittag?", wantOutside: "Gut.",
		},
		{
			name:       "outlook web",
			html:       `<div>Done.</div><div id="appendonsend"></div><hr style="display:inline-block;width:98%"><div id="divRplyFwdMsg" dir="ltr"><font face="Calibri"><b>From:</b> Ann &lt;ann@x.com&gt;<br><b>Sent:</b> Tuesday, March 3, 2026 10:00<br><b>Subject:</b> Report</font></div><div>Please send the report.</div>`,
			wantInside: "From: Ann <ann@x.com> Sent: Tuesday", wantOutside: "Done.",
		},
		{
			name:       "outlook desktop german",
			html:       `<div class="WordSection1"><p class="MsoNormal">Erledigt.</p><p class="MsoNormal">&nbsp;</p><div style="border:none;border-top:solid #E1E1E1 1.0pt;padding:3.0pt 0cm 0cm 0cm"><p class="MsoNormal"><b>Von:</b> Ann &lt;ann@x.com&gt; <br><b>Gesendet:</b> Dienstag, 3. März 2026 10:00<br><b>An:</b> Bob<br><b>Betreff:</b> Bericht</p></div><p class="MsoNormal">Bitte den Bericht schicken.</p></div>`,
			wantInside: "Von: Ann <ann@x.com> Gesendet:", wantOutside: "Erledigt.",
		},
		{
			name:       "original message separator (de)",
			html:       `<div>Siehe unten.</div><div>-----Ursprüngliche Nachricht-----<br>Von: Ann<br>Gesendet: Dienstag</div><div>Alter Text</div>`,
			wantInside: "-----Ursprüngliche Nachricht----- Von: Ann Gesendet: Dienstag Alter Text", wantOutside: "Siehe unten.",
		},
		{
			name:       "forward with a note",
			html:       `<div>FYI</div><br><div class="gmail_quote"><div class="gmail_attr">---------- Forwarded message ---------<br>From: Ann</div><div>Body</div></div>`,
			wantInside: "---------- Forwarded message --------- From: Ann Body", wantOutside: "FYI",
		},
		{
			name:        "forward without a note is not folded",
			html:        `<div class="gmail_quote"><div class="gmail_attr">---------- Forwarded message ---------<br>From: Ann</div><div>Body</div></div>`,
			wantOutside: "---------- Forwarded message --------- From: Ann Body",
		},
		{
			name:        "interleaved answers are not folded",
			html:        `<div>On Tue, Mar 3, 2026 at 10:00 AM Ann &lt;ann@x.com&gt; wrote:</div><blockquote type="cite">Q1?</blockquote><div>A1.</div><blockquote type="cite">Q2?</blockquote><div>A2.</div>`,
			wantOutside: "On Tue, Mar 3, 2026 at 10:00 AM Ann <ann@x.com> wrote: Q1? A1. Q2? A2.",
		},
		{
			name:        "a signature alone is not folded",
			html:        `<div>Hi</div><div class="gmail_signature">-- <br>Bob</div>`,
			wantOutside: "Hi -- Bob",
		},
		{
			name:        "prose that mentions writing is not a header",
			html:        `<div>Hi</div><div>My friend wrote:</div><div>more text</div>`,
			wantOutside: "Hi My friend wrote: more text",
		},
		{
			name: "text body as html",
			html: `<div dir="auto" style="white-space:pre-wrap">Thanks!

On Tue, Mar 3, 2026 at 10:00 AM Ann &lt;ann@x.com&gt; wrote:
&gt; Lunch?
&gt; Ann</div>`,
			wantInside: "On Tue, Mar 3, 2026 at 10:00 AM Ann <ann@x.com> wrote: > Lunch? > Ann", wantOutside: "Thanks!",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := HTML(c.html, testOpts(false))
			assertSafe(t, c.name, res.HTML)
			in, marks, out := quoted(t, res.HTML)
			if c.wantInside == "" {
				if marks != 0 {
					t.Fatalf("folded %q: %s", in, res.HTML)
				}
			} else {
				if marks != 1 {
					t.Fatalf("%d marks: %s", marks, res.HTML)
				}
				if !strings.HasPrefix(in, c.wantInside) {
					t.Errorf("inside %q, want prefix %q\n%s", in, c.wantInside, res.HTML)
				}
			}
			if out != c.wantOutside {
				t.Errorf("outside %q, want %q\n%s", out, c.wantOutside, res.HTML)
			}
		})
	}
}

func TestQuoteMarkCannotBeForged(t *testing.T) {
	res := HTML(`<div data-quote="x">Hi</div><a href="https://evil.example" data-host="bank.de" data-mismatch="">x</a>`, testOpts(false))
	if strings.Contains(res.HTML, "data-quote") || strings.Contains(res.HTML, "bank.de") || strings.Contains(res.HTML, `data-mismatch`) {
		t.Errorf("mail's own marks kept: %s", res.HTML)
	}
	if !strings.Contains(res.HTML, `data-host="evil.example"`) {
		t.Errorf("host: %s", res.HTML)
	}
}

func TestQuoteLine(t *testing.T) {
	cases := []struct {
		name string
		text string
		want int
	}{
		{"none", "Hello\nBye", -1},
		{"gmail en", "Sounds good.\n\nOn Tue, Mar 3, 2026 at 10:00 AM Ann <ann@x.com> wrote:\n\n> Lunch?\n> Ann", 2},
		{"wrapped header", "Ok\n\nOn Tue, Mar 3, 2026 at 10:00 AM Ann Example <\nann@x.com> wrote:\n> Lunch?", 2},
		{"german apple", "Ja.\n\nAm 03.03.2026 um 10:00 schrieb Ann <ann@x.com>:\n\n> Mittag?", 2},
		{"german long date", "Ja.\nAm 3. März 2026 um 10:00 schrieb X <x@y>:\n> a", 1},
		{"thunderbird german older", "Gut.\n\nAnn schrieb am 03.03.2026 um 10:00:\n> Mittag?", 2},
		{"outlook separator", "Done.\n\n-----Original Message-----\nFrom: Ann\nSent: Tuesday\nSubject: x\n\nPlease do", 2},
		{"outlook german", "Erledigt.\n\n-----Ursprüngliche Nachricht-----\nVon: Ann\nGesendet: Dienstag\n\nBitte", 2},
		{"outlook underscores", "Done.\n________________________________\nFrom: Ann <ann@x.com>\nSent: Tuesday\nTo: Bob\n\nOld", 1},
		{"outlook from block", "Done.\n\nVon: Ann <ann@x.com>\nGesendet: Dienstag, 3. März 2026 10:00\nAn: Bob\nBetreff: x\n\nAlt", 2},
		{"bare quote run", "I agree.\n\n> earlier text\n> more", 2},
		{"interleaved", "> q1\na1\n> q2\na2", -1},
		{"interleaved then trailing", "> q1\na1\n\n> q2\n> q3", 3},
		{"forward without note", "---------- Forwarded message ---------\nFrom: Ann\n\nBody", -1},
		{"forward with note", "FYI\n\n---------- Forwarded message ---------\nFrom: Ann\n\nBody", 2},
		{"only quote", "> all\n> quoted", -1},
		{"signature not folded", "Hi\n\n-- \nBob\nFirma", -1},
		{"signature before quote", "Hi\n-- \nBob\n\nOn Mon, 2 Mar 2026, Ann <a@x.com> wrote:\n> q", 4},
		{"wrote header without quoted lines", "Hi\nOn Mon, 2 Mar 2026, Ann <a@x.com> wrote:\nnot quoted", -1},
		{"crlf", "Ok\r\n\r\nOn Mon, 2 Mar 2026, Ann <a@x.com> wrote:\r\n> q", 2},
	}
	for _, c := range cases {
		if got := QuoteLine(c.text); got != c.want {
			t.Errorf("%s: QuoteLine = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestLinkHostAndMismatch(t *testing.T) {
	cases := []struct {
		name, html     string
		host, mismatch string // "" mismatch = no attribute
		noHost         bool
	}{
		{name: "plain", html: `<a href="https://www.Example.com/a">Example</a>`, host: "www.example.com"},
		{name: "port kept", html: `<a href="http://example.com:8080/">x</a>`, host: "example.com:8080"},
		{name: "default port dropped", html: `<a href="https://example.com:443/">x</a>`, host: "example.com"},
		{name: "punycode kept", html: `<a href="https://xn--pypal-4ve.com/login">PayPal</a>`, host: "xn--pypal-4ve.com"},
		{name: "unicode host shown as punycode", html: `<a href="https://pаypal.com/login">PayPal</a>`, host: "xn--pypal-4ve.com"},
		{name: "mismatch domain text", html: `<a href="https://evil.example.net/x">paypal.com</a>`, host: "evil.example.net", mismatch: "paypal.com"},
		{name: "mismatch url text", html: `<a href="https://login.evil.de">https://bank.de/login</a>`, host: "login.evil.de", mismatch: "bank.de"},
		{name: "www text", html: `<a href="https://x.com.evil.io">www.x.de</a>`, host: "x.com.evil.io", mismatch: "www.x.de"},
		{name: "same registrable domain", html: `<a href="https://click.mail.paypal.com/t">www.paypal.com</a>`, host: "click.mail.paypal.com"},
		{name: "subdomain of a public suffix", html: `<a href="https://shop.example.co.uk/">example.co.uk</a>`, host: "shop.example.co.uk"},
		{name: "punycode text vs unicode href", html: `<a href="https://pаypal.com/">xn--pypal-4ve.com</a>`, host: "xn--pypal-4ve.com"},
		{name: "homograph text", html: `<a href="https://paypal.com/">pаypal.com</a>`, host: "paypal.com", mismatch: "pаypal.com"},
		{name: "words", html: `<a href="https://evil.example">Click here</a>`, host: "evil.example"},
		{name: "file name is not a domain", html: `<a href="https://evil.example">report.pdf</a>`, host: "evil.example"},
		{name: "mailto has no host", html: `<a href="mailto:a@b.de">a@b.de</a>`, noHost: true},
	}
	for _, c := range cases {
		res := HTML(c.html, testOpts(false))
		doc, _ := html.Parse(strings.NewReader(res.HTML))
		var a *html.Node
		var find func(*html.Node)
		find = func(n *html.Node) {
			if n.Type == html.ElementNode && n.Data == "a" && a == nil {
				a = n
			}
			for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
				find(ch)
			}
		}
		find(doc)
		if a == nil {
			t.Errorf("%s: no link in %s", c.name, res.HTML)
			continue
		}
		host, mm := attr(a, "data-host"), attr(a, "data-mismatch")
		if c.noHost {
			if host != "" {
				t.Errorf("%s: data-host %q", c.name, host)
			}
			continue
		}
		if host != c.host || mm != c.mismatch {
			t.Errorf("%s: host %q mismatch %q, want %q %q (%s)", c.name, host, mm, c.host, c.mismatch, res.HTML)
		}
	}
}
