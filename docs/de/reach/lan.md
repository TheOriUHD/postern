---
description: Mach den Hub in deinem Heimnetz über unverschlüsseltes HTTP erreichbar, was ohne HTTPS nicht mehr geht und wie du ihn trotzdem sicher hältst.
sidebar: Nur im LAN
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Den Hub nur in deinem Heimnetz erreichbar machen

Diese Seite sorgt dafür, dass der Hub in deinem lokalen Netzwerk antwortet, zum Beispiel unter
`http://192.168.1.20:8080`, ohne HTTPS und ohne dass etwas aus dem Internet erreichbar ist. Das
ist die schnellste Möglichkeit, aber auch die mit den meisten Einschränkungen. Die anderen
findest du unter [Den Hub erreichbar machen](../reach.md).

> [!TIP]
> **Hast du den [Installer](../setup.md) benutzt?** Er erledigt das für dich, wenn du **This
> machine's address on your network** wählst. Er lässt den Hub im Netzwerk lauschen und setzt
> seine Adresse. Zum späteren Wechseln startest du den Installer erneut und wählst **Change how
> it is set up**.
> Diese Seite ist dafür da, es von Hand zu machen oder zu verstehen, was eingerichtet wurde. Mit
> dem Installer liegen die Docker-Dateien in `/opt/postern` statt in `~/postern`, und das
> Programm ist `/usr/local/bin/postern-hub`.

## Was du aufgibst

Ohne HTTPS:

| | Im LAN über HTTP |
|---|---|
| Web-App, Passwort mit TOTP | Funktioniert |
| **Passkeys** | Nicht verfügbar. Der Hub bietet Passkeys nie über unverschlüsseltes HTTP an und nie auf einer IP-Adresse. |
| **Google-Anmeldung für Gmail** | Nicht verfügbar. Nutze ein App-Passwort mit IMAP ([Gmail](../providers/gmail.md)). |
| **Microsoft-Anmeldung im Browser** | Nicht verfügbar. Die Anmeldung mit einem Code funktioniert weiterhin ([Microsoft](../providers/microsoft.md)). |
| **Web Push** im Browser | Nicht verfügbar. |
| **Smartphones** | Nur zu Hause, und unter Android nur mit einem lokalen Hostnamen (siehe unten). Mails selbst funktionieren auch unterwegs weiter, weil die Apps direkt mit deinen Anbietern sprechen. Einstellungen und neue Geräte warten, bis du wieder zu Hause bist. |
| **Desktop-App** | Warnt, bevor sie sich verbindet (siehe unten). |
| **Privatsphäre im Netzwerk** | Dein Passwort, deine Sitzung und die Mails, die du in der Web-App liest, laufen unverschlüsselt durch dein Netzwerk. Alle im selben WLAN können sie mitlesen. |

**Einstellungen → Admin → Status** zeigt „No HTTPS public URL: passkeys and Google sign-in
unavailable.“, und `postern-hub doctor` warnt „POSTERN_PUBLIC_URL is not HTTPS: passkeys and
Google sign-in are unavailable“. Beides ist hier zu erwarten.

Wenn dir davon etwas wichtig ist, nimm stattdessen [Tailscale](tailscale.md): Das dauert zehn
Minuten länger und gibt dir HTTPS zu Hause und unterwegs.

::: os desktop
Der eingebaute Hub der Desktop-App lässt sich nicht für das Netzwerk öffnen. Er lauscht nur auf
`127.0.0.1`, und seine Adresse ist fest auf `http://localhost:<Port>` gesetzt, sodass andere
Geräte in deinem LAN ihn nicht erreichen. Um einen Hub mit deinem Smartphone oder anderen
Computern zu teilen, betreibe ihn auf einem Server oder einem Rechner, der immer läuft, wie in
[Postern einrichten](../setup.md) beschrieben, und wähle dann oben diese Methode.
:::
::: os docker debian fedora raspi
Die folgenden Schritte lassen den Hub im Netzwerk lauschen, geben ihm eine feste Adresse, öffnen
die Firewall und teilen ihm seine URL mit.
:::
::: os windows
Die folgenden Schritte lassen den Hub im Netzwerk lauschen, geben ihm eine feste Adresse, öffnen
die Windows-Firewall und teilen ihm seine URL mit. Führe die Befehle in PowerShell als
Administrator aus.
:::

