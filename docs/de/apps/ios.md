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

- Einen Mac mit **Xcode** (aus dem App Store) und seinen Befehlszeilentools.
- **Git**, **Node.js 24** oder neuer mit **pnpm 11** (`corepack enable`) und **Go 1.27** oder neuer.
- **gomobile**, das die Mail-Engine als iOS-Framework baut.
- Für dein eigenes iPhone oder iPad: eine **Apple-Account**-Anmeldung in Xcode. Ein kostenloser Account kann die App zum Testen auf deinen eigenen Geräten installieren; Apple begrenzt solche Installationen auf 7 Tage, danach baust und installierst du erneut. Push-Mitteilungen brauchen eine kostenpflichtige Mitgliedschaft im **Apple Developer Program**.

### Bauen und starten

```sh
git clone https://github.com/TheOriUHD/postern.git
cd postern
corepack enable
pnpm install
go install golang.org/x/mobile/cmd/gomobile@latest golang.org/x/mobile/cmd/gobind@latest
export PATH="$(go env GOPATH)/bin:$PATH"
gomobile init
apps/mobile/scripts/build-engine.sh
pnpm --filter @postern/mobile ios
```

| Befehl | Was er tut |
|---|---|
| `apps/mobile/scripts/build-engine.sh` | Baut die Mail-Engine mit gomobile nach `apps/mobile/modules/mail-engine/ios/Engine.xcframework` (Gerät und Simulator). `IOS_MIN` legt die minimale iOS-Version des Frameworks fest (Standard `15.1`). |
| `pnpm --filter @postern/mobile ios` | Führt `expo run:ios` aus: erzeugt das Xcode-Projekt in `apps/mobile/ios/`, installiert die nativen Abhängigkeiten, baut die App und startet sie im iOS-Simulator. |

> [!IMPORTANT]
> Ohne `build-engine.sh` lässt sich die App trotzdem bauen, aber ohne Mail-Engine. Sie lädt dann alle Mails über deinen Hub, und **Einstellungen → Info** sagt „Diese Version der App lädt Mails über deinen Hub."

> **Prüfen:** Der Simulator öffnet Postern mit **QR-Code scannen**, **Hub-Adresse eingeben** und **Demo ausprobieren**.

> **Hat es nicht geklappt?** `build-engine.sh` bricht mit „gomobile not found" ab, wenn `gomobile` nicht in deinem `PATH` liegt: Führe die Zeile mit `export PATH` noch einmal aus. Baue die native App (`pnpm --filter @postern/mobile ios`) nach jedem Lauf von `build-engine.sh` neu.

### Auf dein iPhone oder iPad installieren

1. Verbinde das Gerät per Kabel und schalte darauf den **Entwicklermodus** ein (**Einstellungen → Datenschutz & Sicherheit → Entwicklermodus**), falls iOS danach fragt.
2. Öffne `apps/mobile/ios/Postern.xcworkspace` in Xcode. Wähle unter **Signing & Capabilities** dein Team für beide Targets, **Postern** und **PosternNotificationService**.
3. Sagt Xcode, dass die Bundle-ID `app.postern` für dein Team nicht verfügbar ist, setze deine eigene in `apps/mobile/app.json` (`expo.ios.bundleIdentifier`, zum Beispiel `com.example.postern`) und erzeuge das Projekt neu:

   ```sh
   cd apps/mobile
   npx expo prebuild --platform ios --clean
   ```

4. Baue einen Release-Build auf das Gerät:

   ```sh
   cd apps/mobile
   npx expo run:ios --device --configuration Release
   ```

   Wähle dein Gerät aus der Liste.

> **Prüfen:** Postern startet auf dem Gerät.

> **Hat es nicht geklappt?** Öffne auf dem Gerät **Einstellungen → Allgemein → VPN & Geräteverwaltung**, vertraue deinem Entwicklerzertifikat und starte die App dann noch einmal.

> [!NOTE]
> Ein Debug-Build (ohne `--configuration Release`) lädt seinen Code vom Entwicklungsserver auf deinem Mac (`pnpm --filter @postern/mobile start`) und funktioniert nicht, wenn du dich davon entfernst.

### Push-Mitteilungen für deinen eigenen Build

