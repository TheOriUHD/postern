---
description: Erreiche deinen Hub von deinen eigenen Geräten aus über Tailscale, mit einem echten HTTPS-Zertifikat und ohne dass etwas im Internet erreichbar ist.
sidebar: Tailscale
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Den Hub mit Tailscale erreichen

Diese Seite stellt deinen Hub in dein Tailscale-Netzwerk (dein „Tailnet“). Jedes Gerät, das du bei
Tailscale anmeldest, erreicht ihn dann unter einer Adresse wie `https://hub.tailnet-1234.ts.net`,
mit einem gültigen Zertifikat, während sich sonst niemand im Internet verbinden kann. Für die
meisten Leute ist das der empfohlene Weg. Die anderen Möglichkeiten findest du unter
[Den Hub erreichbar machen](../reach.md).

> [!TIP]
> **Hast du den [Installer](../setup.md) benutzt?** Er erledigt das für dich, wenn du **Only on
> Tailscale** wählst. Er installiert bei Bedarf Tailscale, meldet den Rechner an, startet
> `tailscale serve` und setzt die Adresse des Hubs. Zum späteren Wechseln startest du den
> Installer erneut und wählst **Change how it is set up**.
> Diese Seite ist dafür da, es von Hand zu machen oder zu verstehen, was eingerichtet wurde. Mit
> dem Installer liegen die Docker-Dateien in `/opt/postern` statt in `~/postern`, und das
> Programm ist `/usr/local/bin/postern-hub`.

Das bekommst du:

- HTTPS mit einem echten Zertifikat, sodass Passkeys, die Google-Anmeldung und Web Push
  funktionieren.
- Keine offenen Ports am Router. Es funktioniert auch hinter CGNAT.
- Smartphones erreichen den Hub im Mobilfunknetz, solange die Tailscale-App verbunden ist.
- Push-Mitteilungen funktionieren weiter, weil der Hub sie über ausgehende Verbindungen
  verschickt.

Das kostet es: Jede Person und jedes Gerät, die den Hub nutzen, brauchen die Tailscale-App und
eine Tailscale-Anmeldung (deine eigene oder einen Rechner, den du mit ihnen teilst). Der
kostenlose Tarif von Tailscale reicht für einen Haushalt.

::: os docker
Du brauchst Tailscale auf dem **Host**, auf dem Docker läuft, nicht im Container.
`tailscale serve` leitet an `127.0.0.1:8080` weiter, was `compose.yaml` standardmäßig
veröffentlicht.
:::
::: os debian fedora raspi
Du brauchst Tailscale auf dem Rechner, auf dem der Hub läuft. `tailscale serve` leitet an
`127.0.0.1:8080` weiter, wo der Hub standardmäßig lauscht.
:::
::: os windows
Du brauchst Tailscale für Windows auf dem Rechner, auf dem der Hub läuft. `tailscale serve`
leitet an `127.0.0.1:8080` weiter, wo der Hub standardmäßig lauscht. Führe die Befehle auf dieser
Seite in PowerShell als Administrator aus.
:::
::: os desktop
Das funktioniert nicht mit dem eingebauten Hub der Desktop-App: Er nimmt nur Verbindungen von
deinem eigenen Computer an, und seine Adresse ist fest auf `http://localhost:<Port>` gesetzt. Um
einen Hub von deinem Smartphone aus zu erreichen, betreibe ihn auf einem Server (ein Raspberry Pi
reicht), wie in [Postern einrichten](../setup.md) beschrieben, und komm dann zu dieser Seite
zurück und wähle oben diese Methode.
:::

## 1. MagicDNS und HTTPS in deinem Tailnet einschalten

