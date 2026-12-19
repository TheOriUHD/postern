---
description: Wo der Postern Hub sein Log je nach Installationsart ablegt, Log-Ebenen und -Formate, was geloggt wird und was nicht, das Sicherheitslog pro Konto, nützliche Filter und was in einen Fehlerbericht gehört.
sidebar: Logs
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Logs

Der Hub schreibt, was er tut, in seine Standardfehlerausgabe (stderr). Wo das landet, hängt
davon ab, wie du ihn installiert hast. Diese Seite zeigt, wo du nachsiehst, wie du das Log
ausführlicher oder knapper machst, was der Hub darin weglässt und was du einem Fehlerbericht
beilegen solltest.

## Wo das Log liegt

::: os docker
Docker sammelt die Ausgabe des Containers:

```sh
cd ~/postern
docker compose logs -f hub
```

`-f` folgt neuen Zeilen; lass es weg, um die vorhandenen Zeilen auszugeben und zu beenden.
Mit `--since 1h` und `--tail 200` begrenzt du die Ausgabe.
:::
::: os debian fedora raspi
systemd leitet die Ausgabe ins Journal:

```sh
sudo journalctl -u postern-hub -f
```

`-f` folgt neuen Zeilen. `-b` beschränkt auf den aktuellen Systemstart, `--since "1 hour ago"` auf
einen Zeitraum, `-n 200` auf die letzten 200 Zeilen.
:::
::: os windows
Der Windows-Dienst schreibt das Log in eine Datei:
`C:\ProgramData\Postern\Hub\logs\hub.log`. Um ihr zu folgen, nutze PowerShell als Administrator:

```powershell
Get-Content C:\ProgramData\Postern\Hub\logs\hub.log -Wait -Tail 50
```

`-Wait` folgt neuen Zeilen; lass es weg, um die letzten 50 Zeilen auszugeben und zu beenden.

Im selben Ordner liegen `update.log` (der Dienst **Postern Hub updates**) sowie `hub-crash.log` und
`update-crash.log`, die die Ausgabe bei einem Absturz auffangen. Der Hub schreibt nicht in das
Windows-Ereignisprotokoll. Mit `POSTERN_LOG_FILE` in `hub.env` verlegst du das Log in eine andere
Datei.
:::
::: os desktop
Die Desktop-App schreibt die Ausgabe des eingebauten Hubs nach `logs/hub.log` im Datenordner der
App (`~/Library/Application Support/Postern`, `%APPDATA%\Postern` oder `~/.config/Postern`).
**Hilfe → Log-Ordner öffnen** öffnet den Ordner. Jeder Start des Hubs fügt eine Zeile wie
`--- 2026-12-05T15:33:52.000Z starting ...` hinzu, jedes Ende `--- hub exited code=0 signal=null`.

Im selben Ordner liegen `desktop.log` (die App selbst) und `mail.log` (Mails abrufen und senden
auf diesem Computer).
:::

## Ebenen und Formate

| Variable | Standard | Werte |
|---|---|---|
| `POSTERN_LOG_LEVEL` | `info` | `debug`, `info`, `warn` (oder `warning`), `error`. Alles andere gilt als `info`. Das Flag `--log-level` bewirkt dasselbe. |
| `POSTERN_LOG_FORMAT` | `text` | `text` oder `json`. Alles andere gilt als `text`. |

`POSTERN_DEV=1` hebt `info` auf `debug` an, lockert aber auch Sicherheitsprüfungen: Nutze es
deshalb nie nur dafür.

| Ebene | Was du siehst |
|---|---|
| `error` | Was fehlgeschlagen ist und Aufmerksamkeit braucht: ein fehlgeschlagenes geplantes Backup, eine Anfrage mit Serverfehler, ein Teilsystem, das angehalten hat. |
| `warn` | Probleme, die der Hub umgeht: eine fehlgeschlagene Postfach-Synchronisierung, die wiederholt wird, der Einrichtungscode beim ersten Start, eine ignorierte alte `MC_*`-Einstellung, ein nicht erreichbarer Anmeldeanbieter. |
| `info` | Normale Ereignisse: Start, Listen-Adresse, Hub eingerichtet, Backup geschrieben, Nutzer gelöscht, Änderungen am Mail-Kopiemodus, Beenden. |
| `debug` | Details zur Fehlersuche, etwa jeder Synchronisierungsschritt jedes Postfachs mit seiner Dauer. Sehr gesprächig: Schalte es nur ein, solange du suchst. |

