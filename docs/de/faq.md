---
description: Kurze Antworten auf die häufigsten Fragen zu Postern, dem Hub, Mail-Speicherung, Anbietern, Lizenz, Apps, Push und Datenschutz, mit Links zu den Details.
sidebar: FAQ
---

# Häufig gestellte Fragen

Kurze Antworten, jeweils mit einem Link zur Seite mit den Details. Wenn deine Frage eine
Fehlermeldung betrifft, schau zuerst in die [Fehlerbehebung](troubleshooting.md).

## Die Grundlagen

### Ist Postern ein Mailserver?

Nein. Postern ist ein Mail-Programm mit einem Serverteil, dem Hub. Es hostet keine Adressen und
empfängt keine Mails per SMTP. Deine Adressen und deine Mails bleiben bei Gmail, Outlook, iCloud,
Fastmail oder deinem eigenen Mailserver, und Postern verbindet sich mit ihnen. Siehe
[So funktioniert es](how-it-works.md).

### Brauche ich den Hub?

Ja. Der Hub verwaltet dein Konto, die Anmeldedaten deiner Postfächer (verschlüsselt), deine
Einstellungen und Regeln. Außerdem meldet er neue Geräte an, betreibt die Web-App und sendet
Push-Benachrichtigungen. Wenn du keinen Server hast, kann die Linux-App einen Hub auf deinem
eigenen Computer starten („Kein Server? Hub auf diesem Computer starten“). Dieser Hub bedient
aber nur diesen Computer. Siehe [Postern einrichten](setup.md).

### Was passiert, wenn mein Hub ausfällt?

Die Desktop- und Handy-Apps funktionieren weiter, auch das Senden, denn sie verbinden sich direkt
mit deinen Mail-Anbietern und haben ihre eigene Kopie deiner Mails. Sie zeigen an, dass der Hub
nicht erreichbar ist, und senden ihre Änderungen, sobald er wieder da ist. Den Hub brauchen: die
Web-App, das Anmelden eines neuen Geräts, Push auf ein schlafendes Handy, Regeln, das Wecken
zurückgestellter Unterhaltungen und geplante Sendungen, die der Hub ausführt. Siehe
[Offline- und Direktmodus](apps/offline.md).

### Speichert der Hub meine Mails?

Teilweise. Er beobachtet deine Posteingänge auf neue Mails (für Benachrichtigungen und Regeln) und
behält, was er dafür braucht. Eine vollständige Kopie deiner Mails bleibt nur erhalten, solange du
die Web-App oder die Apple-Watch-App nutzt: Sie wird 7 Tage nach deiner letzten Nutzung aktuell
gehalten und nach `POSTERN_HUB_MAIL_COPY_DAYS` Tagen gelöscht (standardmäßig 30). Oder sie bleibt
dauerhaft, wenn du „Vollständige Kopie meiner E-Mails auf meinem Hub behalten“ einschaltest. Alles
liegt verschlüsselt in einem Datenordner auf deinem Rechner. Siehe
[Konfiguration](configuration.md) und [Verschlüsselung](security/encryption.md).

### Was ist der Unterschied zwischen „direkt verbunden“ und „über deinen Hub“?

Desktop- und Handy-Apps holen Mails normalerweise direkt von deinen Anbietern und behalten eine
eigene Kopie auf dem Gerät („Direktmodus“). Die Web-App kann aus dem Browser keine Mailserver
erreichen. Sie arbeitet deshalb über den Hub, der dafür eine Kopie behält. Auch die Linux-App kann
über den Hub arbeiten (die Option „Mails nicht auf diesem Computer speichern“ beim Verbinden). Dann
liegen keine Mails auf dem Computer, aber der Hub muss erreichbar sein. Siehe [Apps](apps.md) und
[Offline- und Direktmodus](apps/offline.md).

### Warum der Name Postern?

Eine Postern ist eine kleine, private Pforte in einer Burgmauer. Das Projekt hieß früher
MailClient. Bestehende Installationen funktionieren weiter, siehe
[Umzug von MailClient](migrating-from-mailclient.md).

## Den Hub betreiben

### Worauf läuft der Hub?

Auf Linux mit amd64 oder arm64: ein Heimserver, ein NAS mit Docker, ein Raspberry Pi 4 oder 5 mit
64-Bit-Raspberry-Pi-OS oder ein VPS. Oder auf Windows Server 2019 oder neuer, oder Windows 10 oder
11, als Windows-Dienst. 32-Bit-Systeme werden nicht unterstützt. Siehe
[Voraussetzungen](requirements.md).

### Kann ich den Hub unter Windows oder macOS betreiben?

