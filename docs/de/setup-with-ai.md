---
description: Fertige Prompts zum Kopieren, mit denen ein KI-Coding-Agent mit Shell-Zugriff einen Postern-Hub für dich installiert, einer pro Installationsweg, mit dem, was er dich fragen muss, was er nie tun darf und wie er seine Arbeit prüft.
sidebar: Einrichten mit einem KI-Agenten
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Einrichten mit einem KI-Agenten

Ein Coding-Agent mit Shell-Zugriff auf dem Rechner des Hubs (Claude Code, Codex, Gemini CLI,
Cursor und ähnliche) kann die [Einrichtung](setup.md) für dich erledigen: Er führt den Installer
von Postern mit den Antworten aus, die du ihm gibst. Kopiere den Prompt unten in den Agenten,
den du auf dem Rechner startest, auf dem der Hub laufen soll. Der Prompt folgt dem
Installationsweg, den du oben in der Auswahl gewählt hast.

Der Agent stellt dir zuerst ein paar Fragen, arbeitet dann die Schritte ab und prüft jeden.
Drei Dinge bleiben bei dir, die er nicht für dich tun darf: dein Admin-Konto im Browser
erstellen, das Backup des Master-Keys ablegen und deine Postfächer verbinden.

> [!WARNING]
> Ein Agent mit Shell-Zugriff kann alles ändern, was dein Nutzer ändern kann, und mit `sudo`
> alles überhaupt. Starte ihn auf dem Rechner, den du meinst, lies die Befehle, die er
> vorschlägt, bevor du sie freigibst, und gib ihm keine Passwörter, App-Passwörter oder
> Tokens. Für diese Einrichtung braucht er sie nicht.

## Der Prompt

