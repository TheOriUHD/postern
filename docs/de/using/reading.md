---
description: Mail lesen in Postern: eingeklappter zitierter Text, wohin Links wirklich führen, Warnungen vor gefälschten Mails, die Ansicht als reiner Text, PGP- und S/MIME-Signaturen, winmail.dat, angehängte Nachrichten, alle Anhänge auf einmal laden und eine Nachricht übersetzen.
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

## Gefälschte Mails

Betrugsmails tragen oft einen bekannten Namen auf einer ausgedachten Adresse, zum Beispiel „DHL
Paket“ von `info@dhl.paket-status.x7kqz2.top`. Postern prüft jede Nachricht darauf und markiert sie:

- **Möglicher Betrug** (rot) in der Mailliste und ein Hinweis in der Nachricht: Sie ist
  wahrscheinlich nicht vom angegebenen Absender. Links und Bilder bleiben aus, bis du sagst, dass
  die Nachricht sicher ist.
- **Verdächtig** (orange): Etwas ist ungewöhnlich, etwa ein dir unbekannter Absender mit einer
  ausgedachten Domain. Schau genau hin, bevor du klickst, zahlst oder dich anmeldest.

Der Hinweis zeigt die Adresse, von der die Nachricht wirklich kam. Der Teil, der sagt, wem sie
gehört, ist fett (oben `x7kqz2.top`; `dhl` kann jeder vor seine eigene Domain setzen). Darunter
steht, was Postern aufgefallen ist. **In Spam verschieben** räumt die Mail weg. **Das ist sicher**
entfernt die Warnung auf allen deinen Geräten.
Ist der Lesebereich niedrig, lässt die Windows-App die Gründe weg; **Warum?** zeigt sie.

