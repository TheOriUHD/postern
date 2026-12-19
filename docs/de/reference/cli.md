---
description: Jeder Befehl, Unterbefehl und jedes Flag von postern-hub, mit Aufruf, Rückfragen, Ausgabe, Exit-Codes und einem Beispiel, und wie du sie bei jeder Installationsmethode ausführst.
sidebar: Kommandozeile
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Referenz der Kommandozeile

Diese Seite listet jeden Befehl des Programms `postern-hub` auf: was er tut, seine Flags, was er
ausgibt und wie er endet. Die Einstellungen des Hubs sind unter [Konfiguration](../configuration.md)
beschrieben.

## So führst du einen Befehl aus

Jeder Befehl liest dieselbe Konfiguration wie der laufende Hub (Datenverzeichnis, Schlüsseldatei,
Passphrase). Führe ihn deshalb mit derselben Umgebung aus.

::: os docker
Führe Befehle im Container des Hubs aus. Der Container muss laufen:

```sh
cd ~/postern && docker compose exec hub postern-hub doctor
```

Befehle, die den gestoppten Hub brauchen (`restore`, `rotate-key`, `keygen --force`,
`import-mailmanager`), führst du stattdessen in einem einmaligen Container aus. `docker compose run`
startet dasselbe Image mit denselben Volumes und derselben Umgebung, veröffentlicht aber den Port nicht:

```sh
cd ~/postern && docker compose stop hub
docker compose run --rm hub restore --from /data/backups/backup-20261205-030000
docker compose up -d
```

Der Entrypoint des Images ist `postern-hub`, nach `run --rm hub` schreibst du also nur den Befehl.
Pfade sind Pfade im Container: Das Datenverzeichnis ist `/data`, die Schlüsseldatei `/key/hub.key`.
Der alte Name `mailclient-hub` funktioniert im Image ebenfalls.
:::
::: os debian fedora raspi
Führe Befehle als Nutzer `postern` aus, mit den geladenen Variablen aus `hub.env`:

```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub doctor'
```

`set -a` exportiert jede Variable, die die Datei setzt. Für einen Befehl, der den gestoppten Hub
braucht:

```sh
sudo systemctl stop postern-hub
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub restore --from /var/lib/postern/backups/backup-20261205-030000'
sudo systemctl start postern-hub
```

Führst du einen Befehl stattdessen als `root` aus, entstehen im Datenverzeichnis Dateien, die
`root` gehören und die der Dienst nicht lesen kann. Verwende immer `sudo -u postern`.
:::
::: os windows
Führe Befehle in PowerShell als Administrator aus. Das Programm liest
`C:\ProgramData\Postern\Hub\hub.env` selbst und sieht deshalb denselben Hub wie der Dienst:

```powershell
& "C:\Program Files\Postern Hub\postern-hub.exe" doctor
```

Für einen Befehl, der den gestoppten Hub braucht:

```powershell
Stop-Service PosternHub
& "C:\Program Files\Postern Hub\postern-hub.exe" restore --from C:\ProgramData\Postern\Hub\data\backups\backup-20261205-030000
Start-Service PosternHub
```

Dateien, die die Befehle im Datenordner anlegen, erben dessen Berechtigungen, damit der Dienst sie
verwenden kann. Eine neue Schlüsseldatei von `keygen` oder `rotate-key` können nur SYSTEM,
Administratoren und das Konto des Hubs lesen.
:::
::: os desktop
Die Desktop-App hat keine Kommandozeile für ihren integrierten Hub. Einrichtung, Nutzer und
Einstellungen funktionieren in der App selbst. Siehe [Desktop-App](../apps/desktop.md).

Brauchst du trotzdem einen Befehl wie `doctor` oder `backup`, beende zuerst die App und starte
dann die mitgelieferte Binärdatei (`hub` im Ordner `hub` der Ressourcen der App, `hub.exe` unter
Windows) mit den Ordnern der App:

```sh
cd ~/Library/Application\ Support/Postern
/Applications/Postern.app/Contents/Resources/hub/hub doctor --data-dir hub-data --key-file hub-key/hub.key
```

Unter Linux ist der Ordner `~/.config/Postern`, unter Windows `%APPDATA%\Postern`.
:::

