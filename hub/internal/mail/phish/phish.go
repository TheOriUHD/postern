// Package phish computes user-facing security warnings for received mail:
// display-name spoofing, lookalike sender domains, failed sender
// authentication, replies that go elsewhere, links whose text and target
// disagree, and first-time senders.
package phish

import (
	"fmt"
	"net"
	"net/textproto"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
	"golang.org/x/text/unicode/norm"

	"postern/hub/internal/core"
	"postern/hub/internal/mail/mailapi"
)

// Warning kinds (protocol SecurityWarning.kind).
const (
	KindDisplayNameSpoof = "display_name_spoof"
	KindLookalikeDomain  = "lookalike_domain"
	KindLinkMismatch     = "link_mismatch"
	KindAuthFailed       = "auth_failed"
	KindFirstTimeSender  = "first_time_sender"
	KindReplyToMismatch  = "reply_to_mismatch"
	KindImpersonation    = "impersonation"
	KindDisguisedFile    = "disguised_file"
)

// Link is a hyperlink found in a message body.
type Link struct{ Text, Href string }

// Input is everything Check looks at.
type Input struct {
	From         core.Address
	ReplyTo      []core.Address
	Headers      textproto.MIMEHeader
	KnownDomains []string // lowercase domains of people the user corresponds with
	MyDomains    []string // the user's own mailbox domains
	FirstTime    bool
	Links        []Link
	// ContactEmail: the sender uses the name of a contact who writes from
	// this address (and never from the sender's).
	ContactEmail string
}

// Brands that are commonly impersonated; always used as lookalike targets.
var brandDomains = []string{
	"paypal.com", "apple.com", "google.com", "microsoft.com", "office.com", "amazon.com", "netflix.com", "facebook.com", "instagram.com", "linkedin.com",
	"dropbox.com", "docusign.com", "adobe.com", "chase.com", "wellsfargo.com", "bankofamerica.com",
	"americanexpress.com", "ebay.com", "dhl.com", "fedex.com", "ups.com", "usps.com", "github.com",
	"coinbase.com", "binance.com", "steampowered.com", "spotify.com", "whatsapp.com",
}

// Check returns the warnings for one message (never nil, at most one per kind).
func Check(in Input) []mailapi.SecurityWarning {
	out := []mailapi.SecurityWarning{}
	fromEmail := strings.ToLower(strings.TrimSpace(in.From.Email))
	fromDomain := domainOf(fromEmail)

	if w, ok := displayNameSpoof(in.From.Name, fromEmail, fromDomain); ok {
		out = append(out, w)
	}
	w, similar := lookalike(fromDomain, in.KnownDomains, in.MyDomains)
	if similar {
		out = append(out, w)
	}
	if w, ok := authFailed(in.Headers); ok {
		out = append(out, w)
	}
	if w, ok := replyToMismatch(fromEmail, fromDomain, in.ReplyTo, in.Headers, in.KnownDomains, in.MyDomains); ok {
		out = append(out, w)
	}
	if w, ok := impersonatesBrand(in.From.Name, fromEmail, fromDomain, in.KnownDomains, in.MyDomains); ok && !similar {
		out = append(out, w)
	}
	if w, ok := madeUpDomain(fromDomain, in.FirstTime, in.KnownDomains, in.MyDomains); ok {
		out = append(out, w)
	}
	out = append(out, CheckLinks(in.Links)...)
	if w, ok := impersonation(in.From.Name, fromEmail, in.ContactEmail); ok {
		out = append(out, w)
	}
	if in.FirstTime && fromEmail != "" {
		out = append(out, mailapi.SecurityWarning{
			Kind:    KindFirstTimeSender,
			Message: fmt.Sprintf("This is the first message from %s. Be careful with links and attachments.", fromEmail),
		})
	}
	return out
}

// DisguisedFile is the warning for a program named to look like a document.
func DisguisedFile(name string) mailapi.SecurityWarning {
	return mailapi.SecurityWarning{Kind: KindDisguisedFile,
		Message: fmt.Sprintf("%s is a program, not a document. Don't open it unless you know why it was sent.", name)}
}

func domainOf(email string) string {
	i := strings.LastIndexByte(email, '@')
	if i < 0 {
		return ""
	}
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(email[i+1:])), ".")
}

// registrable returns the eTLD+1 of a host (the host itself for IPs and
// hosts without a known public suffix).
func registrable(host string) string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" {
		return ""
	}
	if net.ParseIP(strings.Trim(host, "[]")) != nil {
		return host
	}
	if ascii, err := idna.ToASCII(host); err == nil {
		host = ascii
	}
	if d, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return d
	}
	return host
}

