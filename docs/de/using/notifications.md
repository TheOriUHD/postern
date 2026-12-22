---
description: Wie Postern entscheidet, wann es dich benachrichtigt, die Benachrichtigungseinstellungen für Konto, Postfach und Gerät, Ruhezeiten, Vorschauen auf dem Handy, Web Push im Browser sowie Benachrichtigungen am Desktop und auf dem Handy.
sidebar: Benachrichtigungen
---

# Benachrichtigungen

Dein Hub entscheidet, wann neue Mail eine Benachrichtigung wert ist, und schickt sie an alle deine
Geräte. So gelten auf jedem Gerät dieselben Regeln. Diese Seite erklärt die Regeln, jede
Benachrichtigungseinstellung und wie Benachrichtigungen einen Browser, die Desktop-App und ein
Handy erreichen.

## So entscheidet der Hub

Wenn eine neue Nachricht in einem deiner Posteingänge ankommt, benachrichtigt dich der Hub, außer
einer dieser Gründe trifft zu:

| Grund | Details |
|---|---|
| Sie ist nicht neu | Mail, die beim Laden des Verlaufs eines Postfachs gefunden wird, Mail, die in einen Ordner zurückverschoben wurde, oder eine Kopie einer Nachricht, über die du schon informiert wurdest (zum Beispiel dieselbe Mail in zwei deiner Postfächer). |
| Sie liegt nicht in einem Posteingang | Mail in Spam, im Papierkorb, in anderen Ordnern, Entwürfe und Mail, die du selbst gesendet hast. |
| Sie ist schon gelesen | Beim Anbieter gelesen, bevor der Hub sie gesehen hat. |
| Der Absender ist blockiert | Siehe [Blockieren](inbox.md#anheften-stummschalten-und-vip). |
| Die Unterhaltung ist stummgeschaltet, zurückgestellt oder im Screener zurückgehalten | |
| **Benachrichtige mich über** sagt etwas anderes | **Nichts**, **Nur VIPs** und der Absender ist kein VIP, oder **Nur Personen** und es ist ein Newsletter oder eine automatische Mail. |
| Die Einstellung des Postfachs sagt etwas anderes | **Keine**, **Nur VIPs** oder **Nur Personen**. |
| Ruhezeiten | Außer der Absender ist ein VIP. |

Eine [Regel](../rules/steps.md) kann das alles für die Mail überstimmen, auf die sie zutrifft:
mit einem Benachrichtigungsschritt, der immer oder nie benachrichtigt.

Jede neue Nachricht bekommt ihre eigene Benachrichtigung; eine zweite in derselben Unterhaltung
ersetzt die erste nicht. Kommt viel Mail auf einmal an, benachrichtigen die ersten 9 einzeln, und
eine weitere Benachrichtigung fasst den Rest zusammen („14 weitere neue Nachrichten“).

Auf iPhone und iPad zeigt das App-Symbol die Zahl der ungelesenen Unterhaltungen in deinem
Posteingang, auch bei geschlossener App: Jede Benachrichtigung über neue Mail bringt sie mit, und
auch anderswo gelesene Mail ändert sie. Solange der Hub nur neuere Mail vorhält (du hast die
Web-App länger nicht benutzt), wird die Zahl beim Öffnen der App aktualisiert.

Neben neuer Mail benachrichtigt dich der Hub, wenn eine zurückgestellte Unterhaltung zurückkommt,
wenn eine Erinnerung zum Nachfassen fällig ist und wenn eine Nachricht nicht gesendet werden
konnte. Diese gehen an jedes Gerät mit aktivierten Benachrichtigungen; **Benachrichtige mich
über**, die Einstellung des Postfachs und die Ruhezeiten gelten dafür nicht.

## Kontoeinstellungen (alle Geräte)

Öffne **Einstellungen → Benachrichtigungen**. Der Abschnitt **Worüber benachrichtigt wird**
wird mit allen deinen Geräten synchronisiert:

| Einstellung | Auswahl | Standard |
|---|---|---|
| **Benachrichtige mich über** | **Alle neuen E-Mails**, **Nur Personen** (keine Newsletter und automatischen Mails), **Nur VIPs**, **Nichts** | **Alle neuen E-Mails** |
| **Ruhezeiten** | An oder aus, mit Start- und Endzeit | Aus, 22:00 bis 07:00 Uhr |
| **Absender und Betreff auf dem Handy anzeigen** | An oder aus | An |

**Ruhezeiten** pausieren die Benachrichtigungen über neue Mail jeden Tag zwischen den beiden
Zeiten. Der Zeitraum darf über Mitternacht gehen (22:00 bis 07:00 Uhr). Mail von VIPs
benachrichtigt trotzdem. Die Zeiten gelten in der Zeitzone deines Hubs (der Umgebungsvariable `TZ`
des Servers), nicht in der deines Geräts. Läuft dein Hub in einer anderen Zeitzone als du, stell
die Zeiten in der Zeit des Hubs ein.

**Absender und Betreff auf dem Handy anzeigen** betrifft nur Push auf Handys: siehe
[Vorschauen auf dem Handy](#vorschauen-auf-dem-handy).

## Pro Postfach

Jedes Postfach hat in **Einstellungen → Postfächer** eine eigene Einstellung **Benachrichtigungen**:

| Auswahl | Bedeutung |
|---|---|
| **Meinen Standard verwenden** (Standard) | Folgt **Benachrichtige mich über**. |
| **Alle neuen E-Mails** | Jede neue Nachricht dieses Postfachs, egal was der Standard sagt. |
| **Nur Personen** | Keine Newsletter und automatischen Mails. |
| **Nur VIPs** | Nur VIP-Absender. |
| **Keine** | Nie für dieses Postfach. |

Jedes Postfach kann außerdem einen eigenen **Ton** haben (den Standardton, Glockenspiel, Glocke
oder Ping, oder keinen).

Über den Posteingang hinaus kannst du dich über neue Mail in einem Ordner benachrichtigen lassen
(im Menü des Ordners einschalten) und über Antworten in einer einzelnen Unterhaltung (**Bei
Antworten benachrichtigen**).

Ruhezeiten gelten für jedes Postfach. Pro Space gibt es keine eigene Einstellung; um eine Gruppe
von Postfächern stummzuschalten, stell jedes einzeln ein. Um eine einzelne Unterhaltung
stummzuschalten, schalte sie stumm.

## Pro Gerät

Der Abschnitt **Dieses Gerät** gilt nur für das Gerät, das du gerade benutzt:

| Einstellung | Was sie bewirkt | Standard |
|---|---|---|
| **Benachrichtigungen in diesem Browser** (Web) / **Benachrichtigungen auf diesem Computer** (Desktop-App) | Ob dieses Gerät überhaupt Benachrichtigungen bekommt. | An, sobald erlaubt |
| **Ton** | Spielt bei jeder Benachrichtigung einen Ton. | An |

Ein Gerät mit ausgeschalteten Benachrichtigungen bekommt keine, egal was die Kontoeinstellungen
sagen. Jedes Gerät, auf dem du angemeldet bist, steht in **Einstellungen → Geräte**. Bei den
Geräten, die Benachrichtigungen bekommen, steht **Benachrichtigungen an**.

## Im Browser (Web Push)

Klicke in der Web-App neben **Benachrichtigungen in diesem Browser** auf **Aktivieren**. Der
Browser fragt nach der Erlaubnis; erlaube sie.

- Unterstützt dein Browser Web Push, siehst du **Benachrichtigungen sind für diesen Browser
  aktiviert, auch wenn Postern geschlossen ist.** Benachrichtigungen kommen dann auch an, wenn
  kein Postern-Tab offen ist, solange der Browser läuft.
- Wenn nicht, siehst du **Benachrichtigungen sind aktiviert, solange Postern geöffnet ist.** Sie
  erscheinen nur, solange ein Postern-Tab offen ist.
- Hast du Benachrichtigungen für die Website blockiert, steht in der Zeile **Für diese Website
  blockiert. Erlaube Benachrichtigungen in den Website-Einstellungen deines Browsers und aktiviere
  sie dann hier.** und die Schaltfläche ist deaktiviert. Ändere das zuerst in den
  Website-Einstellungen des Browsers.

Browser erlauben Web Push nur auf sicheren Seiten: Dein Hub muss über `https://` (oder
`http://localhost`) geöffnet werden. Siehe [Deinen Hub erreichen](../reach.md).

Solange Postern der Tab ist, den du gerade ansiehst, erscheint neue Mail als kurze Meldung in der
App statt als Systembenachrichtigung. Ist der Tab verborgen, bekommst du eine
Systembenachrichtigung.

Der Hub erstellt seine eigenen Web-Push-Schlüssel beim ersten Start; du musst nichts einrichten.
Eine Web-Push-Nachricht enthält Absender, Betreff und die ersten Wörter, verschlüsselt für deinen
Browser: Der Push-Dienst des Browsers (Google, Mozilla oder Apple) leitet sie weiter, kann sie
aber nicht lesen. **Absender und Betreff auf dem Handy anzeigen** gilt nicht für Browser.

**Deaktivieren** beendet die Benachrichtigungen für diesen Browser und entfernt seine
Push-Registrierung.

## In der Desktop-App

Aktiviere **Benachrichtigungen auf diesem Computer** in **Einstellungen → Benachrichtigungen**.
Die Desktop-App zeigt für neue Mail eine Systembenachrichtigung, wenn ihr Fenster nicht dasjenige
ist, in dem du gerade arbeitest, auch wenn sie hinter einer anderen App auf dem Bildschirm liegt.
Wenn du das Hauptfenster schließt, läuft die App weiter, und die Benachrichtigungen kommen
weiter an. Ist der Hub nicht erreichbar, bemerkt die Desktop-App neue Mail selbst und
benachrichtigt dich trotzdem.

Im selben Abschnitt findest du **Standard-Mail-App** (E-Mail-Links auf diesem Computer in Postern
öffnen) und **Optionen der Desktop-App…** (Symbol in der Menüleiste oder im Infobereich, Start bei
der Anmeldung, Schnellnachricht, Rechtschreibung). Siehe [Desktop-App](../apps/desktop.md).

## Auf dem Handy

Handys bekommen Benachrichtigungen über die Push-Dienste von Apple und Google. Diese nehmen nur
Pushs an, die mit den Schlüsseln des App-Entwicklers gesendet werden. Dein Hub übergibt sie an ein
**Push-Relay**, das sie weiterleitet. Ist auf deinem Hub kein Relay eingerichtet
(`POSTERN_RELAY_URL`), bekommen Handys keinen Push. Wie du das Relay einrichtest und was es sehen
kann, steht unter [Push-Relay](../relay.md).

Aktiviere die Benachrichtigungen in der Handy-App unter **Einstellungen → Mitteilungen** (iPhone)
bzw. **Einstellungen → Benachrichtigungen** (Android); das Handy fragt nach der Erlaubnis. Die
Handy-App zeigt dieselben Kontoeinstellungen wie die Web-App (der Schalter für die Vorschau heißt
dort **Vorschauen auf dem Handy anzeigen**). Siehe [iOS](../apps/ios.md) und
[Android](../apps/android.md).

### Vorschauen auf dem Handy

| **Absender und Betreff auf dem Handy anzeigen** | Was der Push enthält |
|---|---|
| An (Standard) | Absender, Betreff und die ersten Wörter der Nachricht. Dieser Text läuft über das Relay und über Apple oder Google. |
| Aus | Nur einen allgemeinen Titel: **Neue E-Mail**, **Eine zurückgestellte Unterhaltung ist zurück**, **Erinnerung zum Nachfassen** oder **Eine Nachricht konnte nicht gesendet werden**. Weder Absender noch Betreff noch Text verlassen deinen Hub. Die App holt die Details selbst, wenn du sie öffnest. |

Die Einstellung betrifft nur Push auf Handys. Browser und Desktop-App zeigen immer Absender und
Betreff, weil ihre Benachrichtigungen nicht in lesbarer Form über Apple oder Google laufen. Mehr
dazu unter [Was das Relay sieht](../relay/what-it-sees.md).

## Warnungen zu Regeln

Auf derselben Seite gibt es den Abschnitt **Warnungen zu Regeln**. Er sendet Warnungen zu Regeln
(Senden pausiert, die Sendewarteschlange braucht dich) an ntfy, Discord oder Gotify. Das sind
keine Benachrichtigungen über Mail; siehe [Regelwarnungen](../rules/alerts.md).

## Wenn keine Benachrichtigungen ankommen

| Symptom | Was du prüfen kannst |
|---|---|
| Nirgends Benachrichtigungen | **Benachrichtige mich über** ist nicht **Nichts**; Ruhezeiten; die Einstellung des Postfachs; ob die Unterhaltung stummgeschaltet oder im Screener zurückgehalten ist. |
| Keine in einem Browser | **Benachrichtigungen in diesem Browser** ist aktiviert, die Website ist in den Browsereinstellungen erlaubt und der Hub ist über https geöffnet. |
| Nur bei geöffnetem Tab | Der Browser unterstützt kein Web Push, oder die Seite ist nicht sicher. |
| Keine auf dem Handy | `POSTERN_RELAY_URL` ist auf dem Hub gesetzt und die App hat die Erlaubnis; siehe [Push-Relay](../relay.md). |
| Zur falschen Nachtzeit | Ruhezeiten folgen der Zeitzone des Hubs. |
