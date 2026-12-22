---
description: Ein neues Gerät mit einem QR-Code oder einem kurzen Code anmelden, es auf einem bereits angemeldeten Gerät bestätigen, die Anmeldung über den Browser, Geräte abmelden und was du tust, wenn eines verloren geht.
sidebar: Ein Gerät verbinden
---

# Ein Gerät verbinden

Diese Seite erklärt die zwei Wege, ein neues Gerät anzumelden, was du bestätigst und warum, welche Grenzen dein Konto schützen und wie du ein Gerät wieder abmeldest.

| Weg | Für | Du brauchst |
|---|---|---|
| **Verbinden**: einen QR-Code scannen oder einen kurzen Code eingeben | Handys und Browser auf einem anderen Computer | Ein bereits angemeldetes Gerät in deiner Nähe |
| **Mit deiner Hub-Adresse anmelden** über den Browser | Handys und die Desktop-App | Die Adresse deines Hubs und dein Passwort, deinen Passkey oder Single Sign-on |

Das Verbinden ist der schnellste Weg, ein Handy hinzuzufügen. Es wird nichts angemeldet, bevor du die Anfrage auf dem Gerät bestätigst, das den Code angezeigt hat.

## Einen Kopplungscode anzeigen

Auf einem Gerät, das schon angemeldet ist:

| Wo | Wie |
|---|---|
| Web-App oder Desktop-App | **Einstellungen → Geräte → Gerät verbinden**. Auch in der Befehlspalette (`⌘K` oder `Strg+K`) als **Gerät verbinden …**. |
| iOS- oder Android-App | **Einstellungen → Geräte → Gerät verbinden** |

Der Dialog **Gerät verbinden** zeigt:

