---
description: Was du brauchst, um einen Postern-Hub und die Apps zu betreiben: den Rechner, sein System, Arbeitsspeicher, Speicherplatz, Netzwerk und Uhrzeit, deine Postfächer und die Apps.
---

# Voraussetzungen

Das brauchst du vor der [Einrichtung](setup.md). Kurz gesagt: einen 64-Bit-Linux- oder
Windows-Rechner, der durchläuft, und einen Weg, wie deine Geräte ihn erreichen.

## Der Rechner für den Hub

| | |
|---|---|
| **System** | 64-Bit-Linux auf amd64 (x86-64) oder arm64 (aarch64). Der Installer unterstützt Debian 12 oder neuer, Ubuntu 22.04 oder neuer, Raspberry Pi OS (64 Bit), Fedora 40 oder neuer sowie RHEL, Rocky Linux und AlmaLinux 9 oder neuer. Andere Linux-Systeme funktionieren mit Docker. Oder Windows: Windows Server 2019, 2022 oder 2025 oder Windows 10 (1809 oder neuer) oder 11, auf x64 oder ARM64, mit [eigenem Installer](setup-windows.md). 32-Bit-Systeme werden nicht unterstützt. |
| **Docker oder ein Dienst** | Unter Linux führt der Installer den Hub in Docker aus (und installiert Docker bei Bedarf) oder als systemd-Dienst. Docker braucht Docker Engine 23 oder neuer mit dem Compose-Plugin. Unter Windows läuft der Hub als Windows-Dienst. |
| **Arbeitsspeicher** | 1 GB reichen für einen Haushalt. Bei weniger Speicher wähle den nativen Dienst statt Docker. Das Ziel sind etwa 5 Personen und 20 Postfächer bei rund 150 MB für den Hub selbst; das ist ein Ziel, keine Messung. |
| **Speicherplatz** | Für die meisten reichen ein paar GB. Der Hub hält eine Kopie deiner Mails (Inhalte der letzten 30 Tage werden vorab geladen, ältere bei Bedarf) und seine täglichen Backups. Nimm lieber eine SSD als eine SD-Karte: Der Hub schreibt oft in seine Datenbank. |
| **Netzwerk** | Ausgehende Verbindungen zu deinen Mail-Anbietern (IMAP, SMTP, HTTPS) und zum Download-Server von Postern für Updates. Für Mail ist kein eingehender Port nötig, der Hub funktioniert also hinter einem Heimrouter und hinter CGNAT. |
| **Uhrzeit** | Genaue Zeit (NTP, auf jedem unterstützten System standardmäßig an). Zwei-Faktor-Codes, Zertifikate und Zeitpläne hängen davon ab. |
| **Immer an** | Regeln, Zurückstellen, Nachfassen, geplante Sendungen und Push-Benachrichtigungen funktionieren nur, solange der Hub läuft. |

Gute Rechner: ein Raspberry Pi 4 oder 5, ein alter PC oder Laptop, ein NAS mit Docker, ein
kleiner VPS oder ein Windows-Server, den du ohnehin betreibst. Ein Mac wird als Server nicht
unterstützt: Er geht in den Ruhezustand, und Docker Desktop braucht einen angemeldeten Nutzer.

## Den Hub erreichen

Deine Geräte brauchen einen Weg zum Hub. Der Installer richtet einen dieser Wege ein:

| Weg | Du brauchst |
|---|---|
| **Die Adresse dieses Rechners in deinem Netzwerk** | Nichts. Nur HTTP ohne Verschlüsselung, daher keine Passkeys und keine Anmeldung mit Google; Smartphones nur zu Hause. |
| **Eine Domain mit HTTPS (Caddy)** | Eine Domain, die auf den Rechner zeigt, und offene Ports 80 und 443. |
| **Hinter deinem eigenen Reverse-Proxy** | Deinen Proxy (nginx, Caddy, Traefik, ...) und eine Domain. |
| **Nur über Tailscale** | Ein kostenloses Tailscale-Konto und Tailscale auf jedem Gerät, das Postern nutzt. |
| **Cloudflare Tunnel** | Eine Domain bei Cloudflare. Cloudflare kann den Datenverkehr mitlesen. |

Passkeys, die Anmeldung mit Google für Gmail, die Browser-Anmeldung bei Microsoft und
Browser-Benachrichtigungen brauchen HTTPS. Details zu jedem Weg findest du unter [Den Hub
erreichen](reach.md).

## Postfächer

Jedes Postfach, das du über IMAP und SMTP erreichst, funktioniert, dazu Gmail und Microsoft 365
über ihre APIs und Fastmail über JMAP. Manche Anbieter brauchen Vorbereitung:

| Anbieter | Du brauchst |
|---|---|
| Gmail, Google Workspace | Die Bestätigung in zwei Schritten und ein App-Passwort, oder einen eigenen OAuth-Client in Google Cloud |
| Microsoft 365, Outlook.com | Eine eigene App-Registrierung in Microsoft Entra (kostenlos) |
| iCloud, Yahoo, AOL | Zwei-Faktor-Authentifizierung und ein App-spezifisches Passwort |
| Fastmail | Ein API-Token oder ein App-Passwort |

Details pro Anbieter: [Postfächer verbinden](providers.md).

## Die Apps

| App | Braucht |
|---|---|
| Web | Einen aktuellen Browser. Dein Hub liefert die App aus. |
| Mac | macOS 15 oder neuer, Apple Silicon oder Intel. Von der Download-Seite oder aus dem [Mac App Store](https://apps.apple.com/app/id6843372124). |
| Windows | Windows 10 (Version 1809 oder neuer) oder 11, x64 oder ARM64. |
| Linux | Ein `.deb` für Debian und Ubuntu oder ein AppImage für jede Distribution, x86-64 oder ARM64. |
| iPhone, iPad | iOS oder iPadOS 26 oder neuer. [Im App Store](https://apps.apple.com/app/id6843372124). |
| Apple Watch | watchOS 11 oder neuer. Kommt mit der iPhone-App. |
| Android | Experimentell. Aus dem Quellcode gebaut; es gibt keinen Store-Eintrag. |

Downloads für Mac, Windows und Linux findest du auf [der Download-Seite](https://posternmail.app/download/).
Siehe [Apps](apps.md).

## Push-Mitteilungen auf Smartphones

Optional. Smartphones bekommen Mitteilungen über ein Push-Relay, das die Push-Zugangsdaten von
Apple und Google für den App-Build hält. Das offizielle Relay (`https://relay.posternmail.app`)
bedient die App-Store- und TestFlight-App auf Apple-Geräten; für eine selbst gebaute App oder
für Android betreibst du ein eigenes, wofür du einen Apple-Developer-Account (iOS) oder ein
Firebase-Projekt (Android) brauchst. Siehe [So funktioniert Push](relay.md).

## Aus dem Quellcode bauen

Für den Installer nicht nötig. Um den Hub oder die Apps selbst zu bauen, brauchst du Git, Go und
Node.js mit pnpm; die genauen Versionen stehen in `hub/go.mod` und `package.json`. Siehe [Bauen
aus dem Quellcode und Entwicklung](development.md).
