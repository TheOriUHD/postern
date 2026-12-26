// Package sanitize turns untrusted HTML mail into a safe fragment for
// rendering in a sandboxed iframe/WebView.
//
// It works in two passes. A tree walk over the x/net/html parse removes
// dangerous elements and attributes, rewrites cid: references to attachment
// URLs and remote resources to the signed image proxy (or removes them),
// drops tracking pixels, sanitizes CSS and collects links. The rendered
// result then goes through a strict bluemonday allow-list policy as a second
// line of defense. <style> blocks are sanitized by our own CSS filter and
// emitted in front of the fragment.
package sanitize

import (
	"bytes"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// ForwardImageAttr holds a remote image URL without giving the draft a loadable src.
const ForwardImageAttr = "data-postern-image"

// Options controls how remote content and cid: references are handled.
type Options struct {
	// Remote: true keeps remote images (rewritten through ProxyURL); false
	// removes them (blocked).
	Remote bool
	// ForwardImages preserves ordinary remote img sources for send only.
	// CSS and background attributes still follow the normal remote policy.
	ForwardImages bool
	// ProxyURL returns the signed proxy URL for an absolute http(s) URL. It
	// should return a relative URL ("/api/v1/proxy/image?...") — CSS url()
	// values are only kept when they are relative or data:image URLs.
	ProxyURL func(remoteURL string) string
	// CIDURL maps a Content-ID (without <>) to an attachment URL; false drops
	// the reference.
	CIDURL func(contentID string) (string, bool)
	// LocalImage reports whether a relative URL (a path on the Hub, such as
	// a signature picture's /api/v1/uploads/<id>) may stay as an <img src>.
	// Nil drops every relative image URL.
	LocalImage func(path string) bool
	// StripLinkTracking removes tracking parameters (utm_*, fbclid, ...)
	// from link targets (AccountSettings.stripLinkTracking).
	StripLinkTracking bool
}

// Link is an <a href> that survived sanitizing (for phishing checks).
type Link struct {
	Text string // visible text, whitespace-collapsed
	Href string // final href
}

// Result is the sanitized fragment plus what was found on the way.
type Result struct {
	HTML string
	// RemoteContent: "none" (no remote references), "blocked" (removed) or
	// "loaded" (rewritten to the proxy).
	RemoteContent   string
	TrackersBlocked int
	// Trackers names the companies behind blocked trackers (unique, in the
	// order found); trackers known only by their shape are not named.
	Trackers []string
	// LinksCleaned counts links whose tracking parameters were removed.
	LinksCleaned int
	Links        []Link
}

type state struct {
	opt      Options
	remote   bool // saw at least one remote reference
	loaded   int  // remote references rewritten to the proxy
	trackers int
	names    []string
	cleaned  int
	links    []Link
	styles   []string
}

// dropElements are removed together with their content.
var dropElements = buildSet(`script style noscript template iframe frame frameset noframes noembed
		object embed applet param select textarea button input option optgroup datalist keygen output
		meta base link title head svg math audio video source track canvas map area xml xmp plaintext
		portal slot dialog picture`)

func buildSet(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

// droppedAttrs never survive (URL-bearing or scriptable attributes).
var droppedAttrs = map[string]bool{
	"srcset": true, "formaction": true, "action": true, "xmlns": true, "poster": true, "dynsrc": true,
	"lowsrc": true, "longdesc": true, "usemap": true, "ping": true, "cite": true, "data": true,
	"codebase": true, "classid": true, "archive": true, "manifest": true, "srcdoc": true, "id": true,
	"name": true, "form": true, "target": true, "rel": true, "http-equiv": true, "content": true,
	"autofocus": true, "contenteditable": true, "draggable": true, "tabindex": true, "accesskey": true,
	"is": true, "slot": true, "nonce": true, "integrity": true, "crossorigin": true, "referrerpolicy": true,
	"loading": true, "decoding": true, "fetchpriority": true, "itemprop": true, "itemscope": true,
}

// ourAttrs are set by the sanitizer only (quote and link marks): the same
// attributes in the mail are dropped.
var ourAttrs = map[string]bool{"data-quote": true, "data-host": true, "data-mismatch": true}

// HTML sanitizes untrusted HTML.
func HTML(input string, opt Options) Result {
	st := &state{opt: opt}
	res := Result{RemoteContent: "none"}
	doc, err := html.Parse(strings.NewReader(input))
	if err != nil {
		res.HTML = ""
		return res
	}
	st.collectStyles(doc)
	body := findBody(doc)
	var buf bytes.Buffer
	if body != nil {
		quotes := findQuoteCands(body)
		st.walk(body)
		markQuote(body, quotes)
		body.Data, body.DataAtom = "div", atom.Div
		body.Attr = st.cleanAttrs(body, body.Attr)
		_ = html.Render(&buf, body)
	}
	out := policy.SanitizeBytes(buf.Bytes())
	var final strings.Builder
	if css := strings.Join(st.styles, ""); css != "" {
		final.WriteString("<style>" + css + "</style>")
	}
	final.Write(out)
	res.HTML = final.String()
	res.TrackersBlocked = st.trackers
	res.Trackers = st.names
	res.LinksCleaned = st.cleaned
	res.Links = st.links
	if res.Links == nil {
		res.Links = []Link{}
	}
	switch {
	case !st.remote:
		res.RemoteContent = "none"
	case opt.Remote && st.loaded > 0:
		res.RemoteContent = "loaded"
	default:
		res.RemoteContent = "blocked"
	}
	return res
}

func findBody(n *html.Node) *html.Node {
	if n.Type == html.ElementNode && n.DataAtom == atom.Body && n.Namespace == "" {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if b := findBody(c); b != nil {
			return b
		}
	}
	return nil
}

// collectStyles sanitizes every HTML <style> element's CSS (head or body).
func (st *state) collectStyles(n *html.Node) {
	if n.Type == html.ElementNode && n.Namespace != "" {
		return // foreign content (svg/math) is dropped entirely
	}
	if n.Type == html.ElementNode && n.DataAtom == atom.Style {
		var css strings.Builder
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.TextNode {
				css.WriteString(c.Data)
			}
		}
		if s := st.cleanStylesheet(css.String()); s != "" {
			st.styles = append(st.styles, s)
		}
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		st.collectStyles(c)
	}
}

func (st *state) walk(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		switch c.Type {
		case html.ElementNode:
			if !st.element(c) {
				n.RemoveChild(c)
			}
		case html.TextNode:
		default: // comments, doctypes, raw nodes
			n.RemoveChild(c)
		}
		c = next
	}
}