**Windows: ja.** In PowerShell als Administrator installiert
`irm https://updates.posternmail.app/install.ps1 | iex` den Hub als Windows-Dienst auf Windows
Server 2019, 2022 oder 2025 sowie auf Windows 10 oder 11. Er startet mit dem Rechner, läuft ohne
angemeldeten Benutzer und aktualisiert sich selbst. Siehe [Einrichtung unter Windows](setup-windows.md).

**macOS: nicht als unterstützter Server.** Jedes Release enthält zwar auch Hub-Archive für macOS
(`postern-hub_<version>_darwin_<arch>.tar.gz`), aber sie sind nicht als Server getestet, die
Installer unterstützen keine Macs, und ein Mac geht in den Ruhezustand. Für einen Hub, den dein
Handy nutzen kann, nimm einen Linux- oder Windows-Rechner. Um Postern auf einem einzelnen Computer
ohne Server auszuprobieren, kann die Linux-App einen eigenen Hub starten. Siehe
[Voraussetzungen](requirements.md).

### Wie viel Leistung braucht er? Reicht ein Raspberry Pi?

Ein Raspberry Pi 4 oder 5 reicht für einen Haushalt. Das Ziel: etwa 5 Nutzer mit 20 Postfächern im
Leerlauf mit rund 150 MB RAM. Das ist ein Ziel, keine gemessene Garantie für jedes Setup. Der
Speicherbedarf hängt davon ab, wie viele Mails zwischengespeichert sind: Nachrichtentexte der
letzten 30 Tage werden vorab geladen (`POSTERN_BODY_CACHE_DAYS`), ältere bei Bedarf. Siehe
[Voraussetzungen](requirements.md).

### Wie viele Nutzer und Postfächer fasst ein Hub?

Der Hub setzt keine Grenze für die Zahl der Nutzer oder Postfächer. Jeder Nutzer hat eigene
Postfächer, Einstellungen und einen eigenen Schlüssel, und der Administrator lädt Leute ein. In der
Praxis begrenzen dein Rechner und die Verbindungslimits deiner Anbieter. Siehe
[Nutzer](admin/users.md).

### Braucht der Hub eine öffentliche IP-Adresse oder offene Ports?

Nein. Der Hub baut nur ausgehende Verbindungen zu deinen Mail-Anbietern und zum Push-Relay auf.
Er funktioniert also hinter einem Heimrouter und hinter CGNAT. Deine Geräte brauchen irgendeinen
Weg hinein: Tailscale und Cloudflare Tunnel brauchen keine offenen Ports, ein Reverse-Proxy
braucht 80 und 443. Siehe [Deinen Hub erreichen](reach.md).

### Wo finde ich die Installer und Docker-Images?

