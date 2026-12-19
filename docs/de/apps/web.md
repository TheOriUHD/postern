---
description: Die in deinen Hub eingebaute Web-App, Anmelden, sie als App installieren, Web-Push-Benachrichtigungen und die Kopie deiner Mails, die der Hub führt, solange du sie benutzt.
sidebar: Web-App
---

# Web-App

Die Web-App ist in den Hub eingebaut: Öffne die Adresse deines Hubs in einem Browser und melde dich an. Diese Seite behandelt das Anmelden, das Installieren als App, Benachrichtigungen und die Kopie deiner Mails, die der Hub dafür führt.

Der Hub liefert die Web-App unter derselben Adresse aus wie seine API, zum Beispiel `https://mail.example.com`. Sie passt immer zur Version des Hubs, du musst also nichts installieren oder aktualisieren. Dieselbe Web-App läuft auch in der [Desktop-App](desktop.md).

## Browser

Nimm eine aktuelle Version von Chrome, Edge, Firefox oder Safari, auf einem Computer oder Handy. Die Web-App ist für moderne Browser gebaut (ES2022). Eine Liste unterstützter Browser-Versionen gibt es nicht.

Einige Funktionen brauchen eine sichere Seite, also HTTPS oder `http://localhost`:

| Funktion | Braucht HTTPS |
|---|---|
| Passkeys | Ja, und einen Hostnamen statt einer IP-Adresse. Sonst bietet die Anmeldeseite keine Passkey-Schaltfläche an. |
| Web Push (Benachrichtigungen bei geschlossenem Tab) | Ja |
| Als App installieren, Offline-Start | Ja (der Service Worker läuft nur auf sicheren Seiten) |
| Alles andere | Nein |

Wie du deinem Hub ein Zertifikat gibst, steht unter [HTTPS](../reach/https.md).

## Erster Besuch

Bei einem neuen Hub öffnet der erste Besuch die Einrichtung: **Hub einrichten**, dann **Admin-Konto erstellen**, dann **Postfach hinzufügen**. Die Einrichtung fragt eventuell nach einem **Einrichtungscode** aus dem Log des Hubs (`postern-hub setup-code` gibt ihn aus). Die [Einrichtungsanleitung](../setup.md) führt dich durch diese Schritte.

Eingeladene Personen bekommen einen Link, der **Konto erstellen** öffnet. Siehe [Nutzer](../admin/users.md).

## Anmelden

Die Anmeldeseite bietet an, was dein Hub eingerichtet hat:

