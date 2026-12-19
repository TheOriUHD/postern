---
description: Für Hubs, die vor der Umbenennung von MailClient zu Postern installiert wurden - was sich geändert hat, was unverändert weiterläuft und wie du auf die neuen Namen umziehst, wenn du möchtest.
sidebar: Von MailClient umziehen
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Von MailClient umziehen

Postern hieß früher MailClient. Diese Seite ist für Hubs und Apps, die vor der Umbenennung
installiert wurden. Sie listet auf, was umbenannt wurde, was bewusst unverändert blieb und wie du
eine bestehende Installation auf die neuen Namen umziehst.

**Nichts davon ist Pflicht.** Ein Postern Hub betreibt eine bestehende MailClient-Installation
unverändert weiter: Er liest weiterhin die alten `MC_*`-Umgebungsvariablen, die alten Pfade
funktionieren weiter, wenn deine Konfiguration auf sie zeigt, Daten und Master-Key müssen nicht
umgewandelt werden, und vor der Umbenennung gebaute Apps können sich weiterhin anmelden. Benenne
um, wenn es dir passt, oder nie.

MailClient hatte nie veröffentlichte Releases, also wurde deine Installation aus dem Quellcode
gebaut (oder aus einem Paket oder Image, das du selbst gebaut hast). Postern wird veröffentlicht:
Die Schritte unten nutzen das veröffentlichte Docker-Image und bauen den nativen Hub aus dem
Quellcode, damit der Umzug nah an dem bleibt, was du hast. Sobald du auf Postern bist, kannst du
jederzeit zum Installer wechseln (siehe [Upgrades](admin/upgrades.md)).

## Was umbenannt wurde

| | Vorher | Jetzt |
|---|---|---|
| Hub-Programm | `mailclient-hub` | `postern-hub` |
| systemd-Unit | `mailclient-hub.service` | `postern-hub.service` |
| Konfigurationsdatei | `/etc/mailclient/hub.env` | `/etc/postern/hub.env` |
| Datenverzeichnis | `/var/lib/mailclient` | `/var/lib/postern` |
| Schlüsselverzeichnis | `/var/lib/mailclient-key` | `/var/lib/postern-key` |
| Systembenutzer | `mailclient` | `postern` |
| Umgebungsvariablen des Hubs | `MC_*` | `POSTERN_*` (`MC_*` werden weiter gelesen) |
| Variablen für Compose und Installer | `MAILCLIENT_VERSION`, `MAILCLIENT_BIND`, `MAILCLIENT_DOMAIN`, `MAILCLIENT_REPO` | `POSTERN_*` (alte Namen werden weiter gelesen) |
| Variablen der Desktop-App | `MAILCLIENT_THEME`, `MAILCLIENT_DEVTOOLS`, `MAILCLIENT_DISABLE_UPDATES` | `POSTERN_*` (alte Namen werden weiter gelesen) |
| Docker-Image | `ghcr.io/mailclient/hub` | `ghcr.io/theoriuhd/postern-hub` |
| Befehl im Image | `mailclient-hub` | `postern-hub` (`mailclient-hub` funktioniert weiter) |
| Docker-Compose-Projekt und Volumes | `mailclient`, `mailclient_mailclient-data`, `mailclient_mailclient-key` | `postern`, `postern_postern-data`, `postern_postern-key` |
| Link-Schema der App | `mailclient://` | `postern://` (`mailclient://` wird weiter akzeptiert) |
| App-ID für iOS und Android | `dev.mailclient.app` | `app.postern` |
| App-ID für den Desktop | `app.mailclient.desktop` | `app.postern.desktop` |
| Datenordner der Desktop-App | `MailClient` | `Postern` (der alte Ordner wird genutzt, bis ein neuer existiert) |

Bewusst unverändert, damit bestehende Installationen und Apps weiter miteinander sprechen: die
HTTP-API, der Header `X-MC-Client`, die Cookies `mc_session`, `mc_oidc` und `mc_local`, das Format
der Master-Key-Datei (ein versiegelter Schlüssel beginnt weiter mit
`mailclient-hub-sealed-key-v1:`), die IMAP-Keywords `$MC_<tag>`, die Tags auf deinem Mailserver
speichern, und die Datenbanken, die die Apps auf jedem Gerät führen.

