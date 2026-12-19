---
description: Was eine Regelwarnung auslöst, wo du sie siehst und wie du Warnungen an ntfy, Discord oder Gotify schickst, auch an Server in deinem eigenen Netzwerk.
sidebar: Warnungen
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Warnungen

Der Hub löst eine Warnung aus, wenn Regel-Mail dich braucht: Das Senden wurde pausiert, eine
Nachricht konnte nicht gesendet werden oder kam als Bounce zurück, ein Postfach verlangt eine neue
Anmeldung oder eine Regelaktion ist endgültig fehlgeschlagen. Diese Seite listet die Warnungen auf,
sagt, wo sie erscheinen, und zeigt, wie du sie an ntfy, Discord oder Gotify schicken lässt.

## Was eine Warnung auslöst

| Titel | Ausgelöst, wenn | Meldung, zum Beispiel |
|---|---|---|
| Regel-Mail ist pausiert | Ein Tageslimit erreicht wurde oder die Pause bei Versandspitzen begann | Die Regel hat ihr Limit von 100 E-Mails am Tag erreicht |
| | | Mehr als 20 Regel-Mails in einer Minute: Das Senden aus diesem Postfach ist für 15 Minuten pausiert |
| Regel-Mail braucht deine Aufmerksamkeit | Ein Warteschlangeneintrag nach seinen Wiederholungen gestoppt wurde oder abgelehnt wurde | Eine Regel-Mail braucht deine Aufmerksamkeit: 550 5.1.1 user unknown |
| | Der Hub nicht sagen kann, ob ein unterbrochener Versand rausgegangen ist | Wir konnten nicht bestätigen, ob eine Regel-Mail gesendet wurde. Sie wartet auf dich. |
| | Eine Regel-Mail als Bounce zurückkam | Eine Regel-Mail kam als Bounce zurück: 550 5.1.1 user unknown |
| Ein Postfach verlangt eine neue Anmeldung | Regel-Mail wartet, weil der Anbieter die Anmeldung nicht mehr akzeptiert | Das Postfach muss neu angemeldet werden. Regel-Mail wartet. |
| Eine Regelaktion ist fehlgeschlagen | Ein Schritt **Webadresse aufrufen** nach allen Wiederholungen fehlgeschlagen ist | Der Webhook einer Regel konnte nicht an hooks.example.com zugestellt werden: HTTP 500 |

Die Ursachen findest du unter [Limits und Schutzmaßnahmen](limits.md) und
[Sendewarteschlange](sending-queue.md).

## Wo du Warnungen siehst

- **In der App**: Offene Warnungen stehen oben unter **Einstellungen → Regeln** bei **Braucht deine
  Aufmerksamkeit**, mit einem Link zur Stelle, an der du das Problem behebst (**Sendewarteschlange
  öffnen** oder **Postfächer öffnen**) und **Schließen**.
- **Auf deinen Geräten**: Jede neue Warnung schickt eine Benachrichtigung an deine angemeldeten
  Geräte, mit Titel und Meldung der Warnung.
- **In deinen Warnkanälen**: ntfy, Discord oder Gotify, wenn du sie unten einrichtest.

Dasselbe Problem löst nicht immer wieder eine neue Warnung aus. Solange eine Warnung offen ist,
wird eine Wiederholung derselben Bedingung (gleiche Art, gleiches Postfach, gleiche Regel; bei
Anmeldung und Pause bei Versandspitzen: gleiches Postfach) nur hochgezählt: Die Meldung endet dann
auf „(3-mal)“. Deine Geräte und Kanäle erfahren es einmal, wenn die Warnung entsteht. Nachdem du
sie **Schließen** gewählt hast, löst das nächste Auftreten eine neue Warnung aus. Geschlossene
Warnungen werden 30 Tage aufbewahrt. Die Liste zeigt höchstens 200 Warnungen.

## Warnkanäle

Richte Kanäle unter **Einstellungen → Benachrichtigungen → Warnungen zu Regeln** ein. Der Bereich
sagt: „Bekomm eine Nachricht an anderer Stelle, wenn Regel-Mail dich braucht: Das Senden wurde
pausiert, eine Nachricht konnte nicht gesendet werden oder ein Postfach verlangt eine neue
Anmeldung.“ Du kannst einen, zwei oder alle drei einschalten.

