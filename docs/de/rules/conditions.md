---
description: Jede Regelbedingung und Ausnahme mit Feldern, Operatoren und Wertformaten, die Mustersyntax, wie Adressen und Header verglichen werden, automatische E-Mails und die Uhrzeit.
sidebar: Bedingungen
---

# Bedingungen und Ausnahmen

Bedingungen legen fest, auf welche Nachrichten eine Regel wirkt. Diese Seite listet jede
Bedingung, ihre Operatoren und was genau sie vergleicht. Ausnahmen verwenden dieselben
Bedingungen.

## So werden Bedingungen kombiniert

- Unter **Wenn** gilt eine Regel, wenn **alle zutreffen** (Standard) oder **mindestens eine
  zutrifft**. Die Auswahl erscheint, sobald die Regel zwei oder mehr Bedingungen hat.
- Unter **Außer wenn** gilt die Regel nicht, wenn **eine** Ausnahme zutrifft.
- Unter **Erweitert: mit einer Suche abgleichen** steht eine optionale Suche in derselben Sprache
  wie das Suchfeld (`from:`, `to:`, `subject:`, `has:attachment`, `list:`, `-word`, `OR`, siehe
  [Suche](../using/search.md)). Ist sie gesetzt, muss eine Nachricht zur Suche **und** zu den
  Bedingungen passen. Eine Regel kann auch nur eine Suche und keine Bedingungen haben.

Eine Regel trifft also zu, wenn die Suche passt (falls es eine gibt) **und** die Bedingungen
zutreffen **und** keine Ausnahme zutrifft.

| Limit | Wert |
|---|---|
| Bedingungen pro Regel | 20 |
| Ausnahmen pro Regel | 20 |
| Länge eines Textwerts | 1 bis 500 Zeichen |
| Länge eines Header-Namens | bis zu 100 Zeichen |
| Länge der Suche | bis zu 2.000 Zeichen |

Textwerte werden gekürzt: Leerzeichen am Anfang und am Ende werden beim Speichern entfernt.

## Die Bedingungen

