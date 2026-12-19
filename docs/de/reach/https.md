---
description: Lass den Hub HTTPS selbst ausliefern, mit Let's Encrypt oder deinem eigenen Zertifikat, wie Passkeys an deine Domain gebunden sind, wie du die Domain später änderst und warum selbstsignierte Zertifikate nicht funktionieren.
sidebar: HTTPS und Passkeys
os: [docker, debian, fedora, raspi, windows, desktop]
---

# HTTPS und Passkeys

Diese Seite behandelt HTTPS ohne separaten Proxy: Der Hub kann selbst ein Zertifikat von Let's
Encrypt bekommen oder eines benutzen, das du ihm gibst. Sie erklärt auch, wie Passkeys von deiner
Domain abhängen, was passiert, wenn du die Domain änderst, und warum selbstsignierte Zertifikate
keine Option sind. Wenn du schon [Tailscale](tailscale.md), einen [Reverse-Proxy](reverse-proxy.md)
oder [Cloudflare Tunnel](cloudflare.md) benutzt, hast du HTTPS und brauchst nur die Abschnitte
zu Passkeys.

> [!NOTE]
> Der [Installer](../setup.md) richtet das eigene HTTPS des Hubs nicht ein: Er nutzt stattdessen
> Caddy, Tailscale oder Cloudflare. Die Abschnitte zu Passkeys unten gelten für jede
> Einrichtung.

## Welcher Weg zu HTTPS

