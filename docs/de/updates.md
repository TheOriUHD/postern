---
description: Wie sich die Apps und der Hub von Postern selbst aktualisieren, woher Updates kommen, wie sie geprüft werden und wie du automatische Updates ausschaltest.
sidebar: Updates
---

# Updates

Die Apps und der Hub von Postern aktualisieren sich selbst. Eine neue Version lädt leise im
Hintergrund herunter und wird installiert, wenn die App neu startet, beim Hub in einem ruhigen
Moment. Du musst nicht auf neue Versionen achten.

## Woher Updates kommen

Jedes Update kommt vom Download-Server von Postern, `https://updates.posternmail.app`.
Jedes Paket dort ist mit dem Schlüssel von Postern **signiert**, und jede App und der Hub haben
den passenden öffentlichen Schlüssel eingebaut. Bevor eine App oder ein Hub etwas herunterlädt,
prüft sie die Signatur. Nach dem Download prüft sie Größe und Prüfsumme der Datei. Ein Paket,
das nicht mit dem Schlüssel von Postern signiert ist, wird nie installiert, selbst wenn jemand
den Download-Server übernommen hätte.

Auf demselben Server liegen die Downloads für eine Erstinstallation: Öffne ihn in einem
Browser, dann siehst du die Dateien der aktuellen Version.

## Wann Apps nach Updates suchen

- Beim Start der App, danach alle 30 Minuten.
- Immer wenn du **Nach Updates suchen …** wählst: im App-Menü auf dem Mac, unter
  **Einstellungen** unter Windows und unter **Hilfe** oder **Desktop-App-Optionen** unter Linux.

Um die automatische Suche zu stoppen, schalte **Automatisch nach Updates suchen** in den
Einstellungen der App aus. **Nach Updates suchen …** funktioniert weiterhin.

**Beta-Versionen:** Wenn du neue Versionen vor allen anderen willst, schalte **Beta-Versionen
erhalten** ein (Linux und Windows: Einstellungen; Mac: Einstellungen › Updates). Betas können
mehr Fehler haben.

## Jede App

| App | So aktualisiert sie sich |
|---|---|
| **Mac**, von der Website geladen | Lädt das Update im Hintergrund, prüft es und tauscht es aus, wenn du Postern beendest oder **Neu starten** wählst. Postern muss in deinem Ordner „Programme“ liegen, um sich selbst zu ersetzen. Sonst bietet es stattdessen das neue Disk-Image an. |
| **Mac**, aus dem App Store | Der App Store aktualisiert es. |
| **Windows** | Lädt den neuen Installer im Hintergrund, prüft ihn und führt ihn still aus, wenn du Postern beendest oder **Neu starten** wählst. Administratorrechte sind nicht nötig. |
| **Linux, AppImage** | Lädt das neue AppImage im Hintergrund, prüft es und legt es an die Stelle der alten Datei. Die neue Version startet mit **Zum Aktualisieren neu starten** oder beim nächsten Öffnen von Postern. |
| **Linux, `.deb`** | Lädt das neue Paket im Hintergrund und prüft es. **Zum Aktualisieren neu starten** installiert es: Dein System fragt nach deinem Passwort, dann startet Postern neu. |
| **iPhone, iPad, Apple Watch** | Der App Store aktualisiert sie. |

Eine Linux-Kopie, die anders installiert oder aus dem Quellcode gebaut wurde, aktualisiert sich
nicht selbst. **Nach Updates suchen …** sagt dir trotzdem, wenn es eine neuere Version gibt, und
verlinkt auf den Download.

## Der Hub

| So hast du ihn installiert | So aktualisiert er sich |
|---|---|
| **Mit dem Installer** (`curl -fsSL https://updates.posternmail.app/install \| sudo sh`) | Bei eingeschaltetem **Automatisch aktualisieren** (Standard; **Einstellungen › Admin**) sucht der Hub alle 10 Minuten nach einer neuen Version. Findet er eine, lädt und prüft er sie und wartet dann auf einen ruhigen Moment: Es wird keine Mail gesendet, keine Änderung an deinen Mail-Anbieter geschrieben und kein Backup läuft. Dann installiert er das Update und startet neu. Startet die neue Version nicht richtig, kehrt er zur alten zurück. |
| **Mit dem Windows-Installer** (`irm https://updates.posternmail.app/install.ps1 \| iex`) | Genau wie beim Linux-Installer. Ein eigener Dienst **Postern Hub updates**, der nur dafür startet, tauscht das Programm aus und startet den Dienst **Postern Hub** neu. Siehe [Einrichtung unter Windows](setup-windows.md#updates). |
| **Docker**, mit dem Dienst `updater` aus der Compose-Datei von Postern | Genauso, mit dem neuen Image: Der Updater lädt es und erstellt den Hub neu. |
| **Docker**, ohne den Updater | Führe `docker compose pull && docker compose up -d` selbst aus. |

> [!NOTE]
> Installer bis 0.9.3 haben die Versionsnummer in die `.env` geschrieben, was einen Docker-Hub
> auf dieser Version festhält. Setze `POSTERN_VERSION=latest` in `/opt/postern/.env` und führe
> einmal `cd /opt/postern && sudo docker compose up -d` aus.

**Einstellungen › Admin** zeigt immer die neueste Version, auch bei ausgeschalteten
automatischen Updates. Die Apps sagen dir auch, wenn dein Hub älter ist, als sie brauchen. Zum
manuellen Upgrade, zum Zurückgehen und zur Versionskompatibilität siehe
[Upgrades](admin/upgrades.md).

## Was eine Suche sendet

Eine Suche fragt den Download-Server nach einer kleinen Datei, die die neueste Version auflistet.
Die Anfrage enthält kein Konto, kein Adressbuch, nichts über deine Mails und keine Geräte-ID:
nur das, was jede Web-Anfrage mitbringt (die Netzwerkadresse und den Namen des Programms).
