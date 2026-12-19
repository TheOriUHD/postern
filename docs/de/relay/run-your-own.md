---
description: Baue, konfiguriere und betreibe dein eigenes Postern-Push-Relay mit eigenen Apple- und Google-Zugangsdaten und verbinde deinen Hub damit.
sidebar: Eigenes Relay betreiben
---

# Eigenes Relay betreiben

Diese Seite richtet `postern-relay` ein, das Programm, das die Benachrichtigungen deines Hubs
an Apple und Google weitergibt. Lies zuerst [So funktioniert Push](../relay.md), falls du das
noch nicht getan hast. Mit der Postern-App aus dem App Store oder von TestFlight brauchst du
keins: Nutze das offizielle Relay, `https://relay.posternmail.app`. Betreibe dein eigenes für
eine App, die du selbst baust, oder für Android.

Das brauchst du:

- Einen Rechner, der ausgehende HTTPS-Verbindungen zu `api.push.apple.com` (oder
  `api.sandbox.push.apple.com`) und `fcm.googleapis.com` aufbauen kann und den dein Hub
  erreicht. Es kann der Rechner des Hubs selbst sein.
- Go 1.27 oder neuer oder Docker, um das Relay aus dem Quellcode zu bauen.
- Eine HTTPS-Adresse dafür, zum Beispiel `https://relay.example.com`, über einen
  Reverse-Proxy.
- Apple- und/oder Google-Zugangsdaten, die zu **dem App-Build auf deinen Handys** passen. Das
  entscheidet, ob überhaupt etwas ankommt. Lies deshalb den nächsten Abschnitt, bevor du
  anfängst.

## Zugangsdaten von Apple und Google

Ein Geräte-Token gehört zu genau einer App. Apple und Google stellen einen Push dafür nur zu,
wenn er mit Zugangsdaten des Besitzers dieser App signiert ist:

- **iOS:** Der Push muss mit einem APNs-Schlüssel des Apple-Entwicklerteams signiert sein, dem
  die **Bundle-ID** der App gehört, und diese Bundle-ID als Topic nennen (`APNS_TOPIC`). Der
  Schlüssel eines anderen Teams wird abgelehnt.
- **Android:** Der Push muss mit einem Dienstkonto des **Firebase-Projekts** gesendet werden,
  mit dem die App gebaut wurde (ihre `google-services.json`).

Dein Relay erreicht also nur Apps, die du selbst baust, mit einer Bundle-ID in deinem eigenen
Apple-Entwicklerteam und einem eigenen Firebase-Projekt. Eine App, die jemand anderes gebaut
und signiert hat, erreicht es nicht: Die Builds von Postern aus dem App Store und von
TestFlight sind nur über das offizielle Relay erreichbar, das den APNs-Schlüssel des Projekts
selbst hält.

Die Kennungen der Postern-App stehen in `apps/mobile/app.json`: `ios.bundleIdentifier` und
`android.package` sind beide `app.postern`. Diese Bundle-ID gehört zum Apple-Team des
Projekts. Für eine selbst gebaute iOS-App änderst du deshalb `ios.bundleIdentifier` in eine
Kennung aus deinem Team (zum Beispiel `com.example.postern`) und nutzt genau diesen Wert als
`APNS_TOPIC`. Wie du die Apps baust, steht unter [iOS-App](../apps/ios.md) und
[Android-App](../apps/android.md).

Du kannst auch nur eine Plattform einrichten. Pushes für die andere schlagen dann mit
`platform_not_configured` fehl.

### APNs-Schlüssel (iOS)

1. Öffne im Apple-Developer-Portal **Certificates, Identifiers & Profiles → Keys** und erstelle
   einen Schlüssel mit aktiviertem **Apple Push Notifications service (APNs)**.
2. Lade die `.p8`-Datei herunter. Apple lässt dich sie nur einmal herunterladen: Bewahre eine
   Kopie an einem sicheren Ort auf.