// element processes one element in place; false means remove it.
func (st *state) element(n *html.Node) bool {
	name := strings.ToLower(n.Data)
	if n.Namespace != "" || dropElements[name] {
		return false
	}
	if name == "img" && !st.image(n) {
		return false
	}
	n.Attr = st.cleanAttrs(n, n.Attr)
	if name == "a" {
		st.anchor(n)
	}
	st.walk(n)
	return true
}

// cleanAttrs filters and rewrites generic attributes. img src and a href
// have already been handled by image/anchor.
func (st *state) cleanAttrs(n *html.Node, attrs []html.Attribute) []html.Attribute {
	name := strings.ToLower(n.Data)
	out := attrs[:0:0]
	for _, a := range attrs {
		key := strings.ToLower(a.Key)
		if a.Namespace != "" || strings.HasPrefix(key, "on") || droppedAttrs[key] || strings.ContainsAny(key, ":") || ourAttrs[key] {
			continue
		}
		switch key {
		case "style":
			v := st.cleanDeclarations(a.Val)
			if v == "" {
				continue
			}
			a.Val = v
		case "href":
			if name != "a" {
				continue
			}
		case "src":
			if name != "img" {
				continue
			}
		case "background":
			u, ok := st.resourceURL(a.Val)
			if !ok {
				continue
			}
			a.Val = u
		}
		out = append(out, html.Attribute{Key: key, Val: a.Val})
	}
	return out
}

