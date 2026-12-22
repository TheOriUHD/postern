---
description: Anweisungen für KI-Agenten, die einen Postern-Hub installieren, konfigurieren oder reparieren - die Fakten, Pfade, Befehle, Prüfungen und Regeln und wo die Markdown-Dokumentation liegt.
sidebar: Für KI-Agenten
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Für KI-Agenten

Diese Seite ist für KI-Coding-Agenten mit Shell-Zugriff geschrieben, die für eine Person einen
Postern-Hub einrichten oder betreuen. Sie ist die kurze, genaue Fassung der Dokumentation:
Fakten, Befehle, Prüfungen und Regeln. Menschen können sie auch lesen. Einen fertigen Prompt
findest du unter [Einrichten mit einem KI-Agenten](setup-with-ai.md).

## Diese Dokumentation lesen

- Jede Seite ist reines Markdown unter ihrer Adresse mit `.md` statt des abschließenden
  Schrägstrichs: `https://docs.posternmail.app/setup.md`. Bereichsseiten gibt es auch unter
  `.../index.md` (zum Beispiel `/docs/reach/index.md`).
- `https://docs.posternmail.app/llms.txt` listet jede Seite mit einer einzeiligen Beschreibung
  in Lesereihenfolge auf. `https://docs.posternmail.app/llms-full.txt` enthält alle Seiten in
  einer Datei.
- Im Markdown beginnt eine Zeile wie `**Debian and Ubuntu, Fedora and RHEL and Raspberry Pi OS:**`
  die Anweisungen für diese Installationswege. Folge nur denen für den Weg, der gerade im
  Einsatz ist.
- Die Dokumentation wird aus dem Ordner `docs/` von https://github.com/TheOriUHD/postern gebaut.
  Wenn Dokumentation und Code sich widersprechen, hat der Code recht; sag es der Person.

## Fakten