Keine Markierung heißt nicht, dass eine Nachricht echt ist: Postern nennt Mails nie „sicher“. Was
geprüft wird, steht unter [Sicherheit bei der Anzeige von
Mails](../security/mail-rendering.md#phishing-prüfung).

### Eine zweite Meinung von der KI

Hast du den [KI-Assistenten](settings.md#ki-assistent) eingerichtet, kann dein KI-Anbieter neue Mails
zusätzlich bewerten. Das ist standardmäßig aus, und Posterns eigene Prüfungen hängen nie davon ab.
Einschalten kannst du es unter **Einstellungen → KI-Assistent → Neue Mails auf Betrug prüfen**:

| Auswahl | Was passiert |
|---|---|
| **Aus** | Es wird nichts gesendet. |
| **Bewertung anzeigen** | Mails, die die KI verdächtig findet, bekommen dieselben Markierungen, mit einer Punktzahl von 0 bis 100 und einer kurzen Begründung. |
| **Bewertung anzeigen und Betrug in Spam verschieben** | Verschiebt Mails außerdem in den Spam, wenn sich die KI sehr sicher ist (ab 85). |

Geprüft werden nur Mails von Unbekannten: nicht von Personen, denen du geschrieben hast, die VIP sind
oder die du im Screener durchgelassen hast, und nicht von deiner eigenen Domain. Der Hub sendet
deinem Anbieter den Absender, den Betreff, die Namen der Anhänge, wohin die Links führen (ohne die
Parameter hinter der Adresse) und die ersten 6.000 Zeichen des Textes. Es werden höchstens 300
Nachrichten am Tag geprüft.

Das Modell macht einen Unterschied. In unseren Tests fanden Claude Sonnet 5.6 und Opus 5.6 jeden
erfundenen Betrug und markierten keine echte Mail. Das günstigere Haiku 5.5 fand sie auch, hielt aber
etwa jede zwanzigste echte Mail für verdächtig, meist echte Hinweise zu Konten und Zahlungen. Wählst du
kein Modell, nimmt Postern für diese Prüfung Sonnet 5.6: etwa 0,6 Cent pro Mail.

Die KI kann nur eine Warnung hinzufügen, nie eine entfernen: Eine Betrugsmail kann Text enthalten,
der die KI überreden soll. Neue Mails erscheinen sofort und werden ein paar Sekunden später
bewertet. Ist der Anbieter nicht erreichbar, kommen sie an wie immer. **Mit KI prüfen** im Menü einer
Nachricht fragt nach einer einzelnen Nachricht.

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
| **Signatur nicht vertrauenswürdig** | Die Signatur stimmt, aber das Zertifikat ist selbst signiert, abgelaufen, nicht von einer bekannten Stelle ausgestellt oder gehört zu einer anderen Adresse als der des Absenders. Auch wenn nur ein Teil der Nachricht signiert ist (eine Mailingliste hat eine Fußzeile angehängt, oder jemand hat Text daneben geschrieben), wenn sie mehrere Signaturen hat oder wenn nicht bestätigt ist, dass ein PGP-Schlüssel dem Absender gehört. |
| **Signiert, Schlüssel unbekannt** | Eine PGP-Signatur mit einem Schlüssel, den dein Hub noch nicht kennt. |

Ein Klick auf das Abzeichen zeigt die Einzelheiten: PGP oder S/MIME, den Unterzeichner, den
Fingerabdruck des Schlüssels oder Zertifikats und warum eine Signatur nicht vertrauenswürdig ist.

S/MIME-Zertifikate werden gegen die Zertifizierungsstellen geprüft, denen Mozilla für E-Mail
vertraut (sie sind in Postern eingebaut), und dann gegen die, denen dein Hub oder Gerät selbst
vertraut. PGP-Schlüssel lernt Postern aus Mails, die du bekommst: aus der Kopfzeile `Autocrypt`,
die viele Mailprogramme mitschicken, und aus öffentlichen Schlüsseln im Anhang
(`application/pgp-keys`). Ein Schlüssel aus einer Autocrypt-Kopfzeile gilt nur für die Adresse,
von der die Nachricht kommt. Als Schlüssel des Absenders zählt er nur, wenn er mit einer Nachricht kam,
deren Absender dein Mailserver geprüft hat (DMARC oder DKIM), denn jeder kann einen Schlüssel mit
einer fremden Adresse erstellen. Schlüssel werden nur für dein Konto gespeichert, in der
verschlüsselten Maildatenbank deines Hubs, und mit deinem Konto gelöscht. Postern fragt keine
Schlüsselserver ab und entschlüsselt keine verschlüsselten Mails.

## Verschlüsselte Nachrichten

Bei einer mit S/MIME oder PGP verschlüsselten Nachricht sagt Postern, dass sie verschlüsselt
ist und sich nicht öffnen lässt. Öffne sie mit einem E-Mail-Programm, das dein Zertifikat hat
(Apple Mail, Outlook) oder deinen PGP-Schlüssel (Thunderbird). Die verschlüsselte Datei bleibt
in den Anhängen, du kannst sie also speichern.

## Anhänge

Ein Bild, das die Nachricht nirgends zeigt, steht bei den Anhängen, auch wenn der Absender es
zum Text gepackt hat. Dateinamen verlieren unsichtbare Zeichen, damit ein Name keine andere
Endung vortäuschen kann; vor einem Programm, das wie ein Dokument heißt, wirst du gewarnt.
Unzustellbarkeits- und Lesebestätigungen zeigen ihren Text und die zurückgeschickte Nachricht,
nicht die maschinenlesbaren Teile.

Leitest du eine Termineinladung weiter, geht ihre `invite.ics` mit. Es wird nichts für dich
beantwortet, und der ursprüngliche Termin bleibt unverändert.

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

## Drucken

Drucken und **Als PDF sichern** sind immer dunkel auf weiß, egal welches Design du nutzt, und
nennen die Namen der angehängten Dateien.

## Eine Nachricht übersetzen

Ist unter **Einstellungen → KI-Assistent** (siehe [Einstellungen](settings.md#ki-assistent)) ein
KI-Anbieter eingerichtet, übersetzt **Übersetzen** in der Web- und der Windows-App die geöffnete
Nachricht in die Sprache der App, ohne den zitierten Verlauf. Eine Leiste zeigt, aus welcher
Sprache übersetzt wurde; **Original anzeigen** schaltet zurück. Der Text geht an den KI-Anbieter,
den du eingerichtet hast, wie bei den Zusammenfassungen; gespeichert wird nichts.

Die Apps für Mac, iPhone und iPad übersetzen stattdessen auf dem Gerät mit Apples Übersetzung und
schicken nichts an deinen Hub oder einen KI-Anbieter. Sie bieten das von selbst an, wenn eine
Nachricht in einer anderen Sprache ist als die App.
