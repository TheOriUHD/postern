---
description: Einen Postern Hub aktualisieren (automatisch, mit dem Installer, Docker, einem Paket oder aus dem Quellcode), was beim ersten Start einer neuen Version passiert, zurück zur alten Version, Versionskompatibilität mit den Apps und die Deinstallation.
sidebar: Upgrades
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Upgrades

Diese Seite zeigt, wie du deinen Hub auf eine neuere Version bringst, was der Hub beim ersten
Start nach einem Upgrade tut und wie du zurückgehst oder ihn entfernst.

Die meisten Hubs brauchen nichts davon: Ein Hub, der mit dem Installer oder mit Docker und dem
Dienst `updater` der Compose-Datei installiert wurde, [aktualisiert sich selbst](#automatische-updates).
Die folgenden Schritte sind für sofortige Updates, für Hubs, die sich nicht selbst aktualisieren,
und für den Weg zurück.

## Vor dem Upgrade

1. Lies die [Release Notes](https://github.com/TheOriUHD/postern/releases) und achte auf alles, was
   als Breaking Change markiert ist.
2. Stell sicher, dass du ein aktuelles Backup und eine Kopie der Schlüsseldatei an einem anderen
   Ort als dem Rechner des Hubs hast ([Backups und Wiederherstellung](backups.md)). Der Hub kopiert
   seine Datenbank, bevor er sie ändert, aber nicht `blobs/` und nicht den Schlüssel.
3. Notiere dir die Version, die gerade läuft (**Einstellungen → Admin → Status → Version** oder
   `postern-hub version`), falls du zurückgehen musst.

## Jetzt aktualisieren

::: os docker
**Mit dem Installer installiert** (das Compose-Projekt in `/opt/postern`): Führe ihn mit
`--update` aus. Er lädt das neueste Release herunter, prüft seine Signatur, aktualisiert
`compose.yaml` und das Image und startet den Hub neu:

```sh
curl -fsSL https://updates.posternmail.app/install | sudo sh -s -- --update
```

Als root angemeldet, zum Beispiel in einem Proxmox-Container ohne `sudo`? Lass `sudo` weg.

**Docker Compose von Hand:** Ist `POSTERN_VERSION` auf `latest` gesetzt (oder gar nicht) oder auf
etwas wie `0.9`, ziehe das neue Image und erstelle den Container neu:

```sh
cd ~/postern
docker compose pull
docker compose up -d
```

Bei einer festen Version wie `0.9.3` ändere zuerst `POSTERN_VERSION` in `.env` auf die neue
Version. Das Image ist `ghcr.io/theoriuhd/postern-hub`. Die Volumes und damit deine Daten und
dein Schlüssel bleiben erhalten. Alte Images sammeln sich mit der Zeit an; `docker image prune`
entfernt die ohne Tag.
:::
::: os debian fedora raspi
**Mit dem Installer installiert:** Führe ihn mit `--update` aus. Er lädt das neueste Release
herunter, prüft seine Signatur, ersetzt `/usr/local/bin/postern-hub` und startet den Hub neu.
Antwortet der neue Hub nicht, stellt er den alten wieder her:

```sh
curl -fsSL https://updates.posternmail.app/install | sudo sh -s -- --update
```

Als root angemeldet, zum Beispiel in einem Proxmox-Container ohne `sudo`? Lass `sudo` weg.

Das schaltet auch die Selbst-Updates für einen Hub ein, der mit einem Installer vor 0.9.7
installiert wurde, der sie nicht eingerichtet hat. Ab dann aktualisiert sich der Hub selbst (siehe
[Automatische Updates](#automatische-updates)).

**Als `mailclient-hub` installiert** (vor der Umbenennung): Derselbe Befehl zieht ihn zuerst auf
Postern um. Er stoppt den alten Dienst, behält eine Kopie von Datenbank, Schlüssel und
Einstellungen in `/var/backups/postern-migration-<date>`, verschiebt `/var/lib/mailclient` und
`/var/lib/mailclient-key` nach `/var/lib/postern` und `/var/lib/postern-key`, übernimmt
`/etc/mailclient/hub.env` nach `/etc/postern/hub.env` mit den von `MC_` zu `POSTERN_`
umbenannten Namen und startet den neuesten Hub als `postern-hub`. Wie die Leute den Hub erreichen
(Proxy, Tunnel, Port), bleibt, wie es war. Antwortet der neue Hub nicht, wird der alte so
wiederhergestellt, wie er war. Danach aktualisiert er sich wie jeder andere Hub selbst.

**Aus einem `.deb` oder `.rpm` installiert** (das Programm ist `/usr/bin/postern-hub`): Lade das
neue Paket von der [Releases-Seite](https://github.com/TheOriUHD/postern/releases) und installiere
es über das alte. Ein laufender Hub wird dabei neu gestartet:

```sh
sudo apt install ./postern-hub_*.deb      # Debian, Ubuntu, Raspberry Pi OS
sudo dnf install ./postern-hub-*.rpm      # Fedora, RHEL
```
:::
::: os windows
**Mit dem Windows-Installer installiert:** Führe ihn mit `-Update` aus, in PowerShell als
Administrator. Er lädt das neueste Release herunter, prüft seine Signatur, stoppt den Hub, ersetzt
`C:\Program Files\Postern Hub\postern-hub.exe` und startet ihn wieder. Antwortet der neue Hub
nicht, stellt er den alten wieder her:

```powershell
& ([scriptblock]::Create((irm https://updates.posternmail.app/install.ps1))) -Update
```

**Von Hand aus der `.zip` entpackt:** Stoppe den Hub, ersetze `postern-hub.exe` durch die Datei
aus der `.zip` des neuen Releases und starte ihn wieder. Ein solcher Hub aktualisiert sich nicht
selbst; der [Windows-Installer](../setup-windows.md) richtet einen ein, der es tut.
:::
::: os desktop
Der eingebaute Hub ist Teil der Linux-App und wird mit ihr aktualisiert: `.deb` und AppImage von
der Download-Seite aktualisieren sich selbst (siehe [Desktop-Apps](../apps/desktop.md#updates)).
**Nach Updates suchen …** im Menü **Hilfe** sucht sofort.
:::

### Einen aus dem Quellcode gebauten Hub aktualisieren

Ein Hub, den du selbst gebaut hast, aktualisiert sich nicht selbst.

::: os docker
Mit dem Quellcode-Checkout in `~/postern-src` und dem Compose-Projekt in `~/postern`: Pull, baue
das Image unter demselben Tag und erstelle den Container neu:

```sh
cd ~/postern-src
git pull
docker build -f deploy/docker/Dockerfile -t ghcr.io/theoriuhd/postern-hub:local .
cd ~/postern
docker compose up -d
```

`docker compose up -d` bemerkt das neue Image hinter dem Tag `local` und ersetzt den Container.
Ohne Build-Argument für die Version zeigt der Admin-Bereich `0.0.0-docker` als Version. Um zu
sehen, welcher Commit läuft, baue mit
`--build-arg VERSION=$(git describe --tags --always) --build-arg COMMIT=$(git rev-parse HEAD)`.
:::
::: os debian fedora raspi
Mit dem Quellcode-Checkout in `~/postern`: Pull, bauen, das neue Programm installieren und neu
starten:

```sh
cd ~/postern
git pull
pnpm install --frozen-lockfile --filter "@postern/web..."
scripts/build-hub.sh
sudo install -m 0755 hub/bin/postern-hub /usr/local/bin/postern-hub
sudo systemctl restart postern-hub
```

`scripts/build-hub.sh` baut die Web-App, bettet sie ein und schreibt ein statisches Programm nach
`hub/bin/postern-hub`, mit der Version aus `git describe`. Schlägt der Build nach einem Pull
fehl, prüfe, ob sich die Go- oder Node-Version geändert hat, die das Projekt braucht (siehe
[Aus dem Quellcode bauen](../development.md)).
:::
::: os windows
Der Windows-Installer installiert nur veröffentlichte Versionen. Wie du einen selbst gebauten Hub
betreibst, steht unter [Aus dem Quellcode bauen](../development.md).
:::
::: os desktop
Für eine selbst gebaute Linux-App: Hol den Quellcode per Pull, baue sie wie unter
[Aus dem Quellcode bauen](../development.md#desktop-app) erneut und installiere das neue Paket.
Dein Datenordner bleibt erhalten.
:::

> **Prüfen:** Öffne **Einstellungen → Admin**. **Version** zeigt die neue Version und **Läuft seit**
> ein paar Sekunden oder Minuten. Führe dann `postern-hub doctor` aus ([Doctor](doctor.md)): Unter
> **Database** zeigt es `schema up to date`.

> **Wenn es nicht geklappt hat:** Sieh ins Log ([Logs](logs.md)). Eine fehlgeschlagene Migration
> beendet den Hub mit `error: migration <name>: ...`. Die Kopie `pre-migrate-*.db` von diesem
> Start liegt im Backup-Verzeichnis: siehe [Zurück zur alten Version](#zurück-zur-alten-version).

## Was beim ersten Start passiert

Bei jedem Start vergleicht der Hub seine eingebauten Datenbank-Migrationen mit den bereits
angewendeten. Gibt es neue:

1. Er schreibt `pre-migrate-<time>.db` (eine konsistente Kopie der Datenbank, ohne `blobs/`) ins
   Backup-Verzeichnis. Schlägt das fehl, beendet sich der Hub mit `error: pre-migration backup: ...`
   und ändert nichts.
2. Er wendet jede neue Migration in einer eigenen Transaktion an, der Reihe nach.
3. Er startet wie gewohnt.

Eine frische Installation überspringt die Kopie. Migrationen dauern meist Sekunden; gib dem ersten
Start bei einer großen Datenbank eine Minute. `postern-hub doctor` mit dem neuen Programm vor dem
Neustart listet die Migrationen auf, die gleich laufen („N schema migration(s) pending: ... (applied
automatically on next start, after an automatic backup)“).

Die Kopien `pre-migrate-*.db` werden nie automatisch gelöscht. Lösche sie, sobald die neue
Version funktioniert, besonders wenn du Leuten die Löschung ihrer Daten versprochen hast (siehe
[Backups und Wiederherstellung](backups.md#gelöschte-konten-und-die-dsgvo)).

## Zurück zur alten Version

**Downgrades werden nicht unterstützt.** Ein älterer Hub lehnt eine Datenbank, die ein neuerer
geändert hat, nicht ab; er würde auf einem Schema starten, das er nicht kennt, mit unvorhersehbaren
Folgen. Um zu einer älteren Version zurückzukehren, gehe auch zur Datenbank von vor dem Upgrade
zurück:

1. Stoppe den Hub.
2. Installiere die ältere Version: mit dem Installer
   `curl -fsSL https://updates.posternmail.app/install | sudo sh -s -- --update --version X.Y.Z`;
   mit dem Windows-Installer `-Update -Version X.Y.Z`;
   mit Docker von Hand `POSTERN_VERSION=X.Y.Z` in `.env` und `docker compose up -d`; mit einem
   Paket das ältere Paket von der Releases-Seite; aus dem Quellcode den alten Commit auschecken
   und bauen. Schalte zuerst **Automatisch aktualisieren** aus, sonst aktualisiert sich der Hub
   erneut selbst.
3. Stelle die vom Upgrade geschriebene `pre-migrate-*.db` mit `postern-hub restore --from
   <backup-dir>/pre-migrate-<time>.db` wieder her (siehe [Wiederherstellen](backups.md#wiederherstellen)).
   Das ersetzt nur die Datenbank und lässt `blobs/` unberührt.
4. Starte den Hub.

Alles, was zwischen dem Upgrade und der Wiederherstellung passiert ist, geht auf dem Hub verloren.

## Versionen von Hub und Apps

Der Hub liefert die Web-App selbst aus, deshalb passen beide immer zusammen. Die Desktop- und
Mobil-Apps prüfen beim Verbinden die API-Version des Hubs (`apiVersion` in `/api/v1/info`,
derzeit `1`):

| Situation | Was die Linux-App sagt |
|---|---|
| Gleiche API-Version | Verbindet. |
| Die API-Version des Hubs ist älter | „Dein Hub ist zu alt für diese App“ mit „Aktualisiere deinen Hub und verbinde dich dann erneut.“ |
| Die API-Version des Hubs ist neuer | „Dein Hub ist neuer als diese App“ mit „Aktualisiere Postern auf diesem Computer und verbinde dich dann erneut.“ |

Die Apps für Mac, Windows, iOS und Android vergleichen die API-Version nicht. Innerhalb einer
API-Version soll sich die API nur durch Ergänzungen ändern, deshalb funktioniert eine App meist
mit einem etwas älteren oder neueren Hub. Neue Funktionen einer neueren App können einen neueren
Hub brauchen, also aktualisiere zuerst den Hub und danach die Apps. Der Hub bekommt außerdem die
Sicherheitskorrekturen, also halte ihn aktuell.

## Neue Version erkennen

Der Hub fragt den Download-Server von Postern (`https://updates.posternmail.app`) 20 Sekunden nach
dem Start nach der neuesten Version und danach alle 10 Minuten. **Einstellungen → Admin → Updates**
zeigt die laufende Version, die neueste mit einem Link **Neuigkeiten** und **Jetzt prüfen**. Die
Anfrage enthält nichts über deine Mails oder Konten (siehe
[Updates](../updates.md#was-eine-suche-sendet)). `POSTERN_UPDATE_FEED=off` schaltet die Prüfungen aus.

**Kanal**: **Stabil** (der Standard) oder **Beta**, der neue Versionen als Erster bekommt. Der
Wechsel zurück auf Stabil installiert nie eine ältere Version; der Hub wartet, bis Stabil
aufgeholt hat.

## Automatische Updates

Ein Hub, der sich selbst ersetzen kann, zeigt **Automatisch aktualisieren** (standardmäßig an)
und **Jetzt aktualisieren**:

| Installiert mit | Aktualisiert sich selbst? |
|---|---|
| Dem Installer (0.9.7 oder neuer, oder jede frühere Installation nach einem Lauf von `--update`) | Ja. Der Hub lädt das neue Programm herunter und prüft seine Signatur; ein kleiner Root-Dienst tauscht es aus und startet den Hub neu. |
| Dem Windows-Installer | Ja. Der Hub lädt das neue Programm herunter und prüft seine Signatur; der Dienst **Postern Hub updates** tauscht es aus und startet den Hub neu. Siehe [Einrichtung unter Windows](../setup-windows.md#updates). |
| Docker, mit dem Dienst `updater` aus `compose.yaml` und dem Image-Tag `latest` | Ja. Der Updater zieht das neue Image und erstellt den Hub neu. |
| Docker ohne den Updater oder mit festgelegtem `POSTERN_VERSION` | Nein. Die Seite zeigt `docker compose pull && docker compose up -d`. |
| Das Paket `.deb` oder `.rpm` | Nein. Installiere das neue Paket mit deiner Paketverwaltung. |
| Ein als `mailclient-hub` installierter Hub | Noch nicht. Die Seite sagt, du sollst einmal den Installer ausführen, der ihn auf Postern umzieht; danach ja. |
| Aus dem Quellcode gebaut | Nein. Die Seite zeigt die neueste Version; aktualisiere wie oben beschrieben. |

Ein automatisches Update wartet, bis dein Hub ruhig ist: Es wird keine Nachricht gesendet, keine
Änderung an einen Mail-Anbieter geschrieben und kein Backup erstellt. Geöffnete Apps zeigen, dass
der Hub aktualisiert wird, während er neu startet, was ein paar Sekunden dauert. Startet die neue
Version nicht innerhalb von zwei Minuten, geht der Hub zur alten zurück und nennt den Grund auf der
Seite Updates. Er versucht es nach 5 Minuten erneut mit dieser Version, dann nach 15, dann einmal
pro Stunde, bis eine neuere Version erscheint oder du auf **Jetzt aktualisieren** drückst.

Der Weg zurück stellt das Programm wieder her, nicht die Datenbank: Siehe
[Zurück zur alten Version](#zurück-zur-alten-version), falls eine neue Version sie geändert hat.

## Deinstallieren

Beim Deinstallieren wird das Programm entfernt. **Deine Daten und dein Schlüssel bleiben immer
erhalten**, bis du sie selbst löschst, sodass du neu installieren und weitermachen kannst.

::: os docker
**Mit dem Installer installiert:**

```sh
curl -fsSL https://updates.posternmail.app/install | sudo sh -s -- --uninstall
```

Er stoppt und entfernt die Container und behält `/opt/postern` und die Volumes. **Docker Compose
von Hand:**

```sh
cd ~/postern
docker compose down
```

`docker compose down` entfernt die Container und behält die Volumes. Um alle Daten endgültig zu
löschen, einschließlich des Master-Keys (stell sicher, dass du kein Backup im Volume mehr
brauchst):

```sh
docker volume rm postern_postern-data postern_postern-key
rm -rf ~/postern ~/postern-src      # or: sudo rm -rf /opt/postern
```
:::
::: os debian fedora raspi
**Mit dem Installer installiert:**

```sh
curl -fsSL https://updates.posternmail.app/install | sudo sh -s -- --uninstall
```

Er entfernt die Service-Units und das Programm und behält Daten, Schlüssel und Einstellungen.
**Aus einem Paket:** `sudo apt remove postern-hub` oder `sudo dnf remove postern-hub`. **Aus dem
Quellcode gebaut:** Entferne den Dienst und das Programm:

```sh
sudo systemctl disable --now postern-hub
sudo rm /etc/systemd/system/postern-hub.service /usr/local/bin/postern-hub
sudo systemctl daemon-reload
```

Keiner dieser Wege löscht die Daten, den Schlüssel oder den Benutzer, auch kein Purge. Bis du sie
entfernst, bleiben erhalten: `/var/lib/postern` (Daten und Backups), `/var/lib/postern-key`
(Master-Key), `/etc/postern` (Konfiguration), der Benutzer `postern` und ein Quellcode-Checkout in
`~/postern`. So entfernst du alles endgültig:

```sh
sudo rm -rf /var/lib/postern /var/lib/postern-key /etc/postern
sudo userdel postern
rm -rf ~/postern
```
:::
::: os windows
**Mit dem Windows-Installer installiert**, in PowerShell als Administrator:

```powershell
& ([scriptblock]::Create((irm https://updates.posternmail.app/install.ps1))) -Uninstall
```

Er entfernt beide Dienste, die vom Installer angelegten Firewall-Regeln und das Programm und
behält `C:\ProgramData\Postern\Hub` (Daten und Backups, Master-Key, `hub.env` und Logs). So
entfernst du alles endgültig:

```powershell
Remove-Item -Recurse -Force C:\ProgramData\Postern\Hub
```
:::
::: os desktop
Entferne die App (`sudo apt remove postern` oder lösche das AppImage). Die Daten des eingebauten
Hubs bleiben im Datenordner der App, `~/.config/Postern` (`hub-data/` und `hub-key/`). Lösche auch
diesen Ordner, wenn nichts übrig bleiben soll. Er enthält außerdem die Einstellungen der App und
ihre Kopie deiner Mails.
:::