// hasICANNSuffix reports whether host ends in a real public suffix.
func hasICANNSuffix(host string) bool {
	if ascii, err := idna.ToASCII(strings.ToLower(host)); err == nil {
		host = ascii
	}
	if !strings.Contains(host, ".") {
		return false
	}
	_, icann := publicsuffix.PublicSuffix(host)
	return icann
}

// ─────────────────────────────────────────────────── display name spoof ──

var (
	emailInText  = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@([a-z0-9\-]+\.)+[a-z]{2,}`)
	domainInText = regexp.MustCompile(`(?i)(?:^|[^a-z0-9@.\-])((?:[a-z0-9](?:[a-z0-9\-]*[a-z0-9])?\.)+[a-z]{2,})(?:$|[^a-z0-9\-])`)
)

// companyForms read like a domain but are the end of a company's name:
// "Muster GmbH & Co.KG" (.kg is Kyrgyzstan).
var companyForms = map[string]bool{"co.kg": true, "co.kgaa": true, "co.ohg": true, "u.co": true}

func displayNameSpoof(name, fromEmail, fromDomain string) (mailapi.SecurityWarning, bool) {
	name = strings.TrimSpace(name)
	if name == "" || fromEmail == "" {
		return mailapi.SecurityWarning{}, false
	}
	for _, m := range emailInText.FindAllString(name, -1) {
		addr := strings.ToLower(m)
		if addr != fromEmail {
			return mailapi.SecurityWarning{
				Kind:    KindDisplayNameSpoof,
				Message: fmt.Sprintf("The sender name shows %s, but the message was sent from %s.", addr, fromEmail),
			}, true
		}
	}
	if emailInText.MatchString(name) {
		return mailapi.SecurityWarning{}, false
	}
	fromReg := registrable(fromDomain)
	for _, m := range domainInText.FindAllStringSubmatch(name, -1) {
		d := strings.ToLower(m[1])
		if !hasICANNSuffix(d) || companyForms[d] {
			continue
		}
		if registrable(d) != fromReg {
			return mailapi.SecurityWarning{
				Kind:    KindDisplayNameSpoof,
				Message: fmt.Sprintf("The sender name mentions %s, but the message was sent from %s.", d, fromEmail),
			}, true
		}
	}
	return mailapi.SecurityWarning{}, false
}

// ─────────────────────────────────────────────────────────── lookalike ──

func lookalike(fromDomain string, known, mine []string) (mailapi.SecurityWarning, bool) {
	if fromDomain == "" {
		return mailapi.SecurityWarning{}, false
	}
	fromReg := registrable(fromDomain)
	trusted := map[string]bool{}
	var candidates []string
	for _, d := range append(append(append([]string{}, mine...), known...), brandDomains...) {
		r := registrable(strings.ToLower(strings.TrimSpace(d)))
		if r == "" || trusted[r] {
			continue
		}
		trusted[r] = true
		candidates = append(candidates, r)
	}
	// Mail from a known or own organisation, a brand itself or a big
	// freemail provider is never a lookalike.
	if trusted[fromReg] || freemail[fromReg] {
		return mailapi.SecurityWarning{}, false
	}

	fromUnicode := toUnicode(fromReg)
	fromSkel := skeleton(fromUnicode)
	fullUnicode := toUnicode(fromDomain)
	for _, c := range candidates {
		cu := toUnicode(c)
		similar := false
		switch {
		case fromSkel == skeleton(cu):
			similar = true
		case !freemail[c] && len(cu) >= 6 && len(fromUnicode) >= 6 && damerauLevenshtein(fromUnicode, cu) <= 1:
			similar = true
		case embeds(fullUnicode, cu):
			similar = true
		}
		if similar {
			return mailapi.SecurityWarning{
				Kind:    KindLookalikeDomain,
				Message: fmt.Sprintf("The sender's domain %s looks similar to %s.", fromDomain, c),
			}, true
		}
	}
	return mailapi.SecurityWarning{}, false
}

// freemail providers: legitimately similar to each other (mail.com vs
// gmail.com), so they are only compared by confusable skeleton.
var freemail = map[string]bool{
	"gmail.com": true, "googlemail.com": true, "yahoo.com": true, "ymail.com": true, "outlook.com": true,
	"hotmail.com": true, "live.com": true, "msn.com": true, "icloud.com": true, "me.com": true, "mac.com": true,
	"aol.com": true, "mail.com": true, "email.com": true, "gmx.de": true, "gmx.net": true, "gmx.com": true,
	"web.de": true, "proton.me": true, "protonmail.com": true, "pm.me": true, "fastmail.com": true, "zoho.com": true,
	"yandex.ru": true, "mail.ru": true, "t-online.de": true, "orange.fr": true, "free.fr": true, "qq.com": true,
	"163.com": true, "126.com": true, "posteo.de": true, "mailbox.org": true, "tutanota.com": true,
	// Country variants of the big services.
	"hotmail.de": true, "hotmail.co.uk": true, "hotmail.fr": true, "hotmail.it": true, "hotmail.es": true,
	"outlook.de": true, "outlook.fr": true, "outlook.it": true, "outlook.es": true, "live.de": true, "live.co.uk": true,
	"live.fr": true, "live.nl": true, "yahoo.de": true, "yahoo.co.uk": true, "yahoo.fr": true, "yahoo.it": true,
	"yahoo.es": true, "aol.de": true, "gmx.at": true, "gmx.ch": true, "gmx.fr": true, "mail.de": true,
	"freenet.de": true, "arcor.de": true, "online.de": true, "tutanota.de": true, "tuta.io": true, "proton.ch": true,
}

func toUnicode(d string) string {
	if u, err := idna.ToUnicode(d); err == nil {
		return strings.ToLower(u)
	}
	return strings.ToLower(d)
}

// embeds reports whether a candidate domain appears as a whole label
// sequence inside host ("paypal.com-secure.xyz", "paypal.com.evil.net").
func embeds(host, cand string) bool {
	for i := 0; ; {
		j := strings.Index(host[i:], cand)
		if j < 0 {
			return false
		}
		start := i + j
		end := start + len(cand)
		okStart := start == 0 || host[start-1] == '.' || host[start-1] == '-'
		okEnd := end < len(host) && (host[end] == '.' || host[end] == '-')
		if okStart && okEnd {
			return true
		}
		i = start + 1
		if i >= len(host) {
			return false
		}
	}
}

// confusables maps visually similar characters to their Latin skeleton.
var confusables = map[rune]string{
	'а': "a", 'е': "e", 'о': "o", 'р': "p", 'с': "c", 'у': "y", 'х': "x", 'і': "i", 'ј': "j",
	'ԁ': "d", 'ɡ': "g", 'ӏ': "l", 'һ': "h", 'ѕ': "s", 'ԛ': "q", 'ԝ': "w", 'к': "k", 'м': "m",
	'т': "t", 'в': "b", 'н': "h", 'ь': "b", 'ү': "y", 'ո': "n", 'ս': "u", 'օ': "o",
	'ο': "o", 'α': "a", 'ν': "v", 'ρ': "p", 'ι': "i", 'κ': "k", 'τ': "t", 'υ': "u", 'χ': "x",
	'ε': "e", 'η': "n", 'μ': "u", 'ω': "w",
	'ı': "i", 'ł': "l", 'ø': "o", 'đ': "d", 'ħ': "h",
	'0': "o", '1': "l", '3': "e", '5': "s", '|': "l", 'ǀ': "l",
}

// skeleton normalizes a domain for confusable comparison.
func skeleton(s string) string {
	s = norm.NFKD.String(strings.ToLower(s))
	var b strings.Builder
	for _, r := range s {
		if unicode.Is(unicode.Mn, r) { // strip combining accents
			continue
		}
		if m, ok := confusables[r]; ok {
			b.WriteString(m)
			continue
		}
		b.WriteRune(r)
	}
	out := b.String()
	out = strings.ReplaceAll(out, "rn", "m")
	out = strings.ReplaceAll(out, "vv", "w")
	out = strings.ReplaceAll(out, "cl", "d")
	out = strings.ReplaceAll(out, "i", "l") // I/l confusion after lowercasing
	return out
}

func damerauLevenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	d := make([][]int, la+1)
	for i := range d {
		d[i] = make([]int, lb+1)
		d[i][0] = i
	}
	for j := 0; j <= lb; j++ {
		d[0][j] = j
	}
	for i := 1; i <= la; i++ {
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[la][lb]
}

// ──────────────────────────────────────────────────────── auth results ──

var methodResult = regexp.MustCompile(`(?i)\b(spf|dkim|dmarc)\s*=\s*([a-z]+)`)

func authFailed(h textproto.MIMEHeader) (mailapi.SecurityWarning, bool) {
	if h == nil {
		return mailapi.SecurityWarning{}, false
	}
	res := receiverAuthResults(h)
	if res["dmarc"]["fail"] && !res["dmarc"]["pass"] {
		return mailapi.SecurityWarning{
			Kind:    KindAuthFailed,
			Message: "This message failed sender authentication (DMARC). The sender may be forged.",
		}, true
	}
	spfFail := res["spf"]["fail"] && !res["spf"]["pass"]
	dkimBad := !res["dkim"]["pass"] && (res["dkim"]["fail"] || res["dkim"]["none"] || len(res["dkim"]) == 0)
	if spfFail && dkimBad {
		return mailapi.SecurityWarning{
			Kind:    KindAuthFailed,
			Message: "This message failed sender authentication (SPF and DKIM). The sender may be forged.",
		}, true
	}
	return mailapi.SecurityWarning{}, false
}

// receiverAuthResults returns the SPF, DKIM and DMARC results that the
// receiving provider recorded, per method the set of results it reported.
//
// Only the provider's own Authentication-Results count: the topmost header
// (the last hop adds its header on top) and the headers directly below it
// with the same authserv-id (setups where SPF, DKIM and DMARC each add their
// own header). Anything further down came with the message and may be
// forged by the sender, so a fake "dmarc=pass" can't cancel a real failure.
// For each method the first header that reports it wins.
func receiverAuthResults(h textproto.MIMEHeader) map[string]map[string]bool {
	res := map[string]map[string]bool{"spf": {}, "dkim": {}, "dmarc": {}}
	for _, v := range trustedAuthResults(h) {
		found := map[string]map[string]bool{}
		for _, m := range methodResult.FindAllStringSubmatch(v, -1) {
			method := strings.ToLower(m[1])
			if found[method] == nil {
				found[method] = map[string]bool{}
			}
			found[method][strings.ToLower(m[2])] = true
		}
		for method, results := range found {
			if len(res[method]) == 0 {
				res[method] = results
			}
		}
	}
	// Received-SPF: only the topmost one, and only when the provider's
	// Authentication-Results didn't already say.
	if len(res["spf"]) == 0 {
		if vals := h.Values("Received-Spf"); len(vals) > 0 {
			if f := strings.Fields(strings.ToLower(vals[0])); len(f) > 0 {
				res["spf"][f[0]] = true
			}
		}
	}
	return res
}

// trustedAuthResults returns the topmost Authentication-Results header and
// the ones directly below it that carry the same authserv-id.
func trustedAuthResults(h textproto.MIMEHeader) []string {
	vals := h.Values("Authentication-Results")
	if len(vals) == 0 {
		return nil
	}
	id := authservID(vals[0])
	out := []string{vals[0]}
	for _, v := range vals[1:] {
		if id == "" || authservID(v) != id {
			break
		}
		out = append(out, v)
	}
	return out
}

// authservID returns the authserv-id of an Authentication-Results value:
// the host name before the first ";" (RFC 8601), lowercased.
func authservID(v string) string {
	head, _, _ := strings.Cut(v, ";")
	if f := strings.Fields(strings.ToLower(head)); len(f) > 0 {
		return strings.TrimSuffix(f[0], ".")
	}
	return ""
}

// ───────────────────────────────────────────────────── reply-to mismatch ──

// replyToMismatch warns when replies would go to a different organisation
// than the one the message claims to come from: the classic business email
// compromise, a forged invoice from a supplier whose replies go to the
// attacker's mailbox. Mailing lists and newsletters, people the user already
// writes to, and no-reply senders (contact forms put the visitor in
// Reply-To) don't warn.
func replyToMismatch(fromEmail, fromDomain string, replyTo []core.Address, h textproto.MIMEHeader, known, mine []string) (mailapi.SecurityWarning, bool) {
	if fromDomain == "" || len(replyTo) == 0 || bulk(h) || noReplySender(fromEmail) {
		return mailapi.SecurityWarning{}, false
	}
	trusted := map[string]bool{}
	for _, d := range append(append([]string{}, mine...), known...) {
		if r := registrable(strings.ToLower(strings.TrimSpace(d))); r != "" {
			trusted[r] = true
		}
	}
	fromReg := registrable(fromDomain)
	for _, a := range replyTo {
		addr := strings.ToLower(strings.TrimSpace(a.Email))
		d := domainOf(addr)
		if d == "" || addr == fromEmail {
			continue
		}
		r := registrable(d)
		if r == fromReg || trusted[r] {
			continue
		}
		return mailapi.SecurityWarning{
			Kind:    KindReplyToMismatch,
			Message: fmt.Sprintf("Replies to this message go to %s, not to the sender's address %s.", addr, fromEmail),
		}, true
	}
	return mailapi.SecurityWarning{}, false
}

// bulk reports whether a message is list or newsletter mail, where a
// different Reply-To is normal.
func bulk(h textproto.MIMEHeader) bool {
	if h == nil {
		return false
	}
	if h.Get("List-Id") != "" || h.Get("List-Unsubscribe") != "" || h.Get("List-Post") != "" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(h.Get("Precedence"))) {
	case "bulk", "list", "junk":
		return true
	}
	return false
}

var noReplyLocal = regexp.MustCompile(`^(no-?reply|do-?not-?reply|donotreply|noreply[-+.].*|no-?reply[-+.].*|mailer-daemon|wordpress|forms?|contact-?form)$`)

func noReplySender(email string) bool {
	i := strings.LastIndexByte(email, '@')
	if i <= 0 {
		return false
	}
	return noReplyLocal.MatchString(email[:i])
}

// ─────────────────────────────────────────────────────── link mismatch ──

var urlLikeText = regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?((?:[a-z0-9\p{L}](?:[a-z0-9\p{L}\-]*[a-z0-9\p{L}])?\.)+[a-z\p{L}]{2,})(?::\d+)?(?:[/?#]\S*)?$`)

