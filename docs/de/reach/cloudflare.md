---
description: Veröffentliche deinen Hub mit Cloudflare Tunnel unter deiner eigenen Domain, ohne Ports zu öffnen, und sichere ihn mit Cloudflare Access und einem Service-Token für die Apps ab.
sidebar: Cloudflare Tunnel
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Den Hub mit Cloudflare Tunnel erreichen

Diese Seite veröffentlicht deinen Hub unter einer Domain, die du bei Cloudflare verwaltest, zum
Beispiel `https://mail.example.com`, ohne einen Port an deinem Router zu öffnen. Ein kleines
Programm, `cloudflared`, läuft neben dem Hub und hält eine ausgehende Verbindung zu Cloudflare;
Cloudflare schickt die Anfragen der Besucher durch diese Verbindung. Die zweite Hälfte der Seite
ergänzt Cloudflare Access, damit nur du und deine Apps überhaupt an Cloudflare vorbeikommen. Die
anderen Möglichkeiten findest du unter [Den Hub erreichbar machen](../reach.md).

> [!TIP]
> **Hast du den [Installer](../setup.md) benutzt?** Er erledigt das für dich, wenn du **Cloudflare
> Tunnel** wählst. Er startet `cloudflared` mit deinem Tunnel-Token und setzt die Adresse des Hubs
> und den Header für die Client-IP. Cloudflare Access (unten) bleibt ein manueller Schritt. Zum
> späteren Wechseln startest du den Installer erneut und wählst **Change how it is set up**.
> Diese Seite ist dafür da, es von Hand zu machen oder zu verstehen, was eingerichtet wurde. Mit
> dem Installer liegen die Docker-Dateien in `/opt/postern` statt in `~/postern`, und das
> Programm ist `/usr/local/bin/postern-hub`.

Du brauchst:

- ein Cloudflare-Konto (der kostenlose Tarif reicht),
- eine Domain, deren DNS bei Cloudflare verwaltet wird (ihre Nameserver zeigen auf Cloudflare).

::: os docker
Am einfachsten ist `cloudflared` auf dem **Host**, mit Ziel `127.0.0.1:8080`, was `compose.yaml`
standardmäßig veröffentlicht. Das beschreibt diese Seite.
:::
::: os debian fedora raspi
`cloudflared` läuft auf demselben Rechner wie der Hub und leitet an `127.0.0.1:8080` weiter, wo
der Hub standardmäßig lauscht.
:::
::: os windows
`cloudflared` läuft als Windows-Dienst auf demselben Rechner wie der Hub und leitet an
`127.0.0.1:8080` weiter, wo der Hub standardmäßig lauscht. Führe die Befehle auf dieser Seite in
PowerShell als Administrator aus.
:::
::: os desktop
Das funktioniert nicht mit dem eingebauten Hub der Desktop-App: Er nimmt nur Verbindungen von
deinem eigenen Computer an, und seine Adresse ist fest auf `http://localhost:<Port>` gesetzt. Um
einen Hub von anderen Geräten aus zu erreichen, betreibe ihn auf einem Server, wie in
[Postern einrichten](../setup.md) beschrieben, und wähle dann oben diese Methode.
:::

## Der Kompromiss: Cloudflare sieht deinen Datenverkehr

Bei einem Tunnel endet die HTTPS-Verbindung von deinem Browser oder Smartphone bei Cloudflare.
Cloudflare entschlüsselt sie und schickt sie dann durch den Tunnel an deinen Hub. Alles, was die
Apps senden und empfangen, läuft also lesbar durch Cloudflare: dein Hub-Passwort bei der
Anmeldung, Sitzungs-Token und die Mails, die du in der Web-App liest. Die Desktop- und
Smartphone-Apps holen Mails direkt von deinen Anbietern, ihre Mails laufen also nicht durch den
Tunnel, wohl aber ihre Anmeldung und die Postfach-Zugangsdaten, die sie vom Hub bekommen.

Wenn das für dich nicht akzeptabel ist, nimm [Tailscale](tailscale.md) (Ende-zu-Ende
verschlüsselt) oder deinen eigenen [Reverse-Proxy](reverse-proxy.md).

## 1. cloudflared installieren

Installiere `cloudflared` aus dem eigenen Paket-Repository von Cloudflare. Die Befehle für jede
Distribution, einschließlich des Signaturschlüssels, stehen auf <https://pkg.cloudflare.com/index.html>.

