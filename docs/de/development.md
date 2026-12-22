---
description: Hub, Docker-Image, Linux-, Mac-, Windows- und Mobile-Apps sowie das Push-Relay aus dem Quellcode bauen, alles lokal ausführen, die Tests laufen lassen und die Konventionen des Projekts befolgen.
sidebar: Aus dem Quellcode bauen
---

# Aus dem Quellcode bauen und entwickeln

Diese Seite erklärt, wie du jeden Teil von Postern aus dem Quellcode baust und auf deinem eigenen
Computer ausführst, während du daran arbeitest. Zum Benutzen von Postern brauchst du sie nicht: Die
[Einrichtungsanleitung](setup.md) installiert einen veröffentlichten Hub, und die Apps kommen von
der [Download-Seite](https://posternmail.app/download/) und aus dem App Store. Ein Hub oder eine App,
die du selbst gebaut hast, aktualisiert sich nicht selbst.

Lies vor Änderungen am Code den Entwicklervertrag
[docs/dev/CONTRACT.md](../dev/CONTRACT.md). Er legt fest, wer welchen Teil besitzt, wie die
API-Konventionen aussehen und welche Sicherheitsregeln gelten.

## Voraussetzungen

| Werkzeug | Version | Wofür |
|---|---|---|
| Git | jede aktuelle | der Quellcode, Versionsnummern in Builds |
| Go | 1.27 oder neuer (`hub/go.mod`, `relay/go.mod`) | der Hub, das Relay, der Test-Mailserver, die Mobile-Engine |
| Node.js | 24 oder neuer (`engines` in `package.json`) | die Web-, Desktop- und Mobile-Apps |
| pnpm | 11 (`packageManager`: `pnpm@11.22.0`) | JavaScript-Pakete installieren und ausführen |
| Docker | jede aktuelle | nur für das Docker-Image |
| Xcode | 26 oder neuer | nur für die iPhone-, iPad-, Watch- und Mac-Apps und ihre Engines |
| .NET SDK | 10, unter Windows | nur für die Windows-App |
| Android SDK, NDK r26 oder neuer, JDK 17 | | nur für die Android-App und die Android-Engine |

`corepack enable` sorgt dafür, dass Node die pnpm-Version verwendet, die das Repository verlangt.
Installiere dann die JavaScript-Abhängigkeiten aus dem Wurzelverzeichnis des Repositorys:

```sh
git clone https://github.com/TheOriUHD/postern.git
cd postern
corepack enable
pnpm install
```

Go lädt seine Module beim ersten Build herunter.

## Aufbau des Repositorys

```text
postern/
├─ hub/                     Go module postern/hub: the Hub
│  ├─ cmd/hub/              the postern-hub program (serve and every CLI command)
│  ├─ cmd/devmail/          local test mail server (IMAP, SMTP, seeded accounts)
│  ├─ engine/               the in-app mail engine for iOS, Android and the Mac (built with gomobile)
│  └─ internal/
│     ├─ app/               wiring: builds and starts every part
│     ├─ config/            environment variables and flags
│     ├─ envx/              POSTERN_* names with the MC_* fallback
│     ├─ api/ httpx/        HTTP server, routing, errors, rate limits
│     ├─ edge/              access gateway headers (Cloudflare Access)
│     ├─ deps/ core/        shared interfaces between the parts
│     ├─ lifecycle/         start and stop order
│     ├─ store/             SQLite and migrations
│     ├─ vault/             encryption at rest and the key file
│     ├─ changelog/         per-user change feed for app sync
│     ├─ platform/          users, sign-in, devices, pairing, settings, admin, push, CLI, doctor
│     ├─ clientmode/        the device engine (direct mode) behind the desktop and mobile apps
│     ├─ mail/              sync, threads, search, commands; compose/ and automation/ (rules)
│     ├─ provider/          the interface every mail provider implements
│     ├─ providers/         IMAP and SMTP, Gmail API, Microsoft Graph, JMAP, autodiscovery
│     ├─ ids/ version/      ID helpers, version information
│     └─ webui/             the embedded web app (dist/ is filled by scripts/build-hub.sh)
├─ relay/                   Go module postern/relay: the push relay
├─ packages/
│  ├─ protocol/             @postern/protocol: the API contract in TypeScript
│  └─ core/                 @postern/core: API client, sync, stores, outbox for every app
├─ apps/
│  ├─ web/                  @postern/web: the React web app (built into the Hub)
│  ├─ desktop/              @postern/desktop: the Electron app, the Linux app
│  ├─ ios/                  the native iPhone and iPad app (SwiftUI, Xcode project from XcodeGen)
│  ├─ watch/                the Apple Watch app, shipped inside the iPhone app
│  ├─ shared/               Swift code and sounds the Apple apps share (widgets, share extension, intents)
│  ├─ plus/                 the account pages of the hosted service (Postern+)
│  ├─ mac/                  the native Mac app (SwiftUI, Xcode project from XcodeGen)
│  ├─ windows/              the native Windows app (WinUI 3, C#, .NET 10)
│  ├─ mobile/               @postern/mobile: the Expo app, used for Android (experimental)
│  └─ site/                 @postern/site: the website and these docs
├─ tests/e2e/               end-to-end tests against a real Hub and devmail
├─ deploy/                  Docker, Compose, systemd, Caddy, nginx, Traefik, cloudflared, Tailscale, install.sh
├─ scripts/build-hub.sh     builds the Hub binary
└─ docs/                    user docs; docs/dev/ holds the developer contract and design notes
```

`go.work` verbindet die Module `hub` und `relay`. Der pnpm-Workspace umfasst `apps/*` und
`packages/*` und nutzt ein hochgezogenes (hoisted) `node_modules`, weil React Native Pakete so am
zuverlässigsten findet. `tests/e2e` gehört nicht zum Workspace.

### Skripte im Wurzelverzeichnis

| Befehl | Was er ausführt |
|---|---|
| `pnpm dev:web` | `pnpm --filter @postern/web dev` |
| `pnpm build:web` | `pnpm --filter @postern/web build` |
| `pnpm build:hub` | `./scripts/build-hub.sh` |
| `pnpm typecheck` | `typecheck` in jedem Paket, das es hat |
| `pnpm test` | `test` in jedem Paket, das es hat |
| `pnpm lint` | `lint` in jedem Paket, das es hat |
| `pnpm test:core-e2e` | den End-to-End-Test des Kerns (`tests/e2e/core.e2e.test.ts`) |
| `pnpm release <version>` | ein Release, siehe [Releases](#releases) (braucht den Signaturschlüssel und die Build-Rechner) |
| `pnpm release:verify <feed>` | prüft einen Feed-Ordner oder den Live-Feed so, wie ein Client es tut |

## Lokal ausführen

Du brauchst drei Terminals: einen Test-Mailserver, den Hub und die Web-App mit Hot Reload. Führe
alle Befehle im Wurzelverzeichnis des Repositorys aus.

1. Starte den Test-Mailserver. Er hält alles im Arbeitsspeicher und braucht kein Docker.

   ```sh
   cd hub && go run ./cmd/devmail
   ```

2. Starte den Hub im Entwicklungsmodus, mit seinen Daten in `./data` im Wurzelverzeichnis des
   Repositorys.

   ```sh
   cd hub && POSTERN_DEV=1 go run ./cmd/hub --data-dir ../data
   ```

3. Starte die Web-App.

   ```sh
   pnpm --filter @postern/web dev
   ```

Öffne `http://localhost:5173`, durchlaufe den Einrichtungsassistenten und erstelle dein
Admin-Konto. Wenn der Assistent nach einem Einrichtungscode fragt, steht er im Log des Hubs; siehe
[Kommandozeile](reference/cli.md#setup-code).

Füge dann ein devmail-Konto als IMAP-Postfach hinzu:

| Feld | Wert |
|---|---|
| E-Mail | `you@work.test`, `you@personal.test` oder `you@side.test` |
| Passwort | `devpass` |
| IMAP-Server | `localhost`, Port `1143`, Sicherheit **Keine** |
| SMTP-Server | `localhost`, Port `1025`, Sicherheit **Keine** |

Mails, die du zwischen den drei Konten sendest, kommen bei den anderen an. Die Daten in `./data`
ignoriert Git. Stoppe den Hub und lösche den Ordner, um von vorn anzufangen.

### Was die einzelnen Teile tun

| Teil | Hört auf | Hinweise |
|---|---|---|
| devmail | IMAP `127.0.0.1:1143`, SMTP `127.0.0.1:1025`, Steuer-API `127.0.0.1:1080` | Klartext, kein TLS. Mach ihn nie öffentlich erreichbar. |
| Hub | `:8080` (alle Schnittstellen, der Standard von `POSTERN_LISTEN`) | Liefert die API und eine Platzhalterseite oder den eingebetteten Web-Build aus. |
| Vite-Entwicklungsserver | `localhost:5173` | Hot Reload. Leitet `/api` an den Hub weiter und behält den `Host`-Header, damit die Same-Origin-Prüfung des Hubs besteht. |

Der Vite-Server schickt `/api` an `POSTERN_HUB_URL` (das ältere `MC_HUB_URL` funktioniert auch),
standardmäßig `http://127.0.0.1:8080`. Setze die Variable, wenn dein Hub woanders läuft:

```sh
POSTERN_HUB_URL=http://192.168.1.20:8080 pnpm --filter @postern/web dev
```

`POSTERN_DEV=1` schaltet Debug-Logs ein und lockert Prüfungen, die lokal im Weg stehen, zum
Beispiel für private Adressen beim Bild-Proxy und bei der Autodiscovery. Setze es nie auf einem
echten Hub. Siehe [Entwicklungseinstellungen](configuration.md#entwicklungseinstellungen).

### devmail-Optionen

| Flag | Standard | Was es tut |
|---|---|---|
| `--imap ADDR` | `127.0.0.1:1143` | IMAP-Adresse zum Lauschen |
| `--smtp ADDR` | `127.0.0.1:1025` | SMTP-Adresse zum Lauschen |
| `--http ADDR` | `127.0.0.1:1080` | HTTP-Steuer-API; `-` schaltet sie ab |
| `--seed` | `true` | Füllt die Konten mit Beispielmails; `--seed=false` startet leer |
| `--per-account N` | etwa 150 | Nachrichten pro befülltem Konto (zum Beispiel 25000 für Performance-Arbeit) |
| `--days N` | 60 | Verteilt die Beispielmails auf so viele Tage |
| `--trickle DURATION` | aus | Liefert in diesem Abstand eine neue Nachricht an ein zufälliges Konto, zum Beispiel `45s` |
| `-v` | aus | Protokolliert Zustellungen und Protokollfehler |

### Web-App ohne Hub

Die Web-App hat einen Demo-Modus mit Beispieldaten und ohne Hub:

```sh
pnpm --filter @postern/web demo
```

Du kannst auch `?demo=1` (angemeldet), `?demo=login` oder `?demo=setup` an die URL des
Entwicklungsservers hängen. `?demo=0` schaltet den Modus wieder aus.

## Den Hub bauen

`scripts/build-hub.sh` baut die Web-App, kopiert sie in den Hub und baut eine statische
`postern-hub`-Binärdatei.

```sh
scripts/build-hub.sh
```

```text
build-hub: building web app (pnpm --filter @postern/web build)
build-hub: embedded web app → hub/internal/webui/dist
build-hub: go build linux/amd64 → /home/you/postern/hub/bin/postern-hub
/home/you/postern/hub/bin/postern-hub
build-hub: done (version 4391ff7-dirty)
```

Das Skript gibt den Pfad jeder Binärdatei auf der Standardausgabe aus und seinen Fortschritt auf
der Standardfehlerausgabe.

| Option | Standard | Was sie tut |
|---|---|---|
| `--target LIST`, `--targets LIST` | das System dieses Computers | Kompiliert für ein oder mehrere `os/arch`-Paare, durch Kommas getrennt, zum Beispiel `linux/amd64,linux/arm64` |
| `--out DIR` | `hub/bin` | Ausgabeordner. Ein relativer Pfad gilt ab dem Wurzelverzeichnis des Repositorys. |
| `--name NAME` | `postern-hub` | Basisname der Binärdatei |
| `--skip-web` | aus | Baut und kopiert die Web-App nicht; nimmt, was schon in `hub/internal/webui/dist` liegt |
| `--web-only` | aus | Baut nur die Web-App und kopiert sie in den Hub; baut keine Binärdatei |
| `--version V` | `git describe --tags --always --dirty` ohne führendes `v`, außerhalb von Git `0.0.0-dev` | Versionsangabe, die `postern-hub version` anzeigt |
| `-h`, `--help` | | Zeigt die Hilfe |

Jede Option funktioniert auch als `--option=value`. Die Umgebungsvariablen `COMMIT` und `DATE`
überschreiben den Commit-Hash und das Build-Datum, die in der Binärdatei stehen.

Namen der Ausgabe:

| Build | Ausgabe |
|---|---|
| Ohne `--target` | `hub/bin/postern-hub` (unter Windows `.exe`) |
| Mehrere Ziele | `hub/bin/postern-hub-<os>-<arch>`, zum Beispiel `hub/bin/postern-hub-linux-arm64` |
| Ein Ziel mit `--name` oder `--out` | `DIR/NAME`, zum Beispiel ergibt `--target darwin/arm64 --out apps/desktop/resources/hub --name hub` die Datei `apps/desktop/resources/hub/hub` |

Die Binärdatei entsteht mit `CGO_ENABLED=0`, `-trimpath` und `-ldflags "-s -w"`. Sie hat also keine
Systemabhängigkeiten, und du kannst sie auf jeden Rechner mit demselben System und derselben
Architektur kopieren. Die unterstützte Server-Plattform des Hubs ist Linux auf amd64 und arm64.
Builds für macOS und Windows gibt es für den eingebauten Hub der Desktop-App.

Beispiele:

```sh
scripts/build-hub.sh --target linux/amd64,linux/arm64
scripts/build-hub.sh --skip-web --target linux/arm64 --out dist --name postern-hub
scripts/build-hub.sh --web-only
```

Fehler:

| Meldung | Bedeutung |
|---|---|
| `build-hub: error: pnpm is required to build the web app (or pass --skip-web)` | Installiere pnpm (`corepack enable`) oder überspringe die Web-App. |
| `build-hub: error: go is required` | Installiere Go 1.27 oder neuer. |
| `build-hub: error: --skip-web and --web-only cannot be combined` | Nimm nur eine der beiden Optionen. |
| `build-hub: error: invalid target 'X' (expected os/arch, e.g. linux/amd64)` | Schreibe Ziele als `os/arch`. |
| `build-hub: error: unknown argument: X (see --help)` | Prüfe die Schreibweise. |
| `build-hub: warning: apps/web/dist/index.html not found after build; keeping the embedded placeholder` | Der Web-Build hat nichts erzeugt. Die Binärdatei zeigt statt der Web-App eine „Nicht gebaut“-Seite. |

> [!NOTE]
> Nur `hub/internal/webui/dist/.keep` ist in Git erfasst. Ein Hub, der allein mit `go build` oder
> mit `--skip-web` auf einem frischen Klon gebaut wurde, lässt sich zwar kompilieren, zeigt aber
> eine Platzhalterseite statt der Web-App. Die API funktioniert in beiden Fällen.

Um die Binärdatei auf einem Server zu installieren, folge der [Einrichtungsanleitung](setup.md).

## Docker-Image

Das Dockerfile unter `deploy/docker/Dockerfile` baut die Web-App und den Hub in getrennten Stufen
und braucht das ganze Repository als Build-Kontext. Führe es im Wurzelverzeichnis des Repositorys
aus:

```sh
docker build -f deploy/docker/Dockerfile -t ghcr.io/theoriuhd/postern-hub:local .
```

Setze `POSTERN_VERSION=local` in der `.env` des Compose-Projekts, um dieses Image statt des
veröffentlichten zu starten. Ein Hub mit dem Tag `local` aktualisiert sich nicht selbst. Die
veröffentlichten Images heißen `ghcr.io/theoriuhd/postern-hub` und
`ghcr.io/theoriuhd/postern-relay`. Das Release baut sie aus den GoReleaser-Binärdateien mit
`deploy/docker/Dockerfile.goreleaser`.

| Build-Argument | Standard | Was es tut |
|---|---|---|
| `VERSION` | `0.0.0-docker` | Versionsangabe in der Binärdatei |
| `COMMIT` | leer | Commit-Hash in der Binärdatei |
| `DATE` | leer | Build-Datum in der Binärdatei |
| `NODE_VERSION` | `22` | Node-Image für die Web-Stufe |
| `GO_VERSION` | `1.27` | Go-Image für die Hub-Stufe |
| `ALPINE_VERSION` | `3.22` | Basis des fertigen Images |

```sh
docker build -f deploy/docker/Dockerfile \
  --build-arg VERSION="$(git describe --tags --always --dirty)" \
  --build-arg COMMIT="$(git rev-parse HEAD)" \
  -t ghcr.io/theoriuhd/postern-hub:local .
```

Das fertige Image:

| Eigenschaft | Wert |
|---|---|
| Basis | Alpine (damit der Health-Check `wget` nutzen kann) |
| Benutzer | `10001:10001` |
| Programm | `postern-hub`, gestartet als `postern-hub serve` |
| Umgebung | `POSTERN_DATA_DIR=/data`, `POSTERN_KEY_FILE=/key/hub.key`, `POSTERN_LISTEN=:8080` |
| Volumes | `/data`, `/key` |
| Port | `8080` |
| Health-Check | `GET http://127.0.0.1:8080/api/v1/info` alle 30 Sekunden |

Starte es mit der Compose-Datei, wie die [Einrichtungsanleitung](setup.md) es beschreibt. Pfade und
Volumes stehen unter [Ports und Pfade](reference/ports-and-paths.md).

## Desktop-App

`apps/desktop` ist die Electron-App. Sie erscheint nur für Linux: Die Mac- und Windows-Apps sind die
nativen in `apps/mac` und `apps/windows`, jede mit eigener README
([apps/mac/README.md](../../apps/mac/README.md), [apps/windows/README.md](../../apps/windows/README.md))
zum Bauen, Testen und Paketieren. Starte die Electron-App im Entwicklungsmodus:

```sh
pnpm --filter @postern/desktop dev
```

`dev` bündelt die App mit esbuild im Watch-Modus und startet Electron neu, wenn sich der
Hauptprozess oder das Preload-Skript ändert. Lade das Fenster neu, um Änderungen an den Seiten zum
Verbinden und für den Offline-Modus zu sehen. Verbinde sie mit `http://localhost:8080` (dein Hub mit
dem eingebetteten Web-Build) oder mit `http://localhost:5173` für Hot Reload der Web-App.

In der Entwicklung hat das Menü **Ansicht** den Eintrag **Entwicklertools ein-/ausblenden**. In einem
paketierten Build startest du die App mit `POSTERN_DEVTOOLS=1`, um denselben Eintrag zu bekommen.

| Skript | Was es tut |
|---|---|
| `dev` | Entwicklungsmodus, siehe oben |
| `build` | Bündelt Main, Preload und die lokalen Seiten nach `dist/` |
| `start` | `build`, dann Electron starten |
| `typecheck` | `tsc --noEmit` |
| `test` | Unit-Tests (`node --test "test/*.test.mjs"`) |
| `smoke` | Startet mit einem Wegwerfprofil, prüft den Verbindungsbildschirm, startet einen Fake-Hub, verbindet, prüft die Desktop-Bridge und die Link-Richtlinie und beendet sich dann. Gibt bei Erfolg `SMOKE OK` aus. |
| `screenshot` | Wie `smoke`, und speichert `release/connect.png` |
| `e2e:direct` | End-to-End-Test des Direktmodus |
| `bundle-hub` | Baut den Hub für den eingebauten Hub der App, siehe unten |
| `dist` | Baut die Linux-Pakete mit electron-builder nach `release/` |
| `icons` | Erzeugt die App-, Tray- und Badge-Symbole aus den SVG-Quellen neu |

### Den Hub in die Desktop-App einbinden

Die Desktop-App kann auf demselben Computer einen Hub betreiben. `dist` baut diesen Hub nicht; führe
vorher `bundle-hub` aus:

```sh
scripts/build-hub.sh --web-only
pnpm --filter @postern/desktop bundle-hub
```

| Option | Was sie tut |
|---|---|
| keine | Baut für dieses System und beide Architekturen: Linux amd64 und arm64 (auf einem Mac oder unter Windows die Ziele dieses Systems, für die Entwicklung) |
| `--target os/arch` | Baut für die angegebenen Ziele (wiederhole sie oder trenne sie mit Kommas) |
| `--with-web` | Baut zuerst die Web-App, statt zu nehmen, was in `hub/internal/webui/dist` liegt |

Die Binärdateien landen in `apps/desktop/resources/hub/<mac|win|linux>-<x64|arm64>/hub` (unter
Windows `hub.exe`), wo electron-builder für jedes Paket die passende wählt.

### Die Linux-Pakete bauen

```sh
pnpm --filter @postern/desktop dist
pnpm --filter @postern/desktop dist -- --dir
```

Der erste Befehl baut das AppImage und das `.deb` für x64 und arm64. Der zweite baut nur eine
entpackte App, was zum Testen schneller geht. Weitere Argumente nach `--` gehen an electron-builder,
zum Beispiel `--x64` oder `--publish never`. Linux-Pakete tragen keine Code-Signatur. Die App
aktualisiert sich nur, wenn sie aus einem veröffentlichten AppImage oder `.deb` installiert wurde,
und sie prüft die Ed25519-Signatur jedes Updates.

Aufbau des Codes: `src/main` (Fenster, Navigationsrichtlinie, IPC, Tray, Menü, eingebauter Hub,
Updater), `src/preload` (die Bridge für Hub-Seiten und eine kleine API für die lokalen Seiten),
`src/renderer` (die Seiten zum Verbinden, für den Offline-Modus und **Desktop-App-Optionen**),
`packaging/` (Symbole für electron-builder).

## iPhone-, iPad- und Watch-App

Die native App liegt in `apps/ios` (SwiftUI). Sie teilt sich `PosternKit` mit der Mac-App, und ihre
`project.yml` baut auch die Watch-App in `apps/watch` (mit eigener
[README](../../apps/watch/README.md)). Du brauchst [XcodeGen](https://github.com/yonaskolb/XcodeGen)
und gomobile (wie unten installiert).

```sh
apps/mobile/scripts/build-engine.sh ios
cd apps/ios && xcodegen && open Postern.xcodeproj
```

## Mobile-App

Die Expo-App in `apps/mobile` wird nur noch für Android genutzt (experimentell); iPhone und iPad haben
die native App oben. Sie enthält eine Go-Mail-Engine für
den Direktmodus, gebaut mit gomobile. Baue die Engine einmal, und erneut, wenn sich Go-Code unter
`hub/` ändert:

```sh
go install golang.org/x/mobile/cmd/gomobile@latest golang.org/x/mobile/cmd/gobind@latest
gomobile init
apps/mobile/scripts/build-engine.sh
```

| Argument | Baut | Ausgabe (von Git ignoriert) |
|---|---|---|
| `ios` (Standard) | das iOS-Framework, für Geräte und den Simulator | `apps/mobile/modules/mail-engine/ios/Engine.xcframework` |
| `android` | die Android-Bibliothek | `apps/mobile/modules/mail-engine/android/libs/engine.aar` |
| `all` | beides | beides |

iOS braucht Xcode. Android braucht `ANDROID_HOME` (SDK mit Plattform 24 oder neuer),
`ANDROID_NDK_HOME` (NDK r26 oder neuer) und ein JDK 17. Das Skript ändert nie `hub/go.mod`; es
bindet aus einem Wegwerfmodul.

| Variable | Standard | Was sie tut |
|---|---|---|
| `BIND_DIR` | `apps/mobile/build/engine-bind` | Ordner für das Wegwerfmodul |
| `IOS_MIN` | `15.1` | Mindestversion von iOS |
| `ANDROID_API` | `24` | Mindest-API-Level von Android |
| `ENGINE_TAGS` | leer | Zusätzliche Go-Build-Tags |

Ohne die Engine lässt sich die App trotzdem bauen; die In-App-Engine ist dann nicht verfügbar, und
das Build-Log meldet `MailEngine: ios/Engine.xcframework not found`. Auch Expo Go kann die Engine
nicht laden.

Starte die App:

```sh
pnpm --filter @postern/mobile ios
pnpm --filter @postern/mobile android
pnpm --filter @postern/mobile start
```

`ios` und `android` bauen eine Entwicklungs-App und starten sie im Simulator oder Emulator. `start`
startet nur den Expo-Server. Weitere Skripte: `typecheck`, `lint`, `doctor` (`expo-doctor`) und
`generate:assets`.

Die App muss deinen Hub vom Simulator oder Handy aus erreichen. Nimm die LAN-Adresse deines
Computers, zum Beispiel `http://192.168.1.20:8080`. Der Standardwert `:8080` von `POSTERN_LISTEN`
lauscht schon auf allen Schnittstellen. Mit `POSTERN_DEV=1` akzeptiert der Hub für die
Browser-Anmeldung auch `exp://`-Weiterleitungsadressen.

## Push-Relay

Das Push-Relay ist ein eigenes Go-Modul in `relay/`.

```sh
cd relay && go run ./cmd/relay
```

Es lauscht auf `:8090` (`RELAY_LISTEN`) und legt seine Daten in `./relay-data` ab
(`RELAY_DATA_DIR`). Ohne Zugangsdaten für Apple (APNs) oder Google (FCM) nimmt es trotzdem
Registrierungen an, protokolliert `neither APNs nor FCM is configured: every push will fail with
platform_not_configured` und beantwortet jeden Push mit `platform_not_configured`. Richte einen
lokalen Hub darauf aus:

```sh
cd hub && POSTERN_DEV=1 POSTERN_RELAY_URL=http://localhost:8090 go run ./cmd/hub --data-dir ../data
```

Seine Befehle sind `serve` (der Standard), `check`, `hubs list`, `hubs disable ID`,
`hubs enable ID`, `hubs delete ID` und `version`. Baue sein Image aus dem Wurzelverzeichnis des
Repositorys:

```sh
docker build -f relay/Dockerfile -t postern-relay .
```

Alle Relay-Einstellungen stehen unter [Eigenes Relay betreiben](relay/run-your-own.md).

## Tests und Prüfungen

### Go

Führe diese Befehle in `hub/` oder `relay/` aus. Solange andere Bereiche gerade im Umbau sind,
teste nur die Pakete, die du geändert hast.

```sh
cd hub && go build ./... && go vet ./... && go test ./...
cd hub && go test ./internal/mail/...
cd relay && go vet ./... && go test ./...
go run golang.org/x/vuln/cmd/govulncheck@latest ./...
```

### TypeScript

```sh
pnpm typecheck
pnpm test
pnpm lint
```

`pnpm test` führt Vitest in `@postern/web` und `@postern/core` aus und `node --test` in
`@postern/desktop`.

### End-to-End-Tests

Die End-to-End-Tests in `tests/e2e` bauen und starten einen echten Hub und devmail und nutzen die
öffentliche API. Sie brauchen Go und Node 23 oder neuer (Node führt die TypeScript-Dateien direkt
aus).

```sh
cd tests/e2e && npm test
cd tests/e2e && npm run test:hub
pnpm test:core-e2e
```

| Skript | Testet |
|---|---|
| `test` | alles aus `hub`, `direct` und `offline` |
| `test:hub` | den Hub |
| `test:direct` | den Direktmodus mit einer Geräte-Engine |
| `test:offline` | Offline-Änderungen und ihre Synchronisierung |

### CI

`.github/workflows/ci.yml` läuft bei Pushes auf `main`, bei Pull Requests und auf Abruf:

| Job | Was er tut |
|---|---|
| Go (hub, relay) | `go vet`, `go test -race -count=1` und `govulncheck`, mit `GOWORK=off` |
| Go tests on arm64 (hub) | `go test -count=1` auf einem arm64-Runner |
| Build hub | `scripts/build-hub.sh --skip-web` für linux/amd64, linux/arm64, darwin/arm64, darwin/amd64 und windows/amd64 |
| TypeScript | `pnpm install --frozen-lockfile`, `pnpm typecheck`, `pnpm test`, `pnpm build:web` auf Node 24 |
| Desktop (Linux) | Typecheck, Test und Build der Electron-App |
| Shell scripts | `shellcheck` und `bash -n` |

### Releases

Releases entstehen mit `pnpm release <version>` (`scripts/release/`). Der Befehl baut jeden Teil
(den Hub und das Relay mit GoReleaser, die Images, die Linux-, Mac- und Windows-Apps), signiert jedes
Paket mit dem Ed25519-Update-Schlüssel von Postern, veröffentlicht den Update-Feed unter
`https://updates.posternmail.app`, schiebt die Images nach `ghcr.io/theoriuhd/postern-hub` und
`ghcr.io/theoriuhd/postern-relay` und erstellt das GitHub-Release mit denselben Dateien, ihren
`.sig`-Dateien und `checksums.txt`. Die Schritte stehen in
[docs/dev/RELEASING.md](../dev/RELEASING.md). Wie Clients Updates prüfen, steht unter
[Updates](updates.md). `.github/workflows/release.yml` ist ein manueller Ersatz für den Hub und die
Linux-App. Die iOS-App geht separat in den App Store.

## Konventionen

Die vollständigen Regeln stehen in [CONTRACT.md](../dev/CONTRACT.md). Die Kurzfassung:

- **Das Protokoll kommt zuerst.** `packages/protocol/src/index.ts` ist die Quelle der Wahrheit für
  die API. Ändere es zuerst, dann den Hub und die Apps.
- **JSON** nutzt camelCase. Arrays sind nie `null`; sende `[]`.
- **Go-Module.** Führe nie `go mod tidy` auf einem gemeinsamen Modul aus. Füge eine Abhängigkeit mit
  `go get module@version` hinzu.
- **Migrationen** nutzen den Nummernbereich deines Bereichs und werden nach dem Commit nie mehr
  geändert: Kern `0xxx`, Plattform `1xxx`, Mail-Kern `2000` bis `2499`, Compose `2500` bis `2999`,
  Geräte-Engine `3000` bis `3999`.
- **Geheimnisse.** Protokolliere nie Passwörter, Tokens, Schlüssel oder Nachrichteninhalte.
- **Daten anderer Nutzer.** Eine Anfrage nach etwas, das einem anderen Nutzer gehört, bekommt
  `not_found`, nie `forbidden`.
- **Namen.** Das Produkt hieß früher MailClient. Umgebungsvariablen akzeptieren als Fallback
  weiterhin ihre alten `MC_*`-Namen, und das alte Schema `mailclient://` funktioniert noch. Neuer
  Code nutzt `POSTERN_*` und `postern://`. Der Header `X-MC-Client` und das Cookie `mc_session`
  behalten ihre Namen.