## 1. Dem Hub eine feste Adresse geben

Dein Smartphone und deine Apps merken sich die Adresse des Hubs. Wenn der Router dem Hub-Rechner
nach einem Neustart eine neue IP-Adresse gibt, finden sie ihn nicht mehr. Gib dem Rechner eine
feste Adresse:

1. Such auf dem Hub-Rechner seine aktuelle Adresse:

   ```sh
   hostname -I
   ```

2. Such in der Weboberfläche deines Routers die Liste der DHCP-Clients (oft unter **LAN**,
   **Netzwerk** oder **DHCP**) und reserviere die aktuelle Adresse für diesen Rechner. Router
   nennen das statische Zuweisung, Adressreservierung oder „diesem Gerät immer diese
   IP-Adresse zuweisen“.

Diese Seite nutzt `192.168.1.20` als Beispiel; nimm deine eigene.

> **Prüfen:** Starte den Hub-Rechner neu. `hostname -I` zeigt danach dieselbe Adresse.

> **Wenn es nicht geklappt hat:** Manche Router übernehmen eine Reservierung erst, wenn der
> Rechner seine Lease erneuert. Starte den Rechner noch einmal neu, oder setze stattdessen in den
> Netzwerkeinstellungen des Rechners eine statische Adresse (außerhalb des DHCP-Bereichs des
> Routers).

## 2. Im Netzwerk lauschen

::: os docker
`POSTERN_BIND` legt fest, auf welcher Host-Adresse Docker den Port des Hubs veröffentlicht. Trag
in `~/postern/.env` ein:

```sh
POSTERN_BIND=0.0.0.0:8080
```

`8080` allein bedeutet dasselbe. Um nur auf einer Netzwerkkarte zu veröffentlichen, nimm ihre
Adresse: `POSTERN_BIND=192.168.1.20:8080`.
:::
::: os debian fedora raspi
Ändere `POSTERN_LISTEN` in `/etc/postern/hub.env` (`sudoedit /etc/postern/hub.env`):

```ini
POSTERN_LISTEN=0.0.0.0:8080
```

`0.0.0.0` steht für alle IPv4-Adressen des Rechners. Um nur auf einer Netzwerkkarte zu lauschen,
nimm ihre Adresse: `POSTERN_LISTEN=192.168.1.20:8080`. Für IPv4 und IPv6 nimm `:8080`.
:::
::: os windows
Ändere `POSTERN_LISTEN` in `C:\ProgramData\Postern\Hub\hub.env`
(`notepad C:\ProgramData\Postern\Hub\hub.env`):

```ini
POSTERN_LISTEN=0.0.0.0:8080
```

`0.0.0.0` steht für alle IPv4-Adressen des Rechners. Um nur auf einer Netzwerkkarte zu lauschen,
nimm ihre Adresse: `POSTERN_LISTEN=192.168.1.20:8080`. Für IPv4 und IPv6 nimm `:8080`.
:::
::: os desktop
Für den eingebauten Hub nicht verfügbar.
:::

## 3. Dem Hub seine Adresse mitteilen

Trag die Adresse genau so ein, wie du sie eintippen wirst, und lass `POSTERN_TRUST_PROXY` aus:
Hier proxyt nichts den Hub, und mit eingeschaltetem Wert könnte jedes Gerät in deinem LAN seine
IP-Adresse fälschen.

::: os docker
Trag in `~/postern/.env` ein:

```sh
POSTERN_PUBLIC_URL=http://192.168.1.20:8080
POSTERN_TRUST_PROXY=false
```

Übernimm die Änderung:

```sh
cd ~/postern && docker compose up -d
```
:::
::: os debian fedora raspi
Trag in `/etc/postern/hub.env` ein:

```ini
POSTERN_PUBLIC_URL=http://192.168.1.20:8080
```

Entferne eine eventuell vorhandene Zeile `POSTERN_TRUST_PROXY=true`. Übernimm die Änderung:

```sh
sudo systemctl restart postern-hub
```
:::
::: os windows
Trag in `C:\ProgramData\Postern\Hub\hub.env` ein:

```ini
POSTERN_PUBLIC_URL=http://192.168.1.20:8080
```

Entferne eine eventuell vorhandene Zeile `POSTERN_TRUST_PROXY=true`. Übernimm die Änderung:

```powershell
Restart-Service PosternHub
```
:::
::: os desktop
Für den eingebauten Hub nicht verfügbar.
:::

Wenn dein Router den Rechnern lokale Namen gibt (zum Beispiel `hub.lan` oder `hub.home.arpa`)
oder der Rechner sich per mDNS ankündigt (Raspberry Pi OS tut das: standardmäßig als
`raspberrypi.local`), kannst du den Namen statt der IP-Adresse benutzen:
`POSTERN_PUBLIC_URL=http://hub.lan:8080`. Das hilft unter Android, siehe [Smartphones](#smartphones).

## 4. Die Firewall für dein Netzwerk öffnen

::: os docker
Docker veröffentlicht den Port mit eigenen Firewall-Regeln, die ufw und firewalld umgehen: Mit
`POSTERN_BIND=0.0.0.0:8080` ist der Port für jedes Netzwerk offen, in dem der Host hängt, egal
was ufw sagt. Wenn der Host auch aus dem Internet erreichbar ist (ein VPS oder ein Router, der
Ports dorthin weiterleitet), veröffentliche nur auf der LAN-Adresse
(`POSTERN_BIND=192.168.1.20:8080`).
:::
::: os debian raspi
Wenn du ufw benutzt, erlaube Port 8080 nur aus deinem Heimnetz:

```sh
sudo ufw allow from 192.168.1.0/24 to any port 8080 proto tcp
```

Nimm deinen eigenen Netzbereich (die ersten drei Teile der Adresse des Hubs, dann `.0/24`, passt
für die meisten Heimnetze). Ohne Firewall musst du nichts tun.
:::
::: os fedora
firewalld blockiert Port 8080 auf Fedora Server. Öffne ihn:

```sh
sudo firewall-cmd --permanent --add-port=8080/tcp
sudo firewall-cmd --reload
```

In der Standardzone von Fedora Workstation sind Ports über 1024 schon erlaubt, es kann also auch
ohne das gehen.
:::
::: os windows
Die Windows-Firewall blockiert Port 8080. Erlaube ihn aus deinem lokalen Netzwerk, nur für
private und Domänennetzwerke:

```powershell
New-NetFirewallRule -DisplayName "Postern Hub" -Direction Inbound -Protocol TCP -LocalPort 8080 -Action Allow -Profile Domain,Private -RemoteAddress LocalSubnet
```

Der Installer fügt mit **This machine's address on your network** selbst eine solche Regel
hinzu. Wenn Windows dein Netzwerk als öffentlich einstuft, greift die Regel nicht. Prüfe das mit
`Get-NetConnectionProfile`, und wenn dort für dein Heimnetz `Public` steht, ändere es (nimm den
`InterfaceAlias`, der dort steht):

```powershell
Set-NetConnectionProfile -InterfaceAlias "Ethernet" -NetworkCategory Private
```
:::
::: os desktop
Für den eingebauten Hub nicht verfügbar.
:::

> **Prüfen:** Öffne von einem anderen Computer in deinem Netzwerk `http://192.168.1.20:8080`. Die
> Anmeldeseite oder der Einrichtungsassistent erscheint. Oder, von diesem Computer aus:
>
> ```sh
> curl -s http://192.168.1.20:8080/api/v1/info
> ```
>
> gibt JSON mit `"apiVersion":1` aus.

> **Wenn es nicht geklappt hat:**
> - „Connection refused“: Der Hub lauscht noch auf `127.0.0.1`. Auf dem Hub-Rechner muss
>   `sudo ss -tlnp | grep 8080` `0.0.0.0:8080` (oder `*:8080`) zeigen, nicht `127.0.0.1:8080`.
> - Der Browser wartet und läuft in ein Timeout: Eine Firewall verwirft die Verbindung (Schritt 4),
>   oder der andere Computer hängt in einem Gast-WLAN, das vom Hauptnetz getrennt ist.
> - „Cross-origin request rejected“, wenn du etwas änderst: Du hast den Hub mit einer anderen
>   Adresse geöffnet als `POSTERN_PUBLIC_URL` (zum Beispiel mit dem Namen statt der IP). Nimm
>   überall dieselbe.

## Desktop-App

Wenn du `http://192.168.1.20:8080` eingibst, prüft die Desktop-App den Hub und warnt dann:

> **Diese Verbindung ist nicht verschlüsselt**
> 192.168.1.20:8080 nutzt unverschlüsseltes HTTP, deshalb laufen dein Passwort und deine Mails
> ungeschützt durch das Netzwerk. Nimm lieber HTTPS (einen Reverse-Proxy) oder Tailscale.

Wähle **Trotzdem verbinden**, um fortzufahren. Bei `localhost` und Tailscale-Adressen
(`*.ts.net`, `100.64.0.0/10`), die schon geschützt sind, fragt die App nicht nach. Siehe
[Desktop-App](../apps/desktop.md).

## Smartphones

Die Smartphone-Apps erlauben unverschlüsseltes HTTP nur zu Adressen im lokalen Netzwerk, und die
Regeln unterscheiden sich zwischen iOS und Android:

| Adresse | iOS | Android (Release-Builds) |
|---|---|---|
| `http://192.168.1.20:8080` (IP-Adresse) | Nur per QR- oder Kopplungscode | **Blockiert** |
| `http://hub.local:8080` (mDNS-Name) | Funktioniert | Funktioniert, wenn das Smartphone `.local`-Namen auflöst |
| `http://hub.lan:8080`, `http://hub.home.arpa:8080`, `http://hub.internal:8080` | Blockiert | Funktioniert |
| `http://hub:8080` (Name aus einem Wort) | Nur per QR- oder Kopplungscode | Blockiert |

Auf iPhone und iPad muss eine eingetippte Hub-Adresse HTTPS verwenden (außer `.local`-Namen);
für die so markierten Adressen verbindest du per QR- oder Kopplungscode.

Android kann nur Hostnamen erlauben, keine IP-Bereiche, deshalb wird ein Hub, den du über seine
LAN-IP-Adresse mit unverschlüsseltem HTTP erreichst, dort abgelehnt. Wenn du Android benutzt,
gib dem Hub in deinem Router einen Namen auf `.lan` oder `.home.arpa`, trag diesen Namen als
`POSTERN_PUBLIC_URL` ein und verbinde das Gerät damit. Oder nimm HTTPS. Details:
[iOS](../apps/ios.md), [Android](../apps/android.md).

Unterwegs erreicht das Smartphone den Hub nicht. Die App funktioniert mit deinen Mails weiter
(sie spricht direkt mit deinen Anbietern) und gleicht sich mit dem Hub ab, sobald du wieder
zu Hause bist. Push-Mitteilungen kommen weiterhin an, weil der Hub sie über das Push-Relay
verschickt ([Push-Relay](../relay.md)).

## Leite unverschlüsseltes HTTP nie ins Internet weiter

Richte an deinem Router keine Portweiterleitung für 8080 ein und nutze keine DMZ-Einstellung, die
alles an den Hub-Rechner schickt. Dein Passwort und deine Mails würden sonst lesbar durchs
Internet laufen, und jeder könnte versuchen, sich anzumelden. Wenn du den Hub von außerhalb
erreichen willst, nimm [Tailscale](tailscale.md), einen [Reverse-Proxy](reverse-proxy.md) oder
[Cloudflare Tunnel](cloudflare.md).
