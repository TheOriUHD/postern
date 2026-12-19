---
description: Was du bei einem Postern Hub sichern solltest, wie geplante und manuelle Backups funktionieren, wie du wiederherstellst (auch auf einem neuen Rechner oder von der Desktop-App auf einen Server), externe Kopien und was Backups für gelöschte Konten bedeuten.
sidebar: Backups und Wiederherstellung
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Backups und Wiederherstellung

Ein Hub hält alles an zwei Orten: im **Datenverzeichnis** und in der **Master-Key-Datei**. Diese
Seite zeigt, wie du beides sicherst, wie die automatischen Backups des Hubs funktionieren und wie
du sie wiederherstellst, auf demselben Rechner oder einem neuen.

Deine Mails selbst liegen bei deinen Anbietern (Gmail, Outlook, dein IMAP-Server). Ein Hub-Backup
schützt, was nur der Hub kennt: Konten, Postfach-Anmeldungen, Einstellungen, Tags, Spaces, Regeln
samt Verlauf, Entwürfe, die Sendewarteschlange und die Kopie der Mails auf dem Hub. Ein Hub, der
ohne seine Mail-Kopie wiederhergestellt wird, lädt die Mails erneut von den Anbietern.

## Was du sichern solltest

| | Datenverzeichnis | Master-Key |
|---|---|---|
| Docker Compose | Volume `postern_postern-data`, `/data` im Container | Volume `postern_postern-key`, `/key/hub.key` im Container |
| Debian, Fedora, Raspberry Pi OS | `/var/lib/postern` | `/var/lib/postern-key/hub.key` |
| Windows (Dienst) | `C:\ProgramData\Postern\Hub\data` | `C:\ProgramData\Postern\Hub\key\hub.key` |
| Desktop-App (eingebauter Hub) | `hub-data/` im Datenordner der App | `hub-key/hub.key` im Datenordner der App |

Der Datenordner der App ist `~/Library/Application Support/Postern` unter macOS, `%APPDATA%\Postern`
unter Windows und `~/.config/Postern` unter Linux.

> [!IMPORTANT]
> **Sichere beides und bewahre sie getrennt auf.** Alles Sensible im Datenverzeichnis ist mit
> Schlüsseln verschlüsselt, die der Master-Key freischaltet. Ein Backup ohne den Schlüssel kann ein
> Dieb nicht lesen, und du auch nicht. Die Backups des Hubs enthalten die Schlüsseldatei nie:
> Kopiere sie einmal an einen anderen Ort (ein Passwortmanager eignet sich gut) und nach jedem
> `rotate-key` erneut.

## Was ein Backup enthält

Der Hub schreibt jedes Backup als Ordner, benannt nach dem Zeitpunkt der Erstellung (UTC):

```text
backups/
  backup-20261205-033000/
    hub.db          consistent copy of the accounts database
    mail.db         consistent copy of the mail index, still encrypted
    blobs/          encrypted message bodies, attachments and uploads
    manifest.json   format, Hub version, creation time, applied migrations, file counts
  pre-migrate-20261201-101500.db
```

Die Kopie der Datenbank entsteht mit `VACUUM INTO` von SQLite, während der Hub läuft, ist also
konsistent, ohne dass etwas angehalten werden muss. Dateien in `blobs/` werden per Hardlink
verknüpft, wenn der Backup-Ordner auf demselben Dateisystem liegt wie das Datenverzeichnis: Sie
brauchen keinen zusätzlichen Platz, und sieben Backups belegen nicht siebenmal so viel Speicher.
Blob-Dateien werden nie an Ort und Stelle geändert, deshalb ist ein Hardlink eine echte Kopie des
Inhalts, wie er war. Auf einem anderen Dateisystem werden sie kopiert.

## Geplante Backups

Der Hub macht von selbst alle 24 Stunden ein Backup, das erste 5 Minuten nach seinem ersten
Start. Er behält die neuesten 7 und löscht ältere `backup-*`-Ordner.

