---
description: Eine Checkliste für alle, die einen Postern-Hub betreiben: Netzwerkzugang, Proxys, Konten, Schlüssel, Härtung von systemd und Containern, Firewall, Updates und Backups.
sidebar: Härtungs-Checkliste
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Härtungs-Checkliste

Diese Seite ist für die Person, die einen Hub betreibt. Gehe sie nach der
[Einrichtung](../setup.md) durch und noch einmal, wenn du änderst, wie der Hub erreichbar ist.
Jeder Punkt sagt, was du tun sollst, warum und wie du es prüfst. Den Hintergrund findest du in
der [Sicherheitsübersicht](../security.md).

Die Kurzliste:

- [ ] Erreiche den Hub nur über HTTPS oder dein Tailnet; setze nie einfaches HTTP ein.
- [ ] Schalte `POSTERN_TRUST_PROXY` nur hinter deinem eigenen Proxy ein und grenze
      `POSTERN_TRUSTED_PROXIES` ein.
- [ ] Betreibe den Hub nie mit `POSTERN_DEV`.
- [ ] Jedes Konto nutzt einen Passkey oder TOTP, zuerst die Admins.
- [ ] Lass die Registrierung auf **Auf Einladung** oder **Geschlossen**; überlege dir gut,
      ob du die automatische OIDC-Registrierung oder das Verknüpfen per E-Mail einschaltest.
- [ ] Sichere die Schlüsseldatei getrennt von den Daten; erwäge, sie zu versiegeln.
- [ ] Lass die mitgelieferte Härtung von systemd oder des Containers an ihrem Platz.
- [ ] Öffne nur die Ports, die du brauchst.
- [ ] Aktualisiere regelmäßig.
- [ ] Kopiere Backups vom Rechner weg, verschlüssele die Festplatte und denke beim Löschen von
      Nutzern an die Backups.
- [ ] Öffentlicher Hub? Setze Cloudflare Access als zweites Schloss davor. Meide Tailscale
      Funnel.
- [ ] Führe nach jeder Änderung `postern-hub doctor` aus.

::: os desktop
> [!NOTE]
> Der eingebaute Hub der Desktop-App lauscht nur auf `127.0.0.1` und lässt sich nur von diesem
> Computer aus nutzen. Das meiste dieser Liste gilt für ihn nicht. Was gilt: Nutze ein starkes
> Kontopasswort und die Bestätigung in zwei Schritten, halte die App aktuell und schalte die
> Festplattenverschlüsselung (FileVault, BitLocker, LUKS) und eine Bildschirmsperre ein, denn
> der eingebaute Hub hält eine einfache Schlüsseldatei neben seinen Daten.
:::
::: os docker debian fedora raspi windows
Die Befehle unten gelten für deine Installationsmethode. Führe CLI-Befehle so aus, wie es die
Einrichtungsanleitung zeigt.
:::

## Hub nur über HTTPS erreichen

Sitzungs-Cookies, Passwörter und E-Mails reisen zwischen deinen Apps und dem Hub. Über
einfaches HTTP kann jeder auf dem Weg sie lesen. Passkeys und Web Push brauchen ebenfalls
HTTPS.

- Am besten: Halte den Hub aus dem Internet heraus und erreiche ihn über Tailscale (siehe
  [Tailscale](../reach/tailscale.md)).
- Muss er öffentlich sein: Stelle ihn hinter einen Reverse-Proxy mit TLS
  ([Reverse-Proxy](../reach/reverse-proxy.md)), nutze Cloudflare Tunnel
  ([Cloudflare Tunnel](../reach/cloudflare.md)) oder lass den Hub sein eigenes Zertifikat holen
  ([HTTPS](../reach/https.md)).
- Leite nie Port 8080 von deinem Router an den Hub weiter.
- Setze `POSTERN_PUBLIC_URL` auf die `https://`-Adresse. Ohne sie nutzen Einladungs- und
  Verbindungslinks die Adresse, die ein Browser gerade verwendet hat.

Prüfe, dass der Hub selbst nur auf dem lokalen Rechner lauscht:

::: os docker
```sh
cd ~/postern && docker compose port hub 8080
```

```text
127.0.0.1:8080
```

