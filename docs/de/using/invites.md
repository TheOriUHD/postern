---
description: Beantworte Kalendereinladungen in Postern mit Zusagen, Vielleicht oder Absagen, füge eine Notiz hinzu, schlage eine neue Zeit vor, sieh Überschneidungen und halte deinen Google- oder Outlook-Kalender aktuell.
sidebar: Kalendereinladungen
---

# Kalendereinladungen

Enthält eine Nachricht eine Kalendereinladung, zeigt Postern sie als Karte über der Nachricht:
Titel, Zeit und Ort, wer einlädt und wer noch eingeladen ist. Der `.ics`-Anhang, in dem sie steckt,
wird nicht extra angezeigt.

## Antworten

Wähle **Zusagen**, **Vielleicht** oder **Absagen**. Ein kurzer Hinweis bestätigt das, etwa
„Geantwortet: Zusagen“, und ergänzt „Kalender aktualisiert“, wenn Postern den Termin auch in deinem
Kalender geändert hat (siehe [Dein Kalender](#dein-kalender)).

Unter den Schaltflächen:

| Option | Was sie tut |
|---|---|
| **Notiz hinzufügen** | Ein kurzer Text, der mit deiner Antwort an die einladende Person geht. |
| **Neue Zeit vorschlagen** | Wähle einen neuen Beginn und ein neues Ende (vorbelegt mit denen der Einladung). Die einladende Person bekommt deinen Vorschlag; deine Antwort ist **Vielleicht**, oder **Absagen**, wenn du das wählst. |
| **Keine Antwort senden** | Speichert deine Antwort (und ändert deinen Kalender), ohne der einladenden Person Bescheid zu geben. |

Die Antwort geht von der Adresse an die einladende Person, die die Einladung bekommen hat. Hast du
den Termin selbst angelegt, wird nichts gesendet.

### Wiederkehrende Termine

Ein wiederkehrender Termin zeigt **Wiederholt sich** mit einer kurzen Zusammenfassung wie „Jede
Woche“. Deine Antwort gilt dann für die ganze Serie. Schickt die einladende Person eine Einladung
nur für einen Tag, steht auf der Karte **Ein Termin der Serie**, und deine Antwort gilt nur für
diesen Tag.

### Abgesagte Termine

Sagt die einladende Person ab, zeigt die Karte **Abgesagt**. **Aus Kalender entfernen** nimmt den
Termin aus deinem Kalender. An die einladende Person wird nichts gesendet.

## Dein Kalender

Postern ist keine Kalender-App, kann aber bei Gmail-, Google-Workspace- und Outlook-Postfächern mit
dem Kalender arbeiten, der zum Postfach gehört:

- **Deine Antwort erscheint in Google Kalender oder Outlook.** Postern antwortet im Kalender
  selbst, als hättest du dort geklickt, und der Kalender gibt der einladenden Person Bescheid. Eine
  Einladung, die noch nicht in deinem Google Kalender steht, wird bei **Zusagen** oder
  **Vielleicht** eingetragen.
- **Überschneidungen.** Unter den Schaltflächen steht **Überschneidet sich mit:** und die Termine
  zur selben Zeit, oder **Keine Überschneidungen**. Außerdem listet die Karte deine anderen
  Termine an diesem Tag.
- **Neue Zeit vorschlagen** läuft bei Outlook über Outlook, sodass die einladende Person den
  Vorschlag dort mit einem Klick annehmen kann. Google Kalender hat dafür keine Funktion: Postern
  schickt den Vorschlag als normale Kalendernachricht, die Outlook, Apple Kalender und Google
  Kalender verstehen.

Dafür muss das Postfach Postern erlauben, seinen Kalender zu nutzen. Ist das noch nicht so, zeigt
die Karte **Kalender verbinden**. Das öffnet die Anmeldeseite von Google oder Microsoft, die
zusätzlich zur E-Mail um Zugriff auf den Kalender bittet; nach deiner Zustimmung bist du zurück in
Postern. E-Mail funktioniert so oder so: Ohne Kalenderzugriff antwortet Postern per E-Mail, wie
jedes Mailprogramm, und dein Kalender zeigt deine Antwort, sobald sie dort angekommen ist.

Postfächer, die nicht von Google oder Microsoft sind (IMAP, Fastmail und andere JMAP-Anbieter),
antworten immer per E-Mail. Die Apps für Mac, iPhone und iPad prüfen Überschneidungen stattdessen in
den Kalendern auf dem Gerät.

## Zum Kalender hinzufügen

**Zum Kalender hinzufügen** trägt den Termin in einen Kalender auf deinem Gerät ein:

| App | Was passiert |
|---|---|
| Mac, iPhone, iPad | Postern fragt einmal nach Zugriff auf deine Kalender und trägt den Termin dann in deinen Standardkalender ein, wiederkehrend, wenn die Einladung sich wiederholt. **Aus Kalender entfernen** bei einem abgesagten Termin entfernt auch den so eingetragenen Termin. |
| Web | Lädt `invite.ics` herunter. Öffne die Datei mit deiner Kalender-App. |
| Windows | Öffnet die Einladung in deiner Standard-Kalender-App. |

## Für Administratoren

**Kalender verbinden** bittet Google oder Microsoft um eine weitere Berechtigung: Google Kalender
(`calendar.events`) oder den Outlook-Kalender (`Calendars.ReadWrite`). Hubs mit eigener App-
Registrierung bei Google oder Microsoft müssen diese Bereiche dort zuerst erlauben; siehe
[Gmail](../providers/gmail.md#optional-kalender-und-postfacheinstellungen) und
[Microsoft](../providers/microsoft.md#3-berechtigungen-hinzufügen). Ohne sie lehnt die Anmeldeseite
die Anfrage ab, und Postern antwortet weiter per E-Mail.