| Variable | Standard | Bedeutung |
|---|---|---|
| `POSTERN_BACKUP_INTERVAL` | `24h` | Zeit zwischen Backups, in der Dauer-Syntax von Go (`12h`, `168h`). `0` schaltet geplante Backups aus. |
| `POSTERN_BACKUP_KEEP` | `7` | Wie viele `backup-*`-Ordner behalten werden. Mindestens 1. |
| `POSTERN_BACKUP_DIR` | `<data-dir>/backups` | Wohin Backups und `pre-migrate-*.db`-Kopien kommen. |

Nach einem Neustart setzt sich der Zeitplan ab dem neuesten Backup im Ordner fort. Ein
fehlgeschlagenes Backup wird als `scheduled backup failed` geloggt, und der Admin-Bereich warnt,
wenn das neueste Backup älter ist als das Doppelte des Intervalls plus eine Stunde.

So änderst du sie:

::: os docker
Füge die Variablen in `~/postern/compose.override.yaml` ein. Um Backups außerhalb des Volumes zu
halten, binde einen Host-Ordner ein, der dem Benutzer des Containers (uid 10001) gehört:

```yaml
services:
  hub:
    environment:
      POSTERN_BACKUP_INTERVAL: 12h
      POSTERN_BACKUP_KEEP: "14"
      POSTERN_BACKUP_DIR: /backups
    volumes:
      - /srv/postern-backups:/backups
```

```sh
sudo install -d -o 10001 -g 10001 -m 0700 /srv/postern-backups
cd ~/postern
docker compose up -d
```

Blobs werden in einen Ordner auf einem anderen Dateisystem kopiert, nicht per Hardlink verknüpft;
jedes Backup belegt dann die volle Größe des Mail-Speichers.
:::
::: os debian fedora raspi
Füge die Variablen in `/etc/postern/hub.env` ein:

```ini
POSTERN_BACKUP_INTERVAL=12h
POSTERN_BACKUP_KEEP=14
POSTERN_BACKUP_DIR=/srv/postern-backups
```

Der Dienst darf nur in seine eigenen Ordner schreiben. Für einen Backup-Ordner an anderer Stelle
lege ihn an und erlaube ihn in einem Drop-in (`sudo systemctl edit postern-hub`):

```sh
sudo install -d -o postern -g postern -m 0700 /srv/postern-backups
sudo systemctl edit postern-hub
```

```ini
[Service]
ReadWritePaths=/srv/postern-backups
```

```sh
sudo systemctl restart postern-hub
```

Blobs werden in einen Ordner auf einem anderen Dateisystem kopiert, nicht per Hardlink verknüpft.
:::
::: os windows
Füge die Variablen in `C:\ProgramData\Postern\Hub\hub.env` ein:

```ini
POSTERN_BACKUP_INTERVAL=12h
POSTERN_BACKUP_KEEP=14
POSTERN_BACKUP_DIR=D:\PosternBackups
```

Das Konto des Hubs (`NT SERVICE\PosternHub`) kann nur dort schreiben, wo eine Zugriffsliste es
erlaubt. Für einen Backup-Ordner an anderer Stelle lege ihn an und gib ihm dieselbe Zugriffsliste
wie dem Datenordner, in PowerShell als Administrator:

```powershell
New-Item -ItemType Directory D:\PosternBackups
icacls D:\PosternBackups /inheritance:r /grant:r "*S-1-5-18:(OI)(CI)F" "*S-1-5-32-544:(OI)(CI)F" "NT SERVICE\PosternHub:(OI)(CI)M"
Restart-Service PosternHub
```

Blobs werden auf ein anderes Laufwerk kopiert, nicht per Hardlink verknüpft.
:::
::: os desktop
Der eingebaute Hub nutzt die Standardwerte: ein Backup alle 24 Stunden in `hub-data/backups/`, die
neuesten 7 bleiben. Sie entstehen nur, während die App geöffnet ist. Aus der App lassen sie sich
nicht ändern. Das eigene Backup deines Computers (Time Machine, Windows-Dateiversionsverlauf)
erfasst den Ordner zusammen mit dem Rest des Datenordners der App, einschließlich
`hub-key/hub.key`: siehe den Hinweis oben, beides getrennt aufzubewahren.
:::

## Kopien vor einem Upgrade

