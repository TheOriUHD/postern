---
description: Alle Ports, die der Hub und seine Werkzeuge verwenden, und alle Dateien und Ordner, die sie bei jeder Installationsmethode anlegen, mit Besitzern und Modi.
sidebar: Ports und Pfade
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Ports und Pfade

Diese Seite listet die Netzwerk-Ports auf, die Postern verwendet, und wo jede Installationsmethode
das Programm, seine Konfiguration, seine Daten und seinen Schlüssel ablegt. Nutze sie, wenn du eine
Firewall einrichtest, Backups planst oder eine Datei suchst.

## Ports, auf denen der Hub lauscht

| Port | Wann | Hinweise |
|---|---|---|
| `8080/tcp` | Immer, außer er wird mit `POSTERN_LISTEN` geändert | HTTP: die Web-App, die API und der WebSocket. Der integrierte Standard `:8080` lauscht auf allen Schnittstellen. Die systemd-Unit und Docker veröffentlichen ihn nur auf `127.0.0.1`. |
| `443/tcp` | Mit `POSTERN_TLS_DOMAIN`, wenn `POSTERN_LISTEN` genau `:8080` geblieben ist | HTTPS mit einem Zertifikat von Let's Encrypt. |
| `80/tcp` | Mit `POSTERN_TLS_DOMAIN` | ACME-HTTP-Challenges und die Weiterleitung auf HTTPS. Kann der Hub ihn nicht binden, schreibt er `http->https redirect listener failed` ins Log und läuft weiter. |
| `POSTERN_LISTEN` mit TLS | Mit `POSTERN_TLS_CERT` und `POSTERN_TLS_KEY` | HTTPS auf der Listen-Adresse, auf Port 80 lauscht nichts. |