Siehst du `0.0.0.0:8080`, öffnet `POSTERN_BIND` in `.env` ihn zum Netzwerk. Mach das nur für
die Nutzung im LAN, und siehe [LAN](../reach/lan.md).
:::
::: os debian fedora raspi
```sh
sudo ss -tlnp | grep postern-hub
```

```text
LISTEN 0  4096  127.0.0.1:8080  0.0.0.0:*  users:(("postern-hub",pid=812,fd=7))
```

Siehst du `0.0.0.0:8080` oder `*:8080`, öffnet `POSTERN_LISTEN` in `/etc/postern/hub.env` ihn
zum Netzwerk. Mach das nur für die Nutzung im LAN, und siehe [LAN](../reach/lan.md).
:::
::: os windows
In PowerShell:

```powershell
Get-NetTCPConnection -LocalPort 8080 -State Listen | Select-Object LocalAddress, LocalPort
```

```text
LocalAddress LocalPort
------------ ---------
127.0.0.1         8080
```

Siehst du `0.0.0.0` oder `::`, öffnet `POSTERN_LISTEN` in
`C:\ProgramData\Postern\Hub\hub.env` ihn zum Netzwerk. Mach das nur für die Nutzung im LAN, und
siehe [LAN](../reach/lan.md).
:::
::: os desktop
Nichts zu tun: Der eingebaute Hub lauscht immer auf `127.0.0.1`.
:::

> **Kontrolle:** `postern-hub doctor` zeigt keine Warnung `POSTERN_PUBLIC_URL is not HTTPS` und
> meldet das TLS-Zertifikat als gültig.

## Nur dem eigenen Proxy vertrauen

Hinter einem Reverse-Proxy sieht der Hub jede Verbindung als vom Proxy kommend. Mit
`POSTERN_TRUST_PROXY=true` liest er die echte Client-Adresse aus `X-Forwarded-For` (und Schema
und Host aus `X-Forwarded-Proto` und `X-Forwarded-Host`). Das braucht er für korrekte
Ratenbegrenzung, das Protokoll der Sicherheitsaktivität und die HTTPS-Erkennung.

Diesen Headern wird nur geglaubt, wenn die Verbindung von einer Adresse in
`POSTERN_TRUSTED_PROXIES` kommt. Standard sind Loopback plus alle privaten Netzwerke
(`127.0.0.0/8, ::1/128, 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, fc00::/7`). In einem
Heimnetz heißt das: Jedes Gerät in deinem LAN, das den Hub erreicht, könnte behaupten, eine
beliebige Adresse zu haben. Grenze es auf den Proxy ein, den du wirklich nutzt.

- Ohne Proxy davor lass `POSTERN_TRUST_PROXY` aus.
- Hinter Cloudflare Tunnel setze außerdem `POSTERN_CLIENT_IP_HEADER=CF-Connecting-IP`, damit
  der Hub die Client-Adresse aus dem Header nimmt, den `cloudflared` setzt.

::: os docker
`POSTERN_TRUST_PROXY` gehört in `~/postern/.env`. `POSTERN_TRUSTED_PROXIES` reicht compose.yaml
nicht durch, setze es also in `~/postern/compose.override.yaml`. Ein Proxy erreicht den
Container über das Netzwerk von Compose, dessen Bereich du nachschlagen kannst:

```sh
docker network inspect postern_default --format '{{(index .IPAM.Config 0).Subnet}}'
```

```text
172.18.0.0/16
```

```yaml
services:
  hub:
    environment:
      POSTERN_TRUSTED_PROXIES: 172.18.0.0/16
```

```sh
cd ~/postern && docker compose up -d
```
:::
::: os debian fedora raspi
Wenn der Proxy auf demselben Rechner läuft, vertraue nur Loopback. In `/etc/postern/hub.env`:

```ini
POSTERN_TRUST_PROXY=true
POSTERN_TRUSTED_PROXIES=127.0.0.1/32,::1/128
```

Läuft der Proxy auf einem anderen Rechner, trage stattdessen dessen Adresse ein (zum Beispiel
`192.168.1.10`). Starte danach neu:

