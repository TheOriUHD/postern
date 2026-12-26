package sanitize

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func testOpts(remote bool) Options {
	return Options{
		Remote:   remote,
		ProxyURL: func(u string) string { return "/api/v1/proxy/image?url=" + url.QueryEscape(u) + "&sig=x" },
		CIDURL: func(cid string) (string, bool) {
			if cid == "logo@x" {
				return "/api/v1/attachments/att_1", true
			}
			return "", false
		},
	}
}

var (
	onAttrRe     = regexp.MustCompile(`(?i)\son[a-z]+\s*=`)
	badSchemeRe  = regexp.MustCompile(`(?i)(javascript|vbscript|livescript)\s*:|data\s*:\s*text|data:application`)
	badTagRe     = regexp.MustCompile(`(?i)<\s*/?\s*(script|iframe|object|embed|form|meta|base|link|svg|math|frame|frameset|applet|input|button|textarea|select|noscript|template|xmp|plaintext)\b`)
	badCSSRe     = regexp.MustCompile(`(?i)expression\s*\(|behavior|binding|@import|position\s*:\s*(fixed|absolute|sticky)`)
	remoteSrcRe  = regexp.MustCompile(`(?i)(src|background)\s*=\s*["']?\s*(https?:)?//`)
	remoteCSSURL = regexp.MustCompile(`(?i)url\(\s*["']?\s*(https?:)?//`)
)