| Weg | Zertifikat | Hinweise |
|---|---|---|
| [Tailscale](tailscale.md) | Automatisch, für `*.ts.net` | Nur Geräte in deinem Tailnet. |
| [Reverse-Proxy](reverse-proxy.md) | Automatisch (Caddy, Traefik) oder certbot (nginx) | Am besten, wenn der Rechner auch andere Websites ausliefert. |
| [Cloudflare Tunnel](cloudflare.md) | Das von Cloudflare | Cloudflare entschlüsselt den Datenverkehr. |
| [Eingebaut, Let's Encrypt](#eingebautes-tls-mit-lets-encrypt) | Automatisch | Der Hub braucht die Ports 80 und 443 für sich allein. |
| [Eingebaut, dein eigenes Zertifikat](#eigenes-zertifikat) | Deins | Du erneuerst es und startest den Hub neu. |

::: os desktop
Nichts davon gilt für den eingebauten Hub der Desktop-App. Er läuft unter
`http://localhost:<Port>`, was Browser als sicher behandeln, deshalb funktionieren Passkeys dort
ohne Zertifikat. Andere Geräte erreichen ihn überhaupt nicht. Für HTTPS, das dein Smartphone
nutzen kann, betreibe den Hub auf einem Server ([Postern einrichten](../setup.md)) und wähle
oben diese Methode.
:::
::: os docker debian fedora raspi
Bei eingebautem TLS sitzt nichts vor dem Hub, deshalb bleibt `POSTERN_TRUST_PROXY` aus (der
Standard).
:::
::: os windows
Bei eingebautem TLS sitzt nichts vor dem Hub, deshalb bleibt `POSTERN_TRUST_PROXY` aus (der
Standard). Führe die Befehle unten in PowerShell als Administrator aus.
:::

## Eingebautes TLS mit Let's Encrypt

Ist `POSTERN_TLS_DOMAIN` gesetzt, fordert der Hub bei der ersten HTTPS-Anfrage ein Zertifikat für
genau diese Domain von Let's Encrypt an, speichert es in `<data-dir>/acme` und erneuert es
selbst.

| Variable | Bedeutung |
|---|---|
| `POSTERN_TLS_DOMAIN` | Die Domain, zum Beispiel `mail.example.com`. Der Hub fordert nur für genau diesen Namen ein Zertifikat an. |
| `POSTERN_TLS_EMAIL` | Kontaktadresse für das Let's-Encrypt-Konto, für Hinweise zum Ablauf. Optional, empfohlen. |
| `POSTERN_PUBLIC_URL` | `https://mail.example.com`. |
| `POSTERN_LISTEN` | Wo HTTPS ausgeliefert wird. Nur wenn der Wert genau `:8080` ist (der Standard), wechselt der Hub von selbst auf `:443`. Jeder andere Wert wird unverändert benutzt. |

Der Hub lauscht außerdem immer auf Port **80**, auf allen Adressen: Let's Encrypt prüft dort die
Domain, und der Hub leitet jede andere unverschlüsselte HTTP-Anfrage auf HTTPS um. Kann er
Port 80 nicht öffnen, schreibt er `http->https redirect listener failed` ins Log und läuft
weiter. Zertifikate lassen sich dann trotzdem über Port 443 ausstellen, solange HTTPS auf 443
ausgeliefert wird.

Bevor du anfängst:

- Ein `A`-Eintrag (und, wenn es funktioniert, ein `AAAA`-Eintrag) für `mail.example.com` zeigt
  auf die öffentliche Adresse des Rechners. Siehe
  [Domain auf den Server zeigen lassen](reverse-proxy.md#1-domain-auf-den-server-zeigen-lassen).
- Die Ports 80 und 443 erreichen den Rechner aus dem Internet (Weiterleitung im Router,
  Firewall). Siehe [Ports 80 und 443 öffnen](reverse-proxy.md#2-ports-80-und-443-öffnen).
- Nichts anderes auf dem Rechner nutzt die Ports 80 oder 443.

### Einrichten

::: os docker
Das Image setzt `POSTERN_LISTEN=:8080`, deshalb wechselt der Hub im Container mit
`POSTERN_TLS_DOMAIN` auf `:443` und öffnet auch `:80`. In Compose ändern sich drei Dinge: die
TLS-Variablen, die veröffentlichten Ports und der Health-Check des Images, der noch
`http://127.0.0.1:8080/api/v1/info` abfragt und den Container als fehlerhaft markieren würde.

In `~/postern/.env`:

```sh
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=false
```

Lege `~/postern/compose.override.yaml` an (oder ergänze sie):

```yaml
services:
  hub:
    environment:
      POSTERN_TLS_DOMAIN: mail.example.com
      POSTERN_TLS_EMAIL: you@example.com
    ports:
      - "80:80"
      - "443:443"
    healthcheck:
      disable: true
```

Die Ports kommen zur Zuordnung `127.0.0.1:8080` aus `compose.yaml` hinzu, die einfach ungenutzt
bleibt. Zertifikate liegen im Daten-Volume (`/data/acme`) und überstehen deshalb Updates.

Die Docker Engine erlaubt Prozessen in Containern, Ports unter 1024 ohne zusätzliche Rechte zu
öffnen, also kann der Nicht-Root-Benutzer des Hubs (uid 10001) trotz `cap_drop: ALL` die Ports 80
und 443 belegen. Zeigt das Log `listen tcp :443: bind: permission denied`, tut dein Docker das
nicht standardmäßig. Ergänze dann beim Service `hub` in der Override-Datei:

```yaml
    sysctls:
      net.ipv4.ip_unprivileged_port_start: 0
```

Übernimm die Änderung:

```sh
cd ~/postern && docker compose up -d
```
:::
::: os debian fedora raspi
Die Ports 80 und 443 sind privilegiert. Die Unit startet den Hub als Benutzer `postern` ohne
jegliche Capabilities, deshalb muss ihm erlaubt werden, sie zu belegen. Lege ein Drop-in an:

```sh
sudo systemctl edit postern-hub
```

und trag zwischen den Kommentarzeilen ein, die der Editor zeigt:

```ini
[Service]
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
```

Setze dann die Variablen des Hubs in `/etc/postern/hub.env` (`sudoedit /etc/postern/hub.env`). Die
Datei setzt `POSTERN_LISTEN=127.0.0.1:8080`; ändere das auf `:443`, denn der Hub wechselt nur
dann von selbst auf 443, wenn der Wert `:8080` ist:

```ini
POSTERN_LISTEN=:443
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TLS_DOMAIN=mail.example.com
POSTERN_TLS_EMAIL=you@example.com
```

Entferne `POSTERN_TRUST_PROXY=true`, falls es dort steht. Übernimm die Änderung:

```sh
sudo systemctl restart postern-hub
```

Zertifikate liegen in `/var/lib/postern/acme`.
:::
::: os windows
Windows erlaubt dem Dienstkonto des Hubs, die Ports 80 und 443 ohne zusätzliche Rechte zu
öffnen. Setze die Variablen des Hubs in `C:\ProgramData\Postern\Hub\hub.env`
(`notepad C:\ProgramData\Postern\Hub\hub.env`). Der Installer hat `POSTERN_LISTEN` schon
gesetzt; ändere es auf `:443`, denn der Hub wechselt nur dann von selbst auf 443, wenn der Wert
`:8080` ist:

```ini
POSTERN_LISTEN=:443
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TLS_DOMAIN=mail.example.com
POSTERN_TLS_EMAIL=you@example.com
```

Entferne `POSTERN_TRUST_PROXY=true`, falls es dort steht. Öffne beide Ports in der
Windows-Firewall und übernimm die Änderung:

```powershell
New-NetFirewallRule -DisplayName "Postern Hub HTTPS" -Direction Inbound -Protocol TCP -LocalPort 80,443 -Action Allow
Restart-Service PosternHub
```

Zertifikate liegen in `C:\ProgramData\Postern\Hub\data\acme`. Läuft auf dem Rechner IIS, belegt er
die Ports 80 und 443; beende ihn oder nimm stattdessen einen [Reverse-Proxy](reverse-proxy.md).
:::
::: os desktop
Für den eingebauten Hub nicht verfügbar.
:::

> **Prüfen:** Das Log des Hubs zeigt `listening (TLS)` mit `addr=:443`. Öffne
> `https://mail.example.com` in einem Browser; die erste Anfrage dauert ein paar Sekunden, bis das
> Zertifikat ausgestellt ist. Dann:
>
> ```sh
> curl -sI https://mail.example.com/api/v1/info
> ```
>
> gibt Status 200 aus, und `postern-hub doctor` zeigt `✓ automatic TLS (ACME) for mail.example.com`
> und `✓ TLS certificate for mail.example.com valid until ...`.

> **Wenn es nicht geklappt hat:**
> - `listen tcp :443: bind: permission denied`: Das Capability-Drop-in fehlt (systemd), oder du
>   brauchst den sysctl von oben (Docker). `systemctl cat postern-hub` zeigt, ob das Drop-in
>   aktiv ist.
> - `bind: address already in use`: Ein anderes Programm nutzt den Port.
>   `sudo ss -tlnp | grep -E ':(80|443) '` nennt es.
> - Der Browser zeigt einen Zertifikatsfehler und das Log enthält `acme/autocert`-Fehler: Let's
>   Encrypt erreicht den Rechner nicht auf Port 80 oder 443, oder der DNS-Eintrag zeigt woandershin.
>   Behebe das und versuche es dann erneut. Starte den Hub nicht immer wieder neu: Let's Encrypt
>   begrenzt fehlgeschlagene Versuche pro Stunde.
> - Die Adresse, die du öffnest, ist nicht genau `POSTERN_TLS_DOMAIN` (zum Beispiel
>   `www.mail.example.com` oder die IP-Adresse): Der Hub fordert für andere Namen keine
>   Zertifikate an.

## Eigenes Zertifikat

Wenn du schon ein Zertifikat hast (von deinem eigenen ACME-Client, einer Firmen-CA oder ein
Wildcard-Zertifikat), gib dem Hub die Dateien:

| Variable | Bedeutung |
|---|---|
| `POSTERN_TLS_CERT` | PEM-Datei mit dem Zertifikat und seiner Kette (`fullchain.pem`). |
| `POSTERN_TLS_KEY` | PEM-Datei mit dem privaten Schlüssel. |

Beide müssen zusammen gesetzt sein, sonst startet der Hub nicht und meldet `POSTERN_TLS_CERT and
POSTERN_TLS_KEY must be set together`. Der Benutzer, als der der Hub läuft, muss die Dateien lesen
können.

Mit einer Zertifikatsdatei liefert der Hub HTTPS auf `POSTERN_LISTEN` aus, wie es ist (kein
Wechsel auf 443), und öffnet keinen Port 80. Der Hub liest die Dateien nur einmal beim Start:
Starte ihn nach dem Erneuern des Zertifikats neu.

::: os docker
Binde die Dateien schreibgeschützt ein und liefere HTTPS auf dem Host-Port 443 aus. In
`~/postern/.env`:

```sh
POSTERN_BIND=443
POSTERN_PUBLIC_URL=https://mail.example.com
```

`POSTERN_BIND=443` veröffentlicht den Host-Port 443 auf allen Adressen für den Port 8080 des
Containers, auf dem der Hub jetzt HTTPS spricht. In `~/postern/compose.override.yaml`:

```yaml
services:
  hub:
    environment:
      POSTERN_TLS_CERT: /tls/fullchain.pem
      POSTERN_TLS_KEY: /tls/privkey.pem
    volumes:
      - /etc/postern/tls:/tls:ro
    healthcheck:
      disable: true
```

Der Health-Check ist abgeschaltet, weil er unverschlüsseltes HTTP auf Port 8080 abfragt. Die
Dateien müssen für uid 10001 lesbar sein:

```sh
sudo chown -R 10001:10001 /etc/postern/tls
sudo chmod 600 /etc/postern/tls/privkey.pem
```

Übernimm die Änderung:

```sh
cd ~/postern && docker compose up -d
```
:::
::: os debian fedora raspi
Leg die Dateien in `/etc/postern/tls/` ab (die Unit kann keine Dateien unter `/home` lesen) und
mach sie für den Benutzer `postern` lesbar:

```sh
sudo install -d -o root -g postern -m 0750 /etc/postern/tls
sudo install -o root -g postern -m 0644 fullchain.pem /etc/postern/tls/fullchain.pem
sudo install -o root -g postern -m 0640 privkey.pem /etc/postern/tls/privkey.pem
```

In `/etc/postern/hub.env`:

```ini
POSTERN_LISTEN=:443
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TLS_CERT=/etc/postern/tls/fullchain.pem
POSTERN_TLS_KEY=/etc/postern/tls/privkey.pem
```

Für Port 443 ergänze das Capability-Drop-in aus [dem Abschnitt oben](#einrichten). Bei einem Port
über 1024 (zum Beispiel `POSTERN_LISTEN=:8443` und
`POSTERN_PUBLIC_URL=https://mail.example.com:8443`) brauchst du es nicht. Übernimm die Änderung:

```sh
sudo systemctl restart postern-hub
```
:::
::: os windows
Leg die Dateien in `C:\ProgramData\Postern\Hub\tls` ab. Ein Ordner dort übernimmt die
Zugriffsliste des Hub-Ordners, sodass SYSTEM, Administratoren und das Konto des Hubs die Dateien
lesen können, sonst niemand:

```powershell
New-Item -ItemType Directory C:\ProgramData\Postern\Hub\tls
Copy-Item fullchain.pem, privkey.pem C:\ProgramData\Postern\Hub\tls
```

In `C:\ProgramData\Postern\Hub\hub.env`:

```ini
POSTERN_LISTEN=:443
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TLS_CERT=C:\ProgramData\Postern\Hub\tls\fullchain.pem
POSTERN_TLS_KEY=C:\ProgramData\Postern\Hub\tls\privkey.pem
```

Öffne den Port in der Windows-Firewall (`New-NetFirewallRule -DisplayName "Postern Hub HTTPS"
-Direction Inbound -Protocol TCP -LocalPort 443 -Action Allow`) und übernimm die Änderung:

```powershell
Restart-Service PosternHub
```
:::
::: os desktop
Für den eingebauten Hub nicht verfügbar.
:::

> **Prüfen:** `postern-hub doctor` zeigt `✓ TLS certificate for /etc/postern/tls/fullchain.pem valid
> until ...` (in Docker der Pfad im Container), und
> `curl -sI https://mail.example.com/api/v1/info` gibt Status 200 aus.

> **Wenn es nicht geklappt hat:** Die Meldungen von doctor nennen das Problem:
> `cannot read POSTERN_TLS_CERT ...` (Berechtigungen oder Pfad),
> `POSTERN_TLS_CERT ... is not a PEM certificate` (falsches Format: Konvertiere es mit
> `openssl x509 -in cert.der -inform der -out fullchain.pem`) oder
> `TLS certificate for ... expires in N days` (erneuere es und starte den Hub dann neu).

## HSTS

Immer wenn eine Anfrage über HTTPS ankommt (direkt oder über einen vertrauenswürdigen Proxy, der
das meldet), sendet der Hub `Strict-Transport-Security: max-age=31536000`. Browser lehnen dann
für ein Jahr unverschlüsseltes HTTP für diesen Hostnamen ab. Du kannst denselben Namen später
nicht wieder auf `http://` zurückstellen; Browser bestehen auf HTTPS. Nimm einen anderen Namen,
falls du das je brauchst.

## Passkeys und deine Domain

Ein Passkey ist an eine Domain gebunden, die „Relying Party ID“. Der Hub nimmt dafür den
Hostnamen aus `POSTERN_PUBLIC_URL` (oder, wenn die leer ist, den der Adresse im Browser):

- `https://mail.example.com` ergibt Passkeys für `mail.example.com`.
- `https://hub.tailnet-1234.ts.net` ergibt Passkeys für `hub.tailnet-1234.ts.net`.
- `http://localhost:8080` funktioniert auch, weil Browser localhost als sicher behandeln.

Der Hub bietet keine Passkeys an:

- über unverschlüsseltes HTTP auf einem anderen Namen als localhost,
- auf einer IP-Adresse, auch nicht mit HTTPS (`https://192.168.1.20` hat keine Passkeys).

In der Web-App steht dann unter **Einstellungen → Sicherheit**: „Passkeys funktionieren nur, wenn
du deinen Hub über eine sichere Adresse (https) öffnest.“ Passwort mit TOTP funktioniert weiter.
Wie du Passkeys hinzufügst und nutzt: [Anmeldemethoden](../admin/sign-in.md).

## Die Domain später ändern

Wenn sich `POSTERN_PUBLIC_URL` auf einen anderen Hostnamen ändert (zum Beispiel von Tailscale auf
deine eigene Domain), behandeln der Browser und das Smartphone den neuen Namen als andere Website:

1. **Passkeys funktionieren nicht mehr.** Sie gehören zum alten Hostnamen. Melde dich mit
   Passwort und TOTP an, lege dann unter **Einstellungen → Sicherheit** einen neuen Passkey an
   und entferne den alten. Stell sicher, dass jede Person ein Passwort und TOTP (oder einen
   anderen Zugang) hat, bevor du wechselst.
2. **Angemeldete Geräte behalten die alte Adresse.** Melde die Desktop-Apps mit der neuen
   Adresse erneut an und verbinde Smartphones erneut ([Geräte verbinden](../apps/pairing.md)).
3. **Die Weiterleitungsadressen von Google und Microsoft ändern sich.** Wenn du eigene
   OAuth-Clients benutzt, ergänze dort `https://<neuer Host>/api/v1/oauth/callback/google` (und
   `/microsoft`) ([Gmail](../providers/gmail.md), [Microsoft](../providers/microsoft.md)). Dasselbe
   gilt für einen Single-Sign-on-Anbieter (`/api/v1/auth/oidc/callback`).
4. **Bereits verschickte Einladungslinks** zeigen auf die alte Adresse. Schick neue.

Deine Mails, Postfächer und Einstellungen ändern sich nicht.

## Selbstsignierte Zertifikate

Ein selbstsigniertes Zertifikat (oder eines von deiner eigenen CA, die die Geräte nicht kennen)
funktioniert mit den Apps nicht:

- Die **Desktop-App** prüft das Zertifikat mit dem Zertifikatsspeicher deines Computers und
  überspringt diese Prüfung nie. Sie meldet „Das Zertifikat deines Hubs wird nicht als vertrauenswürdig
  eingestuft“ und schlägt ein Zertifikat von Let's Encrypt oder Tailscale vor, oder dass du deine
  eigene Zertifizierungsstelle zu den vertrauenswürdigen Zertifikaten deines Computers
  hinzufügst.
- Die **Smartphone-Apps** nutzen den Zertifikatsspeicher des Smartphones. Sie akzeptieren deine
  eigene CA nur, wenn du sie auf jedem Smartphone installierst und als vertrauenswürdig
  markierst, was umständlich ist und leicht schiefgeht.
- **Browser** zeigen eine Warnung über die ganze Seite. Selbst wenn du sie wegklickst,
  funktionieren Passkeys und Service Worker auf einer Seite mit Zertifikatsfehler nicht.

Wenn dein Hub nur bei dir zu Hause steht und du HTTPS willst, gibt dir [Tailscale](tailscale.md)
ein echtes Zertifikat, ohne dass du etwas öffnen musst. Wenn du eine Domain besitzt, funktioniert
ein Reverse-Proxy mit Let's Encrypt auch für Adressen, die nur zu Hause erreichbar sind, solange
Let's Encrypt die Domain prüfen kann; Caddy und certbot unterstützen dafür auch die DNS-Prüfung,
die hier nicht behandelt wird.