func linkMismatch(links []Link) (mailapi.SecurityWarning, bool) {
	for _, l := range links {
		href := strings.TrimSpace(l.Href)
		u, err := url.Parse(href)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			continue
		}
		text := strings.TrimSpace(l.Text)
		text = strings.TrimRight(text, ".,;:!)")
		text = strings.TrimLeft(text, "(<")
		text = strings.TrimSuffix(text, ">")
		if text == "" || strings.ContainsAny(text, " \t\n") {
			continue
		}
		lt := strings.ToLower(text)
		if strings.HasPrefix(lt, "mailto:") || strings.HasPrefix(lt, "tel:") || strings.Contains(lt, "@") {
			continue
		}
		m := urlLikeText.FindStringSubmatch(text)
		if m == nil {
			continue
		}
		textHost := strings.ToLower(m[1])
		if !hasICANNSuffix(textHost) {
			continue
		}
		hrefHost := strings.ToLower(u.Hostname())
		if registrable(textHost) != registrable(hrefHost) {
			return mailapi.SecurityWarning{
				Kind:    KindLinkMismatch,
				Message: fmt.Sprintf("A link shows %s but leads to %s.", textHost, hrefHost),
			}, true
		}
	}
	return mailapi.SecurityWarning{}, false
}

// Registrable returns the registrable domain (eTLD+1) of a host or of the
// domain part of an email address.
func Registrable(hostOrEmail string) string {
	if strings.Contains(hostOrEmail, "@") {
		hostOrEmail = domainOf(hostOrEmail)
	}
	return registrable(hostOrEmail)
}

