---
description: Tags in Postern, ein Satz für alle deine Postfächer: erstellen, einfärben, anwenden, wie sie sich zwischen Geräten synchronisieren und wie sie als Gmail-Labels, Outlook-Kategorien oder IMAP- und JMAP-Keywords gespeichert werden.
sidebar: Tags
---

# Tags

Tags markieren Unterhaltungen über alle deine Postfächer hinweg, zum Beispiel „Clients" oder
„Receipts". Diese Seite erklärt, wie du sie erstellst und anwendest, wie sie sich synchronisieren
und wie sie bei jedem Mail-Anbieter gespeichert werden.

## Ein Satz Tags für alle Postfächer

Du hast eine Liste von Tags, egal wie viele Postfächer du verbindest. Ein Tag kann gleichzeitig an
einer Unterhaltung in Gmail und an einer in einem IMAP-Postfach hängen. Jeder Tag hat einen Namen
und eine Farbe. Die Liste (Namen, Farben und Reihenfolge) liegt auf deinem Hub und wird mit jedem
Gerät synchronisiert.

Tags erscheinen:

- in der Seitenleiste unter **Tags**, je mit seiner Farbe und der Anzahl ungelesener Unterhaltungen.
  Klicke auf einen, um seine Unterhaltungen aufzulisten;
- in den Unterhaltungszeilen als farbige Chips (bis zu zwei pro Zeile);
- in der Kopfzeile der Unterhaltung, wo **Tag Clients entfernen** einen wegnimmt;
- in der Befehlspalette unter **Tags**.

## Tag erstellen

Es gibt zwei Wege:

- **Einstellungen → Tags**: Tippe in **Neuer Tag** einen Namen (bis zu 60 Zeichen) und klicke auf
  **Hinzufügen**. Er bekommt die nächste Farbe der Palette.
- Beim Taggen: Drücke `L` (oder **Tag** in der Symbolleiste), tippe einen Namen, den es noch nicht
  gibt, und wähle **Tag „Name" erstellen**. Der neue Tag wird sofort an die Unterhaltung gesetzt.

Zwei Tags können nicht denselben Namen haben: **Ein Tag mit diesem Namen gibt es schon**. Namen
werden ohne Groß- und Kleinschreibung, Akzente und Satzzeichen verglichen, „To do" und „to-do"
gelten also als gleich.

## Ändern, einfärben und löschen

In **Einstellungen → Tags**:

| Was | Wie |
|---|---|
| Umbenennen | Klicke auf den Namen, tippe, drücke `Enter` oder klicke woanders hin. |
| Farbe | Klicke auf den Farbpunkt und wähle eine Farbe. |
| Löschen | Das Papierkorb-Symbol. Postern fragt vorher: **Er wird von 3 Unterhaltungen entfernt. Die Unterhaltungen selbst bleiben.** |

Jeder Tag zeigt, an wie vielen Unterhaltungen er hängt. Wenn du einen Tag umbenennst, funktioniert
er beim Anbieter weiter: Das gespeicherte Keyword ändert sich nicht (siehe unten).

## Tags anwenden und entfernen

| Wo | Wie |
|---|---|
| Geöffnete Unterhaltung | **Tag** in der Symbolleiste oder `L`. |
| Ausgewählte Unterhaltungen | **Weitere Aktionen → Tag…** in der Auswahlleiste oder `L`. |
| Befehlspalette | **Tag…** |
| Kopfzeile der Unterhaltung | **Tag … entfernen** neben einem Tag. |

Die Tag-Auswahl (**Taggen mit…**) listet deine Tags; zum Filtern tippen. Ein Tag zu wählen setzt
ihn, oder nimmt ihn weg, wenn ihn schon jede gewählte Unterhaltung hat. Die Meldung sagt **Clients
getaggt** oder **Tag Clients entfernt**, mit **Rückgängig**.

Ein Tag kommt an jede Nachricht der Unterhaltung. [Regeln](../rules.md) können Mail beim Eintreffen
taggen.

## Getaggte Mail finden

Klicke in der Seitenleiste auf den Tag oder suche mit `tag:` (auch `label:`):

```text
tag:Clients is:unread
label:"To do" older_than:2w
```

Eine Suche, die du aus der Liste eines Tags startest, durchsucht nur diesen Tag. Siehe
[Suche](search.md).

## Wie Tags beim Anbieter gespeichert werden

Tags werden bei deinem Mail-Anbieter gespeichert, sie überstehen also eine Neuinstallation, und
andere Geräte können sie lesen. Jeder Anbieter speichert sie anders:

| Anbieter | Gespeichert als | Hinweise |
|---|---|---|
| Gmail und Google Workspace | Ein Gmail-Label mit dem Namen des Tags | Ein vorhandenes Label mit demselben Namen wird wiederverwendet; sonst legt Postern es an. Das Label erscheint auch als Ordner in Postern und in Gmail. |
| Microsoft 365 und Outlook.com | Eine Outlook-Kategorie mit dem Namen des Tags | Kategorien, die du in Outlook setzt, werden nur dann einem Postern-Tag zugeordnet, wenn es einen Tag mit diesem Namen gibt. |
| IMAP (iCloud, Yahoo, Fastmail über IMAP, andere Server) | Ein IMAP-Keyword `$MC_` plus die Kurzform des Tags, zum Beispiel `$MC_clients` | Ein Keyword dieser Form an einer Nachricht legt den Tag in Postern an. |
| JMAP (Fastmail) | Ein Keyword, wie bei IMAP | |

Die Kurzform ist der Tag-Name in Kleinbuchstaben, wobei Buchstaben und Ziffern bleiben und
Leerzeichen, Punkte, Schrägstriche und Unterstriche zu `-` werden („To do" wird `to-do`). Sie wird
beim Erstellen des Tags festgelegt und ändert sich nicht, wenn du den Tag umbenennst. (Das Präfix
`$MC_` stammt vom früheren Namen von Postern, MailClient.)

Manche IMAP-Server erlauben keine eigenen Keywords. Dort wird der Tag nicht beim Anbieter
gespeichert.

Andere Mailprogramme zeigen Gmail-Labels und Outlook-Kategorien, aber meist keine IMAP-Keywords.

## Tags und Offline-Geräte

Du kannst taggen, während dein Gerät offline ist. Die Desktop- und Handy-Apps wenden den Tag
selbst beim Anbieter an, und ein neuer Tag wird auf dem Hub angelegt, sobald er wieder erreichbar
ist.