```sh
sudo systemctl restart postern-hub
```
:::
::: os windows
Wenn der Proxy auf demselben Rechner läuft, vertraue nur Loopback. In
`C:\ProgramData\Postern\Hub\hub.env`:

```ini
POSTERN_TRUST_PROXY=true
POSTERN_TRUSTED_PROXIES=127.0.0.1/32,::1/128
```

Läuft der Proxy auf einem anderen Rechner, trage stattdessen dessen Adresse ein (zum Beispiel
`192.168.1.10`). Starte danach neu, in PowerShell als Administrator:

```powershell
Restart-Service PosternHub
```
:::
::: os desktop
Nicht zutreffend. Die App setzt für den eingebauten Hub `POSTERN_TRUST_PROXY=false`.
:::

> **Kontrolle:** Melde dich von einem anderen Gerät an und sieh dir dann **Einstellungen →
> Sicherheit → Letzte Sicherheitsaktivität** an. Die Anmeldung zeigt die Adresse dieses Geräts,
> nicht die des Proxys.

> **Wenn es nicht geklappt hat:** Zeigt jeder Eintrag die Adresse des Proxys, ist das Vertrauen
> aus oder die Adresse des Proxys steht nicht in `POSTERN_TRUSTED_PROXIES`. Leitet der Hub
> ständig weiter oder sagt, die Verbindung sei nicht sicher, sendet der Proxy
> `X-Forwarded-Proto` nicht.

## Nie im Entwicklungsmodus betreiben

`POSTERN_DEV` lockert Sicherheitsprüfungen: Ausgehende Anfragen dürfen private und
Loopback-Adressen erreichen, Push-Endpunkte dürfen einfaches HTTP nutzen, und das Logging wird
ausführlich. Er ist nur dafür gedacht, an Postern selbst zu arbeiten. Stelle sicher, dass er in
deiner Konfiguration nirgends vorkommt (`.env`, `compose.override.yaml`, `hub.env`).

## Jedes Konto schützen

- **Bestätigung in zwei Schritten für alle**, zuerst für Admins: ein Passkey oder TOTP mit
  Wiederherstellungscodes, unter **Einstellungen → Sicherheit**. Postern hat keine Einstellung,
  die das erzwingt, sprich also mit deinen Nutzern. Ein Passkey ist die stärkste Wahl: Man kann
  ihn nicht per Phishing abgreifen.
- **Passwörter** haben mindestens 10 Zeichen. Länger und einzigartig ist besser.
- **Neue Konten:** Lass **Einstellungen → Admin → Dein Hub → Neue Konten** auf **Auf
  Einladung** (Standard) oder **Geschlossen**. Eine offene Registrierung gibt es nicht.
- **Admins:** Gib die Admin-Rolle nur Leuten, die sie brauchen. Bedenke, dass jeder mit
  Shell-Zugriff auf den Rechner des Hubs auch `postern-hub admin disable-2fa` oder
  `reset-password` ausführen kann.
- **Entferne, was nicht genutzt wird:** Deaktiviere oder lösche Konten von Leuten, die
  gegangen sind, und sperre alte Geräte unter **Einstellungen → Geräte**.

### Single Sign-on (OIDC)

Nutzt du OIDC (siehe [Anmeldemethoden](../admin/sign-in.md)), verdienen zwei Optionen
Aufmerksamkeit:

| Option | Standard | Risiko |
|---|---|---|
| `POSTERN_OIDC_AUTO_REGISTER` | aus | Jeder Nutzer, den dein Identitätsanbieter durchlässt, bekommt ein Mitgliedskonto auf dem Hub. Schalte sie nur ein, wenn die eigene Zugriffsrichtlinie des Anbieters einschränkt, wer sich bei Postern anmelden darf. |
| `POSTERN_OIDC_LINK_BY_EMAIL` | aus | Bei der ersten SSO-Anmeldung wird ein bestehendes Postern-Konto mit derselben E-Mail-Adresse mit dieser SSO-Identität verknüpft. Wer diese E-Mail-Adresse beim Identitätsanbieter kontrolliert, kommt dann in das Konto. |

