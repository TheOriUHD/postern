// Package classify assigns inbox categories (protocol InboxCategory) to
// received messages from their headers, sender and subject.
package classify

import (
	"net/textproto"
	"regexp"
	"strings"

	"postern/hub/internal/core"
)

// Categories (protocol InboxCategory).
const (
	People        = "people"
	Notifications = "notifications"
	Newsletters   = "newsletters"
)

// Category returns "newsletters", "notifications" or "people".
//
// Order of decisions:
//  1. Auto-Submitted (anything but "no") → notifications
//  2. dedicated notification senders (notifications@, alerts@, mailer-daemon, …) → notifications
//  3. no-reply style sender with a transactional subject → notifications
//  4. strongly transactional subject (verification code, password reset, order shipped, …) → notifications
//  5. mailing-list / bulk / ESP headers → newsletters
//  6. no-reply sender, Precedence: junk, X-Auto-Response-Suppress → notifications
//  7. people
func Category(from core.Address, h textproto.MIMEHeader, subject string) string {
	if h == nil {
		h = textproto.MIMEHeader{}
	}
	local := localPart(from.Email)
	subj := strings.ToLower(subject)

	if as := strings.ToLower(strings.TrimSpace(h.Get("Auto-Submitted"))); as != "" && as != "no" {
		return Notifications
	}
	if notificationLocal(local) {
		return Notifications
	}
	noreply := noreplyLocal(local)
	if noreply && (strongTransactional.MatchString(subj) || weakTransactional.MatchString(subj)) {
		return Notifications
	}
	if strongTransactional.MatchString(subj) {
		return Notifications
	}
	if bulk(h) {
		return Newsletters
	}
	prec := strings.ToLower(strings.TrimSpace(h.Get("Precedence")))
	if noreply || prec == "junk" || h.Get("X-Auto-Response-Suppress") != "" {
		return Notifications
	}
	if automatedLocal(local) && weakTransactional.MatchString(subj) {
		return Notifications
	}
	return People
}

func localPart(email string) string {
	email = strings.ToLower(strings.TrimSpace(email))
	if i := strings.LastIndexByte(email, '@'); i >= 0 {
		email = email[:i]
	}
	if i := strings.IndexByte(email, '+'); i >= 0 {
		email = email[:i]
	}
	return email
}

var notificationLocals = map[string]bool{
	"notifications": true, "notification": true, "notify": true, "notifier": true, "alerts": true, "alert": true,
	"mailer-daemon": true, "postmaster": true, "bounce": true, "bounces": true, "calendar-notification": true,
	"security": true, "security-noreply": true, "account-security-noreply": true, "status": true,
}

func notificationLocal(l string) bool {
	if notificationLocals[l] {
		return true
	}
	return strings.HasPrefix(l, "notification") || strings.HasSuffix(l, "-notifications") ||
		strings.HasSuffix(l, "-alerts") || strings.HasPrefix(l, "bounce-") || strings.HasPrefix(l, "bounces-")
}

var noreplyRe = regexp.MustCompile(`(^|[._\-])(no[._\-]?reply|do[._\-]?not[._\-]?reply|dont[._\-]?reply|noresponse|no[._\-]?response)($|[._\-0-9])`)

func noreplyLocal(l string) bool { return noreplyRe.MatchString(l) }

var automatedLocals = map[string]bool{
	"orders": true, "order": true, "billing": true, "receipts": true, "receipt": true, "invoice": true,
	"invoices": true, "shipping": true, "shipment": true, "support": true, "accounts": true, "account": true,
	"service": true, "info": true, "auto-confirm": true, "confirm": true, "verify": true, "payments": true,
	"automated": true, "system": true, "mailer": true, "robot": true, "bot": true,
}

func automatedLocal(l string) bool { return automatedLocals[l] }

var (
	strongTransactional = regexp.MustCompile(strings.Join([]string{
		`(verification|security|confirmation|login|sign[- ]?in|one[- ]time|2fa|otp|access) code`,
		`your code is`,
		`\bcode:?\s*\d{4,8}\b`,
		`\b\d{4,8} is your\b`,
		`password reset`, `reset your password`, `reset password`,
		`verify your (email|e-mail|account|address)`, `confirm your (email|e-mail|account|address|subscription)`,
		`security alert`, `new sign[- ]?in`, `sign[- ]?in attempt`, `new login`, `login attempt`,
		`order #?\s?[a-z0-9\-]*\d{3,}`, `order (confirmation|confirmed|received)`, `your order`,
		`has (been )?shipped`, `out for delivery`, `was delivered`, `has been delivered`, `delivery (update|notification)`,
		`your receipt`, `payment (received|confirmation|failed)`, `invoice #?\s?\d+`,
		`\b(bestellbestätigung|versandbestätigung|zahlungsbestätigung|rechnung nr)`,
	}, "|"))
	weakTransactional = regexp.MustCompile(`receipt|invoice|order|shipped|shipping|delivery|payment|statement|subscription|renewal|reminder|notification|alert|confirm|verify|account|password|welcome to|ticket|booking|reservation|itinerary`)
)

var espHeaderPrefixes = []string{
	"X-Campaign", "X-Mailchimp-", "X-Mc-User", "X-Sg-Eid", "X-Sg-Id", "X-Mailgun-Tag", "X-Sib-Id",
	"X-Mailer-Recptid", "X-Csa-Complaints", "X-Mlid", "X-Rpcampaign", "X-Ems-", "X-Mktg", "X-Listmonk",
	"X-Substack-", "X-Ckid", "X-Convertkit", "X-Klaviyo", "X-Hubspot", "X-Mjml", "X-Newsletter",
}

func bulk(h textproto.MIMEHeader) bool {
	if h.Get("List-Id") != "" || h.Get("List-Unsubscribe") != "" || h.Get("List-Post") != "" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(h.Get("Precedence"))) {
	case "bulk", "list":
		return true
	}
	for k := range h {
		ck := textproto.CanonicalMIMEHeaderKey(k)
		for _, p := range espHeaderPrefixes {
			if strings.HasPrefix(ck, p) {
				return true
			}
		}
	}
	m := strings.ToLower(h.Get("X-Mailer"))
	for _, esp := range []string{"mailchimp", "sendinblue", "brevo", "mailerlite", "campaign monitor", "constant contact", "substack", "klaviyo", "hubspot", "sendy", "listmonk", "phplist", "acumbamail"} {
		if strings.Contains(m, esp) {
			return true
		}
	}
	return false
}