// image rewrites an <img>. false removes the element.
func (st *state) image(n *html.Node) bool {
	removeAttr(n, ForwardImageAttr) // never trust a marker from incoming mail
	src := attr(n, "src")
	if src == "" {
		return true
	}
	norm := normalizeURL(src)
	low := asciiLower(norm)
	if isRemote(low) {
		u := remoteURL(norm)
		if st.isTracker(n, u) {
			// Trackers are removed for good, whatever "Load images" says.
			st.countTracker(norm)
			return false
		}
		if st.opt.ForwardImages {
			removeAttr(n, "src")
			if u != nil {
				st.remote = true
				setAttr(n, ForwardImageAttr, u.String())
			}
			return true
		}
	}
	u, ok := st.resourceURL(src)
	if !ok && st.opt.LocalImage != nil && strings.HasPrefix(norm, "/") && !strings.HasPrefix(norm, "//") && st.opt.LocalImage(norm) {
		u, ok = norm, true
	}
	if ok {
		setAttr(n, "src", u)
	} else {
		if strings.HasPrefix(low, "cid:") {
			return false
		}
		removeAttr(n, "src") // keep alt/size for layout
	}
	return true
}

func (st *state) anchor(n *html.Node) {
	href := attr(n, "href")
	removeAttr(n, "href")
	if href == "" {
		return
	}
	norm := normalizeURL(href)
	low := asciiLower(norm)
	switch {
	case strings.HasPrefix(low, "//"):
		norm = "https:" + norm
	case strings.HasPrefix(low, "http://"), strings.HasPrefix(low, "https://"),
		strings.HasPrefix(low, "mailto:"), strings.HasPrefix(low, "tel:"):
	default:
		return
	}
	u, err := url.Parse(norm)
	if err != nil || ((u.Scheme == "http" || u.Scheme == "https") && u.Host == "") {
		return
	}
	if st.opt.StripLinkTracking {
		if clean, changed := StripTrackingParams(norm); changed {
			norm = clean
			st.cleaned++
		}
	}
	n.Attr = append(n.Attr,
		html.Attribute{Key: "href", Val: norm},
		html.Attribute{Key: "target", Val: "_blank"},
		html.Attribute{Key: "rel", Val: "noopener noreferrer"})
	text := collapseSpace(textContent(n))
	if u.Scheme == "http" || u.Scheme == "https" {
		if host := linkHost(u); host != "" {
			n.Attr = append(n.Attr, html.Attribute{Key: "data-host", Val: host})
			if shown := shownDomain(text); shown != "" && registrable(shown) != registrable(u.Hostname()) {
				n.Attr = append(n.Attr, html.Attribute{Key: "data-mismatch", Val: shown})
			}
		}
	}
	st.links = append(st.links, Link{Text: text, Href: norm})
}

// resourceURL rewrites a resource reference (img src, background
// attribute, CSS url()); ok=false means drop it.
func (st *state) resourceURL(raw string) (string, bool) {
	norm := normalizeURL(raw)
	low := asciiLower(norm)
	switch {
	case strings.HasPrefix(low, "cid:"):
		return st.cidURL(norm)
	case strings.HasPrefix(low, "data:"):
		if dataImageRe.MatchString(norm) {
			return norm, true
		}
		return "", false
	case isRemote(low):
		u := remoteURL(norm)
		if u == nil {
			return "", false
		}
		if trackerHost(u) {
			st.countTracker(norm)
			return "", false
		}
		st.remote = true
		if !st.opt.Remote || st.opt.ProxyURL == nil {
			return "", false
		}
		p := st.opt.ProxyURL(u.String())
		if p == "" {
			return "", false
		}
		st.loaded++
		return p, true
	}
	return "", false
}

func (st *state) cidURL(norm string) (string, bool) {
	if st.opt.CIDURL == nil {
		return "", false
	}
	cid := strings.TrimSpace(norm[len("cid:"):])
	if dec, err := url.PathUnescape(cid); err == nil {
		cid = dec
	}
	cid = strings.TrimSuffix(strings.TrimPrefix(cid, "<"), ">")
	if cid == "" {
		return "", false
	}
	u, ok := st.opt.CIDURL(cid)
	if !ok || u == "" {
		return "", false
	}
	return u, true
}

