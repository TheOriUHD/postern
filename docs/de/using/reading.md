---
description: Mail lesen in Postern: eingeklappter zitierter Text, wohin Links wirklich führen, die Ansicht als reiner Text, PGP- und S/MIME-Signaturen, winmail.dat, angehängte Nachrichten, alle Anhänge auf einmal laden und eine Nachricht übersetzen.
sidebar: Mail lesen
---

# Mail lesen

Diese Seite erklärt, was Postern mit einer Nachricht macht, wenn du sie öffnest: wie es den
zitierten Verlauf einklappt, zeigt, wohin Links führen, Signaturen prüft und Anhänge entpackt,
die andere Mailprogramme nicht anzeigen können. Die Liste und die Aktionen erklärt
[Posteingang und Unterhaltungen](inbox.md).

## Zitierter Text

Antworten wiederholen unter dem neuen Text meist die ganze bisherige Unterhaltung. Postern klappt
diesen Verlauf hinter **Zitierten Text anzeigen** ein, damit du nur liest, was neu ist. Dein Hub
findet den Anfang des Zitats, wenn er die Nachricht bereinigt, für die gängigen Mailprogramme:

- Gmail, Apple Mail, Thunderbird, Yahoo, Proton Mail und Outlook (Web und Desktop);
- Kopfzeilen wie „Am 3. März 2026 schrieb Ann:“ oder „On 3 March 2026, Ann wrote:“ (auch auf
  Französisch, Spanisch, Italienisch, Niederländisch und in weiteren Sprachen), Outlooks
  „-----Ursprüngliche Nachricht-----“ und die Blöcke „Von: … Gesendet: …“;
- in reinen Textnachrichten Zeilen, die mit `>` beginnen.

Eingeklappt wird das Zitat nur, wenn es nach dem neuen Text steht. Eine weitergeleitete Nachricht
ohne eigene Notiz wird ganz gezeigt, und Text zwischen zitierten Zeilen bleibt sichtbar.
Signaturen (unter einer Zeile `-- `) werden nicht eingeklappt.

## Links

Bevor du einen Link anklickst, zeigt Postern, wohin er wirklich führt: Fahre mit der Maus darüber
(oder drücke auf dem Handy lange darauf), um die Adresse zu sehen, die eigentliche Domain der
Seite fett. Internationalisierte Domains erscheinen als `xn--…`, damit eine nachgemachte Adresse
wie `pаypal.com` mit kyrillischem „а“ nicht als die echte durchgeht.

Ist der Text eines Links selbst eine Adresse, die sich vom Ziel unterscheidet, zeigt der Text zum
Beispiel `paypal.com`, der Link öffnet aber `paypal.example-login.net`, fragt Postern beim Klicken
zuerst nach: **Link prüfen** – „Der Link zeigt paypal.com an, öffnet aber
paypal.example-login.net.“ Wähle **… öffnen** nur, wenn du der Seite vertraust. Verglichen wird
die eigentliche Domain, ein Link mit dem Text `www.example.com` nach `login.example.com` ist also in
Ordnung.

