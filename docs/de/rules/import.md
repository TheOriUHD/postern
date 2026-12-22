---
description: Deine Filter aus Gmail, einem Sieve-Skript (Fastmail, Proton, Roundcube, Dovecot) oder Thunderbird und deine Thunderbird-Signaturen übernehmen, was umgewandelt wird, was wegfällt und wie Ordner zugeordnet werden.
sidebar: Regeln importieren
---

# Regeln aus einem anderen Mailprogramm importieren

**Einstellungen → Regeln → Importieren** macht aus den Filtern, die du anderswo hast,
Postern-Regeln. Du siehst jede Regel, bevor etwas gespeichert wird, und jede importierte Regel
beginnt im [Testmodus](test-mode.md): Sie schreibt nur ins Aktivitätsprotokoll, was sie tun würde,
bis du sie aktiv schaltest.

## Was du importieren kannst

| Von | Datei | Woher |
|---|---|---|
| Gmail | `mailFilters.xml` | Gmail → Einstellungen → **Filter und blockierte Adressen** → alle auswählen → **Exportieren** |
| Sieve | eine `.sieve`- oder Textdatei | Fastmail, Proton, Roundcube, Dovecot und andere: das Skript aus den Filtereinstellungen exportieren oder kopieren |
| Thunderbird-Filter | `msgFilterRules.dat` | In deinem Thunderbird-Profilordner, unter `ImapMail/<server>/` oder `Mail/<server>/` |
| Thunderbird-Signaturen | `prefs.js` | In deinem Thunderbird-Profilordner |

Postern erkennt das Format selbst. Dateien bis 2 MB, höchstens 500 Filter auf einmal.

## So funktioniert es

1. Wähle die Datei und das Postfach, für das die Regeln gelten. Ein Postfach ist nötig, wenn die
   Filter Mails in Ordner verschieben und du mehr als ein Postfach hast.
2. Postern zeigt die Regeln, die es anlegen würde, die Filter, die es nicht übernehmen kann, mit
   Grund, und Warnungen (zum Beispiel, dass der Ordner „Receipts“ angelegt wird).
3. Wähle **Importieren**. Ordner, die es noch nicht gibt, werden im Postfach angelegt. Die Regeln
   kommen ans Ende deiner Regelliste, eingeschaltet und im Testmodus.

Vor Schritt 3 wird nichts gespeichert.

## Wie Filter umgewandelt werden

**Ordner und Labels.** Postern sucht den Ordner nach seinem vollen Pfad, dann mit `.` als
Ordnertrenner (`INBOX.Receipts` → `Receipts` im Posteingang), und ordnet Posteingang, Gesendet,
Papierkorb, Spam und Archiv nach ihrer Rolle zu. Gmail-Labels werden zu Ordnern: Ein Filter, der
ein Label setzt und den Posteingang überspringt, verschiebt die Mail dorthin; ein Filter, der nur
ein Label setzt, lässt sie im Posteingang und kopiert sie.

**Gmail.** Von, An, Betreff, „Enthält die Wörter“, „Enthält nicht“, Anhänge und Größe werden zu
Bedingungen oder einer Suche. Stern, als gelesen markieren, löschen, weiterleiten und Kategorien
werden übernommen. „Nie als Spam einstufen“, „Immer als wichtig markieren“ und
Textbausteine haben kein Gegenstück und erscheinen als Warnungen.

**Sieve.** `if`, `elsif` und `else` werden zu getrennten Regeln: Ein späterer Zweig bekommt die
früheren als Ausnahmen. Die Tests `header`, `address`, `envelope`, `exists`, `size` und `body`
werden umgewandelt, mit `:is`, `:contains`, `:matches` und `:regex`. `fileinto`, `redirect`,
`discard`, `stop` und die Markierungen `\Seen` und `\Flagged` werden übernommen. Regeln, die
Roundcube benannt hat (`# rule:[Name]`), behalten ihren Namen. `vacation` fällt weg: Stelle das
unter **Einstellungen → Abwesenheitsnotiz** ein. Eine abgeschaltete Regel (`if false`) wird nicht
importiert.

**Thunderbird.** Jeder Filter behält seinen Namen und ob er ein- oder ausgeschaltet ist. Filter,
die bei neuen Mails, nach dem Senden, regelmäßig oder von Hand laufen, bekommen denselben
[Auslöser](triggers.md); „Alter in Tagen ist größer als“ bei neuen Mails wird zu einer
regelmäßigen Regel. Tags, Priorität und Antwortvorlagen fallen mit einer Warnung weg.

**Was wegfällt.** Ein Filter, der „alle“ und „eine“ so mischt, dass Regeln es nicht ausdrücken
können, ein Filter für alle Mails und ein Filter, mit dem Postern nichts anfangen kann, werden mit
Grund aufgeführt.

## Signaturen

Beim Import einer Thunderbird-`prefs.js` kommt die Signatur jeder Identität zur Postern-Adresse
mit derselben E-Mail-Adresse. Postern füllt nur leere Signaturen; eine Signatur, die du schon
eingerichtet hast, wird nie ersetzt. Eine Signatur in einer eigenen Datei wird nicht gelesen: Die
Vorschau nennt die Datei, damit du sie selbst einfügen kannst.

## Für Entwickler

`POST /api/v1/rules/import` mit `{"content": "...", "filename": "mailFilters.xml", "format":
"gmail|sieve|thunderbird|thunderbird-prefs" (optional), "mailboxId": "...", "dryRun": true,
"signatures": true}`. Die Antwort listet `format`, `rules`, `created`, `skipped` (`name`,
`reason`), `warnings` (`name`, `message`) und `signatures` (`email`, `name`, `html`, `applied`).
Bei einem Probelauf haben Ordner, die angelegt würden, eine leere Ordner-ID. Fehler: 400 "The file
is empty", 400 "This doesn't look like a Gmail filter export, a Sieve script or a Thunderbird
filter file", 400 "Choose the mailbox these rules are for: they move mail into folders", 413 "The
file is too big: 2 MB at most". Der Import läuft auf dem Hub; die Apps reichen ihn durch.
