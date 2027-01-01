---
description: Wie die Suche in Postern funktioniert, was sie abdeckt, jeder Operator mit Beispielen und wo die Suche läuft.
sidebar: Suche
---

# Suche

Diese Seite erklärt, was eine Suche abdeckt, welche Operatoren du eintippen kannst und wo die
Suche läuft. Postern nutzt dieselbe Abfragesprache für die Suche, für eigene Abschnitte im
aufgeteilten Posteingang und für Regelabfragen. Alles hier gilt also auch dort.

![Eine auf ein Postfach begrenzte Suche mit „Stattdessen alle E-Mails durchsuchen"](../../../apps/site/public/img/search.webp)

## Eine Suche starten

Klicke oben in der Liste in das Suchfeld oder drücke `/`. Tippe deine Suche ein und drücke
`Enter`.

Während du tippst, schlägt Postern Kontakte, Ordner, Tags und Operatoren vor. Wähle mit den
Pfeiltasten einen Vorschlag aus und vervollständige ihn mit `Tab`; `Enter` sucht genau nach dem,
was du getippt hast, außer du hast einen Vorschlag ausgewählt. Bei leerem Feld zeigt die Liste
deine letzten acht **Letzten Suchen** (nur auf diesem Gerät gespeichert; **Löschen** entfernt
sie). Die Befehlspalette
(`⌘K` / `Ctrl+K`) bietet außerdem **E-Mails durchsuchen nach „…"** an.

Eine Suche beendest du mit dem **X** im Suchfeld; in der Web-App tut `Enter` in einem geleerten
Feld dasselbe. Beides bringt dich zurück zum Posteingang.

Die Ergebnisse sind Unterhaltungen, die neueste zuerst. Die gesuchten Wörter sind in Betreff und
Vorschau hervorgehoben (nur die Wörter selbst, keine Operatoren und keine ausgeschlossenen
`-Wörter`). Die Liste lädt je 50 Einträge; die Anzahl zeigt **50+ Ergebnisse**, solange sich
noch mehr laden lassen.

Enthält deine Suche Wörter und findet mehr als eine Handvoll Unterhaltungen, kommen die besten
Treffer zuerst als **Top-Treffer** (ein Treffer im Betreff zählt am meisten, dann die Personen,
dann Text und Anhänge), danach **Alle Treffer**, die neuesten zuerst.

### Filter

Unter dem Suchfeld fügen Filter-Schaltflächen Operatoren für dich ein, du musst sie dir also
nicht merken: **Von**, **An**, **Datum** (letzte Woche, letzter Monat, letztes Jahr oder ein
Zeitraum deiner Wahl), **Mit Anhang** (beliebig, oder PDFs, Dokumente, Tabellen, Präsentationen
oder Bilder), **Ungelesen**, **Ordner** und **Postfach**. Ein aktiver Filter zeigt seinen Wert;
entfernst du ihn, verschwindet sein Operator aus der Suche.

### Auf dem Server suchen

Am Ende der Ergebnisse fragt **Auf dem Server suchen** deine Mail-Anbieter selbst (IMAP SEARCH,
Gmail, Microsoft, JMAP) nach denselben Wörtern, Absendern, Empfängern, Betreffs und Daten. Das
hilft bei Mail, die deine Kopie noch nicht durchsuchen kann: alte Nachrichten, deren Text nie
heruntergeladen wurde, oder ein Postfach, das noch synchronisiert. Was dabei gefunden wird,
erscheint unter **Auf dem Server gefunden** und bleibt erhalten: Es öffnet sich wie jede andere
Unterhaltung, und sein Text wird durchsuchbar. Ein Postfach, dessen Anbieter nicht suchen kann
oder nicht geantwortet hat, wird unter den Ergebnissen genannt.

### Gespeicherte Suchen

**Suche speichern** (neben den Ergebnissen) legt die Suche unter einem Namen im Abschnitt
**Gespeicherte Suchen** der Seitenleiste ab, mit der Zahl ungelesener Unterhaltungen, auf allen
Geräten. Eine gespeicherte Suche ist ein lebender Ordner: Sie zeigt immer alle Mail, die gerade
passt (wie die intelligenten Postfächer von Apple Mail oder die Suchordner von Outlook). Mit
einem Rechtsklick (auf iPhone und iPad lange drücken) kannst du sie umbenennen, ihre Suche
ändern, löschen oder stattdessen als Tab im
[aufgeteilten Posteingang](inbox.md#aufgeteilter-posteingang) zeigen.

### Anhänge

**Anhänge** in der Seitenleiste listet alle Dateien deiner Mail aus allen Postfächern auf, die
neuesten zuerst. Filtere nach Art (Bilder, PDFs, Dokumente, Tabellen, Präsentationen, Archive),
nach Absender oder nach Dateiname. Öffne oder sichere eine Datei, leite sie in einer neuen
Nachricht weiter oder springe zur Nachricht, mit der sie kam. Bilder aus Signaturen und Logos
fehlen, ebenso Papierkorb und Spam.

## Was eine Suche abdeckt

| Wo du suchst | Was durchsucht wird |
|---|---|
| Posteingang, Alle E-Mails oder eine Suche | Alle Mail (alles außer Papierkorb und Spam). |
| Gesendet, Archiv, Papierkorb, Spam, Entwürfe, Mit Stern, Zurückgestellt | Nur diese Ansicht: Postern setzt `in:sent`, `in:archive`, `in:trash`, `in:spam`, `in:drafts`, `is:starred` oder `is:snoozed` vor deine Wörter. |
| Ein Ordner | Nur dieser Ordner (`in:` mit dem Ordner). |
| Ein Tag | Nur dieser Tag (`tag:`). |
| Der Posteingang eines Postfachs oder eine mit **Alle Konten** eingeschränkte Liste | Nur dieses Postfach. |
| Eines davon innerhalb eines Spaces | Nur die Postfächer des Spaces. |

Das Suchfeld sagt dir, was es durchsucht: **Gesendet durchsuchen**, **Work durchsuchen** (ein
Space) oder **Alle E-Mails durchsuchen**. Der hinzugefügte Operator ist in der Abfrage sichtbar,
du kannst ihn also entfernen. Nennt deine Abfrage schon einen Ort (`in:`, `is:`, `tag:`,
`mailbox:` oder `space:`), wird nichts hinzugefügt.

Ist eine Suche auf einen Ort begrenzt, zeigen die Ergebnisse **Stattdessen alle E-Mails
durchsuchen**. Das führt dieselben Wörter ohne den Ort (und ohne den Postfachfilter) aus.
Innerhalb eines Spaces deckt es weiterhin nur diesen Space ab; wechsle in der Seitenleiste zu
**Alle Postfächer**, um alles zu durchsuchen.

Papierkorb und Spam bleiben außen vor, außer die Abfrage verlangt sie mit `in:trash` oder
`in:spam`.

## Wörter und Phrasen

| Du tippst | Findet |
|---|---|
| `invoice` | Nachrichten mit einem Wort, das mit „invoice" beginnt (invoice, invoices, invoiced), im Betreff, im Namen oder in der Adresse des Absenders, bei den Empfängern, im Text, in einem Anhangsnamen oder im Text eines Anhangs (PDF, Word, Excel, PowerPoint, OpenDocument, Textdateien und angehängte E-Mails). |
| `invoice march` | Nachrichten, die beide Wörter enthalten, irgendwo. |
| `"march invoice"` | Genau diese Wortfolge. In Anführungszeichen ist `\"` ein Anführungszeichen und `\\` ein Backslash. |

Wörter werden vom Anfang an gefunden: `voice` findet „invoice" nicht. Groß- und Kleinschreibung
sowie Akzente spielen keine Rolle (`cafe` findet „Café"), auch mit `from:`, `to:`, `subject:`
und `filename:`. Satzzeichen trennen Wörter. Chinesische, japanische und koreanische Wörter
werden überall im Satz gefunden.

## Begriffe kombinieren

| Syntax | Bedeutung | Beispiel |
|---|---|---|
| Leerzeichen oder `AND` | Beides muss passen. | `from:anna invoice` |
| `OR` oder `\|` | Eines von beiden darf passen. `OR` schreibst du in Großbuchstaben. | `from:anna OR from:ben` |
| `-` oder `NOT` | Darf nicht passen. | `invoice -paid`, `NOT is:read` |
| `( )` | Gruppierung. | `(from:anna OR from:ben) has:attachment` |
| `{ }` | Eines davon (Kurzform von OR). | `{from:anna from:ben}` |
| `operator:( )` | Wendet den Operator auf jedes Wort darin an. | `subject:(budget draft)` = `subject:budget subject:draft` |

`OR` bindet stärker als das Leerzeichen: `a b OR c` bedeutet `a AND (b OR c)`, wie bei Gmail. Die
Suche ist nachsichtig: Eine fehlende schließende Klammer oder ein fehlendes Anführungszeichen
wird für dich ergänzt, und ein einzelnes `OR` am Ende wird ignoriert. Ein unbekanntes
`wort:wert` (zum Beispiel `foo:bar`) wird als normaler Text gesucht.

## Operatoren

Bei Operatornamen spielt die Groß- und Kleinschreibung keine Rolle. Ein Wert mit Leerzeichen
kommt in Anführungszeichen: `subject:"quarterly report"`.

### Personen und Text

| Operator | Findet | Beispiele |
|---|---|---|
| `from:` | Name oder Adresse des Absenders enthält den Wert. Ein Wert, der mit `@` beginnt, passt auf das Ende der Adresse (eine Domain). | `from:anna`, `from:anna@example.com`, `from:@example.com` |
| `to:` | Ein beliebiger Empfänger (An, Cc oder Bcc) enthält den Wert; `@domain` passt auf Empfänger bei dieser Domain. | `to:ben`, `to:@example.com` |
| `cc:` | Ein Cc-Empfänger. | `cc:carla@example.com` |
| `bcc:` | Ein Bcc-Empfänger (nur bei von dir gesendeter Mail sichtbar). | `bcc:me@example.com` |
| `subject:` | Der Betreff enthält den Wert (irgendwo in einem Wort). | `subject:invoice`, `subject:"Q3 report"` |
| `body:` | Nur der Text der Nachricht enthält das Wort oder die Wortfolge (nicht Betreff, Personen oder Anhänge). | `body:passwort`, `body:"bis bald"` |
| `filename:` | Ein Anhangsname enthält den Wert. | `filename:pdf`, `filename:contract` |
| `list:` | Die Mailinglisten-ID (Header `List-Id`) enthält den Wert; spitze Klammern werden ignoriert. | `list:news.example.com` |

### Status

| Operator | Werte (Aliase in Klammern) |
|---|---|
| `is:` | `unread`, `read`, `starred` (`flagged`), `pinned`, `muted`, `vip`, `snoozed`, `answered` (`replied`), `draft` |
| `has:` | `attachment` (`attachments`), `pdf`, `document` (`doc`: Word, OpenDocument, RTF, Pages), `spreadsheet` (`sheet`: Excel, OpenDocument, CSV, Numbers), `presentation` (`slides`: PowerPoint, OpenDocument, Keynote), `image` (`picture`), `invite` (`invites`, eine Kalendereinladung), `link` (`links`) |
| `category:` | `people` (`person`, `primary`), `notifications` (`notification`), `newsletters` (`newsletter`): der Abschnitt im [aufgeteilten Posteingang](inbox.md#aufgeteilter-posteingang) |

Beispiele: `is:unread has:attachment`, `is:vip -is:read`, `category:newsletters older_than:1m`.

Ein unbekannter Wert ist ein Fehler, zum Beispiel **Unbekannter Wert „big" für is: (probiere
unread, read, starred, pinned, muted, vip oder snoozed)**.

### Orte

| Operator | Werte | Beispiele |
|---|---|---|
| `in:` | `inbox`, `sent`, `archive` (`archived`), `trash` (`bin`), `spam` (`junk`), `drafts` (`draft`), `all` (alles außer Papierkorb und Spam) oder ein Ordner mit Name oder Pfad | `in:sent`, `in:"Clients/Acme"`, `in:Receipts` |
| `mailbox:` | Ein Postfach mit seiner Adresse | `mailbox:you@example.com` |
| `space:` | Ein Space mit seinem Namen (Groß- und Kleinschreibung egal) | `space:Work` |
| `tag:` (auch `label:`) | Ein Tag mit seinem Namen | `tag:Clients`, `label:"To do"` |

Passt ein Ordnername auf Ordner in mehreren Postfächern, findet die Suche alle. Ein Name, der auf
nichts passt, findet nichts.

### Datum

| Operator | Findet | Beispiele |
|---|---|---|
| `after:` (auch `newer:`) | An oder nach diesem Tag empfangen, ab Mitternacht. | `after:2026-01-01` |
| `before:` (auch `older:`) | Vor diesem Tag empfangen (der Tag selbst ist nicht eingeschlossen). | `before:2026-02-01` |
| `newer_than:` | Innerhalb des letzten Zeitraums empfangen. | `newer_than:7d` |
| `older_than:` | Länger als den Zeitraum her empfangen. | `older_than:1y` |

Datumsangaben schreibst du als `2026-01-31`, `2026/01/31`, `2026-1-31`, `2026/1/31` oder
`2026.01.31`. Ein vollständiger Zeitstempel wie `2026-01-31T09:00:00Z` und Unix-Sekunden
funktionieren ebenfalls. Ein Tag beginnt um Mitternacht in der Zeitzone des Hubs (in den Desktop-
und Handy-Apps in der des Geräts).

Zeiträume sind eine Zahl mit Einheit: `h` Stunden, `d` Tage, `w` Wochen, `m` Monate, `y` Jahre.
Eine einzelne Zahl bedeutet Tage (`newer_than:3` = 3 Tage).

Ein Monat Januar: `after:2026-01-01 before:2026-02-01`.

Fehler: **Ungültiges Datum „31.01." für after: (verwende JJJJ-MM-TT)**, **Ungültiges Alter „soon"
für newer_than: (verwende z. B. 7d, 2w, 3m oder 1y)**.

### Größe

| Operator | Findet | Beispiele |
|---|---|---|
| `larger:` | Nachrichten, die größer als die Größe sind. | `larger:5M`, `larger:500K` |
| `smaller:` | Nachrichten, die kleiner als die Größe sind. | `smaller:100K` |

Größen sind eine Zahl (Dezimalstellen erlaubt) mit optionalem `K`, `M` oder `G`, in
1024er-Schritten gezählt; `KB`, `MB`, `MiB` werden ebenfalls akzeptiert. Eine einzelne Zahl sind
Bytes. Beispiel: `larger:1.5M`. Fehler: **Ungültige Größe „huge" für larger: (verwende z. B. 500K
oder 5M)**.

## Beispiele

| Abfrage | Findet |
|---|---|
| `from:@example.com has:attachment newer_than:30d` | Anhänge von allen bei example.com in den letzten 30 Tagen. |
| `in:sent to:anna` | Mail, die du an Anna gesendet hast. |
| `from:anna -is:answered` | Mail von Anna, auf die du nicht geantwortet hast (das Beantwortet-Flag des Anbieters). |
| `subject:(invoice OR receipt) after:2026-01-01 -in:archive` | Rechnungen oder Belege dieses Jahres, die nicht archiviert sind. |
| `larger:10M older_than:1y` | Große alte Mail, zum Aufräumen. |
| `is:unread category:people space:Work` | Ungelesene persönliche Mail im Space Work. |
| `"order confirmation" in:trash` | Eine Wortfolge im Papierkorb. |

## Wo die Suche läuft

Postern durchsucht die Kopie deiner Mail, mit der die App verbunden ist. An den Mail-Anbieter geht
deine Suche nur, wenn du **Auf dem Server suchen** wählst.

| App | Durchsucht |
|---|---|
| Web-App | Die Kopie deiner Mail auf dem Hub. |
| Desktop- und Handy-Apps | Die eigene Kopie der App auf dem Gerät. Das funktioniert auch, wenn der Hub nicht erreichbar ist. |

Der Volltextindex enthält Betreff, Absender, Empfänger, Anhangsnamen, die ersten 256 KB des
Textes jeder Nachricht und bis zu 256 KB Text aus ihren Anhängen (64 KB je Datei; Dateien über
25 MB, verschlüsselte PDFs und Bilder werden nicht gelesen). Solange der Inhalt einer Nachricht nicht heruntergeladen ist, wird nur
ihre erste Zeile indexiert. Der Hub lädt Inhalte der letzten 30 Tage vorab herunter
(`POSTERN_BODY_CACHE_DAYS`, siehe [Konfiguration](../configuration.md)); ältere Inhalte werden
heruntergeladen, wenn du die Nachricht öffnest, und sind ab dann durchsuchbar. Suchen nach
Absender, Betreff, Datum, Größe und den übrigen Operatoren erfassen jede Nachricht, die
synchronisiert ist.

> [!NOTE]
> Der Hub behält nur dann eine vollständige Kopie deiner Mail, solange du die Web-App nutzt (und
> danach 7 Tage), außer du aktivierst **Einstellungen → Lesen und Senden → Vollständige Kopie
> meiner Mail auf meinem Hub behalten**. Kommst du nach einer längeren Pause zur Web-App zurück,
> holt der Hub zuerst auf, und die Suchergebnisse füllen sich dabei nach.

## Grenzen

- Keine unscharfe Suche und keine Wortendungen mitten im Wort: `voice` findet „invoice" nicht
  (außer mit `subject:`, `from:`, `to:` und `filename:`, die überall im Wort treffen).
- Nur die ersten 256 KB des Nachrichtentextes werden durchsucht.
- Mail, die noch nicht synchronisiert ist (ein Postfach lädt noch), wird nicht gefunden.
- Letzte Suchen bleiben auf dem Gerät. Gespeicherte Suchen liegen auf deinem Hub.
- Text in Anhängen wird nur aus Dateien gelesen, die der Hub (oder die App) heruntergeladen hat;
  große Anhänge, die erst beim Öffnen geladen werden, sind über ihren Namen auffindbar.
