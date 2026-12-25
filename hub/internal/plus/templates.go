package plus

import (
	"bytes"
	"fmt"
	"html"
	"regexp"
	"strings"
	"text/template"
)

// Email texts, English and German ("du"). Each body is plain text; the
// HTML part is made from it: paragraphs, the code in a box, a line that is
// only a link becomes a button.

type mailText struct{ Subject, Body string }

var mailTexts = map[string]map[string]mailText{
	"signup_code": {
		"en": {"Your Postern+ code: {{.Code}}", "Here's your code to create your Postern+ account:\n\n[[{{.Code}}]]\n\nOr open this link to continue:\n{{.Link}}\n\nThe code works for 15 minutes. If you didn't try to sign up, ignore this email."},
		"de": {"Dein Postern+-Code: {{.Code}}", "Hier ist dein Code, um dein Postern+-Konto zu erstellen:\n\n[[{{.Code}}]]\n\nOder öffne diesen Link, um weiterzumachen:\n{{.Link}}\n\nDer Code gilt 15 Minuten. Falls du dich nicht registrieren wolltest, ignoriere diese E-Mail."},
	},
	"account_exists": {
		"en": {"You already have a Postern+ account", "Someone tried to create a Postern+ account with this address, but you already have one. Sign in instead:\n{{.Link}}\n\nForgot your password? Use \"Forgot password\" on the sign-in page. If this wasn't you, ignore this email."},
		"de": {"Du hast schon ein Postern+-Konto", "Jemand wollte mit dieser Adresse ein Postern+-Konto erstellen, aber du hast schon eins. Melde dich stattdessen an:\n{{.Link}}\n\nPasswort vergessen? Nutze „Passwort vergessen“ auf der Anmeldeseite. Falls du das nicht warst, ignoriere diese E-Mail."},
	},
	"welcome": {
		"en": {"Welcome to Postern+", "Hi {{.Name}},\n\nyour Postern+ account is ready. Next, choose a plan to start your 30-day trial, set your encryption password and add your mailboxes in the app.\n{{.Link}}\n\nTip: turn on two-factor authentication under Security."},
		"de": {"Willkommen bei Postern+", "Hallo {{.Name}},\n\ndein Postern+-Konto ist bereit. Wähle als Nächstes ein Abo, um deine 30 Tage Probezeit zu starten, lege dein Verschlüsselungspasswort fest und füge deine Postfächer in der App hinzu.\n{{.Link}}\n\nTipp: Schalte unter Sicherheit die Zwei-Faktor-Authentifizierung ein."},
	},
	"reset_code": {
		"en": {"Reset your Postern+ password: {{.Code}}", "Here's your code to set a new Postern+ password:\n\n[[{{.Code}}]]\n\nThe code works for 30 minutes. Your encryption password doesn't change, so your mail stays encrypted as before.\n\nIf you didn't ask for this, ignore this email; your password stays the same."},
		"de": {"Postern+-Passwort zurücksetzen: {{.Code}}", "Hier ist dein Code, um ein neues Postern+-Passwort festzulegen:\n\n[[{{.Code}}]]\n\nDer Code gilt 30 Minuten. Dein Verschlüsselungspasswort ändert sich nicht, deine Mails bleiben also wie bisher verschlüsselt.\n\nFalls du das nicht angefordert hast, ignoriere diese E-Mail; dein Passwort bleibt gleich."},
	},
	"password_changed": {
		"en": {"Your Postern+ password was changed", "The password of your Postern+ account was just changed, and other browsers were signed out.\n\nIf this wasn't you, reset your password right away and write to plus@posternmail.app."},
		"de": {"Dein Postern+-Passwort wurde geändert", "Das Passwort deines Postern+-Kontos wurde gerade geändert, und andere Browser wurden abgemeldet.\n\nFalls du das nicht warst, setze dein Passwort sofort zurück und schreib an plus@posternmail.app."},
	},
	"email_code": {
		"en": {"Confirm your new email address: {{.Code}}", "Enter this code in your Postern+ account to use this address from now on:\n\n[[{{.Code}}]]\n\nThe code works for an hour. If you didn't ask for this, ignore this email."},
		"de": {"Bestätige deine neue E-Mail-Adresse: {{.Code}}", "Gib diesen Code in deinem Postern+-Konto ein, um ab jetzt diese Adresse zu verwenden:\n\n[[{{.Code}}]]\n\nDer Code gilt eine Stunde. Falls du das nicht angefordert hast, ignoriere diese E-Mail."},
	},
	"email_changed": {
		"en": {"Your Postern+ email address was changed", "Your Postern+ account now uses {{.Email}}. Emails about your account go there from now on.\n\nIf this wasn't you, write to plus@posternmail.app right away."},
		"de": {"Deine Postern+-E-Mail-Adresse wurde geändert", "Dein Postern+-Konto verwendet jetzt {{.Email}}. E-Mails zu deinem Konto gehen ab jetzt dorthin.\n\nFalls du das nicht warst, schreib sofort an plus@posternmail.app."},
	},
	"totp_enabled": {
		"en": {"Two-factor authentication is on", "Two-factor authentication is now on for your Postern+ account. Keep your recovery codes somewhere safe.\n\nIf this wasn't you, write to plus@posternmail.app right away."},
		"de": {"Zwei-Faktor-Authentifizierung ist an", "Die Zwei-Faktor-Authentifizierung ist jetzt für dein Postern+-Konto eingeschaltet. Bewahre deine Wiederherstellungscodes sicher auf.\n\nFalls du das nicht warst, schreib sofort an plus@posternmail.app."},
	},
	"totp_disabled": {
		"en": {"Two-factor authentication is off", "Two-factor authentication was turned off for your Postern+ account. We recommend turning it back on under Security.\n\nIf this wasn't you, reset your password and write to plus@posternmail.app right away."},
		"de": {"Zwei-Faktor-Authentifizierung ist aus", "Die Zwei-Faktor-Authentifizierung wurde für dein Postern+-Konto ausgeschaltet. Wir empfehlen, sie unter Sicherheit wieder einzuschalten.\n\nFalls du das nicht warst, setze dein Passwort zurück und schreib sofort an plus@posternmail.app."},
	},
	"encryption_changed": {
		"en": {"Your encryption password was changed", "The encryption password of your Postern+ account was just changed. Your apps were signed out; sign in again through the browser and use the new encryption password.\n\nIf this wasn't you, write to plus@posternmail.app right away."},
		"de": {"Dein Verschlüsselungspasswort wurde geändert", "Das Verschlüsselungspasswort deines Postern+-Kontos wurde gerade geändert. Deine Apps wurden abgemeldet; melde dich über den Browser wieder an und verwende das neue Verschlüsselungspasswort.\n\nFalls du das nicht warst, schreib sofort an plus@posternmail.app."},
	},
	"family_invite": {
		"en": {"{{.Name}} invited you to Postern+ Family", "{{.Name}} invited you to their Postern+ Family plan. You get your own private account on their Hub; nobody in the family can read your mail.\n\nAccept the invitation:\n{{.Link}}\n\nThe invitation works for 7 days."},
		"de": {"{{.Name}} hat dich zu Postern+ Family eingeladen", "{{.Name}} hat dich zum eigenen Postern+-Family-Abo eingeladen. Du bekommst ein eigenes, privates Konto auf dem Hub; niemand in der Familie kann deine Mails lesen.\n\nEinladung annehmen:\n{{.Link}}\n\nDie Einladung gilt 7 Tage."},
	},
	"family_joined": {
		"en": {"{{.Name}} joined your family plan", "{{.Name}} ({{.Email}}) accepted your invitation and now uses your Postern+ Family plan."},
		"de": {"{{.Name}} ist deinem Familien-Abo beigetreten", "{{.Name}} ({{.Email}}) hat deine Einladung angenommen und nutzt jetzt dein Postern+-Family-Abo."},
	},
	"family_left": {
		"en": {"{{.Name}} left your family plan", "{{.Name}} ({{.Email}}) left your Postern+ Family plan. Their account and data on your Hub were deleted, and their place is free again."},
		"de": {"{{.Name}} hat dein Familien-Abo verlassen", "{{.Name}} ({{.Email}}) hat dein Postern+-Family-Abo verlassen. Das Konto und die Daten auf deinem Hub wurden gelöscht, und der Platz ist wieder frei."},
	},
	"family_removed": {
		"en": {"You were removed from a family plan", "{{.Name}} removed you from their Postern+ Family plan. Your account on their Hub and its data were deleted. Your Postern+ account stays; you can choose your own plan any time:\n{{.Link}}"},
		"de": {"Du wurdest aus einem Familien-Abo entfernt", "{{.Name}} hat dich aus dem Postern+-Family-Abo entfernt. Dein Konto auf dem Hub und seine Daten wurden gelöscht. Dein Postern+-Konto bleibt; du kannst jederzeit ein eigenes Abo wählen:\n{{.Link}}"},
	},
	"family_owner_deleted": {
		"en": {"Your family plan has ended", "{{.Name}} deleted their Postern+ account, so the family plan and its Hub ended. Your data on that Hub was deleted. Your Postern+ account stays; you can choose your own plan any time:\n{{.Link}}"},
		"de": {"Dein Familien-Abo ist beendet", "{{.Name}} hat das Postern+-Konto gelöscht, damit sind das Familien-Abo und sein Hub beendet. Deine Daten auf diesem Hub wurden gelöscht. Dein Postern+-Konto bleibt; du kannst jederzeit ein eigenes Abo wählen:\n{{.Link}}"},
	},
	"family_hub_deleted": {
		"en": {"Your family plan has ended", "The Postern+ Family plan of {{.Name}} ended, and its Hub was deleted with your data on it. Your Postern+ account stays; you can choose your own plan any time:\n{{.Link}}"},
		"de": {"Dein Familien-Abo ist beendet", "Das Postern+-Family-Abo von {{.Name}} ist beendet, und sein Hub wurde mit deinen Daten darauf gelöscht. Dein Postern+-Konto bleibt; du kannst jederzeit ein eigenes Abo wählen:\n{{.Link}}"},
	},
	"account_deleted": {
		"en": {"Your Postern+ account was deleted", "Hi {{.Name}},\n\nyour Postern+ account was deleted. Your Hub stopped and its data was removed; backups are gone by {{.Date}} at the latest. Invoices are kept as tax law requires, with only the name and address they were issued to.\n\nThanks for using Postern+."},
		"de": {"Dein Postern+-Konto wurde gelöscht", "Hallo {{.Name}},\n\ndein Postern+-Konto wurde gelöscht. Dein Hub wurde gestoppt und seine Daten entfernt; Sicherungen sind spätestens am {{.Date}} weg. Rechnungen bewahren wir auf, wie es das Steuerrecht verlangt, nur mit Name und Adresse, auf die sie ausgestellt wurden.\n\nDanke, dass du Postern+ genutzt hast."},
	},
	"subscribed": {
		"en": {"You're subscribed to {{.Plan}}", "Thanks for subscribing to {{.Plan}} ({{.Period}}). Your plan renews on {{.Date}}; you can change or cancel it any time in your account."},
		"de": {"Du hast {{.Plan}} abonniert", "Danke für dein Abo von {{.Plan}} ({{.Period}}). Es verlängert sich am {{.Date}}; du kannst es jederzeit in deinem Konto ändern oder kündigen."},
	},
	"plan_changed": {
		"en": {"Your plan is now {{.Plan}}", "Your Postern+ plan is now {{.Plan}} ({{.Period}}). The new limits apply right away; the new price from your next renewal."},
		"de": {"Dein Abo ist jetzt {{.Plan}}", "Dein Postern+-Abo ist jetzt {{.Plan}} ({{.Period}}). Die neuen Grenzen gelten sofort, der neue Preis ab der nächsten Verlängerung."},
	},
	"subscription_canceled": {
		"en": {"Your Postern+ plan is canceled", "Your plan is canceled and won't renew. Everything keeps working until {{.Date}}. After that your Hub is read-only for 14 days, so you can still export your data, and then it's deleted.\n\nChanged your mind? Resume the plan in your account before then."},
		"de": {"Dein Postern+-Abo ist gekündigt", "Dein Abo ist gekündigt und verlängert sich nicht. Alles funktioniert weiter bis zum {{.Date}}. Danach ist dein Hub 14 Tage lang schreibgeschützt, sodass du deine Daten noch exportieren kannst, und wird dann gelöscht.\n\nDoch anders entschieden? Setze das Abo vorher in deinem Konto fort."},
	},
	"trial_ending": {
		"en": {"Your Postern+ trial ends soon", "Your trial ends on {{.Date}}. To keep your Hub running, choose a plan and add a card:\n{{.Link}}\n\nIf you do nothing, your Hub becomes read-only for 14 days and is then deleted."},
		"de": {"Deine Postern+-Probezeit endet bald", "Deine Probezeit endet am {{.Date}}. Damit dein Hub weiterläuft, wähle ein Abo und hinterlege eine Karte:\n{{.Link}}\n\nWenn du nichts tust, ist dein Hub 14 Tage lang schreibgeschützt und wird dann gelöscht."},
	},
	"trial_ended": {
		"en": {"Your Postern+ trial has ended", "Your trial has ended and your Hub is now read-only: you can still sign in, read and export, but mail doesn't sync and you can't send.\n\nSubscribe by {{.Date}} to keep everything:\n{{.Link}}\n\nAfter that date your Hub and its data are deleted."},
		"de": {"Deine Postern+-Probezeit ist beendet", "Deine Probezeit ist beendet und dein Hub ist jetzt schreibgeschützt: Du kannst dich noch anmelden, lesen und exportieren, aber Mails werden nicht synchronisiert und du kannst nicht senden.\n\nSchließ bis zum {{.Date}} ein Abo ab, um alles zu behalten:\n{{.Link}}\n\nDanach werden dein Hub und seine Daten gelöscht."},
	},
	"read_only": {
		"en": {"Your Postern+ Hub is read-only", "Your plan has ended, so your Hub is read-only now: you can still sign in, read and export, but mail doesn't sync and you can't send.\n\nSubscribe again by {{.Date}} to keep everything:\n{{.Link}}\n\nAfter that date your Hub and its data are deleted."},
		"de": {"Dein Postern+-Hub ist schreibgeschützt", "Dein Abo ist beendet, daher ist dein Hub jetzt schreibgeschützt: Du kannst dich noch anmelden, lesen und exportieren, aber Mails werden nicht synchronisiert und du kannst nicht senden.\n\nSchließ bis zum {{.Date}} wieder ein Abo ab, um alles zu behalten:\n{{.Link}}\n\nDanach werden dein Hub und seine Daten gelöscht."},
	},
	"payment_failed": {
		"en": {"Your Postern+ payment failed", "We couldn't charge your card for Postern+. Everything keeps working for now. Update your card by {{.Date}}, otherwise your Hub becomes read-only:\n{{.Link}}"},
		"de": {"Deine Postern+-Zahlung ist fehlgeschlagen", "Wir konnten deine Karte für Postern+ nicht belasten. Vorerst funktioniert alles weiter. Aktualisiere deine Karte bis zum {{.Date}}, sonst wird dein Hub schreibgeschützt:\n{{.Link}}"},
	},
	"invoice": {
		"en": {"Your Postern+ invoice {{.Number}}", "Thanks for your payment of {{.Amount}}. Your invoice {{.Number}} is in your account:\n{{.Link}}"},
		"de": {"Deine Postern+-Rechnung {{.Number}}", "Danke für deine Zahlung von {{.Amount}}. Deine Rechnung {{.Number}} findest du in deinem Konto:\n{{.Link}}"},
	},
	"deletion_soon": {
		"en": {"Your Postern+ Hub will be deleted on {{.Date}}", "Your Hub has been read-only since your plan ended. On {{.Date}} it's deleted with all its data. Export your data or subscribe again before then:\n{{.Link}}"},
		"de": {"Dein Postern+-Hub wird am {{.Date}} gelöscht", "Dein Hub ist seit dem Ende deines Abos schreibgeschützt. Am {{.Date}} wird er mit allen Daten gelöscht. Exportiere vorher deine Daten oder schließ wieder ein Abo ab:\n{{.Link}}"},
	},
	"hub_deleted": {
		"en": {"Your Postern+ Hub was deleted", "Your Hub and its data were deleted because your plan ended. Your Postern+ account stays; you can start a new Hub any time:\n{{.Link}}"},
		"de": {"Dein Postern+-Hub wurde gelöscht", "Dein Hub und seine Daten wurden gelöscht, weil dein Abo beendet ist. Dein Postern+-Konto bleibt; du kannst jederzeit einen neuen Hub starten:\n{{.Link}}"},
	},
	"suspended": {
		"en": {"Your Postern+ account is suspended", "Your Postern+ account was suspended: {{.Reason}}\n\nYour Hub is read-only meanwhile. Write to plus@posternmail.app to sort it out."},
		"de": {"Dein Postern+-Konto ist gesperrt", "Dein Postern+-Konto wurde gesperrt: {{.Reason}}\n\nDein Hub ist so lange schreibgeschützt. Schreib an plus@posternmail.app, um das zu klären."},
	},
	"unsuspended": {
		"en": {"Your Postern+ account works again", "Your Postern+ account is no longer suspended. You can sign in again, and your Hub works as before."},
		"de": {"Dein Postern+-Konto funktioniert wieder", "Dein Postern+-Konto ist nicht mehr gesperrt. Du kannst dich wieder anmelden, und dein Hub funktioniert wie zuvor."},
	},
}

