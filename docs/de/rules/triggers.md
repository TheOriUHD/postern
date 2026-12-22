---
description: Wann eine Regel läuft, bei neuen Mails, regelmäßig über deine Ordner, bei Mails, die du sendest, oder nur, wenn du sie als Schnellaktion oder auf einen Ordner startest, und welche Schritte jeweils laufen.
sidebar: Wann Regeln laufen
---

# Wann Regeln laufen

Die meisten Regeln wirken auf neue Mails, sobald sie ankommen. Im Regel-Editor bietet **Läuft**
drei weitere Möglichkeiten. Die Regelliste zeigt die Wahl unter jeder Regel.

| Läuft | API-Wert | Worauf sie wirkt |
|---|---|---|
| **Wenn neue Mails ankommen** (Standard) | `newMail` | Jede neue Nachricht, einmal, direkt nachdem der Hub sie gespeichert hat. Siehe [Regeln](../rules.md#wo-und-wann-regeln-laufen). |
| **Regelmäßig** | `periodic` | Mails, die schon in gewählten Ordnern liegen, nach Zeitplan. |
| **Wenn ich Mails sende** | `send` | Mails, die du sendest, sobald ihre Kopie in Gesendet liegt. |
| **Wenn ich sie starte** | `manual` | Mails, die du auswählst, oder ein ganzer Ordner, nur wenn du die Regel ausführst. Kann eine Schnellaktion sein. |

Regeln, die regelmäßig, bei gesendeten Mails oder auf deinen Start laufen, laufen nie bei neuen
Mails.

## Regelmäßig

Der Hub führt die Regel in festen Abständen über die Mails in ihren Ordnern aus.

- **Alle**: mindestens 15 Minuten, höchstens eine Woche (10.080 Minuten). Standard ist jede
  Stunde. Der Hub prüft einmal pro Minute, welche Regeln fällig sind.
- **In Ordnern**: bis zu 50 Ordner. Ohne Auswahl läuft die Regel über den Posteingang jedes
  Postfachs, das sie beobachtet. Die Ordner müssen zu den Postfächern der Regel gehören.
- Jeder Lauf sieht sich die neuesten 10.000 Nachrichten dieser Ordner an. Eine Nachricht wird
  einmal behandelt: Spätere Läufe überspringen Mails, auf die ein Lauf schon gewirkt hat. Änderst
  du die Regel, sieht sie sich alle mit den neuen Einstellungen erneut an.
- Die Regelliste zeigt, wann die Regel zuletzt gelaufen ist.

Hierher gehören Aufräumregeln wie „Newsletter archivieren, die älter als 2 Wochen sind“, mit
einer Bedingung [Alter](conditions.md#alter).

Weil die Mails schon da sind, laufen Schritte nicht, die Mails senden, nach außen rufen oder
endgültig löschen: umleiten, weiterleiten, antworten, abfangen, Webadresse, Benachrichtigung und
**Endgültig löschen**. Im Aktivitätsprotokoll steht bei ihnen „Läuft nicht bei Mails, die schon
da sind“. **Kategorie** und **Benachrichtigung** bei den einfachen Aktionen gelten nur für Mails,
wenn sie ankommen, und werden mit „Nur für Mails, wenn sie ankommen“ übersprungen. Alles andere
läuft wie bei neuen Mails; eine Regel im Testmodus schreibt wie immer nur ins
[Aktivitätsprotokoll](activity.md), was sie tun würde.

Das Aktivitätsprotokoll zeigt diese Einträge mit **Regelmäßig** als Auslöser.

## Wenn ich Mails sende

Die Regel läuft einmal für jede Nachricht, die du aus Postern oder einem anderen Mailprogramm
sendest, sobald der Hub ihre Kopie im Ordner Gesendet sieht (innerhalb etwa einer Minute).
Bedingungen sehen sich deine Nachricht an: **Adresse → An** ist, an wen du sie gesendet hast.
Mails, die beim Speichern der Regel schon gesendet waren, werden nicht behandelt.

Jeder Schritt kann laufen außer umleiten, abfangen, **Endgültig löschen** und **Antworten**: Bei
ihnen steht im Aktivitätsprotokoll „Läuft nicht bei Mails, die du gesendet hast“. Weiterleiten
ist erlaubt, zum Beispiel um eine Kopie jedes Angebots an dein CRM zu senden. Das
Aktivitätsprotokoll zeigt diese Einträge mit **Wenn ich Mails sende** als Auslöser.

Bedingungen der Art „älter als“ beim [Alter](conditions.md#alter) werden hier abgelehnt, denn
gesendete Mails sind nie alt.

## Wenn ich sie starte

Die Regel tut von selbst nichts. Sie braucht weder Bedingung noch Suche: Ohne sie wirkt sie auf
alles, worauf du sie startest. Eine Regel, die Mails sendet, ist sofort aktiv, weil sie nur läuft,
wenn du es verlangst.

### Schnellaktionen

Eine Regel, die du selbst startest, kann eine **Schnellaktion** sein: eine Schaltfläche in der
Leiste über einer Unterhaltung, mit Symbol und auf Wunsch einem Tastenkürzel mit den Ziffern 1
bis 9. Eine Ziffer gehört zu einer Schnellaktion; speicherst du eine andere mit derselben Ziffer,
wird dir gesagt, welche sie schon benutzt.

Eine Schnellaktion auf ausgewählte Unterhaltungen ausführen:

- Tag, gelesen, Stern und Verschieben (archivieren, verschieben, Spam, Papierkorb) wirken auf die
  ganze Unterhaltung, wie die Schaltflächen in der Leiste. Sie lassen sich im
  Aktivitätsprotokoll rückgängig machen.
- Schritte, die auf eine Nachricht wirken (weiterleiten, antworten, umleiten, kopieren,
  abfangen, löschen, Webadresse), wirken auf die neueste Nachricht der Unterhaltung, die nicht
  von dir ist. **Als ungelesen markieren** und **Stern entfernen** wirken auf jede Nachricht.
- Bedingungen gelten weiter: Eine Unterhaltung, deren neueste Nachricht nicht passt, bleibt
  unberührt.
- Höchstens 1.000 Unterhaltungen oder 2.000 einzelne Nachrichten auf einmal.

Du kannst eine Schnellaktion so oft ausführen, wie du willst; jeder Lauf wirkt erneut. Im
Testmodus schreibt eine Schnellaktion nur ins Aktivitätsprotokoll, was sie tun würde, und die App
sagt das.

### Auf einen Ordner anwenden

**Auf Ordner anwenden …** führt eine beliebige Regel über die neuesten 10.000 Nachrichten eines
Ordners aus, auf Wunsch mit Unterordnern. Es funktioniert wie **Regelmäßig**: Schritte, die
senden, nach außen rufen oder endgültig löschen, laufen nicht, und die App nennt sie, bevor du
startest („… läuft nicht bei Mails, die schon da sind“). Der Ordner muss zu einem Postfach der
Regel gehören.

### Auf Handy oder Computer ohne den Hub

Führt eine App eine Schnellaktion aus, während dein Hub nicht erreichbar ist, laufen nur die
Schritte, die eine Nachricht verändern (Tag, verschieben, markieren, Stern, Papierkorb). Die App
sagt dir, welche Schritte ausgelassen wurden.

## Für Entwickler

`POST /api/v1/rules/{id}/run` führt eine Regel aus. Sende genau eines davon:

| Feld | Bedeutung |
|---|---|
| `threadIds` | Unterhaltungen (bis 1.000) |
| `messageIds` | Einzelne Nachrichten (bis 2.000) |
| `folderId` (+ `includeSubfolders`) | Ein Ordner, die neuesten 10.000 Nachrichten |

Die Antwort ist `{"matched": 3, "simulated": true, "notRun": ["forward", "delete.permanent"]}`:
`matched` zählt Unterhaltungen, `simulated` ist gesetzt, wenn die Regel im Testmodus ist, und
`notRun` listet die Schritte, die nicht gelaufen sind (`delete.permanent` für **Endgültig
löschen**, `category` und `notify` für die einfachen Aktionen, die nur für ankommende Mails
gelten). Fehler:

| Status | Meldung |
|---|---|
| 400 | Choose conversations (threadIds), messages (messageIds) or a folder (folderId) |
| 400 | This rule doesn't run on the mailbox of that folder |
| 404 | Rule or folder not found |

Die Felder der Regel sind `trigger`, `intervalMinutes`, `folderIds`, `lastRunAt` (nur lesbar) und
`quickStep` (`{"toolbar": true, "shortcut": 3, "icon": "forward"}`, nur bei `manual`-Regeln;
`null` entfernt sie).