::: os docker debian raspi
Folge unter Debian, Ubuntu und Raspberry Pi OS dem Abschnitt **Any Debian Based Distribution
(Recommended)**: Er fügt das apt-Repository von Cloudflare hinzu und installiert das Paket
`cloudflared`. Auf einem Docker-Host mit Fedora folge stattdessen den Fedora-Anleitungen unten.
:::
::: os fedora
Fedora hat auf dieser Seite keinen eigenen Abschnitt. Nimm **RHEL Generic**: Er fügt das
Repository von Cloudflare für dnf hinzu und installiert das Paket `cloudflared`.
:::
::: os windows
Für Windows gibt es kein Paket-Repository. Lege den Tunnel unter Windows stattdessen im Dashboard
an, statt die Befehle und Dateien aus Schritt 2 und 3 zu nutzen: Erstelle unter **Zero Trust →
Networks → Tunnels** einen Tunnel, wähle **Windows** als Umgebung, lade `cloudflared` über den
dort gezeigten Link herunter und installiere es. Mach dann mit Schritt 3 unten weiter.
:::
::: os desktop
Für den eingebauten Hub nicht verfügbar.
:::

> **Prüfen:** `cloudflared --version` gibt eine Version aus.

> **Wenn es nicht geklappt hat:** Cloudflare hat im Oktober 2025 seinen Signaturschlüssel
> gewechselt. Wenn `apt update` oder `dnf` sich über eine Signatur beschwert, wiederhole den
> Schritt mit dem Schlüssel nach der aktuellen Anleitung auf
> <https://pkg.cloudflare.com/index.html>.

## 2. Den Tunnel erstellen

Melde dich bei Cloudflare an. Der Befehl gibt einen Link aus; öffne ihn, melde dich an und wähle
deine Domain:

```sh
cloudflared tunnel login
```

Das speichert ein Zertifikat unter `~/.cloudflared/cert.pem`. Erstelle einen Tunnel namens
`postern` und einen DNS-Eintrag, der deinen Hostnamen auf ihn zeigen lässt:

```sh
cloudflared tunnel create postern
cloudflared tunnel route dns postern mail.example.com
```

`tunnel create` gibt die ID des Tunnels aus und schreibt seine Zugangsdaten nach
`~/.cloudflared/<tunnel-id>.json`. `route dns` legt in deinem Cloudflare-DNS einen
Proxy-`CNAME`-Eintrag für `mail.example.com` an. Einen `A`-Eintrag brauchst du nicht.

> **Prüfen:** `cloudflared tunnel list` zeigt `postern`, und die DNS-Seite deiner Domain im
> Cloudflare-Dashboard hat einen `CNAME` für `mail`, der auf `<tunnel-id>.cfargotunnel.com` zeigt.

> **Wenn es nicht geklappt hat:** `route dns` schlägt fehl, wenn für diesen Namen schon ein
> Eintrag existiert. Lösche den alten `A`-, `AAAA`- oder `CNAME`-Eintrag für `mail` im Dashboard
> und führe den Befehl erneut aus.

## 3. Den Tunnel als Dienst konfigurieren und starten

Der Dienst liest seine Konfiguration aus `/etc/cloudflared/`. Kopiere die Zugangsdaten des Tunnels
dorthin:

```sh
sudo mkdir -p /etc/cloudflared
sudo cp ~/.cloudflared/<tunnel-id>.json /etc/cloudflared/
```

Lege `/etc/cloudflared/config.yml` an (`sudoedit /etc/cloudflared/config.yml`):

```yaml
tunnel: postern
credentials-file: /etc/cloudflared/<tunnel-id>.json
ingress:
  - hostname: mail.example.com
    service: http://127.0.0.1:8080
  - service: http_status:404
```

Ersetze `<tunnel-id>` durch die ID aus Schritt 2. Die letzte Zeile beantwortet jeden anderen
Hostnamen mit 404. Installiere und starte den Dienst:

::: os docker debian fedora raspi
```sh
sudo cloudflared service install
sudo systemctl enable --now cloudflared
```
:::
::: os windows
Füge im Tunnel im Dashboard einen öffentlichen Hostnamen `mail.example.com` mit dem Dienst
`http://localhost:8080` hinzu. Installiere dann den Dienst mit dem Token des Tunnels (das
Dashboard zeigt den Befehl samt Token):