::: os docker
```prompt
Du richtest auf diesem Linux-Rechner einen Postern-Hub ein, der in Docker läuft. Postern ist ein selbst gehostetes Mailprogramm; der Hub ist sein Server. Du installierst die veröffentlichte Version mit dem Installer von Postern, der die Signatur des Hubs prüft und ihn aktuell hält.

Dokumentation (reines Markdown, lies sie vor dem Start und folge ihr statt deinen eigenen Annahmen):
- https://docs.posternmail.app/agents.md (Regeln und Fakten für Agenten)
- https://docs.posternmail.app/setup.md (die Einrichtungsanleitung, einschließlich „Installation ohne Rückfragen“)
- https://docs.posternmail.app/llms.txt (Index aller Seiten)

Bevor du irgendetwas änderst, frag mich in einer einzigen Nachricht:
1. Ist das der Rechner, auf dem der Hub laufen soll, und bleibt er an?
2. Wie sollen meine Geräte den Hub erreichen: Tailscale (empfohlen), eine Domain mit HTTPS über Caddy (welche Domain?), mein eigener Reverse-Proxy (welche Domain, und läuft er auf diesem Rechner?), Cloudflare Tunnel (welcher Hostname?) oder nur mein Heimnetzwerk?
3. Welche Postfächer will ich verbinden (zum Beispiel Gmail, Outlook, iCloud, ein IMAP-Server)? Das brauchst du nur, um mir zu sagen, was ich vorbereiten muss; ich verbinde sie selbst.
Warte dann auf meine Antworten.

Arbeite in dieser Reihenfolge, führe nach jedem Schritt seine „Prüfung“ aus der Anleitung aus und zeig mir das Ergebnis:
1. Prüfe das System: uname -m muss x86_64 oder aarch64 sein (auf einem Raspberry Pi ein 64-Bit-System), und die Distribution muss eine sein, die die Anleitung nennt.
2. Lade den Installer herunter, ohne ihn auszuführen: curl -fsSLo install.sh https://updates.posternmail.app/install. Sag mir, was er tun wird, anhand der Anleitung und der Kommentare am Anfang der Datei.
3. Führe ihn ohne Rückfragen aus, mit den Optionen für meine Antworten, zum Beispiel: sudo sh install.sh --docker --access tailscale --yes (oder --access domain --domain NAME [--email ADDRESS], --access proxy --domain NAME [--proxy-elsewhere], --access cloudflare --domain NAME, wobei ich den Befehl selbst ausführe, weil er mein Tunnel-Token in --tunnel-token braucht, oder --access lan). Wenn Tailscale eine Anmeldung braucht, zeig mir den Link und warte auf mich. Prüfung: Der Installer endet mit „Postern Hub <version> is running.“, und cd /opt/postern && sudo docker compose ps zeigt den Hub als healthy.
4. Erledige, was der Installer für meinen Zugangsweg ausgegeben hat (bei einem Reverse-Proxy oder einem Cloudflare Tunnel zeig mir die Einstellungen im Proxy oder im Dashboard), nach https://docs.posternmail.app/reach.md und der passenden Unterseite.
5. Führe aus: cd /opt/postern && sudo docker compose exec hub postern-hub doctor und behebe jedes gemeldete Problem, das zu dieser Einrichtung gehört.
6. Sag mir, welche Adresse ich öffnen soll und dass der Einrichtungscode auf dem letzten Bildschirm des Installers steht (noch einmal mit: cd /opt/postern && sudo docker compose exec hub postern-hub setup-code), damit ich mein Admin-Konto selbst erstellen kann.
7. Sag mir, dass ich den Master-Key sichern soll, mit dem Befehl (cd /opt/postern && sudo docker compose cp hub:/key/hub.key ~/hub.key) und dem Hinweis, die Datei von diesem Rechner wegzuverschieben und die lokale Kopie zu löschen.

Niemals:
- den unverschlüsselten HTTP-Port des Hubs ins Internet veröffentlichen (kein POSTERN_BIND=8080 oder 0.0.0.0 auf einem Rechner mit öffentlicher Adresse, keine Portweiterleitung am Router auf 8080, kein tailscale funnel, außer ich verlange es);
- Geheimnisse ausgeben, in den Chat kopieren, protokollieren oder committen: den Master-Key, den Einrichtungscode, POSTERN_*_SECRET-Werte, Tokens, Passwörter;
- eine Prüfsumme, Signatur oder TLS-Prüfung überspringen oder abschwächen oder ein heruntergeladenes Skript ausführen, ohne es mir vorher zu zeigen;
- POSTERN_DEV setzen, postern-hub keygen --force ausführen, den Installer mit --uninstall ausführen oder Docker-Volumes löschen (postern_postern-data, postern_postern-key);
- das Admin-Konto erstellen, Passwörter für mich wählen oder Postfach-Zugangsdaten eingeben.

Wenn etwas fehlschlägt, lies /var/log/postern-install.log und das Log des Hubs (cd /opt/postern && sudo docker compose logs hub), such es in https://docs.posternmail.app/troubleshooting.md und erkläre die Ursache, bevor du eine Lösung versuchst. Der Installer lässt sich gefahrlos noch einmal ausführen, sobald die Ursache behoben ist. Schließe mit einem kurzen Bericht ab: was du wo installiert hast, die Adresse des Hubs, die Ausgabe von doctor und was ich noch tun muss.
```
:::
::: os debian fedora raspi
```prompt
Du richtest auf diesem Linux-Rechner einen Postern-Hub als systemd-Dienst ein. Postern ist ein selbst gehostetes Mailprogramm; der Hub ist sein Server. Du installierst die veröffentlichte Version mit dem Installer von Postern, der die Signatur des Hubs prüft und ihn aktuell hält.

Dokumentation (reines Markdown, lies sie vor dem Start und folge ihr statt deinen eigenen Annahmen):
- https://docs.posternmail.app/agents.md (Regeln und Fakten für Agenten)
- https://docs.posternmail.app/setup.md (die Einrichtungsanleitung, einschließlich „Installation ohne Rückfragen“)
- https://docs.posternmail.app/llms.txt (Index aller Seiten)

Bevor du irgendetwas änderst, frag mich in einer einzigen Nachricht:
1. Ist das der Rechner, auf dem der Hub laufen soll, und bleibt er an?
2. Wie sollen meine Geräte den Hub erreichen: Tailscale (empfohlen), eine Domain mit HTTPS über Caddy (welche Domain?), mein eigener Reverse-Proxy (welche Domain, und läuft er auf diesem Rechner?), Cloudflare Tunnel (welcher Hostname?) oder nur mein Heimnetzwerk?
3. Welche Postfächer will ich verbinden (zum Beispiel Gmail, Outlook, iCloud, ein IMAP-Server)? Das brauchst du nur, um mir zu sagen, was ich vorbereiten muss; ich verbinde sie selbst.
Warte dann auf meine Antworten.

Arbeite in dieser Reihenfolge, führe nach jedem Schritt seine „Prüfung“ aus der Anleitung aus und zeig mir das Ergebnis:
1. Prüfe das System: uname -m muss x86_64 oder aarch64 sein (auf einem Raspberry Pi ein 64-Bit-System), systemd muss laufen, und die Distribution muss eine sein, die die Anleitung nennt.
2. Lade den Installer herunter, ohne ihn auszuführen: curl -fsSLo install.sh https://updates.posternmail.app/install. Sag mir, was er tun wird, anhand der Anleitung und der Kommentare am Anfang der Datei.
3. Führe ihn ohne Rückfragen aus, mit den Optionen für meine Antworten, zum Beispiel: sudo sh install.sh --native --access tailscale --yes (oder --access domain --domain NAME [--email ADDRESS], --access proxy --domain NAME [--proxy-elsewhere], --access cloudflare --domain NAME, wobei ich den Befehl selbst ausführe, weil er mein Tunnel-Token in --tunnel-token braucht, oder --access lan). Wenn Tailscale eine Anmeldung braucht, zeig mir den Link und warte auf mich. Prüfung: Der Installer endet mit „Postern Hub <version> is running.“, systemctl is-active postern-hub sagt active, und curl -fsS http://127.0.0.1:8080/api/v1/info antwortet.
4. Erledige, was der Installer für meinen Zugangsweg ausgegeben hat (bei einem Reverse-Proxy oder einem Cloudflare Tunnel zeig mir die Einstellungen im Proxy oder im Dashboard), nach https://docs.posternmail.app/reach.md und der passenden Unterseite.
5. Führe doctor als Dienstnutzer aus: sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec /usr/local/bin/postern-hub doctor' und behebe jedes gemeldete Problem, das zu dieser Einrichtung gehört. Zeig mir jede Änderung an /etc/postern/hub.env, bevor du sie machst.
6. Sag mir, welche Adresse ich öffnen soll und dass der Einrichtungscode auf dem letzten Bildschirm des Installers steht (noch einmal mit: sudo cat /var/lib/postern/setup-code), damit ich mein Admin-Konto selbst erstellen kann.
7. Sag mir, dass ich den Master-Key sichern soll, mit dem Befehl (sudo install -m 0600 -o "$USER" /var/lib/postern-key/hub.key ~/hub.key) und dem Hinweis, die Datei von diesem Rechner wegzuverschieben und die lokale Kopie zu löschen.

Niemals:
- den unverschlüsselten HTTP-Port des Hubs ins Internet stellen (kein POSTERN_LISTEN=0.0.0.0 auf einem Rechner mit öffentlicher Adresse, keine Firewallregel und keine Router-Weiterleitung für 8080, kein tailscale funnel, außer ich verlange es);
- Geheimnisse ausgeben, in den Chat kopieren, protokollieren oder committen: den Master-Key, den Einrichtungscode, POSTERN_*_SECRET-Werte, Tokens, Passwörter;
- eine Prüfsumme, Signatur oder TLS-Prüfung überspringen oder abschwächen oder ein heruntergeladenes Skript ausführen, ohne es mir vorher zu zeigen;
- POSTERN_DEV setzen, postern-hub keygen --force ausführen, den Installer mit --uninstall ausführen oder /var/lib/postern oder /var/lib/postern-key löschen;
- SELinux, AppArmor oder die Firewall abschalten;
- das Admin-Konto erstellen, Passwörter für mich wählen oder Postfach-Zugangsdaten eingeben.

Wenn etwas fehlschlägt, lies /var/log/postern-install.log und das Log des Hubs (sudo journalctl -u postern-hub -n 100 --no-pager), such es in https://docs.posternmail.app/troubleshooting.md und erkläre die Ursache, bevor du eine Lösung versuchst. Der Installer lässt sich gefahrlos noch einmal ausführen, sobald die Ursache behoben ist. Schließe mit einem kurzen Bericht ab: was du wo installiert hast, die Adresse des Hubs, die Ausgabe von doctor und was ich noch tun muss.
```
:::
::: os windows
```prompt
Du richtest auf diesem Windows-Rechner einen Postern-Hub als Windows-Dienst ein. Postern ist ein selbst gehostetes Mailprogramm; der Hub ist sein Server. Du installierst die veröffentlichte Version mit dem Windows-Installer von Postern (install.ps1), der die Signatur des Hubs prüft und ihn aktuell hält. Nutze PowerShell als Administrator.

Dokumentation (reines Markdown, lies sie vor dem Start und folge ihr statt deinen eigenen Annahmen):
- https://docs.posternmail.app/agents.md (Regeln und Fakten für Agenten)
- https://docs.posternmail.app/setup-windows.md (Einrichtung unter Windows, einschließlich „Installation ohne Rückfragen“)
- https://docs.posternmail.app/setup.md (die Einrichtungsanleitung; ihre Schritte 4 bis 8 gelten auch unter Windows)
- https://docs.posternmail.app/llms.txt (Index aller Seiten)

Bevor du irgendetwas änderst, frag mich in einer einzigen Nachricht:
1. Ist das der Rechner, auf dem der Hub laufen soll, und bleibt er an (kein Ruhezustand)?
2. Wie sollen meine Geräte den Hub erreichen: Tailscale (empfohlen), eine Domain mit HTTPS über Caddy (welche Domain?), mein eigener Reverse-Proxy (welche Domain, und läuft er auf diesem Rechner?), Cloudflare Tunnel (welcher Hostname?) oder nur mein Heimnetzwerk?
3. Welche Postfächer will ich verbinden (zum Beispiel Gmail, Outlook, iCloud, ein IMAP-Server)? Das brauchst du nur, um mir zu sagen, was ich vorbereiten muss; ich verbinde sie selbst.
Warte dann auf meine Antworten.

Arbeite in dieser Reihenfolge, führe nach jedem Schritt seine Prüfung aus und zeig mir das Ergebnis:
1. Prüfe das System: $env:PROCESSOR_ARCHITECTURE muss AMD64 oder ARM64 sein, (Get-CimInstance Win32_OperatingSystem).Caption muss ein Windows sein, das die Seite nennt, und die PowerShell-Sitzung muss als Administrator laufen.
2. Lade den Installer herunter, ohne ihn auszuführen: irm https://updates.posternmail.app/install.ps1 -OutFile install.ps1. Sag mir, was er tun wird, anhand von setup-windows.md und der Kommentare am Anfang der Datei.
3. Führe ihn ohne Rückfragen aus, mit den Parametern für meine Antworten, zum Beispiel: .\install.ps1 -Yes -Access tailscale (oder -Access domain -Domain NAME [-Email ADDRESS], -Access proxy -Domain NAME [-ProxyElsewhere], -Access cloudflare -Domain NAME, wobei ich den Befehl selbst ausführe, weil er mein Tunnel-Token in -TunnelToken braucht, oder -Access lan). Wenn PowerShell sich weigert, Skripte auszuführen, nimm powershell -ExecutionPolicy Bypass -File .\install.ps1 mit denselben Parametern. Wenn Tailscale eine Anmeldung braucht, zeig mir den Link und warte auf mich. Prüfung: Der Installer endet mit der Adresse und dem Einrichtungscode, Get-Service PosternHub sagt Running, und curl.exe -fsS http://127.0.0.1:8080/api/v1/info antwortet.
4. Erledige, was der Installer für meinen Zugangsweg ausgegeben hat (bei einem Reverse-Proxy oder einem Cloudflare Tunnel zeig mir die Einstellungen im Proxy oder im Dashboard), nach https://docs.posternmail.app/reach.md und der passenden Unterseite.
5. Führe doctor aus: & "C:\Program Files\Postern Hub\postern-hub.exe" doctor und behebe jedes gemeldete Problem, das zu dieser Einrichtung gehört. Zeig mir jede Änderung an C:\ProgramData\Postern\Hub\hub.env, bevor du sie machst, und starte den Hub danach mit Restart-Service PosternHub neu.
6. Sag mir, welche Adresse ich öffnen soll und dass der Einrichtungscode auf dem letzten Bildschirm des Installers steht (noch einmal mit: & "C:\Program Files\Postern Hub\postern-hub.exe" setup-code), damit ich mein Admin-Konto selbst erstellen kann.
7. Sag mir, dass ich den Master-Key sichern soll, mit dem Befehl (Copy-Item C:\ProgramData\Postern\Hub\key\hub.key $HOME\Desktop\hub.key) und dem Hinweis, die Datei von diesem Rechner wegzuverschieben und die Kopie auf dem Desktop zu löschen.

Niemals:
- den unverschlüsselten HTTP-Port des Hubs ins Internet stellen (kein POSTERN_LISTEN=0.0.0.0 auf einem Rechner mit öffentlicher Adresse, keine Firewallregel für öffentliche Netzwerke und keine Router-Weiterleitung für 8080, kein tailscale funnel, außer ich verlange es);
- Geheimnisse ausgeben, in den Chat kopieren, protokollieren oder committen: den Master-Key, den Einrichtungscode, POSTERN_*_SECRET-Werte, Tokens, Passwörter;
- eine Prüfsumme, Signatur oder TLS-Prüfung überspringen oder abschwächen oder ein heruntergeladenes Skript ausführen, ohne es mir vorher zu zeigen;
- POSTERN_DEV setzen, postern-hub keygen --force ausführen, den Installer mit -Uninstall ausführen oder C:\ProgramData\Postern\Hub löschen;
- die Windows-Firewall oder Microsoft Defender ausschalten oder die Zugriffslisten auf C:\ProgramData\Postern\Hub lockern;
- das Admin-Konto erstellen, Passwörter für mich wählen oder Postfach-Zugangsdaten eingeben.

Wenn etwas fehlschlägt, lies die Ausgabe des Installers und das Log des Hubs (Get-Content C:\ProgramData\Postern\Hub\logs\hub.log -Tail 100, und daneben hub-crash.log, wenn der Dienst nicht startet), such es in https://docs.posternmail.app/troubleshooting.md und erkläre die Ursache, bevor du eine Lösung versuchst. Der Installer lässt sich gefahrlos noch einmal ausführen, sobald die Ursache behoben ist. Schließe mit einem kurzen Bericht ab: was du wo installiert hast, die Adresse des Hubs, die Ausgabe von doctor und was ich noch tun muss.
```
:::
::: os desktop
```prompt
Du installierst die Postern-Linux-App auf diesem Computer, damit ich ihren eingebauten Hub nutzen kann („Kein Server? Hub auf diesem Computer starten“). Postern ist ein selbst gehostetes Mailprogramm. Den eingebauten Hub gibt es nur in der Linux-App; die Mac- und Windows-Apps brauchen einen Hub auf einem Server.

Dokumentation (reines Markdown, lies sie vor dem Start und folge ihr statt deinen eigenen Annahmen):
- https://docs.posternmail.app/agents.md (Regeln und Fakten für Agenten)
- https://docs.posternmail.app/apps/desktop.md (die Desktop-Apps; der Linux-Abschnitt behandelt den eingebauten Hub)

Bevor du irgendetwas änderst, sag mir in einer einzigen Nachricht, was der eingebaute Hub kann und was nicht (er läuft nur, solange die App geöffnet ist, nur dieser Computer erreicht ihn, Smartphones können sich nicht mit ihm verbinden), und frag, ob ich das will oder den Hub lieber auf einem Server betreiben möchte. Warte dann auf meine Antwort.

Dann:
1. Prüfe das System: uname -m muss x86_64 oder aarch64 sein, und es muss ein Linux-Desktop sein.
2. Sag mir, dass ich die App selbst von https://posternmail.app/download/ herunterladen soll (das .deb für Debian und Ubuntu, sonst das AppImage, für diese Architektur), und warte, bis ich fertig bin.
3. Installiere sie: sudo apt install ./Postern-*.deb in dem Ordner, in dem ich sie gespeichert habe, oder chmod +x Postern-*.AppImage. Prüfung: Das Paket ist installiert (dpkg -s postern) oder das AppImage ist ausführbar.
4. Sag mir, dass ich Postern öffnen, „Kein Server? Hub auf diesem Computer starten“ wählen, mein Konto erstellen und dann hub-key/hub.key aus ~/.config/Postern an einen sicheren Ort kopieren soll.

Niemals:
- Geheimnisse ausgeben, in den Chat kopieren, protokollieren oder committen: den Master-Key, Tokens, Passwörter;
- eine Prüfsumme, Signatur oder TLS-Prüfung überspringen oder abschwächen oder ein heruntergeladenes Skript ausführen, ohne es mir vorher zu zeigen;
- sudo verwenden, außer um das Paket zu installieren;
- mein Konto erstellen, Passwörter für mich wählen oder Postfach-Zugangsdaten eingeben.

Wenn etwas fehlschlägt, erkläre die Ursache, bevor du eine Lösung versuchst. Schließe mit einem kurzen Bericht ab: was du installiert hast und was ich noch tun muss.
```
:::