Apple liefert Push-Mitteilungen nur an Apps, die von dem Team signiert wurden, dessen Schlüssel sie gesendet hat. Ein selbst signierter Build braucht deshalb ein [Push-Relay](../relay.md) mit einem APNs-Schlüssel aus deinem eigenen Apple-Developer-Account und deiner Bundle-ID als Topic (`APNS_TOPIC`). Aus Xcode gestartete Builds bekommen Entwicklungs-Push-Tokens, deshalb braucht dieses Relay auch `APNS_SANDBOX=true`. Siehe [Ein eigenes Relay betreiben](../relay/run-your-own.md).

Ohne funktionierendes Relay läuft die App trotzdem; du bekommst nur keine Mitteilungen, während sie geschlossen ist.

## Mit deinem Hub verbinden

Der erste Bildschirm bietet drei Wege hinein.

| Schaltfläche | Was passiert |
|---|---|
| **QR-Code scannen** | Scanne den Code aus **Einstellungen → Geräte → Gerät verbinden** auf einem Gerät, das schon angemeldet ist, oder in der Web-App. Am schnellsten. Siehe [Ein Gerät verbinden](pairing.md). |
| **Hub-Adresse eingeben** | Gib die Adresse ein, zum Beispiel `mail.example.com` oder `192.168.1.20:8080`, tippe auf **Fortfahren** und dann auf **Mit Browser anmelden**. |
| **Demo ausprobieren** | Beispiel-Postfächer auf dem Handy. Es wird nichts gesendet. |

Mit **Hub-Adresse eingeben**:

1. Die App prüft die Adresse. Sie zeigt Name und Version des Hubs und bei einer unverschlüsselten HTTP-Adresse „Nicht verschlüsselt (HTTP)".
2. **Mit Browser anmelden** öffnet die Anmeldeseite deines Hubs in einem sicheren Browser-Fenster. Melde dich mit einem Passkey, deinem Passwort (und dem Zwei-Schritt-Code) oder per Single Sign-on an.
3. Tippe auf **Erlauben und App öffnen**. Das Fenster schließt sich, und die App sagt „Deine Postfächer werden eingerichtet … Beim ersten Mal kann das bis zu einer halben Minute dauern."

Die App sieht dein Passwort nie: Sie erhält eine Sitzung über einen Einmalcode, der mit PKCE geschützt ist. Wurde der Hub noch nicht eingerichtet, sagt die App das und bietet **Einrichtung im Browser öffnen** an.

Ein Hub hinter Cloudflare Access funktioniert: Das Browser-Fenster fragt zuerst nach deiner E-Mail-Adresse (Cloudflares Code) und zeigt dann die Seite deines Hubs. Wenn du den QR-Code aus der Web-App scannst, entfällt der E-Mail-Schritt.

### Unverschlüsselte (HTTP-)Hubs

Die App verbindet sich nur dann ohne Nachfrage über unverschlüsseltes HTTP, wenn der Hub auf dem Gerät oder im lokalen Netzwerk liegt: `localhost`, private Adressen (10.x, 172.16 bis 31.x, 192.168.x, 100.64 bis 127.x), Namen, die auf `.local`, `.lan`, `.home.arpa` oder `.internal` enden, und Namen aus einem einzigen Wort. Jede andere HTTP-Adresse zeigt **Dieser Hub ist nicht verschlüsselt** und braucht **Ohne Verschlüsselung verbinden**.

iOS selbst erlaubt unverschlüsseltes HTTP nur zu Adressen im lokalen Netzwerk (IP-Adressen, Ein-Wort-Namen und `.local`-Namen). Ein Hub, den du über HTTP mit einem anderen Namen erreichst, braucht HTTPS. Siehe [HTTPS](../reach/https.md).

## Woher deine Mails kommen

**Einstellungen → Info** zeigt unter **Deine Mails**:

| Zeile | Werte |
|---|---|
| Mails werden geladen | **Auf diesem iPhone** (direkter Modus) oder **Über deinen Hub** |
| Dein Hub | **Verbunden**, **3 Änderungen werden gesendet …** oder **Nicht erreichbar** (mit der Zahl der wartenden Änderungen) |
| Zuletzt mit deinem Hub abgeglichen | Wann das Handy zuletzt mit dem Hub synchronisiert hat |

Konnte die Engine nicht starten, nutzt die App die Kopie deines Hubs, zeigt „Mails von deinem Hub" an und bietet **Mails erneut auf diesem iPhone laden** an. Sie versucht es außerdem von selbst, sobald du sie öffnest. Der Abschnitt **Details** darunter listet die App-Version, die Hub-Version und den Verbindungsstatus auf, was hilft, wenn du jemanden um Hilfe bittest.