3. Notiere die **Key ID** (10 Zeichen, wird beim Schlüssel angezeigt) und deine **Team ID**
   (10 Zeichen, steht in den Details deiner Mitgliedschaft).
4. Lege die APNs-Umgebung fest. Builds, die du mit einem Entwicklungsprofil aus Xcode
   installierst, bekommen Tokens für die **Sandbox**-Server (`APNS_SANDBOX=true`). TestFlight-
   und App-Store-Builds nutzen **Produktion** (Standard). Ein Relay spricht mit einer
   Umgebung.

Der Schlüssel muss ein P-256-Schlüssel im PEM-Format sein, so wie Apples `.p8`-Dateien. Das
Relay signiert damit ein Provider-Token (ES256) und erneuert es alle 40 Minuten.

### Firebase-Dienstkonto (Android)

1. Nutze in der [Firebase-Konsole](https://console.firebase.google.com/) das Projekt, aus dem
   die `google-services.json` deines Android-Builds stammt. App und Relay müssen dasselbe
   Projekt verwenden.
2. Öffne **Project settings → Service accounts** und wähle **Generate new private key**. Das
   lädt eine JSON-Datei herunter.
3. Stelle sicher, dass die **Firebase Cloud Messaging API (V1)** für das Projekt aktiviert ist.

Das Relay liest `client_email`, `private_key`, `private_key_id`, `project_id` und `token_uri`
aus dieser Datei. Der `type` der Datei muss `service_account` sein.

> [!WARNING]
> Mit dem `.p8`-Schlüssel und der JSON-Datei des Dienstkontos kann jeder Benachrichtigungen an
> die Nutzer deiner App senden. Lass sie nur für das Relay lesbar sein, committe sie nie und
> sichere sie getrennt von den Daten des Relays.

## Relay bauen

Jedes Release hat ein fertiges Relay: die Archive `postern-relay_<version>_linux_amd64.tar.gz`
und `_linux_arm64.tar.gz` auf der [Release-Seite](https://github.com/TheOriUHD/postern/releases)
(prüfe sie anhand der `checksums.txt` des Releases) und das Image
`ghcr.io/theoriuhd/postern-relay` (Tags `latest`, die Version, `0.9` und `0`). Das Image läuft
wie das unten gebaute. Wenn du es selbst baust, gehen beide Wege vom Ordner `relay/` des
Repositorys aus, der ein eigenes Go-Modul ist.

Hole dir den Quellcode, falls du ihn noch nicht hast:

```sh
git clone https://github.com/TheOriUHD/postern.git ~/postern
```

### Mit Go

```sh
cd ~/postern/relay
GOWORK=off CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(git describe --tags --always)" -o postern-relay ./cmd/relay
sudo install -m 0755 postern-relay /usr/local/bin/postern-relay
```

Das Ergebnis ist eine einzelne statische Binärdatei. `postern-relay version` gibt die Version
aus, die du mit `-X main.version` gesetzt hast (ohne sie `dev`).

### Mit Docker

Führe das im Wurzelordner des Repositorys aus, nicht in `relay/`:

```sh
cd ~/postern
docker build -f relay/Dockerfile -t postern-relay:local --build-arg VERSION=$(git describe --tags --always) .
```

Das Image läuft als Nutzer 10001, legt seine Daten in `/data` ab (ein Volume), lauscht auf
Port 8090 und hat einen Health-Check, der `/healthz` aufruft. Sein Standardbefehl ist `serve`.

## Konfiguration

Das Relay liest nur Umgebungsvariablen. Werte werden von Leerzeichen befreit; ein leerer Wert
gilt als nicht gesetzt. Ungültige Werte stoppen es beim Start mit einem Fehler, der die
Variable nennt.

| Variable | Standard | Bedeutung |
|---|---|---|
| `RELAY_LISTEN` | `:8090` | Adresse und Port, auf denen es lauscht. Nimm `127.0.0.1:8090`, wenn ein Reverse-Proxy auf demselben Rechner läuft. |
| `RELAY_DATA_DIR` | `./relay-data` (Image: `/data`) | Ordner für `relay.db`, die SQLite-Datei mit den Hub-Registrierungen. Wird mit Modus 0700 angelegt, die Datenbankdatei bekommt 0600. |
| `RELAY_REGISTRATION` | `open` | `open`: Jeder Hub, der das Relay erreicht, darf sich registrieren. `closed`: keine neuen Registrierungen (HTTP 403 „Registration is closed on this relay"). |
| `RELAY_MAX_PUSH_PER_MINUTE` | `120` | Push-Nachrichten pro Hub und Minute. Jede Nachricht eines Stapels zählt. Muss eine positive ganze Zahl sein. |
| `RELAY_MAX_REGISTER_PER_HOUR` | `10` | Registrierungen pro Client-IP und Stunde. Muss eine positive ganze Zahl sein. |
| `RELAY_TRUST_PROXY` | `false` | `true`: Nimm die Client-IP für das Registrierungslimit aus dem rechtesten Eintrag von `X-Forwarded-For`. Nur hinter deinem eigenen Reverse-Proxy. Akzeptiert `1/true/yes/on` und `0/false/no/off`. |
| `RELAY_CLIENT_IP_HEADER` | leer | Mit `RELAY_TRUST_PROXY=true`: ein Header, den dein Proxy auf die Client-IP setzt und der dann `X-Forwarded-For` vorgeht. Hinter Cloudflare (ein DNS-Eintrag mit Proxy oder `cloudflared`): `CF-Connecting-IP`. |
| `RELAY_LOG_LEVEL` | `info` | `debug`, `info`, `warn` (oder `warning`), `error`. |
| `RELAY_LOG_FORMAT` | `json` | `json` oder `text`. Logs gehen auf die Standardfehlerausgabe. |
| `APNS_KEY_FILE` | | Pfad zum APNs-`.p8`-Schlüssel. Wenn du ihn setzt, wird iOS eingeschaltet. |
| `APNS_KEY_ID` | | Key ID dieses Schlüssels. Mit `APNS_KEY_FILE` erforderlich. |
| `APNS_TEAM_ID` | | Die Team ID deines Apple-Entwicklerteams. Mit `APNS_KEY_FILE` erforderlich. |
| `APNS_TOPIC` | | Die Bundle-ID der iOS-App. Mit `APNS_KEY_FILE` erforderlich. |
| `APNS_SANDBOX` | `false` | `true` sendet an `api.sandbox.push.apple.com` statt an `api.push.apple.com`. |
| `FCM_CREDENTIALS_FILE` | | Pfad zur JSON-Datei des Firebase-Dienstkontos. Wenn du ihn setzt, wird Android eingeschaltet. |
| `FCM_PROJECT_ID` | `project_id` aus der Zugangsdatendatei | Firebase-Projekt-ID, falls du sie überschreiben musst. |

Fehler beim Start, die auftreten können:

| Meldung | Lösung |
|---|---|
| `APNS_KEY_FILE is set but APNS_KEY_ID, APNS_TEAM_ID missing` (oder ähnlich) | Setze alle vier APNs-Variablen gemeinsam. |
| `APNS_KEY_ID/APNS_TEAM_ID/APNS_TOPIC are set but APNS_KEY_FILE is not` | Setze die Schlüsseldatei oder entferne die anderen APNs-Variablen. |
| `FCM_PROJECT_ID is set but FCM_CREDENTIALS_FILE is not` | Setze die Zugangsdatendatei oder entferne `FCM_PROJECT_ID`. |
| `apns: read key file: ...`, `apns: key file is not PEM`, `apns: key must be P-256` | Der Pfad ist falsch, die Datei ist für den Nutzer des Relays nicht lesbar oder es ist kein APNs-`.p8`-Schlüssel. |
| `fcm: credentials type is "...", want service_account`, `fcm: credentials need client_email and private_key` | Nimm einen Dienstkonto-Schlüssel aus **Project settings → Service accounts**, nicht die `google-services.json`. |
| `fcm: project id missing (set FCM_PROJECT_ID)` | In der JSON-Datei fehlt `project_id`: Setze `FCM_PROJECT_ID`. |
| `RELAY_REGISTRATION must be open or closed, got "..."` | Nimm `open` oder `closed`. |

Ist weder APNs noch FCM konfiguriert, startet das Relay trotzdem, loggt aber die Warnung
„neither APNs nor FCM is configured: every push will fail with platform_not_configured".

## Starten

Wähle eines der beiden Beispiele unten. Beide sind Beispiele und keine Dateien, die im
Repository mitgeliefert werden: Passe Pfade, Namen und die Bundle-ID an deine Umgebung an.

### Mit systemd (Beispiel)

Lege einen Nutzer, einen Konfigurationsordner und die Umgebungsdatei an:

```sh
sudo useradd --system --home-dir /var/lib/postern-relay --shell /usr/sbin/nologin postern-relay
sudo install -d -m 0750 -o root -g postern-relay /etc/postern-relay
```

Kopiere deinen `.p8`-Schlüssel und die JSON-Datei des Dienstkontos nach `/etc/postern-relay/`
und mache sie nur für das Relay lesbar:

```sh
sudo chown root:postern-relay /etc/postern-relay/AuthKey_ABC123DEFG.p8 /etc/postern-relay/firebase-service-account.json
sudo chmod 0640 /etc/postern-relay/AuthKey_ABC123DEFG.p8 /etc/postern-relay/firebase-service-account.json
```

Schreibe `/etc/postern-relay/relay.env` (Modus 0640, Besitzer `root:postern-relay`):

```ini
RELAY_LISTEN=127.0.0.1:8090
RELAY_DATA_DIR=/var/lib/postern-relay
RELAY_REGISTRATION=open
RELAY_TRUST_PROXY=true
APNS_KEY_FILE=/etc/postern-relay/AuthKey_ABC123DEFG.p8
APNS_KEY_ID=ABC123DEFG
APNS_TEAM_ID=TEAM123456
APNS_TOPIC=com.example.postern
FCM_CREDENTIALS_FILE=/etc/postern-relay/firebase-service-account.json
```

Schreibe `/etc/systemd/system/postern-relay.service`:

```ini
[Unit]
Description=Postern push relay
Wants=network-online.target
After=network-online.target

[Service]
Type=simple
User=postern-relay
Group=postern-relay
EnvironmentFile=/etc/postern-relay/relay.env
ExecStart=/usr/local/bin/postern-relay serve
Restart=on-failure
RestartSec=5s
StateDirectory=postern-relay
StateDirectoryMode=0700
UMask=0077
NoNewPrivileges=yes
CapabilityBoundingSet=
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6
RestrictNamespaces=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
SystemCallArchitectures=native
SystemCallFilter=@system-service

[Install]
WantedBy=multi-user.target
```

Prüfe die Zugangsdaten und starte es dann:

```sh
sudo -u postern-relay sh -c 'set -a; . /etc/postern-relay/relay.env; exec postern-relay check'
sudo systemctl daemon-reload
sudo systemctl enable --now postern-relay
```

> **Kontrolle:** `postern-relay check` gibt `configuration: ok` aus, dann eine Zeile für APNs
> (`apns: key loaded, host https://api.push.apple.com, topic com.example.postern`) und FCM
> (`fcm: access token obtained for project ...`) und zuletzt
> `store: /var/lib/postern-relay/relay.db, 0 hubs registered`.
> `sudo systemctl status postern-relay` zeigt `active (running)`.

> **Wenn es nicht geklappt hat:** `postern-relay check` hält beim ersten Problem an und gibt es
> nach `error:` aus. Für FCM fragt es wirklich bei Google ein Zugriffstoken an, daher fällt ein
> falscher Schlüssel oder eine blockierte ausgehende Verbindung hier auf. Siehe die Fehler beim
> Start unter [Konfiguration](#konfiguration) und `sudo journalctl -u postern-relay -e` für den
> Dienst.

### Mit Docker Compose (Beispiel)

Lege einen Ordner mit den Zugangsdaten und eine `compose.yaml` an:

```sh
mkdir -p ~/postern-relay/secrets
```

Kopiere den `.p8`-Schlüssel und die JSON-Datei des Dienstkontos nach
`~/postern-relay/secrets/`. Der Container läuft als Nutzer 10001, gib diesem Nutzer deshalb
Lesezugriff:

```sh
sudo chown 10001:10001 ~/postern-relay/secrets/*
sudo chmod 0400 ~/postern-relay/secrets/*
```

`~/postern-relay/compose.yaml`:

```yaml
services:
  relay:
    image: ghcr.io/theoriuhd/postern-relay:latest   # oder postern-relay:local, oben gebaut
    restart: unless-stopped
    ports:
      - "127.0.0.1:8090:8090"
    environment:
      RELAY_REGISTRATION: open
      RELAY_TRUST_PROXY: "true"
      APNS_KEY_FILE: /secrets/AuthKey_ABC123DEFG.p8
      APNS_KEY_ID: ABC123DEFG
      APNS_TEAM_ID: TEAM123456
      APNS_TOPIC: com.example.postern
      FCM_CREDENTIALS_FILE: /secrets/firebase-service-account.json
    volumes:
      - relay-data:/data
      - ./secrets:/secrets:ro
    read_only: true
    tmpfs:
      - /tmp
    security_opt:
      - no-new-privileges:true
    cap_drop:
      - ALL

volumes:
  relay-data:
```

Prüfe die Zugangsdaten und starte es dann:

```sh
cd ~/postern-relay
docker compose run --rm relay check
docker compose up -d
```

> **Kontrolle:** `docker compose run --rm relay check` gibt `configuration: ok` und je eine
> Zeile für APNs und FCM aus. `docker compose ps` zeigt das Relay nach etwa einer halben Minute
> als `healthy`.

> **Wenn es nicht geklappt hat:** Ein `permission denied` bei einer Datei in `/secrets` heißt,
> dass Nutzer 10001 sie nicht lesen kann: Wiederhole das `chown`/`chmod` von oben. Andere
> Fehler stehen unter [Konfiguration](#konfiguration). Logs: `docker compose logs -f relay`.

## Hinter HTTPS stellen

Das Relay spricht einfaches HTTP. Der Hub sendet sein Secret in jeder Push-Anfrage. Stelle das
Relay deshalb hinter einen Reverse-Proxy mit TLS und lass `RELAY_LISTEN` (oder den
veröffentlichten Port) auf `127.0.0.1`.

Caddy (holt sich automatisch ein Zertifikat; die Ports 80 und 443 müssen den Rechner
erreichen):

```text
relay.example.com {
	reverse_proxy 127.0.0.1:8090
}
```

nginx (mit einem Zertifikat, das du schon hast):

```nginx
server {
    listen 443 ssl;
    server_name relay.example.com;
    ssl_certificate     /etc/ssl/relay.example.com/fullchain.pem;
    ssl_certificate_key /etc/ssl/relay.example.com/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:8090;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header Host $host;
    }
}
```

Hinter einem Proxy setzt du `RELAY_TRUST_PROXY=true`, damit das Registrierungslimit die echten
Client-Adressen zählt statt die des Proxys. Das Relay nutzt dann den rechtesten Eintrag von
`X-Forwarded-For`, den dein Proxy hinzufügt. Hinter Cloudflare setzt du außerdem
`RELAY_CLIENT_IP_HEADER=CF-Connecting-IP`: Ein Cloudflare Tunnel trägt den Aufrufer nicht in
`X-Forwarded-For` ein, wie es ein Reverse-Proxy tut. Lass beides aus, wenn nichts vor dem
Relay sitzt, sonst könnte sich jeder seine Adresse aussuchen.

Laufen Hub und Relay auf demselben Rechner oder im selben privaten Netz, kann der Hub auch
eine einfache `http://`-Adresse wie `http://127.0.0.1:8090` nutzen. Nimm HTTPS für jede
Verbindung, die den Rechner oder das Netz verlässt.

## Hub verbinden

Setze `POSTERN_RELAY_URL` auf dem Hub auf die Adresse des Relays, wie unter
[Relay-URL auf deinem Hub setzen](../relay.md#relay-url-auf-deinem-hub-setzen) beschrieben.

So beglaubigt sich der Hub:

1. Beim ersten Push ruft der Hub `POST /v1/register` mit seinem Namen (aus **Einstellungen →
   Admin → Dein Hub**) und seiner Version auf. Das Relay antwortet mit einer zufälligen
   Hub-ID (`hub_...`) und einem zufälligen 32-Byte-Secret.
2. Das Relay speichert nur einen SHA-256-Hash des Secrets. Der Hub speichert das Secret mit
   seinem Hauptschlüssel verschlüsselt, zusammen mit der Hub-ID und der Relay-URL.
3. Jede Push-Anfrage trägt `Authorization: Bearer <secret>` und die Hub-ID. Ein falsches oder
   unbekanntes Secret bekommt HTTP 401.
4. Lehnt das Relay das Secret ab (zum Beispiel weil du den Hub am Relay gelöscht oder
   `relay.db` verloren hast), registriert sich der Hub einmal von selbst neu. Das klappt nur,
   solange die Registrierung offen ist.

Sobald sich alle deine Hubs registriert haben, schließe die Registrierung, damit niemand
sonst dein Relay nutzen kann:

```ini
RELAY_REGISTRATION=closed
```

Starte das Relay nach der Änderung neu. Registrierte Hubs funktionieren weiter.

> [!NOTE]
> Bei geschlossener Registrierung kann sich ein Hub, der sich neu registrieren muss (neue
> Relay-URL, gelöschte Registrierung, verlorene `relay.db`), nicht registrieren. Öffne die
> Registrierung kurz, sende dir eine Test-E-Mail, damit sich der Hub registriert, und schließe
> sie wieder.

## Prüfen, ob es funktioniert

Der Health-Endpunkt braucht keine Authentifizierung:

```sh
curl -s https://relay.example.com/healthz
```

```text
{"apns":true,"fcm":true,"ok":true,"version":"dev"}
```

`apns` und `fcm` zeigen, welche Plattformen konfiguriert sind. Ist die Datenbank nicht
erreichbar, antwortet der Endpunkt mit HTTP 503 und `{"ok":false}`.

Teste dann den ganzen Weg:

1. Auf dem Hub steht unter **Einstellungen → Admin → Status → Handy-Benachrichtigungen** der
   Wert **Funktioniert**.
2. Öffne auf dem Handy Postern, dann **Einstellungen → Benachrichtigungen**, und schalte
   **Benachrichtigungen** ein.
3. Schicke die App in den Hintergrund und sende dir von einem anderen Konto eine E-Mail.
4. Liste die registrierten Hubs am Relay auf: **PUSHES** steigt und **LAST PUSH** ist gesetzt
   (die Zähler werden einmal pro Minute in die Datenbank geschrieben).

Mit dem systemd-Beispiel:

```sh
sudo -u postern-relay sh -c 'set -a; . /etc/postern-relay/relay.env; exec postern-relay hubs list'
```

Mit dem Docker-Beispiel:

```sh
cd ~/postern-relay && docker compose exec relay postern-relay hubs list
```

```text
ID                              NAME     VERSION  CREATED               LAST PUSH             PUSHES  STATUS
hub_k3x7q2m4w5n6p7r8s9t2v3w4x5  Postern  0.1.0    2026-12-01T10:00:00Z  2026-12-05T08:12:44Z  37      active
```

## Das Relay betreiben

| Befehl | Was er tut |
|---|---|
| `postern-relay` oder `postern-relay serve` | Startet das Relay. |
| `postern-relay check` | Prüft die Konfiguration, lädt den APNs-Schlüssel, holt ein FCM-Zugriffstoken und öffnet die Datenbank, dann endet es. |
| `postern-relay hubs list` | Listet die registrierten Hubs: ID, Name, Version, erstellt, letzter Push, Zahl der Pushes, Status. |
| `postern-relay hubs disable ID` | Lehnt Pushes dieses Hubs ab (HTTP 403 „This hub is disabled on the relay"). |
| `postern-relay hubs enable ID` | Nimmt seine Pushes wieder an. |
| `postern-relay hubs delete ID` | Vergisst den Hub. Er registriert sich bei seinem nächsten Push neu, wenn die Registrierung offen ist. |
| `postern-relay version` | Gibt die Version aus. |
| `postern-relay help` | Gibt die Hilfe aus. |

Die Befehle `hubs` und `check` lesen dieselben Umgebungsvariablen wie der Server, insbesondere
`RELAY_DATA_DIR`. Sie können laufen, während das Relay läuft.

### Backups

Sichere `relay.db` in `RELAY_DATA_DIR` (mit Docker das Volume `relay-data`). Sie enthält nur
die Hub-Registrierungen. Verlierst du sie, muss sich jeder Hub neu registrieren, was von
selbst passiert, solange die Registrierung offen ist. Sichere den `.p8`-Schlüssel und die
JSON-Datei des Dienstkontos getrennt davon: Apple lässt dich den Schlüssel nicht noch einmal
herunterladen.

### Logs

Logs gehen auf die Standardfehlerausgabe: `sudo journalctl -u postern-relay -f` mit systemd,
`docker compose logs -f relay` mit Docker. Auf der Standardstufe `info` siehst du eine Zeile
beim Start des Relays, eine pro Registrierung (`hub registered`, mit Hub-ID und Version) und
eine pro Push-Anfrage (`push`, mit Hub-ID, Zahl der Nachrichten, wie viele zugestellt,
abgemeldet oder fehlgeschlagen sind, und der benötigten Zeit). Zeilen für Anfragen (Methode,
Pfad, Status) werden auf `debug` geloggt, bei Serverfehlern auf `warn`. Das Relay loggt nie
Nutzdaten, Secrets, vollständige Geräte-Tokens oder Client-IP-Adressen. Siehe
[Was das Relay sieht](what-it-sees.md#logs).

### Limits

| Limit | Wert |
|---|---|
| Nachrichten pro Push-Anfrage | 100 |
| Größe der Nutzdaten pro Nachricht | 4 KB (nach dem Kürzen von Titel und Text) |
| Titel | 256 Zeichen, längere werden gekürzt |
| Text | 1024 Zeichen, längere werden gekürzt |
| Collapse-Key | 64 Bytes |
| Thread-ID | 128 Bytes |
| Push-Rate pro Hub | `RELAY_MAX_PUSH_PER_MINUTE` (Standard 120), laufend aufgefüllt |
| Registrierungen pro IP | `RELAY_MAX_REGISTER_PER_HOUR` (Standard 10) |

Liegt ein Hub über seiner Push-Rate, bekommen die überzähligen Nachrichten den Fehler
`rate_limited`. Hat er gar nichts mehr übrig, bekommt die ganze Anfrage HTTP 429 mit einem
`Retry-After`-Header.

## Fehlersuche

Das Relay beantwortet jede Nachricht mit `ok` oder einem `error` und der Angabe, ob das Token
ungültig ist (`unregistered`). Der Hub löscht Registrierungen, die als ungültig gemeldet
werden, und loggt andere Fehler auf Debug-Stufe (`relay push rejected`). Setze am Relay
`RELAY_LOG_LEVEL=debug`, um jeden Fehler mit einem 8-stelligen Fingerabdruck des Tokens,
HTTP-Status und Grund des Anbieters zu sehen.

| Fehler | Bedeutung | Was du tun kannst |
|---|---|---|
| `platform_not_configured` | Dieses Relay hat keine APNs- (iOS) oder FCM-Zugangsdaten (Android). | Ergänze die fehlenden Zugangsdaten. |
| `BadDeviceToken` (iOS) | Das Token ist fehlerhaft oder gehört zur anderen APNs-Umgebung. Der Hub löscht es. | Passiert es bei jedem Gerät, passt `APNS_SANDBOX` nicht zu deinem Build: Entwicklungs-Builds brauchen `true`, TestFlight- und App-Store-Builds `false`. |
| `DeviceTokenNotForTopic` (iOS) | `APNS_TOPIC` ist nicht die Bundle-ID der App auf dem Handy. | Setze `APNS_TOPIC` auf das `ios.bundleIdentifier` deines Builds. |
| `InvalidProviderToken` (iOS) | Apple akzeptiert Schlüssel, Key ID oder Team ID nicht. | Prüfe alle drei; der Schlüssel muss zu dem Team gehören, dem die Bundle-ID gehört. |
| `Unregistered`, `ExpiredToken` (iOS), `UNREGISTERED` (Android) | Die App wurde entfernt oder das Token hat sich geändert. Der Hub löscht es. | Nichts; die App registriert beim nächsten Start ein neues Token. |
| `provider_auth_failed` | Google hat das Dienstkonto des Relays abgelehnt oder Apple die Anfrage verweigert. | Prüfe die JSON-Datei des Dienstkontos und ob die FCM-API (V1) aktiviert ist; führe `postern-relay check` aus. |
| `SENDER_ID_MISMATCH` (Android) | Die App wurde mit einem anderen Firebase-Projekt gebaut. | Nimm das Dienstkonto des Projekts aus der `google-services.json` der App. |
| `rate_limited` | Über dem Limit pro Hub, oder Apple/Google haben die Anfrage gedrosselt. | Erhöhe `RELAY_MAX_PUSH_PER_MINUTE`, wenn ein Hub viele Geräte hat. |
| `provider_unavailable` | Apple oder Google waren nicht erreichbar oder haben mit einem Serverfehler geantwortet (einmal wiederholt). | Prüfe das ausgehende Netzwerk des Relays. |
| `invalid_message`, `invalid_token`, `payload_too_large` | Der Hub hat etwas gesendet, das das Relay ablehnt. | Achte darauf, dass Hub und Relay aus derselben Version des Repositorys stammen. |

Antworten auf HTTP-Ebene an den Hub:

| Status | Bedeutung |
|---|---|
| 401 „Missing bearer secret", „Unknown hub or wrong secret" | Der Hub registriert sich von selbst neu, wenn die Registrierung offen ist. |
| 403 „This hub is disabled on the relay" | Jemand hat `postern-relay hubs disable` ausgeführt. |
| 403 „Registration is closed on this relay" | `RELAY_REGISTRATION=closed` und der Hub hat versucht, sich zu registrieren. |
| 429 „Too many registrations, try again later" | Mehr als `RELAY_MAX_REGISTER_PER_HOUR` Registrierungen von einer IP. Hinter einem Proxy ohne `RELAY_TRUST_PROXY=true` teilen sich alle Clients die Adresse des Proxys. |
| 429 „Push rate limit exceeded" | Siehe [Limits](#limits). |
