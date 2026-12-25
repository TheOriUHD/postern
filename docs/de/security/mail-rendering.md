---
description: Wie Postern HTML-E-Mails bereinigt, in jeder App ohne Skripte anzeigt, Remote-Bilder über einen Proxy lädt, Tracking-Pixel entfernt und mit Links und Anhängen umgeht.
sidebar: So werden E-Mails sicher angezeigt
---

# So werden E-Mails sicher angezeigt

Eine E-Mail ist eine Webseite, die ein Fremder geschrieben hat. Diese Seite erklärt, wie
Postern HTML-E-Mails anzeigt, ohne dass sie Code ausführen, dich verfolgen, deine anderen
E-Mails lesen oder die App mit einem gefälschten Bildschirm überdecken können. Sie fasst die
Sicherheitsprüfung in
[docs/dev/mail-rendering-security.md](../../dev/mail-rendering-security.md) zusammen, die jede
Bedrohung, den Code dagegen und den Test dafür aufführt.

Die Idee: mehrere unabhängige Ebenen, damit ein Fehler in einer nicht genügt.

1. Die Engine (der Hub oder die eingebaute Engine der App im Direktmodus) bereinigt das HTML
   mit einer Positivliste.
2. Jede App zeigt das Ergebnis mit ausgeschalteten Skripten und einer strengen Content Security
   Policy an.
3. Remote-Inhalte laden nur über einen signierten Bildproxy, und nur, wenn du es erlaubst.

## Ebene 1: Bereinigung in der Engine

Bevor eine App eine Nachricht sieht, parst die Engine ihr HTML und behält nur, was auf einer
Positivliste steht. Sie parst das HTML zu einem Baum (`x/net/html` von Go), entfernt
Gefährliches und lässt dann einen zweiten Sanitizer (bluemonday) über das Ergebnis laufen.

Entfernt wird (das meiste zusammen mit seinem Inhalt):

| Was | Beispiele |
|---|---|
| Elemente, die Code ausführen oder andere Inhalte einbetten | `<script>`, `<iframe>`, `<frame>`, `<object>`, `<embed>`, `<template>`, `<slot>`, `<dialog>`, `<audio>`, `<video>`, `<canvas>`, Custom Elements |
| Formulare und Eingaben | `<form>`, `<input>`, `<button>`, `<textarea>`, `<select>` |
| Elemente, die ändern, wie die Seite lädt | `<link>`, `<meta http-equiv>`, `<base>` |
| Fremde Inhalte | SVG und MathML |
| Event-Handler | Jedes `on...`-Attribut, in jeder Schreibweise |
| Attribute, die etwas laden oder ändern | `srcdoc`, `formaction`, `ping`, `srcset`, `poster`, entferntes `background`, `xlink:href`, `is`, `popover`, `loading` |
| Attribute, die das Verhalten der Seite kapern könnten | `id` und `name` (DOM Clobbering), `autofocus`, `tabindex`, `accesskey`, `contenteditable` |

Links behalten nur Adressen mit `http:`, `https:`, `mailto:` und `tel:`, nachdem Entities,
Tabulatoren, Zeilenumbrüche und ungewöhnliche Groß- und Kleinschreibung dekodiert wurden.
Links mit `javascript:`, `vbscript:`, `data:`, `blob:` und `file:` werden entfernt. Jeder Link
bekommt `target="_blank"` und `rel="noopener noreferrer"`. Jeder `http`- und `https`-Link
bekommt außerdem `data-host`, den Host, den er wirklich öffnet (internationalisierte Namen bleiben
in ihrer `xn--`-Form), und `data-mismatch`, wenn sein Text eine andere Domain zeigt; die Apps
zeigen den Host beim Überfahren mit der Maus und fragen nach, bevor sie einen solchen Link
öffnen. `data-quote`, das den Anfang des zitierten Verlaufs markiert, und diese beiden Attribute
werden vorher aus der eingehenden Mail entfernt, damit ein Absender sie nicht setzen kann.

