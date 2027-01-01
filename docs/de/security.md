---
description: Das Bedrohungsmodell von Postern, seine Vertrauensgrenzen, wie die Anmeldung geschützt ist, wie du eine Sicherheitslücke meldest und wie du Releases prüfst.
sidebar: Übersicht
---

# Sicherheit

Ein Hub hält die Schlüssel zu allen Postfächern seiner Nutzer. Diese Seite erklärt, wogegen
Postern schützt und wogegen nicht, wem du wofür vertrauen musst und wie die Anmeldung
geschützt ist. Die anderen Seiten dieses Abschnitts gehen ins Detail:

- [Verschlüsselung im Ruhezustand](security/encryption.md): der Hauptschlüssel, die Schlüssel
  pro Nutzer, was verschlüsselt ist und was nicht.
- [So werden E-Mails sicher angezeigt](security/mail-rendering.md): HTML-Bereinigung,
  Sandboxing, Remote-Bilder und Tracking.
- [Härtungs-Checkliste](security/hardening.md): was du als Betreiber eines Hubs tun solltest.

Wie du eine Sicherheitslücke meldest, steht unter
[Sicherheitslücke melden](#sicherheitslücke-melden).

## Was Postern schützt

- Deine **Zugangsdaten für die Postfächer**: Passwörter, App-Passwörter und OAuth-Tokens für
  deine Anbieter.
- Deine **E-Mails**: Nachrichtentexte, Anhänge und die Rohnachrichten, die der Hub aufbewahrt.
- Dein **Hub-Konto**: Passwort, zweite Faktoren, Sitzungen.
- So weit wie möglich, **mit wem du schreibst**: indem Push-Benachrichtigungen auf Wunsch
  keinen Inhalt tragen und Remote-Bilder über einen Proxy geladen werden.

## Bedrohungsmodell

| Bedrohung | Wichtigste Abwehr |
|---|---|
| Jemand im Netzwerk versucht, in den Hub zu kommen | Wenige öffentliche Endpunkte, Ratenbegrenzung auf jedem Anmeldeweg, Passkeys und TOTP, Bestätigung bei sensiblen Änderungen, CSRF-Schutz, kein CORS, strenge Sicherheits-Header. Die Standard-Listen-Adresse ist `127.0.0.1`. |
| Eine gestohlene Festplatte, ein VM-Snapshot oder ein Backup des Datenordners | Zugangsdaten, Nachrichtentexte und Anhänge sind mit Schlüsseln verschlüsselt, die aus einer getrennten Schlüsseldatei stammen, die Backups nie enthalten. Die Schlüsseldatei lässt sich mit einer Passphrase versiegeln. |
| Feindliche E-Mails (Skripte, Tracking-Pixel, Phishing-Überlagerungen, Versuche, den Hub dein Netzwerk ausspähen zu lassen) | Der Hub bereinigt HTML mit einer Positivliste, die Apps zeigen es mit ausgeschalteten Skripten und einer strengen Content Security Policy an, Remote-Bilder laufen über einen Proxy, der private Adressen ablehnt, bekannte Tracker werden entfernt. |
| Ein verlorenes oder gestohlenes Handy oder ein verlorener Computer | Jede App ist ein Gerät, das du unter **Einstellungen → Geräte** sperren kannst. Das Sperren beendet ihre Sitzung sofort; die App löscht ihre lokalen Daten und Schlüssel, sobald sie den Hub das nächste Mal erreicht. Tokens auf dem Gerät liegen im sicheren Speicher des Systems. |
| Das Push-Relay, Apple oder Google lesen den Text von Benachrichtigungen mit | Die Vorschau lässt sich ausschalten, dann tragen Pushes weder Absender noch Betreff noch Text. Das Relay speichert nichts über Nachrichten. |
| Ein manipulierter Download | Jede Release-Datei ist mit dem Ed25519-Update-Schlüssel von Postern signiert. Die Apps, der Hub und das Installationsprogramm prüfen diese Signatur, bevor sie etwas installieren; die Mac-App ist außerdem von Apple signiert und notarisiert. Siehe [Releases prüfen](#releases-prüfen). |

### Nicht abgedeckt

- **Root auf dem laufenden Hub-Rechner.** Der Hub muss seine Schlüssel im Arbeitsspeicher
  halten, solange er läuft, wer also Root auf diesem Rechner hat, kann alles lesen.
- **Ein böswilliger Hub-Admin.** Auf einem geteilten Hub kontrolliert der Admin den Rechner und
  die Schlüsseldatei und kann letztlich die Daten anderer Nutzer lesen. Nutze nur einen Hub,
  den jemand betreibt, dem du vertraust.
- **Ein kompromittierter Mail-Anbieter.** Dein Anbieter hat deine E-Mails ohnehin.
- **Metadaten auf dem Hub.** Betreffzeilen, Adressen, Datumsangaben und der Suchindex sind
  ohne Verschlüsselung auf Anwendungsebene gespeichert; nutze Festplattenverschlüsselung, wenn
  dir das wichtig ist (siehe [Verschlüsselung im Ruhezustand](security/encryption.md)).
- **Fehler in Browsern oder Betriebssystemen**, die ihre eigenen Sandboxes durchbrechen.

## Vertrauensgrenzen

| Beteiligter | Was er hat | Wofür du ihm vertraust |
|---|---|---|
| **Der Hub** (und wer seinen Rechner betreibt) | Den Hauptschlüssel, den Datenschlüssel jedes Nutzers, die Zugangsdaten der Postfächer, die E-Mails, die er aufbewahrt. | Für alles. Er ist das Zentrum des Systems. |
| **Die Apps** (Web, Desktop, iOS, Android) | Eine Sitzung, die du sperren kannst. Desktop- und mobile Apps, die direkt mit Anbietern verbunden sind, bekommen vom Hub (nachdem du das Gerät freigegeben hast) auch die Zugangsdaten der Postfächer und führen eine eigene Kopie der E-Mails. | Für deine E-Mails und Zugangsdaten auf diesem Gerät, geschützt durch den sicheren Speicher des Systems und die eigene Sicherheit des Geräts. |
| **Mail-Anbieter** (Gmail, Microsoft, IMAP-Server, ...) | Deine E-Mails. Sie sehen die IP-Adresse des Hubs (und im Direktmodus die deines Geräts). | Für das, was sie ohnehin haben. Postern sendet ihnen nie mehr, als ein Mail-Programm senden muss. |
| **Das Push-Relay** | Push-Tokens der Geräte und, mit Vorschau, Absender, Betreff und erste Wörter, für den Moment der Weitergabe. Speichert nur Hub-Registrierungen. | Dafür, den Text von Benachrichtigungen weder zu lesen noch aufzubewahren. Ohne Vorschau musst du ihm keinen E-Mail-Inhalt anvertrauen. Siehe [Was das Relay sieht](relay/what-it-sees.md). |
| **Push-Dienste von Apple und Google** | Was das Relay weitergibt. | Dasselbe wie dem Relay. |
| **Dein Reverse-Proxy oder Tunnel** (Caddy, nginx, Traefik, Tailscale, Cloudflare Tunnel) | Den gesamten Datenverkehr im Klartext, wenn er TLS beendet. | Für alles, was hindurchläuft, auch Sitzungs-Tokens. Betreibe ihn selbst oder wähle einen Anbieter, dem du vertraust. |
| **Cloudflare** (wenn du Cloudflare Tunnel nutzt) | Beendet TLS für die öffentliche Adresse deines Hubs und sieht deshalb den gesamten Datenverkehr im Klartext, auch E-Mails, die du in der Web-App öffnest. | Dasselbe wie einem Reverse-Proxy. Cloudflare Access setzt ein zweites Schloss vor den Hub. Siehe [Cloudflare Tunnel](reach/cloudflare.md). |
| **Hosts von Remote-Bildern** | Die IP-Adresse, die das Bild geladen hat (die deines Hubs, im Direktmodus die deines Geräts), und die Tatsache, dass du die E-Mail geöffnet hast. | Für nichts, solange Bilder von Absendern, die du nicht kennst, blockiert bleiben. |

## Schutz bei der Anmeldung

### Passwörter und zweite Faktoren

- Passwörter müssen mindestens 10 Zeichen lang sein. Sie werden als Argon2id-Hashes
  gespeichert (64 MB Speicher, 3 Durchläufe).
- Bestätigung in zwei Schritten: **TOTP**-Codes aus einer Authenticator-App mit einmaligen
  Wiederherstellungscodes und **Passkeys** (WebAuthn). Passkeys setzen voraus, dass der Hub
  über HTTPS geöffnet wird und `POSTERN_PUBLIC_URL` gesetzt ist. Beides richtest du unter
  **Einstellungen → Sicherheit** ein.
- **Single Sign-on** (OIDC) ist verfügbar, wenn der Admin es einrichtet. Siehe
  [Anmeldemethoden](admin/sign-in.md).
- Die Registrierung ist **Auf Einladung** oder **Geschlossen** (**Einstellungen → Admin → Dein
  Hub → Neue Konten**). Eine offene Registrierung gibt es nicht.

### Ratenbegrenzung

Der Hub begrenzt jeden Anmeldeweg. Die Limits sind Token-Buckets im Arbeitsspeicher: Ein
Schub ist erlaubt, danach füllen sich die Versuche mit fester Rate wieder auf. Sie werden beim
Neustart des Hubs zurückgesetzt.

| Was | Gezählt pro | Schub | Auffüllen |
|---|---|---|---|
| Anmeldeversuche | Client-IP | 20 | 1 alle 15 Sekunden |
| Falsches Passwort oder falscher Code (Sperre) | Konto | 5 | 1 pro Minute |
| Verbindungsanfragen für Geräte | Client-IP | 10 | 1 alle 30 Sekunden |
| Registrierung und Ersteinrichtung | Client-IP | 5 | 1 pro Minute |
| Andere öffentliche Anmelde-Endpunkte (Einladungsabfragen, App-Anmelde-Tokens, Passkey-Schritte) | Client-IP | 30 | 1 alle 5 Sekunden |
| TOTP einschalten | Nutzer | 5 | 1 pro Minute |

Über einem Limit antwortet der Hub mit „Too many attempts. Please wait a moment and try
again." und HTTP 429 samt `Retry-After`-Header. Eine erfolgreiche Anmeldung setzt den Zähler
des Kontos zurück.

Die Client-IP ist die Adresse der Verbindung, es sei denn, `POSTERN_TRUST_PROXY` ist an und die
Anfrage kommt von einer der `POSTERN_TRUSTED_PROXIES`. Hinter einem Reverse-Proxy schaltest du
das Vertrauen ein, sonst teilen sich alle Clients die Adresse des Proxys und seine Limits. Siehe
die [Härtungs-Checkliste](security/hardening.md#nur-dem-eigenen-proxy-vertrauen).

### Bestätigung bei sensiblen Änderungen

Bei manchen Aktionen musst du erneut beweisen, dass du es bist, obwohl du angemeldet bist:

- dein Passwort ändern oder erstmals ein Passwort für ein Konto setzen, das noch keines hat;
- deine Anmelde-E-Mail-Adresse ändern;
- die Bestätigung in zwei Schritten einrichten oder ausschalten;
- einen Passkey hinzufügen;
- dein Konto löschen;
- ein Gerät freigeben, das deine Zugangsdaten für die Postfächer abruft (Verbinden oder
  Anmeldung einer App über den Browser).

Konten mit Passwort bestätigen mit dem Passwort. Konten ohne Passwort bestätigen mit einem
TOTP-Code oder gelten als bestätigt, wenn sie sich in dieser Sitzung in den letzten 10 Minuten
angemeldet haben. Sonst antwortet der Hub mit „For your security, please confirm it's you: sign
out, sign in again and retry within 10 minutes." Falsche Passwörter und Codes zählen für die
oben genannte Kontosperre mit.

### Sitzungen und Geräte

- Eine Sitzung ist ein zufälliges 32-Byte-Token. Der Hub speichert nur seinen Hash, mit einer
  Kopie der Datenbank kann man sich also nicht anmelden.
- Die Web-App und die Desktop-App bekommen ein `HttpOnly`-Cookie (`mc_session`,
  `SameSite=Lax`, `Secure` über HTTPS). Mobile Apps senden das Token als Bearer-Token und
  halten es im iOS-Schlüsselbund oder im Android Keystore.
- Sitzungen verlängern sich: 30 Tage nach der letzten Nutzung für Web und Desktop, 90 Tage für
  iOS, Android und Apple Watch.
- Jede angemeldete App ist ein Gerät unter **Einstellungen → Geräte**, wo du es umbenennen oder
  sperren kannst. Das Sperren beendet die Sitzung sofort.
- Wenn du dein Passwort änderst, werden deine anderen Geräte abgemeldet.
- Neue Geräte melden sich über die eigene Anmeldeseite des Hubs im System-Browser an, oder per
  [Verbinden](apps/pairing.md): ein Code, der 5 Minuten gültig ist und den ein angemeldetes
  Gerät freigeben muss.
- Eine **Apple Watch** wird von der iPhone-App, mit der sie gekoppelt ist, als *Begleiter*
  dieses Handys angemeldet. Das Handy fragt den Hub direkt mit seiner eigenen Sitzung, deshalb
  muss kein anderes Gerät sie freigeben, und es ist kein aktuelles Passwort nötig. Dafür bekommt
  die Watch weniger als jedes andere Gerät:
  - Sie erhält nie Zugangsdaten für Postfächer (der Tresor für Zugangsdaten lehnt sie ab);
  - sie kann nur Mail lesen, senden und einsortieren: Sie kann keine Geräte verbinden, weder dein Konto
    noch Postfächer oder Regeln ändern und die Verwaltung nicht nutzen;
  - sie wird zusammen mit ihrem Handy abgemeldet, egal ob das Handy abgemeldet, von einem
    anderen Gerät gesperrt wird oder seine Sitzung abläuft.

  Sie steht unter **Einstellungen → Geräte** als „Apple Watch" neben ihrem Handy, und das
  Sicherheitsprotokoll vermerkt „Apple Watch connected by" mit dem Namen des Handys. Eine
  Sitzung im Webbrowser kann keine Begleiter anlegen.
- **Einstellungen → Sicherheit → Letzte Sicherheitsaktivität** listet Anmeldungen,
  fehlgeschlagene Anmeldungen, Verbindungen von Geräten, gesperrte Geräte und Änderungen an
  Passwörtern und der Bestätigung in zwei Schritten auf.

### Die Web-Oberfläche

- **CSRF:** Jede Anfrage unter `/api/`, die etwas verändert, muss den Header `X-MC-Client`
  tragen, den ein Browser ohne CORS-Preflight nicht seitenübergreifend senden kann, und der Hub
  beantwortet nie Preflights. Anfragen mit einem `Origin`-Header müssen außerdem vom eigenen
  Origin des Hubs kommen.
- **Header bei jeder Antwort:** `X-Content-Type-Options: nosniff`,
  `Referrer-Policy: no-referrer`, `X-Frame-Options: DENY`,
  `Cross-Origin-Opener-Policy: same-origin`,
  `Permissions-Policy: camera=(), microphone=(), geolocation=(), payment=()` und
  `Strict-Transport-Security` über HTTPS.
- **Content Security Policy** auf jeder HTML-Seite, mit `script-src 'self'` und ohne Inline-Skripte.
  Siehe [So werden E-Mails sicher angezeigt](security/mail-rendering.md).
- **Ausgehende Anfragen** für Web Push, UnifiedPush, Remote-Bilder, Regel-Webhooks und
  Autodiscovery lehnen Loopback- und Link-Local-Adressen ab (Cloud-Metadaten), die meisten auch
  private Netzwerke.
- Der **Entwicklungsmodus** (`POSTERN_DEV`) lockert mehrere dieser Prüfungen. Nutze ihn nie auf
  einem Hub, den andere erreichen können.

## Sicherheitslücke melden

Bitte eröffne bei Sicherheitsproblemen kein öffentliches Issue. Nutze die private
Schwachstellenmeldung von GitHub: Gehe im [Repository](https://github.com/TheOriUHD/postern)
zu **Security → Advisories → Report a vulnerability**.

Gib an, was betroffen ist (Hub, Push-Relay, Web-, Desktop- oder mobile App) und in welcher
Version, wie man das Problem nachstellt, welche Auswirkung du siehst und ob du genannt werden
möchtest. Entferne vorher echte E-Mail-Inhalte, Passwörter und Tokens aus Logs.

Das Projekt strebt an, Meldungen innerhalb von 3 Werktagen zu bestätigen und innerhalb von
14 Tagen einen Zeitplan zu vereinbaren. Die vollständige Richtlinie, auch dazu, was zum Umfang
gehört und was nicht, steht in [SECURITY.md](../../SECURITY.md).

## Releases prüfen

Jede Datei eines Releases (die Hub-Archive, `.deb` und `.rpm`, die Mac-, Windows- und
Linux-Apps) hat daneben eine `.sig`-Datei, auf dem Download-Server
`https://updates.posternmail.app` und im [GitHub-Release](https://github.com/TheOriUHD/postern/releases).
Das ist eine **Ed25519**-Signatur mit dem Update-Schlüssel von Postern, dessen öffentlicher Teil
in jede App, in den Hub und in das Installationsprogramm eingebaut ist und im Repository als
[deploy/updates/update-signing.pub](../../deploy/updates/update-signing.pub) liegt:

```text
B1UalMWyB2gDdPELJLKxRioCWRKE8eopiGxyT+VNVpM=
```

Von Hand musst du das selten prüfen: Das Installationsprogramm, die Selbstaktualisierung des
Hubs und die Updater der Apps prüfen die Signatur vor dem Herunterladen sowie Größe und SHA-512
danach. Um eine Datei selbst zu prüfen, brauchst du OpenSSL 3 oder neuer (`openssl version`;
das LibreSSL, das mit macOS kommt, kann es nicht). Der signierte Text besteht aus
`postern-update:v1`, dem Dateinamen und dem SHA-512 der Datei in Base64, jeweils in einer
Zeile:

```sh
F=postern-hub_0.9.3_linux_arm64.tar.gz      # die heruntergeladene Datei, mit F.sig daneben
printf 'postern-update:v1\n%s\n%s' "$F" "$(openssl dgst -sha512 -binary "$F" | openssl base64 -A)" > msg
openssl base64 -d -A -in "$F.sig" -out sig.bin
printf -- '-----BEGIN PUBLIC KEY-----\nMCowBQYDK2VwAyEAB1UalMWyB2gDdPELJLKxRioCWRKE8eopiGxyT+VNVpM=\n-----END PUBLIC KEY-----\n' > postern.pub
openssl pkeyutl -verify -pubin -inkey postern.pub -rawin -in msg -sigfile sig.bin
```

Bei einer echten Datei gibt es `Signature Verified Successfully` aus.

Was es sonst noch gibt und was nicht:

- **`checksums.txt`** im GitHub-Release listet den SHA-256 jeder Datei auf. Sie ist selbst
  nicht signiert und sagt dir deshalb nur, dass ein Download vollständig ist:
  `sha256sum -c checksums.txt --ignore-missing` (auf dem Mac
  `shasum -a 256 -c checksums.txt --ignore-missing`).
- **Die Mac-App** ist mit einer Developer ID signiert und von Apple notarisiert.
  `spctl -a -vv /Applications/Postern.app` zeigt sie als akzeptiert, von einer notarisierten
  Developer ID.
- **Das Windows-Installationsprogramm** ist noch nicht code-signiert; prüfe seine `.sig` wie
  oben.
- **Die Apps für iPhone, iPad und Watch** kommen aus dem App Store, der sie selbst prüft.
- **Container-Images** (`ghcr.io/theoriuhd/postern-hub`, `ghcr.io/theoriuhd/postern-relay`)
  sind nicht signiert. Das Update-Manifest (`https://updates.posternmail.app/stable/latest.json`)
  nennt für jedes Release unter `hub-image` den Digest des Hub-Images; die Dateieinträge des
  Manifests sind signiert, dieser Digest aber nicht.
- **Die Relay-Archive** haben keine `.sig`; prüfe sie anhand der `checksums.txt`.
- Es gibt keine cosign-Signaturen und keine SBOMs.

Baust du aus dem Quellcode, prüfst du stattdessen den Quellcode: Klone von
`https://github.com/TheOriUHD/postern` und prüfe den Commit oder das Release-Tag, das du
baust.

Builds nutzen `-trimpath` und sind statisch gelinkt (`CGO_ENABLED=0`).