Unter Linux brauchen Ports unter 1024 root oder die Capability `CAP_NET_BIND_SERVICE`, Windows hat
keine solche Grenze. Siehe
[Konfiguration](../configuration.md#integriertes-https).

::: os docker
| Host-Port | Container | Was |
|---|---|---|
| `127.0.0.1:8080` (`POSTERN_BIND`) | `hub:8080` | Der Hub. `POSTERN_BIND=8080` veröffentlicht ihn auf allen Schnittstellen. |
| `80/tcp`, `443/tcp`, `443/udp` | `caddy` | Nur mit dem Profil `caddy`: HTTPS (HTTP/3 über UDP) und Zertifikats-Challenges. |

Der Health-Check des Images ruft alle 30 Sekunden `http://127.0.0.1:8080/api/v1/info` im Container
ab.
:::
::: os debian fedora raspi
Die Unit setzt `POSTERN_LISTEN=127.0.0.1:8080`: Nur Programme auf demselben Rechner (ein
Reverse-Proxy, `tailscale serve`, `cloudflared`) erreichen den Hub. Öffne einen Firewall-Port nur,
wenn du für den Zugriff im LAN `POSTERN_LISTEN=0.0.0.0:8080` gesetzt hast, oder bei integriertem
HTTPS (80 und 443). Auf Fedora mit firewalld:

```sh
sudo firewall-cmd --permanent --add-port=8080/tcp
sudo firewall-cmd --reload
```
:::
::: os windows
Der Installer schreibt `POSTERN_LISTEN` nach `hub.env`: `127.0.0.1:8080`, wenn nur Programme auf
demselben Rechner (ein Reverse-Proxy, Caddy, `tailscale serve`, `cloudflared`) den Hub erreichen,
oder die Netzwerkadresse, wenn du **Adresse dieses Rechners in deinem Netzwerk** gewählt hast. Für
diese Wahl öffnet er den Port in der Windows-Firewall für private und Domänennetzwerke. Bei **Eine
Domain mit HTTPS** öffnet er 80 und 443 für Caddy. Mit `-Port` des Installers änderst du den Port.
Um einen Port von Hand zu öffnen, in PowerShell als Administrator:

```powershell
New-NetFirewallRule -DisplayName "Postern Hub" -Direction Inbound -Protocol TCP -LocalPort 8080 -Action Allow -Profile Domain,Private
```
:::
::: os desktop
Der integrierte Hub lauscht auf `127.0.0.1:<port>`, einem freien Port, den die App beim ersten
Start wählt und dann behält (gespeichert in `desktop.json`). Die App öffnet ihn als
`http://localhost:<port>`. Er ist nur von diesem Computer aus erreichbar, in einer Firewall musst
du nichts öffnen.

Die Mail-Engine der App für einen entfernten Hub lauscht ebenfalls auf `127.0.0.1:<port>`, mit
einem gemerkten Port pro Hub.
:::

## Ports, zu denen der Hub sich verbindet

Der Hub (und die Apps im Direktmodus) bauen ausgehende Verbindungen auf zu:

| Ziel | Port | Wozu |
|---|---|---|
| Deinen IMAP- und SMTP-Servern | wie konfiguriert (meist 993, 465 oder 587) | Postfächer mit Passwort und App-Passwort. |
| `gmail.googleapis.com`, `oauth2.googleapis.com` und anderen Hosts der Google-API | 443 | Gmail mit Anmeldung über Google. |
| `imap.gmail.com` | 993 | Die Gmail-„Türklingel", die die Synchronisierung weckt, wenn sich der Posteingang ändert. |
| `graph.microsoft.com`, `login.microsoftonline.com` | 443 | Microsoft 365 und Outlook.com. |
| `outlook.office365.com` | 993 | Die Microsoft-„Türklingel" (IMAP IDLE). |
| Deinem JMAP-Anbieter | 443 | JMAP-Postfächer (Fastmail und andere). |
| Dem Push-Relay (`POSTERN_RELAY_URL`) | 443 | Mobiler Push. |
| Web-Push-Diensten der Browser | 443 | Browser-Benachrichtigungen. |
| Let's Encrypt | 443 | Mit `POSTERN_TLS_DOMAIN`. |
| Deinem Identitätsanbieter | 443 | Mit Single Sign-on. |
| Jedem Webserver | 80, 443 | Der Bild-Proxy (externe Bilder, die du laden lässt), Ein-Klick-Abmelden, Autodiscovery, Regel-Webhooks und Warnkanäle. Private Adressen werden abgelehnt, außer bei `POSTERN_DEV` (oder `POSTERN_RULES_ALLOW_LAN` für Webhooks und Warnungen). |

## Weitere Ports

| Port | Programm | Wann |
|---|---|---|
| `8090/tcp` | Push-Relay (`postern-relay`) | Standard-`RELAY_LISTEN`, wenn du dein eigenes Relay betreibst. Siehe [Eigenes Relay betreiben](../relay/run-your-own.md). |
| `127.0.0.1:1143` | `devmail`-IMAP | Nur für die Entwicklung. |
| `127.0.0.1:1025` | `devmail`-SMTP | Nur für die Entwicklung. |
| `127.0.0.1:1080` | HTTP-Steuer-API von `devmail` | Nur für die Entwicklung. |
| `5173` | Vite-Entwicklungsserver der Web-App | Nur für die Entwicklung. |
| `4173` | `vite preview` (Web-App, Website) | Nur für die Entwicklung. |

`devmail` hat kein TLS und feste Passwörter: Mach es nie öffentlich erreichbar. Siehe
[Aus dem Quellcode bauen](../development.md#lokal-ausführen).

## Programm, Konfiguration und Dienst

::: os docker
| Was | Pfad |
|---|---|
| Compose-Projekt | `/opt/postern/compose.yaml`, wenn der Installer es eingerichtet hat (`--dir`), sonst dort, wo du [deploy/docker/compose.yaml](../../../deploy/docker/compose.yaml) abgelegt hast, zum Beispiel `~/postern/` |
| Konfiguration | `.env` und `compose.override.yaml` neben `compose.yaml` |
| Image | `ghcr.io/theoriuhd/postern-hub`, Tag aus `POSTERN_VERSION` (Standard `latest`); `:local` für ein Image, das aus dem Repository gebaut wurde |
| Binärdatei im Image | `/usr/local/bin/postern-hub` (und der Link `/usr/local/bin/mailclient-hub`) |
| Nutzer im Container | UID und GID `10001` (`postern`) |
| Dateisystem des Containers | schreibgeschützt, mit einem `tmpfs` auf `/tmp`; alle Capabilities entfernt |
:::
::: os debian fedora raspi
| Was | Pfad | Besitzer und Modus |
|---|---|---|
| Binärdatei | `/usr/local/bin/postern-hub` (künftige Pakete: `/usr/bin/postern-hub`) | `root`, `0755` |
| Quellcode-Checkout | `~/postern` | dein Nutzer |
| Build-Ausgabe | `~/postern/hub/bin/postern-hub` | dein Nutzer |
| Unit | `/etc/systemd/system/postern-hub.service` (künftige Pakete: `/usr/lib/systemd/system/`) | `root`, `0644` |
| Lokale Overrides | `/etc/systemd/system/postern-hub.service.d/override.conf` (`sudo systemctl edit postern-hub`) | `root` |
| Konfigurationsverzeichnis | `/etc/postern` | `root:postern`, `0750` |
| Konfiguration | `/etc/postern/hub.env` | `root:postern`, `0640` |
| Dienstnutzer | `postern` (Systemnutzer, keine Login-Shell, Home `/var/lib/postern`) | |

Die Unit läuft mit `UMask=0077`, jede Datei, die der Hub anlegt, ist also nur für `postern`
lesbar. Sie verwendet `ProtectSystem=strict`: Der Hub kann nur in seine Zustandsverzeichnisse
schreiben (und in Pfade, die du mit `ReadWritePaths=` hinzufügst).
:::
::: os windows
| Was | Pfad | Zugriff |
|---|---|---|
| Programm | `C:\Program Files\Postern Hub\postern-hub.exe` | Administratoren können es ändern |
| Einstellungsordner | `C:\ProgramData\Postern\Hub` (Vererbung aus) | SYSTEM und Administratoren Vollzugriff; `NT SERVICE\PosternHub` Lesen |
| Konfiguration | `C:\ProgramData\Postern\Hub\hub.env` | wie der Ordner |
| Antworten des Installers | `C:\ProgramData\Postern\Hub\install.json` | wie der Ordner |
| Update-Helfer | `C:\ProgramData\Postern\Hub\update-helper` (`result.json`, `postern-hub.prev.exe`) | SYSTEM und Administratoren Vollzugriff; `NT SERVICE\PosternHub` Lesen |
| Hub-Dienst | **Postern Hub** (`PosternHub`): `postern-hub.exe serve` als `NT SERVICE\PosternHub`, automatischer Start (verzögert), nach einem Absturz von Windows neu gestartet | |
| Update-Dienst | **Postern Hub updates** (`PosternHubUpdate`): `postern-hub.exe update-apply` als LocalSystem, wird nur gestartet, um ein Update zu installieren | |

`NT SERVICE\PosternHub` ist ein virtuelles Dienstkonto: Es hat kein Passwort und keine Rechte
außer den Ordnerberechtigungen hier. Die Befehle lesen `hub.env` selbst (`--env-file`).
:::
::: os desktop
Nur die Linux-App hat einen integrierten Hub. Seine Binärdatei ist `resources/hub/hub` in der
installierten App, `/opt/Postern/resources/hub/hub` bei der `.deb`. Builds ohne mitgelieferten Hub
bieten **Einen Hub auf diesem Computer ausführen** nicht an.
:::

## Datenverzeichnis

::: os docker
Das Datenverzeichnis ist `/data` im Container, gespeichert im Volume `postern_postern-data`
(`POSTERN_DATA_VOLUME`). Das Verzeichnis gehört der UID `10001`, Modus `0700`.
:::
::: os debian fedora raspi
Das Datenverzeichnis ist `/var/lib/postern`, von systemd angelegt (`StateDirectory=`) mit dem
Besitzer `postern:postern` und dem Modus `0700`.
:::
::: os windows
Das Datenverzeichnis ist `C:\ProgramData\Postern\Hub\data`. SYSTEM und Administratoren haben
Vollzugriff, `NT SERVICE\PosternHub` kann es ändern, und sonst kann es niemand öffnen. Dateien
darin erben diese Berechtigungen. Windows hat keine Dateimodi, die Modi unten gelten also nicht.
:::
::: os desktop
Das Datenverzeichnis ist `hub-data/` im Datenordner der App (siehe
[Datenordner der Desktop-App](#datenordner-der-desktop-app)), Modus `0700`.
:::

Der Inhalt ist bei jeder Methode gleich:

| Pfad | Modus | Was |
|---|---|---|
| `hub.db` | `0600` | Die SQLite-Datenbank der Konten: Nutzer, Anmeldungen, Geräte, Schlüssel und Geheimnisse des Hubs. |
| `mail.db` | `0600` | Der E-Mail-Index, mit einem eigenen Schlüssel verschlüsselt: Postfächer, Nachrichtenindex und Suche, Entwürfe, Kontakte, Regeln und Einstellungen. Ältere Hubs hielten das alles in `hub.db`: Der erste Start eines neueren verschiebt es hierher. |
| `hub.db-wal`, `hub.db-shm`, `mail.db-wal`, `mail.db-shm` | | Die Write-Ahead-Logs von SQLite, vorhanden, solange der Hub läuft. Teil der Datenbanken: Lösche sie nie von Hand. |
| `blobs/` | `0700` | Verschlüsselte Dateien: `blobs/mail/<user>/` (Nachrichtentexte und Anhänge), `blobs/uploads/<user>/` (Anhänge, die gerade verfasst werden), `blobs/custody/<user>/` (E-Mails, die Regeln aufbewahren: aufgefangene E-Mails und Quellen von Umleitungen). |
| `backups/` | `0700` | Standard-Backup-Verzeichnis (`POSTERN_BACKUP_DIR`), siehe unten. |
| `acme/` | | Konto und Zertifikate von Let's Encrypt, nur mit `POSTERN_TLS_DOMAIN`. |
| `hub.lock` | `0600` | Sperrdatei, die der laufende Hub hält (sie enthält seine Prozess-ID). Eine übrig gebliebene Datei blockiert nie einen Start: Das Betriebssystem gibt die Sperre frei, wenn der Prozess endet. |
| `setup-code` | `0600` | Der Setup-Code für die Ersteinrichtung. Existiert nur, bis der erste Nutzer angelegt ist. |
| `pre-restore-<time>/` | `0700` | Von `postern-hub restore` hinterlassen: die Datenbank und die Blobs von vor der Wiederherstellung. Lösche es, sobald der wiederhergestellte Hub funktioniert. |
| `hub.key` | `0600` | Der Hauptschlüssel, **nur** wenn `POSTERN_KEY_FILE` nicht gesetzt ist. Jede Installationsmethode hier legt ihn woanders ab. |

Der Hub legt das Datenverzeichnis mit dem Modus `0700` an, falls es fehlt. `postern-hub doctor`
warnt, wenn andere Nutzer das Verzeichnis, die Datenbank oder die Schlüsseldatei lesen können.

## Backups

Jedes Backup ist ein Verzeichnis in `POSTERN_BACKUP_DIR` (Standard `<data dir>/backups`):

| Pfad | Was |
|---|---|
| `backup-YYYYMMDD-HHMMSS/` | Ein Backup (Zeit in UTC). Ein zweites Backup in derselben Sekunde bekommt `-2`, `-3`. |
| `backup-.../hub.db`, `backup-.../mail.db` | Kopien der Datenbanken (`0600`). `mail.db` bleibt verschlüsselt. |
| `backup-.../blobs/` | Die verschlüsselten Dateien, als Hardlinks auf die Originale angelegt, wenn das Dateisystem es erlaubt (ein Backup auf demselben Datenträger braucht dann wenig Platz). |
| `backup-.../manifest.json` | Format, Produkt, Version, Zeit, angewendete Migrationen, Anzahl und Größe der Blob-Dateien und ein Hinweis, dass der Schlüssel nicht enthalten ist. |
| `.backup-...partial/` | Ein Backup, das gerade geschrieben wird. Wird entfernt, wenn es fehlschlägt. |
| `pre-migrate-YYYYMMDD-HHMMSS.db` | Die Datenbank vor einer Schema-Migration, beim Start automatisch geschrieben (mit `...-mail.db` daneben, sobald es eine `mail.db` gibt). Stelle sie mit `postern-hub restore --from <file>` wieder her. |

Geplante Backups behalten die neuesten `POSTERN_BACKUP_KEEP` (Standard 7) Verzeichnisse
`backup-*`. Dateien `pre-migrate-*.db` werden nie gelöscht. Siehe [Backups](../admin/backups.md).

::: os docker
Backups liegen im Daten-Volume unter `/data/backups`. So kopierst du eins aus dem Container:

```sh
cd ~/postern && docker compose cp hub:/data/backups/backup-20261205-030000 ./backup-20261205-030000
```
:::
::: os debian fedora raspi
Backups liegen in `/var/lib/postern/backups`. Ein `POSTERN_BACKUP_DIR` außerhalb von
`/var/lib/postern` muss für `postern` beschreibbar und in der Unit mit `ReadWritePaths=` aufgeführt
sein.
:::
::: os windows
Backups liegen in `C:\ProgramData\Postern\Hub\data\backups`. Ein `POSTERN_BACKUP_DIR` an einem
anderen Ort muss für `NT SERVICE\PosternHub` beschreibbar sein:

```powershell
icacls D:\PosternBackups /grant "NT SERVICE\PosternHub:(OI)(CI)M"
```
:::
::: os desktop
Backups liegen in `hub-data/backups/` im Datenordner der App.
:::

## Hauptschlüssel

Die Datei mit dem Hauptschlüssel entschlüsselt alles im Datenverzeichnis und in jedem Backup. Sie
ist nie Teil eines Backups. Bewahre eine Kopie an einem anderen Ort auf. Siehe
[Verschlüsselung](../security/encryption.md).

::: os docker
`/key/hub.key` im Container, gespeichert im Volume `postern_postern-key`
(`POSTERN_KEY_VOLUME`). Modus `0600`, Besitzer UID `10001`. So kopierst du sie heraus:

```sh
cd ~/postern && docker compose cp hub:/key/hub.key ./hub.key
```
:::
::: os debian fedora raspi
`/var/lib/postern-key/hub.key`, in einem eigenen Verzeichnis (`postern:postern`, `0700`), das
systemd anlegt, damit sich mit einer Kopie des Datenverzeichnisses allein nichts entschlüsseln
lässt. Dateimodus `0600`.
:::
::: os windows
`C:\ProgramData\Postern\Hub\key\hub.key`, in einem eigenen Ordner, den nur SYSTEM, Administratoren
und `NT SERVICE\PosternHub` öffnen können, damit sich mit einer Kopie des Datenordners allein
nichts entschlüsseln lässt. So kopierst du sie, in PowerShell als Administrator:

```powershell
Copy-Item C:\ProgramData\Postern\Hub\key\hub.key $HOME\Desktop\hub.key
```
:::
::: os desktop
`hub-key/hub.key` im Datenordner der App, Modus `0600`, in einem eigenen Ordner (Modus `0700`).
:::

Dateien neben dem Schlüssel:

| Datei | Hinterlassen von |
|---|---|
| `hub.key.tmp` | Dem Schreiben einer Schlüsseldatei (wird in `hub.key` umbenannt, wenn sie fertig ist). |
| `hub.key.bak` | `postern-hub rotate-key`: der alte Schlüssel. Ältere Backups brauchen ihn. |
| `hub.key.new` | `postern-hub rotate-key`, wenn es mittendrin fehlschlägt. Behalte sie: Der Fehler sagt, ob die Datenbank sie braucht. |
| `hub.key.bak-YYYYMMDD-HHMMSS` | `postern-hub keygen --force`: der überschriebene Schlüssel. |

Eine normale Schlüsseldatei beginnt mit `mailclient-hub-key-v1:`, eine versiegelte (mit einer
Passphrase geschützte) mit `mailclient-hub-sealed-key-v1:`. Das Präfix hat seinen alten Namen
behalten.

## Logs

::: os docker
Der Hub schreibt sein Log auf die Standardfehlerausgabe, die Docker einsammelt:
`docker compose logs -f hub`.
:::
::: os debian fedora raspi
Der Hub schreibt sein Log auf die Standardfehlerausgabe, die das Journal einsammelt:
`sudo journalctl -u postern-hub -f`.
:::
::: os windows
Der Dienst schreibt sein Log nach `C:\ProgramData\Postern\Hub\logs\hub.log` (`POSTERN_LOG_FILE`).
Überschreitet die Datei 20 MB, wird sie nach `hub.log.1` verschoben (die neueste, 3 bleiben
erhalten). Der Update-Dienst schreibt nach `update.log`, und alles, was ein Absturz ausgibt, landet
in `hub-crash.log` oder `update-crash.log` im selben Ordner. Das Log verfolgst du mit
`Get-Content C:\ProgramData\Postern\Hub\logs\hub.log -Wait -Tail 50`.
:::
::: os desktop
Der integrierte Hub schreibt sein Log nach `logs/hub.log` im Datenordner der App.
:::

Siehe [Logs](../admin/logs.md).

## Datenordner der Desktop-App

Die Linux-App hält alles in einem Ordner, `~/.config/Postern`. Die Mac-App hält ihre E-Mails in
`~/Library/Application Support/Postern/engine` und ihre Anmeldung im Schlüsselbund „Anmeldung".
Die Windows-App hält alles in `%LOCALAPPDATA%\Postern` (siehe
[Desktop-Apps](../apps/desktop.md)). Der Rest dieses Abschnitts handelt von der Linux-App.

Eine Installation aus der Zeit vor der Umbenennung verwendet weiter ihren Ordner `MailClient`, bis
ein Ordner `Postern` existiert.

| Pfad | Modus | Was |
|---|---|---|
| `desktop.json` | `0600` | Die eigenen Einstellungen der App: der Hub, den du verwendest, und die letzten Hubs, der Modus, Fensterpositionen, die letzte Ansicht, die gemerkten lokalen Ports und die Optionen der App. |
| `hub-tokens.json` | nur Besitzer | Gerätetokens für den Direktmodus (und Cloudflare-Access-Header), eins pro Hub, mit dem Schlüsselbund des Systems verschlüsselt (macOS-Schlüsselbund, Windows DPAPI, Linux Secret Service oder KWallet). Ohne Schlüsselbund bleibt das Token nur im Arbeitsspeicher, und du meldest dich nach einem Neustart neu an. |
| `engine/<hub>/` | `0700` | Die Daten der Mail-Engine für einen Hub (`<host>[-port]-<hash>`): `engine.db`, `engine.key`, `engine.lock` und `blobs/`. Das sind die E-Mails, die auf diesem Computer liegen. Wird gelöscht, wenn der Hub das Gerät abmeldet. |
| `hub-data/` | `0700` | Das Datenverzeichnis des integrierten Hubs (siehe [Datenverzeichnis](#datenverzeichnis)). |
| `hub-key/hub.key` | `0600` | Der Hauptschlüssel des integrierten Hubs. |
| `logs/desktop.log` | `0600` | Das eigene Log der App. Wird nach `desktop.log.1` verschoben, wenn es 5 MB überschreitet. |
| `logs/mail.log` | `0600` | Das Log der Mail-Engine. Wird nach `mail.log.1` verschoben, wenn es 10 MB überschreitet. |
| `logs/hub.log` | `0600` | Das Log des integrierten Hubs. Wird nach `hub.log.1` verschoben, wenn es 10 MB überschreitet. |

Electron legt in diesem Ordner auch seine eigenen Caches und den Browser-Speicher ab. Anhänge, die
du öffnest, werden in `Postern Attachments` im temporären Ordner des Systems gespeichert.
