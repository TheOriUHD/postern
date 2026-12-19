---
description: Die Sendewarteschlange für Regel-Mail, ihre Phasen und Status, Wiederholungen, unbestätigte Sendungen, Bounces und die Aktionen Erneut versuchen, Empfänger ändern, Ins Postfach zurücklegen und .eml herunterladen.
sidebar: Sendewarteschlange
---

# Sendewarteschlange

Die Sendewarteschlange zeigt jede Nachricht, die deine Regeln senden (Umleitungen,
Weiterleitungen, automatische Antworten), und wo sie gerade steht. Eine Nachricht, die sich nicht
senden lässt, wartet hier auf dich; sie wird nie verworfen. Du öffnest sie unter **Einstellungen →
Sendewarteschlange**. Braucht etwas dich, zeigt die Seitenleiste **Regel-Mail braucht dich** mit
einer Zahl.

![Die Sendewarteschlange mit einer Umleitung, die Aufmerksamkeit braucht, und den Aktionen Erneut versuchen, Empfänger ändern und Ins Postfach zurücklegen](../../../apps/site/public/img/queue.webp)

## Was aufgelistet wird

| Eintrag | Aufgelistet |
|---|---|
| Umleiten, Weiterleiten, Automatische Antwort | Immer, ab dem Moment, in dem die Regel zugetroffen hat |
| Abfangen, Endgültig löschen, Kopieren | Nur, solange sie dich brauchen. Normalerweise sind sie in Sekunden fertig und tauchen nie auf. |

Jeder Eintrag zeigt den Betreff, seinen Status, die Art und die Empfänger („Umleiten an
helpdesk@example.com“), das Postfach, die Regel, seinen Fortschritt, einen eventuellen Fehler und
die Zahl der Versuche mit der Zeit des nächsten („2 Versuche · nächster Versuch in 5 Minuten“).

Mit den Schaltflächen oben filterst du: **Braucht dich** (mit Zahl), **Noch nicht gesendet** und
**Alle**. Abgeschlossene Einträge werden 30 Tage nach ihrem Abschluss entfernt.

## Status

| Status | Bedeutung |
|---|---|
| **Wartet** | Soll laufen oder wartet auf den nächsten Versuch |
| **Wird gesendet** | Wird gerade gesendet |
| **Pausiert** | Durch ein [Tageslimit oder die Pause bei Versandspitzen](limits.md) zurückgehalten. Es geht von selbst weiter. |
| **Braucht dich** | Gestoppt. Der Hub versucht es erst wieder, wenn du handelst. |
| **Gesendet** | Fertig |
| **Zurückgelegt** | Du hast die Nachricht ins Postfach zurückgelegt. Der Eintrag ist geschlossen. |

## Phasen

Jeder Eintrag durchläuft feste Phasen. Der Hub hält jede Phase in seiner Datenbank fest, bevor er
weitermacht. Nach einem Neustart (durch ein Update oder einen Stromausfall) macht er also genau
dort weiter, wo er aufgehört hat, und wiederholt nie eine abgeschlossene Phase.

| Phase | Umleiten | Weiterleiten | Automatische Antwort | Abfangen, Endgültig löschen |
|---|---|---|---|---|
| **Kopie gespeichert**: verschlüsselte Kopie auf dem Hub abgelegt und geprüft | Ja | Ja (verborgen aufbewahrt, für **Zurücklegen**) | | Ja |
| **Aus dem Postfach genommen**: beim Anbieter gelöscht | Ja | | | Ja |
| **Bereit zum Senden** | Ja | Ja | Ja | |
| **Gesendet** | Ja | Ja | Ja | |
| **Fertig**: Aufräumen abgeschlossen | Ja | Ja | Ja | Ja |

Eine Umleitung entfernt das Original, bevor sie sendet. Schlägt das Senden danach fehl, ist die
Nachricht trotzdem sicher auf deinem Hub: Du kannst sie erneut senden, woandershin senden oder
zurücklegen.

Nachdem eine Umleitung gesendet wurde, entfernt der Hub die Kopie, die dein Anbieter in den
Ordner „Gesendet“ gelegt hat. Bei einer Weiterleitung oder automatischen Antwort tut er das nur,
wenn **Kopie in „Gesendet“ behalten** ausgeschaltet ist. Er wartet bis zu 10 Minuten darauf, dass
die Kopie des Anbieters erscheint. Hat die Nachricht bei Gmail noch ein anderes Label, wird nur das
Label **Gesendet** entfernt.

## Wiederholungen

Ein Versand, der mit einem vorübergehenden Fehler scheitert (der Server ist nicht erreichbar, ein
Timeout, zu viele Anfragen), wird nach 1 Minute, 5 Minuten, 30 Minuten, 2 Stunden und 6 Stunden
erneut versucht. Verlangt der Anbieter eine längere Wartezeit (`Retry-After`), wartet der Hub
länger. Nach der fünften Wiederholung geht der Eintrag auf **Braucht dich**, und du bekommst eine
[Warnung](alerts.md).