Auf dieser Seite zeigen die Beispiele den bloßen Befehl (`postern-hub doctor`). Setze das Präfix
für deine Installationsmethode davor.

## Regeln für die Kommandozeile

```text
postern-hub [command] [arguments] [global flags]
```

- Der Befehl kommt zuerst. Ohne Befehl (oder wenn das erste Argument mit `-` beginnt) ist der
  Befehl `serve`.
- Globale Flags dürfen überall **nach** dem Befehl stehen. `postern-hub --data-dir /srv/d doctor`
  schlägt mit `error: unexpected arguments: [doctor]` fehl, weil `--data-dir` den Befehl zu `serve`
  gemacht hat. Schreibe `postern-hub doctor --data-dir /srv/d`.
- Flags funktionieren als `--flag value` und `--flag=value`. Ein einzelner Strich (`-flag`)
  funktioniert ebenfalls.
- `-h` oder `--help` an beliebiger Stelle gibt die allgemeine Hilfe aus und endet mit 0. Es gibt
  keine eigene Hilfe pro Befehl, diese Seite ist sie.
- In einem Quellcode-Checkout kann die Binärdatei `hub` heißen (`go run ./cmd/hub doctor`).
  Manche Meldungen nennen das Programm deshalb `hub`.

### Exit-Codes

| Code | Bedeutung |
|---|---|
| `0` | Erfolg. `doctor` mit nur Warnungen endet ebenfalls mit 0. |
| `1` | Jeder Fehler. Die Meldung steht auf der Standardfehlerausgabe als `error: <message>`. |
| `3` | Nur `engine`: Der Hub hat dieses Gerät abgemeldet. |
| `4` | Nur `engine`: Auf dem Datenverzeichnis läuft schon eine andere Engine. |

### Ausgabesymbole

Befehle geben ihre Ergebnisse mit diesen Markierungen auf der Standardausgabe aus: `✓` erledigt
oder in Ordnung, `!` etwas zu beachten oder eine Warnung, `✗` ein Problem (`doctor`), und
eingerückte Zeilen für Details.

## Globale Flags