| Methode | Auf der Seite |
|---|---|
| E-Mail und Passwort | **E-Mail**, **Passwort**, **Anmelden** |
| Zwei-Schritt-Verifizierung | Nach dem Passwort: „Gib den 6-stelligen Code aus deiner Authentifizierungs-App ein" oder **Stattdessen einen Wiederherstellungscode verwenden** |
| Passkey | **Mit einem Passkey anmelden** (nur HTTPS oder `localhost`) |
| Single Sign-on | **Weiter mit** und der Name deines Identitätsanbieters, wenn der Hub OIDC eingerichtet hat |
| Ein Code von einem anderen Gerät | **Mit einem Code von einem anderen Gerät anmelden**: siehe [Verbinden](pairing.md#einen-browser-mit-einem-code-anmelden) |

Wie du diese Methoden einrichtest, steht unter [Anmeldemethoden](../admin/sign-in.md).

Hat der Hub diesen Browser abgemeldet, sagt die Anmeldeseite, warum: „Dieses Gerät wurde von einem anderen Gerät abgemeldet, und die darauf gespeicherten Mails wurden entfernt" oder „Du wurdest abgemeldet, weil deine Anmeldung beendet wurde, und die auf diesem Gerät gespeicherten Mails wurden entfernt".

## Als App installieren

Die Web-App ist eine Progressive Web App. Ihr Manifest nennt sie **Postern**, öffnet sie im Posteingang in einem eigenen Fenster, und ein Service Worker hält die App selbst (nicht deine Mails) im Cache, sodass sie auch startet, wenn der Hub nicht antwortet.

- **Chrome und Edge (Computer):** das Installationssymbol rechts in der Adressleiste oder das Browsermenü → **Postern installieren**.
- **Safari auf dem Mac:** **Datei → Zum Dock hinzufügen**.
- **iPhone und iPad (Safari):** die Teilen-Schaltfläche → **Zum Home-Bildschirm**.
- **Android (Chrome):** das Browsermenü → **Zum Startbildschirm hinzufügen** oder **App installieren**.

Das Manifest erklärt außerdem, dass die App `mailto:`-Links öffnen kann. Browser, die das für installierte Apps unterstützen, bieten es eventuell an.

> [!TIP]
> Auf einem Handy ist die [iOS-](ios.md) oder [Android-App](android.md) die bessere Wahl: Sie führt eine eigene Kopie deiner Mails und funktioniert ohne den Hub.

## Benachrichtigungen (Web Push)

Öffne **Einstellungen → Benachrichtigungen**. Unter **Dieses Gerät** hat die Zeile **Benachrichtigungen in diesem Browser** eine Schaltfläche **Einschalten**. Der Browser fragt dann nach der Erlaubnis; erlaube sie.

| Was die Zeile sagt | Bedeutung |
|---|---|
| Kommen auch an, wenn Postern geschlossen ist. | Web Push funktioniert: Der Hub sendet Benachrichtigungen direkt an deinen Browser, auch bei geschlossenem Tab. |
| Für diese Website blockiert. Erlaube Benachrichtigungen in den Website-Einstellungen deines Browsers und schalte sie dann hier ein. | Du (oder der Browser) hast die Berechtigung verweigert. Ändere sie in den Website-Einstellungen des Browsers. |
| Werden angezeigt, solange Postern in einem Tab geöffnet ist. Dein Hub ist nicht dafür eingerichtet, sie bei geschlossener App zuzustellen. | Der Hub bietet keinen Web-Push-Schlüssel an, deshalb erscheinen Benachrichtigungen nur, solange ein Tab offen ist. |

- Web Push ist Ende-zu-Ende zu deinem Browser verschlüsselt und nutzt das [Push-Relay](../relay.md) nicht.
- Ist ein Postern-Tab sichtbar, erscheinen neue Mails als Meldung in der App statt als Systembenachrichtigung.
- Ein Klick auf eine Benachrichtigung öffnet die Unterhaltung.
- **Ton** (standardmäßig an) und **Ausschalten** gelten nur für diesen Browser.
- Welche Mails dich benachrichtigen (**Alle neuen Mails**, **Nur VIPs**, Ruhezeiten), wird für alle Geräte synchronisiert. Siehe [Benachrichtigungen](../using/notifications.md).

## Die Mail-Kopie auf dem Hub

Ein Browser kann sich nicht mit Mailservern verbinden, deshalb holt der Hub die Mails für die Web-App. Auch die Apple-Watch-App liest vom Hub. Die Apps auf deinen anderen Geräten holen Mails direkt von deinen Anbietern und brauchen das nicht. Um Speicherplatz und Arbeit zu sparen, führt der Hub nur dann eine vollständige Kopie deiner Mails, solange du die Web-App oder die Watch-App benutzt:

| Stufe | Wann | Was der Hub synchronisiert |
|---|---|---|
| 1. Vollständige Kopie | Ab deiner letzten Nutzung der Web- oder Watch-App, 7 Tage lang | Alle Ordner, Nachrichtentexte, Suche: alles, was diese Apps zeigen. |
| 2. Beobachten, Kopie bleibt | Ab Tag 7 bis `POSTERN_HUB_MAIL_COPY_DAYS` (Standard 30) | Nur jeden Posteingang: Header der letzten 7 Tage, keine Texte. Genug für Benachrichtigungen, Regeln, Stummschalten, blockierte Absender, den Screener, Nachfassen und Zurückstellen. Der Rest der Kopie bleibt, wie er war. |
| 3. Beobachten, Kopie verworfen | Nach `POSTERN_HUB_MAIL_COPY_DAYS` | Wie Stufe 2. Alles außerhalb des aktuellen Posteingangs wird vom Hub gelöscht. |

Öffnest du die Web-App wieder, geht der Hub sofort zurück zu Stufe 1. Von Stufe 2 holt er dort auf, wo er aufgehört hat. Von Stufe 3 lädt er deine Mails neu herunter, die neuesten zuerst, deshalb dauert es eine Weile, bis ältere Mails erscheinen.

„Die Web-App benutzen" heißt, Mails in einem Browser zu lesen oder in der Desktop-App mit **Keine Mails auf diesem Computer speichern**. Ein Handy oder einen Computer über den Browser anzumelden zählt nicht. Eine verbundene Watch zählt, sobald sie Mails liest, auch bei ihrer Hintergrundaktualisierung.

### Immer eine vollständige Kopie behalten

Schalte **Einstellungen → Lesen & Senden → Wo deine Mails liegen → Vollständige Kopie meiner Mails auf meinem Hub behalten** ein, um Stufe 1 dauerhaft zu behalten. Nutze das, wenn du Mails hauptsächlich in der Web-App liest und nicht willst, dass der erste Besuch nach einer Pause mit einem unvollständigen Postfach beginnt. Es gilt nur für dein Konto.

### Ändern, wie lange die Kopie bleibt

`POSTERN_HUB_MAIL_COPY_DAYS` legt fest, wie viele Tage nach deiner letzten Nutzung der Web-App der Hub die Kopie löscht. Der Wert gilt für alle Nutzer des Hubs. Das Minimum ist 1; ein Wert unter 7 verkürzt auch Stufe 1 auf so viele Tage.

| Installation | Wo du es setzt |
|---|---|
| Docker Compose | `~/postern/compose.override.yaml`, unter `services: hub: environment:`, dann `docker compose up -d` |
| Debian, Fedora, Raspberry Pi OS | `/etc/postern/hub.env`, dann `sudo systemctl restart postern-hub` |
| Desktop-App (eingebauter Hub) | Nicht einstellbar. Die Desktop-App nutzt die Web-App immer mit ihrem eingebauten Hub, die Kopie bleibt also auf Stufe 1. |

Alle Variablen stehen unter [Konfiguration](../configuration.md).

## Wenn der Hub nicht erreichbar ist

Die Web-App behält das, was sie schon geladen hat, im Browser (IndexedDB) und hält die App selbst im Cache, sodass sie starten und diese Mails zeigen kann, solange der Hub weg ist.

- Ein Streifen sagt **Dein Hub ist nicht erreichbar. Änderungen werden gesendet, sobald er wieder da ist.** (oder **Du bist offline.**, wenn der Computer kein Netzwerk hat). Aktionen wie Archivieren oder Als gelesen markieren kommen in eine Warteschlange und werden gesendet, sobald der Hub antwortet.
- Listen und Nachrichten, die in diesem Browser nie geöffnet wurden, lassen sich nicht anzeigen.
- Ist noch nichts gespeichert, sagt die Seite **Dein Hub ist nicht erreichbar.** und versucht es von selbst erneut, mit **Jetzt erneut versuchen**.

Details stehen unter [Arbeiten offline](offline.md#die-web-app-wenn-der-hub-ausfällt).

## Neue Geräte bestätigen

Solange du angemeldet bist, zeigt die Web-App eine Abfrage, wenn jemand einen Code aus **Gerät verbinden** benutzt, um sich bei deinem Konto anzumelden. Ein Handy oder einen Computer aus der Web-App zu bestätigen, fragt zuerst nach deinem Passwort. Siehe [Ein Gerät verbinden](pairing.md).