### So werden die alten Variablennamen gelesen

Zu jeder `POSTERN_*`-Variable liest der Hub auch den `MC_*`-Namen mit derselben Endung
(`MC_PUBLIC_URL` für `POSTERN_PUBLIC_URL`). Der neue Name gewinnt, wenn beide gesetzt sind. Sind
beide auf unterschiedliche Werte gesetzt, loggt der Hub `legacy setting ignored: the POSTERN_ name is set too, with
another value` mit dem ignorierten Namen, und `postern-hub doctor` warnt:

```text
! MC_DATA_DIR is ignored: POSTERN_DATA_DIR is set too, with another value (rename the old MC_* lines in your env file)
```

Das ist wichtig bei der neuen systemd-Unit, die `POSTERN_DATA_DIR`, `POSTERN_KEY_FILE` und
`POSTERN_LISTEN` als Standardwerte setzt. Eine alte Zeile `MC_DATA_DIR` würde dann ignoriert, und
der Hub würde mit einem leeren Datenverzeichnis und einem neuen Schlüssel starten. Benenne die
Variablen deshalb immer um, wenn du auf die neue Unit wechselst.

## Reihenfolge beim Upgrade

1. **Aktualisiere zuerst den Hub.** Ein Postern Hub akzeptiert Anmeldungen von alten und neuen
   Apps. Ein älterer Hub kennt das Schema `postern://` nicht, deshalb können sich neue Apps dort
   nicht anmelden.
2. Aktualisiere danach die Apps.

Erstelle vor allem anderen ein Backup des Datenverzeichnisses und eine Kopie des Schlüssels (siehe
[Backups und Wiederherstellung](admin/backups.md)).

## Der Hub

::: os debian fedora raspi
### Vom Installer umziehen lassen (am einfachsten)

Der Installer erkennt einen Dienst `mailclient-hub` und zieht ihn für dich auf Postern um: Daten,
Schlüssel, Einstellungen (`MC_*` wird zu `POSTERN_*`) und die Art, wie der Hub erreichbar ist,
werden übernommen, und ab dann aktualisiert sich der Hub selbst. Er behält eine Kopie der alten
Datenbank, des Schlüssels und der Einstellungen und stellt den alten Hub wieder her, falls der neue
nicht startet. Was er im Einzelnen tut, steht unter [Upgrades](admin/upgrades.md).

```sh
curl -fsSL https://updates.posternmail.app/install | sudo sh -s -- --update
```

Als root angemeldet, zum Beispiel in einem Proxmox-Container ohne `sudo`? Lass `sudo` weg.

Die beiden folgenden Abschnitte tun dasselbe von Hand.

### Alles lassen, wie es ist

Baue Postern und lege das Programm dorthin, wo das alte lag. Unit, env-Datei, Pfade und Benutzer
bleiben, und der Hub liest die `MC_*`-Namen wie zuvor aus `/etc/mailclient/hub.env`. Baue wie in
[Hub einrichten](setup.md) (`scripts/build-hub.sh` in einem Checkout von
github.com/TheOriUHD/postern), dann:

```sh
sudo systemctl stop mailclient-hub
grep ExecStart /etc/systemd/system/mailclient-hub.service /usr/lib/systemd/system/mailclient-hub.service /lib/systemd/system/mailclient-hub.service 2>/dev/null
sudo install -m 0755 hub/bin/postern-hub /usr/bin/mailclient-hub
sudo systemctl start mailclient-hub
sudo -u mailclient sh -c 'set -a; . /etc/mailclient/hub.env; exec mailclient-hub doctor'
```

Nimm den Pfad, den `grep` in der `install`-Zeile zeigt (`/usr/bin/mailclient-hub` für das alte
Paketlayout, `/usr/local/bin/mailclient-hub` für das alte Installationsskript). Spätere Upgrades
laufen genauso.

### Auf die neuen Namen umziehen

Tu das bei gestopptem Hub und behalte das Archiv aus Schritt 1, bis der Hub wieder fehlerfrei
läuft.

