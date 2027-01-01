---
description: Schreiben, Antworten und Weiterleiten in Postern, die Absenderadresse wählen, Signaturen, Anhänge und ihr Größenlimit, Entwürfe auf jedem Gerät, Formatierung und Adressvorschläge.
sidebar: Verfassen
---

# Verfassen, antworten und weiterleiten

Diese Seite behandelt das Schreiben von Mail: das Schreibfenster, Antworten und Weiterleitungen,
von welcher Adresse eine Nachricht rausgeht, Signaturen, Anhänge, Entwürfe und Formatierung.
Später senden, Senden rückgängig machen, Vorlagen und Erinnerungen zum Nachfassen haben eine
eigene Seite: [Zurückstellen, später senden und nachfassen](later.md).

## Neue Nachricht schreiben

Klicke oben in der Seitenleiste auf **Neue E-Mail** oder drücke `C`. Das Schreibfenster öffnet
sich in der Ecke des Fensters. Seine Titelleiste hat:

| Schaltfläche | Was sie bewirkt |
|---|---|
| **Minimieren** | Klappt das Fenster zu einer Leiste unten zusammen. Der Entwurf wird vorher gespeichert. |
| **Vollbild** / **Vollbild beenden** | Deckt die App mit dem Schreibfenster ab. |
| **Schließen und als Entwurf behalten** (`Esc`) | Schließt das Fenster. Die Nachricht bleibt in den **Entwürfen**. |

Du kannst mehrere Schreibfenster gleichzeitig offen haben; jedes ist ein eigener Entwurf.

Die Felder sind **Von**, **An**, **Betreff** und die Nachricht. **Cc/Bcc** neben Von zeigt die
Felder **Cc** und **Bcc**.

Sende mit **Senden** oder `⌘Enter` (macOS) / `Ctrl+Enter`. Unter **Einstellungen → Lesen und
Senden → Senden mit** kannst du stattdessen `Enter` wählen; dann beginnt `Shift+Enter` eine neue
Zeile.

Vor dem Senden prüft Postern zwei Dinge und fragt nach, bevor es weitergeht:

- **Anhang vergessen?** **Deine Nachricht erwähnt einen Anhang, aber es ist nichts angehängt.**
- **Ohne Betreff senden?** **Nachrichten ohne Betreff werden leicht übersehen.**

Wähle **Trotzdem senden** oder geh zurück zur Nachricht. Eine Nachricht ohne Empfänger wird nicht
gesendet: **Füge mindestens einen Empfänger hinzu.** Ein Eintrag, der keine Adresse ist, wird im
Feld markiert (**Keine E-Mail-Adresse**) und stoppt das Senden: **„anna@" ist keine
E-Mail-Adresse. Korrigiere oder entferne sie.**

