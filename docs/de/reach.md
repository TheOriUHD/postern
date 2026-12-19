---
description: Wie deine Geräte den Hub erreichen, warum er standardmäßig nur auf 127.0.0.1 lauscht und wie du zwischen Tailscale, Reverse-Proxy, Cloudflare Tunnel, reinem LAN und dem eigenen TLS des Hubs wählst.
sidebar: Übersicht
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Den Hub erreichbar machen

Diese Seite erklärt, wie dein Smartphone, dein Laptop und dein Browser zum Hub kommen. Sie
vergleicht die Möglichkeiten und hilft dir bei der Wahl. Jede Möglichkeit hat eine eigene
Schritt-für-Schritt-Seite.

## Mit dem Installer

Der [Installer](setup.md) fragt, wie du den Hub erreichen willst, und richtet es ein. Zu jeder
Auswahl gibt es hier eine Seite, wenn du dasselbe von Hand machen oder später ändern willst:

| Auswahl im Installer | Was eingerichtet wird | Von Hand |
|---|---|---|
| **This machine's address on your network** | Der Hub lauscht im Netzwerk auf `http://<Adresse>:8080`. | [Nur im LAN](reach/lan.md) |
| **A domain with HTTPS (Caddy)** | Caddy vor dem Hub, mit einem Let's-Encrypt-Zertifikat. | [Reverse-Proxy](reach/reverse-proxy.md#caddy) |
| **Behind my own reverse proxy** | Die Seite des Hubs; der Installer zeigt, was du in deinem Proxy ergänzen musst. | [Reverse-Proxy](reach/reverse-proxy.md) |
| **Only on Tailscale** | Tailscale und `tailscale serve` unter `https://<Rechner>.<Tailnet>.ts.net`. | [Tailscale](reach/tailscale.md) |
| **Cloudflare Tunnel** | `cloudflared` mit deinem Tunnel-Token. | [Cloudflare Tunnel](reach/cloudflare.md) |

