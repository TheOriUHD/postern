package i18n

// German text of why a message was not sent (mail/compose failuretext.go,
// indoubt.go).
func init() {
	for en, de := range germanSend {
		catalogs[DE][en] = de
	}
}

var germanSend = map[string]string{
	"Your mail provider didn't confirm this message. Postern checks your Sent folder before anything is sent again.":                                     "Dein Mail-Anbieter hat diese Nachricht nicht bestätigt. Postern sieht erst in „Gesendet“ nach, bevor etwas noch einmal gesendet wird.",
	"The connection was lost while this message was being sent, so it may already have been delivered. Check with a recipient before you send it again.": "Beim Senden dieser Nachricht ist die Verbindung abgebrochen. Vielleicht ist sie schon angekommen. Frag bei jemandem der Empfänger nach, bevor du sie noch einmal sendest.",
	"Sent, but not saved in Sent": "Gesendet, aber nicht in „Gesendet“ gespeichert",
	"Your message was delivered. Your mail server didn't accept the copy for the Sent folder.":                     "Deine Nachricht ist raus. Dein Mailserver hat die Kopie für den Ordner „Gesendet“ nicht angenommen.",
	"The mail server doesn't accept %s (%s). Nothing was sent to anyone. Correct the address and send again.":      "Der Mailserver nimmt %s nicht an (%s). Es wurde an niemanden etwas gesendet. Korrigiere die Adresse und sende noch einmal.",
	"The mail server doesn't accept %s. Nothing was sent to anyone. Correct the address and send again.":           "Der Mailserver nimmt %s nicht an. Es wurde an niemanden etwas gesendet. Korrigiere die Adresse und sende noch einmal.",
	"This message is too large for your mail provider. Remove attachments or send them as links, then send again.": "Diese Nachricht ist deinem Mail-Anbieter zu groß. Entferne Anhänge oder sende sie als Links, dann sende noch einmal.",
	"Your mailbox is full, so your mail provider doesn't send anything. Free up space and send again.":             "Dein Postfach ist voll, deshalb sendet dein Mail-Anbieter nichts. Schaff Platz und sende noch einmal.",
	"Your mail provider limits how much you can send right now.":                                                   "Dein Mail-Anbieter begrenzt gerade, wie viel du senden kannst.",
	"Your mail provider refused this message as suspicious (%s).":                                                  "Dein Mail-Anbieter hat diese Nachricht als verdächtig abgelehnt (%s).",
	"Your mail server didn't answer in time.":                                                                      "Dein Mailserver hat nicht rechtzeitig geantwortet.",
	"Your mail server can't be reached right now.":                                                                 "Dein Mailserver ist gerade nicht erreichbar.",
	"Your mail provider refused this message: %s":                                                                  "Dein Mail-Anbieter hat diese Nachricht abgelehnt: %s",
	"Your mail provider refused this message.":                                                                     "Dein Mail-Anbieter hat diese Nachricht abgelehnt.",
	"Your mail provider can't take this message right now: %s":                                                     "Dein Mail-Anbieter kann diese Nachricht gerade nicht annehmen: %s",
	"Your mail provider can't take this message right now.":                                                        "Dein Mail-Anbieter kann diese Nachricht gerade nicht annehmen.",
}