Bevor der Hub sein Datenbankschema ändert (beim ersten Start nach einem Upgrade), schreibt er
`pre-migrate-<time>.db` ins Backup-Verzeichnis. Das ist eine Kopie nur der Datenbank, ohne
`blobs/`, und sie wird **nie automatisch gelöscht**. Entferne alte selbst, sobald die neue Version
gut läuft. Mit ihnen stellst du wieder her, wenn ein Upgrade schiefgeht (siehe
[Upgrades](upgrades.md#zurück-zur-alten-version)).

## Jetzt ein Backup machen

`postern-hub backup` schreibt sofort ein Backup. Es funktioniert, während der Hub läuft.

| Flag | Bedeutung |
|---|---|
| keins | In `POSTERN_BACKUP_DIR` schreiben und die ältesten löschen, sodass `POSTERN_BACKUP_KEEP` übrig bleiben. |
| `--out DIR` | Stattdessen in `DIR` schreiben (wird angelegt, falls es fehlt). Es wird nichts gelöscht. |

::: os docker
```sh
cd ~/postern
docker compose exec hub postern-hub backup --out /data/backups/manual
```
:::
::: os debian fedora raspi
```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub backup --out /var/lib/postern/backups/manual'
```
:::
::: os windows
In PowerShell als Administrator:

```powershell
& "C:\Program Files\Postern Hub\postern-hub.exe" backup --out C:\ProgramData\Postern\Hub\data\backups\manual
```
:::
::: os desktop
Die Desktop-App hat dafür keinen Befehl. Nimm den neuesten Ordner in `hub-data/backups/` oder
beende die App und kopiere `hub-data/` als Ganzes.
:::

```text
✓ Backup written to /var/lib/postern/backups/manual/backup-20261205-153356 (957.0 KiB)
! The master key file /var/lib/postern-key/hub.key is NOT included. Back it up separately: without it the backup cannot be decrypted.
```

## Schlüssel und ein Backup vom Rechner herunterkopieren

Zuerst der Schlüssel (einmal und nach jeder Schlüsselrotation):

::: os docker
```sh
cd ~/postern
docker compose cp hub:/key/hub.key ./hub.key
chmod 600 hub.key
```

Die Kopie in `~/postern/hub.key` gehört dir. Verschiebe sie in deinen Passwortmanager oder an einen
anderen sicheren Ort und lösche sie dann hier.
:::
::: os debian fedora raspi
```sh
sudo install -m 0600 -o "$USER" /var/lib/postern-key/hub.key ~/hub.key
```

Verschiebe `~/hub.key` in deinen Passwortmanager oder an einen anderen sicheren Ort und lösche sie
dann hier.
:::
::: os windows
In PowerShell als Administrator:

```powershell
Copy-Item C:\ProgramData\Postern\Hub\key\hub.key $HOME\Desktop\hub.key
```

Verschiebe die Kopie auf deinem Desktop in deinen Passwortmanager oder an einen anderen sicheren
Ort und lösche sie dann vom Desktop.
:::
::: os desktop
Kopiere `hub-key/hub.key` aus dem Datenordner der App, zum Beispiel unter macOS:

```sh
cp ~/Library/Application\ Support/Postern/hub-key/hub.key ~/Desktop/postern-hub.key
```

Bewahre die Kopie an einem sicheren Ort auf, getrennt von deinen anderen Backups.
:::

Dann ein Backup-Ordner:

::: os docker
```sh
cd ~/postern
docker compose exec hub ls /data/backups
docker compose cp hub:/data/backups/backup-20261205-033000 ./
```
:::
::: os debian fedora raspi
```sh
sudo ls /var/lib/postern/backups
sudo cp -a /var/lib/postern/backups/backup-20261205-033000 ~/
sudo chown -R "$USER": ~/backup-20261205-033000
```
:::
::: os windows
In PowerShell als Administrator:

```powershell
Get-ChildItem C:\ProgramData\Postern\Hub\data\backups
Copy-Item -Recurse C:\ProgramData\Postern\Hub\data\backups\backup-20261205-033000 $HOME\Desktop\
```
:::
::: os desktop
Die Ordner liegen in `hub-data/backups/` im Datenordner der App. Kopiere einen mit deinem
Dateimanager.
:::

### Externe Kopien

Kopiere das Backup-Verzeichnis regelmäßig auf einen anderen Rechner. Zwei Beispiele, als root auf
dem Rechner des Hubs ausgeführt. Mit **restic** auf ein NAS über SFTP:

::: os docker
```sh
sudo restic -r sftp:backup@nas.example.com:/srv/restic/postern init
sudo restic -r sftp:backup@nas.example.com:/srv/restic/postern backup /var/lib/docker/volumes/postern_postern-data/_data/backups
```

`/var/lib/docker/volumes/...` ist der Ort, an dem Docker benannte Volumes standardmäßig ablegt
(`docker volume inspect postern_postern-data` zeigt den Pfad auf deinem Rechner).
:::
::: os debian fedora raspi
```sh
sudo restic -r sftp:backup@nas.example.com:/srv/restic/postern init
sudo restic -r sftp:backup@nas.example.com:/srv/restic/postern backup /var/lib/postern/backups
```
:::
::: os windows
In PowerShell als Administrator, mit [restic für Windows](https://restic.net):

```powershell
restic -r sftp:backup@nas.example.com:/srv/restic/postern init
restic -r sftp:backup@nas.example.com:/srv/restic/postern backup C:\ProgramData\Postern\Hub\data\backups
```
:::
::: os desktop
Nutze das Backup-Werkzeug deines Computers für den Datenordner der App. Willst du die Backups des
Hubs auf einem NAS haben, kopiere `hub-data/backups/` mit dem Werkzeug dorthin, das du ohnehin
benutzt.
:::

Oder mit **rsync**. Nimm `-H`, damit die per Hardlink verknüpften Blobs einmal kopiert werden und
nicht einmal pro Backup:

::: os docker
```sh
sudo rsync -aH --delete /var/lib/docker/volumes/postern_postern-data/_data/backups/ backup@nas.example.com:/srv/postern-backups/
```
:::
::: os debian fedora raspi
```sh
sudo rsync -aH --delete /var/lib/postern/backups/ backup@nas.example.com:/srv/postern-backups/
```
:::
::: os windows
rsync gehört nicht zu Windows. Kopiere stattdessen mit `robocopy` auf eine Netzwerkfreigabe, in
PowerShell als Administrator:

```powershell
robocopy C:\ProgramData\Postern\Hub\data\backups \\nas.example.com\postern-backups /MIR
```

robocopy behält Hardlinks nicht, deshalb belegt jedes Backup auf der Freigabe die volle Größe des
Mail-Speichers. Führe es täglich über die Aufgabenplanung aus, einige Zeit nach dem eigenen Backup
des Hubs.
:::
::: os desktop
Für die meisten nicht nötig: siehe oben.
:::

Führe es täglich über einen Cron-Job oder systemd-Timer aus, einige Zeit nach dem eigenen Backup
des Hubs. Halte den Schlüssel von diesem Ziel fern, sonst reicht die externe Kopie allein, um alles
zu lesen.

## Wiederherstellen

Beim Wiederherstellen werden Datenbank und `blobs/` des Hubs durch die eines Backups ersetzt. Der
Hub muss gestoppt sein. Der Befehl prüft zuerst die Datenbank des Backups (`backup database is
damaged`, falls nicht in Ordnung) und verschiebt dann die aktuelle Datenbank und die Blobs nach
`<data-dir>/pre-restore-<time>/`, statt sie zu löschen. Entferne diesen Ordner selbst, sobald alles
funktioniert.

| Flag | Bedeutung |
|---|---|
| `--from PATH` | Ein Backup-Ordner (`backup-...`), irgendein Ordner mit einer `hub.db` und optional `blobs/`, oder eine einzelne `.db`-Datei wie `pre-migrate-....db`. Eine einzelne Datei stellt nur die Datenbank wieder her und lässt die aktuellen `blobs/` unberührt. |
| `--yes` | Nicht nachfragen. Ohne fragt der Befehl „Replace the Hub data in ... with ...? [y/N]“ und bricht ohne Terminal ab. |

Die Schlüsseldatei wird nicht angefasst: Der vorhandene Schlüssel muss der zum Backup gehörende
sein.

::: os docker
```sh
cd ~/postern
docker compose stop hub
docker compose run --rm hub restore --from /data/backups/backup-20261205-033000
docker compose start hub
```

`docker compose run` startet einen einmaligen Container mit denselben Volumes. Der Entry Point des
Images ist `postern-hub`, also sind `restore ...` seine Argumente.
:::
::: os debian fedora raspi
```sh
sudo systemctl stop postern-hub
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub restore --from /var/lib/postern/backups/backup-20261205-033000'
sudo systemctl start postern-hub
```
:::
::: os windows
In PowerShell als Administrator:

```powershell
Stop-Service PosternHub
& "C:\Program Files\Postern Hub\postern-hub.exe" restore --from C:\ProgramData\Postern\Hub\data\backups\backup-20261205-033000
Start-Service PosternHub
```
:::
::: os desktop
Die App hat keinen Befehl zum Wiederherstellen. Tu von Hand, was `restore` tut:

1. Beende Postern vollständig (unter macOS **Postern → Postern beenden**; unter Windows und Linux
   auch über das Symbol im Systembereich). Der eingebaute Hub stoppt mit.
2. Öffne im Datenordner der App `hub-data/`. Lege einen Ordner `pre-restore` an und verschiebe
   `hub.db`, `mail.db`, die danebenliegenden Dateien, die auf `-wal` oder `-shm` enden (falls
   vorhanden), und `blobs` hinein.
3. Kopiere `hub.db`, `mail.db` (Backups älterer Hubs haben keine) und den Ordner `blobs` aus dem
   Backup-Ordner (zum Beispiel `backups/backup-20261205-033000/`) nach `hub-data/`.
4. Starte Postern.

Unter macOS oder Linux:

```sh
cd ~/Library/Application\ Support/Postern/hub-data
mkdir pre-restore
mv hub.db* mail.db* blobs pre-restore/
cp backups/backup-20261205-033000/*.db .
cp -R backups/backup-20261205-033000/blobs .
```

Unter Linux heißt der Ordner `~/.config/Postern/hub-data`.
:::

```text
✓ Restored /data/backups/backup-20261205-033000
  The previous database and blobs were kept in /data/pre-restore-20261205-154210
  Make sure /key/hub.key is the key file that belongs to this backup.
```

> **Prüfen:** Führe `postern-hub doctor` aus ([Doctor](doctor.md)). Die Zeile **Master key** muss
> `matches the database` sagen. Melde dich dann an.

> **Wenn es nicht geklappt hat:** „the data directory is in use by a running Hub: stop the Hub
> before restoring“ heißt, dass der Hub noch läuft. „does not look like a backup (no hub.db)“ heißt,
> dass `--from` auf den falschen Ordner zeigt. Sagt `doctor` „does not match this database (cannot
> decrypt ...): wrong key file?“, lege den richtigen Schlüssel ab: Ein Backup, das vor einem
> `rotate-key` entstand, braucht den alten Schlüssel (`hub.key.bak` neben dem aktuellen).

Nach einer Wiederherstellung ist alles seit dem Backup vom Hub verschwunden: Konten, Geräte,
Einstellungen und Regeln, die sich seither geändert haben. Geräte, die sich nach dem Backup
angemeldet haben, müssen sich neu anmelden. Die Mails holen sich von selbst bei den Anbietern auf.

## Auf einen neuen Rechner wiederherstellen

1. Installiere den Hub auf dem neuen Rechner wie unter [Hub einrichten](../setup.md), aber **öffne
   nicht den Einrichtungsassistenten**.
2. Kopiere die Schlüsseldatei und einen Backup-Ordner auf den neuen Rechner (zum Beispiel mit
   `scp`).
3. Lege beides an die richtige Stelle und stelle wieder her:

::: os docker
Starte einmal, damit Compose die Volumes anlegt, stoppe dann den Hub und kopiere Schlüssel und
Backup mit einem einmaligen Container desselben Images in die Volumes (im Ordner ausführen, der
`hub.key` und den Backup-Ordner enthält):

```sh
cd ~/postern
docker compose up -d
docker compose stop hub
cd ~
docker run --rm --user 0 --entrypoint sh -v postern_postern-key:/key -v "$PWD":/src:ro ghcr.io/theoriuhd/postern-hub -c 'cp /src/hub.key /key/hub.key && chown 10001:10001 /key/hub.key && chmod 600 /key/hub.key'
docker run --rm --user 0 --entrypoint sh -v postern_postern-data:/data -v "$PWD":/src:ro ghcr.io/theoriuhd/postern-hub -c 'mkdir -p /data/backups && cp -a /src/backup-20261205-033000 /data/backups/ && chown -R 10001:10001 /data/backups'
cd ~/postern
docker compose run --rm hub restore --from /data/backups/backup-20261205-033000 --yes
docker compose start hub
```

Der erste Start hat eine neue, leere Datenbank und einen neuen Schlüssel angelegt; die Schritte
oben ersetzen beides.
:::
::: os debian fedora raspi
```sh
sudo systemctl stop postern-hub
sudo install -d -o postern -g postern -m 0700 /var/lib/postern /var/lib/postern-key /var/lib/postern/backups
sudo install -o postern -g postern -m 0600 ~/hub.key /var/lib/postern-key/hub.key
sudo cp -a ~/backup-20261205-033000 /var/lib/postern/backups/
sudo chown -R postern:postern /var/lib/postern/backups
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub restore --from /var/lib/postern/backups/backup-20261205-033000 --yes'
sudo systemctl start postern-hub
```
:::
::: os windows
Installiere mit dem [Windows-Installer](../setup-windows.md) und führe dann in PowerShell als
Administrator, im Ordner mit `hub.key` und dem Backup-Ordner, Folgendes aus:

```powershell
Stop-Service PosternHub
Copy-Item .\hub.key C:\ProgramData\Postern\Hub\key\hub.key -Force
Copy-Item -Recurse .\backup-20261205-033000 C:\ProgramData\Postern\Hub\data\backups\
& "C:\Program Files\Postern Hub\postern-hub.exe" restore --from C:\ProgramData\Postern\Hub\data\backups\backup-20261205-033000 --yes
Start-Service PosternHub
```

Der Installer hat den Hub einmal gestartet, wodurch eine neue, leere Datenbank und ein neuer
Schlüssel entstanden sind; die Schritte oben ersetzen beides.
:::
::: os desktop
Um den eingebauten Hub auf einen anderen Computer zu verschieben, installiere Postern dort, starte
es einmal mit **Hub auf diesem Computer ausführen**, ohne ihn einzurichten, beende es, kopiere
`hub-key/hub.key` über den neuen und stelle wie oben gezeigt wieder her.
:::

4. Setze dieselbe `POSTERN_PUBLIC_URL` wie zuvor und richte deinen DNS-, Proxy- oder
   Tailscale-Namen auf den neuen Rechner aus. Bleibt die Adresse gleich, verbinden sich die Geräte
   von selbst wieder, und Passkeys funktionieren weiter. Ändert sie sich, melden sich alle unter der
   neuen Adresse an und legen neue Passkeys an.

## Von der Desktop-App auf einen Server umziehen

Der eingebaute Hub der Desktop-App eignet sich, um Postern auf einem Computer auszuprobieren. Um
auch dein Handy zu nutzen, ziehe auf einen Server um:

1. Richte den Server wie unter [Hub einrichten](../setup.md) ein, ohne den Einrichtungsassistenten
   zu öffnen.
2. Nimm auf dem Computer den neuesten Ordner in `hub-data/backups/` (prüfe sein Datum; alles, was
   danach geändert wurde, bleibt zurück) und `hub-key/hub.key` aus dem Datenordner der App.
3. Kopiere beides auf den Server und folge [Auf einen neuen Rechner wiederherstellen](#auf-einen-neuen-rechner-wiederherstellen).
4. Verbinde die Desktop-App mit der Adresse des Servers statt mit dem eingebauten Hub und melde
   dich mit deiner gewohnten E-Mail-Adresse und deinem Passwort an. Für `localhost` erstellte
   Passkeys funktionieren auf dem Server nicht: Lege dort neue an.

## Eine Wiederherstellung testen

Ein Backup, das du nie wiederhergestellt hast, ist eine Hoffnung, kein Backup. Du kannst eines
testen, ohne den laufenden Hub anzufassen, indem du in einen separaten Ordner wiederherstellst und
`doctor` darauf richtest:

::: os docker
```sh
cd ~/postern
docker compose exec hub postern-hub restore --from /data/backups/backup-20261205-033000 --data-dir /data/restore-test --yes
docker compose exec hub postern-hub doctor --data-dir /data/restore-test
docker compose exec hub rm -rf /data/restore-test
```
:::
::: os debian fedora raspi
```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub restore --from /var/lib/postern/backups/backup-20261205-033000 --data-dir /var/lib/postern/restore-test --yes'
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub doctor --data-dir /var/lib/postern/restore-test'
sudo rm -rf /var/lib/postern/restore-test
```
:::
::: os windows
In PowerShell als Administrator:

```powershell
$hub = "C:\Program Files\Postern Hub\postern-hub.exe"
& $hub restore --from C:\ProgramData\Postern\Hub\data\backups\backup-20261205-033000 --data-dir C:\ProgramData\Postern\Hub\data\restore-test --yes
& $hub doctor --data-dir C:\ProgramData\Postern\Hub\data\restore-test
Remove-Item -Recurse -Force C:\ProgramData\Postern\Hub\data\restore-test
```
:::
::: os desktop
Aus der App nicht verfügbar. Teste stattdessen auf einem Server, mit einer Kopie des Backups und des
Schlüssels.
:::

Der Test braucht so viel freien Speicherplatz wie das Backup (Blobs werden kopiert, nicht
verknüpft). Achte in der Ausgabe von `doctor` auf `integrity check passed` unter **Database** und
`matches the database` unter **Master key**. Netzwerkwarnungen sind im Test normal. Noch besser:
Stelle einmal im Jahr auf einem Ersatzrechner wieder her und melde dich an.

## Gelöschte Konten und die DSGVO

Beim Löschen eines Kontos werden die Daten der Person und ihr Verschlüsselungsschlüssel vom
laufenden Hub entfernt. In Backups greift das nicht hinein:

- Die geplanten Backups enthalten das Konto weiter, bis sie rotiert werden; das dauert
  `POSTERN_BACKUP_KEEP` mal `POSTERN_BACKUP_INTERVAL` (standardmäßig 7 Tage);
- `pre-migrate-*.db`-Kopien enthalten es, bis du sie löschst (sie werden nie automatisch gelöscht);
- `pre-restore-*`-Ordner im Datenverzeichnis enthalten es, bis du sie löschst;
- deine externen Kopien enthalten es so lange, wie ihre eigene Aufbewahrung es vorsieht.

Wer diese Kopien und den Master-Key hat, kann das Konto wiederherstellen, einschließlich seiner
Postfach-Anmeldungen. Wenn du Leuten zusicherst, dass eine Löschung endgültig ist, zum Beispiel
nach der DSGVO, schreib auf, wie lange jede Kopie lebt, lösche `pre-migrate-*.db` und
`pre-restore-*`, sobald ein Upgrade oder eine Wiederherstellung gut gelaufen ist, und halte die
Aufbewahrung der externen Kopien kurz genug, dass du sie benennen kannst.

## Wenn der Schlüssel verloren ist

Ohne die Schlüsseldatei lässt sich nichts Verschlüsseltes lesen: nicht die Postfach-Anmeldungen,
nicht die gespeicherten Mails, nicht das Google-Client-Secret. Eine Wiederherstellung gibt es nicht.
Deine Mails sind bei deinen Anbietern weiterhin sicher: Starte einen neuen Hub mit frischem
Datenverzeichnis und neuem Schlüssel und lass dann alle ihre Postfächer neu verbinden.

Um den Schlüssel absichtlich zu wechseln (zum Beispiel, weil er offengelegt wurde), nutze
`postern-hub rotate-key`. Siehe [Verschlüsselung](../security/encryption.md).
