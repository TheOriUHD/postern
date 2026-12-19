# Den Hub selbst hosten

Diese Anleitung ist umgezogen. Die Dokumentation ist jetzt in kürzere Seiten aufgeteilt,
veröffentlicht unter <https://docs.posternmail.app/> und in diesem Ordner gepflegt. Beginne mit
der [Einrichtung](setup.md).

Die Abschnitte unten zeigen, wo jeder Teil der alten Anleitung jetzt steht, damit ältere Links
weiter funktionieren.

## Voraussetzungen

[Voraussetzungen](requirements.md): Hardware, Betriebssysteme und Netzwerk.

## Installation

[Einrichtung](setup.md): Ein Befehl installiert den Hub auf Debian, Ubuntu, Raspberry Pi OS,
Fedora oder RHEL, in Docker oder als systemd-Dienst:

```sh
curl -fsSL https://updates.posternmail.app/install | sudo sh
```

Als root angemeldet, zum Beispiel in einem Proxmox-Container ohne `sudo`? Lass `sudo` weg.

Unter Windows Server oder Windows 10 und 11, in PowerShell als Administrator
([Einrichtung unter Windows](setup-windows.md)):

```powershell
irm https://updates.posternmail.app/install.ps1 | iex
```

Die Installer sind [deploy/install.sh](../../deploy/install.sh) und
[deploy/install.ps1](../../deploy/install.ps1). Das Bauen aus dem Quellcode steht unter [Bauen
aus dem Quellcode und Entwicklung](development.md).

## Erster Start

[Einrichtung, Schritt 5](setup.md#5-admin-konto-erstellen) und
[Schritt 6](setup.md#6-master-key-sichern).

## Den Hub erreichen

[Den Hub erreichen](reach.md): Tailscale, ein Reverse-Proxy, Cloudflare Tunnel oder nur LAN.

## HTTPS und Passkeys

[HTTPS und Passkeys](reach/https.md).

## Nutzer und Einladungen

[Nutzer und Einladungen](admin/users.md).

## Backups und Wiederherstellung

[Backups und Wiederherstellung](admin/backups.md).

## Upgrades

[Updates](updates.md) (automatisch) und [Upgrades](admin/upgrades.md) (von Hand).

## `doctor`

[Doctor](admin/doctor.md).

## Fehlerbehebung

[Fehlerbehebung](troubleshooting.md).