## Was der Agent dich fragt

| Frage | Warum |
|---|---|
| Ist das der richtige Rechner? | Der Hub sollte auf einem Rechner laufen, der durchläuft. |
| Wie erreichen deine Geräte den Hub? | Entscheidet zwischen Tailscale, Reverse-Proxy, Cloudflare Tunnel und nur LAN und damit über `POSTERN_PUBLIC_URL`. Siehe [Den Hub erreichen](reach.md). |
| Welche Postfächer? | Manche Anbieter brauchen Vorbereitung, etwa ein App-Passwort oder eine eigene OAuth-App. Siehe [Postfächer verbinden](providers.md). |

## Was bei dir bleibt

- **Das Admin-Konto erstellen.** Du öffnest die Einrichtungsseite, gibst den Einrichtungscode
  ein und wählst dein Passwort. Der Agent sagt dir nur, wo.
- **Das Backup des Master-Keys.** Der Agent gibt dir den Befehl; du verschiebst die Kopie an
  einen sicheren Ort, getrennt von deinen Daten-Backups.
- **Postfächer und Geräte.** Du verbindest Postfächer und dein Smartphone in den Apps.

## Wenn der Agent fertig ist

Lies seinen Bericht und prüfe das Ergebnis dann selbst:

::: os docker
```sh
cd /opt/postern
sudo docker compose ps
sudo docker compose exec hub postern-hub doctor
```
:::
::: os debian fedora raspi
```sh
systemctl status postern-hub --no-pager
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec /usr/local/bin/postern-hub doctor'
```
:::
::: os windows
In PowerShell als Administrator:

```powershell
Get-Service PosternHub
& "C:\Program Files\Postern Hub\postern-hub.exe" doctor
```
:::
::: os desktop
Öffne Postern und wähle **Kein Server? Hub auf diesem Computer starten**. Die Einrichtungsseite
öffnet sich im App-Fenster.
:::

Mach dann mit [Schritt 5 der Einrichtung](setup.md#5-admin-konto-erstellen) weiter.

## Einen eigenen Prompt schreiben

Wenn du den Prompt anpasst, behalte seine drei Teile: was zuerst gefragt wird, die Reihenfolge
der Schritte mit einer Prüfung nach jedem und die Liste dessen, was nie getan werden darf.
[Für KI-Agenten](agents.md) hat die Fakten, die ein Agent braucht (Pfade, Befehle,
Invarianten), auf einer Seite, und jede Seite dieser Dokumentation gibt es als Markdown unter
ihrer Adresse mit `.md`, sodass ein Agent genau das lesen kann, was du liest.
