---
description: Alle Umgebungsvariablen, die der Postern Hub liest, mit Standardwert, Format, Validierungsfehlern und dem Ort, an dem du sie bei jeder Installationsmethode setzt.
sidebar: Konfiguration
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Konfigurationsreferenz

Diese Seite listet jede Einstellung auf, die der Hub liest, was sie bewirkt und wo du sie setzt.
Der Hub hat keine eigene Konfigurationsdatei: Er liest **Umgebungsvariablen** mit dem Namen
`POSTERN_*` und ein paar [Kommandozeilen-Flags](reference/cli.md#globale-flags). Ein Flag hat
Vorrang vor der passenden Variable.

Der Hub liest seine Konfiguration einmal beim Start. Starte ihn nach jeder Änderung neu. Einige
Einstellungen kannst du auch zur Laufzeit im [Admin-Bereich](admin/admin-panel.md) ändern
(Name des Hubs, Registrierung, Zugangsdaten der Google- und Microsoft-App). Bei den Anbieter-Apps
hat ein Wert aus einer Umgebungsvariable Vorrang und wird als „aus der Umgebung" angezeigt.

## Wo du Variablen setzt

::: os docker
Bei Docker Compose liegen die Einstellungen des Hubs neben der `compose.yaml`: in `/opt/postern/`,
wenn der Installer den Hub eingerichtet hat. Die Beispiele unten verwenden `~/postern/`, einen
selbst angelegten Ordner. Nimm den Ordner, in dem deine `compose.yaml` liegt.

**`.env`** enthält die Variablen, die `compose.yaml` an den Hub weitergibt oder selbst verwendet.
Nur diese funktionieren in `.env`:

| Variable | Verwendet von |
|---|---|
| `POSTERN_PUBLIC_URL`, `POSTERN_TRUST_PROXY`, `POSTERN_RELAY_URL`, `POSTERN_LOG_FORMAT`, `TZ` | Werden in den Hub-Container weitergegeben |
| `POSTERN_VERSION`, `POSTERN_BIND`, `POSTERN_DATA_VOLUME`, `POSTERN_KEY_VOLUME` | Compose selbst (Image-Tag, veröffentlichter Port, Volume-Namen) |
| `POSTERN_DOMAIN` | Das optionale Profil `caddy` |

```ini
POSTERN_VERSION=latest
POSTERN_BIND=127.0.0.1:8080
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
TZ=Europe/Berlin
```

**`compose.override.yaml`** enthält alle anderen Variablen. Docker Compose liest diese Datei
automatisch, wenn sie neben `compose.yaml` liegt, und führt sie zusammen. Trage die Variablen
unter `services: hub: environment:` ein. Setze jeden Wert in Anführungszeichen, damit YAML ihn als
Text behält:

```yaml
# ~/postern/compose.override.yaml
services:
  hub:
    environment:
      POSTERN_TRUSTED_PROXIES: "172.16.0.0/12"
      POSTERN_CLIENT_IP_HEADER: "CF-Connecting-IP"
      POSTERN_OIDC_ISSUER: "https://auth.example.com/application/o/postern/"
      POSTERN_OIDC_CLIENT_ID: "postern"
      POSTERN_OIDC_CLIENT_SECRET: "${OIDC_SECRET}"
      POSTERN_OIDC_NAME: "Authentik"
      POSTERN_BACKUP_KEEP: "14"
      POSTERN_MAX_UPLOAD_MB: "50"
```

`${OIDC_SECRET}` wird aus `.env` eingesetzt (trage dort `OIDC_SECRET=...` ein). So bleiben
Geheimnisse aus der YAML-Datei heraus. Ein einzelnes `$` in einem Wert schreibst du als `$$`.

Übernimm die Änderung und prüfe sie:

```sh
cd ~/postern && docker compose up -d
docker compose exec hub postern-hub doctor
```

`docker compose config` zeigt die zusammengeführte Konfiguration, falls du sehen willst, was der
Hub bekommt.

Setze `POSTERN_DATA_DIR`, `POSTERN_KEY_FILE` und `POSTERN_LISTEN` nicht in Docker. Das Image
setzt sie auf `/data`, `/key/hub.key` und `:8080`, und die Volumes, die Port-Zuordnung und der
Health-Check hängen von diesen Werten ab.
:::
::: os debian fedora raspi
Bei einer systemd-Installation liegen die Variablen in **`/etc/postern/hub.env`** (Besitzer
`root`, Gruppe `postern`, Modus `0640`). Die Unit `/etc/systemd/system/postern-hub.service` liest
sie mit `EnvironmentFile=`. Die Vorlage ist [deploy/systemd/hub.env](../../deploy/systemd/hub.env).
Alle Zeilen darin sind auskommentiert, bis auf die drei Grundeinstellungen.

Regeln für die Datei:

- Ein `KEY=value` pro Zeile. Zeilen, die mit `#` beginnen, sind Kommentare.
- Keine Kommentare am Zeilenende: systemd würde sie als Teil des Werts behalten.
- Anführungszeichen sind optional. Verwende sie für Werte mit Leerzeichen (`POSTERN_OIDC_NAME="Single sign-on"`).
- Die Datei kann Geheimnisse enthalten. Lass sie bei `root:postern` und `0640`.

Die Unit setzt außerdem drei Standardwerte mit `Environment=`, die `hub.env` überschreibt:

```ini
Environment=POSTERN_DATA_DIR=/var/lib/postern
Environment=POSTERN_KEY_FILE=/var/lib/postern-key/hub.key
Environment=POSTERN_LISTEN=127.0.0.1:8080
```

Bearbeite die Datei, starte den Hub neu und prüfe ihn:

```sh
sudo editor /etc/postern/hub.env
sudo systemctl restart postern-hub
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub doctor'
```

Befehle, die du von Hand ausführst (wie `doctor` oben), sehen die `Environment=`-Zeilen der Unit
nicht, sondern nur das, was du aus `hub.env` lädst. Lass `POSTERN_DATA_DIR` und
`POSTERN_KEY_FILE` in `hub.env` stehen (die Vorlage enthält sie), damit die Befehle dieselben
Daten finden wie der Dienst.

Für Einstellungen, die besser nicht in einer Datei stehen (wie `POSTERN_KEY_PASSPHRASE`), nimm
ein Drop-in mit `sudo systemctl edit postern-hub`.
:::
::: os windows
Unter Windows liegen die Variablen in **`C:\ProgramData\Postern\Hub\hub.env`**. Der Installer
schreibt die Datei mit den Grundeinstellungen (`POSTERN_DATA_DIR`, `POSTERN_KEY_FILE`,
`POSTERN_LISTEN`, `POSTERN_PUBLIC_URL` und die Variablen für deine Wahl beim Zugang). Nur SYSTEM,
Administratoren und das Konto des Hubs `NT SERVICE\PosternHub` können den Ordner öffnen, und das
Konto des Hubs kann die Datei nur lesen. Siehe [Einrichtung unter Windows](setup-windows.md#wo-was-liegt).

Regeln für die Datei:

- Ein `KEY=value` pro Zeile. Zeilen, die mit `#` beginnen, sind Kommentare.
- Keine Kommentare am Zeilenende: Sie würden Teil des Werts.
- Anführungszeichen sind optional. Verwende sie für Werte mit Leerzeichen (`POSTERN_OIDC_NAME="Single sign-on"`).
- Eine Variable, die schon in der Umgebung gesetzt ist (zum Beispiel systemweit), hat Vorrang
  vor der Zeile in der Datei.

Bearbeite die Datei, starte den Hub neu und prüfe ihn, in PowerShell als Administrator:

```powershell
notepad C:\ProgramData\Postern\Hub\hub.env
Restart-Service PosternHub
& "C:\Program Files\Postern Hub\postern-hub.exe" doctor
```

Die Befehle des Hubs (`doctor`, `setup-code`, `backup` und die anderen) lesen `hub.env` selbst
und sehen deshalb dieselben Einstellungen wie der Dienst. Lass `POSTERN_SELF_UPDATE=windows`
so, wie der Installer es geschrieben hat: Damit kann sich der Hub selbst aktualisieren.
:::
::: os desktop
Gilt hier nicht. Die Linux-App startet ihren integrierten Hub selbst (die Mac- und die
Windows-App haben keinen) und gibt alles, was er braucht, auf der Kommandozeile mit: `--data-dir`,
`--key-file`, `--listen 127.0.0.1:<port>` und `--public-url http://localhost:<port>`, dazu
`POSTERN_LOG_FORMAT=json`, `POSTERN_TRUST_PROXY=false` und `POSTERN_EXIT_ON_STDIN_CLOSE=1`. Es gibt
keine Datei zu bearbeiten und keine Einstellung in der App für Hub-Variablen.

Der integrierte Hub erbt die Umgebung, aus der die App gestartet wurde. Eine dort gesetzte
`POSTERN_*`-Variable erreicht ihn also auch. Das ist kein unterstützter Weg, ihn zu konfigurieren.

Die Linux-App selbst liest ein paar eigene Variablen: siehe
[Variablen der Desktop-App](#variablen-der-desktop-app).
:::

## Wertformate

| Typ | Erlaubte Werte | Hinweise |
|---|---|---|
| String | Beliebiger Text | Führende und nachgestellte Leerzeichen werden entfernt. Ein leerer Wert gilt als gesetzt (leer). |
| Boolean | `1`, `true`, `yes`, `on` (Groß- und Kleinschreibung egal) | Alles andere, auch ein leerer Wert, ist falsch. |
| Integer | Eine ganze Zahl, zum Beispiel `25` | Alles andere stoppt den Hub mit einem Fehler. |
| Dauer | Go-Syntax: `30m`, `12h`, `24h`, `168h`, `1h30m`; `0` | Es gibt keine Einheit `d`: Schreib `168h` für eine Woche. `0` schaltet die Funktion aus. |
| URL | Eine absolute `http://`- oder `https://`-URL | Ein abschließendes `/` wird entfernt. |
| Liste | Durch Kommas getrennt, zum Beispiel `127.0.0.1,::1` | Leerzeichen um die Einträge werden ignoriert. |

**Alte Namen.** Installationen aus der Zeit vor der Umbenennung in Postern verwendeten
`MC_*`-Namen (und `MAILCLIENT_*` für die Variablen von Docker Compose, Installer und Desktop-App).
Der Hub liest weiterhin `MC_<name>`, wenn `POSTERN_<name>` nicht gesetzt ist. Sind beide gesetzt,
gewinnt `POSTERN_*`. Unterscheiden sich die beiden Werte, schreibt der Hub beim Start eine Warnung
ins Log, und `postern-hub doctor` warnt ebenfalls:

```text
! MC_LISTEN is ignored: POSTERN_LISTEN is set too, with another value (rename the old MC_* lines in your env file)
```

Bei einer systemd-Installation haben die eigenen Standardwerte der Unit für `POSTERN_DATA_DIR`,
`POSTERN_KEY_FILE` und `POSTERN_LISTEN` Vorrang vor alten `MC_*`-Zeilen. Benenne sie deshalb um.
Siehe [Umzug von MailClient](migrating-from-mailclient.md).

## Fehler beim Start

Ist ein Wert ungültig, startet der Hub nicht. Er gibt den Fehler auf der Standardfehlerausgabe
aus, mit dem Präfix `error:`, und beendet sich mit dem Code 1. Das sind alle Konfigurationsfehler:

| Meldung | Ursache |
|---|---|
| `POSTERN_PUBLIC_URL must be an absolute http(s) URL, got "mail.example.com"` | Der URL fehlt `http://` oder `https://`, oder sie hat keinen Host. |
| `POSTERN_TRUSTED_PROXIES: invalid CIDR "10.0.0/8"` | Ein Listeneintrag mit `/` ist kein gültiges Präfix. |
| `POSTERN_TRUSTED_PROXIES: invalid IP address "proxy"` | Ein Listeneintrag ohne `/` ist keine IP-Adresse (Hostnamen sind nicht erlaubt). |
| `POSTERN_BACKUP_INTERVAL: time: invalid duration "1d"` | Keine Go-Dauer. |
| `POSTERN_BACKUP_KEEP: strconv.Atoi: parsing "seven": invalid syntax` | Keine ganze Zahl. Dieselbe Form erscheint bei `POSTERN_MAX_UPLOAD_MB`, `POSTERN_BODY_CACHE_DAYS`, `POSTERN_BACKFILL_DAYS` und `POSTERN_HUB_MAIL_COPY_DAYS`. |
| `POSTERN_HUB_MAIL_COPY_DAYS must be at least 1, got 0` | Null oder negativ. |
| `POSTERN_TLS_CERT and POSTERN_TLS_KEY must be set together` | Nur eine der beiden ist gesetzt. |
| `POSTERN_ACCESS_CLIENT_ID and POSTERN_ACCESS_CLIENT_SECRET must be set together` | Nur eine der beiden ist gesetzt. |
| `POSTERN_ACCESS_CLIENT_ID / POSTERN_ACCESS_CLIENT_SECRET: gateway header CF-Access-Client-Secret has an empty or too long value` | Ein Wert ist länger als 1024 Zeichen. Ein Wert mit Zeichen außerhalb von druckbarem ASCII ergibt `... has a non-printable value`. |
| `flag --listen needs a value` | Ein globales Flag steht ohne Wert am Ende der Kommandozeile. |
| `vault: key file is sealed; set POSTERN_KEY_PASSPHRASE` | Die Schlüsseldatei ist versiegelt, und es ist keine Passphrase gesetzt. |
| `vault: wrong passphrase for sealed key file` | `POSTERN_KEY_PASSPHRASE` entsperrt die Schlüsseldatei nicht. |
| `vault: malformed key file`, `vault: unrecognized key file format` | Die Schlüsseldatei ist beschädigt oder keine Postern-Schlüsseldatei. |
| `the data directory is in use by a running Hub (/var/lib/postern/hub.lock)` | Ein anderer Hub-Prozess verwendet dieses Datenverzeichnis bereits. |

## Kern

| Variable | Standard | Docker | Was sie bewirkt |
|---|---|---|---|
| `POSTERN_DATA_DIR` | `./data` | vom Image gesetzt (`/data`) | Datenverzeichnis: `hub.db`, `blobs/`, `backups/`, `acme/` sowie die Sperr- und Setup-Code-Dateien ([vollständige Liste](reference/ports-and-paths.md)). Wird beim Start absolut gemacht und mit dem Modus `0700` angelegt, falls es fehlt. Flag: `--data-dir`. |
| `POSTERN_LISTEN` | `:8080` | vom Image gesetzt (`:8080`) | Adresse und Port, auf denen der Hub lauscht. `:8080` heißt alle Schnittstellen, `127.0.0.1:8080` nur dieser Rechner. Die systemd-Unit setzt `127.0.0.1:8080`. Flag: `--listen`. |
| `POSTERN_PUBLIC_URL` | leer | `.env` | Die Adresse, unter der Leute den Hub erreichen, zum Beispiel `https://mail.example.com`. Wird für Einladungs- und Verbindungslinks, OAuth- und Single-Sign-on-Redirect-URIs, Passkeys und die Same-Origin-Prüfung verwendet. Leer: wird aus jeder Anfrage abgeleitet (`Host` sowie `X-Forwarded-Proto`/`X-Forwarded-Host` mit `POSTERN_TRUST_PROXY`). Flag: `--public-url`. |
| `POSTERN_KEY_FILE` | `<data dir>/hub.key` | vom Image gesetzt (`/key/hub.key`) | Die Datei mit dem Hauptschlüssel. Wird beim ersten Start mit dem Modus `0600` angelegt, falls sie fehlt. Bewahre sie außerhalb des Datenverzeichnisses auf und sichere sie getrennt: Backups enthalten sie nie. Siehe [Verschlüsselung](security/encryption.md). Flag: `--key-file`. |
| `POSTERN_KEY_PASSPHRASE` | leer | override | Entsperrt eine versiegelte Schlüsseldatei (`postern-hub keygen --sealed`). Bei einer normalen Schlüsseldatei wird sie ignoriert. Ist sie gesetzt, wenn der Hub beim ersten Start eine neue Schlüsseldatei anlegt, wird diese Datei damit versiegelt. |
| `POSTERN_LOG_LEVEL` | `info` | override | `debug`, `info`, `warn` (oder `warning`), `error`. Jeder andere Wert bedeutet `info`. Flag: `--log-level`. |
| `POSTERN_LOG_FORMAT` | `text` | `.env` | `text` oder `json`. Jeder andere Wert bedeutet `text`. Das Log geht auf die Standardfehlerausgabe oder nach `POSTERN_LOG_FILE`. Siehe [Logs](admin/logs.md). |
| `POSTERN_LOG_FILE` | leer (Standardfehlerausgabe) | nicht sinnvoll | Schreibt das Log von `serve` (und des Update-Helfers `update-apply`) in diese Datei statt auf die Standardfehlerausgabe. Die Datei wird bei 20 MB rotiert, und 3 alte bleiben erhalten (`hub.log.1` ist die neueste davon). Ist die Variable nicht gesetzt, schreiben die Windows-Dienste nach `hub.log` und `update.log` in `C:\ProgramData\Postern\Hub\logs`. |
| `POSTERN_ENV_FILE` | leer; unter Windows `C:\ProgramData\Postern\Hub\hub.env`, wenn sie existiert | nicht sinnvoll | Liest diese Einstellungsdatei (ein `KEY=value` pro Zeile, `#`-Kommentare) vor allem anderen. Eine Variable, die schon in der Umgebung gesetzt ist, hat Vorrang vor der Datei. Der Windows-Standard gilt für `serve`, `update-apply` und die Admin-Befehle (`doctor`, `backup` und die anderen), nie für `engine`, die Mail-Engine der Desktop-Apps. Flag: `--env-file`. |
| `POSTERN_TRUST_PROXY` | aus | `.env` | Beachtet `X-Forwarded-For`, `X-Forwarded-Proto` und `X-Forwarded-Host` von einem Reverse-Proxy. Schalte das nur ein, wenn der Hub ausschließlich über deinen Proxy erreichbar ist. Siehe [Client-IP hinter einem Proxy](#client-ip-hinter-einem-proxy). |
| `POSTERN_TRUSTED_PROXIES` | `127.0.0.0/8,::1/128,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,fc00::/7` | override | IP-Adressen und CIDR-Präfixe der Proxys, die dem Hub die Client-IP mitteilen dürfen. Wird nur mit `POSTERN_TRUST_PROXY` verwendet. Schränke sie auf die Adresse deines Proxys ein, wenn du kannst. |
| `POSTERN_CLIENT_IP_HEADER` | leer | override | Ein Header, den dein Proxy auf die Client-IP setzt und der dann Vorrang vor `X-Forwarded-For` hat. Hinter Cloudflare (ein Proxy-DNS-Eintrag oder `cloudflared`): `CF-Connecting-IP`. Wird nur von einem vertrauenswürdigen Proxy beachtet. |
| `POSTERN_DEV` | aus | override | Entwicklungsmodus. **Verwende ihn nie bei einem echten Hub.** Siehe [Entwicklungseinstellungen](#entwicklungseinstellungen). Flag: `--dev`. |

## Integriertes HTTPS

Meist übernimmt ein Reverse-Proxy, Tailscale oder Cloudflare das HTTPS (siehe [HTTPS](reach/https.md)).
Der Hub kann es auch selbst.

| Variable | Standard | Docker | Was sie bewirkt |
|---|---|---|---|
| `POSTERN_TLS_DOMAIN` | leer | nicht sinnvoll | Holt ein Zertifikat von Let's Encrypt (ACME) für diese Domain. Zertifikate werden in `<data dir>/acme` zwischengespeichert. Der Hub lauscht außerdem auf `:80` für ACME-Challenges und leitet auf HTTPS um. Ist `POSTERN_LISTEN` genau `:8080` (der integrierte Standard), lauscht der Hub stattdessen auf `:443`. |
| `POSTERN_TLS_EMAIL` | leer | nicht sinnvoll | Kontaktadresse für das ACME-Konto (Hinweise zum Ablauf). |
| `POSTERN_TLS_CERT` | leer | nicht sinnvoll | Pfad zu einem PEM-Zertifikat (mit Kette). Wird zusammen mit `POSTERN_TLS_KEY` gesetzt. Der Hub liefert HTTPS auf `POSTERN_LISTEN` aus, auf Port 80 lauscht nichts. |
| `POSTERN_TLS_KEY` | leer | nicht sinnvoll | Pfad zum privaten PEM-Schlüssel für `POSTERN_TLS_CERT`. |

> [!IMPORTANT]
> Die systemd-Unit setzt `POSTERN_LISTEN=127.0.0.1:8080`. Das ist nicht das integrierte `:8080`.
> Mit `POSTERN_TLS_DOMAIN` würde der Hub deshalb HTTPS auf `127.0.0.1:8080` ausliefern. Setze
> in `hub.env` zusätzlich `POSTERN_LISTEN=:443`. Die Ports 80 und 443 brauchen außerdem die
> Capability `CAP_NET_BIND_SERVICE`: Ersetze `CapabilityBoundingSet=` und
> `AmbientCapabilities=` in der Unit, wie es deren Kommentare beschreiben (`sudo systemctl edit postern-hub`).

Bei Docker Compose veröffentlicht die mitgelieferte `compose.yaml` nur Port 8080, und ihr
Health-Check nutzt einfaches HTTP auf 8080. Integriertes HTTPS passt dort also nicht. Verwende
stattdessen das Profil `caddy` (`POSTERN_DOMAIN`).

## Zugangs-Gateway (Cloudflare Access)

| Variable | Standard | Docker | Was sie bewirkt |
|---|---|---|---|
| `POSTERN_ACCESS_CLIENT_ID` | leer | override | Client-ID eines Cloudflare-Access-**Service-Tokens**, das die öffentliche Adresse des Hubs schützt. Wird zusammen mit `POSTERN_ACCESS_CLIENT_SECRET` gesetzt. |
| `POSTERN_ACCESS_CLIENT_SECRET` | leer | override | Das zugehörige Client-Secret. |

Sind beide gesetzt, gibt der Hub das Token nur an Apps weiter, die bereits angemeldet sind: im
Verbindungs-QR-Code, den eine angemeldete App anzeigt, in der Weiterleitung bei der App-Anmeldung
und in jedem Anmeldeergebnis, das ein Gerätetoken enthält. Die iOS-, Android- und Desktop-Apps
(und ihre Mail-Engines) senden dann `CF-Access-Client-Id` und `CF-Access-Client-Secret` bei jeder
Anfrage an den Hub, auch bei WebSockets. Browser kommen von selbst durch Access (zum Beispiel mit
einem einmaligen Code per E-Mail). Das Token ist ein zweites Schloss vor der eigenen Anmeldung des
Hubs, nie ein Ersatz dafür.

`postern-hub doctor` ruft `/api/v1/info` mit dem Token durch das Gateway ab und meldet, wenn
Access es abweist. Einrichtung: [Cloudflare](reach/cloudflare.md).

## Push-Benachrichtigungen

| Variable | Standard | Docker | Was sie bewirkt |
|---|---|---|---|
| `POSTERN_RELAY_URL` | leer (aus) | `.env` | Das Push-Relay, das die iOS- und Android-Apps über Apple und Google weckt, zum Beispiel `https://relay.example.org`. Für die App aus dem App Store und TestFlight: das offizielle `https://relay.posternmail.app`. Leer: kein Relay-Push, Web Push und UnifiedPush funktionieren weiterhin. Siehe [Push-Relay](relay.md) und [Eigenes Relay betreiben](relay/run-your-own.md). |

`doctor` prüft, ob das Relay antwortet. Das Relay hat eigene Einstellungen (`RELAY_*`, `APNS_*`,
`FCM_*`), die unter [Eigenes Relay betreiben](relay/run-your-own.md) beschrieben sind.

## Updates

| Variable | Standard | Docker | Was sie bewirkt |
|---|---|---|---|
| `POSTERN_UPDATE_FEED` | `https://updates.posternmail.app` | `compose.override.yaml` | Wo der Hub nach neuen Versionen sucht. `off` stoppt die Prüfungen (Einstellungen › Admin › Updates sagt es dann). |
| `POSTERN_SELF_UPDATE` | leer | – | `systemd` lässt einen Hub, der mit den Self-Update-Units installiert wurde, Updates an den Root-Helfer übergeben. Wird von `postern-hub.service.d/self-update.conf` gesetzt, nicht von Hand ([deploy/systemd/README.md](https://github.com/TheOriUHD/postern/blob/main/deploy/systemd/README.md)). |
| `POSTERN_UPDATER_URL` | leer | von `compose.yaml` gesetzt | Der Compose-Dienst `updater` (`http://updater:7342`). Leer: Der Hub aktualisiert sich nicht selbst und zeigt die manuellen Befehle. |
| `POSTERN_UPDATER_TOKEN_FILE` | `/updater/token` | – | Das Token, das der Updater schreibt und der Hub liest. |

Wie Updates geprüft und installiert werden: [Upgrades](admin/upgrades.md#automatische-updates).

## Single Sign-on (OIDC)

| Variable | Standard | Docker | Was sie bewirkt |
|---|---|---|---|
| `POSTERN_OIDC_ISSUER` | leer | override | Issuer-URL deines Identitätsanbieters, zum Beispiel `https://auth.example.com/application/o/postern/`. Single Sign-on ist an, wenn diese und die Client-ID gesetzt sind. |
| `POSTERN_OIDC_CLIENT_ID` | leer | override | Beim Identitätsanbieter registrierte Client-ID. |
| `POSTERN_OIDC_CLIENT_SECRET` | leer | override | Das zugehörige Client-Secret. |
| `POSTERN_OIDC_NAME` | `Single sign-on` | override | Beschriftung der Schaltfläche auf der Anmeldeseite, zum Beispiel `Authentik`. |
| `POSTERN_OIDC_AUTO_REGISTER` | aus | override | Legt ein Hub-Konto an, wenn sich jemand zum ersten Mal per SSO anmeldet und noch keins hat. Aus: Nur Leute, die schon ein verknüpftes Konto haben, können sich per SSO anmelden. |
| `POSTERN_OIDC_LINK_BY_EMAIL` | aus | override | Verknüpft bei der ersten SSO-Anmeldung die Identität mit einem bestehenden Hub-Konto mit derselben E-Mail-Adresse, wenn der Anbieter die Adresse als bestätigt meldet. Aus: Bestehende Konten können sich nicht per SSO anmelden. Auch wenn die Option an ist, wird ein Konto nicht verknüpft, dessen Anmelde-E-Mail sich in den letzten 7 Tagen geändert hat. Schalte sie nur ein, wenn dein Anbieter E-Mail-Adressen prüft und niemand sonst dort eine Adresse deiner Leute registrieren kann. |

Registriere diese Redirect-URI bei deinem Identitätsanbieter (der Hub fragt die Scopes `openid`,
`email` und `profile` an):

```text
https://mail.example.com/api/v1/auth/oidc/callback
```

Der Host ist `POSTERN_PUBLIC_URL`, oder die Adresse, die der Browser verwendet hat, wenn sie nicht
gesetzt ist. Mehr unter [Anmeldemethoden](admin/sign-in.md).

## Mail-Anbieter

| Variable | Standard | Docker | Was sie bewirkt |
|---|---|---|---|
| `POSTERN_GOOGLE_CLIENT_ID` | leer | override | Dein eigener Google-OAuth-Client für Gmail (Anmeldung über die API). Lässt sich auch im Admin-Bereich setzen. Siehe [Gmail](providers/gmail.md). |
| `POSTERN_GOOGLE_CLIENT_SECRET` | leer | override | Das zugehörige Client-Secret. Setze beide oder keine. `doctor` warnt, wenn nur eine gesetzt ist. |
| `POSTERN_MICROSOFT_CLIENT_ID` | leer | override | Die Anwendungs-ID (Client-ID) deiner Microsoft-Entra-Anwendung. Lässt sich auch im Admin-Bereich setzen. Siehe [Microsoft](providers/microsoft.md). |
| `POSTERN_MICROSOFT_CLIENT_SECRET` | leer | override | Nur wenn der Umleitungs-URI in Entra unter **Web** eingetragen ist: das Client-Geheimnis der Anwendung. Bei **Mobil- und Desktopanwendungen**, wie in der [Anleitung](providers/microsoft.md), bleibt es leer. |
| `POSTERN_MICROSOFT_TENANT` | `common` | override | `common`, `organizations`, `consumers` oder eine Tenant-ID oder -Domain. |
| `POSTERN_GMAIL_QUOTA_SHARE` | Hub `0.6`, Geräte-Engine `0.3` | override | Anteil am Gmail-API-Kontingent von Google pro Nutzer (15.000 Einheiten pro Minute), den dieser Prozess verbrauchen darf, als Zahl zwischen 0 und 1, zum Beispiel `0.5`. Werte über 1 zählen als 1, null, negative oder nicht lesbare Werte werden ignoriert. Ändere das nur, wenn Google für ein Konto Ratenlimits meldet. |

## Backups

| Variable | Standard | Docker | Was sie bewirkt |
|---|---|---|---|
| `POSTERN_BACKUP_INTERVAL` | `24h` | override | Wie oft der Hub ein geplantes Backup schreibt. `0` (oder eine negative Dauer) schaltet geplante Backups aus, `doctor` warnt dann. |
| `POSTERN_BACKUP_KEEP` | `7` | override | Wie viele geplante Backups erhalten bleiben. Ältere werden nach jedem Backup gelöscht. Werte unter 1 zählen als 1. |
| `POSTERN_BACKUP_DIR` | `<data dir>/backups` | override | Wohin die Backups gehen. Vor einer Schema-Migration schreibt der Hub hier auch `pre-migrate-<time>.db`. Bei einer systemd-Installation braucht ein Verzeichnis außerhalb von `/var/lib/postern` den Eintrag `ReadWritePaths=` in der Unit. |

Backups enthalten nie die Schlüsseldatei. Siehe [Backups](admin/backups.md).

## Speicher und Synchronisierung

| Variable | Standard | Docker | Was sie bewirkt |
|---|---|---|---|
| `POSTERN_MAX_UPLOAD_MB` | `25` | override | Größter Anhang-Upload in MB. `0` oder weniger bedeutet 25. |
| `POSTERN_BODY_CACHE_DAYS` | `30` | override | Der Hub lädt Nachrichtentexte, die neuer sind als diese Anzahl Tage, im Voraus herunter. Ältere werden beim Öffnen geladen. `0` schaltet das Vorladen aus. |
| `POSTERN_BACKFILL_DAYS` | `0` | override | Wie weit der Hub den Verlauf zurück synchronisiert, in Tagen. `0` bedeutet alles. |
| `POSTERN_HUB_MAIL_COPY_DAYS` | `30` | override | Wie viele Tage nach der letzten Nutzung der Web-App der Hub seine Kopie der E-Mails einer Person löscht. Mindestens `1`. Siehe unten. |
| `POSTERN_ZERO_ACCESS` | an | override | Lässt Leute in **Einstellungen → Sicherheit** ein Verschlüsselungspasswort einschalten: Dann lassen sich ihre Postfach-Anmeldungen, gespeicherten E-Mails und ihr E-Mail-Index nur damit lesen, nicht mit dem Datenträger des Servers, Backups oder dem Hauptschlüssel. `0` blendet die Option aus, Konten, die sie nutzen, funktionieren weiter. |
| `POSTERN_INDEX_LOCK` | aus | override | Für einen Hub, der einer Person oder einem Haushalt gehört: Der E-Mail-Index (`mail.db`) öffnet sich nur, wenn sich jemand mit einem Verschlüsselungspasswort anmeldet oder entsperrt, nie mit dem Hauptschlüssel allein. Bis dahin beantwortet der Hub nach jedem Neustart nur Anmeldung und Entsperren, für alle auf dem Hub. |
| `POSTERN_RULES_ALLOW_LAN` | aus | override | Erlaubt Regel-Webhooks und Warnkanälen (ntfy, Discord, Gotify), private Netzwerke zu erreichen: `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `100.64.0.0/10`, `fc00::/7`, zum Beispiel ein Gotify oder Home Assistant in deinem LAN. Loopback- und Link-Local-Adressen bleiben gesperrt. Siehe [Warnungen](rules/alerts.md) und [Webhooks](rules/webhooks.md). |

**Die E-Mail-Kopie des Hubs.** Die Desktop- und Mobil-Apps lesen E-Mails direkt von deinem
Anbieter. Nur die Web-App braucht eine Kopie auf dem Hub. Deshalb behält der Hub eine, solange
die Web-App benutzt wird:

1. Sieben Tage nach deinem letzten Besuch in der Web-App wird die Kopie vollständig aktuell
   gehalten.
2. Danach beobachtet der Hub nur noch jeden Posteingang (die Header der letzten 7 Tage), für
   Benachrichtigungen, Regeln, Zurückstellungen und den Screener. Die Kopie bleibt, wie sie ist.
   Beim nächsten Besuch in der Web-App holt der Hub dort auf, wo er aufgehört hat, meist in
   Sekunden.
3. `POSTERN_HUB_MAIL_COPY_DAYS` Tage nach deinem letzten Besuch wird die Kopie gelöscht. Beim
   nächsten Besuch lädt der Hub das Postfach neu herunter, was bei einem großen Postfach Minuten
   dauert.

Liegt `POSTERN_HUB_MAIL_COPY_DAYS` unter 7, endet Stufe 1, und die Kopie wird gelöscht, sobald
so viele Tage vergangen sind. Jede Person kann die Kopie dauerhaft behalten mit **Einstellungen →
Lesen & Senden → Vollständige Kopie meiner E-Mails auf meinem Hub behalten**.

## Entwicklungseinstellungen

| Variable | Standard | Docker | Was sie bewirkt |
|---|---|---|---|
| `POSTERN_DEV` | aus | override | Entwicklungsmodus, siehe unten. |
| `POSTERN_WEB_DIR` | leer | override | Liefert die Web-App aus diesem Verzeichnis aus statt aus der Kopie, die in die Binärdatei eingebaut ist (für die Entwicklung oder einen eigenen Web-Build). |
| `POSTERN_EXIT_ON_STDIN_CLOSE` | aus | nicht verwendet | **Nur für den integrierten Hub der Linux-App.** Genau `1` lässt `postern-hub serve` herunterfahren, wenn seine Standardeingabe, eine vom übergeordneten Prozess gehaltene Pipe, endet. Setze es nie für einen Hub, der von systemd, Docker, launchd oder einer Shell-Pipeline gestartet wird. Ohne die Variable, und immer wenn die Standardeingabe keine Pipe und kein Socket ist (ein Terminal, `/dev/null`, eine Datei), hört der Hub nie wegen seiner Standardeingabe auf. |

`POSTERN_DEV` (oder `--dev`) ändert Folgendes:

- Die Log-Stufe `info` wird zu `debug`.
- Der Bild-Proxy, das Ein-Klick-Abmelden, Push-Endpunkte, JMAP-Sitzungs-URLs und Regel-Webhooks
  dürfen private Adressen und einfaches `http://` verwenden.
- Die App-Anmeldung akzeptiert `exp://`-Redirect-URIs (Expo-Entwicklungs-Builds).
- Der Admin-Bereich zeigt die Warnung „Development mode is on (POSTERN_DEV): security checks are
  relaxed."

Die Autodiscovery für Mailserver liest die Variable `POSTERN_DEV` selbst (dann erlaubt sie private
Adressen und ordnet `*.test`-Domains dem lokalen Testserver zu). Das Flag `--dev` allein lockert
die Autodiscovery also nicht.

## Variablen der Geräte-Engine

Die Desktop-App betreibt eine Mail-Engine (`postern-hub engine`, siehe
[CLI](reference/cli.md#engine)). Sie liest zwei weitere Variablen, die die App setzt. Du brauchst
sie nur, wenn du eine Engine von Hand startest.

| Variable | Was sie bewirkt |
|---|---|
| `POSTERN_HUB_TOKEN` | Das Bearer-Token des Geräts für den Hub. Erforderlich, außer `--token-file` ist angegeben. Wird nie als Flag akzeptiert. Die Engine entfernt es nach dem Lesen aus ihrer Umgebung. |
| `POSTERN_HUB_EDGE_HEADERS` | Die Header des Zugangs-Gateways als JSON-Objekt, zum Beispiel `{"CF-Access-Client-Id":"...","CF-Access-Client-Secret":"..."}`. Fehler, wenn es kein JSON-Objekt ist: `POSTERN_HUB_EDGE_HEADERS must be a JSON object of header names to values`. |

Die Engine liest außerdem `POSTERN_DATA_DIR` (erforderlich, oder `--data-dir`), `POSTERN_LISTEN`
(Standard `127.0.0.1:0`, ein freier Port), `POSTERN_KEY_FILE` (Standard `<data dir>/engine.key`),
`POSTERN_LOG_LEVEL`, `POSTERN_LOG_FORMAT`, `POSTERN_GMAIL_QUOTA_SHARE` und `POSTERN_DEV`. Die
Einstellungen für Backup, öffentliche URL, TLS und Relay ignoriert sie.

## Docker-Compose-Variablen

`compose.yaml` liest diese selbst aus `.env`. Der Hub sieht sie nie.

| Variable | Standard | Was sie bewirkt |
|---|---|---|
| `POSTERN_VERSION` | `latest` | Image-Tag von `ghcr.io/theoriuhd/postern-hub`: `latest`, eine Version wie `0.9.3`, oder `0.9` oder `0` für die neueste dieser Linie. Der Dienst `updater` aktualisiert nur einen Hub mit `latest`. `local` startet ein Image, das du selbst gebaut hast (siehe [Aus dem Quellcode bauen](development.md#docker-image)). |
| `POSTERN_BIND` | `127.0.0.1:8080` | Host-Adresse und -Port, auf denen Port 8080 des Hubs veröffentlicht wird. `8080` oder `0.0.0.0:8080` veröffentlicht ihn auf allen Schnittstellen (LAN-Zugriff über einfaches HTTP). |
| `POSTERN_DOMAIN` | leer | Domain für das optionale Profil `caddy` (`docker compose --profile caddy up -d`). Caddy holt dafür ein Zertifikat, die Ports 80 und 443 müssen den Host erreichen. Ist sie leer, bricht das Profil mit `caddy profile: set POSTERN_DOMAIN in .env` ab. |
| `POSTERN_DATA_VOLUME` | `postern_postern-data` | Name des Daten-Volumes (eingehängt unter `/data`). |
| `POSTERN_KEY_VOLUME` | `postern_postern-key` | Name des Schlüssel-Volumes (eingehängt unter `/key`). |
| `TZ` | `UTC` | Zeitzone des Containers. Sie bestimmt die Zeit in Logs und die lokale Zeitzone des Hubs, die für Ruhezeiten, Datumsangaben in der Suche und Zeitbedingungen von Regeln verwendet wird, wenn eine Person keine Zeitzone gewählt hat. |

Die alten Namen `MAILCLIENT_VERSION`, `MAILCLIENT_BIND`, `MAILCLIENT_DOMAIN` und
`MC_PUBLIC_URL`, `MC_TRUST_PROXY`, `MC_RELAY_URL`, `MC_LOG_FORMAT` funktionieren in `.env`
weiterhin. Eine Installation aus der Zeit vor der Umbenennung behält ihre Volumes mit
`POSTERN_DATA_VOLUME=mailclient_mailclient-data` und
`POSTERN_KEY_VOLUME=mailclient_mailclient-key`.

## Installer-Variablen

Der Installer (`curl -fsSL https://updates.posternmail.app/install | sudo sh`, Quellcode in
[deploy/install.sh](../../deploy/install.sh)) nimmt seine Antworten als Optionen entgegen (siehe
[Installation ohne Rückfragen](setup.md#installation-ohne-rückfragen)) und liest diese
Variablen:

| Variable | Standard | Was sie bewirkt |
|---|---|---|
| `POSTERN_UPDATE_FEED` | `https://updates.posternmail.app` | Von wo er den Hub und seine Signatur herunterlädt. Egal, welcher Feed: Der Hub muss mit dem Schlüssel von Postern signiert sein. |
| `POSTERN_TUNNEL_TOKEN` | leer | Das Cloudflare-Tunnel-Token, statt `--tunnel-token`. |
| `TS_AUTHKEY` | leer | Ein Tailscale-Auth-Key, damit sich Tailscale ohne Browser anmeldet. |

Die Version, die installiert wird, gibst du mit der Option `--version X.Y.Z` an. Ohne sie nimmt
der Installer die neueste auf dem Kanal (`--channel stable` oder `beta`).

## Variablen der Desktop-App

Die Linux-App liest diese aus der Umgebung, aus der sie gestartet wurde. `MAILCLIENT_*`-Namen
funktionieren dort, wo der `POSTERN_*`-Name nicht gesetzt ist.

| Variable | Was sie bewirkt |
|---|---|
| `POSTERN_DISABLE_UPDATES=1` | Schaltet automatische Updates aus, wie das Ausschalten von **Automatisch nach Updates suchen**. |
| `POSTERN_UPDATE_FEED` | Ein anderer Update-Server (eine `http`- oder `https`-Adresse), zum Testen. Updates müssen weiterhin mit dem Schlüssel von Postern signiert sein. Die Mac- und die Windows-App lesen sie auch. |
| `POSTERN_DEVTOOLS=1` | Fügt **Darstellung → Entwicklerwerkzeuge ein-/ausblenden** zum Menü eines gepackten Builds hinzu (Entwicklungs-Builds haben es immer). |
| `POSTERN_THEME=light` oder `dark` | Erzwingt das Erscheinungsbild (für die Entwicklung und Screenshots). |

Die Mac- und die Windows-App haben ihre Einstellungen in der App (siehe [Desktop-Apps](apps/desktop.md)).

## Client-IP hinter einem Proxy

Der Hub verwendet die Client-IP für Ratenlimits (Anmeldung, Einrichtung, Verbindung, Einladungen)
und im Sicherheitsprotokoll und in der Geräteliste. Ist `POSTERN_TRUST_PROXY` aus, verwendet er die
Adresse der TCP-Verbindung, und das ist hinter einem Proxy der Proxy selbst.

Ist `POSTERN_TRUST_PROXY` an, und nur wenn die Verbindung von einer Adresse in
`POSTERN_TRUSTED_PROXIES` kommt, nimmt er die erste der folgenden Angaben, die vorhanden ist:

1. Den Header, der in `POSTERN_CLIENT_IP_HEADER` steht (wie `CF-Connecting-IP`).
2. `X-Forwarded-For`, **von rechts** gelesen: Der Hub überspringt Einträge, die vertrauenswürdige
   Proxys sind, und nimmt den ersten, der keiner ist. Proxys wie nginx
   (`$proxy_add_x_forwarded_for`), Caddy, Cloudflare und `cloudflared` hängen an das an, was der
   Client gesendet hat. Die Einträge links kann der Client also frei erfinden, und sie werden nie
   verwendet.
3. `X-Real-IP`.

`POSTERN_TRUSTED_PROXIES` beschränkt nur die Client-IP. `X-Forwarded-Proto` und
`X-Forwarded-Host` (verwendet für das Schema, die abgeleitete öffentliche URL und die
Same-Origin-Prüfung) werden von jeder Verbindung beachtet, solange `POSTERN_TRUST_PROXY` an ist.
Das ist ein weiterer Grund, den Port des Hubs nur für den Proxy erreichbar zu halten.

Typische Einstellungen:

| Aufbau | Einstellungen |
|---|---|
| Caddy oder nginx auf demselben Host | `POSTERN_TRUST_PROXY=true`, `POSTERN_TRUSTED_PROXIES=127.0.0.1,::1` |
| Tailscale serve auf demselben Host | `POSTERN_TRUST_PROXY=true`, `POSTERN_TRUSTED_PROXIES=127.0.0.1,::1` |
| Ein Proxy im selben Docker-Netzwerk (das Profil `caddy`, Traefik) | `POSTERN_TRUST_PROXY=true` (die Standardliste vertraut privaten Netzwerken), oder das Subnetz des Netzwerks |
| Cloudflare Tunnel (`cloudflared` auf dem Host) | `POSTERN_TRUST_PROXY=true`, `POSTERN_CLIENT_IP_HEADER=CF-Connecting-IP`, `POSTERN_TRUSTED_PROXIES=127.0.0.1,::1` |

Bei der Standardliste (private Netzwerke gelten als vertrauenswürdig) kann ein Gerät in deinem
LAN, das direkt mit dem Hub spricht, die IP wählen, die der Hub aufzeichnet. Schränke
`POSTERN_TRUSTED_PROXIES` ein, oder mach den Port des Hubs nicht im LAN erreichbar.

## Beispiele

::: os docker
**Hinter dem Profil `caddy` auf einem Server** (`~/postern/.env`):

```ini
POSTERN_VERSION=latest
POSTERN_DOMAIN=mail.example.com
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
TZ=Europe/Berlin
```

Starte es mit `docker compose --profile caddy up -d`.

**Zu Hause über Tailscale** (`tailscale serve` auf dem Host leitet HTTPS an `127.0.0.1:8080` weiter):

```ini
POSTERN_VERSION=latest
POSTERN_PUBLIC_URL=https://hub.tailnet-1234.ts.net
POSTERN_TRUST_PROXY=true
```

Docker sieht die Verbindungen von Tailscale als Verbindungen vom Netzwerk-Gateway, einer
privaten Adresse. Die Standardliste in `POSTERN_TRUSTED_PROXIES` deckt das also ab.

**Nur im LAN, ohne HTTPS:**

```ini
POSTERN_VERSION=latest
POSTERN_BIND=8080
POSTERN_PUBLIC_URL=http://192.168.1.20:8080
```
:::
::: os debian fedora raspi
**Hinter Caddy oder nginx auf demselben Server** (`/etc/postern/hub.env`):

```ini
POSTERN_DATA_DIR=/var/lib/postern
POSTERN_KEY_FILE=/var/lib/postern-key/hub.key
POSTERN_LISTEN=127.0.0.1:8080
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
POSTERN_TRUSTED_PROXIES=127.0.0.1,::1
```

**Zu Hause über Tailscale** (`sudo tailscale serve --bg 8080`):

```ini
POSTERN_DATA_DIR=/var/lib/postern
POSTERN_KEY_FILE=/var/lib/postern-key/hub.key
POSTERN_LISTEN=127.0.0.1:8080
POSTERN_PUBLIC_URL=https://hub.tailnet-1234.ts.net
POSTERN_TRUST_PROXY=true
POSTERN_TRUSTED_PROXIES=127.0.0.1,::1
```

**Nur im LAN, ohne HTTPS:**

```ini
POSTERN_DATA_DIR=/var/lib/postern
POSTERN_KEY_FILE=/var/lib/postern-key/hub.key
POSTERN_LISTEN=0.0.0.0:8080
POSTERN_PUBLIC_URL=http://192.168.1.20:8080
```

**Integriertes HTTPS mit Let's Encrypt** (plus die Änderung der Capability in der Unit, siehe
[Integriertes HTTPS](#integriertes-https)):

```ini
POSTERN_DATA_DIR=/var/lib/postern
POSTERN_KEY_FILE=/var/lib/postern-key/hub.key
POSTERN_LISTEN=:443
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TLS_DOMAIN=mail.example.com
POSTERN_TLS_EMAIL=you@example.com
```
:::
::: os windows
**Hinter deinem eigenen Reverse-Proxy auf demselben Rechner**
(`C:\ProgramData\Postern\Hub\hub.env`):

```ini
POSTERN_DATA_DIR=C:\ProgramData\Postern\Hub\data
POSTERN_KEY_FILE=C:\ProgramData\Postern\Hub\key\hub.key
POSTERN_LISTEN=127.0.0.1:8080
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
POSTERN_TRUSTED_PROXIES=127.0.0.1,::1
POSTERN_SELF_UPDATE=windows
```

**Zu Hause über Tailscale** (`tailscale serve --bg 8080`):

```ini
POSTERN_DATA_DIR=C:\ProgramData\Postern\Hub\data
POSTERN_KEY_FILE=C:\ProgramData\Postern\Hub\key\hub.key
POSTERN_LISTEN=127.0.0.1:8080
POSTERN_PUBLIC_URL=https://hub.tailnet-1234.ts.net
POSTERN_TRUST_PROXY=true
POSTERN_TRUSTED_PROXIES=127.0.0.1,::1
POSTERN_SELF_UPDATE=windows
```

**Nur im LAN, ohne HTTPS** (mit einer Windows-Firewall-Regel für den Port, die die Auswahl
**Adresse dieses Rechners in deinem Netzwerk** des Installers anlegt):

```ini
POSTERN_DATA_DIR=C:\ProgramData\Postern\Hub\data
POSTERN_KEY_FILE=C:\ProgramData\Postern\Hub\key\hub.key
POSTERN_LISTEN=0.0.0.0:8080
POSTERN_PUBLIC_URL=http://192.168.1.20:8080
POSTERN_SELF_UPDATE=windows
```

Nach einer Änderung: `Restart-Service PosternHub`.
:::
::: os desktop
Es gibt nichts zu konfigurieren. Der integrierte Hub lauscht auf `127.0.0.1:<port>` und ist nur
von diesem Computer aus erreichbar. Um Postern von anderen Geräten zu nutzen, betreibe einen Hub
auf einem Server: siehe [Einrichtung](setup.md).
:::

Passkeys und die Anmeldung mit Google brauchen HTTPS (oder `localhost`). Über einfaches HTTP
funktionieren Passwort plus TOTP weiterhin. `postern-hub doctor` warnt davor.