| | |
|---|---|
| Was Postern ist | Ein selbst gehostetes Mailprogramm: der Hub (ein Go-Binary, `postern-hub`) plus Apps für Web, Mac, Windows, Linux, iOS und Android. Kein Mailserver: Es verbindet sich mit bestehenden Postfächern über IMAP/SMTP, die Gmail-API, Microsoft Graph oder JMAP. |
| Status | Beta (0.10.x). Releases sind veröffentlicht: der Installer `https://updates.posternmail.app/install` (Docker oder systemd, prüft die Ed25519-Signatur) und `https://updates.posternmail.app/install.ps1` für einen Windows-Dienst, das Image `ghcr.io/theoriuhd/postern-hub`, `.deb`/`.rpm` und Archive auf [GitHub Releases](https://github.com/TheOriUHD/postern/releases). Der Hub aktualisiert sich selbst, wenn er mit dem Installer oder mit dem Compose-Dienst `updater` installiert wurde. Desktop-Apps: [Download-Seite](https://posternmail.app/download/). iPhone, iPad, Apple Watch: App Store (die Mac-App gibt es dort auch). Android: experimentell, aus dem Quellcode bauen. |
| Installation | `curl -fsSLo install.sh https://updates.posternmail.app/install`, lesen, dann `sudo sh install.sh` (Assistent) oder `sudo sh install.sh --docker\|--native --access lan\|domain\|proxy\|tailscale\|cloudflare [--domain NAME] --yes`. Log: `/var/log/postern-install.log`; Antworten: `/etc/postern/install.conf`. `--update`, `--uninstall` (behält Daten). |
| Push-Relay | Offiziell: `POSTERN_RELAY_URL=https://relay.posternmail.app` (nur App-Store-Apps, kein Android). |
| Serverplattform | Linux, amd64 oder arm64. systemd für die Binary-Installation; Docker Engine 23+ mit Compose für den Container. Windows Server 2019 oder neuer oder Windows 10 (1809+) oder 11, x64 oder ARM64, als Windows-Dienst ([Einrichtung unter Windows](setup-windows.md)). |
| Build-Tools | Nur zum Bauen aus dem Quellcode: Go 1.27+ (`hub/go.mod`), Node.js 24+, pnpm 11 über `corepack enable` (`package.json`). Der Installer braucht nichts davon. |
| Standard-Lauschadresse | `127.0.0.1:8080`. Niemals unverschlüsseltes HTTP öffentlich zugänglich machen. |
| Health-Check | `curl -fsS http://127.0.0.1:8080/api/v1/info` liefert JSON; `"setupRequired":true`, bis das Admin-Konto existiert. |
| Konfiguration | Umgebungsvariablen `POSTERN_*` ([Konfiguration](configuration.md)). Die alten Namen `MC_*` werden weiter gelesen. |
| Erster Admin | Wird in der Einrichtung im Browser erstellt, geschützt durch einen einmaligen Einrichtungscode (`postern-hub setup-code`). |
| Geheimnisse | Die Master-Key-Datei, der Einrichtungscode, `POSTERN_*_SECRET`-Werte, `POSTERN_KEY_PASSPHRASE`, Postfach-Passwörter und Tokens. |

## Pfade und Befehle für den verwendeten Weg

::: os docker
| | |
|---|---|
| Compose-Projekt | `/opt/postern` (Standard des Installers, `--dir`) mit `compose.yaml` und `.env`; ein selbst gebautes Projekt liegt dort, wo seine `compose.yaml` liegt |
| Image | `ghcr.io/theoriuhd/postern-hub`, Tag aus `POSTERN_VERSION` in `.env`; der Dienst `updater` aktualisiert nur den Tag `latest` |
| Variablen | `.env` für `POSTERN_PUBLIC_URL`, `POSTERN_TRUST_PROXY`, `POSTERN_RELAY_URL`, `POSTERN_LOG_FORMAT`, `POSTERN_BIND`, `POSTERN_DOMAIN`, `POSTERN_VERSION`, `TZ`; alles andere in `compose.override.yaml` daneben, unter `services: hub: environment:` |
| Daten, Schlüssel | Volumes `postern_postern-data` (`/data`) und `postern_postern-key` (`/key/hub.key`) |
| Einen Befehl ausführen | `cd /opt/postern && sudo docker compose exec hub postern-hub <command>` (`docker compose run --rm hub <command>`, solange er gestoppt ist) |
| Änderungen anwenden | `sudo docker compose up -d` |
| Logs | `sudo docker compose logs -f hub` |
| Upgrade | automatisch (Einstellungen › Admin › Updates); von Hand: `curl -fsSL https://updates.posternmail.app/install \| sudo sh -s -- --update` oder `docker compose pull && docker compose up -d` |
:::
::: os debian fedora raspi
| | |
|---|---|
| Binary | `/usr/local/bin/postern-hub` (Installer); `/usr/bin/postern-hub` aus dem `.deb`/`.rpm` |
| Dienst | `/etc/systemd/system/postern-hub.service` (Installer, mit den Selbstupdate-Units aus `deploy/systemd/`) |
| Variablen | `/etc/postern/hub.env`, root:postern, Modus 0640, eine `KEY=value` pro Zeile, keine Inline-Kommentare |
| Daten, Schlüssel | `/var/lib/postern`, `/var/lib/postern-key/hub.key` (Nutzer `postern`, Modus 0700) |
| Einen Befehl ausführen | `sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec /usr/local/bin/postern-hub <command>'` |
| Änderungen anwenden | `sudo systemctl restart postern-hub` |
| Logs | `sudo journalctl -u postern-hub -f` |
| Upgrade | automatisch (Einstellungen › Admin › Updates); von Hand: `curl -fsSL https://updates.posternmail.app/install \| sudo sh -s -- --update`. Bei einer Installation per `.deb`/`.rpm`: das neue Paket installieren. |
:::
::: os windows
| | |
|---|---|
| Installation | In PowerShell als Administrator: `irm https://updates.posternmail.app/install.ps1 -OutFile install.ps1`, lesen, dann `.\install.ps1` (Assistent) oder `.\install.ps1 -Yes -Access lan\|domain\|proxy\|tailscale\|cloudflare [-Domain NAME]`. Parameter: [Einrichtung unter Windows](setup-windows.md#installation-ohne-rückfragen) |
| Binary | `C:\Program Files\Postern Hub\postern-hub.exe` |
| Dienste | `PosternHub` (der Hub, Konto `NT SERVICE\PosternHub`) und `PosternHubUpdate` (der Update-Helfer, LocalSystem, startet nur, um ein Update zu installieren) |
| Variablen | `C:\ProgramData\Postern\Hub\hub.env`, eine `KEY=value` pro Zeile, keine Inline-Kommentare; nur SYSTEM, Administratoren und das Konto des Hubs können den Ordner öffnen |
| Daten, Schlüssel | `C:\ProgramData\Postern\Hub\data`, `C:\ProgramData\Postern\Hub\key\hub.key` |
| Einen Befehl ausführen | In PowerShell als Administrator: `& "C:\Program Files\Postern Hub\postern-hub.exe" <command>` (liest `hub.env` selbst) |
| Änderungen anwenden | `Restart-Service PosternHub` |
| Logs | `Get-Content C:\ProgramData\Postern\Hub\logs\hub.log -Wait -Tail 50` (rotiert bei 20 MB; der Update-Helfer schreibt `update.log`, ein Absturz beim Start `hub-crash.log`) |
| Upgrade | automatisch (Einstellungen › Admin › Updates); von Hand: `& ([scriptblock]::Create((irm https://updates.posternmail.app/install.ps1))) -Update` |
:::
::: os desktop
| | |
|---|---|
| Was es ist | Die Funktion **Kein Server? Hub auf diesem Computer starten** der Linux-App. Läuft nur, solange die App geöffnet ist, und nur auf `127.0.0.1`. Die Mac- und Windows-Apps haben keinen eingebauten Hub. |
| Installation | Das `.deb` oder AppImage von https://posternmail.app/download/ (es enthält den Hub). |
| Daten, Schlüssel | `hub-data/` und `hub-key/hub.key` in `~/.config/Postern` |
| Logs | `logs/hub.log` in `~/.config/Postern` |
| Konfiguration | Keine; die App verwaltet den Hub. Andere Geräte können ihn nicht erreichen. |
:::

## Schritte für einen neuen Hub

1. Frag die Person: Ist das der richtige Rechner, wie erreichen Geräte den Hub (Tailscale, eine
   Domain mit Reverse-Proxy, Cloudflare Tunnel, nur LAN) und welche Postfächer will sie
   verbinden.
2. Folge der [Einrichtung](setup.md): Lade den Installer herunter, zeig ihn der Person, führe
   ihn aus (mit den Optionen für ihre Antworten und `--yes` oder interaktiv). Führe jede
   **Prüfung** aus und halte bei der ersten an, die fehlschlägt.
3. Richte den Zugang mit der passenden Seite unter [Den Hub erreichen](reach.md) ein. Setze
   `POSTERN_PUBLIC_URL` auf genau die Adresse, die die Person eintippen wird, ohne
   abschließenden Schrägstrich. Setze `POSTERN_TRUST_PROXY=true` nur, wenn ein Proxy (Caddy,
   nginx, Traefik, `tailscale serve`, `cloudflared`) der einzige Weg hinein ist.
4. Führe `postern-hub doctor` aus (wie, steht oben) und behebe, was es meldet.
5. Übergib: die Adresse, wie man an den Einrichtungscode kommt, die Erinnerung, den Master-Key
   zu sichern, und die nächsten Schritte (Passkey oder Bestätigung in zwei Schritten,
   Postfächer, das Smartphone verbinden).

## Regeln

Immer:

- jeden Download vor dem Entpacken oder Ausführen gegen seine veröffentlichte Prüfsumme oder
  Signatur prüfen (der Installer prüft die Signatur des Hubs selbst);
- den Hub hinter HTTPS (Tailscale, einem Reverse-Proxy oder Cloudflare) auf `127.0.0.1` halten,
  außer die Person hat nur LAN gewählt;
- die Master-Key-Datei außerhalb des Datenordners halten und der Person sagen, dass sie sie
  getrennt sichern soll;
- `sudo` nur für Schritte verwenden, die root brauchen (Dateien installieren, den Dienst
  verwalten);
- der Person zeigen, was du in `/etc/postern/hub.env`, `.env`, `compose.override.yaml` oder,
  unter Windows, `C:\ProgramData\Postern\Hub\hub.env` ändern willst, bevor du es änderst.

Niemals:

- Port 8080 (oder `POSTERN_LISTEN`/`POSTERN_BIND`) auf einer öffentlichen Adresse veröffentlichen,
  am Router weiterleiten oder `tailscale funnel` einschalten, außer die Person verlangt es und
  versteht es;
- ein Geheimnis aus der Liste oben ausgeben, in den Chat einfügen, protokollieren oder
  committen; verweise stattdessen mit dem Pfad auf die Dateien;
- TLS- oder Prüfsummenprüfung überspringen, ein ungelesenes Skript in eine Shell pipen oder
  Toolchains aus inoffiziellen Quellen installieren;
- `POSTERN_DEV` setzen, `postern-hub keygen --force` oder `rotate-key` ungefragt ausführen oder
  den Datenordner, den Schlüsselordner oder die Docker-Volumes löschen;
- das Admin-Konto erstellen, Passwörter wählen oder Postfach-Passwörter, App-Passwörter oder
  OAuth-Client-Geheimnisse für die Person verwalten;
- SELinux, AppArmor oder die Firewall abschalten, um etwas zum Laufen zu bringen.

## Einen laufenden Hub prüfen

::: os docker
```sh
cd /opt/postern
sudo docker compose ps
curl -fsS http://127.0.0.1:8080/api/v1/info
sudo docker compose exec hub postern-hub doctor
```
:::
::: os debian fedora raspi
```sh
systemctl is-active postern-hub
curl -fsS http://127.0.0.1:8080/api/v1/info
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec /usr/local/bin/postern-hub doctor'
```
:::
::: os windows
```powershell
Get-Service PosternHub
curl.exe -fsS http://127.0.0.1:8080/api/v1/info
& "C:\Program Files\Postern Hub\postern-hub.exe" doctor
```
:::
::: os desktop
Öffne die App; sie meldet Probleme mit dem eingebauten Hub selbst. `logs/hub.log` im
Datenordner der App enthält die Details.
:::

Öffne von einem anderen Gerät aus `POSTERN_PUBLIC_URL` in einem Browser: Die Einrichtungsseite
oder die Anmeldeseite muss über HTTPS ohne Zertifikatswarnung laden (außer die Person hat nur
LAN gewählt).

## Wo du bei einem Fehler nachsiehst

| Problem | Seite |
|---|---|
| Fehlermeldungen, nach Symptom | [Fehlerbehebung](troubleshooting.md) |
| Was `doctor` meldet | [Doctor](admin/doctor.md) |
| Eine Variable oder ihr Standardwert | [Konfiguration](configuration.md) |
| Ein Befehl oder eine Option | [Befehlszeile](reference/cli.md) |
| Dateien, Ports, Eigentümer | [Ports und Pfade](reference/ports-and-paths.md) |
| Proxy, HTTPS, Tailscale, Cloudflare | [Den Hub erreichen](reach.md) |
