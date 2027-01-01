package phish

import (
	"fmt"
	"net"
	"net/url"
	"strings"
	"unicode"

	"golang.org/x/net/publicsuffix"

	"postern/hub/internal/core"
	"postern/hub/internal/mail/mailapi"
)

// Checks for the usual mass scam: a well-known company's name on a made-up
// address ("DHL Paket <info@dhl.paket-status.x7kqz2.top>").

// Warning kinds, continued.
const (
	KindBrand            = "brand_impersonation"
	KindSuspiciousDomain = "suspicious_domain"
	KindSuspiciousLink   = "suspicious_link"
)

// brand is a company whose name scammers use.
type brand struct {
	name  string   // as shown to the user
	words []string // lowercase names it goes by
	// labels own their domain under country and classic endings
	// (amazon → amazon.de, amazon.co.uk); domains are the others.
	labels  []string
	domains []string
	// common: the name is also an ordinary word or surname ("Chase", "Apple"):
	// only a sender name made of it and service words counts, never an address.
	common bool
	// regional: many independent members with own .de domains (Sparkasse).
	regional bool
}

var brands = []brand{
	{name: "PayPal", words: []string{"paypal"}, labels: []string{"paypal"}, domains: []string{"paypal.me", "paypal-communication.com", "paypal-exchanges.com", "paypalcorp.com", "paypalobjects.com"}},
	{name: "Amazon", words: []string{"amazon", "amazon prime"}, labels: []string{"amazon", "primevideo", "audible"}, domains: []string{"amazonses.com", "amazonaws.com", "amazon.jobs", "amazon.science", "amzn.to", "a.co", "amazonbusiness.com", "amazonpay.com", "aboutamazon.com", "aboutamazon.de", "amazon.dev"}},
	{name: "DHL", words: []string{"dhl"}, labels: []string{"dhl", "deutschepost", "dpdhl"}, domains: []string{"dhl-news.com", "paket.de", "dhl.group", "dhlparcel.nl", "dhlecommerce.nl", "dhl-express.com"}},
	{name: "Deutsche Post", words: []string{"deutsche post"}, labels: []string{"deutschepost", "dhl", "dpdhl"}, domains: []string{"dhl.group"}},
	{name: "Hermes", words: []string{"hermes paket", "hermes versand", "hermes germany", "myhermes"}, labels: []string{"hermesworld", "myhermes", "hermes-europe", "hermes"}},
	{name: "DPD", words: []string{"dpd"}, labels: []string{"dpd", "dpdgroup"}, domains: []string{"dpd.group"}},
	{name: "GLS", words: []string{"gls"}, labels: []string{"gls", "gls-group", "gls-pakete", "gls-germany", "gls-bank"}, domains: []string{"gls-group.eu"}, common: true},
	{name: "UPS", words: []string{"ups"}, labels: []string{"ups"}, common: true},
	{name: "FedEx", words: []string{"fedex"}, labels: []string{"fedex"}},
	{name: "USPS", words: []string{"usps"}, labels: []string{"usps"}, domains: []string{"usps.gov"}},
	{name: "Apple", words: []string{"apple", "apple id", "app store"}, labels: []string{"apple", "icloud"}, domains: []string{"me.com", "mac.com", "itunes.com"}, common: true},
	{name: "iCloud", words: []string{"icloud"}, labels: []string{"icloud", "apple"}, domains: []string{"me.com", "mac.com"}},
	{name: "Microsoft", words: []string{"microsoft", "office 365", "office365", "microsoft 365", "onedrive"}, labels: []string{"microsoft", "office", "office365", "outlook", "live", "windows", "xbox", "skype", "azure", "hotmail", "linkedin", "github"}, domains: []string{"microsoftonline.com", "sharepointonline.com", "sharepoint.com", "microsoft365.com", "onmicrosoft.com", "msn.com", "microsoftemail.com", "microsoftadvertising.com", "minecraft.net", "mojang.com", "cloud.microsoft", "microsoftrewards.com", "microsoftstore.com", "microsoftonline.net"}},
	{name: "Google", words: []string{"google", "gmail"}, labels: []string{"google", "gmail", "googlemail", "youtube", "android"}, domains: []string{"goo.gl", "g.co", "withgoogle.com", "googleapis.com", "chromium.org", "blog.google"}},
	{name: "Netflix", words: []string{"netflix"}, labels: []string{"netflix"}},
	{name: "Disney+", words: []string{"disney+", "disney plus", "disneyplus"}, labels: []string{"disneyplus", "disney", "disneyonline"}},
	{name: "Spotify", words: []string{"spotify"}, labels: []string{"spotify", "spotifymail"}},
	{name: "Facebook", words: []string{"facebook"}, labels: []string{"facebook", "facebookmail", "meta", "instagram", "fb"}, domains: []string{"metamail.com", "fb.me"}},
	{name: "Instagram", words: []string{"instagram"}, labels: []string{"instagram", "facebook", "facebookmail", "meta"}},
	{name: "WhatsApp", words: []string{"whatsapp"}, labels: []string{"whatsapp", "facebook", "facebookmail", "meta"}, domains: []string{"wa.me"}},
	{name: "LinkedIn", words: []string{"linkedin"}, labels: []string{"linkedin"}, domains: []string{"lnkd.in"}},
	{name: "eBay", words: []string{"ebay"}, labels: []string{"ebay", "ebay-kleinanzeigen", "kleinanzeigen"}, domains: []string{"ebaystatic.com", "ebayinc.com"}},
	{name: "Kleinanzeigen", words: []string{"kleinanzeigen", "ebay kleinanzeigen"}, labels: []string{"kleinanzeigen", "ebay-kleinanzeigen", "ebay"}, common: true},
	{name: "Klarna", words: []string{"klarna"}, labels: []string{"klarna"}},
	{name: "Sparkasse", words: []string{"sparkasse"}, labels: []string{"sparkasse", "haspa", "sskm", "dsgv", "s-payment", "sparkassen-finanzportal"}, regional: true},
	{name: "Volksbank", words: []string{"volksbank", "raiffeisenbank", "vr bank", "vr-bank"}, labels: []string{"volksbank", "vr", "bvr", "atruvia", "raiffeisen", "vrbank"}, regional: true},
	{name: "Commerzbank", words: []string{"commerzbank"}, labels: []string{"commerzbank", "comdirect"}, domains: []string{"commerzbank-kundenservice.de"}},
	{name: "comdirect", words: []string{"comdirect"}, labels: []string{"comdirect", "commerzbank"}},
	{name: "Deutsche Bank", words: []string{"deutsche bank"}, labels: []string{"deutsche-bank", "db", "postbank"}},
	{name: "Postbank", words: []string{"postbank"}, labels: []string{"postbank", "deutsche-bank", "db"}},
	{name: "ING", words: []string{"ing", "ing diba", "ing-diba"}, labels: []string{"ing", "ing-diba"}, common: true},
	{name: "DKB", words: []string{"dkb"}, labels: []string{"dkb"}},
	{name: "N26", words: []string{"n26"}, labels: []string{"n26", "number26"}},
	{name: "TARGOBANK", words: []string{"targobank"}, labels: []string{"targobank"}},
	{name: "Chase", words: []string{"chase", "chase bank", "jpmorgan chase"}, labels: []string{"chase", "jpmorgan", "jpmchase"}, common: true},
	{name: "Wells Fargo", words: []string{"wells fargo", "wellsfargo"}, labels: []string{"wellsfargo"}},
	{name: "Bank of America", words: []string{"bank of america", "bankofamerica"}, labels: []string{"bankofamerica", "bofa"}},
	{name: "American Express", words: []string{"american express", "amex"}, labels: []string{"americanexpress", "aexp", "amex"}},
	{name: "Visa", words: []string{"visa"}, labels: []string{"visa"}, common: true},
	{name: "Mastercard", words: []string{"mastercard"}, labels: []string{"mastercard"}},
	{name: "Telekom", words: []string{"telekom", "deutsche telekom"}, labels: []string{"telekom", "t-online", "t-mobile", "magenta"}, domains: []string{"telekom-dienste.de"}},
	{name: "Vodafone", words: []string{"vodafone"}, labels: []string{"vodafone", "vodafonemail", "kabelmail"}},
	{name: "IONOS", words: []string{"ionos"}, labels: []string{"ionos", "1und1", "1and1"}},
	{name: "STRATO", words: []string{"strato"}, labels: []string{"strato"}, common: true},
	{name: "ELSTER", words: []string{"elster", "finanzamt", "bundeszentralamt für steuern"}, labels: []string{"elster"}, domains: []string{"bund.de", "nrw.de", "bayern.de", "hessen.de", "niedersachsen.de", "sachsen.de", "berlin.de", "hamburg.de", "bremen.de", "rlp.de", "saarland.de", "thueringen.de", "brandenburg.de", "sachsen-anhalt.de", "schleswig-holstein.de", "mv-regierung.de", "bwl.de"}, common: true},
	{name: "DocuSign", words: []string{"docusign"}, labels: []string{"docusign"}},
	{name: "Dropbox", words: []string{"dropbox"}, labels: []string{"dropbox", "dropboxmail"}, domains: []string{"dropboxforum.com"}},
	{name: "Adobe", words: []string{"adobe"}, labels: []string{"adobe", "adobesystems"}, domains: []string{"adobesign.com", "echosign.com"}},
	{name: "Coinbase", words: []string{"coinbase"}, labels: []string{"coinbase"}},
	{name: "Binance", words: []string{"binance"}, labels: []string{"binance"}},
	{name: "MetaMask", words: []string{"metamask"}, labels: []string{"metamask"}, domains: []string{"metamask.io", "consensys.net"}},
	{name: "Ledger", words: []string{"ledger"}, labels: []string{"ledger"}, common: true},
	{name: "Steam", words: []string{"steam", "steam support"}, labels: []string{"steampowered", "steamcommunity", "valvesoftware"}, common: true},
	{name: "Booking.com", words: []string{"booking.com"}, labels: []string{"booking"}},
	{name: "Airbnb", words: []string{"airbnb"}, labels: []string{"airbnb"}},
}