Das Format `text` ist eine Zeile pro Ereignis mit `key=value`-Paaren:

```text
time=2026-12-05T16:33:52.555+01:00 level=INFO msg=starting version="Postern Hub 0.9.0 linux/arm64 go1.27.1" data=/var/lib/postern listen=127.0.0.1:8080
time=2026-12-05T16:33:52.590+01:00 level=INFO msg=listening addr=127.0.0.1:8080
```

Das Format `json` schreibt dasselbe als ein JSON-Objekt pro Zeile (`{"time":"...","level":"INFO","msg":"starting",...}`),
für Log-Sammler wie Loki, Vector oder Elasticsearch. Die Desktop-App startet ihren eingebauten
Hub immer mit `json`.

So änderst du sie:

::: os docker
`POSTERN_LOG_FORMAT` kommt in `~/postern/.env`. `POSTERN_LOG_LEVEL` reicht `compose.yaml` nicht
durch; trage es in `~/postern/compose.override.yaml` ein:

```yaml
services:
  hub:
    environment:
      POSTERN_LOG_LEVEL: debug
```

```sh
cd ~/postern
docker compose up -d
```
:::
::: os debian fedora raspi
Setze sie in `/etc/postern/hub.env`:

```ini
POSTERN_LOG_LEVEL=debug
POSTERN_LOG_FORMAT=text
```

```sh
sudo systemctl restart postern-hub
```
:::
::: os windows
Setze sie in `C:\ProgramData\Postern\Hub\hub.env`:

```ini
POSTERN_LOG_LEVEL=debug
POSTERN_LOG_FORMAT=text
```

```powershell
Restart-Service PosternHub
```
:::
::: os desktop
Die App bietet dafür keine Einstellung. Der eingebaute Hub loggt auf `info` im Format `json`.
:::

Stelle die Ebene wieder auf `info`, wenn du mit `debug` fertig bist.

## Was das Log enthält und was nicht

Der Hub schreibt kein Zugriffslog: Einzelne Anfragen werden nicht geloggt, nur Anfragen, die mit
einem Serverfehler scheitern (`request failed` mit Methode, Pfad und Fehler; nie mit
Query-String oder Body).

Nie geloggt werden:

- Passwörter, Zwei-Faktor-Codes, Wiederherstellungscodes und Sitzungs-Tokens;
- Postfach-Passwörter, App-Passwörter und OAuth-Access- oder -Refresh-Tokens;
- der Master-Key, seine Passphrase und das Google-Client-Secret;
- Nachrichteninhalte: Betreffzeilen, Texte und Anhänge.

Geloggt wird dies, also lies das Log, bevor du es teilst:

- interne IDs von Personen und Postfächern (`user=usr_...`, `mailbox=mbx_...`);
- Fehlermeldungen von Mail-Anbietern, die den Namen deines Mailservers oder eine Postfachadresse
  enthalten können;
- einige E-Mail-Adressen: die Adresse des Admins bei der Einrichtung des Hubs sowie die alte und
  die neue Adresse, wenn ein Microsoft-Postfach auf seine eigene Adresse umbenannt wird;
- das Datenverzeichnis, die Listen-Adresse und der Aussteller (Issuer) des Single Sign-on;
- der **Einrichtungscode**, solange der Hub noch kein Konto hat (`This Hub is not set up yet. Open it in a
  browser and enter the setup code ...`). Wer das Log vor der Einrichtung lesen kann, kann den
  Hub übernehmen. Halte das Log also privat, bis die Einrichtung abgeschlossen ist.