```powershell
cloudflared service install <token>
```

Das legt den Windows-Dienst `Cloudflared` an und startet ihn. Prüfe ihn mit
`Get-Service Cloudflared`.
:::
::: os desktop
Für den eingebauten Hub nicht verfügbar.
:::

WebSockets (die Live-Updates des Hubs auf `/api/v1/ws`) laufen ohne zusätzliche Einstellungen
durch den Tunnel. Der kostenlose Tarif von Cloudflare akzeptiert Anfragen mit bis zu 100 MB, weit
über dem Anhang-Limit des Hubs von 25 MB.

> [!TIP]
> Wenn du lieber das Dashboard nutzt, kannst du den Tunnel stattdessen unter **Zero Trust →
> Networks → Tunnels** erstellen, einen öffentlichen Hostnamen `mail.example.com` mit dem Dienst
> `http://localhost:8080` hinzufügen und ihn mit dem Befehl
> `sudo cloudflared service install <token>` installieren, den das Dashboard zeigt. Die
> Einstellungen des Hubs unten sind dieselben.

> **Prüfen:** `sudo systemctl status cloudflared` zeigt `active (running)`, und von jedem Rechner
> aus gibt `curl -s https://mail.example.com/api/v1/info` JSON mit `"apiVersion":1` aus.

> **Wenn es nicht geklappt hat:**
> - `502 Bad Gateway` oder eine Cloudflare-Fehlerseite „Bad gateway“: Der Tunnel läuft, aber der
>   Hub antwortet nicht auf `127.0.0.1:8080`. Sieh ins Log des Hubs.
> - Fehler 1033: Der Tunnel ist nicht verbunden. `sudo journalctl -u cloudflared -f` zeigt, warum;
>   meist ist der Pfad bei `credentials-file` falsch.

## 4. Einstellungen des Hubs

Der Hub muss seine Adresse kennen, `cloudflared` als Proxy vertrauen und die IP des Besuchers aus
dem Header `CF-Connecting-IP` von Cloudflare nehmen:

::: os docker
Trag in `~/postern/.env` ein:

```sh
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
```

`POSTERN_CLIENT_IP_HEADER` reicht `compose.yaml` nicht durch. Lege
`~/postern/compose.override.yaml` an (oder ergänze sie):

```yaml
services:
  hub:
    environment:
      POSTERN_CLIENT_IP_HEADER: CF-Connecting-IP
```

Lass `POSTERN_TRUSTED_PROXIES` ungesetzt. `cloudflared` verbindet sich mit dem veröffentlichten
Port, deshalb sieht der Hub es an der Gateway-Adresse von Docker (eine private Adresse, der der
Standard vertraut), nicht an `127.0.0.1`. Übernimm die Änderung:

```sh
cd ~/postern && docker compose up -d
```

Wenn du `cloudflared` stattdessen als Container im selben Compose-Projekt betreibst, nimm
`service: http://hub:8080` in seiner Konfiguration; die Einstellungen oben bleiben gleich.
:::
::: os debian fedora raspi
Trag in `/etc/postern/hub.env` ein (`sudoedit /etc/postern/hub.env`):

```ini
POSTERN_LISTEN=127.0.0.1:8080
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
POSTERN_TRUSTED_PROXIES=127.0.0.1,::1
POSTERN_CLIENT_IP_HEADER=CF-Connecting-IP
```

Übernimm die Änderung:

```sh
sudo systemctl restart postern-hub
```
:::
::: os windows
Trag in `C:\ProgramData\Postern\Hub\hub.env` ein (`notepad C:\ProgramData\Postern\Hub\hub.env`):

```ini
POSTERN_LISTEN=127.0.0.1:8080
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
POSTERN_TRUSTED_PROXIES=127.0.0.1,::1
POSTERN_CLIENT_IP_HEADER=CF-Connecting-IP
```

Übernimm die Änderung:

```powershell
Restart-Service PosternHub
```
:::
::: os desktop
Für den eingebauten Hub nicht verfügbar.
:::

`CF-Connecting-IP` enthält die echte Adresse des Besuchers. Der Hub liest sie nur von einem
vertrauenswürdigen Proxy und nutzt sie für Ratenbegrenzungen, das Sicherheitsprotokoll und die
Geräteliste.