// Freemail reports whether a registrable domain is a public mail service
// where anyone can get an address (gmail.com, outlook.com, gmx.de, ...).
func Freemail(reg string) bool { return freemail[strings.ToLower(reg)] }

// AuthenticatedDomain reports whether the receiving provider's
// Authentication-Results (the topmost header, which the provider adds and
// a sender can't forge) say the mail really comes from reg: DMARC passed
// for that From domain, or a DKIM signature of that domain verified.
func AuthenticatedDomain(h textproto.MIMEHeader, reg string) bool {
	if h == nil || reg == "" {
		return false
	}
	vals := h.Values("Authentication-Results")
	if len(vals) == 0 {
		return false
	}
	v := strings.ToLower(vals[0])
	for _, part := range strings.Split(v, ";") {
		part = strings.TrimSpace(part)
		switch {
		case strings.HasPrefix(part, "dmarc=pass"):
			if d := authProp(part, "header.from"); d != "" && registrable(d) == reg {
				return true
			}
		case strings.HasPrefix(part, "dkim=pass"):
			d := authProp(part, "header.d")
			if d == "" {
				d = strings.TrimPrefix(authProp(part, "header.i"), "@")
				if i := strings.LastIndexByte(d, '@'); i >= 0 {
					d = d[i+1:]
				}
			}
			if d != "" && registrable(d) == reg {
				return true
			}
		}
	}
	return false
}

// authProp returns the value of key=value in one Authentication-Results
// method clause.
func authProp(clause, key string) string {
	for _, f := range strings.Fields(clause) {
		if v, ok := strings.CutPrefix(f, key+"="); ok {
			return strings.Trim(v, `"();,`)
		}
	}
	return ""
}