Diese funktionieren bei jedem Befehl außer `version` und `help`. Zu jedem gehört eine
Umgebungsvariable ([Konfiguration](../configuration.md#kern)). Das Flag hat Vorrang.

| Flag | Variable | Standard | Bedeutung |
|---|---|---|---|
| `--data-dir DIR` | `POSTERN_DATA_DIR` | `./data` | Datenverzeichnis. |
| `--listen ADDR` | `POSTERN_LISTEN` | `:8080` | Adresse, auf der gelauscht wird (`serve`, `engine`). |
| `--public-url URL` | `POSTERN_PUBLIC_URL` | leer | Öffentliche URL des Hubs, zum Beispiel `https://mail.example.com`. |
| `--key-file PATH` | `POSTERN_KEY_FILE` | `<data dir>/hub.key` | Datei mit dem Hauptschlüssel. |
| `--log-level LEVEL` | `POSTERN_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error`. |
| `--dev` | `POSTERN_DEV` | aus | Entwicklungsmodus. `--dev=false` (oder alles außer `true`/`1`) schaltet ihn aus. |
| `--env-file PATH` | `POSTERN_ENV_FILE` | keiner; unter Windows `%ProgramData%\Postern\Hub\hub.env`, wenn sie existiert | Liest die Variablen aus einer Datei `hub.env` (Zeilen `NAME=value`) vor allem anderen. Variablen, die schon in der Umgebung gesetzt sind, haben Vorrang. |

Ein globales Flag am Ende ohne Wert schlägt mit `error: flag --listen needs a value` fehl.

`--env-file` funktioniert auch bei jedem anderen Befehl. Unter Windows liest `engine` die
Standard-`hub.env` nie, und der integrierte Hub der Desktop-App ebenfalls nicht. `POSTERN_LOG_FILE`
(ohne Flag) schickt das Log von `serve` in diese Datei statt auf die Standardfehlerausgabe, bei
20 MB rotiert, mit 3 alten Dateien. Der Windows-Dienst schreibt standardmäßig auf diesem Weg nach
`C:\ProgramData\Postern\Hub\logs\hub.log`.

## Befehle im Überblick

| Befehl | Hub muss gestoppt sein | Was er tut |
|---|---|---|
| [`serve`](#serve) | | Den Hub ausführen (der Standard). |
| [`setup-code`](#setup-code) | nein | Den einmaligen Code für die Ersteinrichtung ausgeben. |
| [`doctor`](#doctor) | nein | Konfiguration, Daten, Schlüssel, Netzwerk, Anbieter und Backups prüfen. |
| [`admin create-user`](#admin-create-user) | nein | Einen Nutzer anlegen. |
| [`admin list-users`](#admin-list-users) | nein | Nutzer auflisten. |
| [`admin reset-password`](#admin-reset-password) | nein | Ein neues Passwort setzen und den Nutzer überall abmelden. |
| [`admin disable-2fa`](#admin-disable-2fa) | nein | Die Zwei-Faktor-Anmeldung mit TOTP für einen Nutzer ausschalten. |
| [`admin delete-user`](#admin-delete-user) | nein | Einen Nutzer und alle seine Daten löschen. |
| [`admin invite`](#admin-invite) | nein | Einen Einladungslink erstellen. |
| [`backup`](#backup) | nein | Ein konsistentes Backup schreiben. |
| [`restore`](#restore) | **ja** | Ein Backup wiederherstellen. |
| [`keygen`](#keygen) | ja, beim Ersetzen eines Schlüssels | Eine Datei mit einem Hauptschlüssel erzeugen. |
| [`rotate-key`](#rotate-key) | **ja** | Alles für einen neuen Hauptschlüssel neu verschlüsseln. |
| [`import-mailmanager`](#import-mailmanager) | **ja** | Die Regeln von MailManager importieren. |
| [`engine`](#engine) | | Eine Geräte-Mail-Engine ausführen (wird von der Desktop-App verwendet). |
| [`version`](#version) | nein | Die Version ausgeben. |
| [`help`](#help) | nein | Die Hilfe ausgeben. |

Befehle, die mit „nein" markiert sind, können neben einem laufenden Hub laufen: Sie öffnen die
Datenbank direkt, und der Hub übernimmt ihre Änderungen.

## serve

```text
postern-hub [serve] [global flags]
```

Führt den Hub aus, bis er `SIGINT` oder `SIGTERM` erhält (oder, mit
`POSTERN_EXIT_ON_STDIN_CLOSE=1`, bis seine Standardeingabe schließt). Er hat keine eigenen
Argumente: Alles andere schlägt mit `error: unexpected arguments: [...]` fehl.

Beim Start legt er das Datenverzeichnis und die Schlüsseldatei an, falls sie fehlen, führt
Datenbank-Migrationen aus (nachdem er ein Backup `pre-migrate-<time>.db` geschrieben hat, wenn die
Datenbank schon existierte), sperrt `<data dir>/hub.lock` und schreibt auf die
Standardfehlerausgabe:

```text
time=2026-12-05T16:35:16.706+01:00 level=INFO msg=starting version="Postern Hub 0.1.0 linux/amd64 go1.27.1" data=/var/lib/postern listen=127.0.0.1:8080
time=2026-12-05T16:35:16.729+01:00 level=WARN msg="This Hub is not set up yet. Open it in a browser and enter the setup code 4C3S-J3Q7-KVXD (also shown by 'postern-hub setup-code')." subsystem=platform setup_code=4C3S-J3Q7-KVXD
time=2026-12-05T16:35:16.730+01:00 level=INFO msg=listening addr=127.0.0.1:8080
```

Die Zeile mit dem Setup-Code erscheint nur, solange der Hub keine Nutzer hat. Beim Beenden
schreibt er `shutting down` und hält innerhalb des Stopp-Zeitlimits an (30 s in der Unit und in
`compose.yaml`).

Als Windows-Dienst (`PosternHub`) läuft er, bis Windows den Dienst stoppt, und schreibt nach
`C:\ProgramData\Postern\Hub\logs\hub.log`. Der Update-Helfer `postern-hub update-apply` läuft dort
als Dienst **Postern Hub updates** (`PosternHubUpdate`), unter Linux als
`postern-hub-update.service`. Er ist nicht dafür gedacht, von Hand gestartet zu werden.

Verwendet schon ein anderer Hub das Datenverzeichnis, endet er mit
`error: the data directory is in use by a running Hub (/var/lib/postern/hub.lock)`.

Beispiel (ein Hub zum lokalen Testen, Daten in `./data`):

```sh
postern-hub serve --listen 127.0.0.1:8080 --data-dir ./data
```

## setup-code

```text
postern-hub setup-code
```

Gibt den einmaligen Code aus, nach dem die Einrichtungsseite fragt, wenn du den ersten
Administrator von einem anderen Computer aus anlegst. Ein Browser auf dem eigenen Rechner des
Hubs, der sich direkt mit dem Hub verbindet (kein Proxy dazwischen), braucht keinen Code. Der Code
wird in `<data dir>/setup-code` gespeichert und gelöscht, sobald der Hub einen Nutzer hat. Gibt es
noch keinen Code, legt dieser Befehl einen an.

Ausgabe (der Code auf der Standardausgabe, der Hinweis auf der Standardfehlerausgabe):

```text
4C3S-J3Q7-KVXD
Enter this code on your Hub's setup page to create the administrator account.
```

Hat der Hub schon Nutzer:

```text
This Hub is already set up: no setup code is needed. Sign in, or create users with 'postern-hub admin create-user'.
```

Auf der Einrichtungsseite werden Buchstaben ohne Rücksicht auf Groß- und Kleinschreibung,
Leerzeichen und Bindestriche verglichen. Siehe [Einrichtung](../setup.md).

## doctor

```text
postern-hub doctor
```

Prüft die Installation und gibt pro Prüfung eine Zeile aus. Er ändert nie etwas: Die Datenbank wird
schreibgeschützt geöffnet. Abschnitte:

| Abschnitt | Prüfungen |
|---|---|
| (erste Zeile) | Die Version. Dann eine Warnung für jede alte `MC_*`-Variable, die von einem abweichenden `POSTERN_*`-Wert überdeckt wird. |
| Data directory | Existiert, ist ein Verzeichnis, Modus (warnt, wenn andere Nutzer es lesen können), beschreibbar, ob ein Hub darauf läuft, freier Speicherplatz (Problem unter 512 MiB, Warnung unter 2 GiB). |
| Database | Von anderen Nutzern lesbar (Warnung), `PRAGMA integrity_check`, angewendete und ausstehende Schema-Migrationen (bei Datenbanken bis 512 MB). |
| Master key | Existiert (ein Problem, wenn sie fehlt, aber eine Datenbank existiert), Modus (ein Problem, wenn andere sie lesen können), normal oder versiegelt, lässt sich mit `POSTERN_KEY_PASSPHRASE` entsperren und entschlüsselt die Geheimnisse dieser Datenbank. |
| Setup | Nur solange es keine Nutzer gibt: zeigt den Setup-Code. |
| Network | `POSTERN_PUBLIC_URL` gesetzt und HTTPS; ruft `<public URL>/api/v1/info` ab (durch Cloudflare Access mit dem konfigurierten Service-Token); Zeitunterschied zu diesem Server; Ablauf des TLS-Zertifikats (Warnung unter 14 Tagen); Datei `POSTERN_TLS_CERT`; Zustand des Push-Relays. |
| Sign-in & providers | Zugangsdaten der Google- und Microsoft-App aus der Umgebung; OIDC-Issuer erreichbar. |
| Backups | Zeitplan, neuestes Backup (Warnung, wenn es älter ist als das Doppelte des Intervalls plus eine Stunde). |

Die letzte Zeile fasst zusammen: `Everything looks good.`, `No problems, 3 warning(s).` oder
`2 problem(s), 1 warning(s).` Bei Problemen ist der Exit-Code 1, und die letzte Zeile auf der
Standardfehlerausgabe lautet `error: doctor found 2 problem(s)`.

Beispielausgabe auf einem neuen Rechner:

```text
Postern Hub 0.1.0 linux/amd64 go1.27.1

Data directory
! /var/lib/postern does not exist yet (the Hub creates it on first start)

Database
! no database at /var/lib/postern/hub.db yet (created on first start)

Master key
! no key file at /var/lib/postern-key/hub.key yet (created on first start)

Setup
! this Hub is not set up yet: run 'postern-hub setup-code' (or start the Hub) for the setup code

Network
! POSTERN_PUBLIC_URL is not set: invite and pairing links use whatever address a browser used, and passkeys only work on localhost
  Push relay disabled (POSTERN_RELAY_URL not set): mobile apps rely on background refresh or UnifiedPush.

Sign-in & providers
  Google OAuth not configured via environment (can also be set in the admin UI)
  Microsoft client not configured via environment (can also be set in the admin UI)
  Single sign-on (OIDC) not configured

Backups
✓ scheduled backups every 24h0m0s, keeping 7, in /var/lib/postern/backups
  No backups yet (run: hub backup)

No problems, 5 warning(s).
```

Jede Meldung und was du dagegen tun kannst: [Doctor](../admin/doctor.md).

## admin create-user

```text
postern-hub admin create-user --email EMAIL --name NAME [--password PASSWORD] [--admin]
```

| Flag | Bedeutung |
|---|---|
| `--email` | Anmeldeadresse (erforderlich). |
| `--name` | Anzeigename (erforderlich, höchstens 100 Zeichen). |
| `--password` | Passwort, mindestens 10 Zeichen. Ohne dieses Flag wird ein starkes erzeugt und ausgegeben. |
| `--admin` | Den Nutzer zum Administrator machen. Der erste Nutzer eines Hubs ist immer Administrator. |

```sh
postern-hub admin create-user --email you@example.com --name "Alex Example" --admin
```

```text
✓ Created admin you@example.com (usr_01m93dh1ewdkz3ekf2wkfwgacp)
  Password: XBLVZ-ADf4E-gZwM2-PW2Nh
  Ask the user to change it after signing in.
```

Ein Passwort, das du mit `--password` angibst, ist in deinem Shell-Verlauf und in der
Prozessliste sichtbar. Nimm lieber das erzeugte. Fehler: `--email: enter a valid email address`,
`--name is required` (auch bei einem Namen mit mehr als 100 Zeichen),
`--password must be at least 10 characters` und eine Meldung, wenn die Adresse schon verwendet
wird.

## admin list-users

```text
postern-hub admin list-users
```

```text
EMAIL            NAME          ROLE   2FA   STATUS  CREATED     ID
you@example.com  Alex Example  admin  totp  active  2026-12-05  usr_01m93dh1ewdkz3ekf2wkfwgacp
sam@example.com  Sam Example   member -     active  2026-12-06  usr_01m93dh6pfazf9rtc9v71trxas
```

`2FA` ist `totp` oder `-`. `STATUS` ist `active`, `disabled` oder `deleting` (Löschung geplant).
Gibt es keine Nutzer, gibt er
`No users yet. Open the web app to run the setup, or: hub admin create-user --admin ...` aus.

## admin reset-password

```text
postern-hub admin reset-password --email EMAIL [--password PASSWORD]
```

Setzt ein neues Passwort, meldet den Nutzer auf jedem Gerät ab und hält das Ereignis in seinem
Sicherheitsprotokoll fest. Ohne `--password` wird ein temporäres Passwort erzeugt:

```sh
postern-hub admin reset-password --email sam@example.com
```

```text
✓ Password reset for sam@example.com; all of their devices were signed out.
  Temporary password: Qjwz7-Uvq5B-jxJ33-2tXKS
```

Fehler: `--email is required`, `no user with email sam@example.com`,
`--password must be at least 10 characters`.

## admin disable-2fa

```text
postern-hub admin disable-2fa --email EMAIL
```

Schaltet die Zwei-Faktor-Anmeldung mit TOTP aus und löscht die Wiederherstellungscodes des
Nutzers, für jemanden, der seine Authenticator-App verloren hat. Passkeys bleiben unberührt. Der
Nutzer kann TOTP unter **Einstellungen → Sicherheit** erneut einrichten.

```text
✓ Two-factor authentication disabled for sam@example.com
```

## admin delete-user

```text
postern-hub admin delete-user --email EMAIL [--yes]
```

Löscht einen Nutzer mit allen seinen Postfächern, E-Mails und Einstellungen. Bei den Mail-Anbietern
wird nichts gelöscht. In einem Terminal fragt der Befehl vorher nach:

```text
Delete sam@example.com and ALL of their mailboxes, mail and settings? This cannot be undone. [y/N]
```

Nur `y` oder `yes` macht weiter. Ohne Terminal (Skripte, `docker compose exec -T`) bricht er mit
`error: aborted (pass --yes to confirm non-interactively)` ab, außer du gibst `--yes` an.

Der Befehl meldet den Nutzer überall ab und markiert das Konto zur Löschung. Die Daten löscht der
Hub-Prozess:

```text
✓ sam@example.com is signed out everywhere and scheduled for deletion.
  The running Hub deletes the account and its data within a minute.
```

Läuft kein Hub, lautet die zweite Zeile
`The Hub deletes the account and its data when it next starts.` Du kannst den einzigen
Administrator nicht löschen, solange es andere Nutzer gibt:
`This is the only administrator. Make another user an administrator first.`

## admin invite

```text
postern-hub admin invite [--email EMAIL] [--role member|admin]
```

Erstellt einen Einladungslink, 7 Tage gültig. `--email` beschränkt ihn auf eine Adresse, `--role`
ist standardmäßig `member`.

```sh
postern-hub admin invite --email sam@example.com
```

```text
✓ Invite created (member, valid until 2026-12-12T15:35Z)
  https://mail.example.com/invite/PIK_BKtC5hSa91wxJCwx
```

Ohne `POSTERN_PUBLIC_URL` gibt er stattdessen den Pfad aus:

```text
  Open <your Hub address>/invite/_Tbg_VuHNwGA0GMb-1Kh
  (set POSTERN_PUBLIC_URL to get a full link)
```

Fehler: `--role must be member or admin`, `--email: enter a valid email address`. Siehe
[Nutzer](../admin/users.md).

## backup

```text
postern-hub backup [--out DIR]
```

Schreibt ein konsistentes Backup, während der Hub weiterläuft: ein Verzeichnis
`backup-YYYYMMDD-HHMMSS` (UTC) mit `hub.db`, `blobs/` und `manifest.json`.

| Flag | Bedeutung |
|---|---|
| `--out DIR` | In dieses Verzeichnis schreiben statt nach `POSTERN_BACKUP_DIR`. Alte Backups werden (`POSTERN_BACKUP_KEEP`) nur gelöscht, wenn `--out` nicht angegeben ist. |

```sh
postern-hub backup
```

```text
✓ Backup written to /var/lib/postern/backups/backup-20261205-153524 (957.0 KiB)
! The master key file /var/lib/postern-key/hub.key is NOT included. Back it up separately: without it the backup cannot be decrypted.
```

Schlägt vor dem ersten Start mit `no Hub database at /var/lib/postern/hub.db` fehl. Siehe
[Backups](../admin/backups.md).

## restore

```text
postern-hub restore --from PATH [--yes]
```

Ersetzt die Datenbank und die Blobs durch ein Backup. **Stoppe zuerst den Hub**, sonst:
`error: the data directory is in use by a running Hub: stop the Hub before restoring`.

| Flag | Bedeutung |
|---|---|
| `--from PATH` | Ein Backup-Verzeichnis (`backup-...`), oder eine reine Datenbankdatei, die auf `.db` endet, wie `pre-migrate-20261205-030000.db` (dann wird nur die Datenbank wiederhergestellt). Erforderlich. |
| `--yes` | Nicht nachfragen. Ohne Terminal ist `--yes` erforderlich. |

Er fragt `Replace the Hub data in /var/lib/postern with <path>? [y/N]`, prüft die Integrität des
Backups, verschiebt die aktuelle `hub.db` (mit `-wal` und `-shm`) und `blobs/` nach
`<data dir>/pre-restore-<time>/` und kopiert dann das Backup hinein:

```text
✓ Restored /var/lib/postern/backups/backup-20261205-153524
  The previous database and blobs were kept in /var/lib/postern/pre-restore-20261205-153543
  Make sure /var/lib/postern-key/hub.key is the key file that belongs to this backup.
```

Fehler: `--from is required`, `<path> does not look like a backup (no hub.db)`,
`backup database is damaged: ...`. Lösche das Verzeichnis `pre-restore-*`, sobald der
wiederhergestellte Hub funktioniert.

## keygen

```text
postern-hub keygen [--sealed] [--force]
```

Schreibt eine neue Hauptschlüsseldatei nach `POSTERN_KEY_FILE`. Du brauchst den Befehl selten: Der
Hub legt beim ersten Start eine normale Schlüsseldatei an. Verwende ihn, um vor dem ersten Start
einen **versiegelten** Schlüssel zu erzeugen.

| Flag | Bedeutung |
|---|---|
| `--sealed` | Schützt die Schlüsseldatei mit einer Passphrase: `POSTERN_KEY_PASSPHRASE`, wenn gesetzt (mindestens 12 Zeichen), sonst fragt er im Terminal zweimal nach. Der Hub braucht dann bei jedem Start `POSTERN_KEY_PASSPHRASE`. |
| `--force` | Überschreibt eine vorhandene Schlüsseldatei. Die alte wird vorher als `hub.key.bak-<time>` gesichert. **Mit dem alten Schlüssel verschlüsselte Daten werden unlesbar.** Braucht den gestoppten Hub. Um die Schlüssel eines Hubs in Betrieb zu wechseln, verwende `rotate-key`. |

```sh
postern-hub keygen --sealed
```

```text
New passphrase (min. 12 characters):
Repeat the passphrase:
✓ New sealed (set POSTERN_KEY_PASSPHRASE when starting the Hub) key file written to /var/lib/postern-key/hub.key
! Back up this file separately from the data directory and its backups.
```

Fehler: `a key file already exists at <path>; refusing to overwrite it (use 'hub rotate-key' to change keys)`,
`a passphrase is needed: set POSTERN_KEY_PASSPHRASE or run in a terminal`,
`the passphrase must be at least 12 characters`, `the passphrases do not match`.

## rotate-key

```text
postern-hub rotate-key [--sealed]
```

Erzeugt einen neuen Hauptschlüssel und verschlüsselt den Datenschlüssel jedes Nutzers und jedes
Geheimnis des Hubs damit neu. Die E-Mails selbst werden nicht neu geschrieben. **Stoppe zuerst den
Hub.** Ist der aktuelle Schlüssel versiegelt, liest er `POSTERN_KEY_PASSPHRASE` oder fragt mit
`Passphrase for <path>:` nach.

| Flag | Bedeutung |
|---|---|
| `--sealed` | Versiegelt die neue Schlüsseldatei mit einer Passphrase (`POSTERN_KEY_PASSPHRASE` oder eine Abfrage, mindestens 12 Zeichen). |

```text
✓ Rotated the master key: 2 secret(s) re-sealed, user keys re-wrapped.
  New key: /var/lib/postern-key/hub.key (old key kept as /var/lib/postern-key/hub.key.bak)
! Back up the new key file now. Older backups still need the OLD key: keep it with them.
```

Der neue Schlüssel wird nach `hub.key.new` geschrieben, bevor sich die Datenbank ändert. Geht
mittendrin etwas schief, sagt der Fehler, welche Datei die Datenbank jetzt braucht. Bewahre beide
Dateien auf. Siehe [Verschlüsselung](../security/encryption.md).

## import-mailmanager

```text
postern-hub import-mailmanager <mailmanager.db> [--user EMAIL] [--dry-run]
```

Importiert die Regeln einer MailManager-Datenbank als Postern-Regeln im Modus **Test**. Jedes
MailManager-Postfach wird dem Postern-Postfach mit derselben Adresse zugeordnet. Regeln von
Postfächern ohne Entsprechung werden übersprungen. Ein erneuter Lauf fügt nur Neues hinzu.
**Stoppe zuerst den Hub**, sonst:
`the data directory is in use by a running Hub (...): stop the Hub, run the import, then start the Hub again`.

| Argument | Bedeutung |
|---|---|
| `<mailmanager.db>` | Pfad zur SQLite-Datenbank von MailManager, schreibgeschützt geöffnet. Erforderlich. |
| `--user EMAIL` | Der Postern-Nutzer, für den importiert wird. Nötig, wenn der Hub mehrere Nutzer hat. |
| `--dry-run` | Nur melden, was importiert würde. |

```sh
postern-hub import-mailmanager /srv/mailmanager/mailmanager.db --user you@example.com --dry-run
```

Der Bericht listet die zugeordneten Postfächer auf, dann die Regeln unter **Would be imported (in Test
mode)** oder **Imported (in Test mode)**, **Already imported earlier (left as they are)** und
**Skipped** (mit dem Grund), was nie importiert wird (aufgefangene E-Mails, Warnkanäle, das
Aktivitätsprotokoll, MailManager-Nutzer) und eine Zeile mit den Zahlen, zum Beispiel
`4 imported, 0 already there, 1 skipped.`

Fehler: `<path> does not look like a MailManager database (no rules and accounts tables)`,
`this Hub has several users (...): choose one with --user`, `no Postern user <email>`,
`this Hub has no users yet`. Vollständige Anleitung: [Import aus MailManager](../rules/mailmanager.md).

## engine

```text
postern-hub engine --hub URL --data-dir DIR [--listen ADDR] [--token-file PATH] [--device-name NAME]
```

Führt eine Geräte-Mail-Engine im Direktmodus aus: Sie synchronisiert die E-Mails eines Nutzers
direkt von den Anbietern, spiegelt Einstellungen vom Hub und stellt die Web-App und die API lokal
bereit. Die Desktop-App startet sie für dich, von Hand führst du sie nur für die Entwicklung aus.
Entwurf: [DIRECT-MODE.md](../../dev/DIRECT-MODE.md).

| Flag | Bedeutung |
|---|---|
| `--hub URL` | Der Hub, mit dem sich die Engine verbindet. Erforderlich. |
| `--data-dir DIR` | Das eigene Datenverzeichnis der Engine (oder `POSTERN_DATA_DIR`). Erforderlich: Der Standard `./data` wird abgelehnt, ebenso ein Datenverzeichnis eines Hubs (eins mit `hub.db`), weil die Engine ihr Verzeichnis löscht, wenn sie abgemeldet wird. |
| `--listen ADDR` | Lokale Adresse. Standard `127.0.0.1:0` (ein freier Port), nicht das `:8080` des Hubs. |
| `--token-file PATH` | Liest das Hub-Token des Geräts aus dieser Datei. Sonst kommt es aus `POSTERN_HUB_TOKEN`. |
| `--device-name NAME` | Gerätename. |

`--token` und `--hub-token` werden abgelehnt: `the Hub token is never accepted on the command line;
set POSTERN_HUB_TOKEN or use --token-file`. Die Gateway-Header kommen aus
`POSTERN_HUB_EDGE_HEADERS`.

Die Standardausgabe enthält nur JSON-Ereigniszeilen, Logs gehen auf die Standardfehlerausgabe:

```text
{"event":"ready","url":"http://127.0.0.1:52144","token":"<local token>"}
{"event":"signedOut"}
```

`signedOut` heißt, dass der Hub das Gerät widerrufen hat: Die Engine löscht ihr Datenverzeichnis
und endet mit dem Code 3. Eine zweite Engine auf demselben Verzeichnis endet sofort mit dem Code 4
(`another mail engine is running on <dir>`). Sie stoppt bei `SIGINT`, `SIGTERM` oder wenn ihre
Standardeingabe (eine Pipe vom übergeordneten Prozess) schließt.

```sh
POSTERN_HUB_TOKEN="$(cat ~/token)" postern-hub engine --hub https://mail.example.com --data-dir ~/postern-engine
```

## version

```text
postern-hub version
```

```text
Postern Hub 0.1.0 (c4d3244f0a1b) built 2026-12-05T10:00:00Z linux/amd64 go1.27.1
```

Die Version stammt aus dem Build (`git describe` bei `scripts/build-hub.sh`, `dev` bei einem
einfachen `go build`). Commit und Datum fehlen, wenn sie unbekannt sind.

## help

```text
postern-hub help
```

Gibt die allgemeine Hilfe aus (dasselbe wie `-h`). Ein unbekannter Befehl gibt
`error: unknown command "frob" (run 'hub help')` mit einer kurzen Befehlsliste aus und endet mit 1.
