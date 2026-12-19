---
description: Installiere einen Postern-Hub unter Windows Server oder Windows 10 und 11 mit einem PowerShell-Befehl, als Windows-Dienst, der mit dem Rechner startet und sich selbst aktualisiert.
sidebar: Einrichtung unter Windows
---

# Einrichtung unter Windows

Der Hub läuft auch unter Windows, als Windows-Dienst: Er startet mit dem Rechner, läuft ohne
angemeldeten Nutzer und aktualisiert sich selbst. Diese Seite behandelt, was anders ist als in
der [Einrichtung](setup.md). Dein Konto erstellen, Postfächer hinzufügen und Apps installieren
funktioniert genauso; die Schritte 5 bis 8 der Anleitung gelten unverändert.

## Was du brauchst

| | |
|---|---|
| **Windows** | Windows Server 2019, 2022 oder 2025 (Standard oder Datacenter, mit oder ohne Desktopdarstellung) oder Windows 10 (1809 oder neuer) oder 11. 64-Bit-Intel oder -AMD (x64) oder ARM64. |
| **PowerShell** | Windows PowerShell 5.1, die jedes unterstützte Windows hat, oder PowerShell 7. |
| **Ein Administrator** | Der Installer erstellt Dienste und setzt Ordnerberechtigungen, deshalb läuft er in PowerShell **als Administrator**. |
| **Arbeitsspeicher und Speicherplatz** | Wie unter Linux: 1 GB Arbeitsspeicher und ein paar GB freier Speicherplatz. Siehe [Voraussetzungen](requirements.md). |
| **Immer an** | Schalte den Ruhezustand auf einem PC oder Laptop aus. Ein Server passt so, wie er ist. |

## 1. PowerShell als Administrator öffnen

Klicke auf dem Rechner mit der rechten Maustaste auf **Start** und wähle **Terminal (Administrator)**
oder **Windows PowerShell (Administrator)**. Unter Server Core bist du schon in einer Konsole;
führe `powershell` aus, wenn sie `cmd` zeigt. Über das Netzwerk funktionieren auch
Remotedesktop oder `ssh` mit einem Administratorkonto.

## 2. Den Installer ausführen

```powershell
irm https://updates.posternmail.app/install.ps1 | iex
```

Er stellt dieselben Fragen wie unter Linux, eine pro Bildschirm: **Machine**, **Access**,
**Options** und **Review**. Nichts ändert sich, bis du die Zusammenfassung bestätigst. Der Hub
läuft hier immer als Windows-Dienst; Docker wird nicht verwendet.

> **Erst lesen:** Lade das Skript mit
> `irm https://updates.posternmail.app/install.ps1 -OutFile install.ps1` herunter, lies es und
> führe dann `.\install.ps1` aus (wenn PowerShell sich weigert, Skripte auszuführen:
> `powershell -ExecutionPolicy Bypass -File .\install.ps1`).

## 3. Fragen beantworten

**Wie erreichen du und deine Geräte den Hub?** Dieselben fünf Auswahlmöglichkeiten wie unter
Linux:

| Auswahl | Unter Windows |
|---|---|
| **This machine's address on your network** | Öffnet den Port des Hubs in der Windows-Firewall für private und Domänennetzwerke (nicht für öffentliche). |
| **A domain with HTTPS** | Installiert [Caddy](https://caddyserver.com) als Windows-Dienst, der das Zertifikat holt, und öffnet die Ports 80 und 443. |
| **Behind your own reverse proxy** | Der Hub lauscht auf 127.0.0.1 oder, wenn der Proxy auf einem anderen Rechner läuft, im Netzwerk mit einer Firewallregel (IIS mit Application Request Routing, nginx, Caddy …). |
| **Only on Tailscale** | Installiert Tailscale für Windows, falls es fehlt, und stellt den Hub mit HTTPS in deinem Tailnet bereit. |
| **Cloudflare Tunnel** | Installiert cloudflared als Windows-Dienst mit dem Token deines Tunnels, sofern es nicht schon läuft. |

[Den Hub erreichen](reach.md) erklärt jeden Weg. Optionen und Zusammenfassung sind dieselben wie
in der [Einrichtung](setup.md#optionen-und-zusammenfassung).

Wenn alles fertig ist, gibt der Installer die Adresse zum Öffnen und den Einrichtungscode aus,
wie unter Linux. Mach weiter mit [Schritt 4 der Einrichtung](setup.md#4-adresse-öffnen).

## Wo was liegt

| Was | Wo |
|---|---|
| Programm | `C:\Program Files\Postern Hub\postern-hub.exe` |
| Einstellungen | `C:\ProgramData\Postern\Hub\hub.env` (die Variablen aus [Konfiguration](configuration.md), eine `NAME=value` pro Zeile) |
| Daten und Backups | `C:\ProgramData\Postern\Hub\data` |
| Master-Key | `C:\ProgramData\Postern\Hub\key\hub.key` |
| Logs | `C:\ProgramData\Postern\Hub\logs\hub.log` (Updates: `update.log`; ein Absturz: `hub-crash.log`). Jedes Log beginnt bei 20 MB neu und behält die letzten 3. |
| Dienste | **Postern Hub** (`PosternHub`) und **Postern Hub updates** (`PosternHubUpdate`, startet nur, um ein Update zu installieren); bei einer Domain auch Caddy (`PosternCaddy`) |
| Caddy (nur Domain) | `C:\ProgramData\Postern\Caddy` |
| Firewallregeln | `PosternHub-TCP-<port>` für den Port des Hubs; bei einer Domain die Regeln für die Ports 80 und 443 |
| Das Log des Installers | `C:\ProgramData\Postern\Hub\install.log` |

Der Hub läuft unter einem eigenen Dienstkonto, `NT SERVICE\PosternHub`. Es hat kein Passwort,
und es kann seine Einstellungen lesen sowie seine Daten, den Schlüssel und die Logs schreiben,
sonst nichts. Nur SYSTEM, Administratoren und dieses Konto können `C:\ProgramData\Postern\Hub`
öffnen, sodass andere Personen, die sich am Rechner anmelden, deine Mails und den Schlüssel
nicht lesen können.

Starte den Hub nach dem Ändern von `hub.env` neu:

```powershell
Restart-Service PosternHub
```

## Die Befehle unter Windows

Führe diese in PowerShell als Administrator aus. Sie lesen `hub.env` selbst und funktionieren
daher mit dem installierten Hub:

| Aufgabe | Befehl |
|---|---|
| Den Einrichtungscode anzeigen | `& "C:\Program Files\Postern Hub\postern-hub.exe" setup-code` |
| Den Hub prüfen | `& "C:\Program Files\Postern Hub\postern-hub.exe" doctor` |
| Das Log verfolgen | `Get-Content C:\ProgramData\Postern\Hub\logs\hub.log -Wait -Tail 50` |
| Den Master-Key auf deinen Desktop kopieren | `Copy-Item C:\ProgramData\Postern\Hub\key\hub.key $HOME\Desktop\hub.key` |
| Jetzt ein Backup erstellen | `& "C:\Program Files\Postern Hub\postern-hub.exe" backup` |

Kopiere den Master-Key vom Rechner weg, wie [Schritt 6 der Einrichtung](setup.md#6-master-key-sichern)
es sagt, und lösche dann die Kopie auf dem Desktop.

## Updates

Der Hub aktualisiert sich selbst, wie unter Linux: Er sucht alle 10 Minuten, prüft die Signatur,
wartet, bis keine Mail gesendet oder synchronisiert wird, und übergibt die neue Version dann an
den Dienst **Postern Hub updates**. Dieser Dienst prüft die Signatur noch einmal, tauscht das
Programm aus, startet den Hub neu und kehrt zur alten Version zurück, wenn die neue nicht
startet. **Einstellungen › Admin › Updates** in der Web-App (und **Hub-Verwaltung › Updates** in
der Mac-App) zeigt es und hat **Jetzt aktualisieren**.

Um sofort aus PowerShell zu aktualisieren (als Administrator):

```powershell
& ([scriptblock]::Create((irm https://updates.posternmail.app/install.ps1))) -Update
```

Startet die neue Version nicht, stellt der Installer die alte wieder her. Um selbst auf eine
ältere Version zurückzugehen, hänge `-Version X.Y.Z` an diesen Befehl an.

Um zu ändern, wie der Hub erreicht wird, seinen Port oder den Update-Kanal, führe den Installer
ohne Parameter noch einmal aus und wähle **Change how it is set up**. Deine Daten bleiben.

## Installation ohne Rückfragen

Der Installer nimmt dieselben Entscheidungen als Parameter. Führe ihn wie den Update-Befehl oben
aus, mit den Parametern am Ende:

```powershell
& ([scriptblock]::Create((irm https://updates.posternmail.app/install.ps1))) -Yes -Access lan
```

| Parameter | Bedeutung |
|---|---|
| `-Access lan\|domain\|proxy\|tailscale\|cloudflare` | Wie die Leute den Hub erreichen |
| `-Address HOST` | `lan`: die Adresse, die Geräte verwenden (Standard: die IP-Adresse dieses Rechners) |
| `-Domain NAME` | `domain`, `proxy`, `cloudflare`: der Hostname, zum Beispiel `mail.example.com` |
| `-Email ADDRESS` | `domain`: E-Mail-Adresse für Let's-Encrypt-Hinweise (optional) |
| `-ProxyElsewhere` | `proxy`: Der Proxy läuft auf einem anderen Rechner |
| `-TunnelToken TOKEN` | `cloudflare`: das Token des Tunnels (oder `POSTERN_TUNNEL_TOKEN`) |
| `-Port N` | Der Port des Hubs auf diesem Rechner (Standard 8080) |
| `-Channel stable\|beta` | Der Update-Kanal |
| `-Version X.Y.Z` | Diese Version statt der neuesten installieren |
| `-Yes` | Keine Fragen: Parameter und Standardwerte verwenden |
| `-Update` | Den installierten Hub jetzt aktualisieren |
| `-Uninstall` | Den Hub entfernen; deine Daten und Einstellungen bleiben |

## Den Hub entfernen

```powershell
& ([scriptblock]::Create((irm https://updates.posternmail.app/install.ps1))) -Uninstall
```

Das entfernt beide Dienste, die vom Installer erstellten Firewallregeln und das Programm. Deine
Daten, der Schlüssel und die Einstellungen bleiben in `C:\ProgramData\Postern\Hub`; der
Installer gibt aus, wie du sie ebenfalls löschst.

## Andere Wege

- **WSL oder eine Linux-VM:** Der Linux-Installer funktioniert auch in WSL 2 (Windows Server
  2022 und neuer, Windows 10 und 11) oder in einer Hyper-V-VM. Der Windows-Installer ist
  einfacher und braucht beides nicht.
- **Von Hand:** Jede Version hat `postern-hub_<version>_windows_<arch>.zip`. Entpackt läuft der
  Hub in einem Konsolenfenster (`postern-hub.exe serve`), startet aber nicht mit dem Rechner und
  aktualisiert sich nicht selbst. Nimm für einen Hub, auf den sich andere Geräte verlassen, den
  Installer.
