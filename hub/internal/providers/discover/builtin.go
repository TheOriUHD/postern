package discover

import (
	"strings"

	"postern/hub/internal/provider"
)

func sc(host string, port int, sec provider.Security) *provider.ServerConfig {
	return &provider.ServerConfig{Host: host, Port: port, Security: sec}
}

var (
	authPassword = []provider.AuthMethod{provider.AuthPassword}

	resultGmail = provider.DiscoverResult{
		Kind:           provider.KindGmail,
		Label:          "Gmail",
		AuthMethods:    []provider.AuthMethod{provider.AuthOAuth, provider.AuthPassword},
		IMAP:           sc("imap.gmail.com", 993, provider.SecurityTLS),
		SMTP:           sc("smtp.gmail.com", 465, provider.SecurityTLS),
		AppPasswordURL: "https://myaccount.google.com/apppasswords",
		UsernameHint:   phEmail,
		Help: "Sign in with Google (needs your Hub's own Google Cloud OAuth client), or use an app password over IMAP: " +
			"turn on 2-Step Verification, then create an app password at myaccount.google.com/apppasswords. " +
			"App passwords are not available with Advanced Protection.",
		Source: "builtin",
	}
	resultWorkspace = provider.DiscoverResult{
		Kind:           provider.KindGmail,
		Label:          "Google Workspace",
		AuthMethods:    []provider.AuthMethod{provider.AuthOAuth, provider.AuthPassword},
		IMAP:           sc("imap.gmail.com", 993, provider.SecurityTLS),
		SMTP:           sc("smtp.gmail.com", 465, provider.SecurityTLS),
		AppPasswordURL: "https://myaccount.google.com/apppasswords",
		UsernameHint:   phEmail,
		Help: "This domain uses Google Workspace. Sign in with Google using your own OAuth client (as an Internal app, " +
			"no verification needed), or use an app password over IMAP if your administrator allows it.",
		Source: "mx",
	}
	resultOutlook = provider.DiscoverResult{
		Kind:         provider.KindMicrosoft,
		Label:        "Outlook.com",
		AuthMethods:  []provider.AuthMethod{provider.AuthOAuthDevice},
		IMAP:         sc("outlook.office365.com", 993, provider.SecurityTLS),
		SMTP:         sc("smtp-mail.outlook.com", 587, provider.SecurityStartTLS),
		UsernameHint: phEmail,
		Help:         "Microsoft requires signing in with your Microsoft account (OAuth); passwords and app passwords no longer work for Outlook.com mail.",
		Source:       "builtin",
	}
	resultM365 = provider.DiscoverResult{
		Kind:         provider.KindMicrosoft,
		Label:        "Microsoft 365",
		AuthMethods:  []provider.AuthMethod{provider.AuthOAuthDevice},
		IMAP:         sc("outlook.office365.com", 993, provider.SecurityTLS),
		SMTP:         sc("smtp.office365.com", 587, provider.SecurityStartTLS),
		UsernameHint: phEmail,
		Help: "This domain uses Microsoft 365. Sign in with your work or school account (OAuth). " +
			"Some organizations require an administrator to approve the app first.",
		Source: "mx",
	}
	resultICloud = provider.DiscoverResult{
		Kind:           provider.KindIMAP,
		Label:          "iCloud",
		AuthMethods:    authPassword,
		IMAP:           sc("imap.mail.me.com", 993, provider.SecurityTLS),
		SMTP:           sc("smtp.mail.me.com", 587, provider.SecurityStartTLS),
		AppPasswordURL: "https://account.apple.com",
		UsernameHint:   phEmail,
		Help: "iCloud Mail needs an app-specific password: sign in at account.apple.com, open Sign-In and Security → " +
			"App-Specific Passwords and create one. Your Apple Account must use two-factor authentication.",
		Source: "builtin",
	}
	resultICloudCustom = provider.DiscoverResult{
		Kind:           provider.KindIMAP,
		Label:          "iCloud",
		AuthMethods:    authPassword,
		IMAP:           sc("imap.mail.me.com", 993, provider.SecurityTLS),
		SMTP:           sc("smtp.mail.me.com", 587, provider.SecurityStartTLS),
		AppPasswordURL: "https://account.apple.com",
		UsernameHint:   phEmail,
		Help: "This custom domain uses iCloud Mail. Create an app-specific password at account.apple.com (Sign-In and Security → " +
			"App-Specific Passwords). If signing in fails, use your @icloud.com address as the username.",
		Source: "mx",
	}
	resultYahoo = provider.DiscoverResult{
		Kind:           provider.KindIMAP,
		Label:          "Yahoo Mail",
		AuthMethods:    authPassword,
		IMAP:           sc("imap.mail.yahoo.com", 993, provider.SecurityTLS),
		SMTP:           sc("smtp.mail.yahoo.com", 465, provider.SecurityTLS),
		AppPasswordURL: "https://login.yahoo.com/account/security/app-passwords",
		UsernameHint:   phEmail,
		Help:           "Yahoo Mail needs an app password: open Account Security in your Yahoo account and generate an app password.",
		Source:         "builtin",
	}
	resultAOL = provider.DiscoverResult{
		Kind:           provider.KindIMAP,
		Label:          "AOL Mail",
		AuthMethods:    authPassword,
		IMAP:           sc("imap.aol.com", 993, provider.SecurityTLS),
		SMTP:           sc("smtp.aol.com", 465, provider.SecurityTLS),
		AppPasswordURL: "https://login.aol.com/account/security/app-passwords",
		UsernameHint:   phEmail,
		Help:           "AOL Mail needs an app password: open Account Security in your AOL account and generate an app password.",
		Source:         "builtin",
	}
	resultFastmail = provider.DiscoverResult{
		Kind:           provider.KindJMAP,
		Label:          "Fastmail",
		AuthMethods:    []provider.AuthMethod{provider.AuthToken, provider.AuthPassword},
		IMAP:           sc("imap.fastmail.com", 993, provider.SecurityTLS),
		SMTP:           sc("smtp.fastmail.com", 465, provider.SecurityTLS),
		JMAPSessionURL: "https://api.fastmail.com/jmap/session",
		AppPasswordURL: "https://app.fastmail.com/settings/security/integrations",
		UsernameHint:   phEmail,
		Help: "Best: create an API token in Fastmail (Settings → Privacy & Security → Integrations → API tokens) with Email and " +
			"Email submission access for instant updates over JMAP. Alternatively create an app password for IMAP/SMTP.",
		Source: "builtin",
	}
	resultGMX = provider.DiscoverResult{
		Kind:         provider.KindIMAP,
		Label:        "GMX",
		AuthMethods:  authPassword,
		IMAP:         sc("imap.gmx.net", 993, provider.SecurityTLS),
		SMTP:         sc("mail.gmx.net", 587, provider.SecurityStartTLS),
		UsernameHint: phEmail,
		Help:         "Enable POP3/IMAP access in the GMX web settings (E-Mail → POP3/IMAP) first.",
		Source:       "builtin",
	}
	resultGMXIntl = provider.DiscoverResult{
		Kind:         provider.KindIMAP,
		Label:        "GMX",
		AuthMethods:  authPassword,
		IMAP:         sc("imap.gmx.com", 993, provider.SecurityTLS),
		SMTP:         sc("mail.gmx.com", 587, provider.SecurityStartTLS),
		UsernameHint: phEmail,
		Help:         "Enable POP3/IMAP access in the GMX web settings first.",
		Source:       "builtin",
	}
	resultWebDE = provider.DiscoverResult{
		Kind:         provider.KindIMAP,
		Label:        "WEB.DE",
		AuthMethods:  authPassword,
		IMAP:         sc("imap.web.de", 993, provider.SecurityTLS),
		SMTP:         sc("smtp.web.de", 587, provider.SecurityStartTLS),
		UsernameHint: phEmail,
		Help:         "Enable POP3/IMAP access in the WEB.DE web settings first.",
		Source:       "builtin",
	}
	resultPosteo = provider.DiscoverResult{
		Kind:         provider.KindIMAP,
		Label:        "Posteo",
		AuthMethods:  authPassword,
		IMAP:         sc("posteo.de", 993, provider.SecurityTLS),
		SMTP:         sc("posteo.de", 465, provider.SecurityTLS),
		UsernameHint: phEmail,
		Source:       "builtin",
	}
	resultMailboxOrg = provider.DiscoverResult{
		Kind:         provider.KindIMAP,
		Label:        "mailbox.org",
		AuthMethods:  authPassword,
		IMAP:         sc("imap.mailbox.org", 993, provider.SecurityTLS),
		SMTP:         sc("smtp.mailbox.org", 465, provider.SecurityTLS),
		UsernameHint: phEmail,
		Source:       "builtin",
	}
	resultProton = provider.DiscoverResult{
		Kind:        provider.KindIMAP,
		Label:       "Proton Mail",
		AuthMethods: authPassword,
		IMAP:        &provider.ServerConfig{Host: "127.0.0.1", Port: 1143, Security: provider.SecurityStartTLS, InsecureSkipVerify: true},
		SMTP:        &provider.ServerConfig{Host: "127.0.0.1", Port: 1025, Security: provider.SecurityStartTLS, InsecureSkipVerify: true},
		Help: "Proton Mail is only reachable through Proton Mail Bridge (paid plans). Run Bridge where the Hub can reach it, " +
			"use the password Bridge shows (not your Proton password) and, if Bridge runs on another machine, replace 127.0.0.1 " +
			"with its address. Bridge uses a self-signed certificate, so certificate verification is turned off for it.",
		UsernameHint: phEmail,
		Source:       "builtin",
	}
)

