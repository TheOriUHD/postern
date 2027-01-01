---
description: Ein Überblick über die HTTP-API des Hubs: Basispfad, Authentifizierung, CSRF-Regeln, der WebSocket, Fehler, Ratenlimits und alle Endpunkte, gruppiert.
sidebar: HTTP-API
---

# HTTP-API

Diese Seite gibt einen Überblick über die HTTP-API, die der Hub für die Web-, Desktop- und
Mobil-Apps von Postern bereitstellt. Sie hilft dir, wenn du einen Proxy debuggst, einen
Health-Check schreibst oder die Logs liest. Der typisierte Vertrag ist
[packages/protocol/src/index.ts](../../../packages/protocol/src/index.ts): Dort ist jede Form von
Anfrage und Antwort definiert, und der Hub bildet sie nach.

> [!IMPORTANT]
> Die API gibt es für die eigenen Apps von Postern. Sie ist nicht als stabile öffentliche API
> dokumentiert oder zugesichert: Endpunkte und Felder können sich mit jedem Release ändern,
> solange Postern in der Beta ist. Fest sind nur die Hauptversion im Pfad (`/api/v1`) und
> `apiVersion` in [`/api/v1/info`](#hub-infos). Wenn du darauf aufbaust, lege dich auf die Hub-Version
> fest, mit der du getestet hast.

## Grundlagen

| | |
|---|---|
| Basispfad | `/api/v1` auf der Adresse des Hubs, zum Beispiel `https://mail.example.com/api/v1/info`. |
| Format | JSON in beide Richtungen, UTF-8, Feldnamen in camelCase. Unbekannte Felder in Anfragen werden ignoriert. Arrays sind nie `null`. |
| IDs | Undurchsichtige Strings mit einem Typ-Präfix (`usr_01m93dh1ewdkz3ekf2wkfwgacp`, `thr_...`). Werte nie zerlegen. |
| Zeiten | RFC 3339 in UTC mit Millisekunden: `2026-12-05T10:00:00.000Z`. |
| Listen | In ein Objekt verpackt (`{"mailboxes": [...]}`), damit später Felder dazukommen können. |
| Leere Antworten | `204 No Content`. |
| Größe von Anfragen | JSON-Bodys bis 4 MiB (darüber `413 too_large`). Anhang-Uploads bis `POSTERN_MAX_UPLOAD_MB`. |
| Caching | Antworten tragen `Cache-Control: no-store`. Thread-Listen und Zähler tragen einen schwachen `ETag` und `Cache-Control: private, no-cache`. Sende `If-None-Match`, um `304 Not Modified` zu bekommen, wenn sich nichts geändert hat. |
| Kompression | Textantworten werden mit gzip komprimiert, wenn der Client es akzeptiert. |

Jede Antwort trägt außerdem `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`,
`X-Frame-Options: DENY`, `Cross-Origin-Opener-Policy: same-origin` und eine restriktive
`Permissions-Policy`. Über HTTPS kommt auch `Strict-Transport-Security: max-age=31536000` dazu.

Außerhalb von `/api/` liefert der Hub die Web-App aus (mit `index.html` für jede App-Route wie
`/setup`, `/login`, `/app-login`, `/pair`, `/invite/<code>`, `/mail/...`, `/settings/...`) und
`GET /healthz`, das für Container- und Load-Balancer-Prüfungen `ok` mit dem Status 200 antwortet.

## Authentifizierung

Jedes angemeldete Gerät hat eine Sitzung. Der Hub speichert nur einen Hash ihres Tokens.

| Client | So authentifiziert er sich | Lebensdauer der Sitzung |
|---|---|---|
| Web-App im Browser, Desktop-App mit einem Hub | Das Cookie `mc_session` (HttpOnly, `SameSite=Lax`), gesetzt bei der Anmeldung. | 30 Tage, bei Nutzung verlängert |
| iOS- und Android-Apps | `Authorization: Bearer <token>` bei jeder Anfrage. | 90 Tage, bei Nutzung verlängert |
| Mail-Engine der Desktop-App (Direktmodus) | `Authorization: Bearer <token>` (das Gerätetoken aus der Browser-Anmeldung). | 30 Tage, bei Nutzung verlängert |

Sind beide vorhanden, gewinnt das Bearer-Token. Native Apps bekommen ihr Token aus dem
Anmeldeergebnis (`token` in `AuthResult`): über `POST /api/v1/auth/login` (iOS, Android), über
die Anmeldung im Browser mit PKCE (`/app-login` in der Web-App, dann `POST /api/v1/auth/app-token`)
oder über das [Verbinden](../apps/pairing.md).

Eine Anfrage ohne gültige Zugangsdaten an einen geschützten Endpunkt bekommt `401 unauthorized`
(„Sign in required", oder „Your session has expired. Please sign in again." bei einem abgelaufenen
oder widerrufenen Token). Ein deaktiviertes Konto bekommt „This account has been disabled."
Admin-Endpunkte antworten anderen Nutzern mit `403 forbidden` („Administrator access required").
Eine Ressource, die einer anderen Person gehört, wird als `404 not_found` gemeldet, nie als `403`.

Hinter Cloudflare Access senden native Apps außerdem die Gateway-Header
(`CF-Access-Client-Id`, `CF-Access-Client-Secret`) bei jeder Anfrage. Siehe
[Konfiguration](../configuration.md#zugangs-gateway-cloudflare-access).

## CSRF- und Same-Origin-Regeln

Der Hub sendet keine CORS-Header, deshalb können Browser ihn nicht von einer anderen Website aus
aufrufen. Zusätzlich gilt:

- Jede Anfrage an `/api/` mit einer anderen Methode als `GET`, `HEAD` oder `OPTIONS` muss den
  Header `X-MC-Client` tragen (die Apps senden ihre Art: `web`, `desktop`, `ios`, `android`). Ohne
  ihn: `403 csrf` „Missing X-MC-Client header".
- Hat eine solche Anfrage einen `Origin`-Header, muss er zum Host des Hubs passen (der Host von
  `POSTERN_PUBLIC_URL`, oder der `Host` der Anfrage, oder `X-Forwarded-Host` mit
  `POSTERN_TRUST_PROXY`). Sonst: `403 csrf` „Cross-origin request rejected".
- Ein Endpunkt akzeptiert einen einfachen HTML-Formular-Post ohne den Header,
  `POST /api/v1/auth/app-code/redirect`, und das nur mit einem Same-Origin-`Origin` (und
  `Sec-Fetch-Site: same-origin`, wenn der Browser es sendet).
- Der WebSocket akzeptiert nur Browser-Verbindungen vom selben Ursprung.

Ein Reverse-Proxy muss deshalb den `Host`-Header unverändert durchreichen (oder
`X-Forwarded-Host` setzen, mit `POSTERN_TRUST_PROXY` an). Siehe [Reverse-Proxy](../reach/reverse-proxy.md).

## Fehler

Jeder Fehler hat einen Status außerhalb von 2xx und diesen Body:

```json
{"error": {"code": "csrf", "message": "Missing X-MC-Client header"}}
```

`message` ist für Menschen gedacht und kann in den Apps angezeigt werden. `details` ist bei
manchen Codes vorhanden (zum Beispiel `{"setupCode": true}`, wenn der Setup-Code fehlt). Die Codes:

| Code | Typischer Status | Bedeutung |
|---|---|---|
| `invalid_request` | 400 | Die Anfrage ist fehlerhaft oder ein Wert ist ungültig. |
| `unauthorized` | 401 | Nicht angemeldet, oder die Sitzung ist abgelaufen. |
| `forbidden` | 403 | Nicht erlaubt (zum Beispiel kein Administrator, oder ein falscher Setup-Code). |
| `not_found` | 404 | Diese Ressource gibt es für diesen Nutzer nicht. |
| `conflict` | 409 | Der Zustand erlaubt es nicht (zum Beispiel „This Hub is already set up"). |
| `gone` | 410 | Der Sync-Cursor ist abgelaufen: Lade ein frisches Bootstrap. |
| `too_large` | 413 | Body oder Upload zu groß. |
| `rate_limited` | 429 | Zu viele Versuche, siehe `Retry-After`. |
| `totp_required` | 401 | Die Anmeldung braucht einen TOTP- oder Wiederherstellungscode. |
| `setup_required` | | Der Hub hat noch keinen Administrator. |
| `auth_failed` | 422 | Ein Mail-Anbieter hat die Zugangsdaten abgelehnt. |
| `provider_error` | 422, 502 | Ein Mail-Anbieter oder Identitätsanbieter ist ausgefallen oder nicht erreichbar. |
| `not_configured` | 404 | Eine Funktion ist auf diesem Hub nicht eingerichtet (zum Beispiel Single Sign-on). |
| `csrf` | 403 | Der Header `X-MC-Client` fehlt, oder die Anfrage kommt von einem anderen Ursprung. |
| `reauth_required` | 403 | Bestätige zuerst mit dem Passwort, oder melde dich neu an. |
| `not_implemented` | 501 | Den Endpunkt gibt es im Protokoll, aber dieser Hub stellt ihn nicht bereit. |
| `internal` | 500 | Ein unerwarteter Fehler. Der Hub protokolliert die Ursache, die Antwort sagt nur „Internal server error". |

## Ratenlimits

Ratenlimits gelten nur für die öffentlichen Anmelde-Endpunkte, pro Client-IP (siehe
[Client-IP hinter einem Proxy](../configuration.md#client-ip-hinter-einem-proxy)) oder pro Konto.
Jedes ist ein Token-Bucket: ein Schub, danach ein weiterer Versuch pro Intervall. Über dem Limit
antwortet der Hub mit `429 rate_limited` „Too many attempts. Please wait a moment and try again."
und einem `Retry-After`-Header in Sekunden. Die Buckets liegen im Arbeitsspeicher und werden beim
Neustart des Hubs zurückgesetzt.

| Limit | Gilt für | Schub | Danach einer pro |
|---|---|---|---|
| Anmeldung pro IP | `POST /auth/login`, `POST /auth/passkeys/login/finish` | 20 | 15 s |
| Fehlgeschlagene Anmeldungen pro Konto | Falsches Passwort oder falsches TOTP bei der Anmeldung, und falsche Bestätigungen des Passworts | 5 | 1 min |
| Einrichtung und Registrierung pro IP | `POST /setup`, `POST /auth/register` | 5 | 1 min |
| Verbindungsanfragen pro IP | `POST /pairing/claim` | 10 | 30 s |
| Begleitgeräte pro Nutzer | `POST /devices/current/companions` | 5 | 1 min |
| Andere öffentliche Endpunkte pro IP | `GET /auth/invites/{code}`, `POST /auth/app-token`, `GET /auth/oidc/start`, `POST /auth/passkeys/login/begin` | 30 | 5 s |
| TOTP-Einrichtung pro Nutzer | `POST /account/totp/enable` | 5 | 1 min |

Eine erfolgreiche Anmeldung setzt den Zähler des Kontos zurück.

## Hub-Infos

`GET /api/v1/info` braucht keine Anmeldung. Die Apps rufen es zuerst auf, um den Hub kennenzulernen.
Auch Health-Checks und `postern-hub doctor` verwenden es. Ein neuer Hub mit gesetzter
`POSTERN_PUBLIC_URL` antwortet:

```json
{
  "name": "Postern",
  "version": "0.1.0",
  "apiVersion": 1,
  "capabilities": ["calendarInvites", "followUp", "imageProxy", "invites", "pairing", "passkeys", "rules", "screener", "search", "sendLater", "sendWithDraft", "snooze", "splits", "templates", "totp", "undoSend", "webPush"],
  "setupRequired": true,
  "setupCodeRequired": true,
  "publicUrl": "https://mail.example.com",
  "auth": {"password": true, "passkeys": true, "oidc": null, "registration": "invite"},
  "webPushPublicKey": "BCh2eWrlhwFeFe633aA6Ic7oiFV936RosJbbr1i8RzkNDdSA2qz_-JXongLGdJRBcQS5AyWUlmNbhHdexDO3e38"
}
```

| Feld | Bedeutung |
|---|---|
| `name` | Der Name des Hubs (Admin-Bereich), standardmäßig `Postern`. |
| `version` | Die Version des Hubs. |
| `apiVersion` | Hauptversion der API, `1`. |
| `capabilities` | Funktionen, die dieser Hub anbietet, sortiert. Siehe [Capabilities](capabilities.md). |
| `setupRequired` | `true`, bis der erste Administrator existiert. |
| `setupCodeRequired` | Vorhanden (`true`), solange die Einrichtung aussteht und die Anfrage nicht direkt vom eigenen Rechner des Hubs kommt. |
| `publicUrl` | `POSTERN_PUBLIC_URL`, oder `null`. |
| `auth.password` | Immer `true`. |
| `auth.passkeys` | `true`, wenn der Hub über HTTPS oder über `localhost` mit einem Domainnamen erreicht wird (WebAuthn braucht beides). |
| `auth.oidc` | `{"name": "<Beschriftung der Schaltfläche>"}` mit Single Sign-on, sonst `null`. |
| `auth.registration` | `invite` (Leute treten mit einer Einladung bei) oder `closed`. |
| `webPushPublicKey` | Der VAPID-Schlüssel für Browser-Benachrichtigungen, oder `null`. |

Eine Geräte-Engine (Desktop-Direktmodus) beantwortet dieselbe Anfrage lokal mit den Infos des Hubs
plus `mode: "engine"`, `hubUrl`, `hubOnline` und `pendingChanges`.

## Synchronisierung und der WebSocket

Die Apps halten ihre Daten mit drei Bausteinen aktuell:

1. `GET /api/v1/sync/bootstrap` liefert einen Schnappschuss von allem außer den Thread-Listen
   (Nutzer, Gerät, Einstellungen, Postfächer, Ordner, Identitäten, Spaces, Tags, Regeln, Splits,
   Vorlagen, Entwürfe, Postausgang, Markierungen, Absender, Ordnereinstellungen) und einen `cursor`.
2. `GET /api/v1/sync/changes?cursor=N&limit=1000` liefert die Änderungen seit dem Cursor, die
   ältesten zuerst, mit `hasMore`. Ein zu alter Cursor beantwortet `410 gone`: Lade ein neues
   Bootstrap.
3. `GET /api/v1/ws` ist ein WebSocket, der meldet, wann Änderungen abzuholen sind.

WebSocket-Nachrichten sind JSON-Objekte mit einem `type`:

| Richtung | Typ | Bedeutung |
|---|---|---|
| Client → Hub | `auth` | `{"type":"auth","token":"..."}`, die erste Nachricht von nativen Apps (Browser verwenden das Cookie). Muss innerhalb von 10 Sekunden eintreffen. |
| Client → Hub | `ping` | Wird alle 30 Sekunden gesendet. Eine Verbindung, die 2 Minuten still ist, wird geschlossen. |
| Hub → Client | `hello` | Nach der Authentifizierung einmal: der aktuelle `cursor`, `serverTime` und `deviceId`. |
| Hub → Client | `changes` | Das Änderungsprotokoll ist bis `cursor` vorgerückt: Hole `/sync/changes` ab. |
| Hub → Client | `notification` | Eine Benachrichtigung zum Anzeigen (neue E-Mail, Nachfassen, Zurückstellen, fehlgeschlagenes Senden, System). |
| Hub → Client | `pairing.request` | Ein neues Gerät bittet darum, verbunden zu werden: Bestätige oder lehne es ab. |
| Hub → Client | `session.revoked` | Dieses Gerät wurde abgemeldet. |
| Hub → Client | `hub.updating` | `{"version": "…", "updating": true}`: Der Hub startet gleich neu (ein Update oder ein anderes Herunterfahren); `updating: false`, wenn ein Update nicht installiert wurde. |
| Hub → Client | `pong` | Antwort auf `ping`. |
| Hub → Client | `error` | Zum Beispiel ein Authentifizierungsfehler, gefolgt vom Close-Code `4401`. |
| Engine → Client | `engine.status` | Nur im Direktmodus: ob der Hub erreichbar ist und wie viele lokale Änderungen warten. |

Ein Reverse-Proxy muss WebSocket-Upgrades auf `/api/v1/ws` durchlassen.

## Endpunkte

Zugriff: **public** (keine Anmeldung), **user** (jeder angemeldete Nutzer), **admin**
(Administratoren). Alle Pfade beginnen mit `/api/v1`.

### Hub, Einrichtung und Anmeldung

| Methode und Pfad | Zugriff | Zweck |
|---|---|---|
| `GET /info` | public | Name des Hubs, Version, Capabilities und Anmeldeoptionen. |
| `POST /setup` | public | Den ersten Administrator anlegen (nur solange `setupRequired`; braucht den Setup-Code von einem anderen Rechner). |
| `POST /auth/login` | public | Mit E-Mail-Adresse und Passwort anmelden (und TOTP oder einem Wiederherstellungscode). |
| `POST /auth/logout` | user | Dieses Gerät abmelden. |
| `GET /auth/session` | user | Der aktuelle Nutzer und das Gerät. |
| `POST /auth/passkeys/login/begin`, `POST /auth/passkeys/login/finish` | public | Mit einem Passkey anmelden. |
| `GET /auth/oidc/start`, `GET /auth/oidc/callback` | public | Weiterleitung und Rückkehr beim Single Sign-on. |
| `POST /auth/app-code` | user | Anmeldung im Browser für eine App: stellt ein einmaliges Ticket aus (kann das Passwort erneut verlangen). |
| `POST /auth/app-code/redirect` | user | HTML-Formular-Post, der mit dem Code zur App weiterleitet. |
| `POST /auth/app-token` | public | Die App tauscht den Code und den PKCE-Verifier gegen ein Gerätetoken. |
| `GET /auth/invites/{code}` | public | Eine Einladung nachschlagen. |
| `POST /auth/register` | public | Ein Konto mit einer Einladung anlegen. |
| `GET /auth/local` | public | Nur Geräte-Engines: die lokale App an der Engine anmelden. |

### Geräte verbinden

| Methode und Pfad | Zugriff | Zweck |
|---|---|---|
| `POST /pairing` | user | Einen Verbindungscode und QR-Code erzeugen (5 Minuten gültig). |
| `POST /pairing/claim` | public | Das neue Gerät fordert einen Code ein. |
| `GET /pairing/claims/{claimId}` | public | Das neue Gerät fragt (mit seinem Poll-Token) auf Bestätigung ab. |
| `POST /pairing/claims/{claimId}/approve`, `.../deny` | user | Das neue Gerät bestätigen oder ablehnen. |

### Konto, Geräte und Einstellungen

| Methode und Pfad | Zugriff | Zweck |
|---|---|---|
| `PATCH /account` | user | Namen oder Anmelde-E-Mail-Adresse ändern. |
| `DELETE /account` | user | Das eigene Konto löschen. |
| `POST /account/password` | user | Das Passwort ändern. |
| `POST /account/totp/setup`, `.../enable`, `.../disable` | user | TOTP einrichten, einschalten oder ausschalten. `setup` braucht `password` (oder `code`), wenn die Anmeldung länger als 10 Minuten her ist. |
| `GET /account/passkeys`, `POST /account/passkeys/register/begin`, `.../finish`, `DELETE /account/passkeys/{id}` | user | Passkeys auflisten, hinzufügen und entfernen. `begin` braucht `password` (oder `code`), wenn die Anmeldung länger als 10 Minuten her ist. |
| `GET /account/security-events` | user | Dein Sicherheitsprotokoll. |
| `GET /account/export` | user | Die Daten deines Kontos exportieren. |
| `GET /devices` | user | Deine angemeldeten Geräte. |
| `PATCH /devices/{id}`, `DELETE /devices/{id}` | user | Ein Gerät umbenennen oder abmelden. |
| `POST /devices/current/push`, `DELETE /devices/current/push` | user | Den Push-Kanal dieses Geräts registrieren oder entfernen (Web Push, Relay, UnifiedPush). |
| `POST /devices/current/companions` | user (nur Sitzungen der iPhone-App) | Ein Begleitgerät anmelden (`{"client":"watchos","deviceName":"Apple Watch"}`). Antwortet mit `201` und einem `AuthResult` samt Token. Das Begleitgerät wird mit `parentId` aufgelistet, bekommt nie Zugangsdaten für Postfächer und wird mit seinem iPhone abgemeldet. Capability `companionDevices`. |
| `GET /settings`, `PATCH /settings` | user | Konto- und Geräteeinstellungen (siehe [Capabilities](capabilities.md#einstellungsmodell)). |
| `GET /sync/bootstrap`, `GET /sync/changes` | user | Synchronisierung, siehe oben. |
| `GET /ws` | public (authentifiziert sich selbst) | Der WebSocket. |

### Administration

| Methode und Pfad | Zugriff | Zweck |
|---|---|---|
| `GET /admin/status` | admin | Version, Laufzeit, Speicherplatz, Nutzer, TLS, Relay, letztes Backup, Warnungen. |
| `PATCH /admin/settings` | admin | Name des Hubs und Registrierung (`invite` oder `closed`). |
| `GET /admin/users`, `PATCH /admin/users/{id}`, `DELETE /admin/users/{id}` | admin | Nutzer auflisten, Rolle ändern oder deaktivieren, löschen. |
| `POST /admin/users/{id}/reset-password` | admin | Ein temporäres Passwort ausstellen. |
| `GET /admin/invites`, `POST /admin/invites`, `DELETE /admin/invites/{id}` | admin | Einladungen verwalten. |
| `GET /admin/providers`, `PUT /admin/providers/google`, `PUT /admin/providers/microsoft` | admin | Zugangsdaten der Google- und Microsoft-App. |
| `GET /admin/sync-health` | admin | Sync-Zustand und Fehler jedes Postfachs. |

### Postfächer

| Methode und Pfad | Zugriff | Zweck |
|---|---|---|
| `POST /mailboxes/discover` | user | Den Anbieter und die Servereinstellungen für eine Adresse finden. |
| `GET /mailboxes`, `POST /mailboxes` | user | Postfächer auflisten, eins hinzufügen (der Hub testet zuerst die Verbindung). |
| `PATCH /mailboxes/{id}`, `DELETE /mailboxes/{id}` | user | Name, Farbe, Benachrichtigungen, Reihenfolge, Pause ändern, entfernen (beim Anbieter wird nichts gelöscht). |
| `PUT /mailboxes/{id}/credentials` | user | Neues Passwort oder Token. |
| `POST /mailboxes/{id}/resync` | user | Vollständige erneute Synchronisierung. |
| `POST /mailboxes/check` | user | Jetzt auf neue E-Mails prüfen. |
| `POST /mailboxes/oauth/start` | user | Die Anmeldung bei Google oder Microsoft starten. |
| `GET /oauth/callback/google`, `GET /oauth/callback/microsoft` | public | Rückkehr von der Anmeldung beim Anbieter. |
| `POST /mailboxes/oauth/device/start`, `GET /mailboxes/oauth/device/{flowId}` | user | Anmeldung bei Microsoft mit Gerätecode. |
| `GET /mailboxes/{id}/snapshot` | user | Eine Geräte-Engine kopiert die Nachrichtenliste des Hubs für ihren ersten Download. |
| `POST /mailboxes/{id}/shared` | user | Ein freigegebenes oder delegiertes Microsoft-Postfach hinzufügen `{email, displayName?}`, das die Anmeldung von Postfach `{id}` nutzt. |
| `GET /mailboxes/{id}/aliases` | user | Die „Senden als“-Adressen, die der Anbieter für das Postfach kennt. |
| `POST /mailboxes/{id}/contacts/sync` | user | Das Adressbuch beim Anbieter erneut lesen. |
| `GET /vault/mailboxes`, `PUT /vault/mailboxes/{id}` | user | Direktmodus: Zugangsdaten für Postfächer für die eigenen Geräte des Nutzers, und Zugangsdaten, die ein Gerät offline hinzugefügt hat. |

### Lesen und Organisieren

| Methode und Pfad | Zugriff | Zweck |
|---|---|---|
| `GET /threads` | user | Thread-Liste für eine Ansicht, einen Ordner, einen Tag oder eine Suche (`q`). Eine Unterhaltung, in der du etwas gesendet hast, trägt `sentAt`, `sentMessageId` und `sentSnippet` (deine neueste gesendete Nachricht); `view=sent` sortiert nach `sentAt`, Antworten verschieben sie also nicht. |
| `GET /threads/{id}` | user | Eine Unterhaltung mit ihren Nachrichten. |
| `GET /threads/lookup` | user | Einen Thread über den Header `Message-ID` finden. |
| `POST /threads/{id}/cleanup` | user | Unterhaltung aufräumen: Nachrichten, die in späteren vollständig zitiert sind, in den Papierkorb verschieben (`dryRun` listet sie nur auf). |
| `GET /nudges`, `POST /nudges/{threadId}/dismiss` | user | Vorschläge „Noch keine Antwort“ zu gesendeten E-Mails; einen verwerfen. |
| `GET /counts` | user | Zähler für ungelesene und alle Nachrichten. |
| `GET /messages/{id}`, `GET /messages/{id}/body`, `GET /messages/{id}/raw` | user | Metadaten einer Nachricht, bereinigter Text, Originalquelltext. `body?format=text` liefert nur den reinen Text. Der Text trägt `quoteLine` (erste Zeile des zitierten Verlaufs in `text`), `encrypted` (`smime` oder `pgp`, wenn der Hub die Nachricht nicht lesen kann) und `signature` (PGP- oder S/MIME-Prüfung: `kind`, `status` valid, invalid, untrusted oder unknownKey, `signer`, `email`, `keyId`, `detail`). In `html` markiert ein Element mit `data-quote` den Anfang des zitierten Verlaufs, und jeder http(s)-Link hat `data-host` (wohin er führt) und, wenn sein Text eine andere Domain zeigt, `data-mismatch`. |
| `GET /messages/{id}/headers` | user | Woher sie kam (mailed-by, signed-by, SPF/DKIM/DMARC, TLS) und jede Header-Zeile. |
| `POST /messages/{id}/read-receipt` | user | Eine Anfrage nach einer Lesebestätigung beantworten: `{send: true}` sendet sie, `false` merkt sich nur die Antwort. |
| `POST /messages/{id}/react` | user | Eine Emoji-Reaktion senden `{emoji}`. |
| `GET /message-source` | user | Direktmodus: der gespeicherte Quelltext einer Nachricht über `Message-ID`. |
| `GET /attachments/{id}` | public mit signiertem Link, sonst user | Einen Anhang herunterladen. Dateien in `winmail.dat` erscheinen als eigene Anhänge. |
| `GET /attachments/{id}/message` | user | Eine angehängte Nachricht (`message: true`) als `EmbeddedMessage`, mit eigenem bereinigtem Text, eigener Signatur und eigenen Anhängen (IDs `<id>~<n>`). `?remote=load` lädt ihre Bilder. |
| `GET /messages/{id}/attachments.zip` | user | Alle Anhänge, die nicht im Text stehen, als eine ZIP-Datei mit dem Betreff als Namen. |
| `GET /proxy/image` | public mit signiertem Link | Ein externes Bild über den Hub laden. |
| `GET /proxy/site-icon?site=` | angemeldet | Das Symbol der Website einer Firma für Absenderbilder, vom Hub geholt. |
| `GET /proxy/bimi` | public mit signiertem Link | Das BIMI-Logo einer Absenderdomain. |
| `GET /proxy/remote?url=` | user | Ein externes Bild, das der Hub für eine Geräte-Engine holt (`imagesThroughHub`). |
| `GET /search/suggest` | user | Suchvorschläge. |
| `POST /commands` | user | Als gelesen markieren, markieren, archivieren, verschieben, taggen, zurückstellen, anheften, stummschalten, nachfassen und weitere Aktionen, in Stapeln. `folder.markAllRead` und `view.markAllRead` antworten mit `data.messageIds`, den dabei gelesenen Nachrichten, damit eine App das rückgängig machen kann. |
| `GET /folders`, `POST /folders`, `PATCH /folders/{id}`, `GET /folder-prefs` | user | Ordner und Ordnereinstellungen. |
| `POST /folders/{id}/export` | user | `{url}`: ein signierter Link, 10 Minuten gültig, zu `GET /exports/{id}`, das den Ordner als mboxrd-Datei (`application/mbox`) streamt. |
| `GET /exports/{id}` | public mit signiertem Link | Einen Ordner-Export herunterladen. |
| `POST /import` | user | Einen Import starten `{folderId, format}` (`mbox` oder `eml`; `pst` antwortet 400) → `ImportJob` (201). |
| `PUT /import/{id}/data?offset=`, `POST /import/{id}/files` | user | Das nächste mbox-Stück hochladen (bis 32 MiB; 409 mit `received`, wenn der Offset nicht passt) oder eine `.eml`-Datei (bis 50 MiB). |
| `POST /import/{id}/finish`, `GET /import/{id}`, `DELETE /import/{id}` | user | Die Nachrichten im Hintergrund speichern, den Fortschritt lesen (`state`, `received`, `imported`, `failed`, `total`), abbrechen und den Upload löschen. |
| `GET /tags`, `POST /tags`, `PATCH /tags/{id}`, `DELETE /tags/{id}` | user | Tags. |
| `GET /identities`, `POST /identities`, `PATCH /identities/{id}`, `DELETE /identities/{id}` | user | Absenderidentitäten und Signaturen. |
| `GET /spaces`, `POST /spaces`, `PATCH /spaces/{id}`, `DELETE /spaces/{id}` | user | Spaces. |
| `GET /splits`, `POST /splits`, `PATCH /splits/{id}`, `DELETE /splits/{id}` | user | Tabs des aufgeteilten Posteingangs. |
| `GET /marks`, `POST /marks`, `GET /senders`, `POST /senders` | user | Zustand pro Nachricht (zurückgestellt, angeheftet, stummgeschaltet, Nachfassen, Screener) und Entscheidungen pro Absender. |
| `GET /contacts`, `GET /contacts/{id}`, `PATCH /contacts/{id}` | user | Kontakte. |
| `GET /contacts/lookup?email=` | user | Die Personenkarte zu einer Adresse. |

### Verfassen und Senden

| Methode und Pfad | Zugriff | Zweck |
|---|---|---|
| `POST /uploads`, `GET /uploads/{id}` | user | Anhänge für einen Entwurf hochladen und abrufen. |
| `POST /compose/prefill` | user | Inhalte für Antworten, Allen antworten und Weiterleiten. |
| `POST /compose/identity` | user | Die Absenderidentität für eine neue E-Mail vorschlagen: `{to, mailboxId?}` → `{identityId}`. Der Wert ist `null`, wenn es keinen Sendeverlauf dafür gibt (und kein `mailboxId` angegeben wurde). |
| `GET /drafts`, `POST /drafts`, `PUT /drafts/{id}`, `DELETE /drafts/{id}` | user | Entwürfe. |
| `POST /drafts/{id}/send` | user | Senden (mit Senden rückgängig machen und Später senden). |
| `GET /outbox`, `POST /outbox/{id}/cancel`, `POST /outbox/{id}/send-now`, `POST /outbox/adopt` | user | Der Postausgang. `adopt` übernimmt Sendungen, die ein Gerät offline eingereiht hat. |
| `GET /templates`, `POST /templates`, `PATCH /templates/{id}`, `DELETE /templates/{id}` | user | Vorlagen. |
| `POST /templates/{id}/use` | user | Frische Kopien der Dateien einer Vorlage für einen Entwurf. |
| `GET`, `POST /smime`, `PATCH`, `DELETE /smime/{id}` | user | Signaturzertifikate (S/MIME). `POST` erwartet `{data, password}` (die .p12-Datei, base64); `PATCH` erwartet `{signByDefault}`. Entwürfe haben ein optionales `sign`. |
| `GET /vault/smime` | user | Dasselbe mit privaten Schlüsseln, nur für Geräte-Engines (nie für eine Browser-Sitzung). |
| `POST /cloud-links` | user | Eine große Datei im OneDrive oder Google Drive des Postfachkontos ablegen und einen Link zum Ansehen erhalten. |

### Regeln, Warnungen und KI

| Methode und Pfad | Zugriff | Zweck |
|---|---|---|
| `GET /rules`, `POST /rules`, `PATCH /rules/{id}`, `DELETE /rules/{id}` | user | Regeln. |
| `POST /rules/test`, `POST /rules/{id}/apply` | user | Eine Regel an aktuellen E-Mails testen, auf vorhandene E-Mails anwenden. |
| `GET /rules/activity`, `POST /rules/activity/{id}/undo` | user | Regelaktivität und Rückgängigmachen. |
| `GET /rules/settings`, `PUT /rules/settings` | user | Zeitzone, Limits und Aufbewahrung der Regeln. |
| `GET /rules/captured`, `GET /rules/captured/{id}`, `GET /rules/captured/{id}/eml`, `POST /rules/captured/{id}/restore`, `DELETE /rules/captured/{id}` | user | Aufgefangene E-Mails. |
| `GET /rules/queue`, `GET /rules/queue/{id}/eml`, `POST /rules/queue/{id}/retry`, `.../recipients`, `.../restore` | user | Die Sendewarteschlange für Regel-E-Mails. |
| `GET /alerts`, `POST /alerts/{id}/dismiss` | user | Regelalarme. |
| `GET /alerts/channels`, `PUT /alerts/channels`, `POST /alerts/channels/test` | user | Warnkanäle (ntfy, Discord, Gotify). |
| `GET /ai/config`, `PUT /ai/config`, `POST /ai/summarize`, `POST /ai/draft` | user | KI-Assistent. |
| `POST /ai/translate` | user | `{messageId, target}` (eine BCP-47-Sprache) → `{text, sourceLanguage?}`: eine Nachricht übersetzt, ohne zitierten Verlauf. |
| `POST /ai/check` | user | `{messageId}` → `{verdict, score, reason, checkedAt}`: wie wahrscheinlich eine Nachricht Betrug ist. Wird auch bei der Nachricht gespeichert. |

## Geräte-Engines

Im Direktmodus (die Desktop-App mit einem entfernten Hub) spricht die App mit ihrer eigenen
Mail-Engine auf `127.0.0.1`, nicht mit dem Hub. Die Engine bedient dieselben `/api/v1`-Pfade: Die
E-Mail-Routen (Threads, Nachrichten, Befehle, Suche, Zähler, Regeltests) aus ihrer lokalen Kopie,
und alles, was dem Hub gehört (Konto, Geräte, Einstellungen, Regeln, Admin), leitet sie an den Hub
weiter. Solange der Hub nicht erreichbar ist, wendet sie Änderungen lokal an und sendet sie
später. Entwurf: [DIRECT-MODE.md](../../dev/DIRECT-MODE.md).

## Versionierung und Kompatibilität

- Der Pfad trägt die Hauptversion (`/api/v1`), und `/info` meldet `apiVersion: 1`.
  `postern-hub doctor` behandelt einen Server mit einer anderen `apiVersion` als „not a compatible
  Postern Hub".
- Innerhalb einer Hauptversion kommen Felder und Endpunkte hinzu. Clients ignorieren Felder, die
  sie nicht kennen, und der Hub ignoriert unbekannte Felder in Anfragen.
- Optionale Funktionen werden in `capabilities` angekündigt (zum Beispiel `sendWithDraft`, das
  Clients sagt, dass `POST /drafts/{id}/send` den Entwurf in derselben Anfrage annimmt). Clients
  prüfen die Liste, bevor sie so eine Funktion verwenden.
- Der Entwicklervertrag für beide Seiten ist [CONTRACT.md](../../dev/CONTRACT.md). Die Liste der
  Routen mit ihrer Zugriffsstufe ist `ENDPOINTS` am Ende von `packages/protocol/src/index.ts`.