var dataImageRe = regexp.MustCompile(`(?i)^data:image/(png|gif|jpe?g|webp);base64,[a-z0-9+/=]+$`)

func isRemote(low string) bool {
	return strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "//")
}

func remoteURL(norm string) *url.URL {
	if strings.HasPrefix(norm, "//") {
		norm = "https:" + norm
	}
	u, err := url.Parse(norm)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil
	}
	return u
}

// normalizeURL mimics browser URL preprocessing: strip leading/trailing C0
// controls and spaces, remove tabs and newlines anywhere.
func normalizeURL(s string) string {
	s = strings.TrimFunc(s, func(r rune) bool { return r <= 0x20 })
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, s)
}

// ── tracking pixels ────────────────────────────────────────────────────────

type trackerPattern struct {
	host     string // exact host or parent domain
	path     string // optional case-insensitive path prefix
	contains bool   // host contains `host` anywhere
	name     string // the company, shown to the user
}

var trackerPatterns = []trackerPattern{
	{host: "list-manage.com", path: "/track/", name: "Mailchimp"},
	{host: "sendgrid.net", path: "/wf/open", name: "SendGrid"},
	{host: "sendgrid.net", path: "/trk", name: "SendGrid"},
	{host: "mandrillapp.com", path: "/track/open", name: "Mailchimp"},
	{host: "mailtrack.io", name: "Mailtrack"},
	{host: "mailstat.us", name: "Streak"},
	{host: "mailfoogae.appspot.com", name: "Streak"},
	{host: "t.yesware.com", name: "Yesware"},
	{host: "track.hubspot.com", name: "HubSpot"},
	{host: "sidekickopen", contains: true, name: "HubSpot"},
	{host: "t.signaux.com", name: "HubSpot"},
	{host: "pstmrk.it", path: "/open", name: "Postmark"},
	{host: "cmail19.com", path: "/t/", name: "Campaign Monitor"},
	{host: "cmail20.com", path: "/t/", name: "Campaign Monitor"},
	{host: "createsend1.com", path: "/t/", name: "Campaign Monitor"},
	{host: "exct.net", path: "/open.aspx", name: "Salesforce Marketing Cloud"},
	{host: "google-analytics.com", name: "Google Analytics"},
	{host: "bananatag.com", name: "Bananatag"},
	{host: "getnotify.com", name: "GetNotify"},
	{host: "readnotify.com", name: "ReadNotify"},
	{host: "r.superhuman.com", name: "Superhuman"},
	{host: "emltrk.com", name: "Litmus"},
	{host: "mixmax.com", path: "/api/track", name: "Mixmax"},
}

// trackerSenders names trackers recognised by shape (a 1-px image) or a
// generic open path, by the sending service's host.
var trackerSenders = []struct{ host, name string }{
	{"list-manage.com", "Mailchimp"}, {"mcusercontent.com", "Mailchimp"}, {"mailchimp.com", "Mailchimp"},
	{"mandrillapp.com", "Mailchimp"}, {"sendgrid.net", "SendGrid"}, {"hubspot.com", "HubSpot"},
	{"hubspotemail.net", "HubSpot"}, {"hs-analytics.net", "HubSpot"}, {"klaviyo.com", "Klaviyo"},
	{"klclick.com", "Klaviyo"}, {"mailgun.org", "Mailgun"}, {"mailgun.net", "Mailgun"},
	{"sparkpostmail.com", "SparkPost"}, {"mktomail.com", "Marketo"}, {"mktoweb.com", "Marketo"},
	{"pardot.com", "Pardot"}, {"exacttarget.com", "Salesforce Marketing Cloud"},
	{"exct.net", "Salesforce Marketing Cloud"}, {"braze.com", "Braze"}, {"iterable.com", "Iterable"},
	{"customer.io", "Customer.io"}, {"customeriomail.com", "Customer.io"}, {"intercom-mail.com", "Intercom"},
	{"intercom.io", "Intercom"}, {"sendinblue.com", "Brevo"}, {"brevo.com", "Brevo"}, {"sendibt3.com", "Brevo"},
	{"constantcontact.com", "Constant Contact"}, {"rs6.net", "Constant Contact"}, {"mailerlite.com", "MailerLite"},
	{"convertkit-mail.com", "ConvertKit"}, {"ck.page", "ConvertKit"}, {"substack.com", "Substack"},
	{"amazonses.com", "Amazon SES"}, {"awstrack.me", "Amazon SES"}, {"postmarkapp.com", "Postmark"},
	{"pstmrk.it", "Postmark"}, {"createsend.com", "Campaign Monitor"}, {"activehosted.com", "ActiveCampaign"},
	{"getresponse.com", "GetResponse"}, {"emarsys.net", "Emarsys"}, {"salesforce.com", "Salesforce"},
	{"mailjet.com", "Mailjet"}, {"mjt.lu", "Mailjet"}, {"omnisend.com", "Omnisend"},
	{"beehiiv.com", "beehiiv"}, {"linkedin.com", "LinkedIn"}, {"facebookmail.com", "Facebook"},
}