Auch Stylesheets werden bereinigt:

- Nur eine feste Liste von CSS-Eigenschaften bleibt. `position: fixed`, `absolute` und
  `sticky` werden abgelehnt, damit eine Nachricht keinen gefälschten Dialog über die App legen
  kann. Animationen, Filter, `pointer-events`, `zoom`, `content` und `all` stehen nicht auf der
  Liste.
- Nur `@media`- und `@supports`-Regeln bleiben. `@import`, `@font-face`, `@keyframes` und
  andere fallen weg.
- `url()` wird auf den Bildproxy umgeschrieben (wenn Remote-Bilder erlaubt sind) oder entfernt.
- Selektoren, die über die Nachricht hinausreichen könnten (`:host`, `::part`, `::slotted`,
  `/deep/`, `>>>`), fallen weg.

## Ebene 2: Anzeige in den Apps

### Web-App und Desktop-App

Die Web-App (auch innerhalb der Desktop-App) zeigt eine Nachricht auf eine von zwei Arten:

- **Inline**, in die Seite gezeichnet, sodass sie aussieht und scrollt wie der Rest der App.
  Vor dem Zeichnen prüft die App die Nachricht im Browser noch einmal gegen ihre eigene
  Positivliste von Elementen, Attributen und CSS. Die Prüfung läuft auf dem eigenen Parsing des
  HTML durch den Browser, und die geprüften Knoten werden unverändert in die Seite verschoben,
  nie wieder in Text verwandelt und neu geparst, sodass Unterschiede zwischen Parsern nichts
  an ihr vorbeischmuggeln können. Die Nachricht kommt in ihren eigenen Shadow Root, jede
  Style-Regel ist darauf begrenzt, und Paint Containment hält sie in ihrem Kasten: Sie kann
  weder Kopfzeile, Symbolleiste noch Warnungen der App gestalten oder überdecken.
- **In einem Sandbox-Frame** (`sandbox="allow-popups allow-popups-to-escape-sandbox"`): keine
  Skripte und kein Zugriff auf den Origin der App. Der Frame hat seine eigene Richtlinie
  (`default-src 'none'`, Bilder nur aus `data:`, `blob:` und deinem Hub), keinen Referrer und
  öffnet Links in einem neuen Tab.

Die App nutzt den Frame, sobald irgendetwas unbekannt ist: ein Element, Attribut oder
CSS-Feature außerhalb ihrer Liste, Inhalt im Kopf des Dokuments, Attribute am `<body>` oder mehr
als 20.000 Elemente. Sie repariert eine Nachricht nie stillschweigend.

Das Inline-Zeichnen setzt außerdem den Nachweis voraus, dass die Content Security Policy der
Seite Inline-Skripte blockiert. Die App führt beim ersten Öffnen einer Nachricht eine kleine
Probe aus; könnte ein Inline-Event-Handler laufen, nutzt jede Nachricht den Frame. (Diese Probe
verursacht in der Browser-Konsole eine Zeile „Refused to execute inline event handler". Die
Zeile bedeutet, dass der Schutz funktioniert.)

Jede HTML-Seite des Hubs trägt diese Richtlinie:

```text
default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:;
font-src 'self' data:; connect-src 'self'; frame-src 'self' blob: data:; worker-src 'self'; manifest-src 'self';
object-src 'none'; base-uri 'self'; form-action 'self' postern: mailclient: exp:; frame-ancestors 'none'
```

`script-src 'self'` ohne Inline-Skripte heißt, dass selbst HTML, das an beiden Prüfungen
vorbeigekommen ist, keinen Code ausführen könnte. Bilder dürfen nur vom Hub selbst (Proxy und
Anhänge), aus `data:` und aus `blob:` kommen.

Die Linux-App ergänzt die eigenen Schutzmaßnahmen von Electron: Seiten laufen mit
`contextIsolation`, der Chromium-Sandbox und ohne Node.js-Zugriff, und Berechtigungsanfragen
(Kamera, Mikrofon, Standort und andere) werden abgelehnt, außer für Benachrichtigungen.