1. Stoppe den alten Hub und archiviere Daten, Schlüssel und Konfiguration:

   ```sh
   sudo systemctl disable --now mailclient-hub
   sudo tar -C / -czf /root/mailclient-before-postern.tgz var/lib/mailclient var/lib/mailclient-key etc/mailclient
   ```

2. Installiere Postern wie in [Hub einrichten](setup.md): das Programm unter
   `/usr/local/bin/postern-hub`, den Benutzer `postern`, `/etc/postern/hub.env` und die Unit
   `postern-hub.service`. **Starte ihn nicht** und öffne nicht den Einrichtungsassistenten.

3. Verschiebe Daten und Schlüssel und übergib sie dem neuen Benutzer:

   ```sh
   sudo rm -rf /var/lib/postern /var/lib/postern-key
   sudo mv /var/lib/mailclient /var/lib/postern
   sudo mv /var/lib/mailclient-key /var/lib/postern-key
   sudo chown -R postern:postern /var/lib/postern /var/lib/postern-key
   ```

   Die erste Zeile entfernt die leeren Verzeichnisse, die eine frische Installation vielleicht
   angelegt hat. Prüfe vorher mit `sudo ls /var/lib/postern`, wenn du nicht sicher bist, dass sie
   leer sind.

4. Übernimm deine Einstellungen mit den neuen Namen und Pfaden:

   ```sh
   sudo cp /etc/mailclient/hub.env /etc/postern/hub.env
   sudo sed -i -e 's/^\(#\?\)MC_/\1POSTERN_/' -e 's#/var/lib/mailclient#/var/lib/postern#g' -e 's#/etc/mailclient#/etc/postern#g' /etc/postern/hub.env
   sudo chown root:postern /etc/postern/hub.env
   sudo chmod 0640 /etc/postern/hub.env
   ```

5. Prüfe, dann starte:

   ```sh
   sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub doctor'
   sudo systemctl enable --now postern-hub
   ```

   `doctor` muss unter **Master key** `matches the database` zeigen und keine Zeile
   `MC_... is ignored`.

6. Entferne die alte Unit, das alte Programm und den alten Benutzer:

   ```sh
   sudo rm -f /etc/systemd/system/mailclient-hub.service /usr/local/bin/mailclient-hub /usr/bin/mailclient-hub
   sudo systemctl daemon-reload
   sudo userdel mailclient
   ```

   Wenn du ein selbst gebautes Paket installiert hattest, entferne es mit
   `sudo apt remove mailclient-hub` oder `sudo dnf remove mailclient-hub`, statt seine Dateien
   zu löschen.

Wenn du eine Reverse-Proxy-Konfiguration aus `deploy/` nutzt, erwähnen nur ihre Kommentare die
env-Datei; der Proxy selbst braucht keine Änderung.
:::
::: os docker
Das Postern-Image enthält weiterhin einen Befehl `mailclient-hub` und liest die `MC_*`-Variablen,
deshalb läuft eine bestehende `compose.yaml` mit nur dem geänderten Image weiter. Der Wechsel auf
die neue `compose.yaml` ist genauso einfach, weil man ihr sagen kann, dass sie deine alten Volumes
nutzen soll.

1. Hol dir das Postern-Image (`ghcr.io/theoriuhd/postern-hub`, veröffentlicht für amd64 und arm64):

   ```sh
   docker pull ghcr.io/theoriuhd/postern-hub:latest
   ```

2. Stoppe das alte Projekt (die Volumes bleiben) und suche die Volume-Namen heraus:

   ```sh
   cd ~/mailclient
   docker compose down
   docker volume ls
   ```

   Sie heißen `mailclient_mailclient-data` und `mailclient_mailclient-key`, wenn der alte
   Projektordner `mailclient` hieß. Das Präfix ist der alte Projektname.