// assertSafe parses the output again and checks every element/attribute.
func assertSafe(t *testing.T, name, out string) {
	t.Helper()
	if onAttrRe.MatchString(out) {
		t.Errorf("%s: event handler survived: %s", name, out)
	}
	if badSchemeRe.MatchString(out) {
		t.Errorf("%s: dangerous scheme survived: %s", name, out)
	}
	if badTagRe.MatchString(out) {
		t.Errorf("%s: dangerous tag survived: %s", name, out)
	}
	if badCSSRe.MatchString(out) {
		t.Errorf("%s: dangerous css survived: %s", name, out)
	}
	if remoteSrcRe.MatchString(out) || remoteCSSURL.MatchString(out) {
		t.Errorf("%s: direct remote reference survived: %s", name, out)
	}
	// Structural check on the re-parsed output.
	doc, err := html.Parse(strings.NewReader(out))
	if err != nil {
		t.Fatalf("%s: reparse: %v", name, err)
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "iframe", "object", "embed", "form", "meta", "base", "link", "svg", "math", "frame", "applet", "input", "button":
				t.Errorf("%s: element <%s> in output: %s", name, n.Data, out)
			}
			for _, a := range n.Attr {
				k := strings.ToLower(a.Key)
				if strings.HasPrefix(k, "on") || a.Namespace != "" || k == "srcdoc" || k == "formaction" {
					t.Errorf("%s: attribute %s in output: %s", name, a.Key, out)
				}
				if k == "href" || k == "src" || k == "background" {
					v := strings.ToLower(strings.TrimSpace(a.Val))
					ok := strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") ||
						strings.HasPrefix(v, "mailto:") || strings.HasPrefix(v, "tel:") ||
						strings.HasPrefix(v, "/api/v1/") || strings.HasPrefix(v, "data:image/")
					if k != "href" && (strings.HasPrefix(v, "http") || strings.HasPrefix(v, "mailto") || strings.HasPrefix(v, "tel")) {
						ok = false
					}
					if !ok {
						t.Errorf("%s: unsafe %s=%q", name, k, a.Val)
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
}

func TestXSSCorpus(t *testing.T) {
	corpus := []string{
		`<script>alert(1)</script>`,
		`<SCRIPT SRC=http://xss.example/xss.js></SCRIPT>`,
		`<img src=x onerror=alert(1)>`,
		`<IMG SRC="javascript:alert('XSS');">`,
		`<IMG SRC=JaVaScRiPt:alert('XSS')>`,
		`<a href="JaVaScRiPt:alert(1)">x</a>`,
		`<a href="  javascript:alert(1)">x</a>`,
		`<a href="java&#x09;script:alert(1)">x</a>`,
		`<a href="jav&#x0A;ascript:alert(1)">x</a>`,
		`<a href="&#106;&#97;&#118;&#97;&#115;&#99;&#114;&#105;&#112;&#116;&#58;alert(1)">x</a>`,
		`<a href="&#x6A;&#x61;&#x76;&#x61;&#x73;&#x63;&#x72;&#x69;&#x70;&#x74;&#x3A;alert(1)">x</a>`,
		`<a href="&#0000106&#0000097&#0000118&#0000097&#0000115&#0000099&#0000114&#0000105&#0000112&#0000116&#0000058alert(1)">x</a>`,
		"<a href=\"\x01javascript:alert(1)\">x</a>",
		`<a href="vbscript:msgbox(1)">x</a>`,
		`<a href="data:text/html;base64,PHNjcmlwdD5hbGVydCgxKTwvc2NyaXB0Pg==">x</a>`,
		`<a href=javascript:alert(1)>unquoted</a>`,
		`<svg onload=alert(1)>`,
		`<svg><script>alert(1)</script></svg>`,
		`<svg><a xlink:href="javascript:alert(1)"><text x="20" y="20">XSS</text></a></svg>`,
		`<math><mtext><table><mglyph><style><img src=x onerror=alert(1)>`,
		`<math href="javascript:alert(1)">CLICK</math>`,
		`<body onload=alert(1)>`,
		`<iframe src="javascript:alert(1)"></iframe>`,
		`<iframe srcdoc="<script>alert(1)</script>"></iframe>`,
		`<object data="javascript:alert(1)"></object>`,
		`<embed src="javascript:alert(1)">`,
		`<form action="javascript:alert(1)"><input type=submit></form>`,
		`<button formaction="javascript:alert(1)">x</button>`,
		`<meta http-equiv="refresh" content="0;url=javascript:alert(1)">`,
		`<base href="javascript:alert(1)//">`,
		`<link rel="stylesheet" href="javascript:alert(1)">`,
		`<style>@import 'http://evil.example/x.css';</style>`,
		`<style>body{background:url("javascript:alert(1)")}</style>`,
		`<style>p{behavior:url(x.htc)}</style>`,
		`<style>p{-moz-binding:url(http://evil/x.xml#xss)}</style>`,
		`<div style="width: expression(alert(1))">x</div>`,
		`<div style="width: expr/**/ession(alert(1))">x</div>`,
		`<div style="background:url(javascript:alert(1))">x</div>`,
		`<div style="background-image: url(&quot;javascript:alert(1)&quot;)">x</div>`,
		`<div style="background:\75 rl(\6a avascript:alert(1))">x</div>`,
		`<div style="x:\65 xpression(alert(1))">x</div>`,
		`<div style="width:\65 xpression(alert(1))">x</div>`,
		`<div style="position:fixed;top:0;left:0;width:100%">overlay</div>`,
		`<div style="position: ABSOLUTE">overlay</div>`,
		`<!--<img src="--><img src=x onerror=alert(1)//">`,
		`<![CDATA[<img src=x onerror=alert(1)>]]>`,
		`<noscript><p title="</noscript><img src=x onerror=alert(1)>"></noscript>`,
		`<template><img src=x onerror=alert(1)></template>`,
		`<div><b><i>unclosed <img src=x onerror=alert(1)`,
		`<<SCRIPT>alert("XSS");//<</SCRIPT>`,
		`<IMG """><SCRIPT>alert("XSS")</SCRIPT>">`,
		`<IMG SRC=" &#14;  javascript:alert('XSS');">`,
		`<TABLE BACKGROUND="javascript:alert('XSS')"><TD BACKGROUND="javascript:alert('XSS')">x</TD></TABLE>`,
		`<DIV STYLE="background-image:\0075\0072\006C\0028'\006a\0061\0076\0061\0073\0063\0072\0069\0070\0074\003a\0061\006c\0065\0072\0074\0028.1027\0058.1053\0053\0027\0029'\0029">`,
		`<img src="data:text/html,<script>alert(1)</script>">`,
		`<img srcset="javascript:alert(1) 1x">`,
		`<video><source onerror="alert(1)"></video>`,
		`<details open ontoggle=alert(1)>`,
		`<a href="#" onclick="alert(1)">x</a>`,
		`<xmp><img src=x onerror=alert(1)></xmp>`,
		`<style></style><img src=x onerror=alert(1)>`,
		`<style>a{color:red}</style ><script>alert(1)</script>`,
		`<style>a{color:red}<\/style><script>alert(1)</script></style>`,
		`<p style="color: red; background: url(//evil.example/x.png)">x</p>`,
		`<a href="//evil.example/path">protocol relative</a>`,
		`<img src="http://evil.example/x.png" style="width:300px">`,
		`<isindex type=image src=1 onerror=alert(1)>`,
		`<marquee onstart=alert(1)>x</marquee>`,
		`<div style="--x: url(http://evil/);background:var(--x)">x</div>`,
	}
	for i, in := range corpus {
		for _, remote := range []bool{false, true} {
			res := HTML(in, testOpts(remote))
			assertSafe(t, "case "+strconv.Itoa(i)+": "+in, res.HTML)
		}
	}
	if len(corpus) < 40 {
		t.Fatalf("corpus too small: %d", len(corpus))
	}
}

func TestFormattingKept(t *testing.T) {
	in := `<html><head><style>.big{font-size:20px}</style></head><body bgcolor="#ffffff">
	<table width="600" cellpadding="4" border="0"><tr><td align="center" style="color:#333;font-family:Arial">Hi <b>there</b></td></tr></table>
	<ul><li>one</li></ul><blockquote>quoted</blockquote><p class="big">x</p></body></html>`
	res := HTML(in, testOpts(false))
	for _, want := range []string{`<table width="600" cellpadding="4" border="0">`, `align="center"`, `color:#333`, `font-family:Arial`, `<b>there</b>`, `<li>one</li>`, `<blockquote>`, `class="big"`, `<style>.big{font-size: 20px}</style>`, `bgcolor="#ffffff"`} {
		if !strings.Contains(strings.ReplaceAll(res.HTML, ": ", ":"), strings.ReplaceAll(want, ": ", ":")) {
			t.Errorf("missing %q in %s", want, res.HTML)
		}
	}
	if res.RemoteContent != "none" {
		t.Errorf("remote=%s", res.RemoteContent)
	}
}

func TestCIDRewrite(t *testing.T) {
	res := HTML(`<img src="cid:logo@x" alt="logo"><img src="cid:missing@x"><td background="cid:logo@x">t</td>`, testOpts(false))
	if !strings.Contains(res.HTML, `src="/api/v1/attachments/att_1"`) {
		t.Errorf("cid not rewritten: %s", res.HTML)
	}
	if strings.Contains(res.HTML, "missing") || strings.Count(res.HTML, "<img") != 1 {
		t.Errorf("unknown cid image not dropped: %s", res.HTML)
	}
	if res.RemoteContent != "none" {
		t.Errorf("remote=%s", res.RemoteContent)
	}
	res = HTML(`<div style="background-image:url(cid:logo@x)">x</div>`, testOpts(false))
	if !strings.Contains(res.HTML, `url(&#34;/api/v1/attachments/att_1&#34;)`) && !strings.Contains(res.HTML, `url("/api/v1/attachments/att_1")`) {
		t.Errorf("css cid not rewritten: %s", res.HTML)
	}
}

func TestRemoteImages(t *testing.T) {
	in := `<p>hi</p><img src="https://cdn.example.com/a.png" alt="A" width="200">`
	blocked := HTML(in, testOpts(false))
	if blocked.RemoteContent != "blocked" || strings.Contains(blocked.HTML, "cdn.example.com") {
		t.Errorf("blocked: %+v", blocked)
	}
	if !strings.Contains(blocked.HTML, `alt="A"`) {
		t.Errorf("blocked image should keep alt for layout: %s", blocked.HTML)
	}
	loaded := HTML(in, testOpts(true))
	if loaded.RemoteContent != "loaded" {
		t.Errorf("loaded: %+v", loaded)
	}
	if !strings.Contains(loaded.HTML, `src="/api/v1/proxy/image?url=https%3A%2F%2Fcdn.example.com%2Fa.png&amp;sig=x"`) {
		t.Errorf("not proxied: %s", loaded.HTML)
	}
	// Protocol-relative is remote https.
	pr := HTML(`<img src="//cdn.example.com/b.png" width="50">`, testOpts(true))
	if !strings.Contains(pr.HTML, "https%3A%2F%2Fcdn.example.com%2Fb.png") {
		t.Errorf("protocol relative: %s", pr.HTML)
	}
	// Remote with ProxyURL nil is blocked.
	o := testOpts(true)
	o.ProxyURL = nil
	if r := HTML(in, o); r.RemoteContent != "blocked" || strings.Contains(r.HTML, "cdn.example") {
		t.Errorf("nil proxy: %+v", r)
	}
	// Data images stay.
	d := HTML(`<img src="data:image/png;base64,iVBORw0KGgo=">`, testOpts(false))
	if !strings.Contains(d.HTML, "data:image/png;base64,iVBORw0KGgo=") || d.RemoteContent != "none" {
		t.Errorf("data image: %+v", d)
	}
}

func TestForwardImages(t *testing.T) {
	const in = `<div background="https://cdn.example/bg" style="background:url(https://cdn.example/css)">
		<img src="//cdn.example/banner?a=1&amp;b=2" alt="Banner" data-postern-image="https://forged.example/">
		<img src="http://cdn.example/logo"><img src="https://cdn.example/pixel" width="1" height="1">
		<img src="https://cdn.example/track/open?id=1"><img data-postern-image="https://forged.example/">
		<img src="javascript:alert(1)"><img src="/relative"><img src="https:///no-host"></div>`
	r := HTML(in, Options{ForwardImages: true})
	assertSafe(t, "forward", r.HTML)
	if r.RemoteContent != "blocked" || r.TrackersBlocked != 2 || strings.Contains(r.HTML, " src=") ||
		strings.Count(r.HTML, ForwardImageAttr) != 2 ||
		!strings.Contains(r.HTML, `data-postern-image="https://cdn.example/banner?a=1&amp;b=2"`) ||
		!strings.Contains(r.HTML, `data-postern-image="http://cdn.example/logo"`) {
		t.Fatalf("forward images: %+v", r)
	}
	if ordinary := HTML(in, Options{}); strings.Contains(ordinary.HTML, ForwardImageAttr) {
		t.Errorf("marker outside a forward: %s", ordinary.HTML)
	}
}

func TestTrackers(t *testing.T) {
	in := `<img src="https://cdn.example.com/real.png" width="300" height="100">
	<img src="https://track.example.com/o.gif" width="1" height="1">
	<img src="https://x.example.com/p.gif" style="width:0px;height:0px">
	<img src="https://us1.list-manage.com/track/open.php?u=1">
	<img src="https://u123.ct.sendgrid.net/wf/open?upn=abc">
	<img src="https://hidden.example.com/h.gif" style="display:none">
	<img src="cid:logo@x" width="1" height="1">`
	for _, remote := range []bool{false, true} {
		res := HTML(in, testOpts(remote))
		if res.TrackersBlocked != 5 {
			t.Errorf("remote=%v trackers=%d: %s", remote, res.TrackersBlocked, res.HTML)
		}
		for _, h := range []string{"track.example", "x.example", "list-manage", "sendgrid", "hidden.example"} {
			if strings.Contains(res.HTML, h) {
				t.Errorf("tracker %s kept: %s", h, res.HTML)
			}
		}
		if !strings.Contains(res.HTML, "/api/v1/attachments/att_1") {
			t.Errorf("1x1 cid image is not a tracker: %s", res.HTML)
		}
	}
	if r := HTML(in, testOpts(true)); r.RemoteContent != "loaded" || !strings.Contains(r.HTML, "real.png") {
		t.Errorf("real image should load: %+v", r)
	}
	// Tracker-only remote content: trackers never load, so there is nothing
	// for "Load images" to load and no banner offering it.
	only := `<p>x</p><img src="https://t.example/o.gif" width="1" height="1">
	<div style="background-image:url(https://u1.ct.sendgrid.net/wf/open?x=1)">y</div>`
	if r := HTML(only, testOpts(false)); r.RemoteContent != "none" || r.TrackersBlocked != 2 {
		t.Errorf("tracker only blocked: %+v", r)
	}
	if r := HTML(only, testOpts(true)); r.RemoteContent != "none" || r.TrackersBlocked != 2 {
		t.Errorf("tracker only remote: %+v", r)
	}
	// Trackers next to a real picture: blocked until loaded, then loaded.
	mixed := `<img src="https://cdn.example.com/real.png" width="300" height="100"><img src="https://t.example/o.gif" width="1" height="1">`
	if r := HTML(mixed, testOpts(false)); r.RemoteContent != "blocked" {
		t.Errorf("mixed blocked: %+v", r)
	}
	if r := HTML(mixed, testOpts(true)); r.RemoteContent != "loaded" || r.TrackersBlocked != 1 {
		t.Errorf("mixed loaded: %+v", r)
	}
}

func TestCSSBackgrounds(t *testing.T) {
	in := `<td style="background-image:url('https://cdn.example.com/bg.jpg'); color: red" background="https://cdn.example.com/bg2.jpg">x</td>`
	b := HTML("<table><tr>"+in+"</tr></table>", testOpts(false))
	if strings.Contains(b.HTML, "cdn.example.com") || !strings.Contains(b.HTML, "color: red") || b.RemoteContent != "blocked" {
		t.Errorf("blocked css bg: %+v", b)
	}
	l := HTML("<table><tr>"+in+"</tr></table>", testOpts(true))
	if !strings.Contains(l.HTML, "/api/v1/proxy/image?url=https%3A%2F%2Fcdn.example.com%2Fbg.jpg") ||
		!strings.Contains(l.HTML, `background="/api/v1/proxy/image?url=https%3A%2F%2Fcdn.example.com%2Fbg2.jpg&amp;sig=x"`) || l.RemoteContent != "loaded" {
		t.Errorf("loaded css bg: %+v", l)
	}
	s := HTML(`<style>.h{background:url(https://cdn.example.com/s.png) no-repeat} @media (max-width:600px){.h{width:100% !important}} @font-face{font-family:x;src:url(https://f.example/x.woff)}</style><div class="h">x</div>`, testOpts(true))
	if !strings.Contains(s.HTML, `.h{background: url("/api/v1/proxy/image?url=https%3A%2F%2Fcdn.example.com%2Fs.png&sig=x") no-repeat}`) {
		t.Errorf("style block bg: %s", s.HTML)
	}
	if !strings.Contains(s.HTML, `@media (max-width:600px){.h{width: 100% !important}}`) || strings.Contains(s.HTML, "font-face") || strings.Contains(s.HTML, "f.example") {
		t.Errorf("style block media/font-face: %s", s.HTML)
	}
}

func TestLinks(t *testing.T) {
	res := HTML(`<a href="https://example.com/a" target="_self" rel="opener">Example   site</a>
		<a href="mailto:bob@example.com">mail</a><a href="tel:+123">call</a>
		<a href="//cdn.example.com/x">pr</a><a href="/relative">rel</a><a href="ftp://x">ftp</a>`, testOpts(false))
	if strings.Count(res.HTML, `target="_blank"`) != 4 || strings.Count(res.HTML, `rel="noopener noreferrer"`) != 4 {
		t.Errorf("target/rel: %s", res.HTML)
	}
	if strings.Contains(res.HTML, "_self") || strings.Contains(res.HTML, `"opener"`) || strings.Contains(res.HTML, "/relative") || strings.Contains(res.HTML, "ftp:") {
		t.Errorf("bad link attrs kept: %s", res.HTML)
	}
	want := []Link{
		{"Example site", "https://example.com/a"},
		{"mail", "mailto:bob@example.com"},
		{"call", "tel:+123"},
		{"pr", "https://cdn.example.com/x"},
	}
	if len(res.Links) != len(want) {
		t.Fatalf("links: %+v", res.Links)
	}
	for i := range want {
		if res.Links[i] != want[i] {
			t.Errorf("link %d: %+v want %+v", i, res.Links[i], want[i])
		}
	}
}

func TestPositionAndDangerousCSS(t *testing.T) {
	res := HTML(`<div style="position:fixed; top:0; color:blue">a</div><div style="position: relative">b</div>`, testOpts(false))
	if strings.Contains(res.HTML, "fixed") || !strings.Contains(res.HTML, "color: blue") || !strings.Contains(res.HTML, "position: relative") {
		t.Errorf("position: %s", res.HTML)
	}
	// CSS escapes are decoded and checked; legitimate escaped font names survive.
	res = HTML(`<span style="font-family:'\5FAE\8F6F\96C5\9ED1'">x</span>`, testOpts(false))
	if !strings.Contains(res.HTML, "微软雅黑") {
		t.Errorf("escaped font: %s", res.HTML)
	}
}

func TestPlainAndEmpty(t *testing.T) {
	if r := HTML("", testOpts(false)); r.HTML != "<div></div>" && r.HTML != "" {
		t.Errorf("empty: %q", r.HTML)
	}
	r := HTML("just <text> & stuff", testOpts(false))
	if !strings.Contains(r.HTML, "just") || strings.Contains(r.HTML, "<text>") || r.Links == nil {
		t.Errorf("plain: %+v", r)
	}
}

func TestLocalImages(t *testing.T) {
	in := `<p>Sig</p><img src="/api/v1/uploads/upl_abc" width="120" height="40" alt="Logo"><img src="/api/v1/admin/x"><img src="//evil.test/x.png">`
	res := HTML(in, Options{LocalImage: func(p string) bool { return strings.HasPrefix(p, "/api/v1/uploads/") }})
	if !strings.Contains(res.HTML, `src="/api/v1/uploads/upl_abc"`) || !strings.Contains(res.HTML, `width="120"`) {
		t.Errorf("allowed local image dropped: %s", res.HTML)
	}
	if strings.Contains(res.HTML, "/api/v1/admin") || strings.Contains(res.HTML, "evil.test") {
		t.Errorf("other relative/protocol-relative image kept: %s", res.HTML)
	}
	// Without the option relative images lose their src (mail from outside).
	if res := HTML(in, Options{}); strings.Contains(res.HTML, "/api/v1/uploads") {
		t.Errorf("local image kept without LocalImage: %s", res.HTML)
	}
}

// TestComposeSubsetSurvives: the reading sanitizer keeps every element and
// style of the compose subset (docs/dev/COMPOSE-HTML.md §6.4), so a sent
// message reads back as written. Both sides are canonicalized as §8
// describes; what the sanitizer legitimately adds or rewrites is taken out
// first: the <div> it renders <body> as, target/rel on links, and picture
// URLs (cid: and remote ones map back to themselves here).
func TestComposeSubsetSurvives(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "..", "..", "tests", "compose-html", "*.out.html"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no fixtures in tests/compose-html")
	}
	opt := Options{
		Remote:   true,
		ProxyURL: func(u string) string { return "/proxy?" + u },
		CIDURL:   func(cid string) (string, bool) { return "/cid/" + cid, true },
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".out.html")
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			in := string(b)
			out := HTML(in, opt).HTML
			got, want := canonicalSanitized(t, out), canonicalCompose(t, in)
			if got != want {
				t.Errorf("sanitizer changed the compose subset\n got %s\nwant %s\n raw %s", got, want, out)
			}
		})
	}
}

