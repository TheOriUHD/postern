---
description: Wie der Hub Daten im Ruhezustand mit einem Hauptschlüssel und Schlüsseln pro Nutzer verschlüsselt, was verschlüsselt ist und was nicht, versiegelte Schlüsseldateien, Schlüsselrotation und was die Apps auf Geräten speichern.
sidebar: Verschlüsselung im Ruhezustand
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Verschlüsselung im Ruhezustand

Diese Seite erklärt, welche Daten der Hub auf der Festplatte verschlüsselt, mit welchen
Schlüsseln, wo diese Schlüssel liegen und was passiert, wenn du sie verlierst. Sie behandelt
auch, was die Desktop- und mobilen Apps auf deinen Geräten speichern.

## Die Schlüssel

Der Hub nutzt zwei Ebenen von Schlüsseln. Die gesamte Verschlüsselung ist AES-256-GCM, das
auch jede Änderung an den verschlüsselten Daten erkennt.

| Schlüssel | Was es ist | Wo er liegt |
|---|---|---|
| **Hauptschlüssel** | Ein zufälliger 256-Bit-Schlüssel, der beim ersten Start des Hubs erzeugt wird. | In der Schlüsseldatei (`POSTERN_KEY_FILE`), außerhalb des Datenordners. |
| **Datenschlüssel des Nutzers** | Ein zufälliger 256-Bit-Schlüssel pro Nutzer, der mit dem Konto erzeugt wird. | In `hub.db` (Tabelle `user_keys`), mit dem Hauptschlüssel verschlüsselt. |