> **Prüfen:** Öffne `https://mail.example.com`, melde dich an und sieh dir **Einstellungen →
> Sicherheit** an: Die neueste Anmeldung zeigt deine eigene öffentliche IP-Adresse, nicht
> `127.0.0.1` oder eine Adresse `172.x`. `postern-hub doctor` zeigt
> `✓ https://mail.example.com is reachable`.

> **Wenn es nicht geklappt hat:** „Cross-origin request rejected“, wenn du etwas änderst, heißt:
> `POSTERN_PUBLIC_URL` passt nicht zur Adresse im Browser. Eine falsche IP im Sicherheitsprotokoll
> heißt: `POSTERN_CLIENT_IP_HEADER` oder `POSTERN_TRUST_PROXY` ist nicht beim Hub angekommen
> (Docker: Prüfe, ob `compose.override.yaml` neben `compose.yaml` liegt).

## Mit Cloudflare Access absichern

Bisher erreicht jeder, der die Adresse kennt, die Anmeldeseite deines Hubs. Cloudflare Access
setzt ein zweites Schloss davor: Browser müssen durch die eigene Anmeldung von Cloudflare (zum
Beispiel ein Einmalcode per E-Mail), und die Apps kommen mit einem **Service-Token** herein, den
der Hub ihnen nach der Anmeldung gibt. Es ersetzt nie die eigene Anmeldung des Hubs.

Die Menünamen unten stammen aus dem Zero-Trust-Dashboard von Cloudflare zum Zeitpunkt des
Schreibens; Cloudflare benennt sie ab und zu um.

### 1. Ein Service-Token erstellen

Erstelle unter **Zero Trust → Access → Service credentials → Service tokens** ein Token, zum
Beispiel „Postern apps“, mit der Dauer **Non-expiring** (oder einem Ablauf, den du bereit bist zu
erneuern). Kopiere die **Client ID** und das **Client Secret**. Das Secret wird nur einmal
angezeigt.

### 2. Die Access-Anwendung erstellen

Unter **Access → Applications → Add an application → Self-hosted**:

- Domain: `mail.example.com`, der ganze Host, ohne Pfad. Eine Anwendung nur für einen Pfad ließe
  den Rest des Hubs offen.
- Identity Provider: **One-time PIN** oder dein eigener.
- Sitzungsdauer: wie du möchtest.

Füge zwei Richtlinien hinzu, **in dieser Reihenfolge**:

| Reihenfolge | Aktion | Include | Für wen |
|---|---|---|---|
| 1 | **Service Auth** | **Service Token** = das Token aus Schritt 1 | Die Apps |
| 2 | **Allow** | **Emails** = deine Adresse(n), zum Beispiel `you@example.com` | Browser |

Lass **Return 401 response for Service Auth policies** aus. Die Apps erkennen Access an seiner
Weiterleitung auf die Cloudflare-Anmeldeseite; ein `401` sähe für sie wie eine widerrufene
Sitzung aus.

### 3. Das Token dem Hub geben

::: os docker
Ergänze in `~/postern/compose.override.yaml` unter `services: hub: environment:`:

```yaml
services:
  hub:
    environment:
      POSTERN_CLIENT_IP_HEADER: CF-Connecting-IP
      POSTERN_ACCESS_CLIENT_ID: "<client id>.access"
      POSTERN_ACCESS_CLIENT_SECRET: "<client secret>"
```

Die Datei enthält jetzt ein Secret: `chmod 600 ~/postern/compose.override.yaml`. Übernimm die
Änderung:

```sh
cd ~/postern && docker compose up -d
```
:::
::: os debian fedora raspi
Trag in `/etc/postern/hub.env` ein (sie gehört `root:postern` mit Modus `0640`, andere Benutzer
können das Secret also nicht lesen):

```ini
POSTERN_ACCESS_CLIENT_ID=<client id>.access
POSTERN_ACCESS_CLIENT_SECRET=<client secret>
```

Übernimm die Änderung:

```sh
sudo systemctl restart postern-hub
```
:::
::: os windows
Trag in `C:\ProgramData\Postern\Hub\hub.env` ein (nur SYSTEM, Administratoren und das Konto des
Hubs können sie lesen, andere Benutzer können das Secret also nicht lesen):

```ini
POSTERN_ACCESS_CLIENT_ID=<client id>.access
POSTERN_ACCESS_CLIENT_SECRET=<client secret>
```