// canonicalSanitized undoes the sanitizer's own additions, then canonicalizes.
func canonicalSanitized(t *testing.T, h string) string {
	nodes := parseFragment(t, h)
	if len(nodes) == 1 && nodes[0].DataAtom == atom.Div && len(nodes[0].Attr) == 0 {
		var kids []*html.Node
		for c := nodes[0].FirstChild; c != nil; c = c.NextSibling {
			kids = append(kids, c)
		}
		nodes = kids
	}
	var undo func(n *html.Node)
	undo = func(n *html.Node) {
		if n.Type == html.ElementNode {
			var keep []html.Attribute
			for _, a := range n.Attr {
				switch {
				case n.DataAtom == atom.A && (a.Key == "target" || a.Key == "rel" || a.Key == "data-host" || a.Key == "data-mismatch"):
					continue
				case n.DataAtom == atom.Img && a.Key == "src":
					a.Val = strings.TrimPrefix(a.Val, "/proxy?")
					if rest, ok := strings.CutPrefix(a.Val, "/cid/"); ok {
						a.Val = "cid:" + rest
					}
				}
				keep = append(keep, a)
			}
			n.Attr = keep
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			undo(c)
		}
	}
	for _, n := range nodes {
		undo(n)
	}
	return renderCanonical(nodes)
}

