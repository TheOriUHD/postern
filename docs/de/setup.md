---
description: Installiere einen Postern-Hub von Grund auf mit einem Befehl, wähle, wie deine Geräte ihn erreichen, erstelle dein Konto, füge dein erstes Postfach hinzu und hole dir die Apps.
sidebar: Einrichtung
---

# Einrichtung

Der Hub ist der kleine Server, mit dem sich die Apps von Postern verbinden. Er läuft auf einem
Rechner von dir, hält deine Postfächer synchron und speichert deine Einstellungen, Regeln und
Anmeldungen. Diese Anleitung führt dich von einem leeren Rechner bis zu deinem ersten Postfach.
Sie dauert etwa 15 Minuten.

Wenn du lieber einen KI-Coding-Agenten damit beauftragen willst, lies [Einrichten mit einem
KI-Agenten](setup-with-ai.md). Für einen Windows-Rechner gibt es [Einrichtung unter
Windows](setup-windows.md): ein PowerShell-Befehl statt der Schritte 1 bis 3.

## Was du brauchst

**Einen Rechner, der durchläuft.** Regeln, Zurückstellen, geplante Sendungen und
Benachrichtigungen funktionieren nur, solange der Hub läuft. Das geht zum Beispiel mit:

- einem Raspberry Pi 4 oder 5 mit Raspberry Pi OS (64 Bit), am besten mit USB-SSD statt SD-Karte;
- einem alten PC oder Laptop mit Debian oder Ubuntu;
- einem kleinen virtuellen Server (VPS) von einem Hosting-Anbieter, mit 1 GB Arbeitsspeicher
  oder mehr;
- einem NAS, wenn es Docker ausführt und du dich per SSH als Administrator anmelden kannst.

Der Installer unterstützt diese Systeme, auf 64-Bit-Intel oder -AMD (amd64) und 64-Bit-ARM
(arm64):

| System | Versionen |
|---|---|
| Debian | 12 oder neuer |
| Ubuntu | 22.04 oder neuer |
| Raspberry Pi OS | 64 Bit, Bookworm oder neuer |
| Fedora | 40 oder neuer |
| RHEL, Rocky Linux, AlmaLinux | 9 oder neuer |

Rechne mit 1 GB Arbeitsspeicher und ein paar GB freiem Speicherplatz. Mehr dazu:
[Voraussetzungen](requirements.md).

**Ein Terminal auf diesem Rechner** mit einem Nutzer, der `sudo` verwenden darf. Eine
SSH-Anmeldung von deinem eigenen Computer aus reicht.