### iOS und Android

Die mobile App zeigt HTML-E-Mails in einer Web-Ansicht an, die auf die Nachricht zugeschnitten
ist. Die Seite, die sie um das bereinigte HTML baut, hat diese Richtlinie:

```text
default-src 'none'; img-src data: <your Hub or the app's engine>; style-src 'unsafe-inline';
font-src data:; script-src 'none'; form-action 'none'; frame-src 'none'; base-uri 'none'
```

JavaScript läuft in der Web-Ansicht nur für ein kleines Skript, das die App selbst einschleust
(um die Höhe zu messen und Bilder zu holen oder zu ersetzen, die nicht geladen wurden); die
Richtlinie der Seite blockiert jedes Skript aus der E-Mail, und der Hub hat sie schon entfernt.
Ein Bild, das blockiert ist oder nicht geladen werden kann, erscheint wie in der Web-App als
unauffälliger Kasten mit seiner Beschreibung. Die Web-Ansicht hat keinen Dateizugriff, kann
keine Fenster öffnen und spielt keine Medien automatisch ab. Jede Navigation wird abgebrochen
und stattdessen von der App behandelt (siehe [Links](#links)). Reine Text-E-Mails werden mit
einer nativen Textansicht gezeichnet.

## Ebene 3: Remote-Bilder und Tracking

### Die Einstellung

Remote-Bilder (Bilder, die aus dem Internet geladen werden, statt an der E-Mail zu hängen)
können dem Absender verraten, wann und wo du eine Nachricht geöffnet hast. Wann sie laden,
bestimmst du in der Web-App unter **Einstellungen → Lesen & Senden → Bilder in E-Mails**:

| Option | Wert | Wann Remote-Bilder laden |
|---|---|---|
| **Jedes Mal fragen** | `block` | Nie von selbst. |
| **Von bekannten Personen laden** (Standard) | `known` | Siehe unten. |
| **Immer laden** | `allow` | Immer (weiterhin über den Proxy, mit entfernten Trackern). |

Mit **Von bekannten Personen laden** laden Bilder für:

- Personen, denen du geschrieben hast, und Absender oder Domains, die du erlaubt hast;
- die Domains deiner eigenen Postfächer;
- etablierte Absender: Der empfangende Anbieter hat geprüft, dass die E-Mail wirklich von der
  Domain des Absenders kommt (DMARC oder eine DKIM-Signatur dieser Domain), und diese Domain
  hat dir mindestens 3 E-Mails über mindestens 72 Stunden gesendet, weniger als die Hälfte
  davon im Spam.

Von selbst nie laden sie bei E-Mails im Spam, bei E-Mails mit einer Warnung wegen gefälschten
Absenders, ähnlich aussehender Domain oder fehlgeschlagener Authentifizierung und bei
unbekannten Personen auf öffentlichen Mail-Diensten wie gmail.com.

Werden Bilder zurückgehalten, zeigt die E-Mail „Bilder sind ausgeblendet, damit der Absender
nicht sieht, wann du das liest." mit **Bilder laden** (nur diese E-Mail), **Bilder immer laden
von** der Adresse des Absenders und einer Taste für die ganze Domain des Absenders. Deine
eigenen gesendeten E-Mails zeigen ihre Bilder immer.

### Der Bildproxy

Das bereinigte HTML zeigt nie direkt auf einen entfernten Server. Jede Adresse eines
Remote-Bilds wird durch einen Link zum Proxy der Engine (`/api/v1/proxy/image`) ersetzt, mit
einem geheimen Schlüssel signiert (HMAC-SHA256), sodass der Proxy nur Adressen abruft, die er
selbst geschrieben hat. Der Proxy:

- ruft nur `http`- und `https`-Adressen ab;
- lehnt private, Loopback- und Link-Local-Adressen ab, geprüft beim Verbinden, damit DNS-Tricks
  das nicht umgehen können (eine E-Mail kann deinen Hub nicht dein Heimnetz ausspähen lassen);
- folgt höchstens 3 Weiterleitungen und prüft jede;
- sendet keine Cookies und keinen Referrer, mit dem User-Agent `Postern-ImageProxy/1.0`;
- gibt nach 15 Sekunden auf und lehnt Bilder über 10 MB ab;
- prüft die tatsächlichen Bytes und liefert nur Rasterbilder aus: SVG und alles, was kein Bild
  ist, wird abgelehnt;
- liefert das Bild mit `Content-Security-Policy: default-src 'none'; sandbox`,
  `X-Content-Type-Options: nosniff` und `Referrer-Policy: no-referrer` aus;
- hält einen kleinen Cache im Arbeitsspeicher (256 Bilder, 32 MB).

Der Proxy verbirgt dein Gerät und deinen Browser vor dem Absender. Welche IP-Adresse der
Absender sieht, hängt davon ab, wo die Engine läuft:

| App | Wer das Bild abruft |
|---|---|
| Web-App | Dein Hub. Der Absender sieht die IP-Adresse des Hubs. |
| Desktop- und mobile Apps im Direktmodus | Die eingebaute Engine der App auf deinem Gerät. Der Absender sieht die IP-Adresse deines Geräts, aber keine Cookies, keinen Referrer und keine Browserdetails. |

### Tracking-Pixel

Bilder, die nur dafür da sind zu melden, dass du eine Nachricht geöffnet hast, werden bei der
Bereinigung entfernt, auch wenn Bilder erlaubt sind:

- Bilder bekannter Tracking-Dienste (zum Beispiel HubSpot, Mixmax, Superhuman, Bananatag,
  Google Analytics und mehrere Mailinglisten-Plattformen);
- Bilder unter typischen Tracking-Pfaden wie `/track/open`, `/wf/open`, `/email/open`;
- Bilder von höchstens 1 mal 1 Pixel und versteckte Bilder.

Was der Tracking-Schutz nicht kann: Sobald du Bilder für einen Absender lädst, können sie
melden, dass die E-Mail geöffnet wurde. Bei erlaubten Bildern können CSS-Regeln weiterhin
Bildladevorgänge über den Proxy auslösen, sodass ein Absender erfahren könnte, welche Regel
gegriffen hat. Regeln greifen nur innerhalb der Nachricht selbst, sie können also nur etwas
über den eigenen Inhalt der Nachricht erfahren.

## Links

- Links öffnen sich außerhalb der E-Mail: in einem neuen Browser-Tab in der Web-App, in deinem
  Standardbrowser aus der Desktop-App (die nur `http`-, `https`- und `mailto`-Links
  weitergibt) und in einem In-App-Browser-Blatt unter iOS und Android.
- `mailto:`-Links öffnen das Schreibfenster von Postern mit ausgefüllter Adresse. Es wird
  nichts gesendet, bis du auf **Senden** tippst.
- Beim Folgen eines Links wird kein Referrer gesendet (`rel="noreferrer"` und
  `Referrer-Policy: no-referrer`), und die geöffnete Seite bekommt keinen Zugriff auf die App
  (`noopener`).
- Auf Mobilgeräten öffnen `tel:`- und `sms:`-Links die eigenen Apps des Handys. Ein langer
  Druck auf einen Link zeigt die Systemvorschau mit Öffnen, Kopieren und Teilen.

## Phishing-Prüfung

Der Hub und die Mail-Engines in den Apps prüfen empfangene E-Mails auf die üblichen Anzeichen einer
Fälschung. Dafür wird kein fremder Dienst gefragt.

| Anzeichen | Beispiel |
|---|---|
| Der Name eines bekannten Unternehmens auf einer Adresse, die ihm nicht gehört | „DHL Paket“ von `info@dhl.paket-status.x7kqz2.top`, „PayPal“ von einer gmail.com-Adresse |
| Eine Domain, die einer bekannten ähnlich sieht | `paypa1.com` oder `paypal.com` mit einem kyrillischen Buchstaben |
| Ein Anzeigename, der sich als andere Adresse ausgibt | „service@paypal.com“ von `x@example.net` |
| Eine ausgedachte Domain, bei der ersten Nachricht eines Absenders | `x7kqz2.top` |
| Der Name eines deiner Kontakte, von einer Adresse, die er nie benutzt hat | |
| Fehlgeschlagene Absender-Authentifizierung (DMARC oder SPF und DKIM zusammen) | |
| Links, die verbergen, wohin sie führen | eine bloße IP-Adresse, `paypal.com.secure-check.top`, `https://paypal.com@evil.example` |
| Links, deren Text eine andere Adresse zeigt als die, zu der sie führen | |
| Antworten, die an eine andere Organisation gehen als die des Absenders | nicht bei Mailinglisten, No-Reply-Absendern und Personen, denen du schon schreibst |

Ein Anzeichen allein kann einen harmlosen Grund haben und ergibt höchstens **Verdächtig**. Mehrere
zusammen oder der Name eines Unternehmens in der ersten Nachricht eines Unbekannten ergeben
**Möglicher Betrug**. Schwache Anzeichen allein (der Text eines Links, eine andere Antwortadresse,
eine erste Nachricht) zeigen einen Hinweis in der Nachricht, aber keine Markierung in der Liste. So
sieht das aus: [Gefälschte Mails](../using/reading.md#gefälschte-mails).

Es zählen nur die Prüfergebnisse, die dein eigener Anbieter hinzugefügt hat: Ein Absender kann einen
Fehlschlag nicht mit einem eigenen „pass“-Header verdecken. Die Prüfung kennt rund 50 Unternehmen,
deren Namen oft missbraucht werden. Jede Fälschung erkennt sie nicht.

Die optionale [Bewertung durch KI](../using/reading.md#eine-zweite-meinung-von-der-ki) ist
standardmäßig aus. Sie sendet Teile von E-Mails unbekannter Absender an den KI-Anbieter, den du
gewählt hast, und kann diese Prüfungen nur ergänzen.

## Anhänge

- Anhänge werden verschlüsselt auf dem Hub gespeichert (siehe
  [Verschlüsselung im Ruhezustand](encryption.md)).
- Lädst du einen Anhang herunter, werden Dateien, die als JavaScript, HTML, XML, SVG, CSS oder
  WebAssembly deklariert sind, als `application/octet-stream` gesendet, damit der Browser sie
  speichert, statt sie auszuführen oder anzuzeigen. Alle Downloads tragen
  `X-Content-Type-Options: nosniff` und `Content-Security-Policy: sandbox`.
- Nur Bilder und PDFs werden inline angezeigt.
- Die Desktop-App öffnet nur Anhänge von deinem Hub und zeigt riskante Dateitypen nur im Ordner
  an, statt sie zu öffnen.

## Was übrig bleibt

Aus der Prüfung, die bekannten Grenzen:

- **Ein Browserfehler** in Shadow DOM, CSS Containment oder der Content Security Policy liegt
  außerhalb der Kontrolle von Postern. Inline gezeigte E-Mails teilen sich den Origin der App,
  ein solcher Fehler könnte also deine Sitzung erreichen; der Sandbox-Frame nicht. Das ist der
  Preis des Inline-Zeichnens.
- **Fälschungen im eigenen Kasten der Nachricht.** Eine E-Mail kann weiterhin etwas zeichnen,
  das wie die Oberfläche der App aussieht, etwa ein gefälschtes Abzeichen oder gefälschte
  Tasten, aber nur in ihrem eigenen Bereich, nie über der echten Kopfzeile, Symbolleiste oder
  den Warnungen.
- **Tracking, nachdem du Bilder geladen hast**, wie oben beschrieben.
- **Das Schreiben** (der Rich-Text-Editor) war nicht Teil der ausführlichen Prüfung.

Um ein Problem zu melden, siehe [Sicherheitslücke melden](../security.md#sicherheitslücke-melden).
