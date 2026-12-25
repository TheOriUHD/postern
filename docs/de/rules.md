---
description: Was Regeln sind, wo und wann sie laufen, in welcher Reihenfolge sie ausgeführt werden, eine erste Regel Schritt für Schritt und wie Postern Regelaktionen absichert.
sidebar: Überblick
---

# Regeln

Regeln wirken auf neue E-Mails, sobald sie eintreffen: Sie versehen sie mit Tags, verschieben,
leiten oder leiten sie weiter, beantworten, behalten oder melden sie. Diese Seite erklärt, wie
Regeln als Ganzes funktionieren, und führt dich durch eine erste Regel. Die Seiten unter
**Regeln** in der Seitenleiste behandeln jeden Teil im Detail.

Regeln findest du in der Web-App unter **Einstellungen → Regeln**. In derselben Gruppe der
Einstellungen stehen **Regelaktivität**, **Abgefangene E-Mails** und **Sendewarteschlange**.

![Der Regel-Editor mit einer Umleitungsregel im Testmodus und dem Bereich „Mit neueren E-Mails testen“](../../apps/site/public/img/rules.webp)

## Wo und wann Regeln laufen

Regeln laufen auf deinem [Hub](how-it-works.md), nicht in einer App. Der Hub synchronisiert deine
Postfächer ständig. Eine Regel greift deshalb schon Augenblicke nach dem Eintreffen einer neuen
E-Mail, auch wenn dein Computer und dein Handy ausgeschaltet sind.

- Eine Regel läuft einmal für jede **neue** Nachricht, direkt nachdem der Hub sie gespeichert hat
  und bevor er sie deinen Geräten meldet. Eine Regel, die nur Tags setzt oder verschiebt, ist
  also fertig, bevor dein Handy eine Mitteilung zeigt.