// freeMailTexts replace the texts above while billing is off.
var freeMailTexts = map[string]map[string]mailText{
	"welcome": {
		"en": {"Welcome to Postern+", "Hi {{.Name}},\n\nyour Postern+ account is ready. Next, set your encryption password and add your mailboxes in the app.\n{{.Link}}\n\nTip: turn on two-factor authentication under Security."},
		"de": {"Willkommen bei Postern+", "Hallo {{.Name}},\n\ndein Postern+-Konto ist bereit. Lege als Nächstes dein Verschlüsselungspasswort fest und füge deine Postfächer in der App hinzu.\n{{.Link}}\n\nTipp: Schalte unter Sicherheit die Zwei-Faktor-Authentifizierung ein."},
	},
	"account_deleted": {
		"en": {"Your Postern+ account was deleted", "Hi {{.Name}},\n\nyour Postern+ account was deleted. Your Hub stopped and its data was removed; backups are gone by {{.Date}} at the latest.\n\nThanks for using Postern+."},
		"de": {"Dein Postern+-Konto wurde gelöscht", "Hallo {{.Name}},\n\ndein Postern+-Konto wurde gelöscht. Dein Hub wurde gestoppt und seine Daten entfernt; Sicherungen sind spätestens am {{.Date}} weg.\n\nDanke, dass du Postern+ genutzt hast."},
	},
	"family_invite": {
		"en": {"{{.Name}} invited you to Postern+", "{{.Name}} invited you to share their Postern+ Hub. You get your own private account on it; nobody else can read your mail.\n\nAccept the invitation:\n{{.Link}}\n\nThe invitation works for 7 days."},
		"de": {"{{.Name}} hat dich zu Postern+ eingeladen", "{{.Name}} hat dich auf den eigenen Postern+-Hub eingeladen. Du bekommst dort ein eigenes, privates Konto; niemand sonst kann deine Mails lesen.\n\nEinladung annehmen:\n{{.Link}}\n\nDie Einladung gilt 7 Tage."},
	},
	"family_joined": {
		"en": {"{{.Name}} joined your Hub", "{{.Name}} ({{.Email}}) accepted your invitation and now uses your Postern+ Hub."},
		"de": {"{{.Name}} nutzt jetzt deinen Hub", "{{.Name}} ({{.Email}}) hat deine Einladung angenommen und nutzt jetzt deinen Postern+-Hub."},
	},
	"family_left": {
		"en": {"{{.Name}} left your Hub", "{{.Name}} ({{.Email}}) left your Postern+ Hub. Their data on it was deleted, and their place is free again."},
		"de": {"{{.Name}} hat deinen Hub verlassen", "{{.Name}} ({{.Email}}) hat deinen Postern+-Hub verlassen. Die Daten darauf wurden gelöscht, und der Platz ist wieder frei."},
	},
	"family_removed": {
		"en": {"You were removed from a Postern+ Hub", "{{.Name}} removed you from their Postern+ Hub. Your user on it and its data were deleted. Your Postern+ account stays."},
		"de": {"Du wurdest von einem Postern+-Hub entfernt", "{{.Name}} hat dich vom eigenen Postern+-Hub entfernt. Dein Nutzer darauf und seine Daten wurden gelöscht. Dein Postern+-Konto bleibt."},
	},
	"family_owner_deleted": {
		"en": {"Your shared Postern+ Hub is gone", "{{.Name}} deleted their Postern+ account, so the shared Hub ended. Your data on it was deleted. Your Postern+ account stays."},
		"de": {"Dein gemeinsamer Postern+-Hub ist weg", "{{.Name}} hat das Postern+-Konto gelöscht, damit endet der gemeinsame Hub. Deine Daten darauf wurden gelöscht. Dein Postern+-Konto bleibt."},
	},
}