Mehr dazu, wie Links bereinigt und geöffnet werden: [Sicherheit bei der Anzeige von
Mails](../security/mail-rendering.md#links).

## Als reiner Text anzeigen

**Als reiner Text anzeigen** im Menü einer Nachricht zeigt sie ohne Formatierung, Bilder und
externe Inhalte: ihre Textfassung, wenn der Absender eine mitgeschickt hat, sonst das HTML in
Text umgewandelt. **Formatiert anzeigen** schaltet zurück. Die Wahl gilt, bis du die Unterhaltung
verlässt.

## Signierte Nachrichten

Postern prüft digitale Signaturen mit OpenPGP (PGP/MIME und eingebettet „BEGIN PGP SIGNED
MESSAGE“) und S/MIME und zeigt neben dem Absender ein Abzeichen. Die Signaturdatei selbst
(`smime.p7s` oder `signature.asc`) steht nicht bei den Anhängen:

| Abzeichen | Bedeutung |
|---|---|
| **Signiert** | Die Signatur stimmt, die Nachricht wurde nicht verändert, und der Unterzeichner ist der Absender. |
| **Signatur ungültig** | Die Nachricht wurde nach dem Signieren verändert, oder die Signatur ist beschädigt. Sei vorsichtig mit ihr. |
| **Signatur nicht vertrauenswürdig** | Die Signatur stimmt, aber das Zertifikat ist selbst signiert, abgelaufen, nicht von einer bekannten Stelle ausgestellt oder gehört zu einer anderen Adresse als der des Absenders. |
| **Signiert, Schlüssel unbekannt** | Eine PGP-Signatur mit einem Schlüssel, den dein Hub noch nicht kennt. |

Ein Klick auf das Abzeichen zeigt die Einzelheiten: PGP oder S/MIME, den Unterzeichner, den
Fingerabdruck des Schlüssels oder Zertifikats und warum eine Signatur nicht vertrauenswürdig ist.

S/MIME-Zertifikate werden gegen die Zertifizierungsstellen geprüft, denen Mozilla für E-Mail
vertraut (sie sind in Postern eingebaut), und dann gegen die, denen dein Hub oder Gerät selbst
vertraut. PGP-Schlüssel lernt Postern aus Mails, die du bekommst: aus der Kopfzeile `Autocrypt`,
die viele Mailprogramme mitschicken, und aus öffentlichen Schlüsseln im Anhang
(`application/pgp-keys`). Ein Schlüssel aus einer Autocrypt-Kopfzeile gilt nur für die Adresse,
von der die Nachricht kommt. Schlüssel werden nur für dein Konto gespeichert, in der
verschlüsselten Maildatenbank deines Hubs, und mit deinem Konto gelöscht. Postern fragt keine
Schlüsselserver ab und entschlüsselt keine verschlüsselten Mails.

## Anhänge

### winmail.dat

Outlook verpackt Anhänge manchmal in eine Datei namens `winmail.dat` (Microsofts TNEF-Format),
die die meisten Mailprogramme nicht öffnen können. Postern entpackt sie: Du siehst die Dateien
darin mit ihren richtigen Namen, und steckt der Text der Nachricht selbst in `winmail.dat`, zeigt
Postern diesen Text.

### Angehängte Nachrichten

Eine an eine andere angehängte Nachricht (eine weitergeleitete Nachricht oder eine `.eml`-Datei)
hat neben dem Herunterladen **Öffnen**. Sie öffnet sich wie eine normale Nachricht, mit eigenem
Absender, Datum, eigenen Anhängen und eigener Signatur, genauso bereinigt und mit blockierten
externen Bildern, bis du sie erlaubst. Nachrichten in angehängten Nachrichten öffnen sich genauso.

### Alle herunterladen

**Alle herunterladen** speichert alle Anhänge einer Nachricht in einer ZIP-Datei, die nach dem
Betreff benannt ist. Dateien mit gleichem Namen bekommen „ (2)“, „ (3)“ angehängt. Bilder, die im
Text stehen, bleiben draußen.

## Eine Nachricht übersetzen

Ist unter **Einstellungen → KI-Assistent** (siehe [Einstellungen](settings.md#ki-assistent)) ein
KI-Anbieter eingerichtet, übersetzt **Übersetzen** in der Web- und der Windows-App die geöffnete
Nachricht in die Sprache der App, ohne den zitierten Verlauf. Eine Leiste zeigt, aus welcher
Sprache übersetzt wurde; **Original anzeigen** schaltet zurück. Der Text geht an den KI-Anbieter,
den du eingerichtet hast, wie bei den Zusammenfassungen; gespeichert wird nichts.

Die Apps für Mac, iPhone und iPad übersetzen stattdessen auf dem Gerät mit Apples Übersetzung und
schicken nichts an deinen Hub oder einen KI-Anbieter. Sie bieten das von selbst an, wenn eine
Nachricht in einer anderen Sprache ist als die App.