Übernimm die Änderung:

```powershell
Restart-Service PosternHub
```
:::
::: os desktop
Für den eingebauten Hub nicht verfügbar.
:::

Beide müssen zusammen gesetzt sein. Mit nur einem startet der Hub nicht und meldet
`POSTERN_ACCESS_CLIENT_ID and POSTERN_ACCESS_CLIENT_SECRET must be set together`.

Der Hub gibt das Token nur an Apps weiter, die schon angemeldet sind: im QR-Code zum Verbinden
(angezeigt in der angemeldeten Web-App), in der Weiterleitung bei der App-Anmeldung und in jedem
Anmeldeergebnis. Die Desktop- und Smartphone-Apps senden dann bei jeder Anfrage an den Hub
`CF-Access-Client-Id` und `CF-Access-Client-Secret`, auch bei WebSockets.

### 4. Deine Geräte hinter Access verbinden

- **Browser:** Öffne `https://mail.example.com`, geh durch die Anmeldung von Cloudflare
  (E-Mail-Code) und melde dich dann wie gewohnt beim Hub an.
- **Smartphones:** Verbinde sie, indem du den **QR-Code scannst** in der Web-App
  (**Einstellungen → Geräte → Gerät verbinden**). Der QR-Code enthält das Token. Einen
  Verbindungscode einzutippen funktioniert hinter Access nicht, weil das Smartphone noch kein
  Token hat und Cloudflare es abweist. Siehe [Geräte verbinden](../apps/pairing.md).
- **Desktop-App und „Mit dem Browser anmelden“:** Gib die Adresse wie gewohnt ein. Das
  Anmeldefenster zeigt einmal den E-Mail-Schritt von Cloudflare, dann erhält die App das Token
  vom Hub.

### 5. Prüfen

Von außerhalb deines Netzwerks wird jede Anfrage ohne das Token auf Cloudflare umgeleitet:

```sh
curl -sI https://mail.example.com/api/v1/info | head -1
```

```text
HTTP/2 302
```

Mit dem Token erreichst du den Hub:

```sh
curl -s -H "CF-Access-Client-Id: <client id>.access" -H "CF-Access-Client-Secret: <client secret>" https://mail.example.com/api/v1/info
```

Die Antwort ist JSON mit `"apiVersion":1`. `postern-hub doctor` macht dieselbe Prüfung mit dem
konfigurierten Token und meldet `✓ https://mail.example.com is reachable through Cloudflare Access
with the apps' service token`.

> **Wenn es nicht geklappt hat:**
> - doctor meldet „Cloudflare Access in front of https://mail.example.com rejected the configured
>   service token (POSTERN_ACCESS_CLIENT_ID)“: Das Token steht nicht in der Richtlinie **Service
>   Auth**, ist abgelaufen oder widerrufen, oder die ID oder das Secret hat einen Tippfehler.
> - doctor meldet „is behind an access gateway (Cloudflare Access) that turned this check away“:
>   Die beiden Variablen `POSTERN_ACCESS_*` sind nicht beim Hub angekommen.
> - Eine App meldet „Das Zugangs-Gateway vor deinem Hub (Cloudflare Access) hat dieses Gerät
>   abgewiesen; verbinde es erneut, um ein neues Zugangs-Token zu bekommen“: Das Gerät hat ein
>   altes Token. Verbinde es erneut mit dem QR-Code. Die App funktioniert in der Zwischenzeit mit
>   ihren lokalen Mails weiter und wird nicht abgemeldet.
> - Browser kommen herein, Apps nicht: Die Richtlinie **Allow** steht über der Richtlinie
>   **Service Auth**, oder **Return 401 response for Service Auth policies** ist an.

### Das Token erneuern

1. Erstelle ein neues Service-Token.
2. Füge es der Richtlinie **Service Auth** neben dem alten hinzu.
3. Trag die neue ID und das neue Secret in die Einstellungen des Hubs ein und starte den Hub neu.
4. Verbinde jedes Smartphone erneut, indem du den QR-Code scannst, und melde die Desktop-Apps
   erneut an.
5. Lösche das alte Token bei Cloudflare.

Geräte, die nach Schritt 5 noch das alte Token tragen, werden mit der obigen Meldung abgewiesen,
bis du sie erneut verbindest.