var periodNames = map[string]map[string]string{
	"en": {"month": "monthly", "year": "yearly"},
	"de": {"month": "monatlich", "year": "jährlich"},
}

// fromName is written without the "+": it would be sent encoded
// (=?utf-8?b?…?=), which spam filters like less than a plain name.
const fromName = "Postern Plus"

var urlLine = regexp.MustCompile(`^https?://\S+$`)

func (s *Service) render(to, lang, kind string, data map[string]string) (*Message, error) {
	if lang != "de" {
		lang = "en"
	}
	t, found := mailTexts[kind][lang]
	if !found {
		return nil, fmt.Errorf("no email template %q", kind)
	}
	if free, ok := freeMailTexts[kind][lang]; ok && s.cfg.Free() {
		t = free
	}
	d := map[string]string{}
	for k, v := range data {
		d[k] = v
	}
	if v := d["Date"]; v != "" {
		if f := dateIn(v, lang); f != "" {
			d["Date"] = f
		}
	}
	if v := d["Period"]; v != "" {
		if p := periodNames[lang][v]; p != "" {
			d["Period"] = p
		}
	}
	exec := func(src string) (string, error) {
		tpl, err := template.New(kind).Option("missingkey=zero").Parse(src)
		if err != nil {
			return "", err
		}
		var b bytes.Buffer
		if err := tpl.Execute(&b, d); err != nil {
			return "", err
		}
		return strings.ReplaceAll(b.String(), "<no value>", ""), nil
	}
	subject, err := exec(t.Subject)
	if err != nil {
		return nil, err
	}
	body, err := exec(t.Body)
	if err != nil {
		return nil, err
	}
	from := s.cfg.FromNoReply
	if billingKinds[kind] {
		from = s.cfg.FromBilling
	}
	footer := map[string]string{
		"en": "Postern+ · Questions? Reply to this email or write to plus@posternmail.app.",
		"de": "Postern+ · Fragen? Antworte auf diese E-Mail oder schreib an plus@posternmail.app.",
	}[lang]
	text := strings.NewReplacer("[[", "    ", "]]", "").Replace(body) + "\n\n--\n" + footer + "\n"
	return &Message{To: to, From: from, FromName: fromName, ReplyTo: s.cfg.ReplyTo, Subject: subject, Text: text,
		HTML: mailHTML(lang, subject, body, footer), Kind: kind}, nil
}