**Die Passwörter oder App-Passwörter deiner Postfächer.** Manche Anbieter brauchen etwas
Vorbereitung, siehe [Schritt 7](#7-erstes-postfach-hinzufügen).

## 1. Ein Terminal auf dem Rechner öffnen

Setz dich an den Rechner oder melde dich von deinem Computer aus an. Auf macOS, Linux und
Windows ist der Befehl derselbe; ersetze Nutzer und den Namen oder die IP-Adresse des Rechners
durch deine:

```sh
ssh pi@raspberrypi.local
```

> **Prüfen:** Du siehst auf dem Rechner eine Eingabeaufforderung, zum Beispiel
> `pi@raspberrypi:~ $`.

> **Hat es nicht geklappt?** „Could not resolve hostname“ heißt, dein Computer kennt den Namen
> nicht: Nimm stattdessen die IP-Adresse des Rechners (die Geräteliste deines Routers zeigt
> sie). „Connection refused“ heißt, SSH ist auf dem Rechner aus: Auf einem Raspberry Pi
> schaltest du es in den Einstellungen des Raspberry Pi Imager ein oder mit `sudo raspi-config`
> unter **Interface Options**.

## 2. Den Installer ausführen

```sh
curl -fsSL https://updates.posternmail.app/install | sudo sh
```

`sudo` fragt nach deinem Passwort (als root angemeldet, zum Beispiel in einem Proxmox-Container
ohne `sudo`, lässt du es weg). Der Installer sieht sich dann den Rechner an und stellt ein paar
Fragen, eine pro Bildschirm: **Machine**, **Access**, **Options** und **Review**. Nichts
ändert sich, bis du auf dem Bildschirm **Review** bestätigst. Drücke die **Eingabetaste**, um
die vorgeschlagene Antwort zu übernehmen.

Das macht der Installer, wenn du bestätigst:

- installiert Docker, falls du Docker gewählt hast und es fehlt;
- lädt den Hub vom Download-Server von Postern und prüft seine Signatur, sodass nur ein von
  Postern signierter Hub installiert wird ([so funktioniert das](updates.md#woher-updates-kommen));
- startet den Hub und, je nach deinen Antworten, Caddy, Tailscale oder einen Cloudflare Tunnel;
- wartet, bis der Hub antwortet, und zeigt dann seine Adresse und einen Einrichtungscode.

Jeder Befehl, den er ausführt, wird in `/var/log/postern-install.log` protokolliert.

> [!TIP]
> Um den Installer vor dem Ausführen zu lesen, lade ihn zuerst herunter:
>
> ```sh
> curl -fsSLo install.sh https://updates.posternmail.app/install
> less install.sh
> sudo sh install.sh
> ```

> **Prüfen:** Der Bildschirm zeigt **Postern Hub setup** und die Schritte
> **Machine › Access › Options › Review › Install › Finish**, dann eine Zusammenfassung des
> Rechners.

> **Hat es nicht geklappt?** „curl: command not found“ heißt, curl fehlt: Installiere es mit
> `sudo apt install curl` (Fedora und RHEL: `sudo dnf install curl`). „this is a 32-bit ARM
> system“ heißt, der Raspberry Pi läuft mit dem 32-Bit-System: Installiere Raspberry Pi OS
> (64 Bit) und fang neu an.

## 3. Fragen beantworten

### Wie soll der Hub laufen?

| Auswahl | Nimm sie, wenn |
|---|---|
| **Docker (recommended)** | Fast immer. Der Hub läuft in einem Container, und Updates kommen als neue Images. Fehlt Docker, installiert der Installer es mit dem eigenen Skript von Docker. |
| **Native service** | Der Rechner hat wenig Arbeitsspeicher (unter 1 GB) oder du willst kein Docker. Der Hub ist dann ein einzelnes Programm und ein systemd-Dienst namens `postern-hub`. |

Beide aktualisieren sich selbst und behalten dieselben Daten. Später kannst du nicht wechseln,
ohne vorher zu [deinstallieren](#neu-anfangen-oder-hub-entfernen); deine Daten bleiben dabei
erhalten.

### Wie erreichen du und deine Geräte den Hub?

Das legt die Adresse fest, unter der du Postern öffnest. Du kannst sie später ändern, indem du
den Installer erneut ausführst.

| Auswahl | Gut für | Du brauchst |
|---|---|---|
| **This machine's address on your network** | Postern zu Hause auf einem Computer ausprobieren. | Nichts. Aber: nur HTTP ohne Verschlüsselung, also keine Passkeys und keine Anmeldung mit Google, und Smartphones erreichen ihn nur zu Hause. |
| **A domain with HTTPS (Caddy)** | Einen Hub auf einem Server im Internet, unter deiner eigenen Adresse. | Einen Domainnamen, der auf diesen Rechner zeigt, und die Ports 80 und 443 offen zum Internet. |
| **Behind my own reverse proxy** | Du betreibst schon nginx, Caddy, Traefik oder Ähnliches. | Deinen Proxy und eine Domain. Der Installer zeigt, was du im Proxy ergänzen musst. |
| **Only on Tailscale (recommended)** | Die meisten zu Hause. Privat, mit HTTPS, und es funktioniert auch unterwegs auf dem Smartphone. | Ein kostenloses Tailscale-Konto und die Tailscale-App auf jedem Gerät, das Postern nutzt. |
| **Cloudflare Tunnel** | Eine öffentliche Adresse, ohne Ports am Router zu öffnen. | Eine Domain bei Cloudflare. Cloudflare kann den Datenverkehr mitlesen, der hindurchgeht. |

**Unsicher? Nimm Only on Tailscale.** Du brauchst keine Domain und keine offenen Ports, niemand
außerhalb deiner eigenen Geräte erreicht den Hub, und du bekommst HTTPS, das Passkeys und die
Anmeldung mit Google brauchen.

Was jede Auswahl abfragt und was du vorbereiten musst:

- **This machine's address on your network:** die Adresse, die Geräte verwenden. Der Installer
  schlägt die IP-Adresse des Rechners vor. Ein Name, den dein Router vergibt, etwa `hub.lan`,
  funktioniert auch und ist für Android-Smartphones besser ([warum](reach/lan.md#smartphones)).
  Gib dem Rechner in deinem Router eine feste IP-Adresse, damit sich die Adresse nicht ändert.
- **A domain with HTTPS (Caddy):** die Domain, etwa `mail.example.com`, und optional eine
  E-Mail-Adresse für Zertifikatshinweise. Lege vorher einen DNS-Eintrag (A oder AAAA) an, der
  die Domain auf den Rechner zeigen lässt, und leite die Ports 80 und 443 dorthin weiter, wenn
  er hinter einem Router steht. Caddy holt das Zertifikat von Let's Encrypt und erneuert es.
- **Behind my own reverse proxy:** die Domain und ob der Proxy auf diesem oder auf einem
  anderen Rechner läuft. Am Ende zeigt der Installer, was weitergeleitet werden muss, und ein
  fertiges Caddy-Beispiel. Für nginx und Traefik siehe [Reverse-Proxy](reach/reverse-proxy.md).
- **Only on Tailscale:** nichts einzugeben. Schalte zuerst in der Tailscale-Admin-Konsole unter
  [DNS](https://login.tailscale.com/admin/dns) **MagicDNS** und **HTTPS Certificates** ein.
  Ist Tailscale noch nicht auf dem Rechner, installiert der Installer es und zeigt einen Link:
  Öffne ihn und melde dich an. Die Adresse des Hubs ist dann
  `https://<machine>.<tailnet>.ts.net`.
- **Cloudflare Tunnel:** der Hostname und das Token des Tunnels. Erstelle den Tunnel im
  Cloudflare-Dashboard (**Zero Trust**, **Networks**, **Tunnels**) und kopiere das Token aus
  dem Installationsbefehl, den es zeigt. Läuft `cloudflared` schon auf diesem Rechner, lass das
  Token leer. Details: [Cloudflare Tunnel](reach/cloudflare.md).

### Optionen und Zusammenfassung

**Options** fragt nach dem Port des Hubs auf diesem Rechner (8080, sofern ihn nichts anderes
belegt), dem Ordner für die Docker-Dateien (`/opt/postern`) und dem Update-Kanal (**Stable
updates** oder **Beta updates** für neue Versionen etwas früher). **Review** listet auf, was
passieren wird. Drücke die **Eingabetaste**, um zu installieren.

> **Prüfen:** Der letzte Bildschirm sagt **Postern Hub 0.9.1 is running.** (mit der aktuellen
> Version), gefolgt von **Open** mit der Adresse und **Setup code** mit einem Code wie
> `K7QF-2M9X-H4TC`. Schreib den Code auf.

> **Hat es nicht geklappt?** Der Installer zeigt den fehlgeschlagenen Schritt und die letzten
> Zeilen seiner Ausgabe; `/var/log/postern-install.log` enthält alles. Beheb die Ursache und
> führe denselben Befehl noch einmal aus: Er macht da weiter, wo es steht, und behält deine
> Daten. Häufige Ursachen stehen unter [Wenn etwas schiefgeht](#wenn-etwas-schiefgeht).

## 4. Adresse öffnen

Öffne die Adresse aus der Zeile **Open** in einem Browser, auf einem beliebigen Gerät, das den
Hub erreicht:

- **Netzwerkadresse:** ein Gerät im selben Netzwerk.
- **Tailscale:** ein Gerät, das im selben Tailnet angemeldet ist.
- **Domain mit Caddy:** jedes Gerät, sobald der DNS-Eintrag funktioniert. Der erste Besuch kann
  ein paar Sekunden dauern, bis Caddy das Zertifikat hat.
- **Dein eigener Proxy** oder **Cloudflare Tunnel:** erledige zuerst den Schritt, den der
  Installer unter **Point your proxy at the Hub** oder **In Cloudflare** ausgegeben hat.

> **Prüfen:** Du siehst **Richte deinen Hub ein**.

> **Hat es nicht geklappt?** Siehe [Ich komme von einem anderen Gerät nicht auf den
> Hub](troubleshooting.md#ich-komme-von-einem-anderen-gerät-nicht-auf-den-hub).
> Um den Hub sofort auszuprobieren, leite seinen Port per SSH von deinem Computer weiter und
> öffne dort `http://localhost:8080` (der Port funktioniert nur, solange SSH offen bleibt):
>
> ```sh
> ssh -L 8080:127.0.0.1:8080 pi@raspberrypi.local
> ```

## 5. Admin-Konto erstellen

Die Einrichtungsseite hat drei Schritte. Das erste Konto wird zum Administrator des Hubs.

1. **Gib deinem Hub einen Namen.** Tippe einen **Hub-Namen** ein, zum Beispiel „Familie Ellis
   Mail“, und den **Einrichtungscode** vom Installer. Klicke auf **Weiter**.
2. **Erstelle dein Konto.** **Dein Name**, eine **E-Mail** und ein **Passwort** mit mindestens
   10 Zeichen. Die E-Mail ist dein Anmeldename; sie muss kein Postfach sein, das du
   verbindest. Klicke auf **Konto erstellen**.
3. **Füge ein Postfach hinzu.** Klicke auf **Erstes Postfach hinzufügen** oder auf **Vorerst
   überspringen** und mach es später.

Einrichtungscode verloren? So zeigst du ihn noch einmal an:

| Der Hub läuft in | Befehl |
|---|---|
| Docker | `cd /opt/postern && sudo docker compose exec hub postern-hub setup-code` |
| Native service | `sudo cat /var/lib/postern/setup-code` |

> **Prüfen:** Du siehst deinen Posteingang (leer, bis du ein Postfach hinzufügst), und
> **Einstellungen** hat einen Bereich **Admin**.

> **Hat es nicht geklappt?** „Der Einrichtungscode stimmt nicht“ heißt Tippfehler oder alter
> Code: Zeig ihn mit dem Befehl oben noch einmal an. „Cross-origin request rejected“ heißt, die
> Adresse im Browser weicht von der ab, die der Installer eingerichtet hat: Öffne genau die
> Adresse aus der Zeile **Open**.

## 6. Master-Key sichern

Der Hub verschlüsselt deine Daten mit einem Master-Key, den er beim ersten Start erzeugt hat.
Ohne den Schlüssel sind deine Daten und jedes Backup unlesbar, für einen Dieb und für dich.
Kopiere ihn jetzt und bewahre ihn woanders auf, zum Beispiel in deinem Passwortmanager.

| Der Hub läuft in | Den Schlüssel in deinen Home-Ordner kopieren |
|---|---|
| Docker | `cd /opt/postern && sudo docker compose cp hub:/key/hub.key ~/hub.key` |
| Native service | `sudo install -m 0600 -o "$USER" /var/lib/postern-key/hub.key ~/hub.key` |

Verschiebe `~/hub.key` vom Rechner weg (zum Beispiel mit `scp`, oder öffne die Datei und füge
den Text in deinen Passwortmanager ein) und lösche sie dort dann mit `rm ~/hub.key`.

> **Prüfen:** Der Schlüssel liegt woanders als auf dem Rechner und nicht neben deinen
> Daten-Backups.

> **Hat es nicht geklappt?** „No such file“ heißt, der Hub ist noch nicht gestartet: Geh zurück
> zu [Schritt 3](#3-fragen-beantworten).

## 7. Erstes Postfach hinzufügen

Klicke nach der Einrichtung auf **Erstes Postfach hinzufügen** oder später auf
**Einstellungen → Postfächer → Postfach hinzufügen**. Der Dialog fragt **Wo liegt deine
E-Mail?**: Wähle **Google**, **Microsoft**, **iCloud** oder **Andere**, tippe deine Adresse und
klicke auf **Weiter** (bei Google und Microsoft steht auf dem Button **Mit Google anmelden**
oder **Mit Microsoft anmelden**). Der Hub findet die Servereinstellungen selbst und bietet die
Anmeldewege an, den besten mit **Empfohlen** markiert.

Was jeder Anbieter braucht:

| Anbieter | Einfachster Weg | Anleitung |
|---|---|---|
| Gmail | Ein App-Passwort. Braucht die Bestätigung in zwei Schritten im Google-Konto. | [Gmail](providers/gmail.md) |
| Outlook.com, Microsoft 365 | Eine kostenlose App-Registrierung in Microsoft Entra, einmal pro Hub. Passwörter funktionieren bei Microsoft nicht. | [Microsoft](providers/microsoft.md) |
| iCloud, Yahoo, AOL | Ein App-spezifisches Passwort. | [iCloud](providers/icloud.md), [Yahoo](providers/yahoo.md) |
| Fastmail | Ein App-Passwort oder ein API-Token. | [Fastmail](providers/fastmail.md) |
| Jeder andere Anbieter | Dein normales Passwort oder ein App-Passwort, wenn der Anbieter eines verlangt. | [Beliebiges IMAP-Postfach](providers/imap.md) |

> **Prüfen:** Der Dialog sagt, dass das Postfach verbunden ist, und zeigt einen Fortschrittsbalken,
> während deine Mails herunterladen. Neuere Mails erscheinen zuerst; ältere kommen im
> Hintergrund nach.

> **Hat es nicht geklappt?** „Die Anmeldung wurde abgelehnt“ heißt meist, der Anbieter will ein
> App-Passwort. „Diese Anmeldeart ist auf deinem Hub nicht eingerichtet“ heißt, die Anmeldung
> mit Google oder Microsoft braucht zuerst die App-Angaben unter **Einstellungen → Admin**; die
> Anleitung des Anbieters zeigt, wie. Mehr unter [Postfächer
> verbinden](providers.md#fehler-beim-hinzufügen).

## 8. Apps installieren

Die Web-App ist schon da: Es ist die Adresse, die du gerade geöffnet hast. Für Computer und
Smartphone holst du dir die Apps von [der Download-Seite](https://posternmail.app/download/).

- **Desktop-App:** Gib die Adresse des Hubs ein, wenn sie danach fragt, und melde dich an.
- **Smartphone:** Öffne in der Web-App **Einstellungen → Geräte → Gerät verbinden** und scanne
  den QR-Code mit der Postern-App. Siehe [Gerät verbinden](apps/pairing.md).

Bei **Only on Tailscale** braucht jedes Gerät die Tailscale-App, angemeldet in deinem Tailnet.
Bei **This machine's address on your network** verbinden sich Smartphones nur zu Hause, siehe
[Nur LAN](reach/lan.md#smartphones).

## Updates

Der Hub aktualisiert sich selbst. Er sucht alle 10 Minuten nach einer neuen Version, prüft ihre
Signatur, wartet, bis keine Mail gesendet oder synchronisiert wird, installiert sie dann und
startet neu. Startet die neue Version nicht, kehrt er zur alten zurück. [Updates](updates.md#der-hub)
erklärt es und wie du es ausschaltest.

Um sofort zu aktualisieren, führe den Installer mit `--update` aus:

```sh
curl -fsSL https://updates.posternmail.app/install | sudo sh -s -- --update
```

Als root angemeldet, zum Beispiel in einem Proxmox-Container ohne `sudo`? Lass `sudo` weg.

Um zu ändern, wie der Hub erreicht wird, seinen Port oder den Update-Kanal, führe den Installer
ohne Optionen noch einmal aus und wähle **Change how it is set up**. Deine Daten bleiben.

## Backups

Der Hub sichert sich alle 24 Stunden selbst und behält die letzten 7 Backups. Sie liegen neben
seinen Daten, helfen dir also nicht, wenn die Platte ausfällt: Kopiere sie an einen anderen
Ort. Alles, was der Hub hat, liegt an zwei Orten, die absichtlich getrennt sind:

| Der Hub läuft in | Daten und Backups | Master-Key |
|---|---|---|
| Docker | das Docker-Volume `postern_postern-data` (Ordner `/var/lib/docker/volumes/postern_postern-data/_data`, Backups in `backups/`) | das Volume `postern_postern-key` |
| Native service | `/var/lib/postern` (Backups in `backups/`) | `/var/lib/postern-key` |

Kopiere den Datenordner regelmäßig woandershin; kopiere den Schlüssel einmal, wie in
[Schritt 6](#6-master-key-sichern), und halte ihn getrennt von den Daten. Ein Backup ohne den
Schlüssel ist nutzlos, und der Schlüssel allein nützt nichts. [Backups und
Wiederherstellung](admin/backups.md) zeigt, wie du Backups automatisch vom Rechner kopierst und
wie du eines wiederherstellst.

## Wenn etwas schiefgeht

**Der Installer ist mit einem Fehler abgebrochen.** Er zeigt den fehlgeschlagenen Schritt und
die letzten Zeilen seiner Ausgabe. Das ganze Protokoll ist `/var/log/postern-install.log`. Du
kannst den Installer gefahrlos noch einmal ausführen, sobald die Ursache behoben ist. Häufige
Ursachen:

| Meldung | Was du tun kannst |
|---|---|
| „something already listens on port 8080“ | Ein anderes Programm nutzt den Port. Wähle unter **Options** einen anderen Port oder füge `--port 8081` hinzu. |
| „port 80 is in use, and Caddy needs it“ | Auf dem Rechner läuft schon ein Webserver. Wähle **Behind my own reverse proxy** und füge den Hub zu diesem Server hinzu. |
| „Install Docker (get.docker.com) did not work“ | Das Skript von Docker unterstützt dieses System nicht. Installiere Docker nach der [Anleitung von Docker](https://docs.docker.com/engine/install/) oder wähle **Native service**. |
| „Tailscale sign-in did not finish“ | Führe `sudo tailscale up` aus, öffne den Link und führe dann den Installer noch einmal aus. |
| „the signature ... does not match“ | Der Download wurde verändert oder ist beschädigt. Es wurde nichts installiert. Versuche es später noch einmal; bleibt es dabei, melde es. |

**Der Hub antwortet nicht mehr.** Sieh dir Status und Log an:

| Der Hub läuft in | Status | Log |
|---|---|---|
| Docker | `cd /opt/postern && sudo docker compose ps` | `cd /opt/postern && sudo docker compose logs -f hub` |
| Native service | `systemctl status postern-hub` | `journalctl -u postern-hub -f` |

Führe dann die eigene Prüfung des Hubs aus, die Einstellungen, Daten und die Verbindungen zu
deinen Mail-Anbietern testet und sagt, was du ändern sollst:

| Der Hub läuft in | Befehl |
|---|---|
| Docker | `cd /opt/postern && sudo docker compose exec hub postern-hub doctor` |
| Native service | `sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec /usr/local/bin/postern-hub doctor'` |

Was die Meldungen bedeuten, steht unter [Doctor](admin/doctor.md) und
[Fehlerbehebung](troubleshooting.md).

### Neu anfangen oder Hub entfernen

```sh
curl -fsSL https://updates.posternmail.app/install | sudo sh -s -- --uninstall
```

Das stoppt und entfernt den Hub, behält aber deine Daten, den Master-Key und die Einstellungen,
sodass eine erneute Installation alles zurückbringt. Es gibt den Befehl aus, mit dem du die
Daten endgültig löschst, was sich nicht rückgängig machen lässt.

## Installation ohne Rückfragen

Jede Antwort hat eine Option, und `--yes` führt den Installer ohne Rückfragen aus, für Skripte
oder einen zweiten Rechner. Die Optionen stehen hinter `sh -s --`:

```sh
curl -fsSL https://updates.posternmail.app/install | sudo sh -s -- \
  --docker --access domain --domain mail.example.com --email you@example.com --yes
```

| Option | Bedeutung |
|---|---|
| `--docker`, `--native` | Wie der Hub läuft. Standard: Docker. |
| `--access MODE` | `lan`, `domain`, `proxy`, `tailscale` oder `cloudflare`. Mit `--yes` erforderlich. |
| `--address HOST` | `lan`: die Adresse, die Geräte verwenden. Standard: die IP-Adresse des Rechners. |
| `--domain NAME` | `domain`, `proxy`, `cloudflare`: der Hostname. |
| `--email ADDRESS` | `domain`: E-Mail-Adresse für Zertifikatshinweise (optional). |
| `--proxy-elsewhere` | `proxy`: Der Proxy läuft auf einem anderen Rechner, der Hub lauscht also im Netzwerk. |
| `--tunnel-token TOKEN` | `cloudflare`: das Token des Tunnels. Wird auch aus `POSTERN_TUNNEL_TOKEN` gelesen. |
| `--port N` | Der Port des Hubs auf diesem Rechner. Standard 8080. |
| `--dir DIR` | Docker: der Ordner für `compose.yaml` und `.env`. Standard `/opt/postern`. |
| `--channel NAME` | `stable` (Standard) oder `beta`. |
| `--version X.Y.Z` | Diese Version statt der neuesten installieren. |
| `--yes` | Nichts fragen; Optionen und Standardwerte verwenden. |
| `--update` | Einen installierten Hub aktualisieren. |
| `--uninstall` | Den Hub entfernen; Daten und Einstellungen bleiben. |

Tailscale meldet sich ohne Browser an, wenn die Umgebungsvariable `TS_AUTHKEY` einen
[Auth-Key](https://tailscale.com/kb/1085/auth-keys) enthält.

Was der Installer schreibt:

| | Docker | Native service |
|---|---|---|
| Programm | das Image `ghcr.io/theoriuhd/postern-hub` | `/usr/local/bin/postern-hub` |
| Einstellungen | `/opt/postern/.env` | `/etc/postern/hub.env` |
| Dienst | `/opt/postern/compose.yaml` | `/etc/systemd/system/postern-hub.service` |
| Caddy (Domain) | der Dienst `caddy` in `compose.yaml` | `/etc/caddy/postern.caddy`, eingebunden von `/etc/caddy/Caddyfile` |
| Cloudflare Tunnel | `/opt/postern/compose.tunnel.yaml` | der Dienst `cloudflared` |
| Die Antworten des Installers | `/etc/postern/install.conf` | `/etc/postern/install.conf` |

Jede Einstellung, die der Hub liest, steht unter [Konfiguration](configuration.md).

## Andere Installationswege

- **Docker Compose von Hand:** Lade [compose.yaml](../../deploy/docker/compose.yaml)
  herunter, setze die Variablen in `.env` wie unter [Konfiguration](configuration.md)
  beschrieben und führe `docker compose up -d` aus.
- **Aus dem Quellcode bauen:** Siehe [Bauen aus dem Quellcode und
  Entwicklung](development.md).
- **In der Desktop-App:** Die Desktop-App kann, solange sie geöffnet ist, einen eigenen Hub
  ausführen, um Postern auf einem Computer auszuprobieren. Siehe [Desktop-App](apps/desktop.md).
- **Windows:** [Einrichtung unter Windows](setup-windows.md) installiert den Hub mit einem
  PowerShell-Befehl als Windows-Dienst.
- **macOS:** Der Installer unterstützt Macs nicht als Server. Ein Mac geht in den
  Ruhezustand, und Docker Desktop braucht einen angemeldeten Nutzer. Nimm für einen Hub, auf
  den sich andere Geräte verlassen, einen Linux-Rechner.
