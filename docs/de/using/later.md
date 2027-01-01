---
description: Zurückstellen, später senden, Senden rückgängig machen, Vorlagen und Erinnerungen zum Nachfassen in Postern, wo jedes davon läuft und was passiert, während deine Geräte aus sind.
sidebar: Zurückstellen, später senden, nachfassen
---

# Zurückstellen, später senden und nachfassen

Diese Seite behandelt die Funktionen, die zu einem späteren Zeitpunkt wirken: Zurückstellen,
später senden, Senden rückgängig machen und Erinnerungen zum Nachfassen, dazu Vorlagen. Kurz
gesagt: Die Timer laufen auf deinem Hub, sie funktionieren also, auch wenn alle Geräte aus sind.
Die Tabelle am Ende zeigt genau, wer was übernimmt.

## Eine Zeit wählen

Zurückstellen, später senden und Nachfassen öffnen alle dieselbe Zeitauswahl. Sie bietet ein paar
Voreinstellungen mit ihrem genauen Datum und ein Feld, in das du eine Zeit in Worten tippst. Eine
Vorschau zeigt, was Postern verstanden hat; drücke `Enter`, um sie zu übernehmen. Kann es den Text
nicht lesen, sagt es **Diese Zeit konnte nicht erkannt werden**.

Funktionierende Eingaben (auf Englisch) sind zum Beispiel: `tomorrow 9am`, `friday at 5pm`,
`next monday`, `in 3 days`, `in 2 hours`, `dec 24 3pm`, `24 dec`, `2026-12-24`, `today 18:00`,
`9:30am`, `noon`. Ein Tag ohne Uhrzeit bedeutet 8:00 Uhr morgens. Die Zeiten gelten in der
Zeitzone deines Geräts.

## Zurückstellen

Zurückstellen nimmt eine Unterhaltung bis zu der Zeit, die du wählst, aus deinem Posteingang.
Dann kommt sie oben in den Posteingang zurück, und du wirst benachrichtigt.

Stelle mit **Zurückstellen** in der Symbolleiste der Unterhaltung zurück, mit der Uhr in einer
Zeile, wenn du darüberfährst, mit der Auswahlleiste oder mit `H`. Die Voreinstellungen:

| Voreinstellung | Zeit | Angeboten |
|---|---|---|
| **Später heute** | In etwa 3 Stunden, zur vollen Stunde | Vor 18:00 Uhr, wenn es noch heute ist |
| **Heute Abend** | 18:00 Uhr heute | Vor 17:00 Uhr |
| **Morgen** | 8:00 Uhr morgen | Immer |
| **Dieses Wochenende** | Samstag 9:00 Uhr | Montag bis Donnerstag |
| **Nächste Woche** | Montag 8:00 Uhr (mindestens zwei Tage entfernt) | Immer |
| **In einem Monat** | 8:00 Uhr, am selben Tag im nächsten Monat | Immer |

Zurückgestellte Unterhaltungen stehen unter **Zurückgestellt**, mit der Zeit, zu der sie
zurückkommen. In einer geöffneten zurückgestellten Unterhaltung sagt die Kopfzeile
**Zurückgestellt bis …** mit **Zurückstellung aufheben**; **Zurückstellung ändern** in der
Symbolleiste wählt eine neue Zeit. Suche sie mit `is:snoozed`.

Zurückstellen ist eine Postern-Funktion: Die Nachrichten bleiben bei deinem Anbieter, wo sie sind
(für andere Mailprogramme weiter im Posteingang). Postern speichert das Zurückstellen auf deinem
Hub, über die `Message-ID` der Nachricht zugeordnet, sodass jedes Gerät denselben Zustand zeigt.

**Wenn die Zeit gekommen ist,** hebt der Hub das Zurückstellen auf, legt die Unterhaltung oben in
den Posteingang und sendet eine Benachrichtigung mit dem Titel **Zurückgestellt: Absender** an
deine Geräte. Das geschieht auf dem Hub, es funktioniert also bei ausgeschalteten Geräten. War der
Hub in diesem Moment selbst aus, holt er das alles nach, sobald er wieder startet.

## Später senden

**Später senden** ist der Pfeil neben **Senden** im Schreibfenster. Es plant die Nachricht, statt
sie zu senden. Die Voreinstellungen:

| Voreinstellung | Zeit | Angeboten |
|---|---|---|
| **Heute Abend** | 18:00 Uhr heute | Vor 16:00 Uhr |
| **Morgen früh** | 8:00 Uhr morgen | Immer |
| **Morgen Nachmittag** | 13:00 Uhr morgen | Immer |
| **Montagmorgen** | 8:00 Uhr am nächsten Montag | Immer |

Auf iPhone und iPad tippst du im Schreibfenster auf die Uhr (**Später senden**), wählst einen
Vorschlag oder **Zeit wählen** und tippst auf **Senden planen**. Um die Zeit zu ändern oder zu
entfernen, bevor du das Fenster schließt, tippe auf den Chip mit der Sendezeit.