1. Erstelle bei <https://login.tailscale.com> ein Tailscale-Konto, falls du noch keins hast.
2. Öffne die [Admin-Konsole](https://login.tailscale.com/admin/dns), Seite **DNS**.
3. Schalte **MagicDNS** ein, falls es aus ist. Es gibt jedem Rechner einen Namen wie
   `hub.tailnet-1234.ts.net`.
4. Weiter unten, unter **HTTPS Certificates**, wähle **Enable HTTPS**.

Der Teil `tailnet-1234.ts.net` ist der DNS-Name deines Tailnets. Er steht oben auf der DNS-Seite.

> [!NOTE]
> Zertifikate sind öffentlich. Wenn Tailscale eines ausstellt, erscheint der vollständige Name des
> Rechners (`hub.tailnet-1234.ts.net`) in öffentlichen Certificate-Transparency-Logs. Der Hub
> selbst bleibt von außerhalb deines Tailnets unerreichbar, aber wähle einen Rechnernamen, gegen
> dessen Sichtbarkeit du nichts hast.

> **Prüfen:** Die DNS-Seite zeigt MagicDNS als aktiviert und HTTPS Certificates als aktiviert.

> **Wenn es nicht geklappt hat:** Nur der Owner oder ein Admin des Tailnets kann DNS-Einstellungen
> ändern. Frag sie, oder nimm dein eigenes Tailnet.

## 2. Tailscale auf dem Hub-Rechner installieren

::: os docker
Installiere Tailscale auf dem Docker-Host mit dem Installationsskript von Tailscale. Es erkennt
die Distribution und fügt das eigene Paket-Repository von Tailscale hinzu (apt unter Debian,
Ubuntu und Raspberry Pi OS, dnf unter Fedora), sodass spätere Updates mit deinen normalen
Systemupdates kommen:

```sh
curl -fsSL https://tailscale.com/install.sh | sh
```

Wenn du das Repository lieber von Hand hinzufügst, folge den Anleitungen für deine Distribution,
die unter <https://tailscale.com/download/linux> verlinkt sind.
:::
::: os debian raspi
Installiere Tailscale mit seinem Installationsskript. Unter Debian, Ubuntu und Raspberry Pi OS
fügt es das apt-Repository von Tailscale hinzu und installiert das Paket `tailscale`, sodass
Updates mit `sudo apt upgrade` kommen:

```sh
curl -fsSL https://tailscale.com/install.sh | sh
```

Du kannst das Skript vorher lesen (<https://tailscale.com/install.sh>) oder das apt-Repository
von Hand hinzufügen, nach den Anleitungen für dein Release, die unter
<https://tailscale.com/download/linux> verlinkt sind.
:::
::: os fedora
Installiere Tailscale mit seinem Installationsskript. Unter Fedora fügt es das dnf-Repository
von Tailscale hinzu und installiert das Paket `tailscale`, sodass Updates mit
`sudo dnf upgrade` kommen:

```sh
curl -fsSL https://tailscale.com/install.sh | sh
```

Du kannst das Skript vorher lesen (<https://tailscale.com/install.sh>) oder das dnf-Repository
von Hand hinzufügen, nach den Fedora-Anleitungen, die unter <https://tailscale.com/download/linux>
verlinkt sind.
:::
::: os windows
Lade Tailscale für Windows von <https://tailscale.com/download/windows> herunter und installiere
es. Es läuft als Windows-Dienst und legt den Befehl `tailscale` in den Pfad, öffne danach also ein
neues PowerShell-Fenster.
:::
::: os desktop
Für den eingebauten Hub nicht verfügbar.
:::

Starte dann Tailscale und melde dich an. Der Befehl gibt einen Link aus; öffne ihn in einem
beliebigen Browser und melde dich mit deinem Tailscale-Konto an:

::: os docker debian fedora raspi
```sh
sudo systemctl enable --now tailscaled
sudo tailscale up
```
:::
::: os windows
```powershell
tailscale up --unattended
```

`--unattended` hält Tailscale verbunden, wenn niemand in Windows angemeldet ist, was ein Server
braucht. Du kannst dich auch über das Tailscale-Symbol in der Taskleiste anmelden und in seinem
Menü **Run unattended** einschalten.
:::
::: os desktop
Für den eingebauten Hub nicht verfügbar.
:::

Gib dem Rechner in der Admin-Konsole einen kurzen Namen (**Machines** → der Rechner → **Edit
machine name**), zum Beispiel `hub`. Dieser Name wird zum ersten Teil der Adresse des Hubs.

> **Prüfen:** `tailscale status` listet den Rechner mit einer Adresse `100.x.y.z`, und die
> Admin-Konsole zeigt ihn als verbunden.
>
> ```sh
> tailscale status
> ```

> **Wenn es nicht geklappt hat:** `sudo systemctl status tailscaled` zeigt, warum der Daemon nicht
> läuft. Hängt `tailscale up`, erreicht der Rechner die Server von Tailscale nicht: Prüfe die Uhr
> (`timedatectl`) und den ausgehenden Internetzugang.

## 3. Den Hub auf localhost lassen

Der Hub soll weiter nur auf `127.0.0.1:8080` lauschen, was der Standard ist. Tailscale leitet vom
selben Rechner an ihn weiter, also muss sonst nichts Port 8080 erreichen.

::: os docker
In `~/postern/.env` sollte `POSTERN_BIND` fehlen oder `127.0.0.1:8080` sein:

```sh
grep POSTERN_BIND ~/postern/.env
```
:::
::: os debian fedora raspi
In `/etc/postern/hub.env` sollte `POSTERN_LISTEN` den Wert `127.0.0.1:8080` haben:

```sh
sudo grep POSTERN_LISTEN /etc/postern/hub.env
```
:::
::: os windows
In `C:\ProgramData\Postern\Hub\hub.env` sollte `POSTERN_LISTEN` den Wert `127.0.0.1:8080` haben:

```powershell
Select-String POSTERN_LISTEN C:\ProgramData\Postern\Hub\hub.env
```
:::
::: os desktop
Für den eingebauten Hub nicht verfügbar.
:::

> **Prüfen:** Auf dem Hub-Rechner gibt `curl -s http://127.0.0.1:8080/api/v1/info` ein kurzes
> JSON-Dokument mit `"apiVersion":1` und dem Namen deines Hubs aus.
>
> ```sh
> curl -s http://127.0.0.1:8080/api/v1/info
> ```

> **Wenn es nicht geklappt hat:** Der Hub läuft nicht. Starte ihn und sieh dir sein Log an (siehe
> [Fehlerbehebung](../troubleshooting.md#der-hub-startet-nicht)).

## 4. Den Hub über HTTPS in deinem Tailnet bereitstellen

Auf dem Hub-Rechner:

::: os docker debian fedora raspi
```sh
sudo tailscale serve --bg 8080
```
:::
::: os windows
```powershell
tailscale serve --bg 8080
```
:::
::: os desktop
Für den eingebauten Hub nicht verfügbar.
:::

Damit nimmt Tailscale HTTPS auf Port 443 der Tailnet-Adresse des Rechners an und reicht die
Anfragen an `http://127.0.0.1:8080` weiter. `--bg` lässt es im Hintergrund und über Neustarts
hinweg laufen. Tailscale holt das Zertifikat für den MagicDNS-Namen selbst und erneuert es. Es
leitet WebSockets (die Live-Updates des Hubs auf `/api/v1/ws`) ohne zusätzliche Einstellungen
weiter und ergänzt die `X-Forwarded-*`-Header, die der Hub liest.

Sieh nach, was bereitgestellt wird:

```sh
tailscale serve status
```

Es listet die HTTPS-Adresse (`https://hub.tailnet-1234.ts.net`), vermerkt, dass sie nur im Tailnet
erreichbar ist, und zeigt, dass `/` an `http://127.0.0.1:8080` weitergeleitet wird.

> **Prüfen:** Öffne von einem anderen Gerät in deinem Tailnet (dein Laptop mit verbundenem
> Tailscale) `https://hub.tailnet-1234.ts.net` in einem Browser. Die Anmeldeseite des Hubs (oder
> der Einrichtungsassistent) erscheint, mit einem gültigen Schloss. Die erste Anfrage kann ein
> paar Sekunden dauern, während Tailscale das Zertifikat holt.

> **Wenn es nicht geklappt hat:**
> - „HTTPS is not enabled“ oder ein Zertifikatsfehler: Schritt 1 ist nicht erledigt, oder
>   MagicDNS ist aus.
> - Der Name wird nicht aufgelöst: Das andere Gerät ist nicht mit Tailscale verbunden oder nutzt
>   ein anderes Tailnet. Führe dort `tailscale status` aus.
> - „502 Bad Gateway“: Der Hub lauscht nicht auf `127.0.0.1:8080` (Schritt 3).
> - Um alles rückgängig zu machen und neu anzufangen: `sudo tailscale serve reset`.

## 5. Dem Hub seine Adresse mitteilen

Setze die öffentliche URL auf die genaue Adresse aus `tailscale serve status` und sag dem Hub,
dass ein Proxy vor ihm sitzt:

::: os docker
Trag in `~/postern/.env` ein:

```sh
POSTERN_PUBLIC_URL=https://hub.tailnet-1234.ts.net
POSTERN_TRUST_PROXY=true
```

Übernimm die Änderung:

```sh
cd ~/postern && docker compose up -d
```

`tailscale serve` verbindet sich mit dem veröffentlichten Port, deshalb sieht der Hub die Anfrage
vom Netzwerk-Gateway von Docker kommen (eine private Adresse wie `172.17.0.1`). Der Standard von
`POSTERN_TRUSTED_PROXIES` vertraut privaten Netzwerken schon, lass ihn also ungesetzt.
:::
::: os debian fedora raspi
Trag in `/etc/postern/hub.env` ein (`sudoedit /etc/postern/hub.env`):

```ini
POSTERN_PUBLIC_URL=https://hub.tailnet-1234.ts.net
POSTERN_TRUST_PROXY=true
POSTERN_TRUSTED_PROXIES=127.0.0.1,::1
```

`tailscale serve` verbindet sich vom selben Rechner, deshalb muss nur Loopback vertrauenswürdig
sein. Übernimm die Änderung:

```sh
sudo systemctl restart postern-hub
```
:::
::: os windows
Trag in `C:\ProgramData\Postern\Hub\hub.env` ein (`notepad C:\ProgramData\Postern\Hub\hub.env`):

```ini
POSTERN_PUBLIC_URL=https://hub.tailnet-1234.ts.net
POSTERN_TRUST_PROXY=true
POSTERN_TRUSTED_PROXIES=127.0.0.1,::1
```

`tailscale serve` verbindet sich vom selben Rechner, deshalb muss nur Loopback vertrauenswürdig
sein. Übernimm die Änderung:

```powershell
Restart-Service PosternHub
```
:::
::: os desktop
Für den eingebauten Hub nicht verfügbar.
:::

> **Prüfen:** Führe `postern-hub doctor` aus (den Befehl für deine Installation findest du unter
> [Doctor](../admin/doctor.md)). Der Abschnitt **Network** zeigt
> `✓ https://hub.tailnet-1234.ts.net is reachable` und ein gültiges Zertifikat. In der Web-App zeigt
> **Einstellungen → Admin → Status** die Adresse und bei **Sichere Verbindung (https)** den Wert
> **Ja**.

> **Wenn es nicht geklappt hat:**
> - Beim Speichern in der Web-App erscheint „Cross-origin request rejected“:
>   `POSTERN_PUBLIC_URL` passt nicht zur Adresse im Browser, oder `POSTERN_TRUST_PROXY` fehlt.
>   Vergleiche Buchstabe für Buchstabe mit `tailscale serve status`.
> - doctor meldet „is not reachable from this machine“: Der Hub-Rechner selbst muss seinen
>   MagicDNS-Namen auflösen können. Prüfe, ob `tailscale status` dort funktioniert und MagicDNS
>   an ist.

## 6. Einrichtung abschließen und Apps verbinden

Wenn du den Hub noch nicht eingerichtet hast, öffne `https://hub.tailnet-1234.ts.net` und folge
dem Einrichtungsassistenten mit dem Einrichtungscode aus dem Log des Hubs
([Postern einrichten](../setup.md)).

Dann, auf jedem Gerät, das Postern nutzen soll:

1. Installiere Tailscale und melde dich im selben Tailnet an. Nimm auf Smartphones die
   Tailscale-App aus dem App Store oder von Google Play und lass sie verbunden (der VPN-Schalter
   von Tailscale an).
2. Öffne die Postern-App und verbinde sie mit `https://hub.tailnet-1234.ts.net`, oder verbinde
   sie mit einem QR-Code von einem Gerät, das schon angemeldet ist
   ([Geräte verbinden](../apps/pairing.md)).

Um Familienmitglieder hereinzulassen, ohne sie zu deinem Tailnet hinzuzufügen, teile den
Hub-Rechner in der Admin-Konsole mit ihnen (**Machines** → der Rechner → **Share**). Sie sehen
nur diesen Rechner.

> **Prüfen:** Das Smartphone zeigt deinen Posteingang, mit verbundenem Tailscale im Mobilfunknetz
> (WLAN aus).

> **Wenn es nicht geklappt hat:** Siehe unten [Smartphones unterwegs](#smartphones-unterwegs).

## Smartphones unterwegs

Das Smartphone erreicht den Hub nur, solange die Tailscale-App verbunden ist. Schaltest du
Tailscale aus, funktioniert die Postern-App mit den Mails weiter, die sie hat (sie spricht direkt
mit deinen Mail-Anbietern), und gleicht Einstellungen wieder mit dem Hub ab, sobald Tailscale
zurück ist. Siehe [Offline und direkter Modus](../apps/offline.md).

**Push-Mitteilungen kommen weiterhin an**, auch bei ausgeschaltetem Tailscale. Der Hub schickt
über eine gewöhnliche ausgehende Verbindung einen Weckruf an das Push-Relay, und das Relay gibt
ihn über Apple oder Google weiter. Dafür muss nichts von außen den Hub erreichen. Siehe
[Push-Relay](../relay.md).

## Tailscale Funnel: mit Vorsicht benutzen

`tailscale funnel` macht einen Port aus dem **öffentlichen Internet** erreichbar, nicht nur aus
deinem Tailnet. Postern braucht das nicht: Apps erreichen den Hub über das Tailnet, und Push läuft
über das Relay nach außen. Nutze Funnel nur, wenn du einen Grund hast, den Hub für alle zu öffnen
(zum Beispiel ein Browser, auf dem du Tailscale nicht installieren kannst), und dann nur, wenn
jedes Konto ein starkes Passwort mit TOTP oder einen Passkey nutzt und du den Hub aktuell hältst.
Dann ist der Hub genauso exponiert wie mit einem öffentlichen [Reverse-Proxy](reverse-proxy.md);
lies [Absicherung](../security/hardening.md).

## Wieder entfernen

```sh
sudo tailscale serve reset
```

Entferne dann `POSTERN_PUBLIC_URL` und `POSTERN_TRUST_PROXY` (oder ersetze sie für deine nächste
Variante) und starte den Hub neu.