- Regeln laufen nicht noch einmal für E-Mails, die du schon hast. Um die einfachen Aktionen einer
  Regel auf vorhandene E-Mails anzuwenden, nutze im Editor **Speichern und auf vorhandene E-Mails
  anwenden** (siehe [unten](#eine-regel-auf-vorhandene-e-mails-anwenden)).
- Eine Regel kann auch [zu anderen Zeiten](rules/triggers.md) laufen: regelmäßig über deine
  Ordner, bei Mails, die du sendest, oder nur, wenn du sie selbst startest (als Schnellaktion auf
  ausgewählte Mails oder auf einen ganzen Ordner).
- Bei einer Regel, die den Nachrichtentext, einen Anhangsnamen oder einen ungewöhnlichen Header
  braucht (siehe
  [Bedingungen](rules/conditions.md#bedingungen-die-den-nachrichtentext-brauchen)), entscheidet
  der Hub etwas später, nachdem er den Nachrichtentext geladen hat. Der Editor weist unter einer
  solchen Bedingung darauf hin: „Dafür wird der Nachrichtentext gebraucht, deshalb läuft die
  Regel möglicherweise etwas später.“

> [!NOTE]
> Die Desktop- und Mobil-Apps verbinden sich direkt mit deinen Mail-Anbietern. Wenn dein Hub
> länger als zwei Minuten nicht erreichbar war, führt eine App deine Regeln für E-Mails, die in
> der Zwischenzeit eintreffen, selbst aus, aber nur die Schritte, die eine Nachricht verändern
> (Tag, verschieben, markieren, Stern, Papierkorb). Alles, was E-Mails sendet, eine Kopie
> aufbewahrt, endgültig löscht oder nach außen ruft (umleiten, weiterleiten, automatisch
> antworten, abfangen, kopieren, endgültig löschen, Webadresse, Benachrichtigung), läuft nur auf
> dem Hub. Eine Regel zweimal auszuführen schadet nicht: Aktionen werden pro Nachricht nur einmal
> ausgeführt.

## Woraus eine Regel besteht

| Teil | Im Editor | Bedeutung |
|---|---|---|
| Name | **Name** | Wird in der Regelliste, im Aktivitätsprotokoll und in der Sendewarteschlange angezeigt. Bis zu 200 Zeichen. |
| Läuft | **Läuft** | Wann die Regel läuft: bei neuen Mails (Standard), regelmäßig, bei Mails, die du sendest, oder wenn du sie startest. Siehe [Wann Regeln laufen](rules/triggers.md). |
| Modus | **Modus**: **Live** oder **Test** | Live-Regeln handeln. Regeln im Test schreiben nur ins Aktivitätsprotokoll, was sie tun würden. Siehe [Testmodus](rules/test-mode.md). |
| Postfächer | **In Postfächern**: **Alle** oder ein oder mehrere Postfächer | Welche Postfächer die Regel überwacht. **Alle** schließt Postfächer ein, die du später hinzufügst. |
| Bedingungen | **Wenn**, mit **alle zutreffen** oder **mindestens eine zutrifft** | Wie eine Nachricht aussehen muss. Bis zu 20 Bedingungen. Siehe [Bedingungen](rules/conditions.md). |
| Ausnahmen | **Außer wenn** | Trifft **eine** Ausnahme zu, gilt die Regel nicht. Bis zu 20 Ausnahmen. |
| Suche | **Erweitert: mit einer Suche abgleichen** | Optional. Eine Suche in derselben Sprache wie das Suchfeld. Ist sie gesetzt, muss die E-Mail zur Suche **und** zu den Bedingungen passen. Siehe [Suche](using/search.md). |
| Schritte | **Dann** | Was die Regel tut, der Reihe nach. Siehe [Schritte](rules/steps.md). |
| Stopp | **Regeln darunter überspringen** | Hat diese Regel zugetroffen, laufen spätere Regeln für die Nachricht nicht mehr. |

Eine Regel braucht einen Namen, mindestens eine Bedingung oder eine Suche und mindestens einen
Schritt. Mit dem Schalter neben einer Regel in der Liste schaltest du sie ein oder aus, ohne sie
zu löschen.

## Reihenfolge der Auswertung

Regeln laufen von oben nach unten in der Reihenfolge der Liste. Mit den Pfeilen neben einer Regel
verschiebst du sie. Für jede neue Nachricht geht der Hub so vor:

1. Er überspringt Regeln, die ausgeschaltet sind, und Regeln, die das Postfach der Nachricht nicht
   überwachen.
2. Er prüft jede verbleibende Regel: erst die Bedingungen, dann die Ausnahmen, dann die Suche (falls
   vorhanden).
3. **Jede** Regel, die zutrifft, wird ausgeführt, nicht nur die erste. Hat eine zutreffende Regel
   **Regeln darunter überspringen** und ist Live, werden die Regeln darunter für diese Nachricht
   nicht mehr geprüft.
4. Innerhalb einer Regel laufen die Schritte in der angezeigten Reihenfolge. Der eine Schritt, der
   die Nachricht aus ihrem Ordner nimmt (umleiten, abfangen, löschen, archivieren, verschieben,
   Spam), läuft immer zuletzt, egal an welcher Stelle er steht. Eine Regel darf nur einen solchen
   Schritt haben.
5. Nimmt ein Schritt die Nachricht endgültig weg (umleiten, abfangen, löschen), laufen Regeln
   weiter unten dafür nicht mehr. Ihre Einträge im Aktivitätsprotokoll lauten „Die Nachricht wurde
   schon von einer anderen Regel entfernt“.

Wollen mehrere zutreffende Regeln die Nachricht verschieben, findet nur eine Verschiebung statt.
Papierkorb schlägt Spam, Spam schlägt das Verschieben in einen Ordner, Verschieben schlägt
Archivieren. Bei zwei Verschiebungen in Ordner gewinnt die untere Regel. Die Verschiebungen der
anderen Regeln zeigen im Aktivitätsprotokoll „Eine andere Regel hat die Nachricht verschoben“.
Tags sowie Änderungen am Gelesen- und Stern-Status aller zutreffenden Regeln werden alle
angewendet.

> [!TIP]
> Eine Regel im Testmodus stoppt nie spätere Regeln, auch wenn **Regeln darunter überspringen**
> angehakt ist. Der Editor sagt dazu: „Solange die Regel im Test ist, laufen die Regeln darunter
> weiter.“ So kannst du eine neue Regel über deinen bestehenden testen, ohne zu ändern, was diese
> tun.

## Deine erste Regel, Schritt für Schritt

Dieses Beispiel versieht Belege eines Shops mit einem Tag und archiviert sie.

1. Öffne **Einstellungen → Regeln** und wähle **Neue Regel**.
2. Gib bei **Name** `Belege von Acme` ein.
3. Lass **Modus** auf **Live**. Behalte unter **In Postfächern** **Alle** oder wähle ein Postfach.
4. Unter **Wenn** ist die erste Bedingung schon da. Stelle sie auf **Adresse**, **Von**,
   **ist bei Domain** und gib `acme.com` ein. Das trifft auf `billing@acme.com` und
   `noreply@shop.acme.com` zu.
5. Wähle **Bedingung hinzufügen**, stelle sie auf **Text**, **Betreff**, **enthält**, `Beleg`.
   Lass die Einstellung auf **alle zutreffen**.
6. Wähle unter **Dann** **Schritt hinzufügen** → **Tag** und such dir ein Tag aus. Wähle dann
   **Schritt hinzufügen** → **Archivieren**.
7. Sieh dir rechts **Mit neueren E-Mails testen** an. Dort steht, wie viele deiner letzten 50
   Nachrichten zutreffen und was die Regel mit jeder tun würde. Es wird nichts verändert.
8. Wähle **Speichern**. Die Regelliste zeigt die Regel jetzt mit der Zeile „Von ist bei Domain
   „acme.com“ und Betreff enthält „Beleg““.

> **Prüfen:** Der nächste Beleg von Acme kommt mit Tag an und ist archiviert. Unter
> **Einstellungen → Regelaktivität** stehen die Aktionen der Regel mit dem Ergebnis **Erledigt**,
> und die Regelliste zeigt „1-mal zugetroffen“.

> **Wenn es nicht geklappt hat:** Öffne **Regelaktivität** und filtere nach der Regel. Kein Eintrag
> heißt, dass die Regel nicht zugetroffen hat: Vergleiche die Nachricht in **Mit neueren E-Mails
> testen** mit den Bedingungen. Ein Eintrag mit **Fehlgeschlagen** nennt den Grund in seiner
> Detailzeile, zum Beispiel wenn du dich beim Postfach neu anmelden musst.

### Eine Regel auf vorhandene E-Mails anwenden

**Speichern und auf vorhandene E-Mails anwenden** speichert die Regel und führt sie für die
neuesten 10.000 passenden Unterhaltungen aus, die du schon hast. Es laufen die einfachen
Aktionen (Tag, als gelesen markieren, Stern, einfärben, archivieren, verschieben, Spam, Papierkorb)
und die Schritte, die nur dein Postfach ändern: Als ungelesen markieren, Stern entfernen, Löschen
(in den Papierkorb) und In Ordner kopieren. Schritte wie umleiten, weiterleiten, antworten,
abfangen, endgültig löschen oder eine Webadresse aufrufen laufen nie für alte E-Mails. Eine Regel im Testmodus zählt nur: „Regel gespeichert. Sie ist im
Test, deshalb wurde nichts verändert: 12 Unterhaltungen, die du schon hast, passen.“

## So hält Postern Regelaktionen sicher

Regeln können E-Mails senden und Nachrichten aus deinem Postfach entfernen. Ein Fehler kostet hier
mehr als ein falsches Tag, deshalb sind diese Aktionen besonders geschützt.

### Erst eine Kopie

Bevor eine Regel eine Nachricht endgültig entfernt (umleiten, abfangen, endgültig löschen), legt
der Hub eine verschlüsselte Kopie ab, liest sie wieder ein und prüft sie. Erst dann wird die
Nachricht aus dem Postfach gelöscht. Du kannst sie aus **Abgefangene E-Mails**, aus der
**Sendewarteschlange** oder mit **Rückgängig** im Aktivitätsprotokoll zurücklegen. Siehe
[Abgefangene E-Mails](rules/captured-mail.md).

### Bei einem Neustart geht nichts verloren

Jede Regelaktion, die sendet, aufbewahrt oder nach außen ruft, wird in die Datenbank des Hubs
geschrieben, bevor sie beginnt, und jede Etappe ihres Fortschritts wird festgehalten. Stoppt der
Hub (durch ein Update oder einen Stromausfall), macht er beim nächsten Start dort weiter, wo er
aufgehört hat. Siehe [Sendewarteschlange](rules/sending-queue.md).

### Er versucht es erneut und fragt dich dann

Ein Versand oder Webaufruf, der fehlschlägt, wird nach 1 Minute, 5 Minuten, 30 Minuten, 2 Stunden
und 6 Stunden erneut versucht. Danach wartet er in der Sendewarteschlange auf dich, mit **Erneut
versuchen**, **Empfänger ändern**, **Ins Postfach zurücklegen** und **.eml herunterladen**. Kann
der Hub nicht sagen, ob ein unterbrochener Versand rausgegangen ist, schaut er in deinem
Ordner „Gesendet“ nach. Klärt das die Frage nicht, fragt er dich, statt die Nachricht
womöglich doppelt zu senden.

### Limits und Schleifenschutz

Regeln, die E-Mails senden, stoppen an Tageslimits (100 am Tag pro Regel, 200 pro Postfach) und
pausieren 15 Minuten, wenn mehr als 20 in einer Minute rausgehen. Sie senden nie für E-Mails, die
eine Regel gesendet hat, nie für automatische Antworten oder Bounces und nie an die eigene
Adresse des Postfachs. Siehe [Limits und Schutzmaßnahmen](rules/limits.md).

### Testmodus

Neue Regeln, die E-Mails senden, starten im Testmodus. Sie schreiben ins Aktivitätsprotokoll, was
sie tun würden, und ändern nichts. Siehe [Testmodus](rules/test-mode.md).

### Warnungen

Braucht Regel-Mail dich (Senden pausiert, eine Nachricht konnte nicht gesendet werden oder kam
als Bounce zurück, ein Postfach verlangt eine neue Anmeldung, eine Webadresse hat nie geantwortet),
löst der Hub eine Warnung aus. Offene Warnungen erscheinen oben unter **Einstellungen → Regeln**
bei **Braucht deine Aufmerksamkeit**, deine Geräte bekommen eine Benachrichtigung, und du kannst
Warnungen an ntfy, Discord oder Gotify schicken lassen. Siehe [Warnungen](rules/alerts.md).

## Die Seiten in diesem Bereich

| Seite | Was sie behandelt |
|---|---|
| [Bedingungen](rules/conditions.md) | Jede Bedingung und Ausnahme, Operatoren, Muster, Uhrzeit und Zeitzone |
| [Schritte](rules/steps.md) | Jeder Schritt, was er bei Gmail, Microsoft, IMAP und JMAP tut, und seine Risiken |
| [Testmodus](rules/test-mode.md) | Testmodus, „Mit neueren E-Mails testen“, eine Regel auf Live umstellen |
| [Aktivität und Rückgängig](rules/activity.md) | Das Aktivitätsprotokoll, wie lange es aufbewahrt wird, was „Rückgängig“ kann und was nicht |
| [Sendewarteschlange](rules/sending-queue.md) | Phasen, Wiederholungen, unbestätigte Sendungen, Erneut versuchen, Empfänger ändern, Zurücklegen, Herunterladen |
| [Abgefangene E-Mails](rules/captured-mail.md) | E-Mails, die der Hub für Regeln aufbewahrt: Verschlüsselung, Aufbewahrung, Zurücklegen |
| [Limits und Schutzmaßnahmen](rules/limits.md) | Tageslimits, die Pause bei Versandspitzen, Schleifen- und Bounce-Schutz |
| [Warnungen](rules/alerts.md) | ntfy, Discord und Gotify, was eine Warnung auslöst |
| [Webhooks](rules/webhooks.md) | Der Schritt **Webadresse aufrufen** und seine JSON-Payload |
| [Import aus MailManager](rules/mailmanager.md) | `postern-hub import-mailmanager` |