// serviceWords surround a company name without making it someone else's
// ("PayPal Kundenservice", "Ihr DHL Team").
var serviceWords = wordSet(`the your team support service services security sicherheit sicherheitsteam kundenservice kundendienst
	kundenbetreuung kundencenter customer care help center centre id account accounts konto store billing rechnung invoice payment payments
	zahlung bank banking online onlinebanking express paket parcel delivery lieferung versand zustellung sendung tracking status update info
	information notification notifications benachrichtigung mitteilung alert alerts verify verification login team ihr ihre dein deine von
	from no-reply noreply no reply deutschland germany europe gmbh ag inc se co kg group mail message center nachricht prime premium member
	mitglied abo subscription kunden kunde pay wallet global international de com paketzentrum paketshop packstation tan pushtan app
	sicher bezahlen kaufen filiale sicherheitsabteilung abteilung zoll warnung hinweis wichtig dringend aktuell neu new important action required`)

func wordSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

// helpdesks are services where a company's name is legitimately the subdomain.
var helpdesks = map[string]bool{
	"zendesk.com": true, "freshdesk.com": true, "atlassian.net": true, "intercom-mail.com": true, "helpscoutapp.com": true,
	"salesforce.com": true, "force.com": true, "greenhouse.io": true, "lever.co": true, "myworkday.com": true, "smartrecruiters.com": true,
	"slack.com": true, "service-now.com": true, "qualtrics.com": true, "surveymonkey.com": true, "eventbrite.com": true,
}