- einen **QR-Code**, den die Handy-App scannt;
- den **Code**, zum Beispiel `K7QF-2M9X`, und wie lange er noch gilt („Gilt noch 4:59");
- **Link kopieren**, einen Link wie `https://mail.example.com/pair#K7QF-2M9X`, der einen Browser auf einem anderen Computer anmeldet;
- **Neuer Code**, der einen frischen erzeugt;
- **Noch keine App?**, mit Links zur Download-Seite.

| Eigenschaft | Wert |
|---|---|
| Gültig für | 5 Minuten ab dem Moment, in dem er angezeigt wird |
| Verwendung | Einmal. Nachdem ein Gerät ihn benutzt hat, ist er weg. |
| Format | 8 Zeichen, angezeigt als zwei Vierergruppen mit Bindestrich. Buchstaben und Ziffern ohne `0`, `1`, `I` und `O`, damit sie sich nicht verwechseln lassen. Groß- oder Kleinschreibung und der Bindestrich spielen bei der Eingabe keine Rolle. |
| Inhalt des QR-Codes | `postern://pair?hub=<your Hub's address>&code=<code>`, dazu das Cloudflare-Access-Token, falls dein Hub eines hat (siehe [unten](#hubs-hinter-cloudflare-access)) |

Die Hub-Adresse im QR-Code und im Link ist `POSTERN_PUBLIC_URL`, wenn sie gesetzt ist, sonst die Adresse, die der angemeldete Browser benutzt hat. Erreichen Handys deinen Hub unter einer anderen Adresse als dein Computer, setze `POSTERN_PUBLIC_URL`. Siehe [Konfiguration](../configuration.md).

**Gerät verbinden** ist ausgegraut, solange dein Hub nicht erreichbar ist: „Zum Verbinden eines Geräts brauchst du deinen Hub, der gerade nicht erreichbar ist".

## Ein Handy mit dem QR-Code verbinden

1. Öffne auf dem Handy Postern und tippe auf **QR-Code scannen**. Erlaube die Kamera, wenn du gefragt wirst. (Auch die Kamera-App des Handys kann ihn scannen; sie öffnet dann Postern.)
2. Das Handy fragt **Mit diesem Hub verbinden?** und zeigt die Adresse des Hubs. Mach nur weiter, wenn es dein Hub ist. Bei einer unverschlüsselten HTTP-Adresse steht dabei „Nicht verschlüsselt (HTTP)". Tippe auf **Fortfahren**.
3. Das Handy zeigt **Auf deinem anderen Gerät bestätigen** mit dem Code.
4. Das angemeldete Gerät zeigt eine Anfrage. Prüfe, ob Name und Code zu dem Handy in deiner Hand passen, und bestätige sie dann (siehe [Die Anfrage bestätigen](#die-anfrage-bestätigen)).
5. Das Handy sagt **Bestätigt**, dann „Deine Postfächer werden eingerichtet … Beim ersten Mal kann das bis zu einer halben Minute dauern."

> **Prüfen:** Das Handy zeigt deinen Posteingang, und **Einstellungen → Geräte** auf dem anderen Gerät listet das Handy auf.

> **Hat es nicht geklappt?** Siehe [Meldungen](#meldungen) unten. Ein QR-Code von woanders ergibt „Dieser QR-Code ist nicht von Postern."

### Den Code stattdessen eingeben

Keine Kamera, oder die Kamera kann ihn nicht lesen: Tippe auf **QR-Code scannen** und dann auf **Code stattdessen eingeben**. Gib die Adresse deines Hubs und den Code neben dem QR-Code ein und tippe auf **Fortfahren**. Unter Android kannst du auch den ganzen Link aus **Link kopieren** in **Hub-Adresse** einfügen.

## Einen Browser mit einem Code anmelden

So meldest du die Web-App auf einem anderen Computer an:

- Öffne den Link aus **Link kopieren** im Browser dieses Computers. Die Seite benutzt den Code von selbst.
- Oder öffne die Anmeldeseite deines Hubs, klicke auf **Mit einem Code von einem anderen Gerät anmelden**, gib den Code ein und klicke auf **Fortfahren**.

Die Seite sagt dann **Auf deinem anderen Gerät bestätigen** und „Warte auf Bestätigung …". Sobald du bestätigst, ist der Browser angemeldet. **Anderen Code verwenden** beginnt von vorn.

## Die Anfrage bestätigen

Jedes angemeldete Gerät, das geöffnet ist, bekommt die Anfrage.

**Web-App und Desktop-App:** Ein Dialog **Auf** *Gerätename* **anmelden?** zeigt den Namen des Geräts, seine Art (iOS, Android, Desktop-App, Webbrowser) und den Code mit „Derselbe Code auf dem Gerät?". **Ablehnen** steht an erster Stelle und hat den Fokus, damit ein versehentlicher Tastendruck nie ein Gerät bestätigt. Klicke auf **Bestätigen**.

Bestätigst du ein Handy oder die Desktop-App in einem Browser, will der Hub einen Beweis, dass du es wirklich bist, denn dieses Gerät erhält deine Postfach-Zugangsdaten:

- Hat dein Konto ein Passwort, fragt der Dialog nach **Deinem Hub-Passwort, um zu bestätigen, dass du es bist**, es sei denn, du hast dich in den letzten 10 Minuten in diesem Browser angemeldet.
- Hat dein Konto kein Passwort (nur Passkey oder Single Sign-on), melde dich in der Web-App ab, wieder an und bestätige innerhalb von 10 Minuten. Der Hub sagt: „Bestätige zu deiner Sicherheit, dass du es bist: Melde dich ab, wieder an und versuche es innerhalb von 10 Minuten erneut."

**iOS- und Android-App:** Eine Meldung **Neues Gerät verbinden?** sagt, welches Gerät sich verbinden will. Tippe auf **Bestätigen** oder **Nicht erlauben**. Ist die App-Sperre an, wartet die Meldung, bis du die App entsperrst.

Die Anfrage muss innerhalb von 5 Minuten beantwortet werden. **Ablehnen** beendet sie, und das neue Gerät sagt „Die Anfrage wurde auf deinem anderen Gerät abgelehnt."

## Mit deiner Hub-Adresse anmelden

iPhone und iPad (**Eigenen Hub verwenden**), Android (**Hub-Adresse eingeben**) und die Desktop-App melden sich über die eigenen Seiten deines Hubs an:

1. Die App öffnet die Anmeldeseite deines Hubs: in einem sicheren Browser-Fenster unter iOS, einem Custom Tab unter Android und einem Anmeldefenster in der Desktop-App.
2. Melde dich mit einer beliebigen Methode an, die dein Hub anbietet: Passkey, Passwort und Zwei-Schritt-Code oder Single Sign-on.
3. Die Seite fragt **Auf** *Gerät* **anmelden?** und zeigt das Gerät. Klicke auf **Erlauben und App öffnen**. War deine letzte Anmeldung in diesem Browser mehr als 10 Minuten her, fragt sie zuerst nach **Deinem Passwort** oder, bei Konten ohne Passwort, nach **Erneut anmelden**.
4. Der Browser gibt einen Einmalcode an die App zurück, die ihn gegen eine eigene Sitzung eintauscht. Der Code gilt 2 Minuten und ist mit PKCE geschützt, sodass nur die App ihn nutzen kann, die die Anmeldung gestartet hat. Die App sieht dein Passwort nie.

**Abbrechen** auf dieser Seite führt zur App zurück, ohne anzumelden („Die Anmeldung wurde abgebrochen. Versuche es erneut, wenn du bereit bist.").

## Hubs hinter Cloudflare Access

Schützt Cloudflare Access deinen Hub, brauchen die Apps sein Service-Token bei jeder Anfrage. Setze das Token am Hub (`POSTERN_ACCESS_CLIENT_ID` und `POSTERN_ACCESS_CLIENT_SECRET`). Der Hub reicht es dann an Apps weiter, die Access bereits passiert und sich angemeldet haben:

- im QR-Code und Link zum Verbinden (nur für angemeldete Nutzer sichtbar);
- bei der Rückgabe der Browser-Anmeldung an die App;
- im Ergebnis der Anmeldung.

Ein Handy, das den QR-Code aus der Web-App scannt, braucht keinen zusätzlichen Schritt. Ein Handy, das sich mit eingetippter Hub-Adresse anmeldet, bestätigt zuerst im Browser-Fenster deine E-Mail-Adresse bei Cloudflare. Das Token ist ein zweites Schloss vor dem Hub, nie ein Ersatz für die Anmeldung. Behandle einen QR-Code zum Verbinden wie einen Schlüssel, solange er gültig ist. Siehe [Cloudflare](../reach/cloudflare.md).

## Meldungen

| Meldung | Wo | Bedeutung |
|---|---|---|
| Dieser Kopplungscode ist ungültig oder abgelaufen | Neues Gerät | Der Code wurde falsch getippt, schon benutzt oder ist älter als 5 Minuten. Hol dir einen **Neuen Code**. |
| Dieser Code ist unvollständig. Scanne den QR-Code erneut. | Handy | Dem gescannten Link fehlt die Hub-Adresse oder der Code. |
| Die Anfrage ist abgelaufen, bevor sie bestätigt wurde. Versuche es erneut. | Handy | Niemand hat innerhalb von 5 Minuten bestätigt. |
| Dieser Code ist abgelaufen | Browser | Dasselbe, für einen Browser. |
| Die Anfrage wurde auf deinem anderen Gerät abgelehnt. / Die Anmeldung wurde abgelehnt | Neues Gerät | Jemand hat **Ablehnen** oder **Nicht erlauben** gewählt. |
| Dieser Code ist abgelaufen / Dieser Code ist aufgebraucht. | Gerät, das den Code zeigt | 5 Minuten sind vergangen. Klicke auf **Neuer Code**. |
| Zu viele Versuche. Warte einen Moment und versuche es erneut. | Überall | Ein Limit (unten). Warte und versuche es dann erneut. |
| Das Passwort stimmt nicht. | Bestätigen in der Web-App | Das Passwort zur Bestätigung war falsch. |
| Melde dich auf diesem Gerät mit deinem Passwort, Passkey oder Single Sign-on an, um deine Postfach-Zugangsdaten hier zu nutzen. | Neues Gerät | Es wurde von einer Sitzung bestätigt, die keine Postfach-Zugangsdaten herausgeben darf. Melde es stattdessen mit der Adresse deines Hubs an. |

## Ratenbegrenzungen

Der Hub begrenzt diese Anfragen pro Client-IP-Adresse oder pro Konto. Die Limits sind fest eingebaut und lassen sich nicht ändern. Jedes beginnt mit einem Schub, danach ist pro Intervall ein weiterer Versuch erlaubt.

| Was | Pro | Schub | Danach ein weiterer alle |
|---|---|---|---|
| Einen Kopplungscode benutzen (scannen oder eingeben) | IP-Adresse | 10 | 30 Sekunden |
| Die Browser-Anmeldung gegen eine App-Sitzung eintauschen | IP-Adresse | 30 | 5 Sekunden |
| Anmeldeversuche | IP-Adresse | 20 | 15 Sekunden |
| Falsche Passwörter oder Codes, auch beim Bestätigen einer Freigabe | Konto | 5 | 1 Minute |

Eine begrenzte Anfrage bekommt HTTP 429 mit einem `Retry-After`-Header und die Meldung „Zu viele Versuche. Warte einen Moment und versuche es erneut." Einen Code anzeigen und auf die Bestätigung warten (das neue Gerät fragt alle 2 Sekunden nach) wird nicht begrenzt.

Hinter einem Reverse-Proxy sieht der Hub die eigene Adresse jedes Clients nur, wenn er dem Proxy vertraut (`POSTERN_TRUST_PROXY`). Sonst teilen sich alle Clients die Adresse des Proxys und damit diese Limits. Siehe [Konfiguration](../configuration.md).

## Ein Gerät abmelden

**Einstellungen → Geräte** listet jedes Gerät auf, das bei deinem Konto angemeldet ist, dieses zuerst, danach nach letzter Aktivität: Name, Plattform, „jetzt aktiv" oder wann es zuletzt gesehen wurde, letzte IP-Adresse und ob Benachrichtigungen an sind. Das Gerät, das du gerade benutzt, ist mit **Dieses Gerät** markiert.

- **Umbenennen** gibt einem Gerät einen deutlicheren Namen (bis zu 80 Zeichen).
- **Abmelden…** fragt „*Name* abmelden?" („Seine Sitzung endet jetzt, und die darauf gespeicherten Mails werden beim nächsten Verbinden entfernt."). **Gerät abmelden** bestätigt.

Was passiert:

1. Der Hub beendet die Sitzungen des Geräts sofort, löscht seine Push-Registrierung und schließt seine Live-Verbindung. Das Gerät erreicht über den Hub weder dein Konto noch deine Einstellungen oder Postfach-Zugangsdaten.
2. Sobald das Gerät den Hub das nächste Mal erreicht, löscht es die Mails und die Postfach-Zugangsdaten, die es gespeichert hatte. Die Desktop-App sagt dann „Du wurdest von … abgemeldet"; die Web-App sagt „Dieses Gerät wurde von einem anderen Gerät abgemeldet, und die darauf gespeicherten Mails wurden entfernt."
3. Das Protokoll unter **Einstellungen → Sicherheit** auf dem Hub hält „Gerät abgemeldet" fest.

Auch Verbinden und Anmeldungen erscheinen dort, als „Gerät verbunden" und „Postfach-Zugangsdaten an eines deiner Geräte gesendet".

## Verlorenes oder gestohlenes Gerät

1. Öffne auf einem anderen Gerät **Einstellungen → Geräte** und melde das verlorene mit **Abmelden…** ab.
2. Prüfe **Einstellungen → Sicherheit** auf Anmeldungen, die du nicht kennst.
3. Ein Gerät im direkten Modus hält deine Postfach-Zugangsdaten. Bis es deinen Hub wieder erreicht, behält es seine Kopie deiner Mails und kann weiterhin deine Anbieter erreichen. Bleibt es vielleicht offline oder glaubst du, dass jemand anderes es hat, ändere diese Zugangsdaten auch beim Anbieter: Ändere das Passwort oder App-Passwort von IMAP-Postfächern und entferne den Zugriff von Postern in den Sicherheitseinstellungen deines Google- oder Microsoft-Kontos. Verbinde die Postfächer danach in Postern neu (**Einstellungen → Postfächer**).

Die App-Sperre auf dem Handy (siehe [iOS](ios.md#app-sperre)) hält die App in der Zwischenzeit für alle geschlossen, die nicht dein Gesicht, deinen Fingerabdruck oder deinen Code haben.