- **Der Hub:** `curl -fsSL https://updates.posternmail.app/install | sudo sh` installiert ihn mit
  Docker oder als systemd-Dienst (siehe die [Einrichtungsanleitung](setup.md)). Unter Windows
  installiert `irm https://updates.posternmail.app/install.ps1 | iex` ihn als Windows-Dienst (siehe
  [Einrichtung unter Windows](setup-windows.md)). Das Image heißt
  `ghcr.io/theoriuhd/postern-hub`. `.deb`- und `.rpm`-Pakete und Archive hängen an jedem
  [Release auf GitHub](https://github.com/TheOriUHD/postern/releases).
- **Die Mac-, Windows- und Linux-Apps:** auf der [Download-Seite](https://posternmail.app/download/).
  Die Mac-App ist signiert und notarisiert. Der Windows-Installer ist noch nicht code-signiert.

Du kannst Postern weiterhin aus dem Quellcode bauen: siehe [Aus dem Quellcode bauen](development.md).

### Ist die iOS-App im App Store? Und Android?

Ja: Postern für iPhone und iPad gibt es [im App Store](https://apps.apple.com/app/id6843372124),
mit einer Apple-Watch-App, die dabei ist. Push-Mitteilungen kommen über das offizielle Relay, sobald
dein Hub `POSTERN_RELAY_URL=https://relay.posternmail.app` gesetzt hat. Die Android-App baust du
aus dem Quellcode. Sie hat keinen Eintrag im Play Store und kein Push, solange du nicht ein eigenes
Relay mit einem eigenen Firebase-Projekt betreibst. Siehe [iOS](apps/ios.md) und
[Android](apps/android.md).

### Wie aktualisiere ich den Hub?

Er aktualisiert sich selbst, wenn du ihn mit dem Installer oder mit Docker und dem
`updater`-Dienst der Compose-Datei installiert hast: Er prüft alle 10 Minuten und installiert eine
neue Version, wenn gerade wenig los ist (abschaltbar mit **Automatisch aktualisieren** unter
**Einstellungen › Admin**). Einen Hub aus einem `.deb`- oder `.rpm`-Paket oder aus dem Quellcode
aktualisierst du selbst. Jede neue Version migriert beim Start die Datenbank, nachdem sie ein Backup
geschrieben hat. Downgrades werden nicht unterstützt. Siehe [Updates](updates.md) und
[Upgrades](admin/upgrades.md).

## Mail-Anbieter

### Kann ich Gmail ohne Google Cloud einrichten?

Ja. Schalte in deinem Google-Konto die Bestätigung in zwei Schritten ein, erstelle ein
App-Passwort und verbinde Gmail damit über IMAP. Die Google-Anmeldung (OAuth) braucht einen eigenen
OAuth-Client in Google Cloud und eine HTTPS-Adresse für den Hub. Siehe [Gmail](providers/gmail.md).

### Welche Anbieter funktionieren?

Gmail und Google Workspace (IMAP mit App-Passwort oder die Gmail-API mit eigenem OAuth-Client),
Microsoft 365 und Outlook.com (Microsoft Graph), iCloud, Yahoo und AOL, Fastmail (JMAP oder IMAP)
und jeder Server mit IMAP und SMTP. Siehe [Anbieter](providers.md).

### Unterstützt Postern Exchange on-premises (EWS)?

Nein. Postern spricht weder Exchange Web Services noch ActiveSync. Die Microsoft-Unterstützung
nutzt Microsoft Graph. Das deckt Microsoft 365 und Outlook.com ab, aber keinen eigenen
Exchange-Server. Wenn dein Exchange-Server IMAP und SMTP aktiviert hat, verbinde ihn als
IMAP-Postfach. Siehe [Microsoft](providers/microsoft.md) und [IMAP](providers/imap.md).

### Unterstützt Postern PGP oder S/MIME?

Bei empfangener Mail ja: Postern prüft OpenPGP- und S/MIME-Signaturen und zeigt neben dem
Absender ein Kennzeichen (siehe [Signierte Nachrichten](using/reading.md#signierte-nachrichten)).
Deine eigene Mail kann Postern mit S/MIME signieren:
Füge dein Zertifikat einmal hinzu, und jedes Gerät und das Web signieren damit (siehe
[Eigene Mail signieren](using/compose.md#eigene-mail-signieren)). Mit PGP signieren,
verschlüsseln oder entschlüsseln kann es nicht; verschlüsselte Nachrichten lassen sich in
Postern also nicht lesen.

### Kann Postern Kalender und Kontakte?

Nein, es gibt keine Synchronisierung von Kalendern oder Kontakten (kein CalDAV, kein CardDAV).
Postern zeigt Kalendereinladungen in einer Nachricht an, mit **Zusagen**, **Vielleicht** und
**Absagen**; bei Gmail- und Outlook-Postfächern landet die Antwort auch im Kalender des Postfachs,
und die Karte zeigt Überschneidungen (siehe [Kalendereinladungen](using/invites.md)). Es führt eine Liste der Menschen, mit denen du schreibst, aus deinen Mails: für die
Adressvervollständigung, VIPs, blockierte Absender und den Screener. Die Handy-Apps zeigen Fotos aus
den eigenen Kontakten des Handys, die das Gerät nie verlassen. Siehe [Screener](using/screener.md).

### Kann ich meine Mails importieren oder exportieren?

Deine Mails bleiben bei deinen Anbietern, also gibt es nichts zu importieren: Verbinde ein Postfach,
und Postern liest, was dort liegt. Um Mails zwischen Anbietern zu verschieben, nutze die Werkzeuge
deiner Anbieter. **Einstellungen → Konto → Einstellungen exportieren** lädt eine Datei mit deinen
Postfächern (ohne Passwörter), Identitäten, Regeln, Vorlagen und Einstellungen herunter. Regeln aus
MailManager lassen sich mit `postern-hub import-mailmanager` importieren. Siehe
[MailManager-Import](rules/mailmanager.md).

## Lizenz und Nutzung

### Kann ich Postern für geschäftliche E-Mails nutzen?

Ja. Die Zusatzerlaubnis der Lizenz erlaubt jedem, Postern für jeden Zweck zu installieren,
auszuführen und zu nutzen, auch kommerziell, um die eigenen E-Mails zu bearbeiten. Das umfasst
Freiberufler, ein Unternehmen, das einen Hub für seine Mitarbeitenden betreibt, und die Nutzung der
Apps bei der Arbeit. Siehe [Lizenz](license.md).

### Kann ich Postern für andere Leute hosten?

Für Familie, Freunde, dein eigenes Team oder die Mitglieder deiner Organisation: ja, lade sie auf
deinen Hub ein. Nicht erlaubt ist, Postern zu verkaufen, Geld für den Zugang zu verlangen oder Hubs
für andere Personen oder Firmen als gehosteten oder kommerziellen Dienst zu betreiben. Frag im
Zweifel den Lizenzgeber. Siehe [Lizenz](license.md).

### Ist Postern Open Source?

Es ist quelloffen im Sinne von „Source-available“, aber kein OSI-Open-Source. Der Code ist öffentlich
unter der PolyForm Noncommercial License 1.0.0 mit einer Zusatzerlaubnis. Du darfst ihn zu
nichtkommerziellen Zwecken lesen, ändern und weitergeben. Siehe [Lizenz](license.md).

## Push und Benachrichtigungen

### Bekomme ich Push-Benachrichtigungen ohne das Push-Relay?

Browser und Desktop-Apps ja: Sie nutzen Web Push oder eine Live-Verbindung zum Hub, ohne Relay
(Web Push braucht HTTPS). Handys brauchen das Relay für Push, weil Apple und Google nur Pushes
annehmen, die mit den Schlüsseln des App-Entwicklers signiert sind. Ohne Relay aktualisieren sich
Handys, wenn die App läuft. Der Hub kann an UnifiedPush-Endpunkte pushen, aber die Android-App
registriert noch keinen. Siehe [Push-Relay](relay.md).

### Was sieht das Push-Relay?

Bei ausgeschalteten Vorschauen: das Push-Token des Geräts, einen Typ, IDs und die Zahl auf dem
Badge. Bei eingeschalteten Vorschauen auch Absender, Betreff und die ersten Wörter, für dein
Gerät versiegelt, sodass das Relay sie nicht lesen kann (nur ein Gerät ohne Schlüssel bekommt
sie lesbar). Nie die ganze Nachricht, deine Adressen oder die Zugangsdaten deiner Postfächer.
Siehe [Was das Relay sieht](relay/what-it-sees.md) und [Eigenes Relay betreiben](relay/run-your-own.md).

## Datenschutz und Daten

### Erhebt Postern Telemetrie?

Nein. Der Hub und die Apps melden nichts nach Hause. Ihr Datenverkehr geht an deine Mail-Anbieter,
deinen Hub und, wenn du Push nutzt, an das Relay. Externe Bilder in Mails laden über deinen Hub,
damit Absender deine IP-Adresse nicht sehen. Der Hub und die Desktop-Apps fragen den Download-Server
von Postern (`updates.posternmail.app`) nach der neuesten Version. Die Anfrage enthält nichts über
dich oder deine Mails ([was eine Suche sendet](updates.md#was-eine-suche-sendet)). Schalte das
mit **Automatisch nach Updates suchen** in den Apps und `POSTERN_UPDATE_FEED=off` am Hub ab. Siehe
[Sicherheit](security.md).

### Sind meine Daten auf dem Hub verschlüsselt?

Ja. Anmeldedaten der Postfächer, Nachrichtentexte und Anhänge sind im Ruhezustand mit Schlüsseln
verschlüsselt, die jedem Nutzer gehören und durch den Master-Schlüssel des Hubs geschützt sind.
Bewahre Master-Schlüssel und Backups getrennt auf und sichere beide. Siehe
[Verschlüsselung](security/encryption.md) und [Backups](admin/backups.md).

### Wie lösche ich alles?

Jeder Nutzer kann sein Konto unter **Einstellungen → Konto → Konto löschen** löschen. Das entfernt
das Konto, die Anmeldedaten seiner Postfächer und seine Einstellungen vom Hub und meldet alle Geräte
ab. Bei deinen Mail-Anbietern wird nichts gelöscht. Geplante Backups enthalten die Daten weiter, bis
sie rotieren (`POSTERN_BACKUP_KEEP`, standardmäßig 7). Lösche sie also auch, wenn du Löschung
zugesagt hast. Um den ganzen Hub zu entfernen, stoppe ihn und lösche sein Datenverzeichnis, seinen
Master-Schlüssel und seine Backups (bei Docker die Volumes). Entferne die Apps von deinen Geräten,
um deren lokale Kopien zu löschen. Siehe [Backups](admin/backups.md) und [Nutzer](admin/users.md).

### Ich habe mein Handy verloren. Was nun?

Öffne auf einem anderen angemeldeten Gerät **Einstellungen → Geräte** und widerrufe das Handy. Seine
Sitzung endet sofort, und die App löscht ihre lokalen Mails und Anmeldedaten, sobald sie sich das
nächste Mal verbindet. Ändere danach das Passwort deines Hub-Kontos. Siehe
[Verbinden](apps/pairing.md).