// rented domains belong to one of the companies but anyone can send from or
// host under them.
var rented = map[string]bool{"onmicrosoft.com": true, "amazonses.com": true, "amazonaws.com": true, "sharepoint.com": true, "googleapis.com": true}

// ownEndings are top-level domains only the company itself can use.
var ownEndings = map[string]bool{"dhl": true, "google": true, "gmail": true, "youtube": true, "android": true, "apple": true, "microsoft": true,
	"office": true, "windows": true, "xbox": true, "skype": true, "azure": true, "hotmail": true, "amazon": true, "audible": true, "netflix": true,
	"fedex": true, "visa": true, "chase": true, "americanexpress": true, "booking": true}

// trustedEnding reports the classic and country endings under which a
// company's own label is taken to be the company's.
func trustedEnding(suffix string) bool {
	last := suffix[strings.LastIndexByte(suffix, '.')+1:]
	switch last {
	case "com", "net", "org", "eu", "gov":
		return true
	case "tk", "ml", "ga", "cf", "gq", "cc", "ws", "su", "pw":
		return false // given away or sold for next to nothing
	}
	return len(last) == 2
}

// owns reports whether a registrable domain belongs to b.
func (b *brand) owns(reg string) bool {
	suffix, icann := publicsuffix.PublicSuffix(reg)
	label := strings.TrimSuffix(strings.TrimSuffix(reg, suffix), ".")
	for _, d := range b.domains {
		if reg == d {
			return true
		}
	}
	if !icann {
		return false // paypal.github.io: anyone can have that
	}
	for _, l := range b.labels {
		if label == l && trustedEnding(suffix) {
			return true
		}
	}
	if b.regional && (suffix == "de" || suffix == "at") {
		for _, part := range []string{"sparkasse", "spk", "ksk", "ssk", "volksbank", "vb", "vr", "rb", "raiffeisen"} {
			if label == part || strings.HasPrefix(label, part) || strings.HasSuffix(label, part) {
				return true
			}
		}
	}
	// Its own top-level domain (mail.google, news.dhl). Not every ending that
	// reads like a name is one: anybody can register .live or .ing.
	for _, l := range b.labels {
		if suffix == l && ownEndings[l] {
			return true
		}
	}
	return false
}

