---
description: Die Postern-App für Android, wie du sie aus dem Quellcode baust, was Benachrichtigungen brauchen (Firebase Cloud Messaging), UnifiedPush und Androids Regeln für unverschlüsselte Hubs.
sidebar: Android-App
---

# Android-App

Postern für Android ist **experimentell**. Es ist eine eigene App (Expo, in `apps/mobile`), nicht die native [iOS-App](ios.md), und auf einem echten Handy hat sie noch niemand getestet. Wenn du sie ausprobierst, [melde bitte, was geht und was nicht](https://github.com/TheOriUHD/postern/issues). Diese Seite behandelt, was unter Android anders ist: wie du die App baust, was Benachrichtigungen brauchen und Androids Regeln für Hubs ohne HTTPS. App-Sperre, Wischaktionen und die Offline-Nutzung funktionieren weitgehend wie auf der iOS-Seite beschrieben.

## Status

Es gibt kein Android-Release und keinen Play-Store-Eintrag: Du baust die App aus dem Quellcode. Das offizielle Push-Relay erreicht Android nicht, deshalb brauchen Benachrichtigungen ein eigenes Relay (siehe unten). Die Mail-Engine in der App ist für Android eingerichtet (`build-engine.sh android`), wurde aber noch nicht durchgängig unter Android getestet, ebenso wenig Push. Fehlt die Engine oder startet sie nicht, lädt die App die Mails über deinen Hub und sagt das unter **Einstellungen → Info**.

## Mit deinem Hub verbinden

Der erste Bildschirm hat **QR-Code scannen** (siehe [Ein Gerät verbinden](pairing.md)),
**Hub-Adresse eingeben** und **Demo ausprobieren**. Bei **Hub-Adresse eingeben** tippst du die
Adresse ein, dann **Fortfahren** und **Mit Browser anmelden** und erlaubst die App auf der Seite
deines Hubs.

## Die App bauen

### Was du brauchst

- **Git**, **Node.js 24** oder neuer mit **pnpm 11** (`corepack enable`) und **Go 1.27** oder neuer.
- **Android Studio** oder die Android-Befehlszeilentools, mit dem **Android SDK** (Plattform `android-24` oder neuer) und dem **NDK** (r26 oder neuer).
- **JDK 17**.
- **gomobile**, das die Mail-Engine als Android-Bibliothek baut.

### Bauen und starten

Setze `ANDROID_HOME` auf das SDK und `ANDROID_NDK_HOME` auf das NDK. Die Pfade unten sind die Standardpfade von Android Studio unter macOS; unter Linux liegt das SDK meist in `~/Android/Sdk`.

```sh
export ANDROID_HOME="$HOME/Library/Android/sdk"
export ANDROID_NDK_HOME="$ANDROID_HOME/ndk/<version>"
git clone https://github.com/TheOriUHD/postern.git
cd postern
corepack enable
pnpm install
go install golang.org/x/mobile/cmd/gomobile@latest golang.org/x/mobile/cmd/gobind@latest
export PATH="$(go env GOPATH)/bin:$PATH"
gomobile init
apps/mobile/scripts/build-engine.sh android
pnpm --filter @postern/mobile android
```

| Befehl | Was er tut |
|---|---|
| `apps/mobile/scripts/build-engine.sh android` | Baut die Mail-Engine mit gomobile nach `apps/mobile/modules/mail-engine/android/libs/engine.aar`. `ANDROID_API` legt die minimale API-Stufe fest (Standard `24`). `all` baut iOS und Android. |
| `pnpm --filter @postern/mobile android` | Führt `expo run:android` aus: erzeugt das Android-Projekt in `apps/mobile/android/`, baut einen Debug-Build und installiert ihn auf dem laufenden Emulator oder dem angeschlossenen Handy. |

> **Prüfen:** Die App öffnet sich mit **QR-Code scannen**, **Hub-Adresse eingeben** und **Demo ausprobieren**.

> **Hat es nicht geklappt?** „Android build needs ANDROID_HOME and ANDROID_NDK_HOME" bedeutet, dass eine der beiden Variablen nicht gesetzt ist. „gomobile not found" bedeutet, dass `gomobile` nicht in deinem `PATH` liegt.

Ein Debug-Build lädt seinen Code vom Entwicklungsserver auf deinem Computer (`pnpm --filter @postern/mobile start`) und erlaubt unverschlüsseltes HTTP zu jeder Adresse. Für einen Build, der eigenständig läuft, baust du die Release-Variante:

```sh
cd apps/mobile
npx expo run:android --variant release
```

Das von Expo erzeugte Projekt signiert ihn mit einem Debug-Schlüssel, solange du in `apps/mobile/android/app/build.gradle` keinen eigenen Signaturschlüssel einrichtest. Das reicht, um ihn auf deinem eigenen Handy zu installieren.

## Benachrichtigungen: Was ein Build braucht (FCM)

Android-Benachrichtigungen laufen über Firebase Cloud Messaging (FCM). Das Repository enthält keine Firebase-Konfiguration. Ein Build direkt daraus bekommt kein Push-Token, und das Einschalten der Benachrichtigungen in der App schlägt mit einem Fehler fehl. So baust du die App mit Push:

1. Erstelle in der [Firebase-Konsole](https://console.firebase.google.com/) ein Projekt oder nimm das, das dein Relay verwendet (es muss dasselbe Projekt sein). Füge eine Android-App mit dem Paketnamen `app.postern` hinzu (`expo.android.package` in `apps/mobile/app.json`; nimm deinen eigenen, falls du ihn geändert hast).
2. Lade `google-services.json` für diese App herunter und lege sie unter `apps/mobile/google-services.json` ab. Die Datei identifiziert dein Firebase-Projekt. Lass sie in einem öffentlichen Fork weg, wenn du die Projekt-ID privat halten willst.
3. Füge in `apps/mobile/app.json` unter `expo.android` den Eintrag `"googleServicesFile": "./google-services.json"` hinzu.
4. Erzeuge das Projekt neu und baue:

   ```sh
   cd apps/mobile
   npx expo prebuild --platform android --clean
   npx expo run:android --variant release
   ```

5. Gib deinem [Push-Relay](../relay.md) einen Dienstkonto-Schlüssel desselben Firebase-Projekts (`FCM_CREDENTIALS_FILE`, siehe [Ein eigenes Relay betreiben](../relay/run-your-own.md)) und richte deinen Hub mit `POSTERN_RELAY_URL` auf das Relay.
6. Teste es durchgängig: Melde dich auf dem Handy an, schalte **Einstellungen → Benachrichtigungen → Dieses Gerät → Benachrichtigungen** ein, schick dir selbst eine Nachricht und prüfe, ob die Benachrichtigung ankommt, solange die App im Hintergrund ist und auch nachdem du sie weggewischt hast.

> **Prüfen:** Die Benachrichtigung kommt innerhalb weniger Sekunden an, und **Einstellungen → Geräte** in der Web-App zeigt für das Handy „Benachrichtigungen an".

> **Hat es nicht geklappt?** „Dein Hub ist noch nicht für den Versand von Benachrichtigungen eingerichtet" bedeutet, dass der Hub kein `POSTERN_RELAY_URL` hat. Meldet das Relay Fehler für das Handy, unterscheidet sich sein Firebase-Projekt von dem in `google-services.json`.

Benachrichtigungen nutzen den Kanal **Neue Mail** (hohe Wichtigkeit, auf dem Sperrbildschirm privat).

> [!NOTE]
> Android-Benachrichtigungen haben keine Schaltflächen **Archivieren** und **Als gelesen markieren**. Das Relay sendet eine Benachrichtigungsnachricht, die Android im Hintergrund selbst anzeigt, und solche Benachrichtigungen können die Schaltflächen der App nicht tragen.

> [!NOTE]
> Expo Go unter Android kann keine Benachrichtigungen empfangen. Nimm einen Build, der mit `expo run:android` entstanden ist.

## Ohne Google-Dienste (UnifiedPush)

Der Hub kann direkt an einen [UnifiedPush](https://unifiedpush.org/)-Endpunkt senden, zum Beispiel an einen ntfy-Server, ohne das Relay und ohne Google. Die Android-App registriert so einen Endpunkt noch nicht: Das braucht ein natives UnifiedPush-Modul, das die App nicht hat. Bis dahin bekommt ein Handy ohne Google-Dienste keine Benachrichtigungen, während die App geschlossen ist. Es holt alles nach, sobald du die App öffnest.

## Unverschlüsselte (HTTP-)Hubs

Es gelten zwei Regeln, die der App und die von Android.

**Die App** verbindet sich nur dann ohne Nachfrage über unverschlüsseltes HTTP, wenn der Hub auf dem Handy oder im lokalen Netzwerk liegt: `localhost`, private Adressen (10.x, 172.16 bis 31.x, 192.168.x, 100.64 bis 127.x), Namen, die auf `.local`, `.lan`, `.home.arpa` oder `.internal` enden, und Namen aus einem einzigen Wort. Jede andere HTTP-Adresse zeigt zuerst **Dieser Hub ist nicht verschlüsselt**, und ein Kopplungscode zeigt immer an, mit welchem Hub er sich verbindet, bevor etwas gesendet wird.

**Android** (Release-Builds) erlaubt unverschlüsseltes HTTP nur zu den Namen und Adressen in der Netzwerksicherheitskonfiguration der App, die `apps/mobile/plugins/withLocalCleartextOnly.js` schreibt:

| Über HTTP erlaubt | |
|---|---|
| Namen | `localhost` und alles, was auf `.local`, `.lan`, `.home.arpa` oder `.internal` endet |
| Adressen | `127.0.0.1` und die Host-Adressen des Emulators `10.0.2.2` und `10.0.3.2` |

Android kann keine IP-Adressbereiche erlauben. Ein Hub, den du über HTTP mit einer LAN-IP-Adresse wie `http://192.168.1.20:8080` oder mit einem Ein-Wort-Namen erreichst, wird in Release-Builds blockiert. Gib dem Hub HTTPS (siehe [HTTPS](../reach/https.md)) oder erreiche ihn über einen Namen wie `hub.lan` oder `hub.local`. Debug-Builds erlauben unverschlüsseltes HTTP überall.

## App-Sperre

**Einstellungen → Dieses Handy → App-Sperre** fragt beim Öffnen von Postern nach deinem Fingerabdruck, deinem Gesicht oder der Bildschirmsperre (PIN, Muster oder Passwort). Sie verhält sich wie unter iOS: siehe [App-Sperre](ios.md#app-sperre).

## Handy verloren

Melde es auf einem anderen Gerät unter **Einstellungen → Geräte** ab. Siehe [Verlorenes oder gestohlenes Gerät](pairing.md#verlorenes-oder-gestohlenes-gerät).
