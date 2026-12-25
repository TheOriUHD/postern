package phish

import (
	"strings"
	"testing"

	"postern/hub/internal/core"
	"postern/hub/internal/mail/mailapi"
)

func kindsOf(ws []mailapi.SecurityWarning) string {
	var k []string
	for _, w := range ws {
		k = append(k, w.Kind)
	}
	return strings.Join(k, " ")
}

func TestScamSenders(t *testing.T) {
	for _, c := range []struct{ name, email, risk string }{
		{"DHL Paket", "info@dhl.paket-status.x7kqz2.top", RiskDangerous},
		{"DHL", "zustellung@bestellung-83.shop", RiskDangerous},
		{"Sicherheitsteam PayPal", "service@kunden-sicher.xyz", RiskDangerous},
		{"PayPal", "paypal.service@gmail.com", RiskDangerous},
		{"РаyРаl", "x@example.org", RiskDangerous}, // Cyrillic letters
		{"Kundenservice", "no-reply@sparkasse-pushtan.com", RiskDangerous},
		{"Sparkasse", "info@meine-sicherheit.net", RiskDangerous},
		{"Support", "a@mypaypalservice.net", RiskDangerous},
		{"Apple Support", "id@secure-login.icu", RiskDangerous},
		{"Microsoft 365", "x@contoso88.onmicrosoft.com", RiskDangerous},
		{"Netflix", "billing@netflix.github.io", RiskDangerous},
		{"Kleinanzeigen Sicher bezahlen", "order@kleinanzeigen-zahlung.live", RiskDangerous},
		{"PayPal", "service@konto-pruefung.live", RiskDangerous},
		{"Rechnung", "q@x7kqz2.top", RiskSuspicious},
		{"Rechnung", "q@qzxkvbwt.com", RiskSuspicious},

		// Genuine mail.
		{"DHL Paket", "noreply@dhl.de", ""},
		{"DHL", "news@mail.dhl", ""},
		{"iCloud", "noreply@icloud.com", ""},
		{"Amazon.de", "bestellbestaetigung@amazon.de", ""},
		{"Amazon", "no-reply@amazon.co.uk", ""},
		{"PayPal", "service@paypal.de", ""},
		{"Microsoft account team", "account-security-noreply@accountprotection.microsoft.com", ""},
		{"Instagram", "security@mail.instagram.com", ""},
		{"Sparkasse KölnBonn", "info@sparkasse-koelnbonn.de", ""},
		{"Musikhaus GmbH & Co.KG", "info@musikhaus-shop.de", ""},
		{"Microsoft Rewards", "microsoftrewards@customeremail.microsoftrewards.com", ""},
		{"Berliner Sparkasse", "mail@berliner-sparkasse.de", ""},
		{"Apple", "no_reply@email.apple.com", ""},
		{"ELSTER", "portal@elster.de", ""},
		{"Finanzamt Köln", "poststelle@fv.nrw.de", ""},
		{"Klarna", "help@klarna.zendesk.com", ""},
		{"Booking.com", "noreply@booking.com", ""},
		{"Google", "no-reply@accounts.google.com", ""},
		// Other people and companies.
		{"Anna via PayPal", "anna@verein.org", ""},
		{"Chase Smith", "chase@smithfamily.net", ""},
		{"Apple Rental Cars", "info@applerental.com", ""},
		{"Amazonas Reisen", "info@amazonas-reisen.de", ""},
		{"Hermes Müller", "hermes@mueller.de", ""},
		{"Schuhhaus Müller (eBay)", "info@schuhhaus-mueller.de", ""},
		{"Max", "me@beispiel-familie.de", ""},
		{"Info", "info@angstschweiss.de", ""},
		{"Info", "info@rechtsanwalt-schwartz.de", ""},
		{"Info", "info@bvg.de", ""},
		{"Info", "info@web2print24.de", ""},
		{"Info", "info@3m.com", ""},
		{"Info", "news@mlp-se.de", ""},
		{"Info", "info@kfztechnik24.de", ""},
		{"Info", "info@1000grad.de", ""},
		{"Info", "x@strengths.co", ""},
	} {
		ws := Check(Input{From: core.Address{Name: c.name, Email: c.email}, FirstTime: true})
		got := Risk(ws)
		if got != c.risk {
			t.Errorf("%s <%s>: risk %q, want %q (%s)", c.name, c.email, got, c.risk, kindsOf(ws))
		}
	}
	// Someone you already write to is left alone.
	if ws := Check(Input{From: core.Address{Name: "DHL Team", Email: "a@partner-logistik.de"}, KnownDomains: []string{"partner-logistik.de"}}); Risk(ws) != "" {
		t.Errorf("known sender: %v", ws)
	}
}

func TestSuspiciousLinks(t *testing.T) {
	for _, c := range []struct{ href, want string }{
		{"http://185.22.1.9/login", KindSuspiciousLink},
		{"https://paypal.com@evil.example/x", KindSuspiciousLink},
		{"https://paypal.com.secure-check.top/", KindSuspiciousLink},
		{"https://dhl-sendung.top/abc", KindSuspiciousLink},
		{"https://pаypal.com/", KindSuspiciousLink}, // Cyrillic а
		{"https://www.paypal.com/de/signin", ""},
		{"https://paypal.me/anna", ""},
		{"https://click.newsletter-service.com/x?u=https://amazon.de", ""},
		{"https://facebook.click.mailchimp.com/x", ""},
		{"http://192.168.1.5/", ""},
		{"https://user@shop.example/", ""},
		{"https://www.sparkasse-koelnbonn.de/", ""},
		{"mailto:x@y.de", ""},
	} {
		if got := kindsOf(CheckLinks([]Link{{Text: "here", Href: c.href}})); got != c.want {
			t.Errorf("%s: %q, want %q", c.href, got, c.want)
		}
	}
}

func TestVerdict(t *testing.T) {
	bad := []mailapi.SecurityWarning{{Kind: KindBrand}, {Kind: KindFirstTimeSender}}
	if r := Verdict(bad, &mailapi.AICheck{Verdict: "legit"}, false); r != RiskDangerous {
		t.Errorf("a model must not clear a warning: %q", r)
	}
	if r := Verdict(nil, &mailapi.AICheck{Verdict: "suspicious"}, false); r != RiskSuspicious {
		t.Errorf("AI alone: %q", r)
	}
	if r := Verdict(bad, &mailapi.AICheck{Verdict: "dangerous"}, true); r != "" {
		t.Errorf("marked safe: %q", r)
	}
	if r := Risk([]mailapi.SecurityWarning{{Kind: KindFirstTimeSender}}); r != "" {
		t.Errorf("first mail: %q", r)
	}
}
