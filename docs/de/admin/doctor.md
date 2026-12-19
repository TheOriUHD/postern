---
description: postern-hub doctor für jede Installationsart ausführen, was jede Prüfung bedeutet und wie du jede Warnung und jedes Problem behebst, Exit-Codes und der Befehl setup-code.
sidebar: Doctor
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Doctor

`postern-hub doctor` prüft Konfiguration, Dateien, Schlüssel, Netzwerk und Backups eines Hubs und
sagt dir, was zu beheben ist. Führe es nach der Installation, nach Änderungen an den
Einstellungen, nach einem Upgrade oder einer Wiederherstellung aus, und immer, wenn etwas
komisch wirkt. Diese Seite listet jede Prüfung mit ihren genauen Meldungen auf. Sie behandelt
auch `postern-hub setup-code`.

## Ausführen

`doctor` liest nur. Es öffnet die Datenbank schreibgeschützt, wendet nichts an und funktioniert,
ob der Hub läuft oder nicht. Es muss mit denselben Einstellungen laufen wie der Hub; das erledigen
die folgenden Befehle.

::: os docker
```sh
cd ~/postern
docker compose exec hub postern-hub doctor
```

Ist der Hub-Container gestoppt, nutze stattdessen `docker compose run --rm hub doctor`.
:::
::: os debian fedora raspi
```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub doctor'
```

Es kommt darauf an, es als Benutzer `postern` auszuführen: Als root oder als du selbst würden die
Prüfungen der Dateirechte und des Schreibzugriffs den falschen Benutzer testen.
:::
::: os windows
In PowerShell als Administrator:

```powershell
& "C:\Program Files\Postern Hub\postern-hub.exe" doctor
```

Es liest `hub.env` selbstständig und prüft damit den installierten Hub. Als Administrator ist
das hier richtig: Unter Windows lesen die Rechteprüfungen die Zugriffslisten der Ordner, und die
sind für alle gleich.
:::
::: os desktop
Aus der App nicht verfügbar. Die App meldet Probleme ihres eingebauten Hubs selbst, und
`logs/hub.log` im Datenordner der App enthält die Details (siehe [Logs](logs.md)).

Wenn du dich im Terminal wohlfühlst, kannst du das Programm ausführen, das in der App steckt.
Unter macOS:

```sh
/Applications/Postern.app/Contents/Resources/hub/hub doctor --data-dir ~/Library/Application\ Support/Postern/hub-data --key-file ~/Library/Application\ Support/Postern/hub-key/hub.key
```

Unter Windows und Linux liegt das Programm als `resources/hub/hub` (unter Windows `hub.exe`) im
Installationsordner der App.
:::

## Die Ausgabe lesen

```text
Postern Hub 0.9.0 linux/arm64 go1.27.1

Data directory
✓ /var/lib/postern (mode 0700)
  A Hub is currently running on this data directory.
✓ 21.2 GiB of free disk space

Database
✓ /var/lib/postern/hub.db (48.3 MiB), integrity check passed
✓ schema up to date (21 migrations)

Master key
✓ /var/lib/postern-key/hub.key (plain, matches the database)

Network
✓ https://mail.example.com is reachable (Hub 0.9.0)
✓ TLS certificate for mail.example.com valid until 2027-02-11
  Push relay disabled (POSTERN_RELAY_URL not set): mobile apps rely on background refresh or UnifiedPush.

Sign-in & providers
✓ Google OAuth client configured (POSTERN_GOOGLE_CLIENT_ID)
  Microsoft client not configured via environment (can also be set in the admin UI)
  Single sign-on (OIDC) not configured

Backups
✓ scheduled backups every 24h0m0s, keeping 7, in /var/lib/postern/backups
✓ newest backup: Sat, 05 Dec 2026 03:30:00 UTC

Everything looks good.
```

| Zeichen | Bedeutung |
|---|---|
| `✓` | Die Prüfung ist bestanden. |
| `!` | Eine Warnung: Es funktioniert, aber etwas fehlt oder wird Ärger machen. |
| `✗` | Ein Problem: Etwas funktioniert nicht und muss behoben werden. |
| (zwei Leerzeichen) | Information, nichts zu tun. |