func zohoResult(region string, organization bool) provider.DiscoverResult {
	imapHost, smtpHost := "imap.zoho."+region, "smtp.zoho."+region
	help := "Enable IMAP access in Zoho Mail settings (Mail Accounts → IMAP). With two-factor authentication, create an app-specific password."
	src := "builtin"
	if organization {
		imapHost, smtpHost = "imappro.zoho."+region, "smtppro.zoho."+region
		src = "mx"
	}
	return provider.DiscoverResult{
		Kind:         provider.KindIMAP,
		Label:        "Zoho Mail",
		AuthMethods:  authPassword,
		IMAP:         sc(imapHost, 993, provider.SecurityTLS),
		SMTP:         sc(smtpHost, 465, provider.SecurityTLS),
		UsernameHint: phEmail,
		Help:         help,
		Source:       src,
	}
}

func devResult() provider.DiscoverResult {
	return provider.DiscoverResult{
		Kind:         provider.KindIMAP,
		Label:        "Dev mail",
		AuthMethods:  authPassword,
		IMAP:         sc("127.0.0.1", 1143, provider.SecurityNone),
		SMTP:         sc("127.0.0.1", 1025, provider.SecurityNone),
		UsernameHint: phEmail,
		Help:         "Local devmail test server (go run ./cmd/devmail). Use the password devpass.",
		Source:       "builtin",
	}
}

