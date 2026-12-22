---
description: Die Postern-Apps (Web, Mac, Windows, Linux, iPhone und iPad, Apple Watch, Android), wo du sie bekommst, wie sie an deine Mails kommen, was jede braucht und wie Hub und Apps zusammenpassen.
sidebar: Übersicht
---

# Apps

Postern gibt es als Web-App, als Desktop-Apps für Mac, Windows und Linux, als App für iPhone und iPad mit einer Apple-Watch-App und als experimentelle Android-App. Diese Seite erklärt, wie sie sich unterscheiden, was jede braucht und welche Einstellungen nur für ein einzelnes Gerät gelten.
Jede App meldet sich an deinem Hub an und zeigt dieselben Postfächer, Einstellungen, Regeln, Entwürfe und denselben Status pro Nachricht (Zurückstellen, Anheften, Stummschalten, Nachfassen).

| App | Seite | So bekommst du sie |
|---|---|---|
| Web | [Web-App](apps/web.md) | Im Hub eingebaut: Öffne die Adresse deines Hubs im Browser. |
| Mac | [Desktop-Apps](apps/desktop.md#mac) | [Lade](https://posternmail.app/download/) das Disk-Image herunter. Native App, signiert und notarisiert, ab macOS 15. Aktualisiert sich selbst. |
| Windows | [Desktop-Apps](apps/desktop.md#windows) | [Lade](https://posternmail.app/download/) das Installationsprogramm herunter (x64 oder ARM64). Native App; das Installationsprogramm ist noch nicht code-signiert. Aktualisiert sich selbst. |
| Linux | [Desktop-Apps](apps/desktop.md#linux) | [Lade](https://posternmail.app/download/) das `.deb` oder das AppImage herunter (x86-64 oder ARM64). Aktualisiert sich selbst. |
| iPhone, iPad, Apple Watch | [iOS-App](apps/ios.md) | [Im App Store](https://apps.apple.com/app/id6843372124). Die Watch-App kommt mit der iPhone-App. |
| Android | [Android-App](apps/android.md) | Experimentell und auf keinem echten Handy getestet. Baue sie aus dem Quellcode. |

Zwei weitere Seiten behandeln, was alle Apps gemeinsam haben: das [Verbinden eines Geräts](apps/pairing.md) mit einem QR-Code oder einem kurzen Code und das [Arbeiten offline](apps/offline.md).

Die Links **Noch keine App?** im Verbinden-Bildschirm der Web-App öffnen die [Download-Seite](https://posternmail.app/download/).

## Direkter Modus und über deinen Hub

Eine App bekommt deine Mails auf einem von zwei Wegen.

**Direkter Modus** (die App nennt ihn „auf diesem Computer" oder „auf diesem Handy"). Die App führt dieselbe Mail-Engine aus wie der Hub, direkt in der App. Nach der Anmeldung holt sie deine Postfach-Zugangsdaten einmal vom Hub, speichert sie verschlüsselt auf dem Gerät, verbindet sich direkt mit Gmail, Outlook, iCloud oder deinem IMAP- oder JMAP-Server und führt eine eigene Kopie deiner Mails. Der Hub hält alles andere synchron: dein Konto, Postfach-Einstellungen, Spaces, Tags, Regeln, Vorlagen, Entwürfe, Einstellungen und den Status pro Nachricht. Weil das Gerät eine eigene Kopie und eine eigene Verbindung zu deinen Anbietern hat, funktioniert es weiter, wenn der Hub ausfällt. Siehe [Arbeiten offline](apps/offline.md).

**Über deinen Hub.** Die App fragt den Hub nach allem, und der Hub holt die Mails. So arbeitet die Web-App immer, denn ein Browser kann nicht mit Mailservern sprechen. Solange du die Web-App oder die Apple-Watch-App benutzt, führt der Hub eine vollständige Kopie deiner Mails (siehe [Die Mail-Kopie auf dem Hub](apps/web.md#die-mail-kopie-auf-dem-hub)).

| App | Direkter Modus | Über deinen Hub |
|---|---|---|
| Web | Nie | Immer |
| Mac, Windows | Immer | Nie |
| Linux | Standard, wenn der Build die Mail-Engine enthält | Wenn du **Keine Mails auf diesem Computer speichern** ankreuzt oder der Build keine Engine hat |
| iOS, Android | Standard, wenn der Build die Mail-Engine enthält | Wenn die Engine fehlt oder nicht starten konnte; die App sagt das und versucht es erneut |

Der Hub protokolliert jedes Mal, wenn ein Gerät deine Postfach-Zugangsdaten abruft oder aktualisiert. Du findest die Einträge unter **Einstellungen → Sicherheit** als „Postfach-Zugangsdaten an eines deiner Geräte gesendet".

## Was jede App braucht

| App | Braucht |
|---|---|
| Web | Einen Hub, den der Browser erreichen kann. Passkeys, Web Push und das Installieren der App brauchen HTTPS (oder `localhost`). Siehe [HTTPS](reach/https.md). |
| Mac, Windows, Linux | Einen Hub, den der Computer bei der ersten Anmeldung erreichen kann. Danach nur für das, was unter [Was ohne den Hub funktioniert](apps/offline.md#was-ohne-den-hub-funktioniert) steht. Unter Linux geht auch gar kein Hub: Die App kann einen für dich starten (siehe [Einen Hub auf diesem Computer starten](apps/desktop.md#kein-server-einen-hub-auf-diesem-computer-starten)). |
| iOS | Einen Hub, den das iPhone bei der ersten Anmeldung erreichen kann, und ein [Push-Relay](relay.md) für Mitteilungen, während die App geschlossen ist: Das offizielle, `https://relay.posternmail.app`, funktioniert für die App-Store-App. |
| Android | Einen Hub, den das Handy bei der ersten Anmeldung erreichen kann, das Android SDK und NDK zum Bauen der App und ein Push-Relay mit eingerichtetem Firebase für Benachrichtigungen. |

Deine Postfach-Zugangsdaten fügst du einmal in einer beliebigen App (oder der Web-App) hinzu, und sie erreichen über den Hub jedes andere Gerät. Du musst Postfächer nicht pro Gerät hinzufügen.

## Vergleich

| | Web | Desktop | iOS | Android |
|---|---|---|---|---|
| Plattformen | Ein aktueller Desktop- oder Mobil-Browser | macOS 15+ (Apple Silicon und Intel), Windows 10 1809+ und 11 (x64 und ARM64), Linux (x86-64 und ARM64) | iPhone und iPad (iOS 26+), Apple Watch (watchOS 11+) | Android-Handys und -Tablets |
| Woher die Mails kommen | Dein Hub | Direkt von den Anbietern | Direkt von den Anbietern | Direkt von den Anbietern |
| Kopie deiner Mails auf dem Gerät | Was der Browser schon geladen hat (IndexedDB) | Vollständige Kopie | Vollständige Kopie | Vollständige Kopie |
| Benachrichtigungen über neue Mails | Web Push, auch bei geschlossenem Tab (braucht HTTPS) | Native Benachrichtigungen, solange die App läuft | Push über das Relay (APNs; das offizielle Relay funktioniert) | Push über das Relay (FCM; braucht ein eigenes Relay und eine Firebase-Einrichtung) |
| Funktioniert ohne den Hub | Nein: zeigt nur, was schon geladen ist | Ja, nach der ersten Anmeldung | Ja, nach der ersten Anmeldung | Ja, nach der ersten Anmeldung (unter Android noch nicht getestet) |
| App-Sperre | Nein | Mac (Touch ID oder Passwort), Windows (Windows Hello) | Face ID, Touch ID oder Code | Fingerabdruck, Gesicht oder Geräte-PIN |
| So bekommst du sie | Von deinem Hub ausgeliefert | [Download-Seite](https://posternmail.app/download/) | [App Store](https://apps.apple.com/app/id6843372124) | [Aus dem Quellcode bauen](apps/android.md#die-app-bauen) |

## Versionskompatibilität

Hub und Apps einigen sich auf eine Zahl: die API-Version. Der Hub veröffentlicht sie unter `/api/v1/info` als `apiVersion` (derzeit `1`), neben seiner eigenen Version und einer Liste von Fähigkeiten.

- **Web-App.** Sie ist im Hub eingebaut und hat deshalb immer die Version des Hubs. Du musst nichts aufeinander abstimmen.
- **Linux-App.** Bevor sie sich anmeldet, liest sie `/api/v1/info`. Weicht die `apiVersion` des Hubs von der ab, die die App spricht, bricht sie mit **Dein Hub ist neuer als diese App** („Aktualisiere Postern auf diesem Computer und verbinde dich dann erneut") oder **Dein Hub ist zu alt für diese App** („Aktualisiere deinen Hub und verbinde dich dann erneut") ab. **Details** zeigt beide Zahlen.
- **Mac-, Windows-, iOS- und Android-Apps.** Sie prüfen, ob die Adresse wie ein Hub antwortet, vergleichen aber nicht die API-Version.
- **Innerhalb einer API-Version** listet der Hub optionale Funktionen als Fähigkeiten auf (zum Beispiel `passkeys`, `relayPush`, `rules`, `sendLater`). Apps blenden aus, was der Hub nicht anbietet. Eine App, die etwas neuer oder älter ist als der Hub, funktioniert also weiter.

Die Desktop- und Mobil-Apps bringen ihre eigene Kopie der Mail-Engine mit, gebaut aus demselben Quellcode wie der Hub. Halte Hub und Apps möglichst auf demselben Release: Der Hub und die Desktop-Apps [aktualisieren sich selbst](updates.md), und der App Store aktualisiert die Apps für iPhone, iPad und Watch. `postern-hub doctor` prüft außerdem, ob die öffentliche Adresse des Hubs mit der erwarteten API-Version antwortet (siehe [Doctor](admin/doctor.md)).

## Einstellungen pro Gerät

Die meisten Einstellungen werden mit all deinen Geräten synchronisiert. Diese gehören zu einem einzelnen Gerät. Ein neues Gerät startet mit den Standardwerten unten.

| Einstellung | Standard | Wo |
|---|---|---|
| Benachrichtigungen | An | Web und Desktop: **Einstellungen → Benachrichtigungen → Dieses Gerät** (auf Apple-Geräten **Mitteilungen**). Handys: **Einstellungen → Benachrichtigungen → Dieses Gerät** (auf dem iPhone **Mitteilungen**). |
| Ton | An | Am selben Ort wie die Benachrichtigungen. |
| App-Sperre (Face ID, Touch ID, Fingerabdruck oder Code) | Aus | iPhone und iPad: **Einstellungen → App-Sperre**. Android: **Einstellungen → Dieses Handy → App-Sperre**. Mac und Windows haben eigene Schalter in den Einstellungen. |

Die Desktop-Apps bringen eigene Einstellungen mit, die auf dem Computer liegen und nicht auf dem Hub: siehe [Desktop-Apps](apps/desktop.md) (unter Linux [Optionen der Desktop-App](apps/desktop.md#optionen-der-desktop-app)).

> [!NOTE]
> Der Hub speichert außerdem pro Gerät den Wert `cacheDays` (Standard 90) für ein „Offline-Fenster". Keine App nutzt ihn bisher: Ein Gerät im direkten Modus behält alle Mails, die es synchronisiert hat.

## Ein Gerät abmelden

**Einstellungen → Geräte** listet jedes Gerät auf, das bei deinem Konto angemeldet ist, mit Plattform, letzter Aktivität, letzter IP-Adresse und dem Hinweis, ob Benachrichtigungen an sind. **Abmelden…** beendet die Sitzung eines Geräts sofort. Sobald dieses Gerät den Hub das nächste Mal erreicht, löscht es die Mails und Postfach-Zugangsdaten, die es gespeichert hatte. Siehe [Verlorenes oder gestohlenes Gerät](apps/pairing.md#verlorenes-oder-gestohlenes-gerät).
