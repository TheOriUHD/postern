---
description: mbox- und .eml-Dateien in einen Ordner eines verbundenen Postfachs importieren, einen Ordner als mbox-Datei exportieren und wie Outlook-.pst-Dateien hereinkommen.
sidebar: Importieren und exportieren
---

# Importieren und exportieren

**Einstellungen → Importieren und exportieren** kopiert alte Mails in eines deiner Postfächer und
speichert einen Ordner als Datei. Importierte Nachrichten landen bei deinem Mail-Anbieter in dem
Ordner, den du wählst, und erscheinen so in jeder App und in jedem anderen Mailprogramm, das du
mit diesem Postfach nutzt.

## Importieren

1. Wähle das Postfach und den Ordner, in den die Nachrichten sollen. Ein neuer Ordner wie
   „Archiv 2019“ hält sie von deinen aktuellen Mails getrennt.
2. Wähle die Dateien: eine oder mehrere `.mbox`-Dateien oder beliebig viele `.eml`-Dateien.
3. Postern lädt sie auf deinen Hub und speichert die Nachrichten eine nach der anderen. Ein
   Fortschrittsbalken zeigt, wie weit es ist, und am Ende **1.234 Nachrichten importiert (2
   fehlgeschlagen)**.

Ist der Upload fertig, kannst du die App schließen: Dein Hub importiert weiter. **Abbrechen**
stoppt den Import; bis dahin gespeicherte Nachrichten bleiben im Ordner.

Gut zu wissen:

- **Formate.** mbox, wie es Thunderbird, Apple Mail, Googles Takeout für Gmail, mutt und die
  meisten anderen Programme schreiben (mboxo und mboxrd), und einzelne Nachrichten als `.eml`.
- **Gelesen und ungelesen.** Nachrichten werden als gelesen importiert, außer die Datei markiert
  sie als ungelesen. mbox-Dateien halten das in den Zeilen `Status` und `X-Status` fest
  (Thunderbird in `X-Mozilla-Status`), die auch sagen, ob eine Nachricht markiert oder beantwortet
  war. Postern übernimmt alle drei.
- **Datum.** Nachrichten behalten ihr ursprüngliches Datum.
- **Größe.** Bis 50 MB pro Nachricht und 20 GB pro Import. Eine größere Nachricht oder eine, die
  der Anbieter ablehnt, zählt als fehlgeschlagen, und der Import läuft weiter.
- **Doppelte.** Postern prüft nicht, ob eine Nachricht schon im Ordner liegt: Wer dieselbe Datei
  zweimal importiert, hat die Nachrichten doppelt.
- **Dauer.** Jede Nachricht ist ein eigener Upload zu deinem Anbieter, und Anbieter begrenzen, wie
  schnell ein Programm Mails hinzufügen darf; ein großer Import kann deshalb Stunden dauern. Deine
  übrigen Mails synchronisieren währenddessen weiter.
- **Datenschutz.** Die hochgeladene Datei liegt nur während des Imports auf deinem Hub,
  verschlüsselt mit dem Schlüssel deines Kontos wie gespeicherte Mails, und wird gelöscht, wenn
  der Import endet, abgebrochen wird oder der Hub neu startet. Ein Neustart beendet einen
  laufenden Import; bis dahin gespeicherte Nachrichten bleiben, importiere also nur den Rest oder
  die ganze Datei noch einmal (und entferne die doppelten).

Startet dein Hub während eines Imports neu, sagt die App das: Was schon importiert ist, bleibt im
Ordner. Sieh dort nach, bevor du noch einmal importierst.

### Aus Apple Mail

Wähle das Postfach aus und dann **Postfach → Postfach exportieren**. Apple Mail speichert einen
Ordner, der auf `.mbox` endet und eine Datei namens `mbox` enthält. In den Apps für Mac, iPhone
und iPad wählst du diesen Ordner (oder einen Ordner mit mehreren Exporten). In der Web-App und
unter Windows öffnest du ihn und wählst die Datei `mbox` darin.

### Outlook-.pst-Dateien

Postern importiert `.pst`-Dateien nicht direkt. Eine `.pst` ist Outlooks interne Datenbank und
kein Mailformat: Um sie zu lesen, muss jede Nachricht aus Outlooks eigenen Feldern neu
zusammengesetzt werden, und die Bibliotheken dafür werden nicht mehr gepflegt oder brauchen die
ganze Datei auf einmal auf der Festplatte. Wandle sie zuerst in mbox um:

- **Thunderbird** (Windows): Importiere die `.pst` mit *Extras → Importieren → Aus Outlook
  importieren* und speichere die Ordner dann mit dem Add-on ImportExportTools NG als mbox.
- **readpst** (Linux und macOS, Teil von `libpst`): `readpst -r -o out mail.pst` schreibt pro
  Ordner eine mbox-Datei.
- Liegt das Postfach noch bei Exchange oder Microsoft 365, verbinde stattdessen dieses Konto mit
  Postern: Seine Mails synchronisieren ohne Datei.

Danach importierst du die `.mbox`-Dateien wie oben.

## Exportieren

**Exportieren** speichert einen Ordner als eine `.mbox`-Datei mit dem Namen des Ordners. Die
Datei enthält jede Nachricht des Ordners mit ihrem vollständigen Originalquelltext im
mboxrd-Format, mit gelesen, markiert und beantwortet in den Zeilen `Status` und `X-Status`.
Thunderbird, Apple Mail und die meisten anderen Mailprogramme öffnen sie, und Postern importiert
sie wieder.

Nachrichten, die dein Hub nur teilweise geladen hat, holt er für den Export beim Anbieter. Der
Download-Link gilt zehn Minuten und nur für diesen Ordner.
