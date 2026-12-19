---
description: Das Regel-Aktivitätsprotokoll, was jeder Eintrag und jedes Ergebnis bedeutet, die Detailmeldungen, wie lange Einträge aufbewahrt werden und was „Rückgängig“ kann und was nicht.
sidebar: Aktivität und Rückgängig
---

# Aktivität und Rückgängig

Das Aktivitätsprotokoll zeigt, was deine Regeln mit neuen E-Mails gemacht haben, ein Eintrag pro
Schritt, und lässt dich viele dieser Schritte rückgängig machen. Du öffnest es unter
**Einstellungen → Regelaktivität**. Die Seite sagt: „Was deine Regeln mit neuen E-Mails gemacht
haben, die neuesten zuerst. Regeln im Test zeigen, was sie getan hätten.“

## Was ein Eintrag zeigt

Jeder Schritt einer zutreffenden Regel schreibt einen Eintrag. Eine Regel, die eine Nachricht mit
einem Tag versieht und archiviert, schreibt zwei.

| Teil | Beispiel | Bedeutung |
|---|---|---|
| Zusammenfassung | Umleiten an helpdesk@example.com | Was der Schritt tut |
| Ergebnis | **Erledigt** | Siehe die Tabelle unten |
| Label **Test** | **Test** | Die Regel war im Testmodus und der Schritt wurde übersprungen oder ist fehlgeschlagen (simulierte Einträge brauchen kein Label) |
| Betreff und Absender | Rechnung 1042, von billing@acme.com · Belege von Acme | Die Nachricht und der Name der Regel |
| Detail | In die Warteschlange gestellt (rob_...) | Zusätzliche Informationen oder der Grund für ein Überspringen oder einen Fehler |
| Zeit | 09:14 | Wann der Eintrag geschrieben wurde. Mit der Maus darüberfahren zeigt das volle Datum. |
| **Rückgängig** | | Wird angezeigt, wenn sich der Schritt zurücknehmen lässt. Siehe [Rückgängig machen](#rückgängig-machen). |

| Ergebnis | Bedeutung |
|---|---|
| **Erledigt** | Der Schritt wurde ausgeführt oder an die Sendewarteschlange oder den Job-Worker übergeben. |
| **Simuliert** | Die Regel ist im [Testmodus](test-mode.md). Es wurde nichts verändert. |
| **Übersprungen** | Der Schritt lief absichtlich nicht. Das Detail nennt den Grund. |
| **Fehlgeschlagen** | Der Schritt wurde versucht und hat nicht funktioniert. Das Detail nennt den Grund. |

Zum Filtern nutzt du das Menü **Regel** (**Alle Regeln** oder eine Regel) und die
Ergebnis-Schaltflächen **Erledigt**, **Simuliert**, **Übersprungen** und **Fehlgeschlagen**. Ist
keine Schaltfläche gedrückt, werden alle Ergebnisse angezeigt. Die Seite lädt 50 Einträge auf
einmal; **Ältere anzeigen** lädt weitere.

Regeln, die in einer Desktop- oder Mobil-App laufen, während der Hub nicht da ist (siehe
[Regeln](../rules.md)), schreiben nicht ins Aktivitätsprotokoll.

## Zusammenfassungen

| Schritt | Zusammenfassung im Protokoll |
|---|---|
| Archivieren | Archivieren |
| In Ordner verschieben | In Ordner verschieben |
| In Spam verschieben | In Spam verschieben |
| In den Papierkorb verschieben, Löschen | In den Papierkorb verschieben |
| Endgültig löschen | Endgültig löschen |
| Abfangen | Abfangen (auf dem Hub behalten) |
| In Ordner kopieren | In Ordner kopieren |
| Als gelesen markieren, Als ungelesen markieren | Als gelesen markieren, Als ungelesen markieren |
| Mit Stern markieren, Stern entfernen | Markieren, Markierung entfernen |
| Tag | Tag hinzufügen, gefolgt von der internen ID des Tags |
| Posteingangs-Tab | Kategorie setzen: Personen, Benachrichtigungen oder Newsletter |
| Mich benachrichtigen | Immer benachrichtigen, Nicht benachrichtigen |
| Benachrichtigung senden | Benachrichtigung senden |
| Webadresse aufrufen | Webhook aufrufen, mit dem Hostnamen |
| Umleiten | Umleiten an, mit den Adressen |
| Weiterleiten | Weiterleiten an (oder Weiterleiten (als Anhang) an), mit den Adressen |
| Automatisch antworten | Automatische Antwort senden |

## Detailmeldungen

| Detail | Ergebnis | Bedeutung |
|---|---|---|
| In die Warteschlange gestellt (rob_...) | Erledigt | Die E-Mail wurde an die [Sendewarteschlange](sending-queue.md) übergeben. Die ID ist die des Warteschlangeneintrags. |
| Gesendet an helpdesk@example.com | Erledigt | Der Warteschlangeneintrag wurde gesendet. |
| Zugestellt (HTTP 200) | Erledigt | Die Webadresse hat mit diesem Status geantwortet. Siehe [Webhooks](webhooks.md). |
| Schon im Papierkorb | Erledigt | Die Nachricht war schon im Papierkorb. |
| Eine andere Regel hat die Nachricht verschoben | Übersprungen | Mehrere Regeln wollten die Nachricht verschieben, eine andere hat gewonnen. Siehe [Reihenfolge der Auswertung](../rules.md). |
| Die Nachricht wurde schon von einer anderen Regel entfernt | Übersprungen | Eine Regel weiter oben hat die Nachricht weggenommen (umleiten, abfangen, löschen). |
| Entschieden, nachdem die Nachricht gemeldet wurde (die Regel brauchte den Nachrichtentext) | Übersprungen | Ein Schritt **Mich benachrichtigen** oder **Posteingangs-Tab** einer Regel, die den Nachrichtentext brauchte. Siehe [Bedingungen](conditions.md#bedingungen-die-den-nachrichtentext-brauchen). |
| Noch nicht verfügbar | Übersprungen | Diese Hub-Version kann den Schritt nicht ausführen. |
| Schleifenschutz: ... | Übersprungen oder Fehlgeschlagen | Ein Schleifenschutz hat einen Versand gestoppt. Siehe [Limits und Schutzmaßnahmen](limits.md#schleifenschutz). |
| Keine automatische Antwort an ... | Übersprungen | **Automatisch antworten** hat nicht geantwortet. Siehe [Schritte](steps.md#automatisch-antworten). |
| In den letzten 24 Stunden schon an sender@example.com geantwortet | Übersprungen | Das Limit von einer automatischen Antwort pro Tag. |
| Webhook fehlgeschlagen: ... | Fehlgeschlagen | Die Webadresse war nach allen Wiederholungen nicht erreichbar oder hat den Aufruf abgelehnt. |
| Der Nachrichtentext konnte nicht geladen werden: ... | Fehlgeschlagen | Die Regel brauchte den Nachrichtentext, und der Hub konnte ihn in etwa zwei Tagen nicht abrufen. Die Zusammenfassung dieses Eintrags lautet „Prüfe die Bedingungen der Regel“. |

Einträge für E-Mails in der Sendewarteschlange werden aktualisiert, während der Eintrag
weiterläuft. Ein Eintrag, der auf dich wartet, zeigt seinen Fehler in der
[Sendewarteschlange](sending-queue.md).

## Wie lange Einträge aufbewahrt werden

Einträge werden standardmäßig 90 Tage aufbewahrt und dann gelöscht, einmal pro Stunde. Ändere das
unter **Einstellungen → Regeln → Limits und Speicher → Aktivitätsprotokoll aufbewahren für … Tage**
(1 bis 3.650 Tage). Siehe
[Einstellungen für Limits und Speicher](limits.md#einstellungen-für-limits-und-speicher).

## Rückgängig machen

**Rückgängig** macht einen Schritt für eine Nachricht rückgängig. Es erscheint nur bei Einträgen
mit dem Ergebnis **Erledigt**, die sich zurücknehmen lassen und noch nicht rückgängig gemacht
wurden. Danach steht im Eintrag „Rückgängig gemacht“ mit der Uhrzeit, und eine Meldung bestätigt
es: „Rückgängig gemacht: Archivieren“.

| Schritt | Was „Rückgängig“ tut | Wann „Rückgängig“ angeboten wird |
|---|---|---|
| Tag | Entfernt das Tag | Nur, wenn die Nachricht das Tag vorher nicht hatte |
| Als gelesen markieren | Markiert die Nachricht als ungelesen | Nur, wenn sie vorher ungelesen war |
| Als ungelesen markieren | Markiert sie als gelesen | Nur, wenn sie vorher gelesen war |
| Mit Stern markieren | Entfernt den Stern | Nur, wenn sie vorher keinen Stern hatte |
| Stern entfernen | Versieht sie wieder mit einem Stern | Nur, wenn sie vorher einen Stern hatte |
| Archivieren, In Ordner verschieben, In den Papierkorb verschieben, Löschen (in den Papierkorb) | Verschiebt die Nachricht dorthin zurück, wo sie war: in den Posteingang, nach Spam oder in den Ordner, in dem sie lag | Wenn die Verschiebung der Regel gelaufen ist |
| In Spam verschieben | Markiert sie als „kein Spam“, wodurch sie in den Posteingang zurückkommt | Wenn die Verschiebung der Regel gelaufen ist |
| Umleiten, Abfangen, Endgültig löschen | Bricht die Aktion ab, wenn sie noch nicht passiert ist. Sonst legt es die aufbewahrte Kopie ins Postfach zurück, in ihren ursprünglichen Ordner, mit Gelesen- und Stern-Status und ihrem Datum. | Solange der Hub die Aktion oder ihre Kopie noch hat |

Kein „Rückgängig“ gibt es bei **Posteingangs-Tab**, **Mich benachrichtigen**, **Weiterleiten**,
**Automatisch antworten**, **In Ordner kopieren**, **Webadresse aufrufen** und **Benachrichtigung
senden**: Was sie getan haben, lässt sich nicht zurücknehmen. Eine Weiterleitung oder automatische
Antwort, die noch in der Sendewarteschlange wartet, kannst du dort mit **Ins Postfach
zurücklegen** abbrechen.

> [!IMPORTANT]
> „Rückgängig“ bei einer Umleitung legt die Nachricht zurück in dein Postfach. Wurde die Umleitung
> schon gesendet, hat der Empfänger sie trotzdem: Eine E-Mail lässt sich nicht zurückrufen.

Wurde der Warteschlangeneintrag einer Umleitung schon aufgeräumt (30 Tage nach seinem Abschluss),
verwendet „Rückgängig“ die Kopie in [Abgefangene E-Mails](captured-mail.md), solange diese Kopie
noch aufbewahrt wird.

### Wenn „Rückgängig“ nicht klappt

| Meldung | Bedeutung | Was du tun kannst |
|---|---|---|
| Das lässt sich nicht mehr rückgängig machen. Die Nachricht wurde wahrscheinlich seitdem verschoben oder gelöscht. | Die Nachricht ist nicht mehr dort, wo die Regel sie hingelegt hat, oder die aufbewahrte Kopie ist weg. Die Schaltfläche **Rückgängig** verschwindet. | Such die Nachricht mit der Suche oder in [Abgefangene E-Mails](captured-mail.md). |
| Dein Mail-Anbieter hat die Änderung abgelehnt, deshalb wurde nichts rückgängig gemacht. Versuche es in ein paar Minuten noch einmal. | Der Anbieter hat einen Fehler zurückgegeben. | Versuche es später noch einmal. Klappt es weiter nicht, prüfe, ob du dich beim Postfach neu anmelden musst. |
| Dieser Eintrag ist nicht mehr im Aktivitätsprotokoll. | Der Eintrag wurde gelöscht, weil er älter als die Aufbewahrungsdauer war. | |
| Dein Hub kann das noch nicht rückgängig machen. | Der Hub ist älter als die App. | Aktualisiere den Hub. |
| Das wurde nicht rückgängig gemacht. Versuche es noch einmal. | Ein anderer Fehler, zum Beispiel war der Hub nicht erreichbar. | Versuche es noch einmal. |