Zum Wechseln startest du den Installer erneut und wählst **Change how it is set up**. Deine Daten
und Konten bleiben erhalten. Passkeys sind an die Domain des Hubs gebunden und funktionieren
nicht mehr, wenn sich die Domain ändert: siehe [Die Domain später ändern](reach/https.md#die-domain-später-ändern).

## Warum der Hub nur auf 127.0.0.1 lauscht

Nach einer frischen Installation antwortet der Hub nur auf dem Rechner, auf dem er läuft:

::: os docker
`compose.yaml` veröffentlicht den Port des Hubs als `127.0.0.1:8080` auf dem Host (die
Einstellung `POSTERN_BIND` in `.env`: `/opt/postern/.env` mit dem Installer, `~/postern/.env` auf
diesen Seiten). Im Container lauscht der Hub auf `:8080`, aber Docker leitet nur Verbindungen
weiter, die an der Loopback-Adresse des Hosts ankommen.
:::
::: os debian fedora raspi
Die systemd-Unit und `/etc/postern/hub.env` setzen `POSTERN_LISTEN=127.0.0.1:8080`. Nur
Programme auf demselben Rechner können sich verbinden.
:::
::: os windows
Der Installer schreibt `POSTERN_LISTEN=127.0.0.1:8080` in `C:\ProgramData\Postern\Hub\hub.env`,
außer du wählst **This machine's address on your network** oder einen Proxy auf einem anderen
Rechner. Nur Programme auf demselben Rechner können sich verbinden.
:::
::: os desktop
Die Desktop-App startet ihren eingebauten Hub auf `127.0.0.1` mit einem Port, den sie selbst
wählt, und setzt die Adresse des Hubs auf `http://localhost:<Port>`. Von außerhalb deines
Computers kann sich niemand verbinden, und keine der Möglichkeiten auf dieser Seite ändert
das. Wenn dein Smartphone oder ein zweiter Computer deinen Hub nutzen soll, verlege den Hub auf
einen Server: siehe [Postern einrichten](setup.md). Der Rest dieser Seite gilt für Hubs, die mit
Docker oder systemd installiert sind.
:::

Das ist Absicht. Ohne weitere Einrichtung spricht der Hub unverschlüsseltes HTTP, und dabei
können alle auf dem Weg dein Passwort, deine Sitzung und deine Mails mitlesen. Ein Hub, der
erreichbar ist, bevor du den Einrichtungsassistenten abgeschlossen hast, kann außerdem von
jemand anderem übernommen werden (der Einrichtungscode schützt davor, aber es gibt keinen Grund,
das Risiko einzugehen). Der Hub bleibt deshalb privat, bis du etwas davorsetzt, das
verschlüsselt, oder entscheidest, dass dein Heimnetz ausreicht.

Für Mails braucht der Hub nie eingehende Verbindungen. Er verbindet sich nach außen mit deinen
Mail-Anbietern und mit dem Push-Relay. Deshalb funktioniert er hinter einem Heimrouter, hinter
CGNAT und auf einem Laptop. Nur deine eigenen Geräte brauchen einen Weg hinein.

## Die Möglichkeiten

| | [Tailscale](reach/tailscale.md) | [Reverse-Proxy und eine Domain](reach/reverse-proxy.md) | [Cloudflare Tunnel](reach/cloudflare.md) | [Nur im LAN](reach/lan.md) | [Eingebautes TLS](reach/https.md) |
|---|---|---|---|---|---|
| **Wer den Hub erreicht** | Nur Geräte, die in deinem Tailnet angemeldet sind | Alle im Internet (danach die Anmeldung des Hubs) | Alle im Internet, oder nur du mit Cloudflare Access | Geräte in deinem Heimnetz | Alle im Internet |
| **HTTPS** | Ja, ein echtes Zertifikat für `*.ts.net` | Ja (Let's Encrypt über Caddy, certbot oder Traefik) | Ja, das Zertifikat von Cloudflare | Nein | Ja (Let's Encrypt oder dein eigenes Zertifikat) |
| **Passkeys, Google-Anmeldung, Web Push** | Ja | Ja | Ja | Nein | Ja |
| **Smartphones unterwegs** | Ja, mit der Tailscale-App auf dem Smartphone | Ja | Ja | Nein | Ja |
| **Offene Ports am Router** | Keine | 80 und 443 | Keine | Keine | 80 und 443 |
| **Du brauchst** | Ein kostenloses Tailscale-Konto | Eine Domain, eine öffentliche IP-Adresse | Eine Domain bei Cloudflare | Nichts | Eine Domain, eine öffentliche IP-Adresse |
| **Wer deinen Datenverkehr sieht** | Niemand (WireGuard, Ende-zu-Ende) | Niemand | Cloudflare (entschlüsselt unterwegs) | Alle in deinem Netzwerk | Niemand |
| **Aufwand** | Gering | Mittel | Mittel | Am geringsten | Mittel |

[HTTPS und Passkeys](reach/https.md) behandelt außerdem deine eigenen Zertifikate und erklärt,
warum selbstsignierte Zertifikate mit den Apps nicht funktionieren.

## Was HTTPS braucht

Mehrere Funktionen gehen nur, wenn du den Hub über HTTPS erreichst oder über `localhost` auf
demselben Rechner:

| Funktion | Ohne HTTPS | Warum |
|---|---|---|
| **Passkeys** | Werden nicht angeboten. **Einstellungen → Sicherheit** zeigt „Passkeys funktionieren nur, wenn du deinen Hub über eine sichere Adresse (https) öffnest.“ Der Hub beantwortet eine Passkey-Anfrage mit „Passkeys need a secure connection: open the Hub over HTTPS (set POSTERN_PUBLIC_URL) or via localhost.“ | Browser erlauben WebAuthn nur in einem sicheren Kontext, gebunden an einen Domainnamen. Der Hub bietet Passkeys nie auf einer IP-Adresse an, auch nicht über HTTPS. |
| **Google-Anmeldung für Gmail** (dein eigener OAuth-Client) | „Google sign-in needs the Hub to be reachable over HTTPS (or on localhost). Use an app password with IMAP instead, or set up HTTPS.“ | Google akzeptiert nur `https://`-Weiterleitungsadressen oder Loopback. |
| **Microsoft-Anmeldung im Browser** | „Microsoft sign-in in the browser needs the Hub to be reachable over HTTPS (or on localhost). Use the sign-in with a code instead.“ | Dieselbe Regel für Weiterleitungsadressen. Die Anmeldung mit einem Code funktioniert weiterhin. |
| **Web Push** (Benachrichtigungen im Browser) und der Service Worker der Web-App | Der Browser bietet sie nicht an. | Browser erlauben beides nur in einem sicheren Kontext. |
| **Smartphones** | Nur in deinem Heimnetz möglich und mit Einschränkungen (siehe [Nur im LAN](reach/lan.md)). | iOS und Android lehnen unverschlüsseltes HTTP zu den meisten Adressen ab. |

Passwort mit TOTP funktioniert überall, auch über unverschlüsseltes HTTP.

## Zwei Einstellungen, die du bei jeder Variante brauchst

### POSTERN_PUBLIC_URL

Die Adresse, die man eintippt, um deinen Hub zu öffnen: Schema, Hostname und, falls es nicht 443
oder 80 ist, der Port. Kein abschließender Schrägstrich, kein Pfad. Beispiele:
`https://mail.example.com`, `https://hub.tailnet-1234.ts.net`, `http://192.168.1.20:8080`.

Der Hub nutzt sie für:

- Links in Einladungen und in QR-Codes zum Verbinden,
- die Weiterleitungsadressen für Google, Microsoft und Single Sign-on,
- Passkeys (der Hostname wird zur Domain des Passkeys),
- die Same-Origin-Prüfung, die jede Änderung in der Web-App schützt. Eine Anfrage, deren
  `Origin` nicht zu diesem Host passt, wird mit „Cross-origin request rejected“ abgewiesen.

Ist sie leer, rät der Hub die Adresse aus jeder Anfrage. Das funktioniert auf `localhost`, aber
Einladungslinks nutzen dann die Adresse, die der einladende Browser verwendet hat, Passkeys
funktionieren nur auf localhost, und `postern-hub doctor` warnt: „POSTERN_PUBLIC_URL is not set:
invite and pairing links use whatever address a browser used, and passkeys only work on
localhost“. Der Hub startet nicht, wenn der Wert keine absolute `http://`- oder `https://`-URL
ist:

```text
error: POSTERN_PUBLIC_URL must be an absolute http(s) URL, got "mail.example.com"
```

### POSTERN_TRUST_PROXY

Standardmäßig aus. Schalte es ein (`true`), wenn etwas vor dem Hub Anfragen an ihn weiterreicht:
`tailscale serve`, Caddy, nginx, Traefik oder `cloudflared`. Der Hub glaubt dann den Headern
`X-Forwarded-Proto`, `X-Forwarded-Host` und `X-Forwarded-For`, die der Proxy ergänzt. So weiß
er, dass der Browser HTTPS benutzt hat, welchen Hostnamen er verwendet hat und welche
IP-Adresse der Besucher hat (für Ratenbegrenzungen, das Sicherheitsprotokoll und die
Geräteliste).

Er glaubt diesen Headern nur von den Adressen in `POSTERN_TRUSTED_PROXIES` (standardmäßig
Loopback und private Netzwerke: `127.0.0.0/8,::1/128,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,fc00::/7`).
Lass `POSTERN_TRUST_PROXY` aus, wenn nichts den Hub proxyt, zum Beispiel bei
[Nur im LAN](reach/lan.md) oder [eingebautem TLS](reach/https.md). Sonst könnte sich jedes
Gerät, das direkt mit dem Hub spricht, als jemand anderes ausgeben. Die vollständigen Regeln
stehen unter [Konfiguration](configuration.md).

### Wo du sie einstellst

::: os docker
`compose.yaml` reicht beide durch, also gehören sie in `~/postern/.env`:

```sh
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
```

Übernimm die Änderung mit:

```sh
cd ~/postern && docker compose up -d
```

Andere Variablen (`POSTERN_TRUSTED_PROXIES`, `POSTERN_CLIENT_IP_HEADER`, die TLS- und
Access-Einstellungen) reicht `compose.yaml` nicht durch. Trage sie in
`~/postern/compose.override.yaml` ein:

```yaml
services:
  hub:
    environment:
      POSTERN_CLIENT_IP_HEADER: CF-Connecting-IP
```
:::
::: os debian fedora raspi
Bearbeite `/etc/postern/hub.env`:

```sh
sudoedit /etc/postern/hub.env
```

```ini
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
```

Pro Zeile ein `KEY=value`, und keine Kommentare hinter einem Wert (systemd würde sie als Teil des
Werts behalten). Übernimm die Änderung mit:

```sh
sudo systemctl restart postern-hub
```
:::
::: os windows
Bearbeite `C:\ProgramData\Postern\Hub\hub.env` in PowerShell als Administrator:

```powershell
notepad C:\ProgramData\Postern\Hub\hub.env
```

```ini
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
```

Pro Zeile ein `KEY=value`, und keine Kommentare hinter einem Wert. Übernimm die Änderung mit:

```powershell
Restart-Service PosternHub
```
:::
::: os desktop
Die Desktop-App setzt diese Werte selbst, und du kannst sie nicht ändern. Ihr Hub ist nur für
diesen Computer da.
:::

## So entscheidest du

1. **Willst du Postern nur auf einem Computer nutzen?** Dann reicht der eingebaute Hub der
   Desktop-App. Du brauchst nichts von dieser Seite.
2. **Sollen nur deine eigenen Geräte den Hub erreichen?** Nimm [Tailscale](reach/tailscale.md).
   Das ist die empfohlene Wahl: Nichts ist im Internet erreichbar, du bekommst ein echtes
   Zertifikat, und es funktioniert auch auf Smartphones im Mobilfunknetz. Alle, die den Hub
   nutzen, brauchen die Tailscale-App.
3. **Willst du eine normale Webadresse, die in jedem Browser ohne App funktioniert?** Nimm einen
   [Reverse-Proxy mit deiner eigenen Domain](reach/reverse-proxy.md), wenn du die Ports 80 und
   443 an deinem Router öffnen oder den Hub auf einem VPS betreiben kannst. Wenn du keine Ports
   öffnen kannst (CGNAT, der Router des Vermieters), nimm [Cloudflare Tunnel](reach/cloudflare.md)
   und nimm in Kauf, dass Cloudflare den Datenverkehr sieht. Ergänze Cloudflare Access, um
   Fremde von der Anmeldeseite fernzuhalten.
4. **Läuft der Hub auf einem Server mit öffentlicher IP, auf dem nichts anderes die Ports 80 und
   443 nutzt?** Das [eingebaute TLS](reach/https.md) des Hubs erspart dir einen eigenen Proxy.
5. **Ist alles bei dir zu Hause, und Passkeys oder die Google-Anmeldung sind dir egal?**
   [Nur im LAN](reach/lan.md) geht am schnellsten. Smartphones synchronisieren dann nur zu
   Hause.

Du kannst deine Meinung später ändern. Ein Wechsel bedeutet eine neue `POSTERN_PUBLIC_URL`. Zwei
Dinge ziehen mit um: Geräte müssen auf die neue Adresse zeigen (melde sie erneut an oder
verbinde sie erneut), und Passkeys sind an den alten Hostnamen gebunden, also lege neue an.
Siehe [Die Domain später ändern](reach/https.md#die-domain-später-ändern).

## Prüfen, was der Hub denkt

Zwei Stellen zeigen, wie der Hub sich selbst sieht:

- In der Web-App listet **Einstellungen → Admin → Status** die **Webadresse** (deine
  `POSTERN_PUBLIC_URL` oder „Nicht festgelegt“) und **Sichere Verbindung (https)**. Warnungen
  erscheinen darüber, zum Beispiel „No HTTPS public URL: passkeys and Google sign-in
  unavailable.“
- `postern-hub doctor` ruft `POSTERN_PUBLIC_URL/api/v1/info` vom Server selbst ab und prüft das
  Zertifikat:

::: os docker
```sh
cd ~/postern && docker compose exec hub postern-hub doctor
```
:::
::: os debian fedora raspi
```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub doctor'
```
:::
::: os windows
In PowerShell als Administrator:

```powershell
& "C:\Program Files\Postern Hub\postern-hub.exe" doctor
```
:::
::: os desktop
Für den eingebauten Hub nicht verfügbar. Seine Adresse ist immer `http://localhost:<Port>`.
:::

Schau dir den Abschnitt **Network** an:

```text
Network
✓ https://mail.example.com is reachable (Hub 0.9.0)
✓ TLS certificate for mail.example.com valid until 2027-03-02
```

`✓` ist in Ordnung, `!` ist eine Warnung, `✗` ist ein Problem. Mehr zum Bericht:
[Doctor](admin/doctor.md).
