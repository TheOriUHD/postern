---
description: Schalte in Postern pro Postfach eine Abwesenheitsnotiz ein, auf Wunsch mit Beginn und Ende. Sie läuft bei Gmail, Outlook, Fastmail oder im Sieve deines Anbieters und auf deinem Hub für Postfächer ohne eigene Abwesenheitsnotiz.
sidebar: Abwesenheitsnotiz
---

# Abwesenheitsnotiz

Eine Abwesenheitsnotiz antwortet Leuten, die dir schreiben, während du weg bist. In Postern stellst
du sie pro Postfach ein, und sie läuft bei deinem Mailanbieter, wann immer der eine eigene hat. Sie
funktioniert also auch, wenn dein Hub aus ist, und die Leute bekommen dieselbe Antwort wie aus dem
Webmail des Anbieters. Für Postfächer ohne eigene Abwesenheitsnotiz (die meisten einfachen
IMAP-Konten) antwortet stattdessen dein Hub.

## Einschalten

Öffne **Einstellungen → Abwesenheitsnotiz** für eine Liste deiner Postfächer, oder den Abschnitt
Abwesenheitsnotiz in den Einstellungen eines Postfachs. Für jedes Postfach:

| Feld | Was es tut |
|---|---|
| **Abwesenheitsnotiz** | Ein oder aus. |
| **Beginn**, **Ende** | Optional. Ohne Beginn startet sie sofort, ohne Ende läuft sie, bis du sie ausschaltest. Außerhalb des Zeitraums wird nichts gesendet. |
| **Betreff** | Der Betreff der Antwort. Leer heißt „Re: “ und der Betreff der beantworteten Nachricht. Outlook kennt keinen Betreff für automatische Antworten und ignoriert ihn. |
| **Nachricht** | Reiner Text. Pflicht, solange die Abwesenheitsnotiz an ist. |
| **Nachricht für Leute außerhalb deiner Organisation** | Nur Outlook. Leer heißt: dieselbe Nachricht für alle. |
| **Nur meine Kontakte** (Gmail), **Nur meine Organisation** (Outlook) | Nur Leuten in deinen Gmail-Kontakten antworten, oder nur Leuten innerhalb deiner Organisation. |

Solange sie an ist, zeigt die Mailliste ein schmales Banner wie „Abwesenheitsnotiz ist an für
me@example.com bis 9. Jan.“ mit der Schaltfläche **Ausschalten**.

Alle Apps zeigen dieselben Einstellungen: die Web-App, Mac, iPhone und iPad sowie Windows.

## Wo sie läuft

Die Zeile unter den Einstellungen sagt, woher die Antwort kommt.

| Postfach | Angezeigt als | So funktioniert es |
|---|---|---|
| Gmail und Google Workspace | **Läuft bei Gmail** | Gmails Abwesenheitsnotiz, dieselbe wie in Gmails Einstellungen. |
| Outlook, Microsoft 365, Hotmail | **Läuft bei Outlook** | Outlooks automatische Antworten. Mit Beginn oder Ende sind sie „geplant“. |
| Fastmail und andere JMAP-Anbieter | **Läuft bei deinem Mailanbieter** | Die Abwesenheitsantwort des Anbieters. |
| IMAP mit ManageSieve (Dovecot, mailbox.org, Posteo, viele Hoster) | **Läuft bei deinem Mailanbieter (Sieve)** | Eine Sieve-Abwesenheitsregel in deinem aktiven Filterskript. |
| Jedes andere IMAP-Postfach | **Postern’s Hub antwortet für dieses Postfach** | Dein Hub beantwortet neue Mail im Posteingang. |

Die Einstellungen beim Anbieter sind die echten. Änderst du die Abwesenheitsnotiz in Gmails oder
Outlooks eigenen Einstellungen, zeigt Postern das beim nächsten Öffnen der Seite.

### Gmail und Outlook fragen nach einer Berechtigung