// trackerName names the company behind a tracker URL, "" when unknown.
func trackerName(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	path := strings.ToLower(u.EscapedPath())
	for _, p := range trackerPatterns {
		match := false
		if p.contains {
			match = strings.Contains(host, p.host)
		} else {
			match = host == p.host || strings.HasSuffix(host, "."+p.host)
		}
		if match && (p.path == "" || strings.HasPrefix(path, p.path)) {
			return p.name
		}
	}
	for _, t := range trackerSenders {
		if host == t.host || strings.HasSuffix(host, "."+t.host) {
			return t.name
		}
	}
	return ""
}

// countTracker counts one blocked tracker and remembers its company.
func (st *state) countTracker(raw string) {
	st.trackers++
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	name := trackerName(raw)
	if name == "" {
		return
	}
	for _, n := range st.names {
		if n == name {
			return
		}
	}
	st.names = append(st.names, name)
}

var trackerPaths = []string{"/track/open", "/wf/open", "/open.aspx", "/email/open", "/tracking/open"}

func trackerHost(u *url.URL) bool {
	host := strings.ToLower(u.Hostname())
	path := strings.ToLower(u.EscapedPath())
	for _, p := range trackerPatterns {
		match := false
		if p.contains {
			match = strings.Contains(host, p.host)
		} else {
			match = host == p.host || strings.HasSuffix(host, "."+p.host)
		}
		if match && (p.path == "" || strings.HasPrefix(path, p.path)) {
			return true
		}
	}
	for _, p := range trackerPaths {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// isTracker reports whether a remote <img> is a tracking pixel: a known
// tracker host, a ≤1px image or a hidden image.
func (st *state) isTracker(n *html.Node, u *url.URL) bool {
	if u != nil && trackerHost(u) {
		return true
	}
	w, wok := pixels(attr(n, "width"))
	h, hok := pixels(attr(n, "height"))
	style := asciiLower(strings.ReplaceAll(stripCSSComments(attr(n, "style")), " ", ""))
	for _, decl := range strings.Split(style, ";") {
		k, v, ok := strings.Cut(decl, ":")
		if !ok {
			continue
		}
		v = strings.TrimSuffix(v, "!important")
		switch k {
		case "width", "max-width":
			if px, ok := pixels(v); ok {
				w, wok = px, true
			}
		case "height", "max-height":
			if px, ok := pixels(v); ok {
				h, hok = px, true
			}
		case "display":
			if v == "none" {
				return true
			}
		case "visibility":
			if v == "hidden" {
				return true
			}
		case "opacity":
			if f, err := strconv.ParseFloat(v, 64); err == nil && f == 0 {
				return true
			}
		}
	}
	switch {
	case wok && hok:
		return w <= 1 && h <= 1
	case wok:
		return w <= 1
	case hok:
		return h <= 1
	}
	return false
}

func pixels(v string) (float64, bool) {
	v = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(asciiLower(v)), "px"))
	if v == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

// ── helpers ────────────────────────────────────────────────────────────────

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Namespace == "" && strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func setAttr(n *html.Node, key, val string) {
	for i, a := range n.Attr {
		if a.Namespace == "" && strings.EqualFold(a.Key, key) {
			n.Attr[i].Val = val
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: val})
}

func removeAttr(n *html.Node, key string) {
	out := n.Attr[:0]
	for _, a := range n.Attr {
		if a.Namespace == "" && strings.EqualFold(a.Key, key) {
			continue
		}
		out = append(out, a)
	}
	n.Attr = out
}

func textContent(n *html.Node) string {
	var b strings.Builder
	var rec func(*html.Node)
	rec = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			rec(c)
		}
	}
	rec(n)
	return b.String()
}

func collapseSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

// ── bluemonday allow-list (second pass) ──────────────────────────────────

var policy = buildPolicy()

func buildPolicy() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements(strings.Fields(`a abbr acronym address article aside b bdi bdo big blockquote br caption
		center cite code col colgroup dd del details dfn div dl dt em figcaption figure font footer
		h1 h2 h3 h4 h5 h6 header hr i img ins kbd label li main mark nav ol p pre q rp rt ruby s samp
		section small span strike strong sub summary sup table tbody td tfoot th thead time tr tt u ul var wbr`)...)
	p.AllowAttrs(strings.Fields(`align valign bgcolor color border cellpadding cellspacing dir lang title alt
		colspan rowspan face size nowrap scope abbr summary start reversed span frame rules clear hspace vspace
		noshade char charoff headers axis compact open`)...).Globally()
	p.AllowAttrs("width", "height").Matching(regexp.MustCompile(`^\s*[0-9]+(\.[0-9]+)?\s*(%|px)?\s*$|^auto$`)).Globally()
	p.AllowAttrs("type").Matching(regexp.MustCompile(`^(?i)(circle|disc|square|a|A|i|I|1)$`)).OnElements("ol", "ul", "li")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^[A-Za-z0-9_\- ]*$`)).Globally()
	p.AllowAttrs("background").Matching(regexp.MustCompile(`(?i)^(/[^/\s"'<>\\()][^\s"'<>\\()]*|data:image/(png|gif|jpe?g|webp);base64,[a-z0-9+/=]+)$`)).Globally()
	p.AllowAttrs("href").OnElements("a")
	p.AllowAttrs("target").Matching(regexp.MustCompile(`^_blank$`)).OnElements("a")
	p.AllowAttrs("rel").Matching(regexp.MustCompile(`^noopener noreferrer$`)).OnElements("a")
	p.AllowAttrs("src", ForwardImageAttr).OnElements("img")
	// Set by the sanitizer only (cleanAttrs drops the mail's own).
	p.AllowAttrs("data-quote").Matching(regexp.MustCompile(`^$`)).Globally()
	p.AllowAttrs("data-host", "data-mismatch").OnElements("a")
	p.AllowURLSchemes("http", "https", "mailto", "tel")
	p.AllowRelativeURLs(true)
	p.AllowDataURIImages()
	props := make([]string, 0, len(allowedProps))
	for k := range allowedProps {
		if k != "position" {
			props = append(props, k)
		}
	}
	p.AllowStyles(props...).MatchingHandler(safeStyleValue).Globally()
	p.AllowStyles("position").MatchingEnum("static", "relative", "inherit", "initial", "unset").Globally()
	return p
}

// safeStyleValue is bluemonday's per-declaration check (value is lowercased
// with unicode removed). The first pass already rewrote url()s; here only
// relative and data:image URLs are accepted.
func safeStyleValue(v string) bool {
	if strings.ContainsAny(v, "\\<>{};") {
		return false
	}
	compact := strings.Join(strings.Fields(v), "")
	for _, t := range bannedValueTokens {
		if strings.Contains(compact, t) {
			return false
		}
	}
	for rest := compact; ; {
		i := strings.Index(rest, "url(")
		if i < 0 {
			break
		}
		arg := strings.Trim(rest[i+4:], `"'`)
		if !(strings.HasPrefix(arg, "/") && !strings.HasPrefix(arg, "//")) && !strings.HasPrefix(arg, "data:image/") {
			return false
		}
		rest = rest[i+4:]
	}
	return true
}
