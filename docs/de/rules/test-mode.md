---
description: Wie der Testmodus funktioniert, was „Mit neueren E-Mails testen“ zeigt, warum Regeln, die E-Mails senden, im Test starten und wie du eine Regel sicher auf Live umstellst.
sidebar: Testmodus
---

# Testmodus

Mit dem Testmodus beobachtest du eine Regel an echten neuen E-Mails, bevor sie etwas verändert.
Diese Seite erklärt die zwei Wege, eine Regel auszuprobieren (Testmodus und **Mit neueren E-Mails
testen**), und wie du eine Regel auf Live umstellst.

| | Testmodus | Mit neueren E-Mails testen |
|---|---|---|
| Wo | Schalter **Modus** im Regel-Editor | Bereich rechts im Regel-Editor |
| Welche E-Mails | Neue E-Mails, ab jetzt, solange die Regel im Test bleibt | Die neuesten 50 Nachrichten, die du in den Postfächern der Regel schon hast |
| Ergebnis | Einträge in **Regelaktivität** mit dem Ergebnis **Simuliert** | Eine Zahl und eine Liste im Editor, sofort |
| Verändert etwas | Nein | Nein |
| Schreibt ins Aktivitätsprotokoll | Ja | Nein |

## Testmodus

Jede Regel hat einen **Modus**: **Live** oder **Test**. Unter dem Schalter erklärt der Editor ihn:

- **Live**: „Schritte laufen bei neuen E-Mails.“
- **Test**: „Es wird nichts verändert oder gesendet. Jeder Schritt wird als simuliert ins
  Aktivitätsprotokoll geschrieben.“

Eine Regel im Testmodus wird wie eine Live-Regel gegen jede neue Nachricht geprüft. Trifft sie zu,
wird jeder ihrer Schritte mit dem Ergebnis **Simuliert** und derselben Zusammenfassung, die ein
Live-Schritt hätte, in **Einstellungen → Regelaktivität** geschrieben, zum Beispiel „Umleiten an
helpdesk@example.com“. Mit der Nachricht passiert nichts: keine Verschiebung, kein Tag, keine
gesendete E-Mail, keine aufgerufene Webadresse. Die Regelliste zeigt neben der Regel ein Label
**Test**, und ihr Trefferzähler („3-mal zugetroffen“) zählt im Testmodus mit.

Eine Regel im Testmodus stoppt nie spätere Regeln. **Regeln darunter überspringen** wirkt nur in
Live, und der Editor sagt „Solange die Regel im Test ist, laufen die Regeln darunter weiter.“

### Regeln, die E-Mails senden, starten im Test

Eine Regel mit **Umleiten**, **Weiterleiten** oder **Automatisch antworten** wird beim Erstellen in
den Testmodus gesetzt, es sei denn, du hast selbst einen Modus gewählt. Der Editor sagt: „Diese
Regel sendet E-Mails, deshalb startet sie im Test. Beobachte das Aktivitätsprotokoll einige Tage
und stelle sie dann auf Live um.“

Dasselbe passiert, wenn du einer bestehenden Live-Regel den ersten sendenden Schritt hinzufügst:
Der Editor schaltet die Regel auf Test, außer du hast den Modus von Hand gesetzt. Auch der Hub
erzwingt das: Eine Regel, die ohne Modus erstellt oder ohne Modus so geändert wird, dass sie ihren
ersten sendenden Schritt enthält, wird im Test gespeichert.

Stellst du eine sendende Regel auf Live um, warnt der Editor: „Diese Regel sendet E-Mails, sobald
du speicherst.“

### Was ein simulierter Eintrag nicht verrät

Ein simulierter Schritt zeigt, was die Regel tun **würde**. Einige Prüfungen finden erst statt,
wenn ein Schritt wirklich läuft. Ein Schritt, der im Test **Simuliert** zeigt, kann in Live also
trotzdem übersprungen werden oder fehlschlagen:

- der [Schleifenschutz](limits.md#schleifenschutz) (von einer Regel gesendete E-Mails,
  automatische E-Mails, Bounces),
- die Prüfungen von **Automatisch antworten** (Newsletter, No-Reply-Adressen, einmal pro Tag je
  Absender),
- die [Tageslimits und die Pause bei Versandspitzen](limits.md),
- Fehler deines Anbieters (ein abgelehnter Empfänger, ein Postfach, das eine neue Anmeldung
  verlangt).

Nimmt eine Live-Regel über dieser die Nachricht weg (umleiten, abfangen, löschen), zeigen die
Einträge der Testregel **Übersprungen** mit „Die Nachricht wurde schon von einer anderen Regel
entfernt“, so wie in Live.