Die letzte Zeile fasst zusammen: „Everything looks good.“, „No problems, N warning(s).“ oder „N
problem(s), N warning(s).“

## Exit-Codes

| Code | Wann |
|---|---|
| `0` | Keine Probleme. Warnungen ändern den Exit-Code nicht. |
| `1` | Mindestens ein Problem mit `✗`. `doctor` gibt dann zusätzlich `error: doctor found N problem(s)` in die Standardfehlerausgabe aus. Wird auch verwendet, wenn der Befehl selbst nicht laufen kann, zum Beispiel bei einem unbekannten Flag. |

So eignet sich `postern-hub doctor` für ein Monitoring-Skript oder einen Health-Check, der nur bei
echten Problemen fehlschlagen soll.

## Alle Prüfungen

> [!NOTE]
> **Unter Windows** lesen die Rechteprüfungen die Zugriffslisten statt der Modi. Eine gute Zeile
> endet auf `(readable only by the Hub, SYSTEM and Administrators)`; eine Warnung nennt, wer
> sonst noch lesen kann (zum Beispiel `also readable by BUILTIN\Users`), und schlägt vor, den
> Windows-Installer erneut auszuführen oder einen `icacls`-Befehl, den du in PowerShell als
> Administrator ausführst. Bei der Warnung zur Uhrzeit führe `w32tm /resync` als Administrator aus.

### Vor den Abschnitten

| Meldung | Bedeutung und Lösung |
|---|---|
| `! MC_... is ignored: POSTERN_... is set too, with another value (rename the old MC_* lines in your env file)` | Eine alte Variable aus der Zeit vor der Umbenennung ist neben ihrem neuen Namen mit einem anderen Wert gesetzt. Der neue gewinnt. Benenne die alte Zeile um oder entferne sie. Siehe [Von MailClient umziehen](../migrating-from-mailclient.md). |

### Datenverzeichnis

| Meldung | Bedeutung und Lösung |
|---|---|
| `✓ <dir> (mode 0700)` | Das Verzeichnis existiert, und nur sein Besitzer kann es öffnen. |
| `! <dir> does not exist yet (the Hub creates it on first start)` | Normal vor dem ersten Start. Prüfe sonst `POSTERN_DATA_DIR`. |
| `✗ <dir> is not a directory` | `POSTERN_DATA_DIR` zeigt auf eine Datei. |
| `! <dir> is accessible by other users (mode 0755); run: chmod 700 <dir>` | Andere Konten auf dem Rechner können die Dateien auflisten. Führe den angezeigten Befehl aus. |
| `✗ cannot write to <dir>: ...` | Der Benutzer, der `doctor` (und den Hub) ausführt, kann dort nicht schreiben. Korrigiere den Besitzer: `sudo chown -R postern:postern /var/lib/postern`; in Docker muss der Besitzer die uid 10001 sein. |
| `A Hub is currently running on this data directory.` / `No Hub is running on this data directory.` | Ob ein Hub die Sperre des Datenverzeichnisses (`hub.lock`) hält. |
| `✓ N GiB of free disk space` | 2 GiB oder mehr frei. |
| `! only N of free disk space left` | Weniger als 2 GiB. Schaffe bald Platz: Synchronisierung, Backups und Migrationen brauchen Raum. |
| `✗ only N of free disk space left` | Weniger als 512 MiB. Schaffe sofort Platz. |
| `Free disk space: unknown on this platform` | Die Prüfung ist auf diesem System nicht verfügbar. |

### Datenbank

