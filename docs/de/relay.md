---
description: Wie Benachrichtigungen über neue E-Mails auf dein Handy kommen, wozu Postern dafür ein Push-Relay braucht und wie du deinen Hub damit verbindest.
sidebar: So funktioniert Push
os: [docker, debian, fedora, raspi, windows, desktop]
---

# So funktioniert Push

Diese Seite erklärt, wie aus einer neuen Nachricht auf deinem Hub eine Benachrichtigung auf
deinem Handy wird, wofür das Push-Relay da ist und was du am Hub einstellst, um eines zu
nutzen. Wie du ein Relay selbst betreibst, steht unter
[Eigenes Relay betreiben](relay/run-your-own.md). Was genau hindurchläuft, findest du unter
[Was das Relay sieht](relay/what-it-sees.md).

> [!IMPORTANT]
> Das offizielle Relay ist **`https://relay.posternmail.app`**. Es erreicht die Postern-App
> aus dem App Store und von TestFlight auf iPhone, iPad, Apple Watch und dem Mac (ein Mac
> bekommt Pushes nur, solange Postern beendet ist; läuft die App, meldet sie neue E-Mails
> selbst): Setze auf deinem Hub `POSTERN_RELAY_URL=https://relay.posternmail.app`
> ([so geht's](#relay-url-auf-deinem-hub-setzen)). Eine selbst gebaute App erreicht es nicht,
> und Android erreicht es noch nicht (dafür gibt es kein Firebase-Projekt). In diesen Fällen
> betreibst du [dein eigenes Relay](relay/run-your-own.md) mit Zugangsdaten, die zu deinem
> Build passen.

## Wozu es ein Relay gibt

Handys zeigen Push-Benachrichtigungen nur an, wenn sie über den Push-Dienst ihrer Plattform
kommen:

- **iOS** nimmt Pushes nur vom Apple Push Notification service (APNs) an.
- **Android** nimmt Pushes nur von Firebase Cloud Messaging (FCM) an.

Apple und Google akzeptieren einen Push für eine App nur, wenn er mit den Zugangsdaten des
**App-Entwicklers** signiert ist: einem APNs-Schlüssel des Apple-Entwicklerteams, dem die
Bundle-ID der App gehört, und einem Firebase-Dienstkonto des Firebase-Projekts, mit dem die
App gebaut wurde. Diese Zugangsdaten kann man nicht an jeden Hub verteilen. Das Relay ist der
eine Ort, an dem sie liegen. Dein Hub schickt ihm eine kurze Nachricht („dieses Gerät hat neue
E-Mails"), und das Relay signiert sie und gibt sie an Apple oder Google weiter.

Das Relay ist ein eigenes kleines Programm (`postern-relay`, im Ordner `relay/` des
Repositorys; das offizielle läuft mit derselben API als Cloudflare Worker,
`deploy/cloudflare-relay/`). Es hat keinen Zugriff auf deine Postfächer, führt keine Liste von
Geräten und speichert keine Nachrichten.

Browser und die Desktop-App brauchen das Relay nicht (siehe
[Andere Wege für Benachrichtigungen](#andere-wege-für-benachrichtigungen)).

## Von der neuen E-Mail bis zum Handy

```text
Mail provider ──new mail──▶ Hub ──"device X: new mail"──▶ Push relay ──▶ APNs / FCM ──▶ phone
                             ▲                                                          │
                             └──────────────── the app opens and fetches mail ◀─────────┘
```

1. **Der Hub bemerkt neue E-Mails.** Er beobachtet deine Postfächer auch dann, wenn deine
   Apps direkt mit den Anbietern verbunden sind.
2. **Der Hub entscheidet, ob er benachrichtigt.** Zuerst gelten deine
   Benachrichtigungseinstellungen: **Benachrichtige mich über** (alle E-Mails, nur VIPs,
   nichts), Ruhezeiten und Einstellungen pro Postfach. Siehe
   [Benachrichtigungen](using/notifications.md).
3. **Der Hub wählt die Geräte aus.** Jedes angemeldete Gerät mit eingeschalteten
   Benachrichtigungen bekommt eine. Ein Handy, das sich für Push registriert hat, bekommt auch
   dann eine Push-Nachricht, wenn seine App verbunden ist, denn das System kann die App
   angehalten haben, ohne die Verbindung zu schließen. Ein offener Browser-Tab oder die
   Desktop-App bekommt die Benachrichtigung stattdessen über die bestehende Live-Verbindung.
4. **Der Hub baut die Nutzdaten.** Mit Vorschau enthalten sie Absender, Betreff und die ersten
   Wörter der Nachricht. Ohne Vorschau enthalten sie nur einen allgemeinen Titel wie „New
   mail". Für ein Gerät mit Schlüssel (die Apps für iPhone, iPad und Android) versiegelt der Hub
   die Vorschau vorher für dieses Gerät. Siehe [Vorschau an oder aus](#vorschau-an-oder-aus).
5. **Der Hub schickt sie an das Relay** (`POST /v1/push`), beglaubigt mit dem Secret, das er
   bei der Registrierung bekommen hat. Bis zu 100 Nachrichten gehen in einer Anfrage.
6. **Das Relay leitet jede Nachricht weiter** an APNs (iOS) oder FCM (Android) und meldet pro
   Gerät zurück, ob sie zugestellt wurde. Sagen Apple oder Google, dass ein Geräte-Token nicht
   mehr gültig ist, löscht der Hub die Push-Registrierung dieses Geräts.
7. **Das Handy zeigt die Benachrichtigung an.** Ein Tipp darauf öffnet die Unterhaltung; die
   App lädt die Nachricht selbst, von deinem Hub oder direkt von deinem Anbieter.

Ein Gerät registriert sich für Push, wenn du in der App die Benachrichtigungen einschaltest
(**Einstellungen → Benachrichtigungen**). Die App bittet das System um Erlaubnis, bekommt von
Apple oder Google ein Geräte-Token und schickt dieses Token an deinen Hub. Das Token liegt auf
dem Hub, nicht auf dem Relay.

## Relay-URL auf deinem Hub setzen

`POSTERN_RELAY_URL` ist die Basisadresse des Relays, zum Beispiel `https://relay.example.com`.
Sie bewirkt drei Dinge:

- Sie schaltet mobilen Push ein. Ohne sie lehnt der Hub Push-Registrierungen der Apps ab, und
  beim Einschalten der Benachrichtigungen in der App erscheint „Dein Hub ist noch nicht
  darauf eingerichtet, Benachrichtigungen zu senden. Wer ihn betreibt, kann das in den
  Einstellungen des Hubs einschalten."
- Sie sagt dem Hub, wo er sich registrieren soll. Beim ersten Push ruft der Hub
  `POST /v1/register` am Relay auf, bekommt eine Hub-ID und ein Secret und speichert das
  Secret mit dem Hauptschlüssel verschlüsselt. Er registriert sich von selbst neu, wenn du die
  URL änderst oder das Relay sein Secret nicht mehr akzeptiert.
- Sie wird auf Funktion geprüft. Der Hub ruft für die Statusseite und für
  `postern-hub doctor` `GET /healthz` am Relay auf.

Lässt du sie leer (Standard), ist mobiler Push ausgeschaltet.

::: os docker
Füge die Zeile in `~/postern/.env` ein (compose.yaml reicht sie durch) und übernimm die
Änderung dann:

```ini
POSTERN_RELAY_URL=https://relay.example.com
```

```sh
cd ~/postern && docker compose up -d
```
:::
::: os debian fedora raspi
Füge die Zeile in `/etc/postern/hub.env` ein und starte den Hub dann neu:

```ini
POSTERN_RELAY_URL=https://relay.example.com
```

```sh
sudo systemctl restart postern-hub
```
:::
::: os windows
Füge die Zeile in `C:\ProgramData\Postern\Hub\hub.env` ein und starte den Hub dann neu, in
PowerShell als Administrator:

```ini
POSTERN_RELAY_URL=https://relay.example.com
```

```powershell
notepad C:\ProgramData\Postern\Hub\hub.env
Restart-Service PosternHub
```
:::
::: os desktop
Nicht verfügbar. Der eingebaute Hub der Desktop-App ist nur von diesem Computer aus
erreichbar, deshalb können sich Handys nicht bei ihm anmelden und es gibt nichts, wohin man
pushen könnte. Betreibe den Hub mit Docker oder als systemd-Dienst, wenn du
Handy-Benachrichtigungen möchtest.
:::

Zum Prüfen führst du den Doctor aus:

::: os docker
```sh
cd ~/postern && docker compose exec hub postern-hub doctor
```
:::
::: os debian fedora raspi
```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub doctor'
```
:::
::: os windows
In PowerShell als Administrator:

```powershell
& "C:\Program Files\Postern Hub\postern-hub.exe" doctor
```
:::
::: os desktop
Für den eingebauten Hub nicht verfügbar.
:::

> **Prüfen:** Der Doctor gibt eine Zeile wie `push relay https://relay.example.com is
> healthy` aus. In der Web-App steht unter **Einstellungen → Admin → Status →
> Handy-Benachrichtigungen** der Wert **Funktioniert**.

> **Wenn es nicht geklappt hat:** **Status** zeigt **Nicht erreichbar** und der Doctor gibt
> `push relay ... is unreachable` aus, wenn `GET /healthz` am Relay nicht innerhalb von
> 5 Sekunden mit HTTP 200 antwortet. Öffne `https://relay.example.com/healthz` vom Rechner des
> Hubs aus (zum Beispiel mit `curl`) und prüfe DNS, den Reverse-Proxy vor dem Relay und sein
> Zertifikat. **Nicht eingerichtet** heißt, dass der Hub `POSTERN_RELAY_URL` nicht sieht: Prüfe
> die Schreibweise und ob du den Hub neu gestartet hast.

### Was die Statuswerte bedeuten

| Wo | Wert | Bedeutung |
|---|---|---|
| **Einstellungen → Admin → Status → Handy-Benachrichtigungen** | **Nicht eingerichtet** | `POSTERN_RELAY_URL` ist leer. |
| | **Funktioniert** | `/healthz` des Relays hat mit HTTP 200 geantwortet (höchstens alle 5 Minuten geprüft). |
| | **Nicht erreichbar** | Das Relay hat nicht geantwortet. Die Statusseite warnt außerdem: „Das Push-Relay ist nicht erreichbar: Mobile Benachrichtigungen kommen verzögert an." |
| `postern-hub doctor` | `Push relay disabled (POSTERN_RELAY_URL not set)` | Push ist aus. |
| | `push relay <url> is healthy` | `/healthz` hat mit HTTP 200 geantwortet. |
| | `push relay <url> is unreachable` | Alles andere. |

Ein gesundes Relay beweist nur, dass das Relay läuft. Ob ein Push wirklich auf einem Handy
ankommt, hängt auch davon ab, ob die Apple- oder Google-Zugangsdaten des Relays zu deinem
App-Build passen. Siehe
[Eigenes Relay betreiben](relay/run-your-own.md#zugangsdaten-von-apple-und-google).

## Vorschau an oder aus

Jeder Nutzer entscheidet selbst, wie viel eine Handy-Benachrichtigung zeigt. Die Einstellung
gilt für alle seine Handys:

- Web-App: **Einstellungen → Benachrichtigungen → Absender und Betreff auf dem Handy anzeigen**
- Mobile App: **Einstellungen → Benachrichtigungen → Vorschau auf dem Handy anzeigen**

Sie ist standardmäßig **an**.

| | Vorschau an (Standard) | Vorschau aus |
|---|---|---|
| Titel der Benachrichtigung | Name des Absenders (oder Adresse) | „New mail" |
| Zweite Zeile | Betreff oder „(no subject)" | keine |
| Text | Die ersten Wörter der Nachricht (bis zu 240 Zeichen) | keiner |
| Adresse des Absenders | Wird gesendet, damit iOS das Bild des Absenders zeigen kann | Wird nicht gesendet |

Ohne Vorschau bekommen auch andere Arten von Benachrichtigungen einen allgemeinen Titel:
„Follow-up reminder", „A snoozed conversation is back", „A message could not be sent" oder
„Your mail needs attention".

Mit Vorschau laufen Absender, Betreff und die ersten Wörter für den Schlüssel des Geräts
versiegelt durch das Relay und den Push-Dienst von Apple oder Google: Die können sie nicht
lesen. Nur ein Gerät ohne Schlüssel (ältere App oder Anmeldung) bekommt sie lesbar. Ohne
Vorschau verlässt nichts von diesem Text deinen Hub in einem Push.
[Was das Relay sieht](relay/what-it-sees.md) führt jedes Feld auf.

## Andere Wege für Benachrichtigungen

### Web Push (Browser)

Browser bekommen Benachrichtigungen per Web Push, ohne das Relay. Der Hub erzeugt beim ersten
Start sein eigenes Web-Push-Schlüsselpaar (VAPID) und hält den privaten Schlüssel mit dem
Hauptschlüssel verschlüsselt. In der Web-App schaltest du es unter **Einstellungen →
Benachrichtigungen** im Abschnitt **Dieses Gerät** ein. Web Push setzt voraus, dass der Hub
über HTTPS geöffnet wird.

Die Nachricht ist Ende-zu-Ende an deinen Browser verschlüsselt, der Push-Dienst des
Browser-Herstellers transportiert sie also, kann sie aber nicht lesen. Sie enthält Absender,
Betreff und die ersten Wörter der Nachricht; die Einstellung zur Vorschau auf dem Handy gilt
für sie nicht. Der Push-Dienst sieht als Absenderkontakt die öffentliche Adresse deines Hubs
(oder, wenn der Hub keine öffentliche HTTPS-URL hat, die E-Mail-Adresse des ersten Admins).

### Desktop-App

Die Desktop-App zeigt Benachrichtigungen selbst an, solange sie läuft, auch wenn ihr Fenster
in die Menüleiste oder den Infobereich geschlossen ist. Sie braucht weder Relay noch Web Push.

### UnifiedPush

Der Hub kann ohne das Relay an einen [UnifiedPush](https://unifiedpush.org/)-Endpunkt
zustellen (zum Beispiel einen selbst gehosteten ntfy-Server). Die Nutzdaten sind dieselben wie
beim Relay, und die Einstellung zur Vorschau gilt. Der Endpunkt muss eine `https://`-Adresse
sein; er darf in deinem LAN oder Tailnet liegen, aber nicht auf Loopback- oder
Link-Local-Adressen.

Die Postern-Android-App registriert noch keinen UnifiedPush-Endpunkt. Heute funktioniert das
deshalb nur mit eigenen Clients, die die API des Hubs aufrufen
(`POST /api/v1/devices/current/push` mit `"kind": "unifiedpush"`).

### Ganz ohne Push

Ohne Relay bekommen Handys keine Push-Benachrichtigungen. Die App zeigt neue E-Mails, wenn du
sie öffnest.

## Häufige Probleme

| Was du siehst | Ursache | Was du tun kannst |
|---|---|---|
| „Dein Hub ist noch nicht darauf eingerichtet, Benachrichtigungen zu senden. Wer ihn betreibt, kann das in den Einstellungen des Hubs einschalten." | `POSTERN_RELAY_URL` ist auf dem Hub nicht gesetzt. | [Relay-URL setzen](#relay-url-auf-deinem-hub-setzen). |
| „Benachrichtigungen sind für Postern in der Einstellungen-App ausgeschaltet." | Die Berechtigung des Systems wurde verweigert. | Erlaube Benachrichtigungen für Postern in der Einstellungen-App des Handys und schalte sie dann in Postern erneut ein. |
| „Benachrichtigungen brauchen die installierte Postern-App; in Expo Go auf Android funktionieren sie nicht." | Du nutzt einen Entwicklungs-Build in Expo Go. | Installiere einen echten Build der App. |
| **Handy-Benachrichtigungen: Funktioniert**, aber nichts kommt an | Die Zugangsdaten des Relays passen nicht zu deinem App-Build, oder Vorschau- und Modus-Einstellungen filtern die Benachrichtigung heraus. | Siehe [Eigenes Relay betreiben](relay/run-your-own.md#fehlersuche). |
