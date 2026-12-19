---
description: Wie sich Leute an einem Postern Hub anmelden - Passwörter, Zwei-Faktor-Authentifizierung, Passkeys und Single Sign-on mit Authelia, Authentik oder Keycloak - außerdem Sitzungen, erneute Bestätigung und Ratenlimits.
sidebar: Anmeldemethoden
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Anmeldemethoden

Diese Seite behandelt jede Möglichkeit, sich an einem Hub anzumelden, die Regeln dahinter und wie
du deinen eigenen Identitätsanbieter für Single Sign-on anbindest. Sie erklärt auch, wie lange
Sitzungen dauern, wann der Hub Leute bittet, noch einmal zu bestätigen, dass sie es sind, und wie
er das Erraten von Passwörtern ausbremst.

| Methode | Wo | Braucht |
|---|---|---|
| E-Mail-Adresse und Passwort | Jeder Hub | Nichts. Immer verfügbar. |
| Zwei-Faktor-Authentifizierung (Authenticator-App) | Zusätzlich zur Passwort-Anmeldung | Jede Person schaltet sie unter **Einstellungen → Sicherheit** ein. |
| Passkey | Anmeldeseite, **Mit Passkey anmelden** | HTTPS mit einem Domainnamen oder `localhost`. |
| Single Sign-on (OIDC) | Anmeldeseite, **Weiter mit** gefolgt vom Namen deines Anbieters | Variablen `POSTERN_OIDC_*`. |
| Code von einem anderen Gerät | Anmeldeseite, **Mit einem Code von einem anderen Gerät anmelden** | Ein Gerät, das schon angemeldet ist. Siehe [Kopplung](../apps/pairing.md). |

## Passwörter

| Regel | Wert |
|---|---|
| Mindestlänge | 10 Zeichen (als Zeichen gezählt, Akzente und Emoji zählen also je einmal) |
| Höchstlänge | 1024 Bytes |
| Weitere Regeln | Keine. Keine vorgeschriebenen Ziffern oder Symbole, kein erzwungenes Ablaufen. Eine lange Passphrase ist die beste Wahl. |
| Speicherung | Argon2id-Hash (64 MiB Speicher, 3 Durchläufe, 2 Threads, zufälliges Salt). Das Passwort selbst wird nie gespeichert. |
| E-Mail-Adresse | Groß- und Kleinschreibung spielen keine Rolle. `Alex@Example.com` und `alex@example.com` sind dasselbe Konto. |

Eine falsche E-Mail-Adresse und ein falsches Passwort geben dieselbe Antwort, „E-Mail-Adresse oder
Passwort falsch“, und dauern gleich lang, damit die Anmeldeseite nicht verrät, welche Konten
existieren.

