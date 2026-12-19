---
description: Die E-Mails, die dein Hub für Regeln aufbewahrt (abgefangene, umgeleitete und endgültig gelöschte Nachrichten), wie sie gespeichert und verschlüsselt werden, wie lange sie aufbewahrt werden und wie du sie liest, herunterlädst, zurücklegst oder löschst.
sidebar: Abgefangene E-Mails
---

# Abgefangene E-Mails

Nimmt eine Regel eine Nachricht aus deinem Postfach, bewahrt der Hub zuerst eine Kopie auf. Diese
Seite erklärt, was aufbewahrt wird, wie es geschützt ist, wie lange und wie du eine Nachricht
zurückbekommst. Die Liste öffnest du unter **Einstellungen → Abgefangene E-Mails**. Die Seite
sagt: „E-Mails, die deine Regeln aus einem Postfach genommen und auf deinem Hub aufbewahrt haben.
Lies sie, lade sie herunter oder leg sie zurück.“

## Was aufbewahrt wird und wie lange

| Art | Filter | Stammt von | Aufbewahrt |
|---|---|---|---|
| Abgefangen | **Abgefangen** | Dem Schritt [Abfangen](steps.md#abfangen) | Bis du sie löschst („Aufbewahrt, bis du sie löschst“) |
| Umgeleitet | **Umgeleitet** | Dem Original einer [Umleitung](steps.md#umleiten) | Standardmäßig 30 Tage („Aufbewahrt bis 12. Jan.“) |
| Endgültig gelöscht | **Endgültig gelöscht** | [Löschen](steps.md#löschen) mit **Endgültig löschen, statt in den Papierkorb zu verschieben** | Standardmäßig 30 Tage |

Auch die Originale von Weiterleitungen werden aufbewahrt, damit sich eine Weiterleitung, die noch
nicht rausgegangen ist, zurücklegen lässt. Sie stehen nicht in dieser Liste und folgen derselben
Aufbewahrungsdauer.

Die Aufbewahrungsdauer legst du unter **Einstellungen → Regeln → Limits und Speicher →
Entfernte E-Mails aufbewahren für … Tage** fest (1 bis 3.650 Tage; Hinweis: „Kopien umgeleiteter
und endgültig gelöschter E-Mails. Abgefangene E-Mails bleiben, bis du sie löschst.“). Sie zählt ab
dem Moment, in dem die Aktion der Regel abgeschlossen war. Der Hub entfernt abgelaufene Kopien
einmal pro Stunde, aber nie eine Kopie, die noch gebraucht wird:

- Die Aktion ist noch nicht abgeschlossen (zum Beispiel eine Umleitung, die in der
  Sendewarteschlange wartet),
- die Regel-Mail kam als Bounce zurück und wartet auf dich,
- die Regel-Mail wurde vor weniger als 14 Tagen gesendet, dem Zeitraum, in dem der Hub auf Bounces
  achtet,
- die Nachricht wird gerade zurückgelegt.

> [!IMPORTANT]
> Abgefangene E-Mails gibt es nur auf deinem Hub. Sie sind nicht in deinem Postfach, nicht in
> deinen Apps und nicht bei deinem Anbieter. Sichere das Datenverzeichnis des Hubs und seinen
> Master-Schlüssel, sonst gehen sie mit dem Hub verloren. Siehe [Backups](../admin/backups.md).

## Wie Kopien gespeichert werden

Bevor eine Regel eine Nachricht beim Anbieter löscht, macht der Hub Folgendes:

1. Er lädt die vollständige Originalnachricht herunter (Header, Text, Anhänge).
2. Er verschlüsselt sie mit AES-256-GCM mit dem Datenschlüssel deines Kontos, der selbst durch den
   Master-Schlüssel des Hubs geschützt ist.
3. Er schreibt sie in eine Datei im Datenverzeichnis des Hubs (`blobs/custody/`) und schreibt sie
   auf den Datenträger.
4. Er liest die Datei wieder ein, entschlüsselt sie und vergleicht ihre SHA-256-Prüfsumme mit der
   des Originals.
5. Erst dann vermerkt er sie als gespeichert, und erst danach löscht er die Nachricht beim
   Anbieter.

Schlägt davon etwas fehl, bleibt die Nachricht im Postfach, und die Aktion wird erneut versucht.
Eine verschlüsselte Kopie lässt sich ohne den Master-Schlüssel nicht lesen. Das Datenverzeichnis
allein zu kopieren legt deine E-Mails also nicht offen. Siehe
[Verschlüsselung](../security/encryption.md).

## Die Liste

Jeder Eintrag zeigt den Betreff, die Art (**Umgeleitet** oder **Endgültig gelöscht**; abgefangene
E-Mails haben kein Label), **Zurückgelegt**, falls sie wiederhergestellt wurde, den Absender, das
Postfach, die Regel, wie lange sie aufbewahrt wird und wann sie entnommen wurde. Mit **Alle**,
**Abgefangen**, **Umgeleitet** und **Endgültig gelöscht** filterst du. Die Seite zeigt 50 Einträge
auf einmal; **Ältere anzeigen** lädt weitere.

Wähle einen Eintrag, um ihn zu öffnen. Die Leseansicht zeigt Von, An, Cc, **Empfangen**,
**Postfach**, die Namen der Anhänge und den reinen Text der Nachricht. Eine Nachricht ohne
Nur-Text-Teil zeigt „Diese Nachricht hat keinen reinen Text. Lade die .eml-Datei herunter, um
alles zu sehen.“

## Ins Postfach zurücklegen

**Ins Postfach zurücklegen** importiert die Nachricht zurück in das Postfach, aus dem sie kam:

- in ihren ursprünglichen Ordner oder in den Posteingang, wenn es diesen Ordner nicht mehr gibt,
- mit ihrem Gelesen-, Stern- und Beantwortet-Status,
- mit ihrem ursprünglichen Empfangsdatum, sodass sie dort einsortiert wird, wo sie war.

Die Schaltfläche heißt danach **Schon zurückgelegt**, und der Eintrag bekommt das Label
**Zurückgelegt**. Gehört ein Eintrag der Sendewarteschlange zu der Nachricht, wird er
geschlossen, damit die Nachricht nicht mehr gesendet wird.

| Meldung | Bedeutung | Was du tun kannst |
|---|---|---|
| Diese Nachricht wird gerade zurückgelegt. Versuche es gleich noch einmal. | Ein Zurücklegen dieser Nachricht läuft schon (zum Beispiel durch einen Doppelklick). | Warte einen Moment und lade neu. |
| Das Postfach gibt es nicht mehr. Lade stattdessen die Nachricht herunter. | Du hast das Postfach aus Postern entfernt. | Nutze **.eml herunterladen** und importiere die Datei in einem anderen Mail-Programm. |
| Das Postfach hat die Nachricht nicht zurückgenommen: ... | Der Anbieter hat den Import abgelehnt. | Lies den Grund. Prüfe, ob das Postfach angemeldet und nicht voll ist, und versuche es dann erneut. |
| Sie wurde nicht zurückgelegt. ... | Ein anderer Fehler. | Versuche es noch einmal. |

**Rückgängig** im [Aktivitätsprotokoll](activity.md) und **Ins Postfach zurücklegen** in der
[Sendewarteschlange](sending-queue.md) leisten dasselbe für eine einzelne Regelaktion.

## .eml herunterladen

**.eml herunterladen** speichert die Originalnachricht als Datei. Jedes Mail-Programm kann sie
öffnen, und die meisten können sie in ein Postfach importieren. Das funktioniert bei jedem
Eintrag, auch nachdem er zurückgelegt wurde.

## Löschen

**Löschen** entfernt die Kopie des Hubs. Die Rückfrage lautet „Diese Nachricht endgültig löschen?
Die Kopie deines Hubs wird entfernt. Das lässt sich nicht rückgängig machen.“

Eine Kopie, die eine E-Mail in der Warteschlange noch braucht, lässt sich nicht löschen: „Eine
Regel-Mail in der Warteschlange braucht diese Kopie noch. Lege sie zurück oder lass sie erst
senden.“

## Speicherplatz

Abgefangene E-Mails belegen Platz im Datenverzeichnis des Hubs, ungefähr so viel wie die
Originalnachrichten. Sie bleiben, bis du sie löschst. Eine ausgelastete Regel mit **Abfangen**
lässt den Bestand also unbegrenzt wachsen. Prüfe ab und zu die Größe des Datenvolumens und lösche,
was du nicht mehr brauchst. Umgeleitete und gelöschte E-Mails schrumpfen nach der
Aufbewahrungsdauer wieder.