func isDevDomain(domain string) bool {
	return domain == "localhost" || domain == "test" || strings.HasSuffix(domain, ".test") || strings.HasSuffix(domain, ".localhost")
}

// builtinExact maps exact domains to results.
var builtinExact = map[string]provider.DiscoverResult{
	"gmail.com":      resultGmail,
	"googlemail.com": resultGmail,

	"msn.com":      resultOutlook,
	"passport.com": resultOutlook,

	"icloud.com": resultICloud,
	"me.com":     resultICloud,
	"mac.com":    resultICloud,

	"ymail.com":      resultYahoo,
	"rocketmail.com": resultYahoo,

	"aol.com": resultAOL,
	"aim.com": resultAOL,

	"web.de": resultWebDE,

	"posteo.de": resultPosteo, "posteo.net": resultPosteo, "posteo.at": resultPosteo, "posteo.ch": resultPosteo,
	"posteo.org": resultPosteo, "posteo.eu": resultPosteo, "posteo.us": resultPosteo, "posteo.uk": resultPosteo,
	"posteo.be": resultPosteo, "posteo.es": resultPosteo, "posteo.fi": resultPosteo, "posteo.it": resultPosteo,
	"posteo.nl": resultPosteo, "posteo.pt": resultPosteo, "posteo.se": resultPosteo, "posteo.dk": resultPosteo,

	"mailbox.org": resultMailboxOrg,

	"proton.me": resultProton, "protonmail.com": resultProton, "protonmail.ch": resultProton, "pm.me": resultProton,

	// Fastmail and a selection of its alias domains.
	"fastmail.com": resultFastmail, "fastmail.fm": resultFastmail, "fastmail.net": resultFastmail,
	"fastmail.org": resultFastmail, "fastmail.to": resultFastmail, "fastmail.us": resultFastmail,
	"fastmail.uk": resultFastmail, "fastmail.co.uk": resultFastmail, "fastmail.com.au": resultFastmail,
	"fastmail.de": resultFastmail, "fastmail.es": resultFastmail, "fastmail.in": resultFastmail,
	"fastmail.jp": resultFastmail, "fastmail.nl": resultFastmail, "fastmail.se": resultFastmail,
	"fastmail.mx": resultFastmail, "fastmail.tw": resultFastmail, "fastmail.cn": resultFastmail,
	"fastmail.ca": resultFastmail, "fastmail.cc": resultFastmail, "fastmail.im": resultFastmail,
	"messagingengine.com": resultFastmail, "sent.com": resultFastmail,
	"mm.st": resultFastmail, "fmail.co.uk": resultFastmail, "fastem.com": resultFastmail,
	"fastest.cc": resultFastmail, "eml.cc": resultFastmail, "imap.cc": resultFastmail,

	"gmx.com": resultGMXIntl, "gmx.us": resultGMXIntl, "gmx.co.uk": resultGMXIntl, "gmx.fr": resultGMXIntl,
	"gmx.es": resultGMXIntl, "gmx.it": resultGMXIntl, "gmx.ca": resultGMXIntl, "gmx.co.in": resultGMXIntl,
}

