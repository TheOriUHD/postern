---
description: Die Postern-App für iPhone, iPad und Apple Watch aus dem App Store, Verbinden, Mitteilungen über das offizielle Relay, App-Sperre, Wischaktionen, was iOS im Hintergrund pausiert, und wie du die App selbst mit Xcode baust.
sidebar: iOS-App
---

# iOS-App

Postern für iPhone und iPad ist für schnelles Sortieren mit einer Hand gemacht: Wischaktionen, schnelle Antworten, eine eigene Kopie deiner Mails und eine optionale App-Sperre. Diese Seite behandelt, wie du die App bekommst, wie du sie verbindest, Mitteilungen und das Verhalten im Hintergrund.

Wie die Desktop-Apps führt die iOS-App die Mail-Engine in der App aus („direkter Modus", siehe [Apps](../apps.md#direkter-modus-und-über-deinen-hub)): Sie verbindet sich direkt mit deinen Anbietern und funktioniert weiter, wenn dein Hub ausfällt.

## Die App holen

Installiere Postern [aus dem App Store](https://apps.apple.com/app/id6843372124). Die App ist kostenlos und braucht iOS oder iPadOS 26 oder neuer. Die [Apple-Watch-App](#apple-watch) kommt mit und braucht watchOS 11 oder neuer. Der App Store hält die Apps aktuell.

Für Mitteilungen bei geschlossener App braucht dein Hub ein Push-Relay. Die App-Store-App funktioniert mit dem offiziellen: Wer deinen Hub betreibt, setzt `POSTERN_RELAY_URL=https://relay.posternmail.app` (siehe [So funktioniert Push](../relay.md)). Mach danach mit [Mit deinem Hub verbinden](#mit-deinem-hub-verbinden) weiter.

## Die App bauen

Du brauchst das nicht, um Postern zu benutzen. Baue die App nur selbst, wenn du an ihr arbeiten oder einen eigenen Build ausführen willst. Ein eigener Build kann das offizielle Relay nicht nutzen (siehe [Push-Mitteilungen für deinen eigenen Build](#push-mitteilungen-für-deinen-eigenen-build)) und aktualisiert sich nicht selbst.

### Was du brauchst

- Einen Mac mit **Xcode 26** oder neuer.
- **Git**, **Go 1.27** oder neuer und **XcodeGen** (`brew install xcodegen`).
- **gomobile**, das die Mail-Engine als iOS-Framework baut.
- Für dein eigenes iPhone oder iPad: eine kostenpflichtige Mitgliedschaft im **Apple Developer
  Program**, weil die App Fähigkeiten wie Push-Mitteilungen verlangt. Der Simulator braucht keinen
  Account.

### Bauen und starten

Die App ist natives SwiftUI und liegt in `apps/ios`. Baue zuerst die Mail-Engine; ohne sie lässt
sich das Projekt nicht bauen.

```sh
git clone https://github.com/TheOriUHD/postern.git
cd postern
go install golang.org/x/mobile/cmd/gomobile@latest golang.org/x/mobile/cmd/gobind@latest
export PATH="$(go env GOPATH)/bin:$PATH"
gomobile init
apps/mobile/scripts/build-engine.sh ios
cd apps/ios
xcodegen
open Postern.xcodeproj
```

| Befehl | Was er tut |
|---|---|
| `apps/mobile/scripts/build-engine.sh ios` | Baut die Mail-Engine mit gomobile nach `apps/mobile/modules/mail-engine/ios/Engine.xcframework` (Gerät und Simulator). |
| `xcodegen` | Schreibt `Postern.xcodeproj` aus `apps/ios/project.yml`. |

Wähle in Xcode das Schema **Postern** und einen Simulator, dann **Run**.

> **Prüfen:** Der Simulator öffnet Postern mit **QR-Code scannen** und **Demo ausprobieren**.

> **Hat es nicht geklappt?** `build-engine.sh` bricht mit „gomobile not found" ab, wenn `gomobile`
> nicht in deinem `PATH` liegt: Führe die Zeile mit `export PATH` noch einmal aus. Nach einer
> Änderung an `project.yml` führst du `xcodegen` erneut aus.

### Auf dein iPhone oder iPad installieren

1. Verbinde das Gerät und schalte darauf den **Entwicklermodus** ein (**Einstellungen →
   Datenschutz & Sicherheit → Entwicklermodus**), falls iOS danach fragt.
2. Setze in `apps/ios/project.yml` `DEVELOPMENT_TEAM` auf dein Team. Ist die Bundle-ID
   `app.postern` für dich nicht verfügbar, ersetze sie (und die App-Gruppe `group.app.postern`)
   überall in der Datei durch deine eigene.
3. Führe `xcodegen` erneut aus, wähle in Xcode dein Gerät und dann **Run**.

### Push-Mitteilungen für deinen eigenen Build

Apple liefert Push-Mitteilungen nur an Apps, die von dem Team signiert wurden, dessen Schlüssel sie gesendet hat. Ein selbst signierter Build braucht deshalb ein [Push-Relay](../relay.md) mit einem APNs-Schlüssel aus deinem eigenen Apple-Developer-Account und deiner Bundle-ID als Topic (`APNS_TOPIC`). Aus Xcode gestartete Builds bekommen Entwicklungs-Push-Tokens, deshalb braucht dieses Relay auch `APNS_SANDBOX=true`. Siehe [Ein eigenes Relay betreiben](../relay/run-your-own.md).

Ohne funktionierendes Relay läuft die App trotzdem; du bekommst nur keine Mitteilungen, während sie geschlossen ist.

## Mit deinem Hub verbinden

Der erste Bildschirm, **Willkommen bei Postern**, bietet diese Wege hinein.

| Schaltfläche | Was passiert |
|---|---|
| **Weiter mit Postern+** | Meldet dich im Browser bei einem Hub an (oder registriert dich), den [wir für dich betreiben](https://posternmail.app/plus/). |
| **Eigenen Hub verwenden** | Öffnet das Feld **Hub-Adresse**. Gib die Adresse ein, zum Beispiel `mail.example.com`, und tippe auf **Anmelden**. |
| **QR-Code scannen** | Scanne den Code aus **Einstellungen → Geräte → Gerät verbinden** auf einem Gerät, das schon angemeldet ist, oder in der Web-App. Am schnellsten. Siehe [Ein Gerät verbinden](pairing.md). |
| **Demo ausprobieren** | Beispiel-Postfächer auf dem Handy. Es wird nichts gesendet. |

Mit deinem eigenen Hub:

1. Die App prüft die Adresse. Ist der Hub noch nicht eingerichtet, sagt sie das und bietet an, ihn
   im Browser zu öffnen.
2. Die Anmeldeseite deines Hubs öffnet sich in einem sicheren Browser-Fenster. Melde dich mit
   einem Passkey, deinem Passwort (und dem Zwei-Schritt-Code) oder per Single Sign-on an.
3. Tippe auf **Erlauben und App öffnen**. Das Fenster schließt sich, und die App richtet deine
   Mails ein.

Die App sieht dein Passwort nie: Sie erhält eine Sitzung über einen Einmalcode, der mit PKCE
geschützt ist.

Ein Hub hinter Cloudflare Access funktioniert: Das Browser-Fenster fragt zuerst nach deiner
E-Mail-Adresse (Cloudflares Code) und zeigt dann die Seite deines Hubs. Wenn du den QR-Code aus
der Web-App scannst, entfällt der E-Mail-Schritt.

### Unverschlüsselte (HTTP-)Hubs

**Eine eingetippte Hub-Adresse** muss HTTPS verwenden. Unverschlüsseltes HTTP wird nur für
`localhost` und Namen auf `.localhost`, `.test` oder `.local` angenommen.

**Ein QR-Code oder Kopplungscode** kann auch einen HTTP-Hub in deinem eigenen Netzwerk nennen:
eine private IP-Adresse (10.x, 172.16 bis 31.x, 192.168.x, 100.64 bis 127.x) oder einen
Ein-Wort-Namen. Die App zeigt vor dem Verbinden die Adresse und „Nicht verschlüsselt (HTTP)".
iOS selbst lehnt unverschlüsseltes HTTP zu anderen Namen ab, auch zu `.lan`; solche Hubs brauchen
HTTPS. Siehe [HTTPS](../reach/https.md).

## Woher deine Mails kommen

**Einstellungen → Info** zeigt unter **Deine Mails**, ob Mails **Auf diesem Gerät** (direkter
Modus) oder **über deinen Hub** geladen werden, und sagt, wenn dein Hub **nicht erreichbar** ist.
Dort stehen auch Name, Adresse und Version deines Hubs sowie Version und Verbindungsstatus der
App, was hilft, wenn du jemanden um Hilfe bittest. Solange der Hub weg ist, zeigt die Mailliste
eine kleine Anzeige **Hub offline**.

## Mitteilungen

Schalte sie unter **Einstellungen → Mitteilungen → Mitteilungen auf diesem Gerät** ein und
erlaube sie, wenn iOS fragt. Im selben Bildschirm stehen **Ton**, **Mitteilen bei** (**Alle neuen
E-Mails**, **Nur VIPs**, **Nur Personen**, **Aus**), **Absender und Betreff anzeigen**,
**Ruhezeiten** und eine Wahl je Postfach. Hast du die Erlaubnis verweigert, steht das dort, und
von dort kommst du in die Mitteilungseinstellungen von iOS.

- Neue Mails erscheinen als Nachricht des Absenders, mit dem Bild des Absenders, dem Betreff und
  den ersten Worten.
- Ist **Absender und Betreff anzeigen** aus, laufen Absender und Betreff nicht über das Relay und
  Apple, und in der Mitteilung steht nur „Neue Mail". Siehe
  [Was das Relay sieht](../relay/what-it-sees.md).
- Halte eine Mitteilung gedrückt, um zu **archivieren**, **als gelesen zu markieren** oder zu
  **antworten**. Das geht, ohne die App zu öffnen, nach Face ID, Touch ID oder deinem Code.
- Wenn du Mails anderswo liest oder archivierst, verschwinden ihre Mitteilungen und die Zahl am
  App-Symbol ändert sich, auch bei geschlossener App.
- Diese Einstellungen gelten für alle deine Geräte, außer **Ton** und ob dieses iPhone
  Mitteilungen bekommt. Siehe [Mitteilungen](../using/notifications.md).

## App-Sperre

**Einstellungen → App-Sperre** fragt beim Öffnen von Postern nach Face ID, Touch ID oder deinem Code. Sie ist eine Einstellung pro Gerät und standardmäßig aus.

- Die Sperre verdeckt die App, bevor Mails zu sehen sind, und auch im App-Umschalter. Auf dem iPad
  verdeckt sie jedes Postern-Fenster, auch eines, das während der Sperre geöffnet wird.
- **Sperren** legt fest, wann sie nach dem Verlassen wieder sperrt: sofort, nach 1 (Standard), 5
  oder 15 Minuten oder nach einer Stunde.
- Tippe nach einer abgebrochenen Abfrage auf **Entsperren**. Erkennt dich Face ID oder Touch ID nicht, bietet iOS deinen Code an; schlägt das Entsperren fehl, steht dort „Das hat nicht geklappt. Versuche es noch einmal."
- Entfernst du den Gerätecode, schaltet sich die App-Sperre selbst aus: Ohne Code ließe sie sich nie wieder entsperren.
- Eine Anfrage, ein neues Gerät zu verbinden, wartet, bis du die App entsperrst.

## Ordner unter Postfächer

Tippe auf die Regler neben **Konten**, direkt über deinen Postfächern, um deren Ordner zu ordnen:
Der Stern legt einen Ordner zu den **Favoriten**, das Auge blendet ihn aus oder ein, und **Neuer
Ordner** fügt einen hinzu. Das Häkchen an derselben Stelle beendet das Bearbeiten. Der Pfeil am
Ende eines Ordners zeigt oder verbirgt die Ordner darin.

## Wischaktionen

Wische eine Unterhaltung in einer Liste, um darauf zu reagieren. Ein ganzer Wisch führt die Aktion aus. Wähle die Aktionen unter **Einstellungen → Wischaktionen**, für **Nach rechts wischen** und **Nach links wischen**:

| Auswahl | Standard |
|---|---|
| Archivieren | Nach links wischen |
| Papierkorb | |
| Als gelesen oder ungelesen markieren | Nach rechts wischen |
| Markieren | |
| Zurückstellen | |
| Nichts | |

Die Auswahl gilt für Postern auf all deinen Geräten.

## Knöpfe unter einer Nachricht

Auf dem iPhone, und auf dem iPad in einem schmalen Fenster, stehen Archivieren, Papierkorb,
Bewegen, Zurückstellen und Antworten unter der geöffneten Nachricht. Wie sie aussehen, wählst du
unter **Einstellungen → Darstellung → Knöpfe unter einer Nachricht**:

- **Antworten einzeln** (Standard): vier Knöpfe auf einer Leiste, Antworten daneben.
- **Eine Leiste**: alle fünf auf einer Leiste.
- **Einzeln**: ein Kreis für jeden Knopf.

Die Wahl gilt für dieses Gerät. In einem breiten Fenster stehen die Knöpfe oben.

## Offline und im Hintergrund

Im direkten Modus liest, durchsucht, sendet und ordnet die App Mails ohne deinen Hub und synchronisiert die Änderungen, sobald er wieder da ist. Siehe [Arbeiten offline](offline.md).

iOS pausiert Apps kurz nachdem du sie verlassen hast. Solange Postern pausiert ist:

- Es hält keine Verbindung zu deinen Anbietern oder deinem Hub. Kommt ein Push über neue Mail an,
  weckt iOS die App kurz, damit sie die Mail holt.
- Mitteilungen über neue Mails kommen von deinem Hub über das Push-Relay. Dein Hub überwacht deine Posteingänge ständig, deshalb kommen sie innerhalb von Sekunden an. Die Vorschau (Absender, Betreff, erste Zeilen) ist für dein Handy verschlüsselt: Das Relay und Apple sehen nur „Neue Mail", und das Handy öffnet sie, bevor es die Mitteilung anzeigt.
- Zeitgesteuertes Senden, Zurückstellen, Nachfassen und Regeln führt dein Hub aus, nicht das Handy.
- Mails, die du offline schreibst, warten im Postausgang des Handys, bis du die App wieder öffnest.

Öffnest du die App, holt sie sofort auf. Die App nutzt die Hintergrundaktualisierung von iOS nicht, deshalb erscheint ohne Push-Relay nichts Neues, bis du sie öffnest.

## Rund ums System

| | |
|---|---|
| Widgets | **Ungelesen**, **Posteingang** und **VIPs** auf Home-Bildschirm, Sperrbildschirm und in StandBy, dazu ein Steuerelement für eine neue Nachricht. |
| Sende-Countdown | Solange eine Nachricht noch wartet, auf dem Sperrbildschirm und in der Dynamic Island. Er verschwindet, sobald die Zeit vorbei ist. |
| Teilen-Menü, Siri, Kurzbefehle, Spotlight | Text, Links und Dateien in eine neue Nachricht teilen und Mails vom System aus finden und bearbeiten. |
| iPad | Nachrichten und Entwürfe lassen sich in eigenen Fenstern öffnen, mit Tastenkürzeln und Befehlspalette. Auf breiten Bildschirmen (auch beim aufgeklappten iPhone Duo) stehen die Aktionen einer Unterhaltung in der oberen Leiste, auf schmalen unten. |

## Apple Watch

Postern auf der Apple Watch zeigt deinen Posteingang am Handgelenk. Auf der Watch kannst du eine Unterhaltung lesen, per Diktat oder mit einer Schnellantwort antworten und archivieren, in den Papierkorb legen, markieren oder zurückstellen. Sie wird mit der iPhone-App installiert und setzt voraus, dass das iPhone bei deinem Hub angemeldet ist (nicht in der Demo).

Zum Verbinden tippst du auf der Watch auf **Verbinden** und bestätigst auf dem iPhone. Du kannst auch auf dem Handy **Einstellungen → Apple Watch → Apple Watch verbinden** öffnen. Die Watch bekommt eine eigene Anmeldung bei deinem Hub, die unter **Einstellungen → Geräte** als „Apple Watch" neben deinem Handy steht.

Diese Anmeldung ist eingeschränkt:
- Sie erhält nie deine Postfach-Passwörter.
- Meldest du das Handy ab, wird auch die Watch abgemeldet.
- Bei Hubs ohne Begleitgeräte (ohne die Fähigkeit `companionDevices`) koppelt das Handy die Watch. Sie erscheint dann als „iPhone oder iPad"-Gerät mit dem Namen „Apple Watch", und du meldest sie einzeln ab.

Kann die Watch deinen Hub nicht erreichen, läuft sie über dein iPhone.

## Handy verloren

Melde es auf einem anderen Gerät unter **Einstellungen → Geräte** ab. Siehe [Verlorenes oder gestohlenes Gerät](pairing.md#verlorenes-oder-gestohlenes-gerät).