| Bedingung | Im Editor | Wert |
|---|---|---|
| [Adresse](#adresse) | **Adresse** | Ein Teil (Von, An, ...), ein Operator und ein Text |
| [Text](#text) | **Text** | Betreff, Nachrichtentext oder Name des Anhangs, ein Operator und ein Text |
| [Header](#header) | **Header** | Ein Header-Name, ein Operator und (außer bei „vorhanden“ oder „fehlt“) ein Text |
| [Anhänge](#anhänge) | **Anhänge** | **Hat Anhänge** oder **Hat keine Anhänge** |
| [Größe](#größe) | **Größe** | **Größer als** oder **Kleiner als** eine Zahl in KB |
| [Empfangszeit](#empfangszeit) | **Empfangszeit** | Wochentage und ein Zeitfenster |
| [Alter](#alter) | **Alter** | **Älter als** oder **Neuer als** eine Zahl von Stunden, Tagen, Wochen oder Monaten |
| [Empfangsdatum](#empfangsdatum) | **Empfangsdatum** | Ein erster Tag, ein letzter Tag oder beide |
| [Ist eine Antwort](#ist-eine-antwort) | **Ist eine Antwort** | **Ist eine Antwort** oder **Ist keine Antwort** |
| [Automatisch gesendet](#automatisch-gesendet) | **Automatisch gesendet** | **Automatisch gesendet (Newsletter, Benachrichtigungen)** oder **Von einer Person gesendet** |

Alle Textvergleiche ignorieren Groß- und Kleinschreibung.

### Adresse

Vergleicht die Adressen in einem Teil der Nachricht.

| Teil | Im Editor | Welche Adressen |
|---|---|---|
| `from` | **Von** | Der Absender |
| `to` | **An** | Jede Adresse in An |
| `cc` | **Cc** | Jede Adresse in Cc |
| `reply_to` | **Antwort an** | Jede Adresse in Antwort an (Reply-To) |
| `any_recipient` | **An oder Cc** | Jede Adresse in An und Cc zusammen. Bcc ist in empfangenen E-Mails nicht sichtbar. |

| Operator | Im Editor | Trifft zu, wenn |
|---|---|---|
| `contains` | **enthält** | Eine der Adressen den Text enthält, in der Adresse **oder** im Anzeigenamen. `acme` trifft auf `Acme Billing <billing@example.com>` zu. |
| `not_contains` | **enthält nicht** | **Keine** der Adressen den Text enthält, weder in der Adresse noch im Namen. Ein Teil ohne Adressen (ein leeres Cc) trifft zu. |
| `equals` | **ist** | Eine der Adressen genau dem Text entspricht, zum Beispiel `billing@acme.com`. Der Anzeigename wird nicht verglichen. |
| `domain` | **ist bei Domain** | Eine der Adressen bei dieser Domain **oder einer ihrer Subdomains** liegt. `acme.com` trifft auf `a@acme.com` und `a@mail.acme.com` zu, nicht auf `a@notacme.com`. Ein führendes `@` wird ignoriert, `@acme.com` funktioniert also auch. |
| `regex` | **entspricht Muster** | Das [Muster](#muster) auf `Name <Adresse>` oder auf die reine Adresse passt. |

Adressen werden so verglichen, wie sie in der Nachricht stehen. Ein `+tag` ist hier Teil der
Adresse: **ist** `you@example.com` trifft nicht auf `you+shop@example.com` zu, **enthält** `you`
aber schon.

### Text

| Teil | Im Editor | Was verglichen wird |
|---|---|---|
| `subject` | **Betreff** | Die Betreffzeile |
| `body` | **Nachrichtentext** | Der Nur-Text-Teil der Nachricht. Eine Nachricht, die nur HTML hat, wird zuerst in Text umgewandelt. |
| `attachment_name` | **Name des Anhangs** | Der Dateiname jedes Anhangs. Inline-Bilder ohne Namen zählen nicht. |

| Operator | Im Editor | Trifft zu, wenn |
|---|---|---|
| `contains` | **enthält** | Der Text irgendwo vorkommt |
| `not_contains` | **enthält nicht** | Der Text nirgends vorkommt. Bei **Name des Anhangs**: Kein Anhangsname enthält ihn, das schließt Nachrichten ohne Anhänge ein. |
| `equals` | **ist** | Der ganze Wert genau dem Text entspricht (Leerzeichen an den Enden werden ignoriert) |
| `starts_with` | **beginnt mit** | Der Wert mit dem Text beginnt (Leerzeichen und Zeilenumbrüche am Anfang werden ignoriert) |
| `ends_with` | **endet mit** | Der Wert mit dem Text endet (Leerzeichen und Zeilenumbrüche am Ende werden ignoriert) |
| `regex` | **entspricht Muster** | Das [Muster](#muster) irgendwo im Wert passt |

Bei **Name des Anhangs** trifft die Bedingung zu, wenn **einer** der Anhänge passt (außer bei
**enthält nicht**, siehe oben).

### Header

Vergleicht einen beliebigen Header der Nachricht, etwa `List-Id`, `X-Spam-Flag` oder
`Authentication-Results`. Der Editor schlägt `List-Id`, `List-Unsubscribe`, `Auto-Submitted`,
`Precedence`, `X-Spam-Flag`, `X-Mailer` und `Authentication-Results` vor, du kannst aber jeden
Namen eingeben. Beim Namen wird nicht zwischen Groß- und Kleinschreibung unterschieden (`list-id`
ist dasselbe wie `List-Id`), und er wird ohne Doppelpunkt geschrieben. Er darf druckbare
ASCII-Zeichen außer `:` enthalten.

| Operator | Im Editor | Trifft zu, wenn |
|---|---|---|
| `exists` | **ist vorhanden** | Die Nachricht diesen Header hat (kein Wert nötig) |
| `not_exists` | **fehlt** | Die Nachricht diesen Header nicht hat |
| `contains` | **enthält** | Ein Wert des Headers den Text enthält |
| `equals` | **ist** | Ein Wert des Headers genau dem Text entspricht (Leerzeichen an den Enden werden ignoriert) |
| `regex` | **entspricht Muster** | Das [Muster](#muster) irgendwo in einem Wert passt |

Ein Header, der mehrfach vorkommt (wie `Received`), trifft zu, wenn einer seiner Werte passt.
`From`, `To`, `Cc`, `Reply-To`, `Subject` und `In-Reply-To` kannst du immer verwenden, auch wenn
die gespeicherte Kopie der Nachricht keinen Header-Block hat. Die Adress-Header werden dann in der
Form `Name <Adresse>` verglichen, mehrere Adressen durch `, ` getrennt.

#### Bedingungen, die den Nachrichtentext brauchen

Der Hub speichert von jeder Nachricht einige Header, ohne den Nachrichtentext herunterzuladen:
`From`, `To`, `Cc`, `Reply-To`, `Subject`, `Message-Id`, `In-Reply-To`, `References`, `List-Id`,
`List-Unsubscribe`, `List-Unsubscribe-Post`, `Auto-Submitted`, `Precedence`,
`X-Auto-Response-Suppress` und `Authentication-Results`. Bedingungen darauf und auf alles andere
auf dieser Seite außer den zwei folgenden werden in dem Moment entschieden, in dem die Nachricht
eintrifft.

Diese brauchen die vollständige Nachricht:

- **Text** mit **Nachrichtentext** oder **Name des Anhangs** (bei einer Nachricht ohne Anhänge ist
  **Name des Anhangs** sofort entschieden),
- **Header** mit jedem anderen Header-Namen.

Für eine solche Regel lädt der Hub den Nachrichtentext im Hintergrund und entscheidet dann, meist
innerhalb weniger Sekunden. Regeln, die den Nachrichtentext nicht brauchen, werden dadurch nie
aufgehalten. Daraus folgen zwei Dinge:

- Regeln unterhalb einer wartenden Regel warten ebenfalls, aber nur, wenn die wartende Regel sie
  stoppen könnte (sie ist Live und hat **Regeln darunter überspringen** oder einen Schritt, der
  die Nachricht wegnimmt).
- Eine so spät entschiedene Regel kann nicht mehr ändern, ob du eine Benachrichtigung bekommst
  oder in welchem Posteingangs-Tab die Nachricht landet. Im Aktivitätsprotokoll zeigen die
  Schritte **Mich benachrichtigen** und **Posteingangs-Tab** einer solchen Regel **Übersprungen**
  mit „Entschieden, nachdem die Nachricht gemeldet wurde (die Regel brauchte den
  Nachrichtentext)“. Alles andere läuft normal.

Lässt sich der Nachrichtentext nicht laden (der Anbieter ist nicht erreichbar, das Postfach
verlangt eine neue Anmeldung), versucht der Hub es nach 30 Sekunden, 2, 10 und 30 Minuten, 1, 3,
6, 12 und 12 Stunden erneut. Nach 10 Versuchen (etwa zwei Tagen) gibt er auf und schreibt für
jede wartende Regel einen Eintrag **Fehlgeschlagen**: „Der Nachrichtentext konnte nicht geladen
werden: ...“.

### Anhänge

**Hat Anhänge** oder **Hat keine Anhänge**, so wie dein Mail-Anbieter es meldet. Sobald der
Nachrichtentext bekannt ist, gilt eine Nachricht mit irgendeinem Anhangsteil als Nachricht mit
Anhängen.

### Größe

**Größer als** oder **Kleiner als** eine Größe in KB (1 KB = 1.024 Byte), von 1 bis 1.000.000. Die
Größe ist die der ganzen Nachricht, wie der Anbieter sie meldet, einschließlich der Anhänge. Eine
Nachricht, die genau die angegebene Größe hat, trifft auf keines von beiden zu.

### Empfangszeit

Trifft auf Nachrichten zu, die an bestimmten Wochentagen innerhalb eines Zeitfensters empfangen
wurden.

- **Tage**: wähle einen oder mehrere von So bis Sa.
- **von** und **bis**: Uhrzeiten im 24-Stunden-Format `HH:MM`. Beide Grenzen sind eingeschlossen.
- Liegt **bis** vor **von**, reicht das Fenster über Mitternacht: **von** `18:00` **bis** `08:00`
  bedeutet 18:00 bis 23:59 und 00:00 bis 08:00. Der Editor sagt dann „Geht über Mitternacht.“
- Der Wochentag ist der des Moments, in dem die Nachricht eintraf. Bei Mo bis Fr und 18:00 bis
  08:00 trifft eine Nachricht am Samstag um 02:00 nicht zu, weil der Samstag nicht gewählt ist.

Die Zeit ist der Zeitpunkt, zu dem dein Anbieter die Nachricht empfangen hat (zum Beispiel das
interne Datum bei IMAP), oder der `Date`-Header der Nachricht, wenn der Anbieter keinen meldet.

**Zeitzone.** Die Zeiten werden in der Zeitzone gelesen, die unter **Einstellungen → Regeln →
Limits und Speicher → Zeitzone für „Empfangszeit“** eingestellt ist. Der Standard, **Zeitzone
deines Hubs**, ist die Zeitzone des Rechners oder Containers, auf dem der Hub läuft.

> [!IMPORTANT]
> Das Docker-Compose-Setup lässt den Hub in UTC laufen, solange du `TZ` nicht in `.env` setzt.
> Wirken deine Zeitfenster um einige Stunden verschoben, wähle in den Regel-Einstellungen deine
> Zeitzone (zum Beispiel `Europe/Berlin`). Eine Desktop- oder Mobil-App, die Regeln ausführt,
> während der Hub nicht da ist, verwendet ihre eigene Zeitzone.

### Alter

**Älter als** oder **Neuer als** eine Zahl (1 bis 1.000) von **Stunden**, **Tagen**, **Wochen**
oder **Monaten**, zurückgerechnet ab dem Moment, in dem die Regel läuft. Monate sind
Kalendermonate: „älter als 1 Monat“ am 31. März heißt vor dem 28. Februar (oder 29. in einem
Schaltjahr) empfangen, in der Zeitzone unten. Eine genau an der Grenze empfangene Nachricht zählt
als älter.

**Älter als** ergibt nur Sinn für eine Regel, die auf Mails läuft, die du schon hast: eine Regel,
die [regelmäßig](triggers.md#regelmäßig) läuft oder [wenn du sie startest](triggers.md#wenn-ich-sie-starte).
Bei einer Regel für neue oder gesendete Mails sagt das Speichern: "Mail is never older than that
when it arrives or is sent: let the rule run every so often (periodic) or only when you run it".
Als Ausnahme (**Außer wenn**) ist es überall erlaubt.

### Empfangsdatum

Passt auf Nachrichten, die ab einem ersten Tag, bis zu einem letzten Tag oder dazwischen (beide
Tage eingeschlossen) empfangen wurden. Tage sind ganze Tage in der Zeitzone unten, in der API als
`YYYY-MM-DD` geschrieben. Der letzte Tag darf nicht vor dem ersten liegen.

**Alter** und **Empfangsdatum** verwenden die Zeit, zu der der Anbieter die Nachricht empfangen
hat (wie bei [Empfangszeit](#empfangszeit)), und die Zeitzone der Regeln aus **Einstellungen →
Regeln → Limits und Speicher**.

### Ist eine Antwort

**Ist eine Antwort** trifft auf eine Nachricht zu, die einen `In-Reply-To`-Header hat oder deren
Betreff mit `Re:`, `AW:`, `SV:`, `Antw:` oder `WG:` beginnt (in beliebiger Schreibweise,
Leerzeichen vor dem Doppelpunkt sind erlaubt). **Ist keine Antwort** trifft auf alle anderen zu.

### Automatisch gesendet

**Automatisch gesendet (Newsletter, Benachrichtigungen)** trifft auf eine Nachricht zu, bei der
mindestens eines davon gilt:

- ein `Auto-Submitted`-Header mit einem anderen Wert als `no` (Abwesenheitsnotizen und andere
  automatische Antworten, von Programmen gesendete E-Mails),
- ein `List-Id`-Header (Mailinglisten),
- ein `List-Unsubscribe`-Header (Newsletter und die meiste Werbung),
- ein `Precedence`-Header mit `bulk`, `list` oder `junk`.

**Von einer Person gesendet** trifft auf Nachrichten zu, bei denen nichts davon gilt. Alle vier
Header werden mit jeder Nachricht gespeichert, diese Bedingung ist also sofort entschieden.

## Muster

**entspricht Muster** verwendet reguläre Ausdrücke in der
[RE2-Syntax](https://github.com/google/re2/wiki/Syntax), der Syntax von Go. Sie unterscheiden
nie zwischen Groß- und Kleinschreibung und laufen in linearer Zeit, ein Muster kann den Hub also
nicht ausbremsen.

- Ein Muster passt irgendwo im Wert. Mit `^` und `$` legst du Anfang und Ende fest:
  `^invoice` gegenüber `invoice`.
- Alternativen: `invoice|receipt`. Zeichenklassen: `[0-9]{6}`. Punkte maskieren: `acme\.com`.
- Look-ahead und Look-behind (`(?=...)`, `(?<=...)`) sowie Rückverweise (`\1`) werden nicht
  unterstützt.

Der Hub prüft das Muster beim Speichern. Ein ungültiges wird mit „Kein gültiger regulärer
Ausdruck:“ und dem Grund abgelehnt, zum Beispiel `missing closing )`. Der Editor markiert ein
Muster, das er nicht lesen kann, schon vor dem Speichern mit „Dieses Muster ist ungültig.“

| Ziel | Bedingung |
|---|---|
| Jeder Absender bei einer Firma und ihren Subdomains | Adresse, Von, ist bei Domain, `acme.com` |
| Rechnungen mit einer Nummer im Betreff | Text, Betreff, entspricht Muster, `invoice\s*#?\d+` |
| PDF-Anhänge | Text, Name des Anhangs, endet mit, `.pdf` |
| Von deinem Anbieter als Spam markierte E-Mails | Header, `X-Spam-Flag`, ist, `YES` |
| E-Mails, die DMARC nicht bestanden haben | Header, `Authentication-Results`, enthält, `dmarc=fail` |
| E-Mails außerhalb der Arbeitszeit | Empfangszeit, Mo bis Fr, von `18:00` bis `08:00` |
| Newsletter | Automatisch gesendet, Automatisch gesendet (Newsletter, Benachrichtigungen) |

## Meldungen des Editors

| Meldung | Bedeutung |
|---|---|
| Gib einen Suchbegriff ein. | Ein Textwert ist leer. |
| Verwende höchstens 500 Zeichen. | Ein Textwert ist zu lang. |
| Dieses Muster ist ungültig. | Das Muster lässt sich nicht lesen. |
| Gib einen Header-Namen ein. | Eine Header-Bedingung ohne Namen. |
| Gib eine Größe zwischen 1 und 1.000.000 KB ein. | Die Größe liegt außerhalb des Bereichs. |
| Wähle mindestens einen Tag. | Eine Zeitbedingung ohne Wochentage. |
| Gib eine Uhrzeit ein. | Eine Uhrzeit fehlt. |
| Füge eine Bedingung hinzu oder unter „Erweitert“ eine Suche. | Die Regel hat weder das eine noch das andere. |
| Verwende höchstens 20 Bedingungen. / Verwende höchstens 20 Ausnahmen. | Zu viele Zeilen. |
| Dafür wird der Nachrichtentext gebraucht, deshalb läuft die Regel möglicherweise etwas später. | Ein Hinweis, kein Fehler: siehe [oben](#bedingungen-die-den-nachrichtentext-brauchen). |