## Mitteilungen

Schalte sie unter **Einstellungen → Mitteilungen → Dieses Gerät → Mitteilungen** ein und erlaube sie, wenn iOS fragt.

| Meldung | Bedeutung |
|---|---|
| Dein Hub ist noch nicht für den Versand von Mitteilungen eingerichtet. Wer ihn betreibt, kann das in den Einstellungen des Hubs einschalten. | Der Hub hat kein Push-Relay (`POSTERN_RELAY_URL` ist leer). Für die App-Store-App setzt du es auf `https://relay.posternmail.app`. |
| Mitteilungen sind für Postern in der Einstellungen-App ausgeschaltet. | Du hast die Berechtigung verweigert. **Einstellungen öffnen** führt dorthin. |
| Mitteilungen werden eingeschaltet, sobald dein Hub erreichbar ist. | Der Hub ist nicht erreichbar; die App registriert sich später. |

- Neue Mails erscheinen als Nachricht des Absenders, mit dem Bild des Absenders, dem Betreff und den ersten Worten.
- **Vorschau auf dem Handy anzeigen** (im selben Bildschirm, für alle Geräte synchronisiert) legt fest, ob Absender und Betreff über das Relay und Apple laufen. Ist die Option aus, steht in der Mitteilung nur „Neue Mail". Siehe [Was das Relay sieht](../relay/what-it-sees.md).
- Die Schaltflächen **Archivieren** und **Als gelesen markieren** erscheinen, wenn du eine Mitteilung gedrückt hältst. Sie laufen im Hintergrund, ohne die App zu öffnen.
- Wenn du Mails anderswo liest oder archivierst, verschwinden ihre Mitteilungen bei der nächsten Synchronisierung der App. Sobald im Posteingang nichts Ungelesenes mehr ist, verschwinden alle Mail-Mitteilungen.
- **Benachrichtige mich über** (**Alle neuen Mails**, **Nur VIPs**, **Nichts**) und **Ruhezeiten** gelten für alle deine Geräte. Siehe [Mitteilungen](../using/notifications.md).

## App-Sperre

**Einstellungen → Dieses iPhone → App-Sperre** fragt beim Öffnen von Postern nach Face ID, Touch ID oder deinem Code. Sie ist eine Einstellung pro Gerät und standardmäßig aus.

- Die Sperre verdeckt die App, bevor Mails zu sehen sind, und auch im App-Umschalter.
- Sie sperrt erneut, wenn die App länger als eine Minute im Hintergrund war.
- Tippe nach einer abgebrochenen Abfrage auf **Entsperren**. Erkennt dich Face ID oder Touch ID nicht, bietet iOS deinen Code an; schlägt das Entsperren fehl, steht dort „Das hat nicht geklappt. Versuche es noch einmal."
- Entfernst du den Gerätecode, schaltet sich die App-Sperre selbst aus: Ohne Code ließe sie sich nie wieder entsperren.
- Eine Anfrage, ein neues Gerät zu verbinden, wartet, bis du die App entsperrst.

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

## Offline und im Hintergrund

Im direkten Modus liest, durchsucht, sendet und ordnet die App Mails ohne deinen Hub und synchronisiert die Änderungen, sobald er wieder da ist. Siehe [Arbeiten offline](offline.md).

iOS pausiert Apps kurz nachdem du sie verlassen hast. Solange Postern pausiert ist:

- Es holt keine Mails und hält keine Verbindung zu deinen Anbietern oder deinem Hub.
- Mitteilungen über neue Mails kommen von deinem Hub über das Push-Relay. Dein Hub überwacht deine Posteingänge ständig, deshalb kommen sie innerhalb von Sekunden an. Die Vorschau (Absender, Betreff, erste Zeilen) ist für dein Handy verschlüsselt: Das Relay und Apple sehen nur „Neue Mail", und das Handy öffnet sie, bevor es die Mitteilung anzeigt.
- Zeitgesteuertes Senden, Zurückstellen, Nachfassen und Regeln führt dein Hub aus, nicht das Handy.
- Mails, die du offline schreibst, warten im Postausgang des Handys, bis du die App wieder öffnest.

Öffnest du die App, holt sie sofort auf. Die App nutzt die Hintergrundaktualisierung von iOS nicht, deshalb erscheint ohne Push-Relay nichts Neues, bis du sie öffnest.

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
