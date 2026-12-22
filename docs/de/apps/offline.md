---
description: Was weiter funktioniert, wenn dein Hub ausfällt oder das Gerät offline ist, was den Hub braucht, wie offline gemachte Änderungen zurücksynchronisiert werden und wie Konflikte gelöst werden.
sidebar: Arbeiten offline
---

# Arbeiten offline

Die Desktop- und Mobil-Apps sind vollständige Mail-Clients für sich. Diese Seite listet auf, was funktioniert, während dein Hub nicht erreichbar ist, was nicht, und was mit deinen Änderungen passiert, wenn der Hub wieder da ist. Sie behandelt auch die Web-App, die vom Hub abhängt.

Alles hier gilt für Apps im direkten Modus, dem Standard der Desktop- und Mobil-Apps (siehe [Apps](../apps.md#direkter-modus-und-über-deinen-hub)). Das Gerät braucht den Hub einmal, für seine erste Anmeldung: „Der erste Start auf diesem Computer braucht deinen Hub."

## Was ohne den Hub funktioniert

| Funktioniert auf einem Gerät im direkten Modus | Braucht den Hub |
|---|---|
| Mails lesen und durchsuchen | Ein **neues** Gerät anmelden und Verbinden |
| Neue Mails empfangen (das Gerät verbindet sich selbst mit deinen Anbietern) | Die Web-App |
| Alle Mail-Aktionen: archivieren, löschen, verschieben, taggen, markieren, als gelesen markieren, Spam | Mitteilungen auf einem Handy, während seine App geschlossen oder pausiert ist |
| Senden, einschließlich Senden rückgängig machen und später senden | Ein **Google**-Postfach verbinden oder erneut verbinden (Googles Anmeldung führt zum Hub zurück) |
| Entwürfe, Vorlagen, Signaturen, Tags, Regeln und Einstellungen: ändern | Dein Konto, Geräte, das Sicherheitsprotokoll, Einladungen und der Admin-Bereich |
| Zurückstellen, Anheften, Stummschalten und Nachfassen | Regelschritte, die senden, endgültig löschen oder nach außen rufen (siehe [Regeln](#regeln)) |
| Passwort-Postfächer (IMAP), JMAP- und Microsoft-Postfächer hinzufügen oder erneut verbinden | Mails auf deinen anderen Geräten: Sie sehen deine Änderungen erst, wenn der Hub wieder da ist |
| Die Anmeldungen von Google- und Microsoft-Postfächern erneuern | |

Bildschirme, die den Hub brauchen, sagen das, zum Beispiel „Google verbinden braucht deinen Hub, der gerade nicht erreichbar ist" oder „Die Liste deiner Geräte liegt auf deinem Hub".

## Was du siehst

**Desktop-App.** Die Seitenleiste und der Kopf der **Einstellungen** sagen **Hub offline**, mit der Zahl der wartenden Änderungen („Hub offline · 3 Änderungen warten"). Der Hinweis erklärt, dass Mails weiter funktionieren und Änderungen synchronisiert werden, sobald der Hub wieder da ist. Während die wartenden Änderungen gesendet werden, steht dort **Synchronisiere …**.

**iPhone und iPad.** Die Mailliste zeigt eine kleine Anzeige **Hub offline**
(**Verbindung wird wiederhergestellt…**, wenn die Verbindung zur Mail-Engine abgerissen ist), und
**Einstellungen → Info** sagt unter **Dein Hub**, dass er **nicht erreichbar** ist.

**Android.** Ein Streifen oben sagt, dass der Hub nicht erreichbar ist, dass Mails weiter funktionieren und Änderungen später synchronisiert werden. **Einstellungen → Info** zeigt **Dein Hub: Nicht erreichbar · 3 Änderungen warten** und **Zuletzt mit deinem Hub abgeglichen**.

**Gar kein Netzwerk.** Die Apps sagen **Du bist offline** und zeigen die Mails, die sie haben. Mail-Aktionen und Sendungen warten im Postausgang des Geräts, bis das Netzwerk wieder da ist.

## Änderungen, während der Hub weg ist

Antwortet der Hub nicht, wartet das Gerät nicht auf ihn:

1. Es wendet deine Änderung sofort auf dem Gerät an, sodass du sie gleich siehst.
2. Es speichert die Änderung in einer Warteschlange auf dem Gerät, in der Reihenfolge, in der du sie gemacht hast.
3. Es prüft alle 15 Sekunden, ob der Hub da ist, und verbindet sich neu, sobald er antwortet.
4. Es sendet die Änderungen aus der Warteschlange in ihrer ursprünglichen Reihenfolge. Die Antwort des Hubs wird dann auf jedem Gerät zum endgültigen Stand.

Beendest du die App, bleibt die Warteschlange auf dem Datenträger und wird beim nächsten Start gesendet.

### Konflikte

| Situation | Was passiert |
|---|---|
| Du hast etwas auf zwei Geräten geändert | Die Änderung, die den Hub zuletzt erreicht, gewinnt. Einstellungen werden pro Einstellung zusammengeführt: Änderst du zwei verschiedene Einstellungen auf zwei Geräten, bleiben beide erhalten. |
| Du hast denselben Entwurf auf zwei Geräten bearbeitet | Beide Versionen bleiben erhalten: Die Version des Geräts wird ein neuer Entwurf mit dem Titel „(Konflikt) …" neben dem anderen. |
| Der Hub lehnt eine Änderung aus der Warteschlange ab (zum Beispiel, weil das Objekt anderswo gelöscht wurde) | Die Änderung wird verworfen, und die Version des Hubs kommt zurück. Das Gerät zeigt die Mitteilung „Eine Änderung konnte nicht gespeichert werden: …". |
| Der Hub meldet einen Serverfehler | Die Änderung wird später erneut versucht. Nach 5 fehlgeschlagenen Versuchen wird sie verworfen, damit sie die Änderungen dahinter nicht blockiert. |
| Der Hub ist nicht erreichbar | Die Warteschlange wartet, in Reihenfolge, und wird gesendet, wenn der Hub wieder da ist. |

Der Status pro Nachricht (Zurückstellen, Anheften, Stummschalten, Nachfassen, Screener) wird pro Nachricht gespeichert, über die Message-ID der Nachricht, damit dieselbe Nachricht auf jedem Gerät denselben Status hat.

## Senden ohne den Hub

- **Jetzt senden** (einschließlich des Zeitfensters zum Rückgängigmachen): Das Gerät sendet die Nachricht selbst über deinen Anbieter und legt sie unter Gesendet ab. Das braucht keinen Hub, nur eine Verbindung zu deinem Anbieter. Ist der Anbieter nicht erreichbar, bleibt die Nachricht im Postausgang und wird später erneut versucht.
- **Später senden**, Hub erreichbar: Das Gerät übergibt die Nachricht an den Hub, der sie pünktlich sendet, auch wenn alle Geräte aus sind.
- **Später senden**, Hub nicht erreichbar: Das Gerät behält die Nachricht. Der Postausgang zeigt „Wird von diesem Gerät gesendet · Wird an deinen Hub übergeben, sobald er erreichbar ist". Ist der Hub vor dem Sendezeitpunkt wieder da, übergibt das Gerät sie. Kommt der Sendezeitpunkt, während der Hub noch weg ist und die App läuft, sendet das Gerät sie selbst.

Immer nur eine Seite besitzt eine geplante Nachricht, und beide überspringen eine Nachricht, deren Message-ID schon unter Gesendet liegt, damit sie nie doppelt gesendet wird.

## Mitteilungen, Zurückstellen und Regeln

Normalerweise erledigt der Hub das für alle Geräte. Ist er nicht erreichbar, übernimmt eine laufende App einen Teil der Arbeit:

| Aufgabe | Während der Hub weg ist |
|---|---|
| Mitteilungen über neue Mails | Die App zeigt eine eigene Mitteilung für neue Mails im Posteingang. Ist der Hub erreichbar, benachrichtigt nur er, sodass du nie zwei bekommst. |
| Erinnerungen für Zurückstellen und Nachfassen | Die App holt zurückgestellte Mails zurück und zeigt Nachfass-Erinnerungen selbst an. Sie prüft alle 15 Sekunden. |
| Regeln | Siehe unten. |

Das geschieht nur, solange die App läuft. Eine vom Betriebssystem pausierte Handy-App oder eine geschlossene Desktop-App erledigt nichts davon.

### Regeln

Der Hub führt deine [Regeln](../rules.md) aus. War der Hub länger als 2 Minuten nicht erreichbar, führt ein laufendes Gerät sie selbst für neu eintreffende Mails aus, anhand der Kopie deiner Regeln, die es vom Hub bekommen hat. Es führt nur Schritte aus, die sich gefahrlos wiederholen lassen: verschieben, archivieren, taggen, markieren und Ähnliches. Es überspringt jeden Schritt, der sendet, endgültig löscht oder nach außen ruft: Umleiten, Weiterleiten, Antworten, Erfassen, Kopieren, Webhook, Nachrichtenbenachrichtigungen und endgültiges Löschen. Diese laufen nur auf dem Hub.

Auf einem Gerät ausgeführte Regeln werden nicht in der **Regelaktivität** festgehalten.

## Wenn der Hub wieder da ist

- Die Änderungen aus der Warteschlange gehen der Reihe nach an den Hub (**Synchronisiere …**).
- Vom Gerät behaltene zeitgesteuerte Sendungen werden übergeben.
- Änderungen von deinen anderen Geräten treffen ein.
- Mitteilungen und Regeln gehen zurück an den Hub.

Du musst nichts tun. Zeigt die Desktop-App den Hub lange als offline an, prüfe, ob der Hub läuft und der Computer ihn erreichen kann (VPN, Tailscale). Siehe [Fehlerbehebung](../troubleshooting.md).

## Postfach-Zugangsdaten offline

Das Gerät führt eine eigene verschlüsselte Kopie deiner Postfach-Zugangsdaten und erneuert Zugriffstokens von Google und Microsoft selbst. Verbindest du ein Passwort-, JMAP- oder Microsoft-Postfach erneut, während der Hub weg ist (zum Beispiel mit einem neuen App-Passwort), prüft das Gerät die neue Anmeldung beim Anbieter, nutzt sie sofort und gibt sie an den Hub weiter, sobald er wieder da ist. Der Hub behält die neueste Anmeldung und reicht sie an deine anderen Geräte weiter.

## Die Web-App, wenn der Hub ausfällt

Die Web-App bekommt alles vom Hub, deshalb kann sie ohne ihn viel weniger:

- Sie startet aus dem Cache des Browsers, wenn die Seite installiert ist oder schon einmal geöffnet wurde (nur HTTPS).
- Sie zeigt die Unterhaltungen und Nachrichten, die sie in diesem Browser schon geladen hat. Bei anderen steht „Du bist offline und aus dieser Liste ist noch nichts auf diesem Gerät gespeichert."
- Mail-Aktionen wie Archivieren oder Als gelesen markieren kommen in eine Warteschlange und werden gesendet, sobald der Hub wieder da ist. Ein Streifen sagt **Dein Hub ist nicht erreichbar. Änderungen werden gesendet, sobald er wieder da ist.**
- Neue Mails, die Suche über alle Mails und andere Hub-Anfragen schlagen fehl, bis der Hub antwortet.
- Ist im Browser noch nichts gespeichert, sagt die Seite **Dein Hub ist nicht erreichbar.**, zählt bis zum nächsten Versuch herunter und bietet **Jetzt erneut versuchen** an.

## Apps über deinen Hub, wenn der Hub ausfällt

**Desktop-App mit Keine Mails auf diesem Computer speichern:** Das Fenster zeigt eine Offline-Seite und versucht es nach 5, 10 und 20 Sekunden erneut, danach alle 30 Sekunden. Siehe [Desktop-App](desktop.md#starten-neustarten-und-offline-betrieb).

**Android ohne Engine:** Die App zeigt die Mails, die sie auf dem Handy gespeichert hat („Gespeicherte Mails werden angezeigt. Änderungen werden gesendet, sobald der Hub wieder da ist."), und stellt deine Änderungen in eine Warteschlange.