Die Abwesenheitsnotiz zu ändern braucht eine Berechtigung, nach der Postern beim Hinzufügen eines
Gmail- oder Outlook-Postfachs nicht fragt („Grundlegende E-Mail-Einstellungen verwalten“ bei
Google, „Postfacheinstellungen lesen und schreiben“ bei Microsoft). Fehlt sie, zeigt Postern
**Postern erlauben, die Postfacheinstellungen zu ändern**. Die Schaltfläche führt dich einmal zu
Google oder Microsoft, um sie zu erteilen; bis dahin wird nichts geändert. Mit derselben
Berechtigung kann Postern auch die [Serverfilter](../rules/server-filters.md) des Postfachs
anzeigen.

### Sieve

Für IMAP-Postfächer sucht Postern ManageSieve auf Port 4190 des IMAP-Servers und meldet sich mit
dem IMAP-Passwort des Postfachs an. Postfächer, die mit Google oder Microsoft angemeldet sind
(OAuth), werden nicht versucht. Die Verbindung ist mit STARTTLS verschlüsselt, außer das IMAP des
Postfachs ist auch unverschlüsselt.

Postern schreibt deine eigenen Filter nie um. Es fügt deinem aktiven Skript einen Block hinzu,
markiert mit `# BEGIN Postern out-of-office` und `# END Postern out-of-office`, direkt nach den
`require`-Zeilen, und ändert später nur diesen Block. Ohne aktives Skript legt es ein Skript namens
`postern` an und aktiviert es. Hat dein Skript schon eine eigene Abwesenheitsregel, sagt Postern
das und lässt sie in Ruhe: Schalte sie zuerst bei deinem Anbieter aus.

Die Antwort geht höchstens alle 4 Tage an denselben Absender, von den Adressen des Postfachs und
seiner Identitäten. Versteht das Sieve des Servers Datumsangaben (die Erweiterungen `date` und
`relational`), ist der Zeitraum Teil der Regel; sonst schaltet dein Hub die Regel zu Beginn und
Ende ein und aus, binnen einer Minute.

## Wenn dein Hub antwortet

Für ein Postfach ohne Abwesenheitsnotiz beim Anbieter beantwortet dein Hub neue Mail, die im
Posteingang ankommt, solange die Abwesenheitsnotiz an ist. Er sendet die Antwort vom Postfach aus,
wie eine Antwort, die du selbst schreibst, als automatische Antwort gekennzeichnet
(`Auto-Submitted: auto-replied`) und im Verlauf der beantworteten Nachricht.

Er antwortet nicht:

- demselben Absender noch einmal innerhalb von 4 Tagen (speicherst du die Einstellungen neu,
  beginnt es von vorn: Eine neue Abwesenheit antwortet allen wieder einmal)
- Mailinglisten, Newslettern und anderer automatischer Mail, Zustellberichten oder
  No-Reply-Adressen
- Mail vom Postfach selbst oder Mail, die eine andere Postern-Regel gesendet hat
- Mail in Spam oder Papierkorb oder Mail, die abgelegt wurde, bevor sie den Posteingang erreichte
- Mail, die älter als zwei Tage ist und erst jetzt bei Postern ankommt (etwa wenn ein pausiertes
  Postfach weiterläuft)

Die Antworten laufen durch dieselbe Warteschlange wie Regel-Mail, mit deren Grenzen, und
erscheinen auf der Seite [Sendewarteschlange](../rules/sending-queue.md) als **Out of office**.
Dein Hub muss laufen und im Postfach angemeldet sein, damit sie hinausgehen.

## Gut zu wissen

- Die Abwesenheitsnotiz ist eine Hub-Einstellung: Zum Lesen oder Ändern muss deine App den Hub
  erreichen.
- Bekommt der Anbieter eines Postfachs später eine eigene Abwesenheitsnotiz (etwa weil ManageSieve
  eingeschaltet wurde), antwortet weiter der Hub, bis du die Einstellungen erneut speicherst; dann
  wechselt sie zum Anbieter.
- Regeln haben einen eigenen Schritt **Automatisch antworten** (siehe [Schritte](../rules/steps.md))
  für Antworten an bestimmte Absender. Fürs Wegsein nimm die Abwesenheitsnotiz.