Ihr Passwort ändern die Leute unter **Einstellungen → Konto → Passwort** (aktuelles Passwort, dann
neues Passwort, dann **Passwort ändern**). Ihre anderen Geräte werden abgemeldet („Passwort
geändert. Deine anderen Geräte wurden abgemeldet.“). Vergessene Passwörter setzt ein Admin zurück:
siehe [Passwort zurücksetzen](users.md#passwort-zurücksetzen).

## Zwei-Faktor-Authentifizierung

Die Zwei-Faktor-Authentifizierung ergänzt jede **Passwort**-Anmeldung um einen 6-stelligen Code aus
einer Authenticator-App (1Password, Authy, Google Authenticator, Aegis und ähnliche).

### Einschalten

1. Öffne **Einstellungen → Sicherheit** und klicke neben **Zwei-Faktor-Authentifizierung** auf
   **Einrichten**.
2. Scanne den QR-Code mit deiner Authenticator-App oder tippe den Schlüssel ein, der unter **Oder
   gib diesen Schlüssel ein** steht. Der Eintrag ist nach deinem Hub und deiner Anmelde-E-Mail-Adresse
   benannt.
3. Gib den 6-stelligen Code unter **Code aus der App** ein und klicke auf **Einschalten**.
4. **Speichere deine Wiederherstellungscodes.** Der Hub zeigt 10 Codes wie `k7qfm-2x9hc`. Jeder
   funktioniert einmal, falls du dein Handy verlierst, und sie werden nicht noch einmal angezeigt.
   Klicke auf **Kopieren**, bewahre sie in einem Passwortmanager oder auf Papier auf und klicke dann
   auf **Ich habe sie gespeichert**.

> **Prüfen:** Melde dich ab und wieder an. Nach dem Passwort fragt die Seite nach „dem 6-stelligen
> Code aus deiner Authenticator-App“.

> **Wenn es nicht geklappt hat:** „Dieser Code ist nicht korrekt“ bei der Einrichtung heißt fast
> immer, dass die Uhr des Handys oder des Hubs falsch geht. Codes wechseln alle 30 Sekunden, und der
> Hub akzeptiert den Code vor und nach dem aktuellen. Schalte auf dem Handy die automatische Uhrzeit
> und auf dem Server NTP ein (`timedatectl` unter Linux zeigt „System clock synchronized: yes“).

### So funktionieren die Codes

| Detail | Wert |
|---|---|
| Codeformat | 6 Ziffern, alle 30 Sekunden neu (TOTP, SHA-1) |
| Zeittoleranz | Ein Schritt in jede Richtung (etwa 30 Sekunden) |
| Wiederverwendung | Jeder Code funktioniert einmal. Ein bereits benutzter Code wird auch innerhalb seiner 30 Sekunden abgelehnt. |
| Wiederherstellungscodes | 10, jeder einmal benutzbar. Wer die Zwei-Faktor-Authentifizierung aus- und wieder einschaltet, bekommt einen neuen Satz. |
| Speicherung | Das Geheimnis ist mit dem eigenen Datenschlüssel der Person verschlüsselt. Wiederherstellungscodes werden als Hashes gespeichert. |

### Mit einem Wiederherstellungscode anmelden

Klicke auf der Seite der Zwei-Faktor-Authentifizierung auf **Stattdessen einen
Wiederherstellungscode verwenden** und gib einen der Codes ein (Bindestriche und Großschreibung
spielen keine Rolle). Der Code ist danach verbraucht. Wenn die letzten Codes knapp werden, schalte
die Zwei-Faktor-Authentifizierung aus und wieder ein, um einen neuen Satz zu bekommen.

### Ausschalten

**Einstellungen → Sicherheit → Ausschalten …** fragt nach dem Passwort („Zum Anmelden genügt dann
dein Passwort. Gib es zur Bestätigung ein.“). Konten ohne Passwort (durch Single Sign-on erstellt)
bestätigen stattdessen mit einem aktuellen Code.

Hat jemand Handy und Wiederherstellungscodes verloren, schaltet ein Admin sie auf dem Server mit
`postern-hub admin disable-2fa` aus. Siehe [Nutzer und Einladungen](users.md#zwei-faktor-authentifizierung-für-jemanden-ausschalten).

> [!NOTE]
> Die Zwei-Faktor-Authentifizierung gilt nur für die Passwort-Anmeldung. Passkeys verbinden bereits
> etwas, das du hast, mit der Sperre deines Geräts, und bei Single Sign-on ist dein
> Identitätsanbieter für den zweiten Faktor zuständig. Beide fragen nicht nach dem Code.

## Passkeys

Ein Passkey meldet dich mit Face ID, Touch ID, Windows Hello, deinem Handy oder einem
Sicherheitsschlüssel an, ohne dass du E-Mail-Adresse oder Passwort tippst.

### Voraussetzungen

Passkeys (WebAuthn) funktionieren nur in einem sicheren Kontext, wie Browser es nennen, und sind an
einen Domainnamen gebunden. Der Hub bietet sie nur an, wenn seine Adresse beides erfüllt:

| Adresse des Hubs | Passkeys |
|---|---|
| `https://mail.example.com` | Ja |
| `https://hub.tailnet-1234.ts.net` | Ja |
| `http://localhost:8080`, `http://postern.localhost:8080` | Ja (nur auf diesem Rechner) |
| `http://192.168.1.20:8080` | Nein: einfaches HTTP |
| `https://192.168.1.20` | Nein: Eine IP-Adresse kann keinen Passkey besitzen |
| `http://127.0.0.1:8080` | Nein: eine IP-Adresse, nimm stattdessen `http://localhost:8080` |

Die Adresse ist `POSTERN_PUBLIC_URL` oder, wenn die Variable nicht gesetzt ist, die Adresse im
Browser. Sind Passkeys nicht verfügbar, sagt **Einstellungen → Sicherheit** „Passkeys funktionieren
nur, wenn dein Hub über eine sichere Adresse (https) geöffnet wird.“, und die Anmeldeseite hat keine
Passkey-Schaltfläche. Wege zu einem Zertifikat findest du unter [HTTPS](../reach/https.md).

### Passkey hinzufügen und benutzen

1. Melde dich in der Web-App unter der HTTPS-Adresse deines Hubs an.
2. Öffne **Einstellungen → Sicherheit** und klicke auf **Passkey hinzufügen**. Folge der Anweisung
   deines Browsers.
3. Der Passkey erscheint in der Liste, benannt nach dem Gerät, auf dem du ihn hinzugefügt hast,
   mit den Angaben **Hinzugefügt** und **zuletzt verwendet**. **Entfernen** löscht ihn.

Zum Anmelden klicke auf der Anmeldeseite auf **Mit Passkey anmelden**. Du musst keine
E-Mail-Adresse eingeben: Der Browser bietet die Passkeys an, die er für diesen Hub hat.

Die Desktop- und Mobil-Apps, die Mails direkt von deinen Anbietern abrufen, verwalten Passkeys
nicht selbst. Unter **Einstellungen → Sicherheit** steht dort „Passkeys verwaltest du in der Web-App
unter“ gefolgt von der Adresse deines Hubs, mit einer Schaltfläche **Web-App öffnen**.

> [!WARNING]
> Ein Passkey gehört zu genau der Domain, auf der er erstellt wurde. Ziehst du den Hub auf eine
> andere Adresse um (neue Domain, von Tailscale auf deine eigene Domain, von der Desktop-App auf
> einen Server), funktionieren bestehende Passkeys nicht mehr. Melde dich unter der neuen Adresse
> mit deinem Passwort an und lege dort neue Passkeys an.

## Single Sign-on (OIDC)

Betreibst du einen Identitätsanbieter wie Authelia, Authentik oder Keycloak, können sich Leute
damit am Hub anmelden. Die Anmeldeseite zeigt dann **Weiter mit** gefolgt vom Namen, den du
wählst.

### Einstellungen

Setze diese auf dem Hub und starte ihn dann neu.

| Variable | Standard | Bedeutung |
|---|---|---|
| `POSTERN_OIDC_ISSUER` | leer | Die Issuer-URL deines Anbieters, genau so, wie sein Discovery-Dokument sie angibt (siehe unten). Leer schaltet Single Sign-on aus. |
| `POSTERN_OIDC_CLIENT_ID` | leer | Die Client-ID, die du registriert hast. Zusammen mit dem Issuer erforderlich. |
| `POSTERN_OIDC_CLIENT_SECRET` | leer | Das Client-Secret. |
| `POSTERN_OIDC_NAME` | `Single sign-on` | Die Beschriftung der Schaltfläche: `Weiter mit Authentik`. |
| `POSTERN_OIDC_AUTO_REGISTER` | aus | Erstellt ein Konto für jeden, den dein Anbieter anmeldet und der noch kein Konto hat. Die Person wird **Mitglied**, ohne Passwort. Das funktioniert auch, wenn **Neue Konten** auf **Geschlossen** steht: Dein Anbieter entscheidet, wer hineinkommt. |
| `POSTERN_OIDC_LINK_BY_EMAIL` | aus | Hängt beim ersten Single Sign-on einer Person dieses an das bestehende Hub-Konto mit derselben E-Mail-Adresse. Siehe [Bestehende Konten verknüpfen](#bestehende-konten-verknüpfen). |

Was du bei deinem Anbieter registrierst:

| Einstellung | Wert |
|---|---|
| Redirect-URI | `{POSTERN_PUBLIC_URL}/api/v1/auth/oidc/callback`, zum Beispiel `https://mail.example.com/api/v1/auth/oidc/callback` |
| Client-Typ | Vertraulich (mit Client-Secret) |
| Grant-Typ | Authorization Code. Der Hub nutzt immer PKCE (S256) und eine Nonce. |
| Scopes, die der Hub anfordert | `openid email profile` |
| Claims, die der Hub aus dem ID-Token liest | `sub`, `email`, `email_verified`, `name`, `preferred_username` |
| Authentifizierung am Token-Endpunkt | `client_secret_basic` (der Hub weicht auf `client_secret_post` aus) |

> [!IMPORTANT]
> Setze `POSTERN_PUBLIC_URL`. Ohne sie baut der Hub die Redirect-URI aus der Adresse, die der
> jeweilige Browser benutzt hat, und dein Anbieter lehnt jede Adresse ab, die du nicht registriert
> hast.

> [!IMPORTANT]
> Der Hub braucht `email` und `email_verified: true` **im ID-Token**. Ohne eine bestätigte
> E-Mail-Adresse kann niemand verknüpft oder registriert werden, und die Anmeldeseite zeigt „Dein
> Anmeldeanbieter hat für dieses Konto keine bestätigte E-Mail-Adresse gemeldet.“ Manche Anbieter
> lassen diese Claims standardmäßig aus dem ID-Token weg; die Beispiele unten zeigen, wie du sie
> aufnimmst.

Der Issuer muss Zeichen für Zeichen übereinstimmen, auch mit einem abschließenden Schrägstrich, wenn
dein Anbieter einen verwendet. Den richtigen Wert findest du, indem du
`<issuer>/.well-known/openid-configuration` im Browser öffnest und das Feld `issuer` kopierst.

Wohin die Variablen gehören:

::: os docker
`compose.yaml` reicht die Variablen `POSTERN_OIDC_*` nicht über `.env` durch. Trage sie in
`~/postern/compose.override.yaml` ein:

```yaml
services:
  hub:
    environment:
      POSTERN_OIDC_ISSUER: https://auth.example.com
      POSTERN_OIDC_CLIENT_ID: postern
      POSTERN_OIDC_CLIENT_SECRET: paste-the-secret-here
      POSTERN_OIDC_NAME: Authelia
```

Wende es dann an:

```sh
cd ~/postern
docker compose up -d
```
:::
::: os debian fedora raspi
Füge die Zeilen zu `/etc/postern/hub.env` hinzu (eine Zeile `KEY=value` pro Variable, keine
Kommentare in der Zeile):

```ini
POSTERN_OIDC_ISSUER=https://auth.example.com
POSTERN_OIDC_CLIENT_ID=postern
POSTERN_OIDC_CLIENT_SECRET=paste-the-secret-here
POSTERN_OIDC_NAME=Authelia
```

Starte dann neu:

```sh
sudo systemctl restart postern-hub
```
:::
::: os windows
Füge die Zeilen zu `C:\ProgramData\Postern\Hub\hub.env` hinzu (eine Zeile `KEY=value` pro
Variable, keine Kommentare in der Zeile):

```ini
POSTERN_OIDC_ISSUER=https://auth.example.com
POSTERN_OIDC_CLIENT_ID=postern
POSTERN_OIDC_CLIENT_SECRET=paste-the-secret-here
POSTERN_OIDC_NAME=Authelia
```

Starte dann neu, in PowerShell als Administrator:

```powershell
Restart-Service PosternHub
```
:::
::: os desktop
Der eingebaute Hub der Desktop-App lässt sich nicht mit Umgebungsvariablen konfigurieren und ist
nur als `http://localhost` auf diesem Rechner erreichbar. Single Sign-on braucht einen Hub auf einem
Server.
:::

> **Prüfen:** Führe `postern-hub doctor` aus (siehe [Doctor](doctor.md)). Unter **Sign-in &
> providers** zeigt es `✓ OIDC issuer https://auth.example.com reachable ("Authelia")`. Öffne dann
> die Anmeldeseite in einem privaten Fenster: Die Schaltfläche **Weiter mit Authelia** ist da.

> **Wenn es nicht geklappt hat:** `✗ OIDC issuer ... is not reachable` heißt, dass der Hub das
> Discovery-Dokument nicht abrufen kann: Prüfe DNS und Firewall vom Rechner des Hubs aus. `OIDC is
> partially configured` heißt, dass der Issuer oder die Client-ID fehlt. Ein Redirect-Fehler bei
> deinem Anbieter heißt, dass die Redirect-URI nicht übereinstimmt. Eine Meldung auf der
> Anmeldeseite des Hubs wird in der Tabelle unten erklärt.

### Beispiel: Authelia

Der Issuer von Authelia ist seine eigene Adresse, zum Beispiel `https://auth.example.com`. Erzeuge
mit dem Werkzeug von Authelia ein Client-Secret und seinen Hash:

```sh
authelia crypto hash generate pbkdf2 --variant sha512 --random --random.length 72 --random.charset rfc3986
```

Das `Random Password` kommt in `POSTERN_OIDC_CLIENT_SECRET`, der `Digest` in die Konfiguration von
Authelia:

```yaml
identity_providers:
  oidc:
    claims_policies:
      postern:
        id_token: ['email', 'email_verified', 'name', 'preferred_username']
    clients:
      - client_id: 'postern'
        client_name: 'Postern'
        client_secret: '$pbkdf2-sha512$310000$...'
        public: false
        authorization_policy: 'two_factor'
        claims_policy: 'postern'
        require_pkce: true
        pkce_challenge_method: 'S256'
        redirect_uris:
          - 'https://mail.example.com/api/v1/auth/oidc/callback'
        scopes: ['openid', 'email', 'profile']
        response_types: ['code']
        grant_types: ['authorization_code']
        token_endpoint_auth_method: 'client_secret_basic'
```

Der Block `claims_policies` legt E-Mail-Adresse und Name ins ID-Token, was neuere Authelia-Versionen
standardmäßig nicht mehr tun. Authelia markiert eine E-Mail-Adresse als bestätigt, wenn sie aus
seiner Benutzerdatenbank oder aus LDAP kommt. Einstellungen für den Hub:

```ini
POSTERN_OIDC_ISSUER=https://auth.example.com
POSTERN_OIDC_CLIENT_ID=postern
POSTERN_OIDC_CLIENT_SECRET=the-random-password
POSTERN_OIDC_NAME=Authelia
```

### Beispiel: Authentik

1. Öffne in der Admin-Oberfläche von Authentik **Applications → Providers → Create** und wähle
   **OAuth2/OpenID Provider**.
2. Nenne ihn `Postern`, wähle einen Authorization Flow, setze **Client type** auf
   **Confidential** und trage die Redirect-URI `https://mail.example.com/api/v1/auth/oidc/callback`
   ein (Modus strict).
3. Behalte unter den erweiterten Einstellungen die Scopes `openid`, `email` und `profile` und lass
   **Include claims in id_token** eingeschaltet.
4. Erstelle eine Anwendung (**Applications → Create**) mit dem Slug `postern` und wähle den
   Provider aus. Kopiere **Client ID** und **Client Secret** vom Provider.

Der Issuer von Authentik enthält den Slug der Anwendung und endet mit einem Schrägstrich:

```ini
POSTERN_OIDC_ISSUER=https://auth.example.com/application/o/postern/
POSTERN_OIDC_CLIENT_ID=the-client-id
POSTERN_OIDC_CLIENT_SECRET=the-client-secret
POSTERN_OIDC_NAME=Authentik
```

Prüfe den Wert `email_verified`, den Authentik für deine Nutzer sendet (der Tab **Preview** des
Providers zeigt das ID-Token). Ist er `false`, füge ein Scope-Mapping für den Scope `email` hinzu,
das `email_verified: True` für die Nutzer zurückgibt, deren Adressen du verwaltest, und wähle es im
Provider anstelle des Standards aus.

### Beispiel: Keycloak

1. Öffne in deinem Realm **Clients → Create client**. Client type **OpenID Connect**, Client-ID
   `postern`.
2. Schalte **Client authentication** ein und lass **Standard flow** angehakt.
3. Setze **Valid redirect URIs** auf `https://mail.example.com/api/v1/auth/oidc/callback` und
   **Web origins** auf `https://mail.example.com`.
4. Setze optional **Advanced → Proof Key for Code Exchange Code Challenge Method** auf `S256`.
5. Kopiere das Secret vom Tab **Credentials**.

Keycloak 17 und neuer nutzen `/realms/<realm>` (ältere Versionen `/auth/realms/<realm>`):

```ini
POSTERN_OIDC_ISSUER=https://auth.example.com/realms/home
POSTERN_OIDC_CLIENT_ID=postern
POSTERN_OIDC_CLIENT_SECRET=the-client-secret
POSTERN_OIDC_NAME=Keycloak
```

Keycloak sendet `email_verified` anhand des Schalters **Email verified** jedes Nutzers. Schalte ihn
für die Leute ein, die den Hub nutzen können sollen.

### Wie der Hub das Konto findet

Bei jedem Single Sign-on sucht der Hub das Konto in dieser Reihenfolge:

1. **Ein Konto, das bereits mit dieser Identität verknüpft ist.** Die Verknüpfung besteht aus dem
   Issuer plus der Nutzer-ID des Anbieters (`sub`). Wer `POSTERN_OIDC_ISSUER` später ändert, bricht
   bestehende Verknüpfungen.
2. **Ein Konto mit derselben bestätigten E-Mail-Adresse**, nur wenn `POSTERN_OIDC_LINK_BY_EMAIL` an
   ist. Die Identität wird dann dauerhaft verknüpft.
3. **Ein neues Mitgliedskonto**, nur wenn `POSTERN_OIDC_AUTO_REGISTER` an ist. Sein Name kommt aus
   `name`, dann aus `preferred_username`, dann aus dem Teil der E-Mail-Adresse vor dem `@`. Es hat
   kein Passwort und meldet sich deshalb per Single Sign-on an (oder mit einem später
   hinzugefügten Passkey).

Konten, die mit einer Einladung oder `create-user` erstellt wurden, können durch Schritt 2
verknüpft werden. Das erste Konto eines Hubs lässt sich nicht per Single Sign-on erstellen: Starte
zuerst den Einrichtungsassistenten.

### Bestehende Konten verknüpfen

Ist `POSTERN_OIDC_LINK_BY_EMAIL` aus (der Standard), können Leute, die schon ein Passwort-Konto
haben, dafür kein Single Sign-on nutzen. Schalte es nur ein, wenn dein Anbieter E-Mail-Adressen
bestätigt und niemand sonst dort eine Adresse deiner Nutzer registrieren kann: Wer diese Adresse
beim Anbieter kontrolliert, kommt in das Hub-Konto.

Eine zusätzliche Sicherung gilt auch bei eingeschalteter Option: Wurde die Anmelde-E-Mail-Adresse
eines Kontos in den letzten 7 Tagen geändert, wird es nicht verknüpft. Das verhindert, dass jemand,
der gerade die E-Mail-Adresse eines Kontos auf seine eigene geändert hat, es über den Anbieter
übernimmt.

### Meldungen auf der Anmeldeseite

| Meldung | Was zu tun ist |
|---|---|
| „Dein Anmeldeanbieter hat für dieses Konto keine bestätigte E-Mail-Adresse gemeldet.“ | Sende `email` und `email_verified: true` im ID-Token (siehe die Beispiele). |
| „Für … gibt es auf diesem Hub bereits ein Konto, das nicht mit Single Sign-on verknüpft ist. …“ | Melde dich mit dem Passwort an oder schalte `POSTERN_OIDC_LINK_BY_EMAIL` ein. |
| „Die Anmelde-E-Mail-Adresse dieses Kontos wurde kürzlich geändert und kann deshalb noch nicht mit Single Sign-on verknüpft werden. …“ | Warte, bis 7 Tage seit der Änderung vergangen sind, oder melde dich mit dem Passwort an. |
| „Dieses Konto ist mit einer anderen Single-Sign-on-Identität verknüpft.“ | Das Konto ist bereits mit einem anderen Nutzer beim Anbieter verknüpft. |
| „Für … gibt es auf diesem Hub kein Konto. Bitte den Administrator um eine Einladung.“ | Lade die Person ein oder schalte `POSTERN_OIDC_AUTO_REGISTER` ein. |
| „Dieses Konto wurde deaktiviert.“ | Ein Admin hat das Konto deaktiviert. |
| „Dieser Anmeldelink ist in diesem Browser nicht gültig. Bitte versuche es erneut.“ | Die Anmeldung wurde in einem anderen Browser gestartet, oder Cookies sind blockiert. |
| „Dieser Anmeldeversuch ist abgelaufen. Bitte versuche es erneut.“ | Beim Anbieter sind mehr als 10 Minuten vergangen. |
| „Anmeldung fehlgeschlagen: Das Identitäts-Token konnte nicht überprüft werden.“ | Falsche Client-ID, ein nicht passender Issuer oder eine falsch gehende Uhr. Das Hub-Log nennt den Grund (`oidc id token rejected`). |
| „Der Anmeldeanbieter ist nicht erreichbar.“ | Der Hub erreicht den Issuer nicht. Führe `doctor` aus. |
| „Die Anmeldung wurde abgebrochen: …“ | Der Anbieter hat einen Fehler zurückgegeben; sein Text folgt. |

## Sitzungen und Geräte abmelden

Jede Anmeldung erzeugt ein Gerät mit eigener Sitzung. **Einstellungen → Geräte** listet sie auf
(„Überall, wo du angemeldet bist.“), mit der Markierung **Dieses Gerät**.

| Client | Dauer der Sitzung |
|---|---|
| Web-App und Desktop-App | 30 Tage, bei jeder Nutzung des Geräts verlängert |
| iOS und Android | 90 Tage, bei jeder Nutzung des Geräts verlängert |

Ein Gerät, das du weiter nutzt, bleibt angemeldet. Ein Gerät, das länger als seine Laufzeit nicht
benutzt wurde, wird abgemeldet und aus der Liste entfernt.

So endet eine Sitzung:

| Aktion | Wirkung |
|---|---|
| **Einstellungen → Geräte → Abmelden …** bei einem Gerät | Dieses Gerät wird sofort abgemeldet. Seine gespeicherten Mails werden beim nächsten Verbinden entfernt. |
| **Abmelden** unter **Einstellungen → Konto** | Nur dieses Gerät. |
| Dein Passwort ändern | Jedes andere Gerät wird abgemeldet. |
| Ein Admin setzt dein Passwort zurück, deaktiviert oder löscht das Konto | Jedes Gerät wird abgemeldet. |

Handy oder Laptop verloren? Melde es unter **Einstellungen → Geräte** von einem anderen Gerät aus
ab und ändere dann dein Passwort, falls es nicht gesperrt war.

Die Web-App und die Desktop-App halten die Sitzung in einem HttpOnly-Cookie namens `mc_session`; die
Mobil-Apps nutzen ein Bearer-Token.

## Erneut bestätigen, dass du es bist

Manche Aktionen brauchen den Beweis, dass die Person an der Tastatur der Kontobesitzer ist und nicht
nur jemand mit einem angemeldeten Browser. Als Beweis zählt für den Hub ein Passwort, ein Zwei-Faktor-Code,
ein Passkey oder ein Single Sign-on auf diesem Gerät in den **letzten 10 Minuten**.

| Aktion | Was der Hub verlangt |
|---|---|
| Das Passwort ändern | Immer das aktuelle Passwort |
| Die Zwei-Faktor-Authentifizierung ausschalten | Immer das Passwort |
| Das Konto löschen | Immer das Passwort |
| Die Anmelde-E-Mail-Adresse ändern | Das Passwort, außer du hast dich auf diesem Gerät innerhalb von 10 Minuten angemeldet |
| Einer Desktop- oder Mobil-App erlauben, sich über den Browser anzumelden („Auf … anmelden?“) | Das Passwort, außer du hast dich innerhalb von 10 Minuten angemeldet |
| Eine Desktop- oder Mobil-App unter **Gerät verbinden** in der Web-App freigeben | Das Passwort, außer du hast dich innerhalb von 10 Minuten angemeldet |

Konten ohne Passwort (durch Single Sign-on erstellt) bestätigen mit einem Zwei-Faktor-Code, wenn
sie einen haben. Sonst müssen sie sich abmelden und neu anmelden: Der Hub sagt „Zu deiner
Sicherheit: Bestätige bitte, dass du es bist. Melde dich ab, wieder an und versuche es innerhalb von
10 Minuten erneut.“

Ein falsches Passwort bei einer Bestätigung zählt für die Sperre weiter unten als fehlgeschlagene
Anmeldung.

Desktop- und Mobil-Apps, die deine Postfach-Anmeldedaten abrufen, um Mails direkt zu holen,
brauchen eine Sitzung, die mit einem Passwort, Passkey oder Single Sign-on erstellt wurde (oder bei
der Freigabe so bestätigt wurde). Sonst zeigt die App „Melde dich auf diesem Gerät mit deinem
Passwort, Passkey oder Single Sign-on an, um hier deine Postfach-Zugangsdaten zu nutzen.“

## Ratenlimits

Der Hub bremst das Erraten mit Limits aus, die im Arbeitsspeicher liegen (ein Neustart setzt sie
zurück). Wird ein Limit erreicht, schlägt die Anfrage mit „Zu viele Versuche. Bitte warte einen
Moment und versuche es erneut.“ und einem `Retry-After`-Header fehl.

| Was | Pro | Erlaubt |
|---|---|---|
| Anmeldeversuche (Passwort und Passkey) | IP-Adresse | 20 auf einmal, dann 1 alle 15 Sekunden |
| Falsche Passwörter und Codes | Konto (E-Mail-Adresse) | 5, dann 1 pro Minute; eine erfolgreiche Anmeldung setzt es zurück |
| Einrichtungsassistent und Registrierungen per Einladung | IP-Adresse | 5 auf einmal, dann 1 pro Minute |
| Eingegebene Kopplungscodes | IP-Adresse | 10 auf einmal, dann 1 alle 30 Sekunden |
| Andere öffentliche Anmeldeanfragen (Einladungen nachschlagen, einen Passkey oder Single Sign-on starten) | IP-Adresse | 30 auf einmal, dann 1 alle 5 Sekunden |
| Die Zwei-Faktor-Authentifizierung einschalten | Konto | 5 Versuche, dann 1 pro Minute |

Das Limit pro Konto gilt auch für Adressen, die nicht existieren, und verrät so nicht, welche Konten
echt sind. Hinter einem Reverse-Proxy stimmt die IP-Adresse nur, wenn `POSTERN_TRUST_PROXY` und
`POSTERN_TRUSTED_PROXIES` richtig gesetzt sind (siehe [Konfiguration](../configuration.md)); sonst
teilen alle Besucher die Adresse des Proxys und sein Limit.

Fehlgeschlagene Anmeldungen werden nicht ins Log des Hubs geschrieben. Jede Person sieht sie unter
**Einstellungen → Sicherheit → Letzte Sicherheitsaktivitäten** als „Fehlgeschlagener Anmeldeversuch“,
mit Gerätename und IP-Adresse.