// nameUses reports whether a sender name presents itself as b: the company's
// name first or last ("DHL Paket", "Sicherheitsteam PayPal"), and for names
// that are ordinary words only service words besides it. "Anna via PayPal"
// and "Schuhhaus Müller (eBay)" don't claim to be the company.
func (b *brand) nameUses(name string) bool {
	words := nameWords(name)
	if len(words) == 0 {
		return false
	}
	for _, bw := range b.words {
		want := nameWords(bw)
		n := len(want)
		if n == 0 || n > len(words) {
			continue
		}
		for i := 0; i+n <= len(words); i++ {
			if !equalWords(words[i:i+n], want) {
				continue
			}
			rest := append(append([]string{}, words[:i]...), words[i+n:]...)
			onlyService := true
			for _, w := range rest {
				if !serviceWords[w] && !isNumber(w) {
					onlyService = false
				}
				if w == "via" || w == "über" || w == "through" || w == "durch" || w == "auf" || w == "on" {
					return false
				}
			}
			if onlyService || !b.common && !b.regional && i == 0 && len(rest) <= 2 {
				return true
			}
		}
	}
	return false
}

func nameWords(s string) []string {
	s = skeletonWords(strings.ToLower(s))
	return strings.FieldsFunc(s, func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '+' || r == '.' && strings.Contains(s, "booking.com"))
	})
}

