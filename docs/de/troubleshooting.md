---
description: Finde dein Symptom oder deine Fehlermeldung, erfahre Ursache und Lösung, mit Befehlen für jede Installationsmethode, und sammle doctor-Ausgabe und Logs für einen Fehlerbericht.
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Fehlerbehebung

Diese Seite ist nach Symptomen geordnet. Suche die Meldung, die du siehst (die meisten Einträge
zitieren sie wörtlich), lies die Ursache und folge der Lösung. Wähle oben deine Installationsmethode:
Die Befehle ändern sich damit. Wenn dir hier nichts hilft,
[sammle die Details für einen Fehlerbericht](#details-für-einen-fehlerbericht-sammeln).

## Erste Schritte

Zwei Befehle beantworten die meisten Fragen. Führe sie vor allem anderen aus.

**Das Log** zeigt, was der Hub tut und warum er angehalten hat:

::: os docker
```sh
cd ~/postern && docker compose logs -f hub
```
:::
::: os debian fedora raspi
```sh
sudo journalctl -u postern-hub -f
```
:::
::: os windows
In PowerShell als Administrator:

```powershell
Get-Content C:\ProgramData\Postern\Hub\logs\hub.log -Wait -Tail 50
```
:::
::: os desktop
Der eingebaute Hub der Linux-App schreibt nach `~/.config/Postern/logs/hub.log`.
**Hilfe → Log-Ordner öffnen** in der App öffnet diesen Ordner.
:::

**doctor** prüft das Datenverzeichnis, die Datenbank, den Master-Schlüssel, den Einrichtungsstand,
das Netzwerk (öffentliche URL, Zertifikat, Uhrzeit, Push-Relay), die Anmeldeanbieter und die Backups
und sagt dir, was du beheben musst:

::: os docker
```sh
cd ~/postern && docker compose exec hub postern-hub doctor
```

Der Container muss laufen. Wenn er nicht läuft, nimm stattdessen
`docker compose run --rm hub doctor`.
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
doctor lässt sich nicht aus der Desktop-App ausführen. Nutze die Log-Datei oben.
:::

Jede Zeile beginnt mit `✓` (in Ordnung), `!` (Warnung) oder `✗` (Problem). Die letzte Zeile fasst
zusammen: „Everything looks good.“, „No problems, N warning(s).“ oder „N problem(s), N warning(s).“
Mehr dazu: [Doctor](admin/doctor.md) und [Logs](admin/logs.md).

## Installation und Start

### Der Hub startet nicht

Der Hub gibt eine Zeile aus, die mit `error:` beginnt, und beendet sich. Diese Zeile findest du im
Log (siehe [Erste Schritte](#erste-schritte)). Unter systemd startet er alle 5 Sekunden neu, der
Fehler wiederholt sich also.

| Meldung | Ursache und Lösung |
|---|---|
| `error: POSTERN_PUBLIC_URL must be an absolute http(s) URL, got "..."` | Der URL fehlt `https://` oder `http://`, oder sie hat keinen Host. Schreibe sie vollständig: `https://mail.example.com`. |
| `error: POSTERN_TLS_CERT and POSTERN_TLS_KEY must be set together` | Nur eine der beiden Variablen ist gesetzt. Setze beide oder keine. Siehe [HTTPS und Passkeys](reach/https.md). |
| `error: POSTERN_ACCESS_CLIENT_ID and POSTERN_ACCESS_CLIENT_SECRET must be set together` | Dasselbe für das Cloudflare-Access-Token. Siehe [Cloudflare Tunnel](reach/cloudflare.md). |
| `error: POSTERN_TRUSTED_PROXIES: invalid CIDR "..."` oder `invalid IP address "..."` | Ein Tippfehler in der Liste. Nimm kommagetrennte Adressen oder Bereiche: `127.0.0.1,::1` oder `172.16.0.0/12`. |
| `error: POSTERN_HUB_MAIL_COPY_DAYS must be at least 1, got 0` | Nimm 1 oder mehr. |
| `error: POSTERN_BACKUP_KEEP: strconv.Atoi: ...` (oder ein anderer Variablenname) | Eine Einstellung für eine Zahl oder Dauer hat einen Wert, der keine Zahl ist (bei Dauern im Stil `24h`). |
| `error: http: listen tcp 127.0.0.1:8080: bind: address already in use` | Ein anderes Programm (oft ein zweiter Hub) nutzt den Port. `sudo ss -tlnp \| grep 8080` nennt es. Beende es oder ändere den Port. |
| `error: http: listen tcp :443: bind: permission denied` | Eingebautes TLS ohne das Recht, Ports unter 1024 zu öffnen. Siehe [HTTPS und Passkeys](reach/https.md#einrichten). |
| `error: platform: the data directory is in use by a running Hub (.../hub.lock)` | Ein anderer Hub-Prozess nutzt dasselbe Datenverzeichnis. Nur einer darf das. Beende den anderen (`ps aux \| grep postern-hub`). Eine übrig gebliebene Datei `hub.lock` verhindert für sich allein nie einen Start. |
| `error: read key file: open ...: permission denied` | Der Benutzer des Hubs kann den Master-Schlüssel nicht lesen. Siehe [Fehler bei der Schlüsseldatei](#fehler-bei-der-schlüsseldatei). |
| `error: vault: key file is sealed; set POSTERN_KEY_PASSPHRASE` | Die Schlüsseldatei ist mit einer Passphrase geschützt. Gib `POSTERN_KEY_PASSPHRASE` an. |
| `error: vault: wrong passphrase for sealed key file` | Die Passphrase stimmt nicht. |
| `error: create data dir: mkdir ...: permission denied` | Das übergeordnete Verzeichnis des Datenverzeichnisses ist für den Benutzer des Hubs nicht beschreibbar. Siehe [Docker: Zugriff verweigert auf /data](#docker-zugriff-verweigert-auf-data). |

::: os docker
So siehst du den Fehler eines Containers, der ständig neu startet:

```sh
cd ~/postern && docker compose ps
cd ~/postern && docker compose logs --tail 50 hub
```
:::
::: os debian fedora raspi
So siehst du, warum systemd aufgegeben hat:

```sh
sudo systemctl status postern-hub
sudo journalctl -u postern-hub -n 50 --no-pager
```

`status=203/EXEC` heißt, dass systemd das Programm unter dem Pfad in `ExecStart` nicht ausführen
kann. Die Pakete `.deb` und `.rpm` installieren `/usr/bin/postern-hub`; der Installer und ein aus
dem Quellcode gebauter Hub nutzen `/usr/local/bin/postern-hub`. Prüfe das mit
`systemctl cat postern-hub` und korrigiere den Pfad mit `sudo systemctl edit --full postern-hub`,
dann `sudo systemctl daemon-reload` und `sudo systemctl restart postern-hub`.
:::
::: os windows
Windows startet den Dienst bis zu 3-mal im Abstand von 10 Sekunden neu und gibt dann auf. In
PowerShell als Administrator:

```powershell
Get-Service PosternHub
Get-Content C:\ProgramData\Postern\Hub\logs\hub.log -Tail 50
Get-Content C:\ProgramData\Postern\Hub\logs\hub-crash.log -Tail 50
```

`hub-crash.log` enthält, was der Hub ausgegeben hat, bevor sein Log offen war, zum Beispiel einen
Absturz beim Start. Bei einer falschen Einstellung gibt `doctor` dieselbe `error:`-Zeile aus:
`& "C:\Program Files\Postern Hub\postern-hub.exe" doctor`. Korrigiere
`C:\ProgramData\Postern\Hub\hub.env`, dann `Start-Service PosternHub`.

Bei `address already in use` nennt dieser Befehl das Programm auf dem Port:

```powershell
Get-Process -Id (Get-NetTCPConnection -LocalPort 8080 -State Listen).OwningProcess
```

Wenn der Dienst fehlt oder sein Programm nicht vorhanden ist, führe den Installer erneut mit
`-Update` aus ([Einrichtung unter Windows](setup-windows.md#updates)).
:::
::: os desktop
Wenn der eingebaute Hub mehrmals hintereinander stoppt, zeigt die App „Dein Hub auf diesem Computer
wurde beendet“ und startet ihn nicht von selbst wieder. Den Grund findest du am Ende von
`logs/hub.log`. Nur die Linux-App hat einen eingebauten Hub. „Diese Kopie von Postern kann keinen Hub
ausführen“ heißt, dass die App ohne die Hub-Binärdatei gebaut wurde: Installiere das `.deb` oder das
AppImage von der [Download-Seite](https://posternmail.app/download/), baue sie mit eingebundenem Hub
([Entwicklung](development.md#desktop-app)) oder betreibe den Hub auf einem Server.
:::

### Docker: Das Image lässt sich nicht laden

`docker compose up -d` scheitert mit `pull access denied`, `manifest unknown` oder `not found` für
`ghcr.io/theoriuhd/postern-hub`.

`compose.yaml` nutzt den Image-Tag aus `POSTERN_VERSION` in der `.env` und fällt auf `latest`
zurück. Die veröffentlichten Tags sind `latest`, die Versionen (etwa `0.9.3`) und die Linien `0.9`
und `0`. Prüfe, ob `POSTERN_VERSION` einen davon nennt (ein Tippfehler oder ein vorangestelltes `v`
ergibt `manifest unknown`) und ob der Rechner `ghcr.io` erreicht. `pull access denied` mit
`POSTERN_VERSION=local` heißt, dass Compose nach einem Image sucht, das du selbst baust
([Aus dem Quellcode bauen](development.md#docker-image)), und es nicht findet: Baue es oder setze
`POSTERN_VERSION=latest`.

### Docker: Zugriff verweigert auf /data

Das Log zeigt `permission denied` für einen Pfad unter `/data` oder `/key`.

Der Container läuft als uid 10001. Benannte Volumes (der Standard in `compose.yaml`) bekommen den
richtigen Besitzer von selbst. Wenn du sie durch Ordner auf dem Host ersetzt hast (Bind-Mounts),
übergib diese Ordner an die uid 10001:

```sh
sudo chown -R 10001:10001 ./data ./key
```

### Der Einrichtungsassistent fragt nach einem Einrichtungscode

Der Assistent sagt „Enter the setup code from your Hub's log (or run 'postern-hub setup-code' on the
server).“ oder, nach einem falschen Code, „That setup code isn't right. ...“

Das erste Konto auf einem Hub wird sein Administrator. Deshalb verlangt der Assistent einen Code,
den nur jemand mit Zugriff auf den Server lesen kann. Ein Browser auf dem Hub-Rechner selbst, der
direkt mit dem Hub spricht, braucht ihn nicht; über die Port-Zuordnung von Docker oder einen Proxy
schon. Der Hub gibt den Code bei jedem Start aus, bis die Einrichtung abgeschlossen ist:

```text
This Hub is not set up yet. Open it in a browser and enter the setup code K7QF-2M9X-H4TC (also shown by 'postern-hub setup-code').
```

::: os docker
```sh
cd ~/postern && docker compose exec hub postern-hub setup-code
```
:::
::: os debian fedora raspi
```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub setup-code'
```
:::
::: os windows
In PowerShell als Administrator:

```powershell
& "C:\Program Files\Postern Hub\postern-hub.exe" setup-code
```
:::
::: os desktop
Der eingebaute Hub läuft auf `localhost` und fragt nicht nach einem Code.
:::

„This Hub is already set up: no setup code is needed.“ heißt, dass es schon ein Konto gibt. Melde
dich an oder lege Nutzer mit `postern-hub admin create-user` an ([Kommandozeile](reference/cli.md)).

## Den Hub erreichen

### Ich komme von einem anderen Gerät nicht auf den Hub

Der Browser meldet, die Verbindung wurde abgelehnt, oder es gibt eine Zeitüberschreitung.

::: os docker
Der Hub ist absichtlich nur auf `127.0.0.1:8080` veröffentlicht. Wähle, wie andere Geräte ihn
erreichen sollen: [Deinen Hub erreichen](reach.md). Nur für dein Heimnetz setzt du
`POSTERN_BIND=0.0.0.0:8080` in `~/postern/.env` ([Nur im Heimnetz](reach/lan.md)).
:::
::: os debian fedora raspi
Der Hub lauscht absichtlich nur auf `127.0.0.1:8080`. Wähle, wie andere Geräte ihn erreichen sollen:
[Deinen Hub erreichen](reach.md). Nur für dein Heimnetz setzt du `POSTERN_LISTEN=0.0.0.0:8080` in
`/etc/postern/hub.env` und öffnest die Firewall ([Nur im Heimnetz](reach/lan.md)). Unter Fedora
blockiert firewalld den Port 8080, bis du ihn öffnest.
:::
::: os windows
Wenn du im Installer nicht **Die Adresse dieses Rechners im Netzwerk** (oder einen Proxy auf einem
anderen Rechner) gewählt hast, lauscht der Hub absichtlich nur auf `127.0.0.1:8080`. Wähle, wie
andere Geräte ihn erreichen sollen: [Deinen Hub erreichen](reach.md). Nur für dein Heimnetz setzt du
`POSTERN_LISTEN=0.0.0.0:8080` in `C:\ProgramData\Postern\Hub\hub.env`, startest den Hub neu und
erlaubst den Port in der Windows-Firewall ([Nur im Heimnetz](reach/lan.md)). Die Regel des Installers
gilt nur für private und Domänennetzwerke: Wenn `Get-NetConnectionProfile` das Netzwerk als `Public`
anzeigt, blockiert Windows den Port weiterhin.
:::
::: os desktop
Der eingebaute Hub nimmt nur Verbindungen vom selben Computer an, und das lässt sich nicht ändern.
Um Postern auf anderen Geräten zu nutzen, betreibe den Hub auf einem Server:
[Postern einrichten](setup.md).
:::

### „Cross-origin request rejected“

Lesen funktioniert, aber alles Speichern (Markieren, Senden, eine Einstellung ändern) scheitert mit
„Cross-origin request rejected“, oder die API antwortet mit `403` und dem Code `csrf`.

Der Hub vergleicht den `Origin` des Browsers mit seiner eigenen Adresse: dem Host von
`POSTERN_PUBLIC_URL` oder dem `Host`-Header (oder `X-Forwarded-Host` mit `POSTERN_TRUST_PROXY=true`).
Lösung:

- Setze `POSTERN_PUBLIC_URL` genau auf die Adresse in der Adresszeile des Browsers, mit Port, falls
  es einen gibt (`http://192.168.1.20:8080`, nicht `http://192.168.1.20`).
- Öffne den Hub nur unter dieser Adresse. Ihn per IP zu öffnen, wenn `POSTERN_PUBLIC_URL` einen
  Namen hat (oder umgekehrt), schlägt fehl.
- Hinter einem Proxy gib den `Host`-Header weiter, oder `X-Forwarded-Host` zusammen mit
  `POSTERN_TRUST_PROXY=true`. Siehe [Reverse-Proxy](reach/reverse-proxy.md#anforderungen-an-jeden-proxy).

„Missing X-MC-Client header“ mit demselben Code heißt, dass eine Anfrage ohne den Header kam, den
die Postern-Apps immer senden: ein Proxy, der Header entfernt, oder dein eigenes Skript. Reiche den
Header durch oder sende `X-MC-Client` in deinem Skript mit.

### Die Web-App aktualisiert sich nicht von selbst

Neue Mails und Änderungen von anderen Geräten erscheinen erst nach einem Neuladen. Die Desktop-App
zeigt vielleicht „Dein Hub ist nicht erreichbar. Änderungen werden gesendet, sobald er wieder da
ist.“, obwohl Seiten laden.

Der WebSocket unter `/api/v1/ws` kommt nicht durch. Dein Proxy muss die Header `Upgrade` und
`Connection` weiterleiten, mit dem Hub HTTP/1.1 sprechen und Verbindungen eine Stunde oder länger
offen halten. Vergleiche deine Konfiguration mit [den fertigen](reach/reverse-proxy.md). Bei nginx
brauchst du den `map`-Block und die beiden `proxy_set_header`-Zeilen für `Upgrade` und
`Connection`. Ein `proxy_read_timeout` von 60 Sekunden (der Standard von nginx) trennt die
Verbindung immer wieder.

### 502 Bad Gateway

Der Proxy (Caddy, nginx, Traefik, Tailscale, Cloudflare) läuft, aber der Hub dahinter antwortet
nicht.

1. Prüfe, ob der Hub läuft und auf dem Rechner selbst antwortet:

   ```sh
   curl -s http://127.0.0.1:8080/api/v1/info
   ```

2. Wenn das JSON ausgibt, zeigt der Proxy auf die falsche Adresse. Caddy und nginx auf dem Host
   nutzen `127.0.0.1:8080`; das Compose-Profil `caddy` nutzt `hub:8080`.
3. Erlaube unter Fedora mit nginx diesem die Verbindung: `sudo setsebool -P httpd_can_network_connect 1`.

### Zertifikatsfehler

Der Browser warnt vor dem Zertifikat, oder die Desktop-App meldet „Das Zertifikat deines Hubs ist
nicht vertrauenswürdig“.

- Ein selbst signiertes Zertifikat: Die Apps akzeptieren es nie. Siehe
  [Selbstsignierte Zertifikate](reach/https.md#selbstsignierte-zertifikate).
- Der Name passt nicht: Du hast den Hub mit einem Namen geöffnet, für den das Zertifikat nicht
  gilt (zum Beispiel der IP-Adresse). Nutze den Namen.
- Abgelaufen: doctor meldet `TLS certificate for ... expired on ...`. Caddy, Traefik, Tailscale und
  die Let's-Encrypt-Unterstützung des Hubs erneuern sich selbst; suche in ihren Logs nach Fehlern.
  Bei certbot zeigt `sudo certbot renew --dry-run`, was scheitert. Bei eigenen Zertifikatsdateien
  erneuere sie und starte den Hub neu.
- doctor warnt `the system clock differs from ... by ...: TOTP codes and TLS may fail (enable
  NTP)`: Korrigiere die Uhr (`timedatectl` zeigt, ob NTP aktiv ist).

### doctor sagt, die öffentliche URL sei nicht erreichbar

`✗ https://mail.example.com is not reachable from this machine: ... (is the Hub running? DNS /
firewall / reverse proxy?)`

doctor ruft `POSTERN_PUBLIC_URL/api/v1/info` vom Server selbst aus ab. Der Rest der Zeile nennt den
Grund des Fehlschlags. Manche Setups erreichen ihre eigene öffentliche Adresse von innen nicht
(Router ohne „NAT-Loopback“ oder ein Tailscale-Name auf einem Rechner mit abgeschaltetem MagicDNS).
Wenn Browser auf anderen Geräten funktionieren, kannst du das ignorieren.

`✗ ... answered, but not with a compatible Postern Hub (apiVersion N)` heißt, dass unter dieser
Adresse ein anderes Programm antwortet oder dass Hub und doctor verschiedene Versionen haben.

### Cloudflare Access weist Geräte ab

Die Desktop-App meldet „Cloudflare Access hat diesen Computer abgewiesen“, ein Handy meldet „das
Zugangs-Gateway vor deinem Hub (Cloudflare Access) hat dieses Gerät abgewiesen; verbinde es erneut,
um ein neues Zugriffstoken zu bekommen“, oder doctor meldet, dass Access das Service-Token abgelehnt
hat.

Das Service-Token fehlt, ist abgelaufen, widerrufen oder nicht in der **Service Auth**-Richtlinie der
Anwendung. Siehe
[Mit Cloudflare Access absichern](reach/cloudflare.md#mit-cloudflare-access-absichern). Verbinde die
Handys nach der Korrektur des Tokens erneut mit dem QR-Code. Die Geräte arbeiten in der Zwischenzeit
mit ihren eigenen Mails weiter und werden nicht abgemeldet.

### Die Desktop-App meldet, der Hub verlange zuerst ein Passwort

Ein Webserver vor dem Hub nutzt eine Passwortabfrage (HTTP-Basisauthentifizierung). Die Apps können
sie nicht beantworten. Entferne die Abfrage und schütze den Hub stattdessen mit Tailscale, einem VPN
oder Cloudflare Access.

## Anmeldung

### Passkeys werden nicht angeboten

**Einstellungen → Sicherheit** sagt „Passkeys funktionieren nur, wenn dein Hub über eine sichere
Adresse (https) geöffnet wird.“, oder eine Passkey-Aktion scheitert mit „Passkeys brauchen eine
sichere Verbindung: Öffne den Hub über HTTPS (setze POSTERN_PUBLIC_URL) oder über localhost.“

Passkeys brauchen HTTPS auf einem Hostnamen (oder `localhost`). Über einfaches HTTP oder auf einer
IP-Adresse werden sie nie angeboten. Richte HTTPS ein ([Deinen Hub erreichen](reach.md)) und setze
`POSTERN_PUBLIC_URL` auf die `https://`-Adresse.

### Ein Passkey funktioniert nicht mehr

„Dieser Passkey ist auf diesem Hub nicht registriert“ oder „Dieser Passkey konnte nicht überprüft
werden. Entferne ihn und registriere ihn neu.“

Passkeys sind an den Hostnamen des Hubs gebunden. Wenn du `POSTERN_PUBLIC_URL` auf einen anderen
Namen änderst, passen alte Passkeys nicht mehr. Melde dich mit Passwort und TOTP an und füge einen
neuen Passkey hinzu. Siehe [Die Domain später ändern](reach/https.md#die-domain-später-ändern).

### „Incorrect email or password“

Prüfe die E-Mail-Adresse: Es ist deine Hub-Anmeldung, und sie muss keines deiner Postfächer sein.
Ein Administrator kann ein neues Passwort setzen:

::: os docker
```sh
cd ~/postern && docker compose exec hub postern-hub admin reset-password
```
:::
::: os debian fedora raspi
```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub admin reset-password'
```
:::
::: os windows
In PowerShell als Administrator:

```powershell
& "C:\Program Files\Postern Hub\postern-hub.exe" admin reset-password
```
:::
::: os desktop
Aus der App nicht verfügbar. Siehe [Desktop-App](apps/desktop.md).
:::

Die Optionen des Befehls stehen unter [Kommandozeile](reference/cli.md). „This account has been
disabled.“ heißt, dass ein Administrator das Konto deaktiviert hat ([Nutzer](admin/users.md)).

### TOTP-Codes werden abgelehnt

„Incorrect verification code“ oder „That code is not correct. Check your authenticator app and try
again.“

Die Codes hängen von der Uhrzeit ab. Prüfe die Uhr auf dem Hub-Rechner (`timedatectl`: „System clock
synchronized: yes“) und auf deinem Handy (automatische Zeit an). Wenn das Handy mit der
Authenticator-App verloren ist, kann ein Administrator die Bestätigung in zwei Schritten mit
`postern-hub admin disable-2fa` ausschalten ([Kommandozeile](reference/cli.md)).

### „Too many attempts. Please wait a moment and try again.“

Der Hub begrenzt Anmelde-, Einrichtungs- und Verbindungsversuche pro IP-Adresse. Warte eine Minute.
Wenn alle hinter deinem Proxy das Limit gemeinsam erreichen, sieht der Hub alle Anfragen von der
Adresse des Proxys kommen: Setze `POSTERN_TRUST_PROXY=true` und die richtigen
`POSTERN_TRUSTED_PROXIES` ([Reverse-Proxy](reach/reverse-proxy.md#postern_trusted_proxies)).

### „Your session has expired. Please sign in again.“

Die Sitzung wurde beendet: unter **Einstellungen → Geräte** widerrufen, von einem Administrator oder
durch Ablauf. Melde dich erneut an. Wenn das nach jeder Anmeldung sofort passiert, behält der Browser
das Cookie nicht: Öffne den Hub nur unter der Adresse aus `POSTERN_PUBLIC_URL`.

### Google meldet redirect_uri_mismatch

Die Weiterleitungsadresse in deinem Google-OAuth-Client muss genau
`{POSTERN_PUBLIC_URL}/api/v1/oauth/callback/google` lauten, zum Beispiel
`https://mail.example.com/api/v1/oauth/callback/google`. Füge sie in der Google Cloud Console hinzu.
Siehe [Gmail](providers/gmail.md).

Wenn der Hub „Google sign-in needs the Hub to be reachable over HTTPS (or on localhost). Use an app
password with IMAP instead, or set up HTTPS.“ meldet, ist deine öffentliche URL einfaches HTTP. Bei
Microsoft endet die passende Meldung mit „Use the sign-in with a code instead.“

## Postfächer

### „The sign-in no longer works. Reconnect to keep getting mail.“

Die Postfachliste zeigt das, die Seitenleiste zeigt **Erneut verbinden**, und die Details sagen „The
mail provider no longer accepts the sign-in for this mailbox. Reconnect it to keep receiving mail.“

Der Anbieter hat die gespeicherte Anmeldung abgelehnt: Du hast das Passwort geändert, das
App-Passwort widerrufen, oder das OAuth-Token ist abgelaufen. Öffne **Einstellungen → Postfächer**,
wähle **Erneut verbinden** und melde dich neu an. Achte bei einem eigenen Gmail-OAuth-Client darauf,
dass sein Zustimmungsbildschirm veröffentlicht ist („In production“): Tokens eines Clients im Status
„Testing“ laufen nach 7 Tagen ab ([Gmail](providers/gmail.md)).

### Ein Postfach hinzufügen scheitert

| Meldung | Ursache und Lösung |
|---|---|
| „Den Posteingangsserver imap.example.com gibt es nicht. Prüfe die Schreibweise des Servernamens.“ | Tippfehler im Servernamen, oder dein Hub hat kein funktionierendes DNS. Dieselbe Meldung gibt es für den Postausgangsserver. |
| „… hat die Verbindung auf Port 993 abgelehnt …“ / „… hat auf Port 993 nicht geantwortet …“ | Falscher Port oder falsche Sicherheitseinstellung, oder eine Firewall blockiert ausgehende Verbindungen vom Hub. Teste vom Hub-Rechner aus: `nc -vz imap.example.com 993`. |
| „Das Zertifikat des Posteingangsservers … gilt nicht für diesen Namen / ist abgelaufen / stammt von einem Aussteller, dem nicht vertraut wird.“ | Nimm den Servernamen, den dein Anbieter nennt; ein abgelaufenes Zertifikat muss der Anbieter erneuern. |
| „… nutzt auf Port … kein TLS“ / „… bietet auf Port … kein STARTTLS an“ | Wechsle zwischen TLS und STARTTLS oder nimm den Port des Anbieters. |
| „… ist gerade ausgelastet und hat die Anmeldung nicht angenommen. …“ | Der Anbieter begrenzt Anmeldungen oder hat eine kurze Störung. |
| „… hat die Anmeldung abgelehnt …“ | Falscher Benutzername oder falsches Passwort, oder dein Anbieter verlangt ein App-Passwort. Siehe die Seite deines Anbieters unter [Anbieter](providers.md). |
| „Der IMAP-Zugriff ist für dieses Postfach ausgeschaltet. …“ | Schalte IMAP in den Einstellungen deines Anbieters ein. |
| „This mailbox is already connected. Update its credentials instead.“ | Es ist schon da. Nutze **Erneut verbinden** unter **Einstellungen → Postfächer**. |
| „Gmail sign-in needs a Google OAuth client configured by the Hub admin (and an HTTPS address). You can use an app password with IMAP instead.“ | Siehe [Gmail](providers/gmail.md). |
| „Google sign-in isn't set up on this Hub. An administrator can add a Google OAuth client in Settings → Providers.“ | Der Admin hat keinen Google-Client hinzugefügt. Bei Microsoft gilt dasselbe. |

Die technische Ursache (die Antwort des Servers) steht im Protokoll des Hubs unter „connection check failed“.

### „Having trouble getting new mail. Trying again automatically.“

Das Postfach ist **beeinträchtigt**: Die Synchronisierung ist fehlgeschlagen, und der Hub versucht es
weiter. Öffne **Technische Details** unter **Einstellungen → Postfächer**, um den Grund zu sehen:

| Detail | Bedeutung |
|---|---|
| „Can't reach imap.example.com. Trying again.“ | Netzwerk- oder DNS-Problem zwischen dem Hub und dem Anbieter. |
| „Can't make a secure connection to imap.example.com. Check the server address and security setting of this mailbox.“ | TLS ist fehlgeschlagen: falsche Kombination aus Port und Sicherheit, oder das Zertifikat des Servers ist ungültig. |
| „... is limiting how fast this mailbox can sync. Syncing continues by itself; nothing needs to be done.“ | Der Anbieter drosselt. Warte ab. |
| „This mailbox is full at the provider. Free up space there and syncing continues.“ | Lösche Mails beim Anbieter oder kaufe mehr Speicher. |
| „... is having trouble right now. Trying again.“ | Beim Anbieter gibt es eine Störung. |

## Synchronisierung und Push

### Handys bekommen keine Benachrichtigungen

1. Prüfe das Relay: **Einstellungen → Admin → Status** zeigt **Handy-Benachrichtigungen**:
   „Funktioniert“, „Nicht erreichbar“ oder „Nicht eingerichtet“. doctor sagt „Push relay disabled
   (POSTERN_RELAY_URL not set)“ oder „push relay ... is unreachable“.
2. „Nicht eingerichtet“: Setze `POSTERN_RELAY_URL`. Ohne Relay hat iOS kein Push; Handys
   aktualisieren sich, wenn die App läuft. Siehe [Push-Relay](relay.md).
3. Android-Builds aus dem Repository haben keine Firebase-Konfiguration und bekommen kein Push
   ([Android](apps/android.md)).
4. Erlaube auf dem Handy Benachrichtigungen für Postern und prüfe die Einstellungen unter
   **Einstellungen → Benachrichtigungen** ([Benachrichtigungen](using/notifications.md)).

Der Hub erreicht das Relay über eine ausgehende Verbindung: Push funktioniert mit Tailscale,
reinem Heimnetz und Cloudflare gleichermaßen.

### Browser-Benachrichtigungen lassen sich nicht einschalten

Web Push braucht HTTPS (oder `localhost`). Über einfaches HTTP bietet der Browser es nicht an. Siehe
[Deinen Hub erreichen](reach.md).

### Die Web-App meldet „Dein Hub ist nicht erreichbar.“

„Prüfe deine Verbindung. Auf diesem Gerät sind noch keine Mails gespeichert, also gibt es nichts
anzuzeigen, bis dein Hub antwortet.“ Der Browser erreicht den Hub gar nicht. Prüfe, ob der Hub läuft
(Log, doctor) und ob du mit dem richtigen Netzwerk verbunden bist (Tailscale an, bei „nur Heimnetz“
zu Hause).

## Desktop-App

### Die Verbindung zum Hub scheitert

Das Verbindungsfenster zeigt eine dieser Meldungen:

| Titel | Ursache und Lösung |
|---|---|
| „mail.example.com wurde nicht gefunden“ | DNS kann den Namen nicht auflösen. Prüfe die Schreibweise; bei einem Tailscale-Namen verbinde Tailscale. |
| „mail.example.com ist nicht erreichbar“ | Nichts antwortet: Der Hub ist gestoppt, der Port ist falsch (der Hub nutzt 8080, sofern nicht anders eingerichtet), oder dieser Computer ist in einem anderen Netzwerk. |
| „mail.example.com hat nicht rechtzeitig geantwortet“ | Der Hub startet gerade, oder das Netzwerk ist langsam. Versuche es erneut. |
| „Das Zertifikat deines Hubs ist nicht vertrauenswürdig“ | Selbst signiert, abgelaufen oder für einen anderen Namen. Siehe [Zertifikatsfehler](#zertifikatsfehler). |
| „Der Port von mail.example.com ist gesperrt“ | Wie Browser lehnt die App manche Ports ab (etwa 25, 110 oder 6000). Nimm einen anderen Port, zum Beispiel 8080. |
| „mail.example.com ist kein Postern-Hub“ | Unter dieser Adresse antwortet etwas anderes. Prüfe Adresse und Port. |
| „mail.example.com verlangt zuerst ein Passwort“ | Siehe [oben](#die-desktop-app-meldet-der-hub-verlange-zuerst-ein-passwort). |
| „Dein Hub ist neuer als diese App“ / „Dein Hub ist zu alt für diese App“ | Aktualisiere die App oder den Hub. |
| „Diese Verbindung ist nicht verschlüsselt“ | Eine Warnung, kein Fehler: Der Hub nutzt einfaches HTTP auf einer nicht lokalen Adresse. **Trotzdem verbinden** macht weiter. Siehe [Nur im Heimnetz](reach/lan.md#desktop-app). |
| „Anmeldung konnte nicht abgeschlossen werden“ | Das Anmeldefenster wurde nicht fertig. Die Details nennen den Grund. Versuche es erneut. |

**Details** unter der Meldung zeigt den technischen Fehler.

### Die App funktioniert, meldet aber, der Hub sei nicht erreichbar

„Dein Hub ist nicht erreichbar. Änderungen werden gesendet, sobald er wieder da ist.“ Die Desktop-App
arbeitet mit deinen Mails weiter (sie verbindet sich direkt mit deinen Anbietern) und sendet deine
Änderungen an den Hub, sobald er wieder da ist. Nichts geht verloren. Stelle die Verbindung zum Hub
wie oben wieder her. Siehe [Offline- und Direktmodus](apps/offline.md).

### Der eingebaute Hub

::: os desktop
„Dein Hub auf diesem Computer antwortet nicht“: Meist ist er nach wenigen Sekunden wieder da. Wenn
die App „Dein Hub auf diesem Computer wurde beendet“ zeigt, sagt dir das Ende von `logs/hub.log` im
Datenordner der App den Grund. Andere Geräte können sich nicht mit diesem Hub verbinden; siehe
[Deinen Hub erreichen](reach.md).
:::
::: os docker debian fedora raspi windows
Das gilt nur für den eingebauten Hub der Desktop-App. Wähle oben auf der Seite **Desktop-App
(eingebauter Hub)**, um ihn zu sehen.
:::

## Mobile-App

### Das Verbinden scheitert

| Meldung | Ursache und Lösung |
|---|---|
| „Dieser QR-Code ist nicht von Postern. Scanne den Code unter „Gerät verbinden“.“ | Scanne den Code unter **Einstellungen → Geräte → Gerät verbinden**. |
| „Dieser Code ist unvollständig. Scanne den QR-Code erneut.“ | Der Scan wurde abgeschnitten. Scanne erneut. |
| „Dieser Verbindungscode ist ungültig oder abgelaufen“ | Codes gelten nur kurz. Erstelle einen neuen. |
| „Die Anfrage wurde nicht rechtzeitig bestätigt. Versuche es erneut.“ | Bestätige auf dem anderen Gerät früher. |
| „Die Anfrage wurde auf deinem anderen Gerät abgelehnt.“ | Jemand hat „Ablehnen“ gedrückt. Fang von vorn an. |

Hinter Cloudflare Access funktioniert nur das Scannen, nicht das Eintippen des Codes. Siehe
[Verbinden](apps/pairing.md).

### Das Handy erreicht den Hub zu Hause nicht

Bei einer Adresse mit einfachem HTTP: Android-Release-Builds lehnen einfaches HTTP zu IP-Adressen wie
`http://192.168.1.20:8080` ab, iOS lehnt es zu Namen wie `hub.lan` ab, und auf iPhone und iPad muss eine eingetippte Adresse
HTTPS verwenden (verbinde stattdessen per QR-Code). Siehe die Tabelle unter
[Nur im Heimnetz](reach/lan.md#smartphones). Prüfe bei Tailscale, ob die Tailscale-App verbunden ist.

„Unter dieser Adresse gibt es keinen Postern-Hub. Prüfe die Adresse und versuche es erneut.“ heißt,
dass etwas antwortet, aber kein Hub: Prüfe den Port.

### „Dieser Hub ist nicht verschlüsselt“

Die App fragt nach, bevor sie sich mit einer Adresse mit einfachem HTTP außerhalb deines lokalen
Netzwerks verbindet. Dein Passwort und deine Mails würden lesbar durchs Internet laufen. Wähle
**Abbrechen** und richte HTTPS ein ([Deinen Hub erreichen](reach.md)), außer du weißt, warum der Hub
keines hat.

## Regeln

| Symptom | Ursache und Lösung |
|---|---|
| Eine Regel greift, aber nichts passiert | Sie ist im **Test**-Modus: Sie protokolliert nur, was sie getan hätte. Schalte sie auf **Live** ([Testmodus](rules/test-mode.md)). |
| Mails einer Regel werden nicht gesendet, und ein Hinweis sagt, das Senden sei pausiert | Ein Limit wurde erreicht (pro Regel, pro Postfach oder mehr als 20 in einer Minute). Die Nachrichten warten und gehen von selbst raus ([Limits](rules/limits.md)). |
| Ein Eintrag wartet unter **Einstellungen → Regeln → Sendewarteschlange** | Das Senden ist nach allen Wiederholungen gescheitert, das Postfach braucht eine neue Anmeldung, oder Postern konnte nicht bestätigen, ob gesendet wurde. Nutze **Erneut versuchen**, **Empfänger ändern**, **Ins Postfach zurücklegen** oder **.eml herunterladen** ([Sendewarteschlange](rules/sending-queue.md)). |
| Ein Webhook oder Hinweis an eine Adresse in deinem LAN wird abgelehnt | Private Adressen sind gesperrt, außer der Admin setzt `POSTERN_RULES_ALLOW_LAN=true` ([Webhooks](rules/webhooks.md)). |

Jede Aktion jeder Regel steht unter **Einstellungen → Regelaktivität** ([Aktivität](rules/activity.md)).

## Backups und Schlüssel

### Fehler bei der Schlüsseldatei

| Meldung | Ursache und Lösung |
|---|---|
| `read key file: open ...: permission denied` | Die Schlüsseldatei gehört einem anderen Benutzer. Sie darf nur für den Benutzer des Hubs lesbar sein (`chmod 600`). Docker: uid 10001. systemd: `sudo chown postern:postern /var/lib/postern-key/hub.key`. Windows: Führe den Installer erneut aus oder den `icacls`-Befehl, den `doctor` ausgibt. |
| doctor: `key file ... is missing but a database exists: restore the key file from your backup` | Der Schlüssel liegt nicht dort, wohin `POSTERN_KEY_FILE` zeigt. Lege deine Sicherungskopie zurück, **bevor** du den Hub startest: Ein Hub, der keine Schlüsseldatei findet, legt eine neue an, die die vorhandenen Daten nicht öffnen kann. |
| doctor: `... does not match this database (cannot decrypt ...): wrong key file?` | Der Schlüssel gehört zu einem anderen Hub oder einer anderen Installation. Stelle den passenden Schlüssel wieder her. |
| `vault: malformed key file` oder `vault: unrecognized key file format` | Die Datei wurde beschädigt oder bearbeitet. Stelle sie aus deinem Backup wieder her. |
| doctor: `... is readable by other users (mode ...); run: chmod 600 ...` | Korrigiere die Berechtigungen wie angezeigt. Unter Windows gibt doctor stattdessen einen `icacls`-Befehl aus: Führe ihn in PowerShell als Administrator aus oder starte den Installer erneut. |

Wenn der Schlüssel wirklich verloren ist, lassen sich die verschlüsselten Daten nicht
wiederherstellen. Deine Mails liegen noch bei deinen Anbietern: Fang mit einem frischen
Datenverzeichnis an und verbinde deine Postfächer erneut. Siehe [Backups](admin/backups.md) und
[Verschlüsselung](security/encryption.md).

### Backups sind alt oder fehlen

doctor sagt `scheduled backups are disabled (POSTERN_BACKUP_INTERVAL=0)` oder
`the newest backup is from ...`, und **Einstellungen → Admin → Status** zeigt „Das letzte Backup ist
älter als erwartet. Prüfe die Logs des Hubs und das Backup-Verzeichnis.“ Suche im Log nach
Backup-Fehlern, prüfe den freien Speicherplatz (doctor meldet ihn) und ob `POSTERN_BACKUP_DIR` für
den Hub beschreibbar ist. Ein Backup-Verzeichnis außerhalb des Datenverzeichnisses braucht
`ReadWritePaths=` in der systemd-Unit; unter Windows braucht `NT SERVICE\PosternHub` das Recht, es zu
ändern. Siehe [Backups](admin/backups.md).

## Details für einen Fehlerbericht sammeln

Öffne ein Issue unter <https://github.com/TheOriUHD/postern/issues> und gib an:

1. Was du getan hast, was du erwartet hast und was passiert ist, mit der genauen Meldung.
2. Wie du den Hub installiert hast (die Methode, die du oben auf dieser Seite gewählt hast) und die
   Version:

::: os docker
```sh
cd ~/postern && docker compose exec hub postern-hub version
```
:::
::: os debian fedora raspi
```sh
postern-hub version
```
:::
::: os windows
```powershell
& "C:\Program Files\Postern Hub\postern-hub.exe" version
```
:::
::: os desktop
Die Version der App, die der Eintrag **Über** am Ende des Menüs **Hilfe** anzeigt.
:::

3. Die Ausgabe von doctor (Befehle unter [Erste Schritte](#erste-schritte)).
4. Die Log-Zeilen rund um das Problem, in einer Datei gespeichert:

::: os docker
```sh
cd ~/postern && docker compose logs --since 30m hub > hub-log.txt
```
:::
::: os debian fedora raspi
```sh
sudo journalctl -u postern-hub --since "30 min ago" --no-pager > hub-log.txt
```
:::
::: os windows
```powershell
Get-Content C:\ProgramData\Postern\Hub\logs\hub.log -Tail 500 | Set-Content $HOME\Desktop\hub-log.txt
```
:::
::: os desktop
Kopiere die letzten Zeilen von `logs/hub.log` aus dem Datenordner der App (Pfade unter
[Erste Schritte](#erste-schritte)).
:::

Für mehr Details setze `POSTERN_LOG_LEVEL=debug`, löse das Problem erneut aus und setze die Variable
danach zurück ([Logs](admin/logs.md)).

> [!IMPORTANT]
> doctor und die Logs sind so gebaut, dass sie keine Geheimnisse ausgeben, enthalten aber deine
> Domain, E-Mail-Adressen, Postfachnamen und IP-Adressen. Lies sie durch und entferne alles, was du
> nicht teilen möchtest, bevor du sie postest. Melde Sicherheitsprobleme privat, wie in
> [SECURITY.md](../../SECURITY.md) beschrieben, nicht in einem öffentlichen Issue.