3. Lege den neuen Projektordner mit der neuen `compose.yaml` und einer `.env` an, die auf die
   alten Volumes zeigt:

   ```sh
   mkdir -p ~/postern
   curl -fsSLo ~/postern/compose.yaml https://raw.githubusercontent.com/TheOriUHD/postern/main/deploy/docker/compose.yaml
   cp ~/mailclient/.env ~/postern/.env
   ```

   Bearbeite dann `~/postern/.env`: Benenne die Variablen in `POSTERN_*` um (das alte
   `MAILCLIENT_DOMAIN`, `MAILCLIENT_BIND`, `MC_PUBLIC_URL` und ähnliche werden weiter gelesen, aber
   die neuen Namen sind klarer) und ergänze:

   ```ini
   POSTERN_VERSION=latest
   POSTERN_DATA_VOLUME=mailclient_mailclient-data
   POSTERN_KEY_VOLUME=mailclient_mailclient-key
   ```

   Variablen, die in der alten `compose.yaml` unter `environment:` standen, kommen in
   `~/postern/compose.override.yaml` (siehe [Konfiguration](configuration.md)).

4. Starte und prüfe:

   ```sh
   cd ~/postern
   docker compose up -d
   docker compose exec hub postern-hub doctor
   ```

   `doctor` muss unter **Master key** `matches the database` zeigen.

Sobald alles läuft, kann `~/mailclient` weg. Behalte die Volumes: Sie enthalten jetzt die Daten
des Postern Hubs.
:::
::: os windows
Betrifft dich nicht: MailClient hatte keine Windows-Installation, also gibt es keinen Dienst zum
Umziehen. Ein Hub, den du unter Windows selbst gebaut hast und von Hand startest, läuft mit seinen
`MC_*`-Variablen weiter. Um ihn zu einem Windows-Dienst zu machen, installiere mit
[Einrichtung unter Windows](setup-windows.md) und bring dann Daten und Schlüssel herüber, wie
[Backups und Wiederherstellung](admin/backups.md) es beschreibt.
:::
::: os desktop
Der eingebaute Hub der Linux-App braucht nichts: Installiere die umbenannte App, und Daten,
Schlüssel und Einstellungen kommen mit (siehe [Die Apps](#die-apps)).
:::

## Die Apps

- **Web-App:** Wird von deinem Hub ausgeliefert. Sie zeigt nach dem Hub-Upgrade den neuen Namen.
  Du musst nichts tun.
- **Linux-App:** Die umbenannte App nutzt weiter den alten Datenordner `MailClient` (Hubs,
  Einstellungen, Daten und Schlüssel des eingebauten Hubs und die Mails, die auf diesem Computer
  liegen), solange kein Ordner `Postern` existiert. Sie fragt vielleicht einmal nach der Anmeldung
  an deinem Hub, weil der Schlüsselspeicher des Systems an den Namen der App gebunden ist.
- **Mac und Windows:** Die nativen Apps sind neue Apps. Installiere sie von der
  [Download-Seite](https://posternmail.app/download/) und melde dich an deinem Hub an; entferne
  danach die alte MailClient-Desktop-App.
- **iOS und Android:** Die App hat eine neue ID (`app.postern`) und wird deshalb neben der alten
  installiert. Auf iPhone und iPad lädst du sie aus dem [App Store](https://apps.apple.com/app/id6843372124).
  Melde sie neu an (zum Beispiel mit einem Code unter **Einstellungen → Geräte → Gerät
  verbinden**, siehe [Kopplung](apps/pairing.md)) und entferne dann die alte App. Bis dahin
  funktioniert die alte App mit einem aktualisierten Hub weiter.

Entwickler mit einem lokalen Ordner `apps/mobile/ios` oder `apps/mobile/android`: Erzeuge ihn nach
dem Pull neu, denn Bundle-ID, Schema und Icons kommen aus `app.json`
(`npx expo prebuild --clean`).

## Zurückrollen

Die Umbenennung ändert weder die Datenbank noch die Schlüsseldatei. Um zurückzugehen, stoppe den
Hub, lege das alte Programm zurück (und, falls du sie verschoben hast, die Pfade aus deinem
Archiv) und starte die alte Unit oder das alte Projekt wieder. Hat der Postern Hub in der
Zwischenzeit neue Datenbank-Migrationen angewendet, stelle zuerst die `pre-migrate-*.db`
wieder her, die er geschrieben hat (siehe [Upgrades](admin/upgrades.md#zurück-zur-alten-version)).