Nach **Senden** wartet die Nachricht die Zeit für „Rückgängig", bevor sie rausgeht (standardmäßig
10 Sekunden), und die Meldung sagt **Wird gesendet…** mit **Rückgängig**. Siehe
[Senden rückgängig machen](later.md#senden-rückgängig-machen).

## Antworten und weiterleiten

In einer geöffneten Unterhaltung:

| Aktion | Schaltfläche | Taste |
|---|---|---|
| Dem Absender antworten | **Antworten** | `R` |
| Allen antworten | **Allen antworten** | `A` |
| Weiterleiten | **Weiterleiten** | `F` |

Das Feld unter der Unterhaltung (**Antworten…** oder **Allen antworten…**) startet direkt dort
eine schnelle Antwort. Welche davon es startet, stellst du unter **Einstellungen → Lesen und
Senden → Standardantwort** ein. Eine Antwort hat kein Betrefffeld, außer du öffnest sie in voller
Größe; der Betreff wird „Re: …". Hast du für diese Unterhaltung schon einen Entwurf, öffnet
Postern ihn (**Entwurf fortsetzen…**) statt eines neuen.

Eine Antwort zitiert die Nachricht, auf die du antwortest. Zitierter Text ist hinter **Zitierten
Text anzeigen** eingeklappt; du kannst ihn öffnen, um ihn zu bearbeiten (**Zitierten Text
bearbeiten**). Lässt sich das Original nicht laden, siehst du **Die Nachricht, auf die du
antwortest, konnte nicht geladen werden. Deine Antwort kann trotzdem rausgehen, ohne den
zitierten Text.**

Eine Weiterleitung enthält die ursprüngliche Nachricht und ihre Anhänge: **Die ursprünglichen
Anhänge werden mitgesendet.** Klicke auf **Weglassen**, um nur den Text weiterzuleiten. Jeder
ursprüngliche Anhang darf bis zu 50 MB groß sein; ein größerer stoppt das Senden mit **Der Anhang
„…" ist zu groß zum Weiterleiten.**

Um auf eine frühere Nachricht einer Unterhaltung zu antworten, nutze das eigene Menü dieser
Nachricht: **Antworten**, **Allen antworten** oder **Weiterleiten**.

## Identitäten und Absenderadresse

Eine **Identität** ist eine Adresse, von der du sendest, mit eigenem Namen, eigener
Antwortadresse und eigenen Signaturen. Jedes Postfach hat mindestens eine Identität, seine eigene
Adresse. Weitere fügst du unter **Einstellungen → Identitäten** mit **Adresse
hinzufügen** hinzu (zum Beispiel einen Alias wie `info@example.com`). Dein Mail-Anbieter muss Mail
von dieser Adresse über dieses Postfach akzeptieren; sonst scheitert das Senden mit dem Fehler des
Anbieters.

Für jede Identität kannst du festlegen:

| Einstellung | Was sie bewirkt |
|---|---|
| **Name** | Der Name, den Leute neben der Adresse sehen. |
| **Antwortadresse** | Optional. Antworten auf deine Nachrichten gehen stattdessen an diese Adresse. |
| **Signatur für neue E-Mails** / **Für Antworten und Weiterleitungen** | Welche deiner [Signaturen](#signaturen) unter dem Text steht, oder keine. **In Antworten steht die Signatur** über oder unter dem zitierten Text. |
| **Als Standard festlegen** | Die Adresse, die für das Postfach genutzt wird, wenn nichts anderes entscheidet. |

Den eigenen Absendernamen des Postfachs legst du unter **Einstellungen → Postfächer →
Absendername** fest.

Das Menü **Von** im Schreibfenster listet jede Adresse auf, jeweils mit der Farbe ihres Postfachs. Postern wählt mit **Smart From** eine für dich aus, im Menü als **vorgeschlagen**
markiert:

1. Bei einer Antwort oder Weiterleitung die Adresse, an die das Original gesendet wurde (auch mit
   Plus-Adressierung oder einer Catch-all-Domain), oder die Adresse, von der du es gesendet hast,
   wenn du auf deine eigene Nachricht antwortest.
2. Die Adresse, die du zuletzt für Mail an diese Empfänger benutzt hast, dann für deren
   Firmendomain, sobald du mindestens dreimal dorthin geschrieben hast.
3. Die Standardidentität des Postfachs (das, in dem das Original liegt, oder das, das du gerade
   ansiehst).
4. Deine erste Identität.

Du kannst jederzeit eine andere wählen. Wählst du eine Adresse und schreibst an die Domain des
Empfängers gewöhnlich von einer anderen, sagt Postern **Du schreibst an example.com meistens von
you@example.com.** mit einer Schaltfläche **Wechseln**.

## Signaturen

Deine Signaturen stehen in einer Liste unter **Einstellungen → Signaturen**, und jede Adresse
wählt daraus. Dieselbe Signatur kann für mehrere Adressen gelten; wenn du sie änderst, ändert sie
sich überall, wo sie verwendet wird.

- **Neue Signatur** beginnt mit **Name und Grußformel**, **Firma** (Name, Funktion, Firma,
  Telefon, Website, Pflichtangaben), **Handschriftlich** oder **Leer**. Alles davon ist
  gewöhnlicher Text zum Ändern.
- **Zeichnen** öffnet ein weißes Blatt, auf dem du mit Finger, Stift oder Maus unterschreibst; ein
  Foto oder Scan deiner Unterschrift geht auch. **Bild hinzufügen** setzt ein Logo ein.
- **Verwendet von** im Editor listet jede Adresse mit **Neue E-Mails** und **Antworten und
  Weiterleitungen** auf, dazu **Für alle Adressen verwenden**.
- Die Liste zeigt jede Signatur so, wie Empfänger sie sehen, mit den Adressen, die sie verwenden.
  **Umbenennen …**, **Duplizieren** und **Löschen …** stehen im Menü. Beim Löschen steht da,
  welche Adressen sie verwendet haben; sie haben dort danach keine Signatur mehr, und
  **Rückgängig** holt sie zurück.

Die Signaturen einer Adresse wählst du auch auf ihrer Seite unter **Einstellungen →
Identitäten**. Platz ist für 100 Signaturen. Die Liste braucht einen Hub mit dieser Funktion; mit
einem älteren Hub behält jede Adresse ihre eigenen Signaturen unter **Einstellungen →
Identitäten und Signaturen**. Eine ältere App an einem neueren Hub funktioniert weiter: Sie zeigt
die Signaturen, die eine Adresse verwendet, und was du dort änderst, ändert dieselbe Signatur
überall. Was sie entfernt, wird nur von dieser Adresse genommen.

Im Schreibfenster erscheint die Signatur nach einem Strich unter deinem Text. Daneben sitzen zwei
Schaltflächen:

- **Signatur für diese Nachricht bearbeiten**: ändert sie nur für diese Nachricht.
- **Signatur bei dieser Nachricht weglassen**: entfernt sie. **Weitere Optionen → Meine Signatur
  hinzufügen** bringt sie zurück.

Das Signaturmenü im Schreibfenster listet alle deine Signaturen auf, die der Adresse zuerst, und
keine. Wenn du die Absenderadresse wechselst, wechselt auch die Signatur, außer du hast sie für
diese Nachricht geändert.

## Eigene Mail signieren

Eine digitale Signatur (S/MIME) zeigt den Empfängern, dass eine Nachricht wirklich von dir
kommt und unterwegs nicht verändert wurde. Verschlüsselt wird dabei nichts.

1. Besorge dir bei einem Zertifikatsanbieter ein E-Mail-Zertifikat für deine Adresse. Du
   bekommst eine `.p12`- oder `.pfx`-Datei und ein Passwort.
2. Öffne auf irgendeinem Gerät oder im Web **Einstellungen → Digitale Signaturen**, füge die
   Datei hinzu und gib das Passwort ein.

Das ist alles. Mail von dieser Adresse wird jetzt signiert, egal wo du sie schreibst, auch wenn
sie später gesendet wird. Der Schalter **Signiert** neben **Von** schaltet das Signieren für eine
einzelne Nachricht aus.

- Dein Hub bewahrt das Zertifikat verschlüsselt auf und gibt es an die Apps weiter, in denen du
  angemeldet bist. So können sie auch signieren, wenn der Hub nicht erreichbar ist.
- Läuft ein Zertifikat ab, füge das neue hinzu; es ersetzt das alte.
- Apple Mail, Outlook und Thunderbird zeigen die Signatur an. Privates Gmail zeigt sie meist nur
  als Anhang `smime.p7s`. Mailinglisten, die eine Fußzeile anhängen, können sie als ungültig
  erscheinen lassen.
- Reaktionen, Lesebestätigungen, automatische Antworten und Mail aus Regeln werden nicht
  signiert.

## Anhänge

Hänge Dateien auf eine dieser Arten an:

- **Dateien anhängen** (die Büroklammer) und Dateien auswählen.
- Dateien auf das Schreibfenster ziehen (**Dateien zum Anhängen hier ablegen**).
- Dateien einfügen. Eingefügte Bilder kommen als Inline-Bilder in den Text.

Jede Datei wird auf deinen Hub hochgeladen, während du weiterschreibst; die Datei zeigt
**Wird hochgeladen**, bis es fertig ist. Drückst du vorher auf Senden, wartet die Nachricht:
**Wird gesendet, sobald die Dateien hochgeladen sind.** Entferne eine Datei mit ihrer
Schaltfläche **Entfernen**.

Das Größenlimit gilt pro Datei und wird auf dem Hub mit `POSTERN_MAX_UPLOAD_MB` festgelegt
(Standard 25 MB). Eine größere Datei wird abgelehnt mit **file.pdf konnte nicht angehängt
werden** und **Sie ist zu groß.** Dein Mail-Anbieter hat ein eigenes Limit für die Größe einer
ganzen Nachricht (oft etwa 25 MB) und lehnt eine größere Nachricht unter Umständen ab. Siehe
[Konfiguration](../configuration.md).

## Entwürfe auf jedem Gerät

Alles, was du schreibst, ist ein Entwurf, bis es gesendet wird. Postern speichert ihn etwa eine
Sekunde, nachdem du aufgehört hast zu tippen, auf deinem Hub; das Schreibfenster zeigt **Wird
gespeichert…**, dann **Gespeichert**. Entwürfe folgen dir auf jedes Gerät: Öffne die **Entwürfe**
auf einem anderen Gerät und klicke auf **Bearbeiten**, um dort weiterzumachen.

Entwürfe werden von Postern auf deinem Hub gehalten. Sie werden nicht in den Entwurfsordner bei
deinem Mail-Anbieter geschrieben, andere Mailprogramme sehen sie also nicht. (Entwürfe, die
andere Programme beim Anbieter gespeichert haben, findest du mit der Suche `in:drafts`.)

Bis der Hub ein Speichern bestätigt, behält der Browser eine eigene Kopie des Textes, sodass ein
Neuladen, ein Absturz oder eine verlorene Verbindung dich nichts kostet. Ist der Hub nicht
erreichbar, sagt das Schreibfenster **Noch nicht gespeichert.** und **Dein Text bleibt auf diesem
Gerät erhalten, und das Speichern wird automatisch erneut versucht.** Nach einem Neuladen öffnet
es sich mit **Da weitergemacht, wo du aufgehört hast: Diese Nachricht war noch geöffnet, als
Postern zuletzt geschlossen wurde.**

Wurde derselbe Entwurf inzwischen auf einem anderen Gerät geändert, fragt Postern: **Dieser
Entwurf wurde auf einem anderen Gerät geändert. Welche Version möchtest du behalten?** Wähle
**Meine behalten** oder **Die andere Version verwenden**.

In der Liste **Entwürfe** bietet das Löschen ein paar Sekunden **Rückgängig** an, bevor der Entwurf
endgültig weg ist.

**Entwurf verwerfen** (unter **Weitere Optionen**) löscht ihn; die Meldung bietet für ein paar
Sekunden **Rückgängig** an. Ein Entwurf, den du schließt, ohne etwas zu schreiben, wird von selbst
gelöscht (**Leerer Entwurf gelöscht**).

## Formatierung

Nachrichten werden als formatierter Text (HTML) geschrieben; beim Senden fügt Postern eine
Nur-Text-Version hinzu. Die Formatierungsleiste steht immer unter dem Text (in einem schmalen
Fenster steckt der Rest hinter **Weitere Formatierung**). Sie bietet Schriften und Größen, Text-
und Hervorhebungsfarben, Fett, Kursiv, Unterstrichen, Durchgestrichen, Listen, Ausrichtung,
Einzug, Zitate, Code, Links, Tabellen und Emoji.

| Format | Taste |
|---|---|
| **Fett** | `⌘B` / `Ctrl+B` |
| **Kursiv** | `⌘I` / `Ctrl+I` |
| **Unterstrichen** | `⌘U` / `Ctrl+U` |

**Link** fragt nach einer Adresse (**Link einfügen oder eintippen**); **Link entfernen** nimmt ihn
wieder weg. Adressen, die du tippst, werden von selbst zu Links.

Du kannst am Zeilenanfang auch Kürzel im Markdown-Stil tippen: `- ` oder `* ` für eine
Aufzählung, `1. ` für eine nummerierte Liste, `> ` für ein Zitat, `## ` und `### ` für
Überschriften sowie `**fett**` oder `*kursiv*` um Wörter.

**In reinen Text umwandeln** macht aus einer Nachricht reinen Text; **Weitere Optionen → In
formatierten Text umwandeln** wechselt zurück. Jede Adresse kann eine eigene Schrift und Größe für
neue Nachrichten haben (**Einstellungen → Identitäten → Schrift**).

## Vor und nach dem Senden

- **Empfängerwarnungen:** **Einstellungen → Lesen und Senden** kann vor Empfängern außerhalb
  deiner Organisation warnen und vor jedem Senden eine Bestätigung verlangen.
- **Senden und archivieren:** ist das dort eingeschaltet, bekommen Antworten und Weiterleitungen
  eine zweite Schaltfläche, die die Unterhaltung archiviert, sobald die Nachricht raus ist.
- **Lesebestätigungen:** **Weitere Optionen → Lesebestätigung anfordern** bittet um eine. Ob sie
  kommt, entscheidet die Empfängerin oder der Empfänger. Postern sendet selbst nie eine ungefragt.
- **Große Dateien:** ein Gmail- oder Microsoft-Postfach kann eine zu große Datei in dein Google
  Drive oder OneDrive legen und stattdessen einen Link senden (**Als Link teilen**), sobald du das
  erlaubt hast.
- **Weitere Adressen:** **Adressen suchen…** unter **Einstellungen → Identitäten**
  findet die Aliasse, die dein Anbieter kennt. Microsoft-Konten können unter **Einstellungen →
  Postfächer** auch ein freigegebenes Postfach hinzufügen.

## Adressvorschläge

Wenn du in **An**, **Cc** oder **Bcc** tippst, schlägt Postern nach einer kurzen Pause Personen
vor. Die Vorschläge stammen aus der Mail in deinen Postfächern: Leute, denen du geschrieben hast,
und Leute, die dir geschrieben haben. Leute, denen du geschrieben hast, oft geschrieben hast oder
die du als VIP markiert hast (mit **VIP** gekennzeichnet), stehen zuerst, dann die, mit denen du
zuletzt Kontakt hattest. Wähle einen mit den Pfeiltasten und `Enter` oder mit einem Klick.

Du kannst mehrere Adressen auf einmal einfügen, durch Kommas, Semikolons oder Zeilenumbrüche
getrennt. Entferne einen Empfänger mit seiner Schaltfläche **Entfernen** oder mit `Backspace`.

In den Desktop- und Handy-Apps stammen die Vorschläge aus der Kopie deiner Mail auf dem jeweiligen
Gerät.