func canonicalCompose(t *testing.T, h string) string {
	return renderCanonical(parseFragment(t, h))
}

func parseFragment(t *testing.T, h string) []*html.Node {
	t.Helper()
	ctx := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(h), ctx)
	if err != nil {
		t.Fatal(err)
	}
	return nodes
}

// renderCanonical writes nodes in the §8 canonical form: attributes sorted,
// styles normalized, <strong>/<em> as <b>/<i>, empty <p> as <p><br></p>,
// U+00A0 as &nbsp;, quotes in text unescaped, whitespace containing a line
// break between tags removed outside <pre>.
func renderCanonical(nodes []*html.Node) string {
	var b strings.Builder
	var walk func(n *html.Node, inPre bool)
	walk = func(n *html.Node, inPre bool) {
		switch n.Type {
		case html.TextNode:
			if !inPre && strings.TrimSpace(n.Data) == "" && strings.ContainsAny(n.Data, "\r\n") {
				return
			}
			s := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\u00a0", "&nbsp;").Replace(n.Data)
			b.WriteString(s)
		case html.ElementNode:
			tag := n.Data
			switch tag {
			case "strong":
				tag = "b"
			case "em":
				tag = "i"
			}
			attrs := append([]html.Attribute(nil), n.Attr...)
			sort.Slice(attrs, func(i, j int) bool { return attrs[i].Key < attrs[j].Key })
			b.WriteString("<" + tag)
			for _, a := range attrs {
				v := a.Val
				if a.Key == "style" {
					v = canonicalStyle(v)
				}
				b.WriteString(" " + a.Key + `="` + strings.NewReplacer("&", "&amp;", `"`, "&quot;").Replace(v) + `"`)
			}
			b.WriteString(">")
			if voidElements[tag] {
				return
			}
			if tag == "p" && n.FirstChild == nil {
				b.WriteString("<br>")
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, inPre || tag == "pre")
			}
			b.WriteString("</" + tag + ">")
		}
	}
	for _, n := range nodes {
		walk(n, false)
	}
	return strings.TrimSpace(b.String())
}

var voidElements = map[string]bool{"br": true, "hr": true, "img": true, "wbr": true, "col": true}

func canonicalStyle(s string) string {
	var out []string
	for _, d := range strings.Split(s, ";") {
		k, v, ok := strings.Cut(d, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		v = strings.Join(strings.Fields(strings.ReplaceAll(v, ", ", ",")), " ")
		out = append(out, strings.ToLower(strings.TrimSpace(k))+":"+v)
	}
	return strings.Join(out, ";")
}

// What the Hub adds at send (§5 wrapper, §6 table styles) reads back too.
func TestComposeSendAdditionsSurvive(t *testing.T) {
	in := `<div style="font-family:'Trebuchet MS', sans-serif;font-size:18px"><p>Hi</p>` +
		`<table style="border-collapse:collapse"><tbody><tr><td style="text-align:right;border:1px solid #d0d0d0;padding:4px 8px;vertical-align:top">1</td></tr></tbody></table></div>`
	got := canonicalSanitized(t, HTML(in, Options{}).HTML)
	if want := canonicalCompose(t, in); got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
}