Solange eine Nachricht auf das Ende der Rückgängig-Zeit oder ihre geplante Zeit wartet, kann das
iPhone auf dem Sperrbildschirm und in der Dynamic Island einen Countdown zeigen. Er verschwindet,
sobald die Zeit vorbei ist.

Die Meldung sagt **Geplant für …**. Geplante Nachrichten stehen in der Seitenleiste unter
**Geplant**, das erscheint, solange es eine gibt. Jede hat zwei Schaltflächen:

- **Jetzt senden**: sendet sie sofort.
- **Anhalten und bearbeiten**: fragt **Senden dieser Nachricht anhalten?** und legt sie zurück in
  die **Entwürfe** (**Sie kommt zurück in die Entwürfe, wo du sie ändern und erneut senden
  kannst.**).

**Während deine Geräte aus sind:** Eine geplante Nachricht sendet dein Hub zur gewählten Zeit. Die
Desktop- und Handy-Apps übergeben eine geplante Nachricht an den Hub, sobald sie ihn erreichen.
Ist der Hub beim Planen nicht erreichbar, behält die App die Nachricht (**Wird an deinen Hub
übergeben, sobald er erreichbar ist**) und übergibt sie später; kommt die Sendezeit und der Hub
ist weiter nicht erreichbar, sendet die App sie selbst, solange sie läuft. Jede Nachricht hat zu
jedem Zeitpunkt genau einen Absender und wird nie zweimal gesendet.

### Wenn das Senden fehlschlägt

Lehnt der Anbieter die Nachricht aus einem Grund ab, der vorübergehen kann (ein
Verbindungsproblem, ein Ratenlimit), versucht der Hub es nach 1, 5, 15 und 30 Minuten erneut, also
insgesamt fünf Versuche. Nennt ein Anbieter eine Wartezeit, wird sie beachtet. Eine endgültige
Ablehnung (zum Beispiel eine abgelehnte Adresse) beendet das sofort.

Eine Nachricht, die nicht gesendet werden konnte, bleibt unter **Geplant** mit **Nicht gesendet**
und dem Grund (**Dein Mail-Anbieter hat sie nicht angenommen.**). Die Mailliste zeigt ein Banner,
**1 Nachricht konnte nicht gesendet werden.** mit **Prüfen**, und der Hub sendet eine
Benachrichtigung **Nachricht nicht gesendet** mit dem Betreff (auf Handys mit ausgeschalteten
Vorschauen: **Eine Nachricht konnte nicht gesendet werden**). Wähle **Jetzt senden**, um es erneut
zu versuchen, oder **Stoppen und bearbeiten**, um sie zu ändern.

Wartet eine Nachricht nach einem vergeblichen Versuch noch, steht dort **Noch nicht gesendet** mit
dem Grund und dem Zeitpunkt des nächsten Versuchs. Ist eine Nachricht vielleicht schon angekommen,
fragt **Erneut versuchen** nach, bevor sie ein zweites Mal gesendet wird.

Bricht die Verbindung zum Anbieter ab oder stoppt der Hub, während eine Nachricht übergeben wird, hat
dem Hub niemand gesagt, ob sie rausgegangen ist. Er sieht dann in deinem Ordner „Gesendet“ nach: Ist sie
dort, gilt sie als gesendet; ist sie nach zehn Minuten eindeutig nicht dort, wird sie gesendet. Bei
Mailservern, die Gesendetes nicht selbst ablegen, beweist der Ordner nichts. Dann steht an der Nachricht,
dass sie vielleicht schon angekommen ist, und sie wartet auf dich. Von selbst geht sie nie zweimal raus.

## Senden rückgängig machen

Jede Nachricht wartet kurz, bevor sie rausgeht, damit du sie zurückholen kannst. Währenddessen
sagt die Meldung **Wird gesendet…** mit **Rückgängig**. **Rückgängig** oder `Z` holt die Nachricht
zurück ins Schreibfenster: **Nicht gesendet. Deine Nachricht ist wieder geöffnet.** Bei einer
geplanten Nachricht: **Nicht mehr geplant. Deine Nachricht ist wieder geöffnet.** Ist sie schon
raus: **Zu spät zum Rückgängigmachen: Die Nachricht ist schon gesendet.**

Stell die Wartezeit unter **Einstellungen → Lesen und Senden → Senden rückgängig machen** ein:

| Auswahl | Wartezeit |
|---|---|
| **Aus** | Keine, sie geht sofort raus. |
| **5 Sekunden** | 5 s |
| **10 Sekunden** | 10 s (Standard) |
| **20 Sekunden** | 20 s |
| **30 Sekunden** | 30 s |

Das Warten geschieht dort, von wo die Nachricht gesendet wird, nicht im Browser-Tab: Aus der
Web-App sendet der Hub sie nach der Wartezeit, auch wenn du den Tab schließt. Die Desktop- und
Handy-Apps senden die Nachricht nach der Wartezeit selbst, direkt an deinen Anbieter; sie
funktionieren auch ohne den Hub weiter.

