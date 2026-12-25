package i18n

// catalogs maps the English text (the key) to its translation. %s marks an
// argument; a translation keeps the same number of them, in the same order.
// Tone: like the apps — short, "du", no exclamation marks.
var catalogs = map[Lang]map[string]string{
	DE: {
		// ── notifications (platform/push.go, mail/scheduler.go, compose/scheduler.go,
		//    mail/worker.go, mail/ops.go, automation/alerts.go) ──
		"New mail":                       "Neue E-Mail",
		"1 more new message":             "1 weitere neue E-Mail",
		"%s more new messages":           "%s weitere neue E-Mails",
		"Follow-up reminder":             "Erinnerung zum Nachfassen",
		"A snoozed conversation is back": "Eine zurückgestellte Konversation ist wieder da",
		"A message could not be sent":    "Eine Nachricht konnte nicht gesendet werden",
		"Your mail needs attention":      "Dein Postfach braucht deine Aufmerksamkeit",
		"(no subject)":                   "(kein Betreff)",
		"Snoozed: %s":                    "Zurückgestellt: %s",
		"Snoozed conversation":           "Zurückgestellte Konversation",

		// ── messages the Hub writes (compose/generated.go) ──
		"%s reacted to your message with %s": "%s hat mit %s auf deine Nachricht reagiert",
		"Read: %s":                           "Gelesen: %s",
		"Your message to %s with the subject \"%s\" was displayed on %s.":                                                             "Deine Nachricht an %s mit dem Betreff „%s“ wurde am %s angezeigt.",
		"This receipt only confirms that the message was shown on the recipient's screen. It doesn't mean it was read or understood.": "Diese Bestätigung sagt nur, dass die Nachricht auf dem Bildschirm angezeigt wurde. Sie heißt nicht, dass sie gelesen oder verstanden wurde.",
		"A snoozed conversation is back in your inbox.":                                                                               "Eine zurückgestellte Konversation ist wieder in deinem Posteingang.",
		"No reply yet: %s":                    "Noch keine Antwort: %s",
		"No reply yet":                        "Noch keine Antwort",
		"Nobody replied to your message yet.": "Auf deine Nachricht hat noch niemand geantwortet.",
		"Message not sent":                    "Nachricht nicht gesendet",
		"Reconnect %s":                        "%s erneut verbinden",
		"Mail for %s can't sync because the provider rejected the sign-in.": "E-Mails für %s werden nicht synchronisiert, weil der Anbieter die Anmeldung abgelehnt hat.",
		"Change undone for %s":           "Änderung für %s rückgängig gemacht",
		"The provider rejected %s: %s":   "Der Anbieter hat %s abgelehnt: %s",
		"marking messages read/unread":   "das Markieren als gelesen/ungelesen",
		"starring messages":              "das Markieren mit Stern",
		"archiving":                      "das Archivieren",
		"moving to trash":                "das Verschieben in den Papierkorb",
		"changing spam status":           "das Ändern des Spam-Status",
		"moving messages":                "das Verschieben",
		"deleting messages":              "das Löschen",
		"changing tags":                  "das Ändern der Tags",
		"a change":                       "eine Änderung",
		"Rule mail is paused":            "E-Mails aus Regeln sind pausiert",
		"Rule mail needs your attention": "E-Mails aus Regeln brauchen deine Aufmerksamkeit",

		// ── signing certificates (compose/smime.go, compose/smimesign) ──
		"That password doesn't open this certificate file.":                                                              "Mit diesem Passwort lässt sich die Zertifikatsdatei nicht öffnen.",
		"This isn't a certificate file Postern can read. Choose the .p12 or .pfx file that contains your private key.":   "Diese Zertifikatsdatei kann Postern nicht lesen. Wähle die .p12- oder .pfx-Datei mit deinem privaten Schlüssel.",
		"This certificate has no email address, so it can't sign mail.":                                                  "Dieses Zertifikat enthält keine E-Mail-Adresse und kann deshalb keine E-Mails signieren.",
		"This certificate isn't meant for signing email.":                                                                "Dieses Zertifikat ist nicht zum Signieren von E-Mails gedacht.",
		"This certificate has expired.":                                                                                  "Dieses Zertifikat ist abgelaufen.",
		"This device doesn't have your certificate yet. Connect to your Hub once, or turn signing off for this message.": "Dieses Gerät hat dein Zertifikat noch nicht. Verbinde dich einmal mit deinem Hub oder schalte das Signieren für diese Nachricht aus.",
		"There is no certificate for %s. Add one in Settings, or turn signing off for this message.":                     "Für %s gibt es kein Zertifikat. Füge in den Einstellungen eines hinzu oder schalte das Signieren für diese Nachricht aus.",
		"Your certificate for %s has expired. Add the new one in Settings, or turn signing off for this message.":        "Dein Zertifikat für %s ist abgelaufen. Füge in den Einstellungen das neue hinzu oder schalte das Signieren für diese Nachricht aus.",
		"Your certificate changed while this was being sent. Send it again.":                                             "Dein Zertifikat hat sich beim Senden geändert. Sende die Nachricht noch einmal.",

		// ── security warnings (mail/phish) ──
		"Replies to this message go to %s, not to the sender's address %s.":                   "Antworten auf diese Nachricht gehen an %s, nicht an die Adresse des Absenders %s.",
		"This is the first message from %s. Be careful with links and attachments.":           "Das ist die erste Nachricht von %s. Sei vorsichtig mit Links und Anhängen.",
		"The sender name shows %s, but the message was sent from %s.":                         "Der Absendername zeigt %s, aber die Nachricht kommt von %s.",
		"The sender name mentions %s, but the message was sent from %s.":                      "Der Absendername nennt %s, aber die Nachricht kommt von %s.",
		"The sender's domain %s looks similar to %s.":                                         "Die Domain des Absenders, %s, sieht aus wie %s.",
		"This message failed sender authentication (DMARC). The sender may be forged.":        "Diese Nachricht hat die Absenderprüfung (DMARC) nicht bestanden. Der Absender ist vielleicht gefälscht.",
		"This message failed sender authentication (SPF and DKIM). The sender may be forged.": "Diese Nachricht hat die Absenderprüfung (SPF und DKIM) nicht bestanden. Der Absender ist vielleicht gefälscht.",
		"The sender calls itself %s, but %s doesn't belong to %s.":                            "Der Absender nennt sich %s, aber %s gehört nicht zu %s.",
		"The address uses the name %s, but %s doesn't belong to %s.":                          "Die Adresse benutzt den Namen %s, aber %s gehört nicht zu %s.",
		"The sender's domain %s looks made up.":                                               "Die Domain des Absenders, %s, sieht ausgedacht aus.",
		"The sender's domain %s mixes letters of different alphabets.":                        "Die Domain des Absenders, %s, mischt Buchstaben verschiedener Alphabete.",
		"A link leads to %s, a bare number instead of a website's name.":                      "Ein Link führt zu %s, einer bloßen Nummer statt zu einer Website mit Namen.",
		"A link pretends to lead to %s but leads to %s.":                                      "Ein Link gibt vor, zu %s zu führen, führt aber zu %s.",
		"A link leads to %s, which mixes letters of different alphabets.":                     "Ein Link führt zu %s. Diese Adresse mischt Buchstaben verschiedener Alphabete.",
		"A link to %s imitates %s.":                                                           "Ein Link zu %s ahmt %s nach.",
		"A link to %s uses the name %s but doesn't belong to it.":                             "Ein Link zu %s benutzt den Namen %s, gehört aber nicht dazu.",
		"A link shows %s but leads to %s.":                                                    "Ein Link zeigt %s, führt aber zu %s.",
		"%s usually writes from %s. This message comes from %s, a new address.":               "%s schreibt sonst von %s. Diese Nachricht kommt von %s, einer neuen Adresse.",

		// ── replies and forwards (mail/compose/prefill.go, automation/rulemail_build.go) ──
		"On %s, %s wrote:":                       "Am %s schrieb %s:",
		"%s wrote:":                              "%s schrieb:",
		"---------- Forwarded message ---------": "---------- Weitergeleitete Nachricht ---------",
		"From:":                                  "Von:",
		"Date:":                                  "Datum:",
		"Subject:":                               "Betreff:",
		"To:":                                    "An:",
		"Cc:":                                    "Cc:",
		"Forwarded message attached.":            "Weitergeleitete Nachricht im Anhang.",
	},
}
