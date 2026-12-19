---
description: Stell Caddy, nginx oder Traefik vor den Hub, um ihn unter deiner eigenen Domain über HTTPS zu erreichen, mit den vollständigen Konfigurationsdateien, Firewall-Befehlen und Prüfungen.
sidebar: Reverse-Proxy
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Den Hub über einen Reverse-Proxy erreichen

Diese Seite veröffentlicht deinen Hub unter deiner eigenen Domain, zum Beispiel
`https://mail.example.com`, mit einem Zertifikat von Let's Encrypt. Ein Reverse-Proxy (Caddy,
nginx oder Traefik) nimmt HTTPS aus dem Internet an und reicht die Anfragen an den Hub auf
`127.0.0.1:8080` weiter. Nimm das, wenn du eine normale Webadresse willst, die in jedem Browser
funktioniert, ohne dass jemand etwas installieren muss. Die anderen Möglichkeiten findest du
unter [Den Hub erreichbar machen](../reach.md).

> [!TIP]
> **Hast du den [Installer](../setup.md) benutzt?** Er erledigt das für dich, wenn du **A domain
> with HTTPS (Caddy)** wählst. Er installiert Caddy und schreibt dessen Konfiguration. Mit
> **Behind my own reverse proxy** richtet er die Seite des Hubs ein und zeigt, was du in deinem
> Proxy ergänzen musst. Zum späteren Wechseln startest du den Installer erneut und wählst
> **Change how it is set up**.
> Diese Seite ist dafür da, es von Hand zu machen oder zu verstehen, was eingerichtet wurde. Mit
> dem Installer liegen die Docker-Dateien in `/opt/postern` statt in `~/postern`, und das
> Programm ist `/usr/local/bin/postern-hub`.

Du brauchst:

- eine Domain (oder Subdomain), deren DNS du kontrollierst,
- eine öffentliche IP-Adresse am Hub-Rechner oder einen Router, an dem du die Ports 80 und 443
  dorthin weiterleiten kannst (hinter CGNAT nicht möglich: nimm dann [Tailscale](tailscale.md)
  oder [Cloudflare Tunnel](cloudflare.md)),
- nichts anderes, das auf diesem Rechner auf den Ports 80 und 443 lauscht, außer dem Proxy, den
  du hier konfigurierst.

Sobald das funktioniert, steht die Anmeldeseite des Hubs im öffentlichen Internet. Das ist in
Ordnung für einen Hub, der aktuell gehalten wird und dessen Nutzer starke Passwörter mit TOTP
oder Passkeys haben. Lies auch [Absicherung](../security/hardening.md).

::: os docker
Mit Docker Compose ist der einfachste Weg das Profil `caddy`, das schon in `compose.yaml` steht
(Schritt 3, Caddy). nginx oder Traefik auf dem Host funktionieren auch.
:::
::: os debian fedora raspi
Such dir einen Proxy aus. **Caddy** macht am wenigsten Arbeit: Er holt und erneuert Zertifikate
selbst. Nimm nginx, wenn du es schon betreibst, oder Traefik, wenn du das schon betreibst.
:::
::: os windows
Unter Windows macht **Caddy** über den Installer am wenigsten Arbeit: Seine Auswahl **A domain
with HTTPS** installiert Caddy als Windows-Dienst, öffnet die Ports 80 und 443 und setzt die
Adresse des Hubs. Liefert IIS auf diesem Rechner schon Websites aus, stell den Hub stattdessen
hinter IIS (der nginx-Abschnitt unten enthält die IIS-Schritte). Führe die Befehle auf dieser
Seite in PowerShell als Administrator aus.
:::
::: os desktop
Das funktioniert nicht mit dem eingebauten Hub der Desktop-App: Er nimmt nur Verbindungen von
deinem eigenen Computer an, und seine Adresse ist fest auf `http://localhost:<Port>` gesetzt. Um
einen Hub von anderen Geräten aus zu erreichen, betreibe ihn auf einem Server, wie in
[Postern einrichten](../setup.md) beschrieben, und wähle dann oben diese Methode.
:::

## Anforderungen an jeden Proxy

Die fertigen Konfigurationen unten erfüllen all das. Wenn du deine eigene schreibst, muss sie:

| Anforderung | Warum | Einstellung im Hub |
|---|---|---|
| WebSocket-Upgrades auf `/api/v1/ws` durchlassen (Header `Upgrade` und `Connection`, HTTP/1.1 zum Hub) | Live-Updates in der Web- und Desktop-App. Ohne sie erscheinen neue Mails erst nach einem Neuladen. | keine |
| Den ursprünglichen `Host`-Header durchreichen oder `X-Forwarded-Host` setzen | Die Same-Origin-Prüfung des Hubs vergleicht den `Origin` des Browsers mit diesem Host. | `POSTERN_PUBLIC_URL`, `POSTERN_TRUST_PROXY=true` |
| `X-Forwarded-Proto: https` setzen | Damit der Hub weiß, dass der Browser HTTPS benutzt hat (Sicherheits-Header, HSTS). | `POSTERN_TRUST_PROXY=true` |
| `X-Forwarded-For` setzen (an den vorhandenen Wert anhängen) oder `X-Real-IP` | Die IP des Besuchers für Ratenbegrenzungen, das Sicherheitsprotokoll und die Geräteliste. | `POSTERN_TRUSTED_PROXIES` |
| Anfragen mit mindestens 30 MB Inhalt erlauben | Anhänge bis `POSTERN_MAX_UPLOAD_MB` (standardmäßig 25 MB) plus MIME-Overhead. Erhöhe beide zusammen. | `POSTERN_MAX_UPLOAD_MB` |
| WebSocket-Verbindungen eine Stunde oder länger offen halten | Clients pingen alle 30 Sekunden; der Hub schließt eine Verbindung nach 2 Minuten Stille. Ein Proxy-Timeout von 60 Sekunden trennt sie ständig. | keine |
| Antworten und Uploads nicht puffern | Downloads und Uploads laufen durch. | keine |
| Keine Passwortabfrage (HTTP-Basic-Authentifizierung) vor dem Hub | Die Apps können sie nicht durchlaufen. Die Desktop-App meldet „asks for a password first“. Nimm stattdessen Tailscale oder Cloudflare Access. | keine |

Der Hub setzt seine eigenen Sicherheits-Header (HSTS, `X-Frame-Options`, `Referrer-Policy` und
weitere). Füge im Proxy keinen zweiten, anderen Satz hinzu.

### POSTERN_TRUSTED_PROXIES

Mit `POSTERN_TRUST_PROXY=true` liest der Hub die IP des Besuchers aus den Weiterleitungs-Headern,
aber nur bei Anfragen, die von einer Adresse in `POSTERN_TRUSTED_PROXIES` kommen. Er liest
`X-Forwarded-For` von rechts und nimmt die erste Adresse, die kein vertrauenswürdiger Proxy ist,
sodass eine Adresse, die ein Besucher links erfindet, nie benutzt wird. Der Standard vertraut
Loopback und privaten Netzwerken (`127.0.0.0/8,::1/128,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,fc00::/7`).

| Einrichtung | Einstellung |
|---|---|
| Proxy auf demselben Rechner, Hub mit systemd installiert | `POSTERN_TRUSTED_PROXIES=127.0.0.1,::1` |
| Hub in Docker, Proxy auf dem Host oder im selben Compose-Projekt | ungesetzt lassen (die Netzwerke von Docker sind private Adressen) |
| Proxy auf einem anderen Rechner | die IP-Adresse dieses Rechners, zum Beispiel `192.168.1.5` |

## 1. Domain auf den Server zeigen lassen

Lege bei deinem DNS-Anbieter Einträge für den Namen an, den du benutzen willst:

| Typ | Name | Wert |
|---|---|---|
| `A` | `mail` (für `mail.example.com`) | die öffentliche IPv4-Adresse des Servers |
| `AAAA` | `mail` | die öffentliche IPv6-Adresse des Servers, falls er eine hat |

Zu Hause ist die öffentliche IPv4-Adresse die deines Routers. Du findest sie auf dem Hub-Rechner
mit `curl -4 https://ifconfig.me`. Ändert sie sich ab und zu, nutze die Dynamic-DNS-Funktion
deines Routers oder den Updater deines DNS-Anbieters. Leg nur dann einen `AAAA`-Eintrag an, wenn
IPv6 den Server wirklich erreicht; ein falscher bricht Zertifikate für Clients, die IPv6
bevorzugen.

> **Prüfen:** `dig +short mail.example.com` (oder `nslookup mail.example.com`) gibt die Adresse
> aus, die du eingetragen hast. DNS-Änderungen können ein paar Minuten dauern.

> **Wenn es nicht geklappt hat:** Prüfe den Namen des Eintrags auf Tippfehler. Manche
> DNS-Anbieter wollen den vollständigen Namen (`mail.example.com.`), andere nur den Teil vor der
> Domain.

## 2. Ports 80 und 443 öffnen