## Erinnerungen zum Nachfassen

Eine Erinnerung zum Nachfassen holt eine Unterhaltung zurück, wenn bis zu einer bestimmten Zeit
niemand antwortet.

Du kannst sie an zwei Stellen setzen:

- **Beim Senden:** **Erinnere mich** im Schreibfenster, neben Senden (**Erinnere mich, wenn
  niemand antwortet bis…**). Die Schaltfläche zeigt dann die Zeit. Die Erinnerung beginnt, wenn
  die Nachricht gesendet wird.
- **Bei jeder Unterhaltung:** **Weitere Aktionen → Nachfassen festlegen…** oder `Shift+H`
  (**Erinnere mich, wenn bis dahin niemand geantwortet hat…**). **Nachfassen ändern…** und
  **Nachfassen entfernen** ändern es später.

Die Voreinstellungen sind **Morgen**, **In 3 Tagen**, **In einer Woche** und **In 2 Wochen**, je
um 8:00 Uhr.

Unterhaltungen mit einer Erinnerung stehen unter **Nachfassen** und zeigen in Listen eine Glocke.
Die Kopfzeile der Unterhaltung sagt **Nachfassen …** mit der Zeit.

**Kommt eine Antwort** in der Unterhaltung an, nachdem du die Erinnerung gesetzt hast, wird die
Erinnerung von selbst entfernt, und zur Zeit passiert nichts.

**Kommt die Zeit ohne Antwort,** legt der Hub die Unterhaltung zurück in den Posteingang (auch
beim Anbieter, falls sie archiviert war), setzt sie nach oben und sendet eine Benachrichtigung
**Noch keine Antwort: Betreff**. Das läuft auf dem Hub und funktioniert bei ausgeschalteten
Geräten.

## Vorlagen

Vorlagen sind Text, den du oft sendest. Lege sie unter **Einstellungen → Vorlagen** mit **Neue
Vorlage** an:

| Feld | Was es ist |
|---|---|
| **Name** | Wie die Vorlage aufgelistet wird. |
| **Kürzel** | Optional. Ein Wort (mindestens zwei Buchstaben, Ziffern, `-` oder `_`), das du nach `;` tippst, um die Vorlage einzufügen, zum Beispiel `thanks` für `;thanks`. |
| **Betreff (optional)** | Wird als Betreff genutzt, wenn die Nachricht noch keinen hat. |
| **Text** | Die Vorlage selbst, mit Formatierung. Bilder von deinem Computer können nicht hinein; kopiere sie von einer Webseite. |

So fügst du beim Schreiben eine Vorlage ein:

- Tippe `;` und das Kürzel, zum Beispiel `;thanks`, am Zeilenanfang oder nach einem Leerzeichen
  und drücke dann `Tab` oder `Enter`. Das Kürzel wird durch die Vorlage ersetzt.
- Oder klicke in der Symbolleiste des Schreibfensters auf **Vorlage einfügen** und wähle eine. Das
  Menü zeigt das Kürzel jeder Vorlage.

Vorlagen liegen auf deinem Hub und werden mit jedem Gerät synchronisiert. Das Löschen einer
Vorlage ändert keine Nachrichten, die du schon damit geschrieben hast.

## Wo was läuft

| Funktion | Läuft auf | Geräte aus | Hub aus |
|---|---|---|---|
| Rückkehr zurückgestellter Unterhaltungen | Hub | Funktioniert. | Läuft, wenn der Hub wieder startet. Eine laufende Desktop- oder Handy-App holt die Unterhaltung auch zurück und benachrichtigt dich, solange der Hub nicht erreichbar ist. |
| Erinnerung zum Nachfassen | Hub | Funktioniert. | Wie beim Zurückstellen. |
| Später senden | Hub (ein Gerät nur, solange der Hub nicht erreichbar ist) | Funktioniert. | Eine laufende Desktop- oder Handy-App sendet sie zur Zeit. Sonst geht sie raus, wenn der Hub zurück ist (verspätet). |
| Wartezeit beim Senden rückgängig machen | Hub bei der Web-App; das Gerät bei den Desktop- und Handy-Apps | Web-App: Der Hub sendet. | Desktop- und Handy-Apps senden direkt. Die Web-App braucht den Hub. |
| Vorlagen, Entwürfe | Auf dem Hub gespeichert, synchronisiert | Nicht betroffen. | Apps nutzen ihre synchronisierte Kopie; Änderungen werden später synchronisiert. |

Benachrichtigungen über das Wiederauftauchen zurückgestellter Unterhaltungen und über Erinnerungen
zum Nachfassen gehen an jedes Gerät mit aktivierten Benachrichtigungen. **Benachrichtige mich
über** und Ruhezeiten gelten nur für neue Mail, nicht für diese Erinnerungen (siehe
[Benachrichtigungen](notifications.md)). Mehr dazu, wie die Apps ohne den Hub arbeiten, unter
[Offline- und Direktmodus](../apps/offline.md).