// builtinPrefix maps "<name>.<public suffix>" families (yahoo.de, hotmail.co.uk, ...).
var builtinPrefix = []struct {
	prefix string
	res    func(domain string) (provider.DiscoverResult, bool)
}{
	{"hotmail", fixed(resultOutlook)},
	{"outlook", fixed(resultOutlook)},
	{"live", fixed(resultOutlook)},
	{"windowslive", fixed(resultOutlook)},
	{"yahoo", func(domain string) (provider.DiscoverResult, bool) {
		if domain == "yahoo.co.jp" { // Yahoo! JAPAN is a separate service (ISPDB knows it)
			return provider.DiscoverResult{}, false
		}
		return resultYahoo, true
	}},
	{"gmx", fixed(resultGMX)}, // gmx.de, gmx.net, gmx.at, gmx.ch (international ones are exact entries)
	{"zoho", zohoByDomain},
	{"zohomail", zohoByDomain},
}

func fixed(r provider.DiscoverResult) func(string) (provider.DiscoverResult, bool) {
	return func(string) (provider.DiscoverResult, bool) { return r, true }
}

func zohoByDomain(domain string) (provider.DiscoverResult, bool) {
	_, suffix, _ := strings.Cut(domain, ".")
	switch suffix {
	case "eu", "in", "com.au", "jp", "com.cn":
		return zohoResult(suffix, false), true
	}
	return zohoResult("com", false), true
}

// builtinFor returns the built-in result for domain.
func builtinFor(domain string) (provider.DiscoverResult, bool) {
	if r, ok := builtinExact[domain]; ok {
		return r, true
	}
	name, suffix, ok := strings.Cut(domain, ".")
	if !ok || !looksLikePublicSuffix(suffix) {
		return provider.DiscoverResult{}, false
	}
	for _, p := range builtinPrefix {
		if p.prefix == name {
			return p.res(domain)
		}
	}
	return provider.DiscoverResult{}, false
}

// looksLikePublicSuffix accepts short suffixes like "de", "com", "co.uk" or
// "com.au" so that "yahoo.de" matches but "live.example.org" does not.
func looksLikePublicSuffix(s string) bool {
	labels := strings.Split(s, ".")
	if len(labels) > 2 {
		return false
	}
	for _, l := range labels {
		if len(l) < 2 || len(l) > 3 {
			return false
		}
	}
	return true
}

// mxProvider recognizes hosted custom domains from their MX hosts.
func mxProvider(hosts []string) (provider.DiscoverResult, bool) {
	for _, h := range hosts {
		switch {
		case h == "google.com" || strings.HasSuffix(h, ".google.com") ||
			h == "googlemail.com" || strings.HasSuffix(h, ".googlemail.com"):
			return resultWorkspace, true
		case strings.HasSuffix(h, ".protection.outlook.com") || strings.HasSuffix(h, ".mail.protection.office365.us"):
			return resultM365, true
		case strings.HasSuffix(h, ".mail.icloud.com"):
			return resultICloudCustom, true
		case strings.HasSuffix(h, ".messagingengine.com"):
			r := resultFastmail
			r.Source = "mx"
			r.Help = "This domain uses Fastmail. " + resultFastmail.Help
			return r, true
		case strings.HasSuffix(h, ".zoho.com"):
			return zohoResult("com", true), true
		case strings.HasSuffix(h, ".zoho.eu"):
			return zohoResult("eu", true), true
		case strings.HasSuffix(h, ".zoho.in"):
			return zohoResult("in", true), true
		case strings.HasSuffix(h, ".zoho.com.au"):
			return zohoResult("com.au", true), true
		case strings.HasSuffix(h, ".zoho.jp"):
			return zohoResult("jp", true), true
		case strings.HasSuffix(h, ".mailbox.org"):
			r := resultMailboxOrg
			r.Source = "mx"
			return r, true
		case h == "mail.protonmail.ch" || h == "mailsec.protonmail.ch" || strings.HasSuffix(h, ".protonmail.ch"):
			r := resultProton
			r.Source = "mx"
			return r, true
		}
	}
	return provider.DiscoverResult{}, false
}