Fehlgeschlagene Anmeldungen stehen nicht im Log des Hubs. Werkzeuge wie fail2ban finden dort
nichts; der Hub begrenzt Anmeldeversuche selbst (siehe [Ratenlimits](sign-in.md#ratenlimits)).

## Das Sicherheitslog in der App

Jede Person hat ihr eigenes Log der Kontoereignisse unter **Einstellungen → Sicherheit → Letzte
Sicherheitsaktivitäten**. Es zeigt die letzten 50 Ereignisse, jeweils mit Gerätename, IP-Adresse
und, wo vorhanden, einem Detail. Fehlgeschlagene Anmeldungen sind hervorgehoben. Der Hub
bewahrt die Ereignisse eines Jahres pro Person auf und löscht ältere einmal am Tag.

| Angezeigt als | Wann |
|---|---|
| Angemeldet | Eine Anmeldung per Passwort, Passkey, Single Sign-on, Einrichtung, Registrierung oder Kopplung (die Methode steht im Detail) |
| Fehlgeschlagener Anmeldeversuch | Ein falsches Passwort oder ein falscher Code, oder eine Passwort-Anmeldung bei einem Konto ohne Passwort |
| Abgemeldet | Das Gerät hat sich selbst abgemeldet |
| Gerät verbunden | Ein neues Gerät wurde mit einem Kopplungscode freigegeben |
| Gerät abgemeldet | Ein Gerät wurde unter **Einstellungen → Geräte** abgemeldet |
| Passwort geändert | Von der Person selbst, von einem Admin (**von einem Administrator zurückgesetzt**) oder auf dem Server (**mit hub admin reset-password zurückgesetzt**) |
| Zwei-Faktor-Authentifizierung eingeschaltet / ausgeschaltet | Einschließlich **mit hub admin disable-2fa deaktiviert** |
| Passkey hinzugefügt / entfernt | Mit dem Namen des Passkeys |
| Postfach hinzugefügt / entfernt | Mit der Postfachadresse |
| Einstellungen exportiert | **Einstellungen → Konto → Deine Daten → Herunterladen** |
| Postfach-Anmeldedaten an eines deiner Geräte gesendet | Eine Desktop- oder Mobil-App hat die Zugangsdaten des Postfachs geholt, um Mails direkt abzurufen |
| Kontoaktivität | Andere Ereignisse, etwa eine Änderung der Anmelde-E-Mail-Adresse |

Admins sehen die Sicherheitslogs anderer Personen nicht. Jede Person kann ihr eigenes mit ihrem
Datenexport herunterladen. Die Regel-Engine hat ein eigenes Log: siehe [Regelaktivität](../rules/activity.md).

## Nützliche Filter

::: os docker
```sh
cd ~/postern
docker compose logs --since 24h hub | grep -E 'level=(WARN|ERROR)'
docker compose logs hub | grep 'mailbox sync failed'
docker compose logs hub | grep -E 'backup (written|failed)'
```

Mit `POSTERN_LOG_FORMAT=json` kann `jq` nach Feldern filtern:

```sh
docker compose logs --no-log-prefix hub | jq -c 'select(.level == "ERROR")'
```
:::
::: os debian fedora raspi
```sh
sudo journalctl -u postern-hub --since "2 hours ago" | grep 'mailbox sync failed'
sudo journalctl -u postern-hub | grep -E 'backup (written|failed)'
```

Der Hub schreibt alles in die Standardfehlerausgabe, deshalb gibt journald jeder Zeile dieselbe
Priorität, und `journalctl -p warning` findet die Warnungen des Hubs nicht. Filtere die Ebene
mit `grep`:

```sh
sudo journalctl -u postern-hub --since today | grep -E 'level=(WARN|ERROR)'
```
:::
::: os windows
In PowerShell als Administrator. `hub.log*` durchsucht auch die älteren, rotierten Dateien:

```powershell
Select-String -Path C:\ProgramData\Postern\Hub\logs\hub.log* -Pattern 'level=(WARN|ERROR)'
Select-String -Path C:\ProgramData\Postern\Hub\logs\hub.log* -Pattern 'mailbox sync failed'
Select-String -Path C:\ProgramData\Postern\Hub\logs\hub.log* -Pattern 'backup (written|failed)'
```

Mit `POSTERN_LOG_FORMAT=json` filterst du nach Feldern:

```powershell
Get-Content C:\ProgramData\Postern\Hub\logs\hub.log | ConvertFrom-Json | Where-Object level -eq 'ERROR'
```
:::
::: os desktop
Auf macOS oder Linux im Terminal:

```sh
cd ~/Library/Application\ Support/Postern/logs
grep -E '"level":"(WARN|ERROR)"' hub.log
```

Unter Linux heißt der Ordner `~/.config/Postern/logs`.
:::

Meldungen, die du kennen solltest:

| Meldung | Bedeutung |
|---|---|
| `mailbox sync failed` | Ein Postfach ließ sich nicht synchronisieren. Der Hub versucht es mit Verzögerung erneut (`retry=`). Der Teil `err=` ist die Antwort des Anbieters. |
| `mailbox sync rate limited` | Der Anbieter hat den Hub gebeten, langsamer zu werden. Er wartet und macht dann weiter. |
| `scheduled backup failed` | Es wurde kein Backup geschrieben. Oft ein voller Datenträger oder ein Backup-Ordner, in den der Hub nicht schreiben kann. |
| `backup written` | Ein geplantes Backup ist fertig, mit Pfad und Dauer. |
| `oidc discovery failed`, `oidc id token rejected` | Probleme mit Single Sign-on; siehe [Anmeldemethoden](sign-in.md#single-sign-on-oidc). |
| `legacy setting ignored: the POSTERN_ name is set too, with another value` | Eine alte `MC_*`-Variable wird überschrieben. Siehe [Von MailClient umziehen](../migrating-from-mailclient.md). |
| `web push unavailable` | Browser-Benachrichtigungen ließen sich nicht einrichten; alles andere funktioniert. |
| `request failed` | Eine Anfrage ist mit einem Serverfehler gescheitert. Melde das bitte zusammen mit den Zeilen davor und danach. |

## Log-Rotation

::: os docker
Dockers Standardtreiber `json-file` rotiert nicht. Begrenze ihn in
`~/postern/compose.override.yaml`:

```yaml
services:
  hub:
    logging:
      driver: json-file
      options:
        max-size: 10m
        max-file: "5"
```

```sh
cd ~/postern
docker compose up -d
```

Oder lege dieselben Standardwerte für alle Container in `/etc/docker/daemon.json` fest.
:::
::: os debian fedora raspi
journald rotiert selbstständig, innerhalb der Grenzen in `/etc/systemd/journald.conf` (`SystemMaxUse=`,
`MaxRetentionSec=`). `journalctl --disk-usage` zeigt, wie viel Platz das Journal belegt. Für den
Hub musst du nichts einrichten.
:::
::: os windows
Der Hub rotiert `hub.log` selbst: Bei 20 MB benennt er sie in `hub.log.1` um (die neueste ältere
Datei), behält 3 alte Dateien und beginnt eine neue. Du musst nichts einrichten.
:::
::: os desktop
Wenn die App den Hub startet und `hub.log` größer als 10 MB ist, benennt sie die Datei in
`hub.log.1` um (und ersetzt eine ältere) und beginnt eine neue.
:::

## Was in einen Fehlerbericht gehört

1. Die Hub-Version (`postern-hub version` oder **Einstellungen → Admin → Status → Version**) und
   die Installationsart.
2. Die Ausgabe von `postern-hub doctor` ([Doctor](doctor.md)).
3. Die Log-Zeilen von einer Minute vor dem Problem bis eine Minute danach, auf Ebene `info`, oder
   auf `debug`, wenn du es reproduzieren kannst.
4. Was du getan hast, was du erwartet hast und was stattdessen passiert ist, mit dem genauen Text
   aller Meldungen.

Durchsuche den Text vor dem Veröffentlichen nach deinen E-Mail-Adressen, Mailserver-Namen, deiner
Domain und dem Einrichtungscode und ersetze sie durch Platzhalter wie `you@example.com` und
`mail.example.com`. Eröffne ein Issue unter github.com/TheOriUHD/postern/issues. Melde
Sicherheitsprobleme privat, wie unter [Sicherheit](../security.md) beschrieben.
