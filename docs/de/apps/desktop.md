---
description: Die Postern-Desktop-Apps für Mac, Windows und Linux, wo du sie herunterlädst, Anmelden, Updates, wo sie ihre Dateien ablegen, die Menüs und Optionen der Linux-App samt eingebautem Hub und wie du sie aus dem Quellcode baust.
sidebar: Desktop-Apps
---

# Desktop-Apps

Postern hat für jedes System eine Desktop-App. Jede ist ein vollwertiger Mail-Client: Sie holt deine Mails direkt von deinen Anbietern, führt eine Kopie auf dem Computer und funktioniert weiter, wenn dein Hub ausfällt. Alle drei aktualisieren sich selbst.

| System | Die App | Braucht |
|---|---|---|
| [Mac](#mac) | Eine native App (SwiftUI), vom Entwickler signiert und von Apple notarisiert. | macOS 15 oder neuer, Apple Silicon oder Intel. |
| [Windows](#windows) | Eine native App (WinUI 3), pro Nutzer installiert. Das Installationsprogramm ist noch nicht code-signiert. | Windows 10 Version 1809 oder neuer oder Windows 11; x64 oder ARM64. |
| [Linux](#linux) | Die Web-App in einem Desktop-Fenster (Electron), mit eigener Mail-Engine, Tray-Symbol, Benachrichtigungen und einem `mailto:`-Handler. | Ein `.deb` für Debian und Ubuntu oder ein AppImage für jede Distribution; x86-64 oder ARM64. |

Lade sie von [posternmail.app/download](https://posternmail.app/download/) herunter. Dieselben Dateien liegen auf dem Download-Server von Postern, `https://updates.posternmail.app`, und hängen an jedem [Release auf GitHub](https://github.com/TheOriUHD/postern/releases). Die Mac-App gibt es auch [im Mac App Store](https://apps.apple.com/de/app/id6843372124), der sie dann aktualisiert.

## Mac

### Installieren

1. Lade `Postern-<version>.dmg` von der [Download-Seite](https://posternmail.app/download/) herunter. Ein Disk-Image funktioniert auf Apple Silicon und Intel.
2. Öffne es und ziehe **Postern** in **Programme**.
3. Öffne Postern. Die App ist signiert und notarisiert, macOS öffnet sie also wie jede andere App.

Lass Postern in **Programme** liegen: Dort ersetzt es sich bei einem Update selbst.

### Anmelden

Der erste Start zeigt **Willkommen bei Postern**. Gib die Adresse deines Hubs bei **Hub-Adresse** ein, zum Beispiel `https://mail.example.com`, und wähle **Anmelden …**. Die eigene Anmeldeseite deines Hubs öffnet sich in einem Fenster; melde dich wie gewohnt an. Die App holt dann deine Postfach-Zugangsdaten vom Hub und beginnt, deine Mails herunterzuladen. Die Anmeldung wird in deinem Anmeldeschlüsselbund gespeichert.

Die Mac-App führt Mails immer auf dem Mac und holt sie direkt von deinen Anbietern; einen Modus „über deinen Hub" gibt es nicht.

### Auf dem Mac

- Mitteilungen über neue Mails mit **Archivieren**, **Als gelesen markieren** und **Antworten**, ein Dock-Badge mit der Zahl der ungelesenen Mails und ein optionales Symbol in der Menüleiste.
- `mailto:`-Links öffnen eine neue Nachricht, sobald Postern deine Standard-Mail-App ist.
- Ein optionales Tastaturkürzel, das aus jeder App eine neue Nachricht beginnt.
- Die Anmeldung eines anderen Geräts bestätigen, egal wo du in der App bist.
- Handoff der geöffneten Unterhaltung zwischen deinen Macs.

### Einstellungen › Dieser Mac

| Bereich | Was dort steht |
|---|---|
| **Hub** | Die Adresse des Hubs, als wer du angemeldet bist, und **Abmelden …**. Beim Abmelden wird dieser Mac vom Hub entfernt und die darauf gespeicherten Mails werden gelöscht. |
| **Mail-Engine** | Ihr Status und die Änderungen, die noch auf den Hub warten. |
| **Start** | **Bei der Anmeldung öffnen**, **In der Menüleiste anzeigen**, das **Dock-Badge** und das **Kürzel für schnelles Verfassen**. |
| **Updates** | Die Version, **Automatisch nach Updates suchen**, der Kanal (**Stabil** oder **Beta**) und **Nach Updates suchen …**. |

### Updates auf dem Mac

Postern sucht beim Start und alle 30 Minuten nach Updates, außerdem immer, wenn du **Postern › Nach Updates suchen …** wählst. Es lädt eine neue Version im Hintergrund herunter, prüft ihre Signatur und installiert sie, wenn du Postern beendest oder **Für Update neu starten** wählst (in der Seitenleiste und im App-Menü). Eine Kopie, die sich nicht selbst ersetzen kann, zum Beispiel eine vom Disk-Image gestartete, legt das neue Disk-Image stattdessen in deinem Ordner „Downloads" ab. Siehe [Updates](../updates.md).

### Wo die Mac-App ihre Dateien ablegt

| Was | Wo |
|---|---|
| Die auf diesem Mac gespeicherten Mails | `~/Library/Application Support/Postern/engine` |
| Einstellungen | `~/Library/Preferences/app.postern.plist` |
| Die Anmeldung | Dein Anmeldeschlüsselbund |

Um Postern zu entfernen, melde dich unter **Einstellungen › Dieser Mac** ab und ziehe Postern dann aus „Programme" in den Papierkorb.

## Windows

### Installieren

1. Lade `Postern-<version>-Setup-x64.exe` (oder `-Setup-arm64.exe` für Windows on ARM) von der [Download-Seite](https://posternmail.app/download/) herunter.
2. Führe die Datei aus. Sie installiert Postern für dein Benutzerkonto in `%LOCALAPPDATA%\Programs\Postern` und braucht keine Administratorrechte.
3. Das Installationsprogramm ist noch nicht code-signiert. Zeigt Windows **Der Computer wurde durch Windows geschützt**, wähle **Weitere Informationen** und dann **Trotzdem ausführen**.

### Anmelden

Starte Postern, gib die Adresse deines Hubs ein und melde dich im Fenster an, das sich öffnet (die eigene Anmeldeseite deines Hubs). Die App speichert ihre Anmeldung von Windows geschützt nur für dein Benutzerkonto, holt deine Mails direkt von deinen Anbietern und führt eine Kopie auf dem Computer. **Abmelden** im Kontomenü meldet diesen Computer beim Hub ab und löscht die darauf gespeicherten Mails.

### Unter Windows

- Benachrichtigungen über neue Mails, eine Zahl der ungelesenen Mails auf der Taskleisten-Schaltfläche, ein Symbol im Infobereich und eine Sprungliste mit **Neue Nachricht** und **Posteingang**.
- Postern kann die Standard-Mail-App sein: Postern registriert sich für `mailto:`, und du wählst es unter Windows **Einstellungen › Standard-Apps** aus.
- **Postern beim Anmelden bei Windows öffnen**, in den **Einstellungen › Benachrichtigungen** von Postern.

### Updates unter Windows

Postern sucht 8 Sekunden nach dem Start und alle 30 Minuten nach Updates, solange **Einstellungen › Updates › Automatisch nach Updates suchen** an ist, und wenn du auf **Nach Updates suchen** drückst. Es lädt das neue Installationsprogramm im Hintergrund herunter und prüft seine Signatur. **Für Update neu starten** (in der Seitenleiste, unter **Einstellungen › Updates** und im Menü des Infobereichs) installiert es sofort; sonst wird es installiert, wenn du Postern beendest. Der Kanal ist **Stabil** oder **Beta**. Eine Kopie, die nicht mit dem Installationsprogramm installiert wurde, weist nur auf eine neue Version hin und verlinkt den Download. Siehe [Updates](../updates.md).

### Wo die Windows-App ihre Dateien ablegt

| Was | Wo |
|---|---|
| Die Anmeldung, die auf diesem Computer gespeicherten Mails, Einstellungen | `%LOCALAPPDATA%\Postern` |
| Logs | `%LOCALAPPDATA%\Postern\logs`: `app.log` für die App, `mail.log` für die Mail-Engine |

Um Postern zu entfernen, nutze **Einstellungen › Apps › Installierte Apps › Postern › Deinstallieren**. Das Deinstallationsprogramm fragt, ob es auch die Daten in `%LOCALAPPDATA%\Postern` löschen soll.

## Linux

Die Linux-App zeigt dieselbe Oberfläche wie die [Web-App](web.md) und ergänzt, was eine Desktop-App braucht: native Benachrichtigungen, ein Badge für ungelesene Mails, ein Tray-Symbol, einen `mailto:`-Handler, Downloads, Rechtschreibprüfung und ein optionales Kürzel für schnelles Verfassen, das aus jeder App funktioniert. Sie kann auch einen Hub auf deinem Computer starten, wenn du keinen Server hast.

### Installieren

Lade die passende Datei für deinen Computer von der [Download-Seite](https://posternmail.app/download/) herunter:

| System | Datei | Wie |
|---|---|---|
| Debian, Ubuntu | `Postern-<version>-amd64.deb` oder `-arm64.deb` | `sudo apt install ./Postern-*.deb` im Ordner, in dem du die Datei gespeichert hast. |
| Jede Distribution | `Postern-<version>-x86_64.AppImage` oder `-arm64.AppImage` | `chmod +x Postern-*.AppImage`, dann öffnen. |

### Mit deinem Hub verbinden

Beim ersten Start zeigt die App **Mit deinem Hub verbinden**.

1. Gib die Adresse deines Hubs bei **Hub-Adresse** ein, zum Beispiel `https://mail.example.com` oder `https://hub.tailnet-1234.ts.net`, und klicke auf **Verbinden**.
2. Die App liest `/api/v1/info` von dieser Adresse, um zu prüfen, dass ein Hub antwortet.
3. Ein Anmeldefenster öffnet sich mit der eigenen Anmeldeseite deines Hubs. Melde dich wie gewohnt an (Passwort, Single Sign-on oder ein Passkey, wo das Fenster ihn anbietet) und klicke dann auf **Erlauben und App öffnen**. Liegt deine Anmeldung eine Weile zurück, fragt der Hub zuerst nach deinem Passwort (oder nach einer erneuten Anmeldung), bevor er ein neues Gerät erlaubt.
4. Das Fenster schließt sich von selbst. Die App holt deine Postfach-Zugangsdaten vom Hub und beginnt, deine Mails herunterzuladen. Der erste Start dauert ein wenig.

> **Prüfen:** **Einstellungen** zeigt oben „Dein Hub:" mit der Adresse deines Hubs und **Verbunden**.

> **Hat es nicht geklappt?** Der Verbinden-Bildschirm sagt, was schiefgelaufen ist (siehe die Tabelle unten). **Details** unter der Meldung zeigt den technischen Grund.

Auf dem Verbinden-Bildschirm:

- **Abbrechen** stoppt eine laufende Anmeldung. **Anmeldefenster anzeigen** holt das Anmeldefenster zurück, falls es hinter einem anderen Fenster verschwunden ist. Eine Anmeldung, die nicht innerhalb von 15 Minuten abgeschlossen wird, wird abgebrochen.
- **Keine Mails auf diesem Computer speichern** verbindet stattdessen „über deinen Hub": Die App zeigt die Web-App des Hubs und speichert keine Mails auf dem Computer. Stellst du einen Hub später darauf um, bietet die App an, die Kopie zu löschen, die sie vorher geführt hat (**Kopie entfernen**).
- **Zuletzt verwendet** listet die Hubs auf, die du benutzt hast. Klicke auf einen, um dich erneut zu verbinden. Das **×** neben einem Eintrag entfernt diesen Hub von diesem Computer: Nach einer Nachfrage meldet es den Computer bei diesem Hub ab und löscht die dafür gespeicherten Mails. Alles, was von diesem Computer noch nicht gesendet wurde, etwa offline geschriebene Nachrichten, geht verloren.
- **So richtest du einen Hub ein** öffnet die Einrichtungsanleitung. Entwicklungs-Builds zeigen außerdem eine Verknüpfung zu `http://localhost:8080`.

#### Wie die App die Adresse liest

- Ohne Schema ergänzt die App `https://`, oder `http://` für `localhost`, LAN-Adressen und Hostnamen aus einem einzigen Wort (ein `.ts.net`-Name bekommt immer `https://`).
- Nur Schema, Host und Port zählen. Ein Pfad wird verworfen: Ein Hub liegt immer im Stammverzeichnis seiner Adresse.
- Unverschlüsseltes `http://` zu allem außer diesem Computer oder einer Tailscale-Adresse zeigt **Diese Verbindung ist nicht verschlüsselt**, weil dein Passwort und deine Mails ungeschützt durch das Netzwerk liefen. **Trotzdem verbinden** macht weiter.
- Ein Hub hinter Cloudflare Access funktioniert: Das Anmeldefenster zeigt zuerst Cloudflares eigene Seite (einen E-Mail-Code), dann die deines Hubs. Hat der Hub ein Service-Token gesetzt (`POSTERN_ACCESS_CLIENT_ID`, `POSTERN_ACCESS_CLIENT_SECRET`), erhält die App es bei der Anmeldung und sendet es mit jeder Anfrage. Siehe [Cloudflare](../reach/cloudflare.md).

#### Meldungen auf dem Verbinden-Bildschirm

| Meldung | Bedeutung und was du tust |
|---|---|
| *Host* wurde nicht gefunden | Der Name lässt sich nicht auflösen. Prüfe die Schreibweise oder verbinde Tailscale oder dein VPN. |
| *Host* ist nicht erreichbar | Der Hub läuft nicht, der Port ist falsch oder der Computer ist in einem anderen Netzwerk. Ein Hub nutzt Port 8080, sofern nicht anders eingerichtet. |
| *Host* hat nicht rechtzeitig geantwortet | Der Hub startet gerade oder das Netzwerk ist langsam. Versuche es gleich noch einmal. |
| Du bist offline | Der Computer hat kein Netzwerk. |
| Das Zertifikat deines Hubs wird nicht als vertrauenswürdig eingestuft | Selbst signiert, abgelaufen oder für einen anderen Namen. Die App überspringt diese Prüfung nie. Nimm ein Zertifikat von Let's Encrypt oder Tailscale (siehe [HTTPS](../reach/https.md)) oder füge deine eigene Zertifizierungsstelle zu den vertrauenswürdigen Zertifikaten des Computers hinzu. |
| *Host* ist kein Postern-Hub | Etwas hat geantwortet, aber ohne die API des Hubs (falscher Port oder Pfad). |
| *Host* verlangt zuerst ein Passwort | Ein Webserver vor dem Hub nutzt eine Passwortabfrage des Browsers (HTTP-Basisauthentifizierung). Dort kann sich die App nicht anmelden. Schütze den Hub stattdessen mit Tailscale, einem VPN oder Cloudflare Access. |
| *Host* hat mit einem Fehler geantwortet | Der Hub oder ein Proxy davor hat mit einem HTTP-Fehler geantwortet. **Details** zeigt den Statuscode. |
| Der Port von *Host* ist gesperrt | Wie Browser lehnt die App ein paar Ports ab, etwa 25, 110 oder 6000. Betreibe den Hub an einem anderen Port. |
| Dein Hub ist neuer als diese App / Dein Hub ist zu alt für diese App | Die API-Versionen unterscheiden sich. Aktualisiere die ältere Seite. Siehe [Versionskompatibilität](../apps.md#versionskompatibilität). |
| Diese Kopie von Postern kann keine Mails auf diesem Computer speichern | Der Build hat keine Mail-Engine (nur ein Build aus dem Quellcode ohne `bundle-hub`). Kreuze **Keine Mails auf diesem Computer speichern** an oder baue neu mit `bundle-hub`. |

#### Hubs wechseln

**Datei → Anderen Hub verwenden …** (auch im Tray-Menü) öffnet den Verbinden-Bildschirm. Wählst du den Hub, auf dem du schon bist, kommst du zu ihm zurück.

#### Anmeldeseiten außerhalb der App

Single Sign-on läuft im Anmeldefenster: Es kann deinen Identitätsanbieter über HTTPS besuchen und dann zurückkehren. Googles Anmeldung (wenn du ein Gmail-Postfach hinzufügst) und Microsofts Geräte-Code-Seite öffnen sich stattdessen in deinem Browser.

### Starten, Neustarten und Offline-Betrieb

- **Starten.** Das Hauptfenster öffnet sich sofort mit dem Postern-Logo, während die App sich bereit macht. Deine Mails erscheinen dann im selben Fenster, auf der Seite, auf der du beim Beenden warst, und andere Fenster, die du offen hattest, kommen ebenfalls zurück.
- **Wenn sie nicht starten kann,** sagt das Fenster, warum, mit **Erneut versuchen**, **Log-Ordner öffnen** und **Anderen Hub verwenden …**. Beispiele: „Der Speicherplatz dieses Computers ist voll", „Die auf diesem Computer gespeicherten Mails sind beschädigt", „Möglicherweise läuft noch eine andere Kopie von Postern auf diesem Computer", „Postern braucht zu lange zum Starten" (nach 30 Sekunden nicht bereit).
- **Wenn der Hintergrundprozess der App während des Betriebs stoppt,** startet Postern ihn neu. Deine Fenster bleiben, wie sie sind, einschließlich einer Nachricht, die du gerade schreibst, und ein Streifen „Postern startet neu …" erscheint, bis er wieder da ist. Stoppt er immer wieder, sagt das Fenster „Postern wird immer wieder beendet", und **Erneut versuchen** startet ihn noch einmal.
- **Hub nicht erreichbar, Mails auf diesem Computer.** Mails funktionieren weiter. Der Kopf der Einstellungen und die Seitenleiste sagen **Hub offline**, mit der Zahl der wartenden Änderungen. Siehe [Arbeiten offline](offline.md).
- **Hub nicht erreichbar, über deinen Hub.** Das Fenster zeigt eine Offline-Seite. Sie versucht es nach 5, 10 und 20 Sekunden von selbst erneut, danach alle 30 Sekunden und sofort, wenn das Netzwerk zurückkommt. **Erneut versuchen** versucht es jetzt. Ein Proxy, der mit 502, 503 oder 504 antwortet, zählt als nicht erreichbar.

### Menüs und Kürzel

| Aktion | Menü | Kürzel |
|---|---|---|
| Neue Nachricht | Datei → Neue Nachricht | `Strg+N` |
| Neues Fenster | Datei → Neues Fenster | `Strg+Umschalt+N` |
| Drucken | Datei → Drucken … | `Strg+P` |
| Einstellungen | Datei → Einstellungen | `Strg+,` |
| Mails durchsuchen | Bearbeiten → Suchen → Mails durchsuchen | `Strg+F` |
| Auf der Seite suchen | Bearbeiten → Suchen → Auf der Seite suchen … | `F3` |
| Nächster / vorheriger Treffer | Bearbeiten → Suchen | `Strg+G` / `Strg+Umschalt+G` |
| Befehlspalette | Darstellung → Befehlspalette … | `Strg+K` |
| Seitenleiste ein- oder ausblenden | Darstellung → Seitenleiste ein- oder ausblenden | `Strg+.` |
| Vergrößern / Verkleinern / Originalgröße | Darstellung | `Strg++` oder `Strg+=` / `Strg+-` / `Strg+0` |
| Zurück / vor | Gehe zu | `Alt+←` / `Alt+→` |
| Posteingang | Gehe zu → Posteingang | `Strg+1` |
| Nächste / vorherige Unterhaltung | Gehe zu | `J` / `K` |
| Antworten / Allen antworten / Weiterleiten | Nachricht | `Strg+R` / `Strg+Umschalt+R` / `Strg+Umschalt+F` |

- `Strg+R` antwortet, wie in anderen Mail-Apps. Es lädt die App nie neu.
- Antworten, Allen antworten und Weiterleiten beziehen sich auf die geöffnete Unterhaltung.
- Auch die eigenen Tastaturkürzel der Web-App funktionieren und haben Vorrang, wo sie sich überschneiden. Siehe [Tastaturkürzel](../using/shortcuts.md).
- Die Menüleiste erscheint, wenn du `Alt` drückst.
- Kein Kürzel nutzt `Strg+Alt`: Auf vielen Tastaturen tippst du damit als `AltGr` Zeichen wie `@`, `€` oder `µ`.
- Der Zoomfaktor wird gemerkt.
- **Fenster → Hauptfenster** holt das Hauptfenster zurück, nachdem du es geschlossen hast.
- **Hilfe** hat **Postern-Dokumentation**, **Einen Hub einrichten**, **Problem melden**, **Log-Ordner öffnen**, **Nach Updates suchen …** und Über.

#### Neue Nachricht von überall

Ein Kürzel, das eine neue Nachricht öffnet, während du in einer anderen App bist. Es ist aus, bis du es einschaltest, und die Taste wählst du selbst: Öffne die **Optionen der Desktop-App**, schalte **Neue Nachricht aus jeder App beginnen** ein und klicke auf **Kürzel aufnehmen**. Postern schlägt `Alt+Umschalt+M` vor. Es lehnt Tasten ab, die du zum Tippen brauchst, etwa `Strg+Alt` mit einem Buchstaben. Nutzt schon eine andere App deine Wahl, sagt das das Optionsfenster.

### Optionen der Desktop-App

Einstellungen, die zu diesem Computer gehören und nicht zu deinem Konto. Öffne **Optionen der Desktop-App …** im Menü **Datei**, im Tray-Menü oder unter **Einstellungen → Benachrichtigungen** in der App.

| Bereich | Option | Was sie tut |
|---|---|---|
| Neue Nachricht von überall | Neue Nachricht aus jeder App beginnen, Kürzel | Siehe [oben](#neue-nachricht-von-überall). |
| Im Hintergrund | Symbol von Postern neben der Uhr anzeigen | Das Tray-Symbol mit der Zahl der ungelesenen Mails und **Neue Nachricht**. Manche Linux-Desktops haben keinen Platz dafür. |
| | Weiterlaufen, wenn das Fenster geschlossen ist | Schließt du das Fenster, bleibt Postern im Tray, sodass neue Mails weiter gemeldet werden. Braucht das Tray-Symbol. |
| | Postern beim Anmelden öffnen | Unter Linux nicht verfügbar: Füge Postern selbst zu den Startprogrammen deines Desktops hinzu. |
| Schreiben | Rechtschreibung beim Tippen prüfen | Wähle jede Sprache, in der du schreibst. |
| E-Mail-Links | Standard-Mail-App | Lässt Postern `mailto:`-Links öffnen. Siehe [Systemintegration](#systemintegration). |
| Mails auf diesem Computer | Eine Zeile pro Hub | Die Größe der für jeden Hub gespeicherten Mails, „wird gerade verwendet" oder „wird nicht verwendet", und **Entfernen …** für eine Kopie, die nicht verwendet wird. |
| Info | Version, Updates, Logs | **Nach Updates suchen …**, **Automatisch nach Updates suchen**, **Beta-Versionen erhalten** und **Log-Ordner öffnen**. |

### Systemintegration

- **Benachrichtigungen.** Eine native Benachrichtigung pro neuer Mail, wann immer Postern nicht das Fenster ist, in dem du arbeitest, auch wenn sein Fenster hinter einer anderen App sichtbar ist. Ein Klick darauf holt Postern in den Vordergrund und öffnet die Unterhaltung. **Einstellungen → Benachrichtigungen → Benachrichtigungen auf diesem Computer** und **Ton** schalten sie für diesen Computer ein und aus.
- **Badge für ungelesene Mails** auf dem Starter-Symbol, wo der Linux-Desktop das unterstützt.
- **Tray-Symbol** mit einem Punkt für ungelesene Mails. Sein Menü: **Neue Nachricht**, **Postern anzeigen**, **Optionen der Desktop-App …**, **Anderen Hub verwenden …**, **Postern beenden**.
- **Das Schließen des Hauptfensters lässt Postern weiterlaufen,** damit Benachrichtigungen weiter ankommen. Es bleibt im Tray und sagt das beim ersten Mal. Ohne Tray-Symbol (ausgeschaltet oder ein Desktop ohne eines) beendet das Schließen des Fensters die App.
- **Standard-Mail-App.** Wähle **Standard-Mail-App** im Menü (mit einem Häkchen, wenn Postern der Standard ist), in den Optionen der Desktop-App oder unter **Einstellungen → Benachrichtigungen**. Danach öffnen `mailto:`-Links eine neue Nachricht in Postern. Das gilt sofort. Lehnt das System es ab, sagt Postern das, und du stellst es in den eigenen Einstellungen des Systems ein.
  - Ein Mail-Link, auf den du klickst, während du nicht angemeldet bist, holt Postern in den Vordergrund und öffnet die Nachricht, sobald du verbunden bist.
- **Downloads.** Anhänge werden direkt in deinem Ordner „Downloads" gespeichert, nie über eine vorhandene Datei (ein zweites `report.pdf` wird zu `report (2).pdf`). Das Starter-Symbol zeigt den Fortschritt, wo der Desktop das unterstützt, und eine Benachrichtigung zeigt die Datei in ihrem Ordner, wenn du darauf klickst. PDF-Anhänge öffnen sich in einer Vorschau in der App.
- **Mehrere Fenster.** **Datei → Neues Fenster** öffnet ein weiteres Fenster auf derselben Seite. Fenstergrößen und -positionen werden gemerkt, und offene Fenster kommen beim nächsten Start zurück.
- **Links** in Mails öffnen sich in deinem Standardbrowser. Nur `http`-, `https`- und `mailto`-Links werden je an das System übergeben, und nur die Seiten deines Hubs laden in der App. Rechtsklick auf eine Adresse bietet **Neue Nachricht an …** oder **E-Mail-Adresse kopieren**.
- **Rechtsklick** bietet außerdem **Bild kopieren** und **Bild speichern unter …** bei Bildern, die üblichen Textbefehle und **Sprachen für die Rechtschreibung** in Textfeldern.

### Updates

Das `.deb` und das AppImage von der Download-Seite aktualisieren sich selbst. Postern sucht 15 Sekunden nach dem Start und alle 30 Minuten nach Updates, lädt eine neue Version im Hintergrund herunter und prüft ihre Signatur:

- **AppImage:** Das neue AppImage ersetzt die alte Datei. Es startet mit **Für Update neu starten** oder beim nächsten Öffnen von Postern.
- **`.deb`:** **Für Update neu starten** installiert das neue Paket. Dein System fragt nach deinem Passwort, danach startet Postern erneut.

**Für Update neu starten auf** *Version* erscheint im Menü **Hilfe** und in einer Benachrichtigung, wenn ein Update bereit ist. **Automatisch nach Updates suchen** und **Beta-Versionen erhalten** stehen im Bereich Info der Optionen der Desktop-App. Wenn du die App mit `POSTERN_DISABLE_UPDATES=1` startest, sind die automatischen Prüfungen ebenfalls aus. Siehe [Updates](../updates.md).

Diese Kopien aktualisieren sich nicht selbst, und der Bereich Info der Optionen der Desktop-App sagt, warum:

| Kopie | Sagt |
|---|---|
| Eine auf anderem Weg installierte oder aus dem Quellcode gebaute Kopie | Diese Kopie wurde nicht aus dem AppImage oder .deb von Postern installiert und aktualisiert sich deshalb nicht selbst. |
| Mit `POSTERN_DISABLE_UPDATES=1` gestartet | Automatische Updates sind auf diesem Computer ausgeschaltet. |
| Entwicklungskopien (`pnpm --filter @postern/desktop dev`) | Das ist eine Entwicklungskopie. |

**Nach Updates suchen …** (**Hilfe** und Optionen der Desktop-App) funktioniert in jeder Kopie: Kann sie sich nicht selbst aktualisieren, weist sie dich auf eine neuere Version hin und bietet **Download-Seite öffnen** an.

### Kein Server? Einen Hub auf diesem Computer starten

Das `.deb` und das AppImage enthalten einen Hub, ebenso jeder Build aus dem Quellcode, der mit `bundle-hub` gemacht wurde. Sie zeigen unten auf dem Verbinden-Bildschirm **Kein Server? Einen Hub auf diesem Computer starten**. Die App startet dann einen Hub im Hintergrund und verbindet sich mit ihm. Bei der ersten Nutzung führst du die Einrichtung des Hubs im App-Fenster aus, wie auf einem Server.

- Der Hub lauscht nur auf `127.0.0.1`, an einem freien Port, den die App wählt (und über Starts hinweg behält, damit du angemeldet bleibst). Die App öffnet ihn als `http://localhost:<port>`, wo Passkeys funktionieren. Andere Geräte können ihn nicht erreichen.
- Die App zeigt die Web-App des Hubs, dieser Hub führt also eine vollständige Kopie deiner Mails.
- Er läuft, solange die App läuft, und stoppt, wenn du sie beendest. Mails werden synchronisiert, und zeitgesteuerte Sendungen, Zurückstellen und Regeln laufen nur, solange Postern geöffnet ist. Der Hub stoppt auch, wenn die App abgeschossen wird oder abstürzt: Die App hält eine Pipe zu ihm, und der Hub läuft mit `POSTERN_EXIT_ON_STDIN_CLOSE=1`, wodurch er stoppt, sobald die Pipe schließt.
- Stoppt er unerwartet, startet die App ihn neu (nach 1, 2, dann 3 Sekunden), deine Fenster bleiben, wie sie sind, mit „Dein Hub auf diesem Computer startet neu …" darüber. Nach drei Stopps in Folge sagt das Fenster das, und **Erneut versuchen** startet ihn noch einmal.
- Seine Daten und sein Schlüssel liegen im Datenordner der App: `hub-data/` und `hub-key/hub.key`. Sein Log ist `logs/hub.log`.

Das ist ein guter Weg, Postern auszuprobieren oder auf einem Computer zu nutzen. Handys können sich nicht damit verbinden. Willst du andere Geräte, wechsle auf einen Server: [Sichere](../admin/backups.md) die Daten und den Schlüssel, stelle sie auf dem Server wieder her und verbinde die App mit der Adresse des Servers.

#### Hub-Befehle gegen den eingebauten Hub ausführen

Die App hat kein Menü für Hub-Befehle wie `doctor` oder `backup`, aber das mitgelieferte Programm ist das normale `postern-hub` und akzeptiert jeden [Befehl](../reference/cli.md). Richte es mit `--data-dir` und `--key-file` auf die Ordner der App. Beende Postern zuerst für `restore` und `rotate-key`. Aus dem `.deb`:

```sh
APP=/opt/Postern/resources/hub/hub
DATA="$HOME/.config/Postern"
"$APP" doctor --data-dir "$DATA/hub-data" --key-file "$DATA/hub-key/hub.key"
"$APP" backup --data-dir "$DATA/hub-data" --key-file "$DATA/hub-key/hub.key" --out "$HOME/postern-backup"
```

Ein AppImage hält das Programm im Image: Führe das AppImage mit `--appimage-extract` aus, um es zu entpacken, und nutze dann `squashfs-root/resources/hub/hub`.

`doctor` warnt, dass `POSTERN_PUBLIC_URL` nicht gesetzt ist. Das ist beim eingebauten Hub erwartbar.

### Datenordner und Logs

Der Datenordner ist `~/.config/Postern`. Vor der Umbenennung in Postern installierte Kopien nutzen weiter ihren alten Ordner `MailClient`, bis ein Ordner `Postern` existiert.

| Inhalt | Was |
|---|---|
| `desktop.json` | Die Hub-Adresse, zuletzt verwendete Hubs, Fensterpositionen und deine Optionen der Desktop-App. |
| `hub-tokens.json` | Die Anmeldung dieses Computers bei jedem Hub, verschlüsselt mit dem Linux-Schlüsselbund. Ohne Schlüsselbund wird die Anmeldung nicht gespeichert, und du meldest dich nach jedem Neustart erneut an; der Verbinden-Bildschirm sagt das. |
| `engine/<host>-<hash>/` | Die auf diesem Computer gespeicherten Mails, ein Ordner pro Hub. Entferne eine Kopie in den Optionen der Desktop-App oder mit dem **×** auf dem Verbinden-Bildschirm, nicht von Hand. |
| `hub-data/`, `hub-key/hub.key` | Die Daten und der Hauptschlüssel des eingebauten Hubs, falls du ihn nutzt. |
| `logs/desktop.log` | Die App selbst: Fenster, Anmeldung, Updates. |
| `logs/mail.log` | Das Holen und Senden der auf diesem Computer gespeicherten Mails. |
| `logs/hub.log` | Der eingebaute Hub, falls du ihn nutzt. |

**Hilfe → Log-Ordner öffnen** öffnet `logs`, ebenso die Schaltflächen **Log-Ordner öffnen** auf Bildschirmen, die ein Problem melden, und in den Optionen der Desktop-App. Jedes Log beginnt eine neue Datei, sobald es 10 MB erreicht, und eine ältere Datei bleibt erhalten. Postern entfernt Anmeldegeheimnisse aus `desktop.log` und `mail.log`, bevor eine Zeile geschrieben wird.

### Abmelden

Das Abmelden (**Einstellungen → Konto → Abmelden …**) oder das Abmelden unter **Einstellungen → Geräte** auf einem anderen Gerät beendet die Sitzung dieses Computers und löscht die für diesen Hub darauf gespeicherten Mails. Der Verbinden-Bildschirm sagt dann „Von … abgemeldet" oder, wenn dein Hub die Sitzung beendet hat, „Du wurdest von … abgemeldet". Kann die App ihre gespeicherte Anmeldung nicht lesen (zum Beispiel, weil der Schlüsselbund gesperrt oder zurückgesetzt wurde), sagt sie „Deine gespeicherte Anmeldung konnte nicht gelesen werden" und bittet dich, dich erneut anzumelden.

### Deinstallieren

1. Entferne jeden Hub mit dem **×** unter **Zuletzt verwendet** auf dem Verbinden-Bildschirm. Das meldet den Computer beim Hub ab und löscht die dafür gespeicherten Mails. Überspringst du das, bleibt das Gerät unter **Einstellungen → Geräte** auf dem Hub stehen, wo du es stattdessen abmelden kannst.
2. Entferne die App: `sudo apt remove postern` für das `.deb` oder lösche das AppImage.
3. Das Deinstallieren lässt den Datenordner stehen. Lösche ihn selbst (siehe [Datenordner und Logs](#datenordner-und-logs)), um alles zu entfernen, einschließlich der Daten und des Schlüssels des eingebauten Hubs. Sichere sie vorher, falls du diesen Hub noch brauchst.

### Entwicklerwerkzeuge

Entwicklungskopien haben **Darstellung → Entwicklerwerkzeuge ein-/ausblenden** und einen Eintrag zum Neuladen. Starte in einem paketierten Build die App mit `POSTERN_DEVTOOLS=1`, um dieselben Einträge zu bekommen, zum Beispiel:

```sh
POSTERN_DEVTOOLS=1 /opt/Postern/postern
```

## Die Desktop-App bauen

Du musst nichts bauen, um Postern zu nutzen: Die Downloads oben sind die veröffentlichten Apps. Um selbst eine zu bauen:

- **Linux-App:** siehe [Aus dem Quellcode bauen und entwickeln](../development.md#desktop-app). Eine selbst gebaute Kopie aktualisiert sich nicht selbst.
- **Mac-App:** Xcode 16, XcodeGen, Go und gomobile. Die Schritte stehen in [apps/mac/README.md](../../../apps/mac/README.md).
- **Windows-App:** das .NET-10-SDK unter Windows und Go für die Mail-Engine. Die Schritte stehen in [apps/windows/README.md](../../../apps/windows/README.md).