func mailHTML(lang, title, body, footer string) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="` + lang + `"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>`)
	b.WriteString(html.EscapeString(title))
	b.WriteString(`</title></head><body style="margin:0;padding:24px;background:#f4f4f5;font-family:-apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#1c1c1e">`)
	b.WriteString(`<div style="max-width:520px;margin:0 auto;background:#ffffff;border-radius:12px;padding:28px 28px 20px">`)
	b.WriteString(`<div style="font-size:20px;font-weight:700;margin-bottom:20px">Postern<span style="color:#B38600">+</span></div>`)
	for _, para := range strings.Split(body, "\n\n") {
		para = strings.TrimSpace(para)
		switch {
		case strings.HasPrefix(para, "[[") && strings.HasSuffix(para, "]]"):
			code := strings.TrimSuffix(strings.TrimPrefix(para, "[["), "]]")
			b.WriteString(`<p style="font-size:30px;letter-spacing:6px;font-weight:700;font-family:ui-monospace,Menlo,Consolas,monospace;background:#f4f4f5;border-radius:8px;padding:14px;text-align:center;margin:20px 0">`)
			b.WriteString(html.EscapeString(code) + `</p>`)
		default:
			b.WriteString(`<p style="font-size:15px;line-height:1.55;margin:0 0 16px">`)
			for i, line := range strings.Split(para, "\n") {
				if i > 0 {
					b.WriteString("<br>")
				}
				if urlLine.MatchString(line) {
					u := html.EscapeString(line)
					b.WriteString(`<a href="` + u + `" style="display:inline-block;margin-top:8px;background:#1c1c1e;color:#ffffff;text-decoration:none;padding:10px 18px;border-radius:8px;font-weight:600">`)
					if lang == "de" {
						b.WriteString("Öffnen")
					} else {
						b.WriteString("Open")
					}
					b.WriteString(`</a><br><span style="font-size:12px;color:#6b6b70;word-break:break-all">` + u + `</span>`)
					continue
				}
				b.WriteString(html.EscapeString(line))
			}
			b.WriteString(`</p>`)
		}
	}
	b.WriteString(`<p style="font-size:12px;color:#6b6b70;border-top:1px solid #e4e4e7;padding-top:14px;margin:24px 0 0">` + html.EscapeString(footer) + `</p>`)
	b.WriteString(`</div></body></html>`)
	return b.String()
}