Der Hub verknüpft oder erstellt Konten nur für E-Mail-Adressen, die der Anbieter als verifiziert
markiert (`email_verified`). Er verknüpft nie ein Konto, das schon mit einer anderen Identität
verknüpft ist, und lehnt das Verknüpfen per E-Mail 7 Tage lang ab, nachdem sich die
Anmelde-E-Mail-Adresse eines Kontos geändert hat. Schalte das Verknüpfen trotzdem nur ein, wenn
dein Identitätsanbieter Nutzer ihre E-Mail-Adresse nicht selbst festlegen lässt.

## Schlüsseldatei sicher aufbewahren

- **Getrennt von den Daten.** Die Schlüsseldatei liegt standardmäßig außerhalb des
  Datenordners. Lass das so.
- **Getrennt gesichert.** Die Backups von Postern enthalten sie nie. Bewahre eine Kopie
  woanders auf, zum Beispiel in einem Passwortmanager.
- **Nur für den Hub lesbar.** `postern-hub doctor` schlägt fehl, wenn andere Nutzer sie lesen
  können, und nennt dir das `chmod`, das du ausführen sollst (unter Windows den Befehl des
  Installationsprogramms oder `icacls`).
- **Versiegelt, wenn du bei jedem Start eine Passphrase eintippen kannst.** Eine versiegelte
  Schlüsseldatei braucht zum Start `POSTERN_KEY_PASSPHRASE`, was eine gestohlene Kopie des
  Schlüssels schützt. Siehe
  [Schlüsseldatei mit einer Passphrase versiegeln](encryption.md#schlüsseldatei-mit-einer-passphrase-versiegeln).
- **Rotiere nach einem vermuteten Leck** mit `postern-hub rotate-key` und entferne danach das
  alte `hub.key.bak` vom Server. Siehe
  [Hauptschlüssel rotieren](encryption.md#hauptschlüssel-rotieren).

## Die Härtung des Dienstes erhalten

::: os docker
`deploy/docker/compose.yaml` lässt den Hub schon abgesichert laufen. Behalte diese
Einstellungen bei, wenn du sie anpasst:

| Einstellung | Wirkung |
|---|---|
| `ports: 127.0.0.1:8080:8080` | Nur auf localhost veröffentlicht (es sei denn, du änderst `POSTERN_BIND`). |
| `read_only: true` | Das Dateisystem des Containers ist schreibgeschützt. Nur die Volumes `/data` und `/key` und das `tmpfs` unter `/tmp` sind beschreibbar. |
| `tmpfs: /tmp` | Temporäre Dateien bleiben im Arbeitsspeicher. |
| `security_opt: no-new-privileges:true` | Kein Prozess im Container kann Rechte gewinnen (zum Beispiel über setuid). |
| `cap_drop: ALL` | Alle Linux-Capabilities werden entzogen. |
| `USER 10001:10001` (im Image) | Der Hub läuft als unprivilegierter Nutzer, nicht als root. |
| Getrennte Volumes für `/data` und `/key` | Eine Kopie des Daten-Volumes allein lässt sich nicht entschlüsseln. |

Der Docker-Daemon selbst läuft als root, und jeder in der Gruppe `docker` kann jedes Volume
lesen. Halte diese Gruppe klein.
:::
::: os debian fedora raspi
Die Unit-Datei `postern-hub.service` enthält diese Direktiven bereits. Entferne sie nicht mit
`systemctl edit`:

| Direktive | Wirkung |
|---|---|
| `User=postern`, `Group=postern` | Läuft als unprivilegierter Nutzer. |
| `StateDirectory=postern postern-key`, `StateDirectoryMode=0700` | Legt `/var/lib/postern` und `/var/lib/postern-key` an, nur für den Hub lesbar. |
| `UMask=0077` | Neue Dateien sind privat für den Hub. |
| `NoNewPrivileges=yes` | Kein Rechtegewinn durch setuid und Ähnliches. |
| `CapabilityBoundingSet=`, `AmbientCapabilities=` | Überhaupt keine Linux-Capabilities. |
| `ProtectSystem=strict` | Das ganze Dateisystem ist schreibgeschützt, außer den State-Verzeichnissen. |
| `ProtectHome=yes` | `/home`, `/root` und `/run/user` sind nicht zugänglich. |
| `PrivateTmp=yes`, `PrivateDevices=yes` | Eigenes `/tmp`; kein Zugriff auf Hardwaregeräte. |
| `ProtectKernelTunables=yes`, `ProtectKernelModules=yes`, `ProtectKernelLogs=yes` | Keine Änderungen an Kernel-Einstellungen oder Modulen, kein Kernel-Log. |
| `ProtectControlGroups=yes`, `ProtectClock=yes`, `ProtectHostname=yes` | Kann cgroups, die Uhr und den Hostnamen nicht ändern. |
| `ProtectProc=invisible` | Prozesse anderer Nutzer sind verborgen. |
| `RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK` | Nur die Socket-Arten, die er braucht. |
| `RestrictNamespaces=yes`, `LockPersonality=yes`, `RestrictRealtime=yes`, `RestrictSUIDSGID=yes` | Keine Namespaces, keine Personality-Änderungen, kein Echtzeit-Scheduling, keine setuid-Dateien. |
| `MemoryDenyWriteExecute=yes` | Kein Speicher, der zugleich beschreibbar und ausführbar ist. |
| `RemoveIPC=yes`, `KeyringMode=private` | IPC-Objekte werden beim Beenden entfernt; privater Kernel-Schlüsselbund. |
| `SystemCallArchitectures=native`, `SystemCallFilter=@system-service`, `SystemCallFilter=~@privileged`, `SystemCallErrorNumber=EPERM` | Nur gewöhnliche Systemaufrufe für Dienste sind erlaubt. |

Zwei Änderungen sind erwartbar und unbedenklich:

- Das eingebaute TLS (`POSTERN_TLS_DOMAIN`) bindet die Ports 443 und 80, braucht also
  `CapabilityBoundingSet=CAP_NET_BIND_SERVICE` und `AmbientCapabilities=CAP_NET_BIND_SERVICE`
  (die Unit hat sie als Kommentare).
- Ein Backup-Ordner außerhalb von `/var/lib/postern` (`POSTERN_BACKUP_DIR`) braucht
  `ReadWritePaths=` für diesen Ordner.

Mach beides mit `sudo systemctl edit postern-hub`, damit die ursprüngliche Unit unberührt
bleibt. So siehst du, wie systemd das Ergebnis bewertet:

```sh
systemd-analyze security postern-hub
```
:::
::: os windows
Das Installationsprogramm richtet den Windows-Dienst abgesichert ein. Lass es so, wenn du
etwas von Hand änderst:

| Einstellung | Wirkung |
|---|---|
| Konto `NT SERVICE\PosternHub` | Ein virtuelles Dienstkonto: kein Passwort und keine Rechte über die hinaus, die ihm die Ordnerberechtigungen unten geben. |
| `C:\ProgramData\Postern\Hub` ohne Vererbung | Nur SYSTEM, Administratoren und das Konto des Hubs können ihn öffnen. Der Hub kann `hub.env` lesen und nur `data`, `key` und `logs` ändern. |
| Updates über **Postern Hub updates** (`PosternHubUpdate`) | Der Hub kann sein eigenes Programm nicht ersetzen. Ein getrennter Dienst, den der Hub starten, aber nicht ändern kann, prüft die Signatur des Updates und tauscht das Programm aus. |

Windows hat kein Gegenstück zum Sandboxing von systemd (`ProtectSystem` und Ähnliches), deshalb
halten die Ordnerberechtigungen den Hub und seine Daten vom Rest getrennt. Zwei Änderungen sind
erwartbar und unbedenklich:

- Das eingebaute TLS (`POSTERN_TLS_DOMAIN`) bindet die Ports 443 und 80. Windows erlaubt das
  jedem Konto; öffne die Ports in der Windows-Firewall (unten).
- Ein Backup-Ordner außerhalb von `C:\ProgramData\Postern\Hub\data` (`POSTERN_BACKUP_DIR`)
  braucht Schreibzugriff für das Konto des Hubs. In PowerShell als Administrator:

  ```powershell
  icacls D:\PosternBackups /grant "NT SERVICE\PosternHub:(OI)(CI)M"
  ```

`postern-hub doctor` warnt, wenn der Datenordner, die Datenbank oder der Schlüssel von anderen
gelesen werden können. Führst du das Installationsprogramm erneut mit `-Update` aus, setzt es
die Berechtigungen zurück.
:::
::: os desktop
Nicht zutreffend. Der eingebaute Hub läuft als dein Benutzer, zusammen mit der App.
:::

## Nur die nötigen Ports öffnen

| So wird der Hub erreicht | Zum Internet geöffnet |
|---|---|
| Tailscale (`tailscale serve`) oder Cloudflare Tunnel | Nichts. Beide verbinden sich nach außen. |
| Reverse-Proxy oder eingebautes TLS | 443/tcp und 80/tcp, wenn das Zertifikat von Let's Encrypt über HTTP kommt. Caddy nutzt für HTTP/3 auch 443/udp. |
| Nur LAN | Nichts am Router. 8080/tcp nur aus deinem LAN. |

::: os docker
Ports, die Docker veröffentlicht, umgehen auf vielen Systemen die Regeln von `ufw` und
`firewalld`, weil Docker eigene Firewall-Regeln schreibt. Deshalb veröffentlicht compose.yaml
den Hub nur auf `127.0.0.1`. Das Profil `caddy` veröffentlicht 80 und 443 auf allen
Schnittstellen; das ist gewollt. Prüfe, was veröffentlicht ist:

```sh
cd ~/postern && docker compose ps --format '{{.Service}} {{.Ports}}'
```
:::
::: os debian raspi
Mit `ufw` (installiere es bei Bedarf mit `sudo apt install ufw`), für einen Hub hinter einem
Reverse-Proxy auf demselben Rechner. Erlaube zuerst SSH, damit du dich nicht aussperrst:

```sh
sudo ufw allow OpenSSH
sudo ufw allow 443/tcp
sudo ufw allow 80/tcp
sudo ufw enable
sudo ufw status
```

Lass 80 und 443 weg, wenn du Tailscale oder Cloudflare Tunnel nutzt.
:::
::: os fedora
Mit `firewalld` (standardmäßig an), für einen Hub hinter einem Reverse-Proxy auf demselben
Rechner:

```sh
sudo firewall-cmd --permanent --add-service=https
sudo firewall-cmd --permanent --add-service=http
sudo firewall-cmd --reload
sudo firewall-cmd --list-services
```

Lass `http` und `https` weg, wenn du Tailscale oder Cloudflare Tunnel nutzt.
:::
::: os windows
Mit der Windows-Firewall (standardmäßig an), für einen Hub hinter einem Reverse-Proxy oder Caddy
auf demselben Rechner. In PowerShell als Administrator:

```powershell
New-NetFirewallRule -DisplayName "HTTPS" -Direction Inbound -Protocol TCP -LocalPort 443 -Action Allow
New-NetFirewallRule -DisplayName "HTTP" -Direction Inbound -Protocol TCP -LocalPort 80 -Action Allow
```

Die Auswahl **Eine Domain mit HTTPS** im Installationsprogramm öffnet beide für dich. Lass sie
geschlossen, wenn du Tailscale oder Cloudflare Tunnel nutzt.
:::
::: os desktop
Nichts zu öffnen. Leite keinen Port an den eingebauten Hub weiter.
:::

## Regelmäßig aktualisieren

Sicherheitskorrekturen helfen erst, wenn sie auf deinem Hub laufen. Ein Hub, der mit dem
Installationsprogramm oder mit Docker und dem Dienst `updater` der Compose-Datei installiert
wurde, aktualisiert sich selbst: Lass **Automatisch aktualisieren** unter **Einstellungen →
Admin** eingeschaltet. **Einstellungen → Admin** zeigt auch, wann es eine neuere Version gibt,
für einen Hub, der sich nicht selbst aktualisieren kann (ein Paket, ein festgenageltes Image,
ein Build aus dem Quellcode); aktualisiere diese von Hand. Um von Sicherheitskorrekturen zu
erfahren, beobachte das [Repository](https://github.com/TheOriUHD/postern) (**Watch → Custom →
Releases** und **Security alerts**). Siehe [Updates](../updates.md) und
[Upgrades](../admin/upgrades.md).

Halte außerdem das Betriebssystem, Docker und deinen Reverse-Proxy aktuell.

## Sichern und die Backups schützen

- Der Hub macht alle 24 Stunden ein Backup und behält die letzten 7
  (`POSTERN_BACKUP_INTERVAL`, `POSTERN_BACKUP_KEEP`). Sie werden standardmäßig in `backups/`
  im Datenordner geschrieben, der auf derselben Festplatte liegt. Kopiere sie regelmäßig auf
  einen anderen Rechner oder Dienst und teste einmal eine Wiederherstellung. Siehe
  [Backups](../admin/backups.md).
- Ein Backup enthält `hub.db` mit allen Metadaten im Klartext (Absender, Betreffzeilen, den
  Suchindex) und die verschlüsselten Nachrichtendateien. Bewahre Backups dort auf, wo nur du sie
  lesen kannst.
- Halte die Schlüsseldatei aus dem Ort der Backups heraus, sonst geht die Trennung verloren.
- **Das Löschen eines Nutzers** entfernt seine Daten und seinen Schlüssel aus dem Hub, aber
  ältere Backups halten beides noch. Für eine vollständige Löschung, zum Beispiel bei einer
  DSGVO-Anfrage, lösche jedes Backup, das vor dem Löschen gemacht wurde, oder lass es ablaufen,
  auch deine Kopien außerhalb des Rechners.
- **Festplattenverschlüsselung:** Betreffzeilen, Adressen und der Suchindex sind vom Hub nicht
  verschlüsselt. Verschlüssele auf einem Rechner, der gestohlen werden könnte (ein Laptop, ein
  NAS in einem gemeinsam genutzten Raum, ein Raspberry Pi), die Festplatte.

## Ein zweites Schloss für einen öffentlichen Hub

### Cloudflare Access

Ist dein Hub über Cloudflare Tunnel öffentlich, setze **Cloudflare Access** davor. Dann kommt
niemand mehr bis zur Anmeldeseite des Hubs, ohne vorher Cloudflares Prüfung zu bestehen (ein
E-Mail-Code oder dein Identitätsanbieter für Browser, ein Service-Token für die Apps). Der Hub
gibt das Service-Token nur an Apps weiter, die sich angemeldet haben, und eine blockierte
Anfrage meldet nie ein Gerät ab. Richte es ein, wie unter [Cloudflare Tunnel](../reach/cloudflare.md)
beschrieben, mit `POSTERN_ACCESS_CLIENT_ID` und `POSTERN_ACCESS_CLIENT_SECRET` auf dem Hub.

`postern-hub doctor` meldet dann, ob die öffentliche Adresse mit dem Service-Token der Apps
erreichbar ist.

### Tailscale Funnel: mit Vorsicht nutzen

`tailscale funnel` macht den Hub aus dem **öffentlichen Internet** erreichbar, ohne irgendein
Schloss davor. Nimm lieber `tailscale serve`, das ihn in deinem Tailnet hält. Nutze Funnel nur,
wenn du öffentlichen Zugriff brauchst, jedes Konto die Bestätigung in zwei Schritten nutzt und
du den Hub aktuell hältst. Siehe [Tailscale](../reach/tailscale.md).

## Mit dem Doctor prüfen

Führe den Doctor nach jeder Änderung aus. Er prüft die Dateiberechtigungen von Datenordner und
Schlüsseldatei, die Datenbank, den Schlüssel, die öffentliche Adresse und ihr Zertifikat, die
Uhr, das Push-Relay und Single Sign-on.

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
Aus der Desktop-App nicht verfügbar. Siehe [Desktop-App](../apps/desktop.md).
:::

> **Kontrolle:** Keine Zeile ist als Fehler markiert, und die verbleibenden Warnungen sind
> solche, die du verstehst und akzeptierst. Siehe [Doctor](../admin/doctor.md) für jede
> Meldung.

## Wenn du ein Push-Relay betreibst

- Schließe die Registrierung, sobald sich deine Hubs registriert haben:
  `RELAY_REGISTRATION=closed`.
- Lass den APNs-Schlüssel und das Firebase-Dienstkonto nur für das Relay lesbar.
- Stelle das Relay hinter HTTPS.

Siehe [Eigenes Relay betreiben](../relay/run-your-own.md).