## Mit neueren E-Mails testen

Der Bereich rechts im Regel-Editor führt die Regel gegen deine neueren E-Mails aus, während du sie
bearbeitest. Er aktualisiert sich einen Moment nach jeder Änderung.

- Er nimmt die neuesten 50 Nachrichten in den Postfächern, die die Regel überwacht.
- Er zeigt, wie viele zutreffen: „4 deiner letzten 50 Nachrichten treffen zu. Es wurde nichts
  verändert.“
- Unter der Zahl listet er die passenden Nachrichten mit Absender, Datum, Betreff und dem, was die
  Regel mit jeder tun würde. **Alle 50 Nachrichten anzeigen** fügt die hinzu, die nicht zutreffen
  (gekennzeichnet mit **Kein Treffer**); **Nur Treffer anzeigen** geht zurück.
- Ein Schritt, den die Regel nicht ausführen konnte, zeigt **übersprungen** mit dem Grund.

Es wird nichts verändert, gesendet oder protokolliert. Der Bereich funktioniert auch für eine
Regel im Live-Modus.

### Meldungen im Bereich

| Meldung | Bedeutung |
|---|---|
| Füge eine Bedingung hinzu, um zu sehen, welche deiner neueren Nachrichten sie erfasst. Es wird nichts verändert. | Die Regel hat noch keine Bedingung und keine Suche. |
| Deine neueren E-Mails werden geprüft… | Der Test läuft. |
| 2 Nachrichten brauchen ihren Text für die Entscheidung, der nicht rechtzeitig geladen wurde. | Die Regel braucht den Nachrichtentext (siehe [Bedingungen](conditions.md#bedingungen-die-den-nachrichtentext-brauchen)). Der Hub lädt Nachrichtentexte bis zu 15 Sekunden lang. Nachrichten, die er nicht rechtzeitig laden konnte, zeigen **Noch nicht zu sagen**. |
| Korrigiere das markierte Feld, um zu sehen, was die Regel erfasst. | Der Hub hat einen Wert abgelehnt, zum Beispiel ein ungültiges Muster. Das Feld ist rot markiert. |
| Der Test wurde nicht ausgeführt. Versuche es noch einmal. | Ein anderer Fehler, zum Beispiel war der Hub nicht erreichbar. |
| 12 Unterhaltungen passen. | Eine Regel, die nur eine Suche und keine Bedingungen verwendet. Die Zahl ist die der Unterhaltungen, aus der Suche. |

Schritte, die du noch nicht ausgefüllt hast, bleiben außerhalb des Tests, bis sie vollständig sind.

## Eine Regel auf Live umstellen

Mach das, sobald das Aktivitätsprotokoll zeigt, dass die Regel die richtigen E-Mails erfasst und
sonst nichts.

1. Öffne **Einstellungen → Regelaktivität**, wähle die Regel im Regelfilter und sieh dir die
   **Simuliert**-Einträge der letzten Tage an. Prüfe jeden Absender und jeden Betreff: Soll der
   Schritt bei dieser Nachricht wirklich laufen?
2. Suche nach E-Mails, die die Regel hätte erfassen sollen, aber nicht erfasst hat. Such sie und
   vergleiche sie mit den Bedingungen in **Mit neueren E-Mails testen**.
3. Prüfe bei einer Umleitung oder Weiterleitung die Zieladresse noch einmal, Buchstabe für
   Buchstabe.
4. Öffne die Regel in **Einstellungen → Regeln**, stelle **Modus** auf **Live** und wähle
   **Speichern**.

> **Prüfen:** Die nächste passende Nachricht erzeugt in **Regelaktivität** Einträge mit dem
> Ergebnis **Erledigt**. Bei einer sendenden Regel erscheint die Nachricht in **Einstellungen →
> Sendewarteschlange** als **Gesendet**, und der Empfänger erhält sie.

> **Wenn es nicht geklappt hat:** Ein Eintrag mit **Übersprungen** oder **Fehlgeschlagen** nennt
> den Grund in seiner Detailzeile. Zu übersprungenen Sendungen siehe
> [Limits und Schutzmaßnahmen](limits.md), zu wartenden E-Mails die
> [Sendewarteschlange](sending-queue.md). Um zurückzugehen, stelle **Modus** wieder auf **Test**:
> Das gilt ab der nächsten Nachricht.

> [!TIP]
> Um eine sendende Regel ohne Risiko von Anfang bis Ende auszuprobieren, lege eine zweite Regel
> wie sie an, die nur ein Testpostfach überwacht und an eine eigene Adresse in einem anderen
> Postfach umleitet oder weiterleitet.