Der Hauptschlüssel verschlüsselt die Datenschlüssel der Nutzer und einige Geheimnisse, die für
den ganzen Hub gelten. Jeder Datenschlüssel eines Nutzers verschlüsselt dessen Zugangsdaten,
Nachrichtendateien und andere private Daten. Außerdem ist jedes verschlüsselte Element daran
gebunden, was es ist (zum Beispiel „die Zugangsdaten von Postfach `mbx_123`" oder „der Text von
Nachricht `msg_456`"), sodass sich ein verschlüsselter Wert nicht an eine andere Stelle kopieren
und dort entschlüsseln lässt.

Die Schlüsseldatei liegt absichtlich getrennt: Eine Kopie des Datenordners oder eines Backups
verrät ohne die Schlüsseldatei nichts von den verschlüsselten Daten.

Wo die Schlüsseldatei bei jeder Installationsmethode liegt:

::: os docker
Im Volume `postern_postern-key`, im Container unter `/key/hub.key`. Die Daten liegen im
getrennten Volume `postern_postern-data` (`/data`).
:::
::: os debian fedora raspi
`/var/lib/postern-key/hub.key`, neben (nicht in) dem Datenordner `/var/lib/postern`.
Beide Ordner haben den Modus 0700 und gehören dem Nutzer `postern`; die Datei hat den Modus 0600.
:::
::: os windows
`C:\ProgramData\Postern\Hub\key\hub.key`, neben (nicht in) dem Datenordner
`C:\ProgramData\Postern\Hub\data`. Nur SYSTEM, Administratoren und das Dienstkonto des Hubs,
`NT SERVICE\PosternHub`, können einen der beiden Ordner öffnen.
:::
::: os desktop
`hub-key/hub.key` im Datenordner der Linux-App, `~/.config/Postern`, neben `hub-data/`. Die App
legt sie an und verwaltet sie.
:::

## Was verschlüsselt ist

### Mit dem Datenschlüssel des Nutzers verschlüsselt

| Daten | Wo |
|---|---|
| Zugangsdaten der Postfächer: Passwörter, App-Passwörter, OAuth-Zugriffs- und Refresh-Tokens | `hub.db` |
| Nachrichtentexte (Text und HTML) und Rohnachrichten (`.eml`) | Dateien unter `blobs/mail/<user>/` im Datenordner |
| Vom Anbieter geholte Anhänge | Dateien unter `blobs/` |
| Dateien, die du beim Schreiben einer E-Mail hochlädst | Dateien unter `blobs/` |
| Kopien von E-Mails, die Regeln aufbewahren („erfasste E-Mails") | Dateien unter `blobs/` |
| TOTP-Geheimnisse und Passkey-Zugangsdaten | `hub.db` |
| Geheimnisse für Regel-Warnungen und Webhooks sowie API-Schlüssel der KI-Hilfe | `hub.db` |
| Temporäre Daten einer laufenden Anmeldung am Postfach (OAuth) | `hub.db` |

### Mit dem Hauptschlüssel verschlüsselt

| Geheimnis | Name in `hub.db` (Tabelle `kv`) |
|---|---|
| OAuth-Client-Secret von Google, wenn es im Admin-Bereich gesetzt ist | `secret:google_client_secret` |
| Privater Web-Push-Schlüssel (VAPID) | `secret:vapid_private` |
| Der Signaturschlüssel des Bildproxys | `secret:proxy_key` |
| Das Secret des Push-Relays | `secret:relay` |

### Auf andere Weise geschützt

| Daten | Schutz |
|---|---|
| Passwörter der Hub-Konten | Argon2id-Hashes, nicht umkehrbar. |
| Sitzungs-Tokens | Es wird nur ein Hash gespeichert. |
| Wiederherstellungscodes | Es werden nur Hashes gespeichert. |

### Nicht auf Anwendungsebene verschlüsselt

Diese Daten liegen unverändert in `hub.db`, weil der Hub sie für Listen, Sortierung, Suche und
Regeln braucht:

- Metadaten der Nachrichten: Absender und Empfänger, Betreff, Datum, Markierungen, Ordner,
  Labels, der kurze Vorschautext (Snippet) und die Header `Message-ID` und References.
- Der Suchindex. Er behält den Text selbst nicht, enthält aber die Wörter deiner Nachrichten
  und verrät damit, was in ihnen steht.
- Entwürfe und E-Mails, die auf das Senden warten: Empfänger, Betreff und Text.
- Kontakte, Identitäten und Signaturen, Vorlagen, Regeln, Einstellungen, Bereiche und Labels.
- Gerätenamen, Push-Tokens, das Protokoll der Sicherheitsaktivität.

Wer `hub.db` lesen kann, erfährt, mit wem du schreibst, worüber und wann. Um das gegen eine
gestohlene Festplatte zu schützen, nutze Festplatten- oder Volume-Verschlüsselung (LUKS,
FileVault, BitLocker) auf dem Rechner. Siehe die [Härtungs-Checkliste](hardening.md).

## Während der Hub läuft

Der Hauptschlüssel und die Datenschlüssel der Nutzer liegen im Arbeitsspeicher, solange der Hub
läuft. Zugangsdaten werden nur entschlüsselt, wenn der Hub mit einem Anbieter spricht, und sie
werden nie geloggt. Die Web-App bekommt sie nie.

Die Verschlüsselung im Ruhezustand schützt also eine Kopie der Festplatte, ein Backup oder
einen gestohlenen Datenordner ohne Schlüssel. Sie schützt nicht vor jemandem mit Root-Zugriff
auf dem laufenden Rechner.

Bei Postern+ dürfen die Dienste, die deinen Entsperrschlüssel verarbeiten, keinen Swap nutzen
und schreiben keine Speicherabbilder. So landet der Schlüssel nicht aus dem Arbeitsspeicher auf
der Festplatte des Servers.

Wenn wir deinen Postern+ Hub aktualisieren, startet er neu. Für diesen Moment behält das System
des Servers die entsperrten Schlüssel im Arbeitsspeicher, verschlüsselt mit dem Schlüssel des
Hubs, damit weiter neue Mails ankommen. Sie landen nie auf der Festplatte und gelten 15 Minuten
nach dem Herunterfahren des Hubs nicht mehr. Nach einem Neustart des ganzen Servers bleibt dein
Hub gesperrt und ruft keine neuen Mails ab, bis du Postern auf einem deiner Geräte öffnest.

## Einen Nutzer löschen

Wenn du einen Nutzer löschst (der Nutzer selbst unter **Einstellungen → Konto → Konto löschen**
oder ein Admin), werden seine Daten und sein umhüllter Datenschlüssel gelöscht. Alles, was
irgendwo noch für ihn verschlüsselt ist, wird unlesbar („Crypto-Shredding").

> [!WARNING]
> Backups, die vor dem Löschen gemacht wurden, enthalten den umhüllten Datenschlüssel und die
> Daten dieses Nutzers weiterhin. Zusammen mit der Schlüsseldatei lassen sie sich
> wiederherstellen. Um einen Nutzer vollständig zu löschen (zum Beispiel für eine
> DSGVO-Anfrage), lösche auch die Backups, die ihn enthalten, oder lass sie ablaufen. Siehe
> [Backups](../admin/backups.md).

## Schlüsseldatei sichern

> [!CAUTION]
> Ohne die Schlüsseldatei lässt sich nichts Verschlüsseltes wiederherstellen: nicht die
> Zugangsdaten der Postfächer, nicht die gespeicherten Nachrichten, nicht die Anhänge. Die
> Backups von Postern (`postern-hub backup` und die geplanten) enthalten sie absichtlich
> **nicht**.

Bewahre eine Kopie der Schlüsseldatei an einem anderen Ort auf als deine Daten-Backups, zum
Beispiel in einem Passwortmanager oder auf einem Offline-USB-Stick.

Fehlt die Schlüsseldatei beim Start des Hubs, erstellt der Hub eine **neue** Schlüsseldatei und
startet trotzdem, aber nichts, was mit dem alten Schlüssel verschlüsselt war, lässt sich lesen:
Postfächer können sich nicht verbinden, gespeicherte Nachrichten lassen sich nicht öffnen, und
das Log zeigt `web push unavailable`. Hast du die ursprüngliche Schlüsseldatei noch, stoppe den
Hub sofort, lege das Original an seinen Platz (ersetze die neue) und starte ihn erneut.

Ist die Schlüsseldatei verloren und du hast keine Kopie:

- Alles, was der Hub verschlüsselt hat, ist für immer unlesbar.
- Deine E-Mails selbst sind nicht verloren. Sie liegen weiterhin bei deinen Anbietern. Richte
  einen neuen Hub ein (neuer Datenordner und Schlüssel), füge deine Postfächer erneut hinzu, und
  der Hub synchronisiert sie neu. Verloren sind Daten, die nur der Hub hatte: erfasste E-Mails
  aus Regeln, nicht gesendete Uploads, TOTP- und Passkey-Registrierungen und alles, was die
  verschlüsselten Felder enthielten.
- `postern-hub doctor` meldet einen fehlenden Schlüssel neben einer vorhandenen Datenbank als
  `key file ... is missing but a database exists: restore the key file from your backup` und
  einen Schlüssel, der nicht passt, als `... does not match this database (cannot decrypt ...):
  wrong key file?`.

## Schlüsseldatei mit einer Passphrase versiegeln

Eine einfache Schlüsseldatei schützt Backups des Datenordners. Kommt jemand an die Daten und
die Schlüsseldatei (zum Beispiel an ein vollständiges Festplatten-Image), kann er alles
entschlüsseln. Eine **versiegelte** Schlüsseldatei ist selbst mit einer Passphrase
verschlüsselt (Schlüsselableitung mit Argon2id), eine gestohlene Schlüsseldatei ist ohne die
Passphrase also nutzlos.

Der Hub liest die Passphrase nur aus der Umgebungsvariable `POSTERN_KEY_PASSPHRASE`.
`postern-hub serve` fragt sie nicht ab. Ist die Schlüsseldatei versiegelt und die Variable
fehlt, stoppt der Hub mit `vault: key file is sealed; set POSTERN_KEY_PASSPHRASE`; eine falsche
Passphrase ergibt `vault: wrong passphrase for sealed key file`.

> [!IMPORTANT]
> Versiegeln hilft nur, wenn die Passphrase nicht auf derselben Festplatte liegt wie die
> Schlüsseldatei. Eine Passphrase in `hub.env` oder `.env` daneben bringt keinen zusätzlichen
> Schutz.

Passphrasen müssen mindestens 12 Zeichen lang sein. CLI-Befehle wie `backup` oder `rotate-key`
fragen sie in einem Terminal ab, wenn die Variable nicht gesetzt ist; `doctor` tut das nicht und
warnt, dass die Schlüsseldatei versiegelt ist.

### Bestehenden Schlüssel versiegeln: mit `--sealed` rotieren

Um den Schlüssel eines laufenden Hubs zu versiegeln, erstellst du mit `rotate-key --sealed`
(unten) einen neuen versiegelten Schlüssel. `keygen --sealed` ist für einen neuen Hub gedacht,
der noch keine Schlüsseldatei hat; es weigert sich, einen bestehenden Schlüssel zu
überschreiben.

### Neuen Hub mit versiegeltem Schlüssel starten

Vor dem ersten Start:

::: os docker
```sh
cd ~/postern && docker compose run --rm hub keygen --sealed
```

Der Befehl fragt zweimal nach der Passphrase. Um den Hub zu starten, reichst du die Variable
über `~/postern/compose.override.yaml` durch und nimmst den Wert beim Start aus deiner Shell:

```yaml
services:
  hub:
    environment:
      POSTERN_KEY_PASSPHRASE: ${POSTERN_KEY_PASSPHRASE:-}
```

```sh
read -rs POSTERN_KEY_PASSPHRASE && export POSTERN_KEY_PASSPHRASE
cd ~/postern && docker compose up -d
unset POSTERN_KEY_PASSPHRASE
```

Setze die Variable vor jedem weiteren `docker compose up -d` auf dieselbe Weise. Ohne sie
erstellt Compose den Container mit einer leeren Passphrase neu, und der Hub stoppt mit dem
Fehler zum versiegelten Schlüssel.

Docker hält die Umgebung eines Containers in seiner Konfiguration auf der Festplatte des Hosts
(sichtbar mit `docker inspect`). Unter Docker schützt ein versiegelter Schlüssel deshalb Kopien
des Schlüssel-Volumes und von Backups, aber nicht ein vollständiges Image der Festplatte des
Hosts.
:::
::: os debian fedora raspi
```sh
sudo install -d -m 0700 -o postern -g postern /var/lib/postern-key
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub keygen --sealed'
```

Der Befehl fragt zweimal nach der Passphrase. Um den Hub zu starten, ohne die Passphrase auf
die Festplatte zu schreiben, übergibst du sie für den Start an den Speicher von systemd und
entfernst sie danach wieder:

```sh
read -rs PASS && sudo systemctl set-environment POSTERN_KEY_PASSPHRASE="$PASS" && unset PASS
sudo systemctl start postern-hub
sudo systemctl unset-environment POSTERN_KEY_PASSPHRASE
```

Der Preis: Nach einem Neustart des Rechners oder einem Neustart, nachdem die Variable entfernt
wurde, kann der Hub erst wieder starten, wenn du das erneut tust. Auch die Neustarts durch
`Restart=on-failure` scheitern, solange sie nicht gesetzt ist.
:::
::: os windows
Beim Windows-Dienst nicht sinnvoll. Ein Dienst bekommt seine Umgebung aus `hub.env` oder aus
seinen Einstellungen in der Registry, beides auf derselben Festplatte wie der Schlüssel, die
Passphrase läge also neben dem Schlüssel, den sie schützen soll. Behalte die einfache
Schlüsseldatei, die nur SYSTEM, Administratoren und der Hub lesen können, und schalte BitLocker
für die Festplatte ein.
:::
::: os desktop
Nicht verfügbar. Der eingebaute Hub der Desktop-App nutzt immer eine einfache Schlüsseldatei in
seinem Datenordner. Schütze sie mit der Festplattenverschlüsselung und dem Benutzerkonto deines
Computers.
:::

## Hauptschlüssel rotieren

`postern-hub rotate-key` erstellt einen neuen Hauptschlüssel, verschlüsselt jeden Datenschlüssel
der Nutzer und jedes Geheimnis des Hubs damit neu und tauscht die Schlüsseldateien aus. Tu das,
wenn du glaubst, dass die Schlüsseldatei offengelegt wurde. Mit `--sealed` wird die neue
Schlüsseldatei mit einer Passphrase versiegelt (aus `POSTERN_KEY_PASSPHRASE` oder per Abfrage).

Der Hub muss gestoppt sein; sonst bricht der Befehl mit „stop the Hub before rotating the key"
ab.

::: os docker
```sh
cd ~/postern
docker compose stop hub
docker compose run --rm hub rotate-key
docker compose up -d
```

Hänge `--sealed` hinter `rotate-key`, um den neuen Schlüssel zu versiegeln.
:::
::: os debian fedora raspi
```sh
sudo systemctl stop postern-hub
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub rotate-key'
sudo systemctl start postern-hub
```

Hänge `--sealed` hinter `rotate-key`, um den neuen Schlüssel zu versiegeln.
:::
::: os windows
In PowerShell als Administrator:

```powershell
Stop-Service PosternHub
& "C:\Program Files\Postern Hub\postern-hub.exe" rotate-key
Start-Service PosternHub
```

Die neue Schlüsseldatei können nur SYSTEM, Administratoren und das Konto des Hubs lesen.
:::
::: os desktop
Aus der Desktop-App nicht verfügbar.
:::

Das gibt der Befehl aus:

```text
✓ Rotated the master key: 4 secret(s) re-sealed, user keys re-wrapped.
  New key: /var/lib/postern-key/hub.key (old key kept as /var/lib/postern-key/hub.key.bak)
! Back up the new key file now. Older backups still need the OLD key: keep it with them.
```

> **Prüfen:** Der Hub startet, du kannst eine E-Mail öffnen, und `postern-hub doctor` meldet
> die Schlüsseldatei ohne Fehler.

> **Wenn es nicht geklappt hat:** Schlägt der Befehl auf halbem Weg fehl, nennt seine Meldung,
> welche Datei die Datenbank jetzt nutzt (`hub.key.new` oder `hub.key`). Behalte beide Dateien
> und lösche nichts. Lautet der Fehler `secret ... cannot be decrypted with the current key`,
> gehört die Schlüsseldatei an ihrem Platz nicht zu dieser Datenbank.

Nach einer Rotation:

1. Sichere den neuen `hub.key` sofort.
2. Bewahre den alten Schlüssel (`hub.key.bak`) bei deinen älteren Backups auf: Sie lassen sich
   nur mit ihm wiederherstellen. Entferne `hub.key.bak` danach vom Server, sonst bekommt ein
   Angreifer, der die Festplatte in die Hand bekommt, auch den alten Schlüssel, und jedes alte
   Backup ist wieder lesbar.

## Was die Apps auf deinen Geräten speichern

| App | Was sie speichert | Schutz |
|---|---|---|
| **Web** | Nichts außer dem normalen Cache des Browsers. | Die Sitzung ist ein `HttpOnly`-Cookie, das Skripte auf der Seite nicht lesen können. |
| **Mac** | Ihr Anmelde-Token für den Hub im Anmeldeschlüsselbund. | Schlüsselbund. |
| **Windows** | Ihr Anmelde-Token für den Hub in `%LOCALAPPDATA%\Postern`, mit DPAPI für deinen Windows-Benutzer verschlüsselt. | DPAPI. |
| **Linux** | Ihr Anmelde-Token für den Hub in `hub-tokens.json` im Datenordner der App (nur für den Besitzer lesbar), mit Secret Service oder KWallet verschlüsselt. Bietet der Desktop keinen echten Schlüsselspeicher, bleibt das Token nur im Arbeitsspeicher, und du meldest dich nach einem Neustart neu an. | Schlüsselspeicher des Systems. |
| **Desktop, Direktmodus** | Ihre eigene Mail-Engine im Datenordner der App (`engine/<hub>/` unter Linux, `~/Library/Application Support/Postern/engine` auf dem Mac, `%LOCALAPPDATA%\Postern` unter Windows): eine Datenbank (`engine.db`) mit deinen synchronisierten E-Mails und den vom Hub geholten Zugangsdaten der Postfächer, versiegelt mit einer Schlüsseldatei (`engine.key`) im selben Ordner. | Dein Benutzerkonto und die Festplattenverschlüsselung. Die Engine löscht den Ordner, wenn der Hub das Gerät sperrt. |
| **iOS und Android** | Das Sitzungs-Token im iOS-Schlüsselbund (erst nach dem ersten Entsperren lesbar, nie auf ein anderes Gerät übertragen) oder im Android Keystore (`expo-secure-store`). Der Ordner der Mail-Engine mit E-Mails und versiegelten Zugangsdaten im privaten Speicher der App; unter iOS ist er von iCloud- und Computer-Backups ausgenommen. | Sicherer Speicher des Systems und die Sandbox der App; optionale App-Sperre mit Face ID, Touch ID oder Fingerabdruck. Die Engine löscht ihre Daten, wenn das Gerät gesperrt wird. |

Das Sperren eines Geräts unter **Einstellungen → Geräte** beendet seine Sitzung sofort. Die App
löscht ihre lokalen Daten, sobald sie den Hub das nächste Mal erreicht. Ein Gerät, das nie
wieder online kommt, behält seine lokale Kopie. Ändere deshalb bei einem gestohlenen Gerät auch
die Passwörter deiner Postfächer oder sperre deren App-Passwörter.