Dieselben Kanäle erhalten auch Schritte **Benachrichtigung senden**, bei denen **Auch an deine
Warnkanäle senden** angehakt ist (siehe [Schritte](steps.md#benachrichtigung-senden)).

Tokens und Webhook-Adressen werden auf dem Hub verschlüsselt gespeichert und nie wieder angezeigt.
Ein Feld mit einem gespeicherten Geheimnis sagt „Gespeichert. Tippe, um es zu ersetzen.“; gib
einen neuen Wert ein, um es zu ersetzen, oder wähle **Entfernen** und **Speichern**, um es zu
löschen.

### ntfy

[ntfy](https://ntfy.sh) liefert Push-Nachrichten an seine Handy- und Desktop-Apps. Du kannst den
öffentlichen Server `ntfy.sh` oder deinen eigenen verwenden.

1. Abonniere in der ntfy-App ein Topic mit einem Namen, der schwer zu erraten ist, zum Beispiel
   `postern-alerts-7f3k9q`. Auf `ntfy.sh` kann jeder, der den Topic-Namen kennt, mitlesen.
2. Öffne in Postern **Einstellungen → Benachrichtigungen** und schalte unter **Warnungen zu
   Regeln** **Warnungen an ntfy senden** ein.
3. **Server**: Lass das Feld leer für `https://ntfy.sh` oder gib deinen eigenen Server ein, zum
   Beispiel `https://ntfy.example.com`.
4. **Topic**: das Topic aus Schritt 1. Bis zu 64 Buchstaben, Ziffern, `-` und `_`.
5. **Zugriffstoken (optional)**: nur, wenn dein Server eins verlangt (ein ntfy-Zugriffstoken,
   `tk_...`).
6. Wähle **Speichern** und dann **Test senden**.

> **Prüfen:** Die ntfy-App zeigt „Postern-Test“ mit „Dieser Kanal funktioniert. Warnungen zu deinen
> Regeln kommen hier an.“ Postern sagt „Test an ntfy gesendet. Prüfe, ob er angekommen ist.“

> **Wenn es nicht geklappt hat:** Die Meldung „Der Test ist nicht angekommen.“ nennt den Grund.
> „Verwende bis zu 64 Buchstaben, Ziffern, - und _“ heißt, dass das Topic andere Zeichen enthält.
> Ein HTTP 401 oder 403 heißt, dass der Server ein Token verlangt oder das Token keinen
> Schreibzugriff auf das Topic hat. Bei einem Server in deinem eigenen Netzwerk siehst du
> [Server in deinem eigenen Netzwerk](#server-in-deinem-eigenen-netzwerk).

Warnungen kommen mit hoher Priorität und einem Warn-Tag an; Benachrichtigungen aus Schritten
**Benachrichtigung senden** mit Standardpriorität.

### Discord

1. Öffne in Discord die Einstellungen des Kanals → **Integrationen** → **Webhooks** → **Neuer
   Webhook** und wähle dann **Webhook-URL kopieren**.
2. Schalte in Postern unter **Warnungen zu Regeln** **Warnungen an Discord senden** ein.
3. Füge die Adresse in **Webhook-Adresse** ein. Sie sieht so aus:
   `https://discord.com/api/webhooks/123456789012345678/abc...`.
4. Wähle **Speichern** und dann **Test senden**.

> **Prüfen:** Im Kanal erscheint eine Nachricht von „Postern“ mit dem Titel „Postern-Test“.

> **Wenn es nicht geklappt hat:** „Füge die Webhook-Adresse von Discord ein“ heißt, dass die
> Adresse keine Discord-Webhook-Adresse ist (sie muss mit `https://discord.com/api/webhooks/`
> beginnen; die Varianten `discordapp.com`, `ptb.` und `canary.` funktionieren auch). „Gib zuerst
> die Webhook-Adresse ein.“ heißt, dass das Feld leer ist. Ein HTTP 404 heißt, dass der Webhook in
> Discord gelöscht wurde: Erstelle einen neuen.

Warnungen erscheinen als orange Einbettung, Benachrichtigungen als blaue.

### Gotify

[Gotify](https://gotify.net) ist ein Push-Server, den du selbst betreibst.

1. Gehe in Gotify zu **Apps** → **Anwendung erstellen**, nenne sie `Postern` und kopiere ihr
   Token.
2. Schalte in Postern unter **Warnungen zu Regeln** **Warnungen an Gotify senden** ein.
3. **Server**: deine Gotify-Adresse, zum Beispiel `https://gotify.example.com`.
4. **App-Token**: das Token aus Schritt 1.
5. Wähle **Speichern** und dann **Test senden**.

> **Prüfen:** Die Gotify-App zeigt „Postern-Test“.

> **Wenn es nicht geklappt hat:** „Gib zuerst den Server und ein App-Token ein.“ heißt, dass ein
> Feld leer ist. Ein HTTP 401 heißt, dass das Token falsch ist. „Dieser Hub sendet nicht an
> Adressen in einem lokalen Netzwerk (der Admin kann das erlauben)“ heißt, dass dein
> Gotify-Server eine private Adresse hat: Siehe den nächsten Abschnitt.

Warnungen werden mit Priorität 7 gesendet, Benachrichtigungen mit Priorität 4.

### Was ein Kanal erhält

| | ntfy | Discord | Gotify |
|---|---|---|---|
| Anfrage | `POST <server>/<topic>`, die Nachricht als reiner Text | `POST` an den Webhook, JSON | `POST <server>/message`, JSON |
| Titel | Header `Title` | Titel der Einbettung | `title` |
| Nachricht | Body | Beschreibung der Einbettung (bis zu 4.000 Zeichen) | `message` |
| Anmeldung | `Authorization: Bearer <token>`, wenn gesetzt | Teil der Webhook-Adresse | Header `X-Gotify-Key` |

Der Titel ist der Titel der Warnung („Regel-Mail ist pausiert“); bei Schritten **Benachrichtigung
senden** ist es „Postern“. Eine Zustellung, die fehlschlägt, wird nach 1 Minute, 5 Minuten, 30
Minuten, 2 Stunden und 6 Stunden erneut versucht, dann verworfen und ins Protokoll des Hubs
geschrieben. **Test senden** funktioniert auch, wenn der Kanal ausgeschaltet ist, du kannst ihn
also prüfen, bevor du ihn einschaltest.

## Server in deinem eigenen Netzwerk

Standardmäßig sendet der Hub Warnungen (und [Webhooks](webhooks.md)) nur an öffentliche
Internetadressen. Ein Server mit einer privaten Adresse, etwa `http://192.168.1.20:8080` für
Gotify in deinem LAN, wird mit „Dieser Hub sendet nicht an Adressen in einem lokalen Netzwerk (der
Admin kann das erlauben)“ abgelehnt. Das schützt dein Netzwerk vor einer Regel oder einem Nutzer,
der den Hub auf interne Dienste richtet.

Um private Netzwerke zu erlauben (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`,
`100.64.0.0/10` für Tailscale und `fc00::/7`), setze für den Hub `POSTERN_RULES_ALLOW_LAN=1`.
Loopback (`127.0.0.1`, `localhost`) und Link-Local-Adressen bleiben in jedem Fall gesperrt. Die
Einstellung gilt für alle Nutzer des Hubs.

::: os docker
`compose.yaml` reicht diese Variable nicht durch. Trage sie deshalb in
`~/postern/compose.override.yaml` ein (lege die Datei an, falls sie nicht existiert):

```yaml
services:
  hub:
    environment:
      POSTERN_RULES_ALLOW_LAN: "1"
```

Wende sie dann an:

```sh
cd ~/postern && docker compose up -d
```

> **Prüfen:** `docker compose exec hub env` listet `POSTERN_RULES_ALLOW_LAN=1` auf, und **Test
> senden** beim Kanal erreicht deinen Server.

> **Wenn es nicht geklappt hat:** Führe `docker compose config` aus und suche die Variable unter
> `hub`. Fehlt sie, liegt die Override-Datei nicht neben `compose.yaml` oder ihre Einrückung ist
> falsch.
:::
::: os debian fedora raspi
Füge die Zeile zu `/etc/postern/hub.env` hinzu:

```sh
echo 'POSTERN_RULES_ALLOW_LAN=1' | sudo tee -a /etc/postern/hub.env
```

Starte dann den Hub neu:

```sh
sudo systemctl restart postern-hub
```

> **Prüfen:** **Test senden** beim Kanal erreicht deinen Server.

> **Wenn es nicht geklappt hat:** Prüfe die Datei mit `sudo cat /etc/postern/hub.env` (eine
> Variable pro Zeile, keine Leerzeichen um `=`) und das Protokoll mit
> `sudo journalctl -u postern-hub -n 50`.
:::
::: os windows
Füge die Zeile `POSTERN_RULES_ALLOW_LAN=1` zu `C:\ProgramData\Postern\Hub\hub.env` hinzu. In
PowerShell als Administrator:

```powershell
notepad C:\ProgramData\Postern\Hub\hub.env
```

Starte dann den Hub neu:

```powershell
Restart-Service PosternHub
```

> **Prüfen:** **Test senden** beim Kanal erreicht deinen Server.

> **Wenn es nicht geklappt hat:** Prüfe die Datei mit `Get-Content C:\ProgramData\Postern\Hub\hub.env`
> (eine Variable pro Zeile, keine Leerzeichen um `=`) und das Protokoll mit
> `Get-Content C:\ProgramData\Postern\Hub\logs\hub.log -Tail 50`.
:::
::: os desktop
Der eingebaute Hub erbt die Umgebung der Desktop-App. Um private Netzwerke zu erlauben, beende die
App und starte sie von einem Terminal aus mit gesetzter Variable. Unter macOS:

```sh
POSTERN_RULES_ALLOW_LAN=1 /Applications/Postern.app/Contents/MacOS/Postern
```

Unter Linux und Windows setzt du die Variable auf dieselbe Weise, bevor du die App startest. Die
Einstellung gilt, bis die App beendet wird.

> **Prüfen:** **Test senden** beim Kanal erreicht deinen Server.

> **Wenn es nicht geklappt hat:** Beende die App vollständig (unter macOS mit **Postern →
> Beenden**, nicht nur durch Schließen des Fensters) und starte sie erneut vom Terminal.
:::

> [!NOTE]
> Ohne die Einstellung lehnt der Hub auch Hostnamen ab, die auf `.local`, `.internal`, `.lan` und
> `.home.arpa` enden, sowie Namen ohne Punkt. Mit der Einstellung sind solche Namen erlaubt, und
> die Adresse, in die sie aufgelöst werden, wird wie jede andere geprüft. `localhost` und Namen,
> die auf `.localhost` enden, werden immer abgelehnt.