Let's Encrypt prüft deine Domain über Port 80 (oder 443), und Besucher nutzen 443. Leite zu
Hause die TCP-Ports 80 und 443 an deinem Router an die LAN-Adresse des Hub-Rechners weiter (gib
ihm vorher im Router eine feste Adresse, siehe
[Nur im LAN](lan.md#1-dem-hub-eine-feste-adresse-geben)). Leite niemals Port 8080 weiter: Das
ist der Port des Hubs für unverschlüsseltes HTTP.

Öffne die Ports dann in der Firewall des Rechners:

::: os docker
Mit dem Caddy-Profil oder Traefik veröffentlicht Docker die Ports 80 und 443 und fügt dafür
eigene Firewall-Regeln hinzu. Die Regeln von Docker umgehen ufw und firewalld, du musst also
nichts öffnen. Mit nginx auf dem Host öffnest du die Ports wie auf jedem Server: unter Debian,
Ubuntu oder Raspberry Pi OS, wenn du ufw benutzt:

```sh
sudo ufw allow 80/tcp
sudo ufw allow 443/tcp
```

Unter Fedora (firewalld):

```sh
sudo firewall-cmd --permanent --add-service=http --add-service=https
sudo firewall-cmd --reload
```
:::
::: os debian raspi
Debian und Raspberry Pi OS haben standardmäßig keine eingeschaltete Firewall; Ubuntu hat `ufw`,
inaktiv, bis du es aktivierst. Wenn du ufw benutzt:

```sh
sudo ufw allow 80/tcp
sudo ufw allow 443/tcp
```

Wenn du auf diesem Rechner keine Firewall benutzt, musst du nichts tun.
:::
::: os fedora
Fedora nutzt firewalld:

```sh
sudo firewall-cmd --permanent --add-service=http --add-service=https
sudo firewall-cmd --reload
```
:::
::: os windows
Die Windows-Firewall blockiert beide Ports. **A domain with HTTPS** im Installer öffnet sie
selbst. Für IIS oder einen anderen Proxy öffnest du sie so:

```powershell
New-NetFirewallRule -DisplayName "HTTP and HTTPS" -Direction Inbound -Protocol TCP -LocalPort 80,443 -Action Allow
```
:::
::: os desktop
Für den eingebauten Hub nicht zutreffend.
:::

> **Prüfen:** `sudo ss -tlnp` listet auf den Ports 80 und 443 noch nichts auf, oder nur den Proxy,
> den du gleich konfigurierst.

> **Wenn es nicht geklappt hat:** Wenn schon ein anderer Webserver die Ports nutzt, stell den Hub
> stattdessen hinter ihn (füge eine Site für `mail.example.com` hinzu, die an `127.0.0.1:8080`
> weiterleitet), oder beende ihn.

## 3. Den Proxy einrichten

Such dir einen der drei aus. Jeder Abschnitt enthält die vollständige Konfiguration aus dem Ordner
`deploy/` des Repositorys.

### Caddy

Caddy holt beim ersten Start ein Zertifikat für deine Domain und erneuert es selbst.

::: os docker
`compose.yaml` hat einen Service `caddy` im Profil `caddy`. Er führt
`caddy reverse-proxy --from $POSTERN_DOMAIN --to hub:8080` aus, was dasselbe tut wie
[`deploy/caddy/Caddyfile`](../../../deploy/caddy/Caddyfile): automatisches HTTPS, WebSockets und
die `X-Forwarded-*`-Header. Er veröffentlicht die Ports 80 und 443 (und 443/udp für HTTP/3) und
speichert seine Zertifikate im Volume `caddy-data`.

Trag in `~/postern/.env` ein:

```sh
POSTERN_DOMAIN=mail.example.com
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
```

Starte den Hub und Caddy zusammen:

```sh
cd ~/postern && docker compose --profile caddy up -d
```

Füge ab jetzt immer `--profile caddy` hinzu, wenn du `docker compose up -d` ausführst, sonst wird
Caddy nicht mehr verwaltet. Caddy erreicht den Hub über das Compose-Netzwerk, der Port des Hubs
muss also nicht auf dem Host veröffentlicht werden; es schadet nicht, `POSTERN_BIND` auf dem
Standard `127.0.0.1:8080` zu lassen.

Sieh zu, wie Caddy das Zertifikat holt:

```sh
cd ~/postern && docker compose logs -f caddy
```

Fehlt `POSTERN_DOMAIN`, bricht Caddy sofort mit „caddy profile: set POSTERN_DOMAIN in .env“ ab.
:::
::: os debian raspi
Installiere Caddy. Debian 12 und neuer (und darauf basierendes Raspberry Pi OS) sowie Ubuntu
24.04 haben ein Paket `caddy`:

```sh
sudo apt update
sudo apt install caddy
```

Für ältere Releases oder die neueste Version füge das eigene Repository von Caddy hinzu, wie auf
<https://caddyserver.com/docs/install> beschrieben.
:::
::: os fedora
Installiere Caddy aus den Repositories von Fedora:

```sh
sudo dnf install caddy
sudo systemctl enable --now caddy
```

Folge unter RHEL und verwandten Systemen <https://caddyserver.com/docs/install>.
:::
::: os windows
Lass den Installer Caddy einrichten. Er installiert Caddy als Windows-Dienst, schreibt dessen
Konfiguration für deine Domain und setzt die Adresse des Hubs (`-Email` ist optional, für
Hinweise von Let's Encrypt):

```powershell
& ([scriptblock]::Create((irm https://updates.posternmail.app/install.ps1))) -Access domain -Domain mail.example.com -Email you@example.com
```

Caddy unter Windows von Hand einzurichten, wird hier nicht behandelt.
:::
::: os desktop
Für den eingebauten Hub nicht zutreffend.
:::

#### Caddy konfigurieren

::: os debian fedora raspi
Ersetze den Inhalt von `/etc/caddy/Caddyfile` durch diese Datei
([`deploy/caddy/Caddyfile`](../../../deploy/caddy/Caddyfile)) und ändere `mail.example.com`:

```text
# Postern Hub hinter Caddy (automatisches HTTPS).
#
# 1. Lass mail.example.com auf diesen Server zeigen; öffne die Ports 80 und 443.
# 2. Ersetze unten mail.example.com und kopiere diese Datei nach /etc/caddy/Caddyfile.
# 3. Setze in /etc/postern/hub.env (oder in der Umgebung des Containers):
#      POSTERN_PUBLIC_URL=https://mail.example.com
#      POSTERN_TRUST_PROXY=true
#      POSTERN_LISTEN=127.0.0.1:8080
# 4. sudo systemctl reload caddy
#
# Caddy leitet WebSockets (/api/v1/ws) weiter und setzt X-Forwarded-For/-Proto/-Host
# automatisch. Mit Docker Compose nimm stattdessen das Profil "caddy"
# (deploy/docker/compose.yaml): Es führt dieselbe Konfiguration aus.

mail.example.com {
	encode zstd gzip

	# Anhänge bis POSTERN_MAX_UPLOAD_MB (Standard 25 MB) plus MIME-Overhead.
	request_body {
		max_size 40MB
	}

	reverse_proxy 127.0.0.1:8080 {
		# Antworten (Downloads, langlebige Anfragen) ohne Pufferung durchreichen.
		flush_interval -1
	}

	# Absichtlich kein Zugriffslog: Anfrage-URLs können signierte Image-Proxy-Token enthalten.
	# Ergänze einen `log`-Block, wenn du eines brauchst.
}
```

Prüfe die Datei und lade sie:

```sh
caddy validate --config /etc/caddy/Caddyfile
sudo systemctl reload caddy
```

Sieh zu, wie Caddy das Zertifikat holt:

```sh
sudo journalctl -u caddy -f
```

Setze dann die Einstellungen des Hubs in [Schritt 4](#4-dem-hub-seine-adresse-mitteilen).
:::
::: os docker
Das Profil `caddy` braucht kein Caddyfile. Mach mit der Prüfung unten weiter.
:::
::: os windows
Der Installer schreibt die Konfiguration von Caddy und setzt die Adresse des Hubs, damit sind die
Schritte 2 und 4 auch erledigt. Mach mit der Prüfung unten weiter.
:::
::: os desktop
Für den eingebauten Hub nicht zutreffend.
:::

> **Prüfen:** `curl -sI https://mail.example.com/api/v1/info` gibt von jedem Rechner aus
> `HTTP/2 200` (oder `HTTP/1.1 200 OK`) aus, und das Log von Caddy enthält „certificate obtained
> successfully“.

> **Wenn es nicht geklappt hat:**
> - Das Log von Caddy zeigt einen ACME-Fehler mit Timeout oder „connection refused“: Let's
>   Encrypt erreicht Port 80 oder 443 nicht aus dem Internet. Prüfe die Portweiterleitung im
>   Router, die Firewall (Schritt 2) und den DNS-Eintrag (Schritt 1).
> - „too many certificates“ oder „rateLimited“: Let's Encrypt begrenzt, wie oft du Zertifikate
>   anfordern kannst. Warte so lange, wie die Meldung sagt; starte Caddy nicht in einer Schleife
>   neu.
> - `502 Bad Gateway`: Caddy läuft, der Hub antwortet nicht auf `127.0.0.1:8080` (oder `hub:8080`
>   in Docker). Sieh ins Log des Hubs.

### nginx

nginx holt Zertifikate nicht selbst. Hole zuerst mit certbot von Let's Encrypt eines und ergänze
dann die Konfiguration des Hubs.

::: os docker
Installiere nginx auf dem Host, mit certbot und dessen nginx-Plugin. Unter Debian, Ubuntu oder
Raspberry Pi OS:

```sh
sudo apt update
sudo apt install nginx certbot python3-certbot-nginx
```

Nimm unter Fedora `sudo dnf install nginx certbot python3-certbot-nginx`, dann
`sudo systemctl enable --now nginx` und `sudo setsebool -P httpd_can_network_connect 1` (warum,
steht in der Fedora-Variante dieses Schritts).
:::
::: os debian raspi
Installiere nginx und certbot mit dessen nginx-Plugin:

```sh
sudo apt update
sudo apt install nginx certbot python3-certbot-nginx
```
:::
::: os fedora
Installiere nginx und certbot mit dessen nginx-Plugin und starte nginx:

```sh
sudo dnf install nginx certbot python3-certbot-nginx
sudo systemctl enable --now nginx
```

SELinux hindert nginx daran, sich mit dem Port des Hubs zu verbinden, bis du es erlaubst:

```sh
sudo setsebool -P httpd_can_network_connect 1
```

Ohne das endet jede Anfrage in `502 Bad Gateway`, und das Fehlerlog von nginx meldet
„connect() to 127.0.0.1:8080 failed (13: Permission denied)“.
:::
::: os windows
Die Windows-Version von nginx ist nicht für Server gedacht. Nimm stattdessen IIS, mit zwei
kostenlosen Microsoft-Erweiterungen: **URL Rewrite** und **Application Request Routing** (ARR),
beide von <https://www.iis.net/downloads>. Installiere unter Windows Server IIS und seine
WebSocket-Unterstützung mit:

```powershell
Install-WindowsFeature Web-Server, Web-WebSockets -IncludeManagementTools
```

Schalte unter Windows 10 und 11 in **Windows-Features aktivieren oder deaktivieren** die
**Internetinformationsdienste** und deren **WebSocket-Protokoll** ein. Installiere dann URL
Rewrite und ARR.
:::
::: os desktop
Für den eingebauten Hub nicht zutreffend.
:::

#### Zertifikat holen und nginx konfigurieren

::: os docker debian fedora raspi
Hole das Zertifikat. nginx muss laufen und auf Port 80 erreichbar sein:

```sh
sudo certbot certonly --nginx -d mail.example.com
```

certbot speichert es in `/etc/letsencrypt/live/mail.example.com/` und richtet einen Timer ein,
der es erneuert. Lege jetzt `/etc/nginx/conf.d/postern.conf` mit dieser Datei an
([`deploy/nginx/postern.conf`](../../../deploy/nginx/postern.conf)) und ändere beide Zeilen mit
`mail.example.com` und die Zertifikatspfade:

```nginx
# Postern Hub hinter nginx.
#
# 1. Hole ein Zertifikat (z. B. `certbot certonly --nginx -d mail.example.com`).
# 2. Ersetze mail.example.com und die Zertifikatspfade unten und kopiere diese Datei dann nach
#    /etc/nginx/conf.d/postern.conf (unter Debian auch sites-available + Symlink).
# 3. Setze in /etc/postern/hub.env:
#      POSTERN_PUBLIC_URL=https://mail.example.com
#      POSTERN_TRUST_PROXY=true          # erforderlich: Der Hub muss X-Forwarded-* beachten
#      POSTERN_LISTEN=127.0.0.1:8080
# 4. sudo nginx -t && sudo systemctl reload nginx

# WebSocket-Upgrade: "Connection: upgrade" nur senden, wenn der Client es verlangt.
map $http_upgrade $postern_connection_upgrade {
    default upgrade;
    ''      '';
}

upstream postern_hub {
    server 127.0.0.1:8080;
    keepalive 32;
}

server {
    listen 80;
    listen [::]:80;
    server_name mail.example.com;
    return 301 https://$host$request_uri;
}

server {
    listen 443 ssl;
    listen [::]:443 ssl;
    http2 on;
    server_name mail.example.com;

    ssl_certificate     /etc/letsencrypt/live/mail.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/mail.example.com/privkey.pem;
    ssl_protocols TLSv1.2 TLSv1.3;
    ssl_prefer_server_ciphers off;
    ssl_session_cache shared:postern:10m;
    ssl_session_timeout 1d;

    # Anhänge bis POSTERN_MAX_UPLOAD_MB (Standard 25 MB) plus MIME-Overhead.
    client_max_body_size 30m;

    # Der Hub setzt seine eigenen Sicherheits-Header (HSTS, CSP, X-Frame-Options, ...).

    location / {
        proxy_pass http://postern_hub;
        proxy_http_version 1.1;

        proxy_set_header Host              $host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-Host  $host;

        # WebSocket (/api/v1/ws) und Keep-Alive zum Upstream.
        proxy_set_header Upgrade    $http_upgrade;
        proxy_set_header Connection $postern_connection_upgrade;

        # WebSocket-Verbindungen bleiben stundenlang offen; Clients pingen alle 30 s.
        proxy_read_timeout 1h;
        proxy_send_timeout 1h;

        # Uploads und Downloads durchreichen, statt sie auf der Platte zu puffern.
        proxy_request_buffering off;
        proxy_buffering off;
    }
}
```

> [!IMPORTANT]
> `http2 on;` braucht nginx 1.25.1 oder neuer. Debian 12, Raspberry Pi OS 12 und Ubuntu 24.04
> liefern ältere Versionen aus, und `nginx -t` schlägt dann mit `unknown directive "http2"` fehl.
> Lösche dort die Zeile `http2 on;` und schreibe die beiden `listen`-Zeilen als
> `listen 443 ssl http2;` und `listen [::]:443 ssl http2;`. Prüfe deine Version mit `nginx -v`.

Teste die Konfiguration und lade sie:

```sh
sudo nginx -t
sudo systemctl reload nginx
```

Mit Docker Compose funktioniert das unverändert: `compose.yaml` veröffentlicht den Hub auf
`127.0.0.1:8080` des Hosts, worauf auch der `upstream` zeigt.
:::
::: os windows
Lege in der IIS-Verwaltung eine Site für `mail.example.com` mit einer Bindung auf Port 443 an und
hol dir dafür ein Zertifikat mit einem Let's-Encrypt-Client für Windows, zum Beispiel
[win-acme](https://www.win-acme.com), der es auch erneuert.

Schalte den Proxy von ARR ein, behalte den ursprünglichen `Host`-Header, reiche Antworten
ungepuffert durch und halte WebSockets eine Stunde offen, und lass die Rewrite-Regel
`X-Forwarded-Proto` setzen:

```powershell
$appcmd = "$env:windir\system32\inetsrv\appcmd.exe"
& $appcmd set config -section:system.webServer/proxy /enabled:"True" /preserveHostHeader:"True" /responseBufferLimit:"0" /timeout:"01:00:00" /commit:apphost
& $appcmd set config -section:system.webServer/rewrite/allowedServerVariables /+"[name='HTTP_X_FORWARDED_PROTO']" /commit:apphost
```

Leg diese `web.config` in den Ordner der Site:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<configuration>
  <system.webServer>
    <rewrite>
      <rules>
        <rule name="Postern Hub" stopProcessing="true">
          <match url="(.*)" />
          <serverVariables>
            <set name="HTTP_X_FORWARDED_PROTO" value="https" />
          </serverVariables>
          <action type="Rewrite" url="http://127.0.0.1:8080/{R:1}" />
        </rule>
      </rules>
    </rewrite>
    <security>
      <requestFiltering>
        <!-- Anhänge bis POSTERN_MAX_UPLOAD_MB (Standard 25 MB) plus MIME-Overhead. -->
        <requestLimits maxAllowedContentLength="31457280" />
      </requestFiltering>
    </security>
  </system.webServer>
</configuration>
```

ARR ergänzt `X-Forwarded-For` selbst und reicht WebSockets durch, wenn das Feature
WebSocket-Protokoll an ist. Füge eine zweite Site oder eine Regel hinzu, die Port 80 auf HTTPS
umleitet, wenn du das willst.
:::
::: os desktop
Für den eingebauten Hub nicht zutreffend.
:::

> **Prüfen:** `curl -sI https://mail.example.com/api/v1/info` gibt Status 200 aus, und
> `curl -sI http://mail.example.com/` antwortet mit `301` und einem Header `Location: https://...`.

> **Wenn es nicht geklappt hat:**
> - `nginx -t` beschwert sich über eine fehlende Zertifikatsdatei: certbot ist nicht fertig
>   geworden. Führe den certbot-Befehl erneut aus und lies seine Meldung.
> - `502 Bad Gateway`: Der Hub lauscht nicht auf `127.0.0.1:8080`, oder (unter Fedora) der
>   SELinux-Schalter von oben ist aus. `sudo tail /var/log/nginx/error.log` sagt, was zutrifft.
> - `413 Request Entity Too Large` beim Senden eines Anhangs: Erhöhe `client_max_body_size` (und
>   `POSTERN_MAX_UPLOAD_MB`, wenn du größere Anhänge willst).
> - Die Web-App zeigt Mails, aktualisiert sich aber nie von selbst: Die Zeilen `Upgrade` und
>   `Connection` fehlen, oder der `map`-Block wurde nicht geladen.

### Traefik

Nimm Traefik, wenn du Traefik v3 schon betreibst. Das Repository hat dafür eine Compose-Datei mit
Docker-Labels.

::: os docker
[`deploy/traefik/compose.traefik.yaml`](../../../deploy/traefik/compose.traefik.yaml) betreibt den
Hub, ohne einen Port zu veröffentlichen, und hängt ihn an das Netzwerk von Traefik. Sie setzt
voraus:

- einen Entrypoint namens `websecure` (Port 443),
- einen Certificate Resolver namens `letsencrypt`,
- den Docker-Provider von Traefik, der ein externes Netzwerk namens `traefik` beobachtet.

Benenne diese in den Labels um, wenn dein Traefik andere Namen benutzt. Die Datei:

```yaml
# Postern Hub hinter Traefik v3 (Docker-Labels).
#
# Setzt ein vorhandenes Traefik voraus mit:
#   - einem Entrypoint namens "websecure" (:443) und einem Certificate Resolver namens "letsencrypt"
#   - dem Docker-Provider, der ein externes Netzwerk namens "traefik" beobachtet
# Passe die Namen an dein Setup an. Starte mit:
#   POSTERN_DOMAIN=mail.example.com docker compose -f compose.traefik.yaml up -d
#
# Traefik leitet WebSockets und X-Forwarded-*-Header standardmäßig weiter.

name: postern

services:
  hub:
    image: ghcr.io/theoriuhd/postern-hub:${POSTERN_VERSION:-${MAILCLIENT_VERSION:-latest}}
    restart: unless-stopped
    environment:
      POSTERN_PUBLIC_URL: https://${POSTERN_DOMAIN:-${MAILCLIENT_DOMAIN:-mail.example.com}}
      POSTERN_TRUST_PROXY: "true"
      POSTERN_RELAY_URL: ${POSTERN_RELAY_URL:-${MC_RELAY_URL:-}}
    volumes:
      - postern-data:/data
      - postern-key:/key
    read_only: true
    tmpfs:
      - /tmp
    security_opt:
      - no-new-privileges:true
    cap_drop:
      - ALL
    networks:
      - traefik
    labels:
      traefik.enable: "true"
      traefik.docker.network: traefik
      traefik.http.routers.postern.rule: Host(`${POSTERN_DOMAIN:-${MAILCLIENT_DOMAIN:-mail.example.com}}`)
      traefik.http.routers.postern.entrypoints: websecure
      traefik.http.routers.postern.tls: "true"
      traefik.http.routers.postern.tls.certresolver: letsencrypt
      traefik.http.services.postern.loadbalancer.server.port: "8080"

volumes:
  # Installationen von vor der Umbenennung: POSTERN_DATA_VOLUME=mailclient_mailclient-data und
  # POSTERN_KEY_VOLUME=mailclient_mailclient-key behalten die alten Volumes (docs/migrating-from-mailclient.md).
  postern-data:
    name: ${POSTERN_DATA_VOLUME:-postern_postern-data}
  postern-key:
    name: ${POSTERN_KEY_VOLUME:-postern_postern-key}

networks:
  traefik:
    external: true
```

Sie nutzt dieselben Volumes wie `compose.yaml`, deine Daten bleiben also erhalten. Stoppe zuerst
den normalen Stack, kopiere die Datei neben deine `.env` und setze dort die Domain:

```sh
cd ~/postern && docker compose down
```

Kopiere [deploy/traefik/compose.traefik.yaml](../../../deploy/traefik/compose.traefik.yaml) nach `~/postern/`. Trag dann in `~/postern/.env` ein:

```sh
POSTERN_DOMAIN=mail.example.com
```

Starte es:

```sh
cd ~/postern && docker compose -f compose.traefik.yaml up -d
```

Gib ab jetzt bei jedem `docker compose`-Befehl (`exec`, `logs`, `up`) `-f compose.traefik.yaml`
mit, sonst nutzt Compose wieder `compose.yaml`. Die Datei setzt `POSTERN_PUBLIC_URL` und
`POSTERN_TRUST_PROXY=true` selbst. Variablen, die du in `compose.override.yaml` ergänzt, werden
mit `-f` nicht übernommen; ergänze sie stattdessen im Block `environment:` dieser Datei.

Traefik leitet WebSockets und `X-Forwarded-*`-Header ohne zusätzliche Einstellungen weiter und
begrenzt die Größe von Anfragen nicht. Wenn du eine `buffering`-Middleware ergänzt hast, erlaube
mindestens 30 MB (`maxRequestBodyBytes: 31457280`).
:::
::: os debian fedora raspi
Das Repository hat keine fertige Traefik-Konfiguration für einen mit systemd installierten Hub.
Läuft Traefik schon auf diesem Rechner, ergänze im File-Provider (einer dynamischen
Konfigurationsdatei) einen Router und einen Service, mit den Namen deines Entrypoints und
Certificate Resolvers:

```yaml
http:
  routers:
    postern:
      rule: Host(`mail.example.com`)
      entryPoints:
        - websecure
      tls:
        certResolver: letsencrypt
      service: postern
  services:
    postern:
      loadBalancer:
        servers:
          - url: http://127.0.0.1:8080
```

Setze dann die Einstellungen des Hubs in [Schritt 4](#4-dem-hub-seine-adresse-mitteilen). Wenn du
Traefik noch nicht betreibst, nimm stattdessen Caddy: Das ist weniger Aufwand.
:::
::: os windows
Das Repository hat keine fertige Traefik-Konfiguration für Windows. Läuft Traefik schon auf
diesem Rechner, ergänze im File-Provider (einer dynamischen Konfigurationsdatei) einen Router und
einen Service, mit den Namen deines Entrypoints und Certificate Resolvers:

```yaml
http:
  routers:
    postern:
      rule: Host(`mail.example.com`)
      entryPoints:
        - websecure
      tls:
        certResolver: letsencrypt
      service: postern
  services:
    postern:
      loadBalancer:
        servers:
          - url: http://127.0.0.1:8080
```

Setze dann die Einstellungen des Hubs in [Schritt 4](#4-dem-hub-seine-adresse-mitteilen). Wenn du
Traefik noch nicht betreibst, nimm stattdessen Caddy über den Installer.
:::
::: os desktop
Für den eingebauten Hub nicht zutreffend.
:::

> **Prüfen:** Das Dashboard von Traefik listet den Router `postern` ohne Fehler, und
> `curl -sI https://mail.example.com/api/v1/info` gibt Status 200 aus.

> **Wenn es nicht geklappt hat:**
> - `404 page not found` von Traefik: Die Router-Regel passt nicht. Prüfe `POSTERN_DOMAIN` und ob
>   der Hub-Container im Netzwerk `traefik` hängt.
> - `pull access denied` oder `manifest unknown` für `ghcr.io/theoriuhd/postern-hub`:
>   `POSTERN_VERSION` in `.env` nennt einen Tag, den es nicht gibt, oder `local` ohne ein Image,
>   das du gebaut hast. Siehe
>   [Docker: Das Image lässt sich nicht laden](../troubleshooting.md#docker-das-image-lässt-sich-nicht-laden).
> - Ein Zertifikatsfehler: Der Name des Resolvers in den Labels existiert in deinem Traefik nicht.

## 4. Dem Hub seine Adresse mitteilen

::: os docker
Mit dem Caddy-Profil oder Traefik hast du das schon gesetzt. Mit nginx auf dem Host trag in
`~/postern/.env` ein:

```sh
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
```

und übernimm die Änderung:

```sh
cd ~/postern && docker compose up -d
```

Lass `POSTERN_TRUSTED_PROXIES` ungesetzt: Die Anfragen des Proxys erreichen den Hub von einer
privaten Docker-Adresse, der der Standard vertraut.
:::
::: os debian fedora raspi
Trag in `/etc/postern/hub.env` ein (`sudoedit /etc/postern/hub.env`):

```ini
POSTERN_LISTEN=127.0.0.1:8080
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
POSTERN_TRUSTED_PROXIES=127.0.0.1,::1
```

und übernimm die Änderung:

```sh
sudo systemctl restart postern-hub
```
:::
::: os windows
Mit Caddy aus dem Installer ist das schon gesetzt. Sonst trag in
`C:\ProgramData\Postern\Hub\hub.env` ein (`notepad C:\ProgramData\Postern\Hub\hub.env`):

```ini
POSTERN_LISTEN=127.0.0.1:8080
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
POSTERN_TRUSTED_PROXIES=127.0.0.1,::1
```

und übernimm die Änderung:

```powershell
Restart-Service PosternHub
```

Läuft der Proxy auf einem anderen Rechner, richtet das **Behind your own reverse proxy** des
Installers mit `-ProxyElsewhere` das ein. Von Hand: Nimm `POSTERN_LISTEN=0.0.0.0:8080`, trag die
Adresse des Proxys in `POSTERN_TRUSTED_PROXIES` ein (zum Beispiel `192.168.1.5`) und lass nur
diesen Rechner durch die Windows-Firewall:

```powershell
New-NetFirewallRule -DisplayName "Postern Hub" -Direction Inbound -Protocol TCP -LocalPort 8080 -RemoteAddress 192.168.1.5 -Action Allow
```
:::
::: os desktop
Für den eingebauten Hub nicht zutreffend.
:::

> **Prüfen:** `postern-hub doctor` (den Befehl für deine Installation findest du unter
> [Doctor](../admin/doctor.md)) zeigt in seinem Abschnitt **Network**
> `✓ https://mail.example.com is reachable` und
> `✓ TLS certificate for mail.example.com valid until ...`. Öffne `https://mail.example.com` in
> einem Browser, melde dich an und markiere eine Nachricht mit einem Stern: Es funktioniert ohne
> „Cross-origin request rejected“.

> **Wenn es nicht geklappt hat:**
> - „Cross-origin request rejected“, wenn du etwas änderst: `POSTERN_PUBLIC_URL` weicht von der
>   Adresse in der Adressleiste des Browsers ab, oder der Proxy reicht `Host` nicht durch.
> - Einstellungen → Sicherheit sagt, Passkeys funktionierten nur über https, obwohl du HTTPS
>   benutzt: `POSTERN_PUBLIC_URL` fehlt oder beginnt mit `http://`.
> - Sicherheitsprotokoll und Geräteliste zeigen für alle `127.0.0.1` oder `172.x`:
>   `POSTERN_TRUST_PROXY` ist aus, oder die Adresse des Proxys steht nicht in
>   `POSTERN_TRUSTED_PROXIES`.

## 5. Apps verbinden

Öffne `https://mail.example.com` in einem Browser und folge, wenn der Hub neu ist, dem
Einrichtungsassistenten ([Postern einrichten](../setup.md)). Verbinde die Desktop- und
Smartphone-Apps mit derselben Adresse, oder verbinde Smartphones mit einem QR-Code
([Geräte verbinden](../apps/pairing.md)).

Wenn du vorher eine andere Adresse benutzt hast (LAN oder Tailscale), behalten angemeldete Geräte
die alte. Melde sie mit der neuen Adresse erneut an und lege neue Passkeys an: Passkeys sind an
den Hostnamen gebunden ([Die Domain später ändern](https.md#die-domain-später-ändern)).