// skeletonWords undoes look-alike letters of other alphabets ("РаyРаl" in
// Cyrillic), leaving digits alone.
func skeletonWords(s string) string {
	var b strings.Builder
	for _, r := range s {
		if m, ok := confusables[r]; ok && !unicode.IsDigit(r) && r != '|' {
			b.WriteString(m)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func equalWords(a, b []string) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func isNumber(w string) bool {
	for _, r := range w {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return w != ""
}

// hostUses reports whether a host name uses b's name as a word of its own
// ("dhl.paket-status.top", "paypal-sicherheit.com", "mypaypalservice.net").
func (b *brand) hostUses(host string) bool {
	if b.common || b.regional && !strings.Contains(host, "sparkasse") {
		return false
	}
	tokens := strings.FieldsFunc(toUnicode(host), func(r rune) bool { return r == '.' || r == '-' || r == '_' })
	if len(tokens) > 1 {
		tokens = tokens[:len(tokens)-1] // the ending
	}
	for _, bw := range b.words {
		w := strings.NewReplacer(" ", "", "-", "", ".com", "", "+", "").Replace(bw)
		if len(w) < 3 {
			continue
		}
		for _, t := range tokens {
			t = skeletonWords(t)
			if t == w {
				return true
			}
			// Glued to a service word: long names only, "amazonas" isn't one.
			if len(w) >= 6 {
				if i := strings.Index(t, w); i >= 0 && gluedService(t[:i]) && gluedService(t[i+len(w):]) {
					return true
				}
			}
		}
	}
	return false
}

func gluedService(s string) bool {
	return s == "" || s == "my" || s == "mein" || isNumber(s) || serviceWords[s]
}

// impersonatesBrand checks the sender's name and address against the
// companies scammers imitate.
func impersonatesBrand(name, fromEmail, fromDomain string, known, mine []string) (mailapi.SecurityWarning, bool) {
	if fromDomain == "" {
		return mailapi.SecurityWarning{}, false
	}
	reg := registrable(fromDomain)
	if helpdesks[reg] || inDomains(reg, known) || inDomains(reg, mine) {
		return mailapi.SecurityWarning{}, false
	}
	if owned(reg) && !rented[reg] && (!freemail[reg] || noReplySender(fromEmail)) {
		return mailapi.SecurityWarning{}, false // one of them writes about another
	}
	for i := range brands {
		b := &brands[i]
		if (!b.owns(reg) || freemail[reg] || rented[reg]) && b.nameUses(name) {
			return mailapi.SecurityWarning{Kind: KindBrand,
				Message: fmt.Sprintf("The sender calls itself %s, but %s doesn't belong to %s.", b.name, reg, b.name)}, true
		}
	}
	for i := range brands {
		b := &brands[i]
		if !b.owns(reg) && b.hostUses(fromDomain) {
			return mailapi.SecurityWarning{Kind: KindBrand,
				Message: fmt.Sprintf("The address uses the name %s, but %s doesn't belong to %s.", b.name, reg, b.name)}, true
		}
	}
	return mailapi.SecurityWarning{}, false
}

func inDomains(reg string, list []string) bool {
	if freemail[reg] {
		return false // anyone can write from there
	}
	for _, d := range list {
		if registrable(strings.ToLower(strings.TrimSpace(d))) == reg {
			return true
		}
	}
	return false
}

// ──────────────────────────────────────────────────── made-up domains ──

// madeUpDomain warns about a first-time sender whose domain is a string of
// random characters or mixes alphabets.
func madeUpDomain(fromDomain string, firstTime bool, known, mine []string) (mailapi.SecurityWarning, bool) {
	if fromDomain == "" || !firstTime {
		return mailapi.SecurityWarning{}, false
	}
	reg := registrable(fromDomain)
	if freemail[reg] || inDomains(reg, known) || inDomains(reg, mine) {
		return mailapi.SecurityWarning{}, false
	}
	if mixedScripts(toUnicode(reg)) {
		return mailapi.SecurityWarning{Kind: KindSuspiciousDomain,
			Message: fmt.Sprintf("The sender's domain %s mixes letters of different alphabets.", toUnicode(reg))}, true
	}
	suffix, _ := publicsuffix.PublicSuffix(reg)
	label := strings.TrimSuffix(strings.TrimSuffix(reg, suffix), ".")
	if strings.HasPrefix(label, "xn--") {
		return mailapi.SecurityWarning{}, false
	}
	for _, t := range strings.Split(label, "-") {
		if gibberish(t) {
			return mailapi.SecurityWarning{Kind: KindSuspiciousDomain,
				Message: fmt.Sprintf("The sender's domain %s looks made up.", reg)}, true
		}
	}
	return mailapi.SecurityWarning{}, false
}

func mixedScripts(s string) bool {
	for _, label := range strings.Split(s, ".") {
		latin, other := false, false
		for _, r := range label {
			switch {
			case unicode.Is(unicode.Latin, r):
				latin = true
			case unicode.Is(unicode.Cyrillic, r), unicode.Is(unicode.Greek, r), unicode.Is(unicode.Armenian, r):
				other = true
			}
		}
		if latin && other {
			return true
		}
	}
	return false
}

// clusters are consonants that belong together, so that long German and
// English words don't look random.
var clusters = strings.NewReplacer("tzsch", "c", "tsch", "c", "sch", "c", "chst", "c", "cht", "c", "ght", "c", "nst", "c", "rst", "c", "ch", "c",
	"ck", "c", "th", "c", "ph", "c", "sh", "c", "st", "c", "tz", "c", "ng", "c", "nk", "c", "nd", "c", "nt", "c", "pf", "c", "ll", "l", "ss", "s", "tt", "t", "ff", "f", "nn", "n", "mm", "m", "rr", "r")

// gibberish reports a word nobody would pick as a name: letters and digits
// taking turns ("x7kqz2") or hardly a vowel in a long word ("qzxkvbwt").
// It is careful: abbreviations up to six letters pass.
func gibberish(t string) bool {
	for _, s := range []string{"gmbh", "tv", "gbr", "ltd", "llc"} {
		t = strings.TrimSuffix(t, s)
	}
	r := []rune(t)
	if len(r) < 6 {
		return false
	}
	turns, digits, vowels, rare := 0, 0, 0, 0
	for i, c := range r {
		if c > unicode.MaxASCII {
			return false
		}
		if unicode.IsDigit(c) {
			digits++
		}
		if strings.ContainsRune("aeiouy", c) {
			vowels++
		}
		if strings.ContainsRune("jqxz", c) {
			rare++
		}
		if i > 0 && unicode.IsDigit(c) != unicode.IsDigit(r[i-1]) {
			turns++
		}
	}
	if turns >= 4 || turns >= 3 && (rare > 0 || vowels == 0) {
		return true
	}
	if digits == len(r) {
		return false // 123456.de
	}
	letters := len(r) - digits
	run, longest, last := 0, 0, rune(0)
	for _, c := range clusters.Replace(string(r)) {
		if unicode.IsDigit(c) || strings.ContainsRune("aeiouy", c) {
			run, last = 0, c
			continue
		}
		if c == last { // xxxlutz
			continue
		}
		last = c
		if run++; run > longest {
			longest = run
		}
	}
	return letters >= 7 && (vowels == 0 || longest >= 6 || longest >= 5 && rare > 1) || letters >= 6 && rare >= 2 && longest >= 4
}

// ─────────────────────────────────────────────────── disguised links ──

func suspiciousLink(links []Link) (mailapi.SecurityWarning, bool) {
	for _, l := range links {
		u, err := url.Parse(strings.TrimSpace(l.Href))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			continue
		}
		host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
		if ip := net.ParseIP(host); ip != nil {
			if ip.IsPrivate() || ip.IsLoopback() {
				continue
			}
			return linkWarning("A link leads to %s, a bare number instead of a website's name.", host)
		}
		if u.User != nil && strings.Contains(u.User.Username(), ".") {
			return linkWarning("A link pretends to lead to %s but leads to %s.", strings.ToLower(u.User.Username()), host)
		}
		if mixedScripts(toUnicode(host)) {
			return linkWarning("A link leads to %s, which mixes letters of different alphabets.", toUnicode(host))
		}
		reg := registrable(host)
		if owned(reg) && !rented[reg] || helpdesks[reg] {
			continue
		}
		uni := toUnicode(host)
		for _, d := range brandDomains {
			if embeds(uni, d) {
				return linkWarning("A link to %s imitates %s.", host, d)
			}
		}
		// In the part someone registered, not in a subdomain: newsletter
		// services put their customers' names there.
		for i := range brands {
			b := &brands[i]
			if b.hostUses(reg) && strings.Contains(strings.SplitN(reg, ".", 2)[0], "-") {
				return linkWarning("A link to %s uses the name %s but doesn't belong to it.", host, b.name)
			}
		}
	}
	return mailapi.SecurityWarning{}, false
}

func linkWarning(format string, args ...any) (mailapi.SecurityWarning, bool) {
	return mailapi.SecurityWarning{Kind: KindSuspiciousLink, Message: fmt.Sprintf(format, args...)}, true
}

func owned(reg string) bool {
	for i := range brands {
		if brands[i].owns(reg) {
			return true
		}
	}
	return false
}

// CheckLinks returns the warnings about a message's links (at most one per
// kind); they are known only once its body is there.
func CheckLinks(links []Link) []mailapi.SecurityWarning {
	out := []mailapi.SecurityWarning{}
	if w, ok := linkMismatch(links); ok {
		out = append(out, w)
	}
	if w, ok := suspiciousLink(links); ok {
		out = append(out, w)
	}
	return out
}

// IsLinkKind reports the kinds CheckLinks returns.
func IsLinkKind(kind string) bool { return kind == KindLinkMismatch || kind == KindSuspiciousLink }

// ───────────────────────────────────────────────────────── risk level ──

// Risk levels (protocol RiskLevel).
const (
	RiskNone       = ""
	RiskSuspicious = "suspicious"
	RiskDangerous  = "dangerous"
)

// Risk sums up warnings: each alone can have an innocent reason, so only a
// company's name on a stranger's address, or several signs together, count
// as dangerous.
func Risk(ws []mailapi.SecurityWarning) string {
	points, first, forged := 0, false, false
	for _, w := range ws {
		switch w.Kind {
		case KindBrand, KindLookalikeDomain, KindDisplayNameSpoof:
			points += 2
			forged = true
		case KindAuthFailed, KindSuspiciousDomain, KindSuspiciousLink, KindImpersonation, KindDisguisedFile:
			points += 2
		case KindLinkMismatch, KindReplyToMismatch:
			points++
		case KindFirstTimeSender:
			first = true
		}
	}
	if forged && first {
		points++
	}
	switch {
	case points >= 3:
		return RiskDangerous
	case points == 2:
		return RiskSuspicious
	}
	return RiskNone
}

// Worse returns the higher of two risk levels.
func Worse(a, b string) string {
	if a == RiskDangerous || b == RiskDangerous {
		return RiskDangerous
	}
	if a == RiskSuspicious || b == RiskSuspicious {
		return RiskSuspicious
	}
	return RiskNone
}

// Verdict combines the Hub's checks with an AI model's answer, which can
// only add to them, and the user's own word, which settles it.
func Verdict(ws []mailapi.SecurityWarning, ai *mailapi.AICheck, markedSafe bool) string {
	if markedSafe {
		return RiskNone
	}
	r := Risk(ws)
	if ai != nil {
		r = Worse(r, ai.Verdict) // "legit" changes nothing
	}
	return r
}

// SenderDomain is the part of an address that says who owns it.
func SenderDomain(a core.Address) string {
	return registrable(domainOf(strings.ToLower(strings.TrimSpace(a.Email))))
}