| Meldung | Bedeutung und Lösung |
|---|---|
| `✓ <path> (size), integrity check passed` | Die Integritätsprüfung von SQLite hat nichts gefunden. |
| `! no database at <path> yet (created on first start)` | Normal vor dem ersten Start. |
| `! <path> is readable by other users; run: chmod 600 <path>` | Führe den angezeigten Befehl aus. |
| `✗ cannot open <path>: ...` | Die Datei lässt sich nicht öffnen: Rechte, oder es ist keine Datenbank. |
| `✗ integrity check failed: ...` | Die Prüfung konnte nicht laufen. |
| `✗ integrity check reported damage: ... (restore a backup with 'hub restore')` | Die Datenbank ist beschädigt, meist nach einem vollen Datenträger, einem Stromausfall bei einer schlechten SD-Karte oder einer Kopie, die entstand, während der Hub schrieb. Stelle das neueste Backup wieder her: [Backups und Wiederherstellung](backups.md#wiederherstellen). |
| `✓ schema up to date (N migrations)` | Die Datenbank passt zu dieser Version des Hubs. |
| `! N schema migration(s) pending: ... (applied automatically on next start, after an automatic backup)` | Du hast ein neueres Programm installiert, den Hub aber noch nicht neu gestartet. Starte ihn neu. Siehe [Upgrades](upgrades.md#was-beim-ersten-start-passiert). |
| `N schema migrations applied (pending check skipped: ...)` | Die Prüfung auf ausstehende Migrationen arbeitet mit einer temporären Kopie und wird bei Datenbanken über 512 MB oder bei fehlgeschlagener Kopie übersprungen. |
| `✗ cannot read schema migrations: ...` | Die Datei ist keine Postern-Datenbank oder stark beschädigt. |

### Master-Key

| Meldung | Bedeutung und Lösung |
|---|---|
| `✓ <path> (plain, matches the database)` | Die Schlüsseldatei ist lesbar, gültig und entschlüsselt die Daten dieses Hubs. `sealed` statt `plain` heißt, dass sie mit einer Passphrase geschützt ist. |
| `! no key file at <path> yet (created on first start)` | Normal vor dem ersten Start. |
| `✗ key file <path> is missing but a database exists: restore the key file from your backup` | Ohne den Schlüssel lassen sich die Daten nicht lesen. Spiel deine Kopie von `hub.key` zurück. Würdest du den Hub ohne sie starten, entstünde ein neuer Schlüssel, der nicht zu den Daten passt. |
| `✗ <path> is readable by other users (mode 0644); run: chmod 600 <path>` | Jeder auf dem Rechner könnte den Schlüssel kopieren. Führe den angezeigten Befehl aus. |
| `! <path> is sealed; set POSTERN_KEY_PASSPHRASE to let doctor (and the Hub) unlock it` | Der Schlüssel ist mit einer Passphrase geschützt, die diese Umgebung nicht hat. |
| `✗ cannot read <path>: ...` | Rechte: Der Schlüssel darf nur für den Benutzer des Hubs lesbar sein. |
| `✗ <path>: ...` | Die Datei ist kein gültiger Schlüssel, oder die Passphrase ist falsch. |
| `✗ <path> does not match this database (cannot decrypt ...): wrong key file?` | Der Schlüssel gehört zu einem anderen Hub oder stammt aus der Zeit vor `rotate-key`. Lege den richtigen Schlüssel ab (nach einer Rotation ist der alte `hub.key.bak`). |
| `The key file lives in the data directory. Backups exclude it: keep a separate copy somewhere safe.` | Nur ein Hinweis: `POSTERN_KEY_FILE` liegt im Datenverzeichnis, was bei einem manuell eingerichteten Programm der Standard ist. Bewahre eine Kopie woanders auf. |

### Einrichtung

Dieser Abschnitt erscheint nur, solange der Hub noch kein Konto hat.

| Meldung | Bedeutung und Lösung |
|---|---|
| `! this Hub is not set up yet: open it in a browser and enter the setup code K7QF-2M9X-H4TC` | Öffne den Hub und starte den Einrichtungsassistenten mit diesem Code. Siehe [Hub einrichten](../setup.md). |
| `! this Hub is not set up yet: run 'postern-hub setup-code' (or start the Hub) for the setup code` | Es wurde noch kein Code erstellt. Starte den Hub oder führe `setup-code` aus. |

### Netzwerk

| Meldung | Bedeutung und Lösung |
|---|---|
| `! POSTERN_PUBLIC_URL is not set: invite and pairing links use whatever address a browser used, and passkeys only work on localhost` | Setze `POSTERN_PUBLIC_URL` auf die Adresse, die die Leute benutzen. |
| `! POSTERN_PUBLIC_URL is not HTTPS: passkeys and Google sign-in are unavailable` | Die öffentliche URL nutzt `http://` und ist nicht `localhost`. Siehe [HTTPS](../reach/https.md). |
| `✓ <url> is reachable (Hub <version>)` | `doctor` hat `<url>/api/v1/info` von diesem Rechner abgerufen, und ein Postern Hub hat geantwortet. |
| `✗ <url> is not reachable from this machine: ... (is the Hub running? DNS / firewall / reverse proxy?)` | Die Anfrage ist fehlgeschlagen. Prüfe, ob der Hub läuft, ob der Name auf dem Server selbst aufgelöst wird, und den Proxy. Manche Aufbauten erreichen ihre eigene öffentliche Adresse von innen nicht (kein Hairpin-NAT); dann schlägt diese Prüfung fehl, obwohl Handys durchkommen. |
| `✗ <url> answered, but not with a compatible Postern Hub (apiVersion N)` | An dieser Adresse antwortet etwas anderes, oder ein Hub mit inkompatibler API-Version. |
| `! <url> is behind an access gateway (Cloudflare Access) that turned this check away: set POSTERN_ACCESS_CLIENT_ID and POSTERN_ACCESS_CLIENT_SECRET ...` | Cloudflare Access blockiert auch die Apps. Erstelle ein Service-Token und setze beide Variablen. Siehe [Cloudflare Tunnel](../reach/cloudflare.md). |
| `✗ Cloudflare Access in front of <url> rejected the configured service token (POSTERN_ACCESS_CLIENT_ID): ...` | Das Token steht nicht in der Service-Auth-Richtlinie der Anwendung, oder es ist abgelaufen oder widerrufen worden. |
| `✓ <url> is reachable through Cloudflare Access with the apps' service token (Hub <version>)` | Das Gateway lässt die Apps durch. |
| `! the system clock differs from <url> by N: TOTP codes and TLS may fail (enable NTP)` | Der `Date`-Header der Antwort weicht mehr als eine Minute von der Uhr dieses Rechners ab. Schalte NTP ein (`sudo timedatectl set-ntp true`). |
| `✓ TLS certificate for <host> valid until <date>` | Das Zertifikat, das die öffentliche Adresse vorzeigt. |
| `! TLS certificate for <host> expires in N days (<date>)` | Weniger als 14 Tage übrig. Prüfe, ob die Erneuerung funktioniert (Caddy, Tailscale, dein ACME-Client). |
| `✗ TLS certificate for <host> expired on <date>` | Browser und Apps verweigern die Verbindung. Erneuere es. |
| `✗ TLS connection to <host>:443 failed: ...` | Kein TLS auf diesem Port, ein ungültiges Zertifikat oder der Host ist nicht erreichbar. |
| `✓ / ! / ✗ TLS certificate for <file> ...`, `✗ cannot read POSTERN_TLS_CERT ...`, `✗ POSTERN_TLS_CERT ... is not a PEM certificate` | Dieselben Ablaufprüfungen für eine Zertifikatsdatei, die mit `POSTERN_TLS_CERT` gesetzt ist, und Fehler beim Lesen. |
| `✓ automatic TLS (ACME) for <domain>` | `POSTERN_TLS_DOMAIN` ist gesetzt. |
| `Push relay disabled (POSTERN_RELAY_URL not set): mobile apps rely on background refresh or UnifiedPush.` | Kein Push-Relay. Siehe [Push-Relay](../relay.md). |
| `✓ push relay <url> is healthy` / `✗ push relay <url> is unreachable` | `doctor` hat `/healthz` des Relays abgefragt. |

### Anmeldung und Anbieter

| Meldung | Bedeutung und Lösung |
|---|---|
| `✓ Google OAuth client configured (POSTERN_GOOGLE_CLIENT_ID)` | Über Umgebungsvariablen gesetzt. |
| `! POSTERN_GOOGLE_CLIENT_ID and POSTERN_GOOGLE_CLIENT_SECRET must be set together` | Setze beide oder keine. |
| `Google OAuth not configured via environment (can also be set in the admin UI)` | Information. Ein im Admin-Bereich gespeicherter Client wird hier nicht geprüft. |
| `✓ Microsoft client configured (tenant common)` / `Microsoft client not configured via environment ...` | Dasselbe für Microsoft. |
| `Single sign-on (OIDC) not configured` | Information. |
| `✗ OIDC is partially configured: POSTERN_OIDC_ISSUER and POSTERN_OIDC_CLIENT_ID are required` | Setze beide. |
| `✓ OIDC issuer <url> reachable ("<name>")` | Das Discovery-Dokument des Anbieters lässt sich laden. |
| `✗ OIDC issuer <url> is not reachable: ...` | Prüfe die Issuer-URL und ob dieser Rechner sie erreichen kann. Siehe [Anmeldemethoden](sign-in.md#single-sign-on-oidc). |

`doctor` meldet sich bei keinem Mail-Anbieter an und testet keine Postfächer. Die Tabelle
**Postfächer auf deinem Hub** im Admin-Bereich zeigt den Synchronisierungsstatus jedes Postfachs.

### Backups

| Meldung | Bedeutung und Lösung |
|---|---|
| `✓ scheduled backups every 24h0m0s, keeping 7, in <dir>` | Der Zeitplan, der gerade gilt. |
| `! scheduled backups are disabled (POSTERN_BACKUP_INTERVAL=0)` | Schalte sie ein oder sichere auf anderem Weg. |
| `✓ newest backup: <time>` | Der neueste Ordner `backup-*`. |
| `No backups yet (run: hub backup)` | Normal bei einem neuen Hub: Das erste geplante Backup läuft 5 Minuten nach dem ersten Start. |
| `! the newest backup is from <time>` | Älter als das Doppelte des Intervalls plus eine Stunde. Suche in den [Logs](logs.md) nach `scheduled backup failed`. |

## Datenschutz der Ausgabe

`doctor` gibt keine Passwörter, Tokens, Client-Secrets oder Schlüsselmaterial aus. Es gibt aber
Pfade aus, deine öffentliche URL, die Relay-URL, den Single-Sign-on-Issuer samt Schaltflächenname,
Versionsangaben und, vor der Einrichtung, den **Einrichtungscode**. Entferne, was du lieber für
dich behalten willst, bevor du die Ausgabe postest, und poste sie nie, solange der Einrichtungscode
noch darin steht.

## setup-code

Solange der Hub kein Konto hat, wird Admin, wer den Einrichtungsassistenten als Erstes öffnet.
Ein Hub kann erreichbar sein, bevor du dazukommst: Scanner finden neue HTTPS-Namen innerhalb
von Minuten nach der Ausstellung des Zertifikats. Deshalb fragt der Assistent nach einem
**Einrichtungscode**, den nur lesen kann, wer Zugriff auf den Server hat. Browser auf dem Rechner
des Hubs selbst (`http://localhost:8080` ohne Proxy dazwischen, wie bei der Desktop-App)
brauchen ihn nicht.

Der Hub erzeugt den Code beim ersten Start, speichert ihn in `<data-dir>/setup-code`, loggt ihn bei
jedem Start, bis die Einrichtung abgeschlossen ist, und löscht ihn, sobald das erste Konto
existiert. Er sieht aus wie `K7QF-2M9X-H4TC`; Groß- und Kleinschreibung, Leerzeichen und
Bindestriche spielen beim Eintippen keine Rolle.

::: os docker
```sh
cd ~/postern
docker compose exec hub postern-hub setup-code
```
:::
::: os debian fedora raspi
```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub setup-code'
```
:::
::: os windows
In PowerShell als Administrator:

```powershell
& "C:\Program Files\Postern Hub\postern-hub.exe" setup-code
```
:::
::: os desktop
Nicht nötig: Die App öffnet ihren eingebauten Hub vom selben Rechner aus, was den Code
überspringt.
:::

Der Befehl gibt den Code aus (und erzeugt ihn, falls der Hub noch nicht gestartet ist). Bei einem
Hub, der schon eingerichtet ist, gibt er „This Hub is already set up: no setup code is needed.
Sign in, or create users with 'postern-hub admin create-user'.“ aus. Auch `doctor` zeigt den Code,
in seinem Abschnitt **Setup**.

Wenn der Assistent „That setup code isn't right“ sagt, kopiere den Code noch einmal aus der
Ausgabe des Befehls. Die Einrichtungsseite erlaubt 5 Versuche pro IP-Adresse, danach einen pro
Minute.