Einige Fehler führen sofort und ohne Wiederholungen zu **Braucht dich**:

| Angezeigter Fehler | Ursache | Was du tun kannst |
|---|---|---|
| Das Postfach verlangt eine neue Anmeldung. | Der Anbieter akzeptiert die Anmeldung des Hubs nicht mehr. | Wähle **Bei you@example.com erneut anmelden**. Sobald das Postfach wieder synchronisiert, starten wartende Einträge von selbst. |
| Die E-Mail wurde abgelehnt. | Der Anbieter hat die Nachricht endgültig abgelehnt, zum Beispiel wegen eines ungültigen Empfängers, oder der Anbieter unterstützt das Senden nicht (ein JMAP-Server ohne Submission). | Lies den Fehler hinter dem Label. Korrigiere die Adresse mit **Empfänger ändern** oder wähle **Ins Postfach zurücklegen**. |
| Wir konnten nicht bestätigen, ob das gesendet wurde. Prüfe deinen Ordner „Gesendet“ oder frag einen Empfänger; „Erneut versuchen“ sendet es noch einmal. | Siehe [Unbestätigte Sendungen](#unbestätigte-sendungen). | Prüfe es und wähle dann **Erneut versuchen** oder lass es so. |

Einträge, die auf eine Anmeldung warten, starten von selbst wieder, sobald das Postfach erneut
synchronisiert: beim ersten Mal sofort, danach höchstens im Abstand von 15 Minuten, 1 Stunde, 6
Stunden und 24 Stunden.

Weitere Labels, die du sehen kannst, solange ein Eintrag noch unterwegs ist:

| Angezeigter Fehler | Bedeutung |
|---|---|
| Der Mailserver hatte ein Problem. Es wird erneut versucht. | Ein vorübergehender Fehler. Der nächste Versuch wird angezeigt. |
| Ein Tageslimit wurde erreicht. | **Pausiert** durch ein [Tageslimit](limits.md). |
| Das Senden ist pausiert, weil in kurzer Zeit viele Nachrichten rausgegangen sind. | **Pausiert** durch die [Pause bei Versandspitzen](limits.md). |

## Unbestätigte Sendungen

Ein Versand kann unterbrochen werden, nachdem die Nachricht den Hub verlassen hat, aber bevor der
Anbieter geantwortet hat, zum Beispiel durch einen Neustart oder eine abgebrochene Verbindung.
Erneut zu senden könnte die Nachricht doppelt zustellen. Deshalb findet der Hub zuerst heraus, was
passiert ist:

1. Er wartet 10 Minuten nach dem Start des Versands, damit der Anbieter die Nachricht ablegen
   kann.
2. Er sucht die Nachricht im Ordner „Gesendet“ des Postfachs, anhand ihrer eindeutigen Message-ID.
3. Findet er sie, wird der Eintrag als **Gesendet** festgehalten.
4. Findet er nichts, sendet er mit derselben Message-ID erneut.
5. Kann er es nicht klären (die Suche schlägt 6 Stunden lang fehl oder der Anbieter lässt sich
   nicht durchsuchen), geht der Eintrag mit „Wir konnten nicht bestätigen, ob das gesendet wurde“
   auf **Braucht dich**.

Bei IMAP-Postfächern, die nicht Gmail sind, legt der Hub die Kopie in „Gesendet“ selbst ab, als
ungelesen markiert, kurz bevor er sendet, und markiert sie danach als gelesen. Eine später
gefundene ungelesene Kopie bedeutet, dass der Versand womöglich nicht stattgefunden hat. Auch das
endet deshalb als unbestätigt statt als gesendet.

Bei einem unbestätigten Eintrag: Sieh in deinem Ordner „Gesendet“ nach oder frag den Empfänger.
Ist die Nachricht nicht angekommen, wähle **Erneut versuchen**. Ist sie angekommen, lass den
Eintrag, er tut nichts weiter.

## Bounces

14 Tage, nachdem eine Regel eine E-Mail gesendet hat, achtet der Hub im Postfach auf Bounces
(Zustellfehlerberichte). Er erkennt sie am Absender (`mailer-daemon`, `postmaster`), an typischen
Betreffs („Undeliverable“, „Delivery Status Notification“, „Mail delivery failed“,
„Unzustellbar“ und andere) oder am Berichtsformat und ordnet sie dem Eintrag über seine Header zu.

Ein passender Bounce:

- setzt den Eintrag auf **Braucht dich** mit „Als Bounce zurückgekommen vor 2 Stunden: 550 5.1.1
  user unknown“ (der Grund aus dem Bericht),
- löst die Warnung „Eine Regel-Mail kam als Bounce zurück: ...“ aus,
- verschiebt die Bounce-Nachricht selbst in den Papierkorb, damit sie deinen Posteingang nicht
  füllt.

**Erneut versuchen** bei einem Eintrag mit Bounce sendet ihn mit einer neuen Message-ID erneut.
**Empfänger ändern** sendet ihn an eine andere Adresse.

## Aktionen

Aktionen erscheinen bei Einträgen, die nicht **Gesendet** oder **Zurückgelegt** sind. Solange ein
Eintrag **Wird gesendet**, sind sie deaktiviert; bist du zu schnell, antwortet der Hub „Dieser
Eintrag wird gerade gesendet. Versuche es gleich noch einmal.“

### Erneut versuchen

Startet den Eintrag mit neuen Wiederholungen noch einmal, auch bei einem Eintrag mit **Braucht
dich**. Die Meldung lautet „Gleich wird es erneut versucht.“ Tageslimits gelten weiterhin. Ist der
Eintrag in der Zwischenzeit abgeschlossen worden, antwortet der Hub „Diese Nachricht wurde schon
gesendet“, „Diese Aktion ist schon erledigt“ oder „Die Nachricht wurde ins Postfach
zurückgelegt; dieser Eintrag ist geschlossen“.

### Empfänger ändern

Für Umleitungen und Weiterleitungen. Öffnet den Dialog **Senden an** mit den aktuellen Adressen.
Gib eine oder mehrere Adressen durch Kommas getrennt ein und wähle **An diese Adresse senden**.
Der Dialog sagt „Die Nachricht wird an die neue Adresse gesendet. Die Regel selbst bleibt, wie sie
ist.“ Die Nachricht bekommt eine neue Message-ID und wird gleich gesendet („Empfänger geändert.
Sie wird gleich noch einmal gesendet.“). Eine Adresse des Postfachs selbst wird abgelehnt, wie im
Regel-Editor.

| Meldung | Bedeutung |
|---|---|
| Füge mindestens eine Adresse hinzu. | Das Feld ist leer. |
| „you@example“ ist keine E-Mail-Adresse. | Eine der Adressen ist ungültig. |

Um die Adresse für künftige E-Mails zu ändern, bearbeite die Regel.

### Ins Postfach zurücklegen

Legt die Nachricht zurück ins Postfach und sendet sie nicht. Die Rückfrage lautet „Die Nachricht
kommt zurück nach you@example.com und wird nicht gesendet.“ Nach **Zurücklegen** siehst du „Zurück
in you@example.com gelegt.“, und der Eintrag zeigt **Zurückgelegt**.

- Wurde die Nachricht noch nicht aus dem Postfach genommen, muss nichts importiert werden: Der
  Eintrag wird einfach abgebrochen.
- Wurde sie schon herausgenommen, importiert der Hub seine Kopie in den ursprünglichen Ordner (oder
  in den Posteingang, wenn der Ordner weg ist), mit Gelesen- und Stern-Status und dem
  ursprünglichen Datum.
- Eine Weiterleitung oder automatische Antwort, die schon gesendet wurde, lässt sich nicht
  zurücklegen: „Diese Nachricht wurde schon weitergeleitet; das Original liegt noch im Postfach“
  oder „Diese automatische Antwort wurde schon gesendet“.

Bei einem Eintrag **Kopieren**, der dich braucht, heißt die Schaltfläche stattdessen **Kopieren
abbrechen**: „Die Nachricht wird nicht kopiert. Sie bleibt, wo sie ist.“

### .eml herunterladen

Lädt die Nachricht als `.eml`-Datei herunter, die du in jedem Mail-Programm öffnen kannst: bei
einem Versand die Nachricht genau so, wie sie gesendet würde; bei Abfangen und Löschen das
aufbewahrte Original. Ein Eintrag **Kopieren** hat nichts zum Herunterladen: „Es wird keine Kopie
dieser Nachricht aufbewahrt“.

## Wenn die Warteschlange nicht vorankommt

| Du siehst | Prüfe |
|---|---|
| Viele Einträge **Wartet** mit wachsender Zahl der Versuche | Der Anbieter hat ein Problem, oder der Hub erreicht ihn nicht. Sieh dir den Fehler unter dem Eintrag und die Protokolle des Hubs an. |
| Einträge **Pausiert** | Ein Tageslimit oder die Pause bei Versandspitzen. Sie laufen von selbst weiter. Siehe [Limits und Schutzmaßnahmen](limits.md). |
| **Braucht dich** mit einem Anmeldefehler | Melde das Postfach unter **Einstellungen → Postfächer** neu an. |
| Nichts aufgelistet, obwohl eine Regel hätte senden sollen | Sieh unter **Einstellungen → Regelaktivität** nach. Die Regel ist vielleicht im Testmodus, oder ein Schutz hat den Versand übersprungen. |
