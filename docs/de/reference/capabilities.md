---
description: Die Capabilities, die ein Hub in /api/v1/info meldet, was jede bedeutet, was jeder Mail-Anbieter unterstützt und wie Einstellungen für dein Konto, jedes Gerät und den ganzen Hub gespeichert werden.
sidebar: Capabilities und Einstellungen
---

# Capabilities und Einstellungen

Diese Seite listet die Funktionen auf, die ein Hub den Apps meldet, die Unterschiede zwischen
Mail-Anbietern, die das Verhalten von Postern ändern, und wo jede Einstellung liegt. Nutze sie,
wenn in einer App eine Funktion fehlt, wenn sich ein Postfach anders verhält als ein anderes oder
wenn du mit der [HTTP-API](api.md) arbeitest.

## Hub-Capabilities

Jeder Hub beantwortet `GET /api/v1/info` mit einer Liste `capabilities`. Die Apps lesen sie, um zu
entscheiden, welche Funktionen sie zeigen. Die Liste ist alphabetisch sortiert. Der Hub baut sie bei
jeder Anfrage neu auf. Eine Änderung der Konfiguration zeigt sich also nach dem Neustart, der sie
übernimmt.

```sh
curl -s http://127.0.0.1:8080/api/v1/info
```

```json
{
  "name": "Postern",
  "version": "0.1.0",
  "apiVersion": 1,
  "capabilities": [
    "calendarInvites", "followUp", "imageProxy", "invites", "pairing", "passkeys",
    "rules", "screener", "search", "sendLater", "sendWithDraft", "snooze", "splits",
    "templates", "totp", "undoSend", "webPush"
  ],
  "setupRequired": false,
  "publicUrl": "https://mail.example.com",
  "auth": { "password": true, "passkeys": true, "oidc": null, "registration": "invite" },
  "webPushPublicKey": "BExample..."
}
```

Dieses Beispiel ist gekürzt, und seine Versionsnummer ist erfunden. Die vollständige Antwort ist
auf der Seite [HTTP-API](api.md) beschrieben.

### Immer vorhanden

Diese Capabilities gehören zu jedem Hub. Nichts in der Konfiguration schaltet sie aus.

| Capability | Bedeutung |
|---|---|
| `totp` | Die Anmeldung in zwei Schritten mit einer Authenticator-App ist verfügbar. |
| `pairing` | Neue Geräte können sich durch Verbinden anmelden (QR-Code oder kurzer Code). Siehe [Geräte verbinden](../apps/pairing.md). |
| `invites` | Admins können Leute mit einem Einladungslink einladen. |
| `search` | Volltextsuche in den E-Mails, die der Hub speichert. |
| `rules` | Regeln (Automatisierung) sind verfügbar. |
| `splits` | Tabs des aufgeteilten Posteingangs. |
| `screener` | Der Screener für Erstabsender. |
| `sendLater` | Zeitgesteuertes Senden. |
| `undoSend` | Das Senden wartet ein paar Sekunden, damit du eine Nachricht zurückholen kannst. |
| `snooze` | Unterhaltungen zurückstellen. |
| `followUp` | Erinnerungen zum Nachfassen bei gesendeten E-Mails. |
| `templates` | Gespeicherte Nachrichtenvorlagen. |
| `imageProxy` | Externe Bilder werden über den Hub geladen, damit Absender deine IP-Adresse nicht sehen. |
| `calendarInvites` | Kalendereinladungen in E-Mails werden angezeigt und lassen sich beantworten. |
| `sendWithDraft` | `POST /api/v1/drafts/{id}/send` akzeptiert den Inhalt des Entwurfs in derselben Anfrage. |
| `mailboxSets` | Der Parameter `mailbox` von `GET /api/v1/threads` und `GET /api/v1/counts` nimmt mehrere Postfach-IDs, durch Kommas verbunden. Eine Geräte-Engine führt sie immer auf, egal was ihr Hub tut. |
| `companionDevices` | Die iPhone-App kann ihre Apple Watch direkt anmelden (`POST /api/v1/devices/current/companions`). Ohne sie verbindet das iPhone die Watch stattdessen. |

### Nur bei Konfiguration vorhanden

| Capability | Vorhanden, wenn | Konfigurieren mit |
|---|---|---|
| `passkeys` | Die Adresse des Hubs HTTPS mit einem Domainnamen ist, oder `localhost` (oder ein Name, der auf `.localhost` endet, oder eine Loopback-Adresse). Eine IP-Adresse wie `192.168.1.20` genügt nie, weil Passkeys einen Domainnamen brauchen. Die Adresse ist `POSTERN_PUBLIC_URL`, oder die Adresse der Anfrage, wenn sie nicht gesetzt ist. | [`POSTERN_PUBLIC_URL`](../configuration.md#kern) und HTTPS |
| `oidc` | Sowohl `POSTERN_OIDC_ISSUER` als auch `POSTERN_OIDC_CLIENT_ID` sind gesetzt. `auth.oidc.name` trägt dann die Beschriftung der Schaltfläche. | [Single Sign-on](../configuration.md#single-sign-on-oidc) |
| `webPush` | Der Hub hat ein Web-Push-Schlüsselpaar (VAPID). Er legt beim ersten Start eins an und behält es, deshalb ist die Capability bei fast jedem Hub vorhanden. Schlägt das Anlegen oder Laden des Schlüssels fehl, schreibt der Hub `web push unavailable` ins Log und lässt sie weg. | nichts |
| `relayPush` | `POSTERN_RELAY_URL` ist gesetzt. | [Push-Relay](../relay.md) |
| `gmailOAuth` | Ein Google-OAuth-Client ist eingerichtet: sowohl `POSTERN_GOOGLE_CLIENT_ID` als auch `POSTERN_GOOGLE_CLIENT_SECRET` in der Umgebung, oder eine im Admin-Bereich gespeicherte Client-ID. | [Gmail](../providers/gmail.md) |
| `microsoftOAuth` | Eine Microsoft-Client-ID ist eingerichtet: `POSTERN_MICROSOFT_CLIENT_ID` in der Umgebung, oder eine im Admin-Bereich gespeicherte Client-ID. | [Microsoft](../providers/microsoft.md) |

### Nicht angekündigt

| Capability | Zustand |
|---|---|
| `ai` | Im Protokoll für den optionalen KI-Assistenten definiert (dein eigener API-Schlüssel). Der aktuelle Hub fügt sie nie zur Liste hinzu: Nichts im Code registriert sie. Die Web-App zeigt deshalb in den Einstellungen **KI-Assistent ist für deinen Hub nicht eingeschaltet**, und die KI-Schaltflächen im Lesebereich und im Verfassen-Fenster bleiben verborgen. Die Endpunkte `/api/v1/ai/...` gibt es, aber die Apps nutzen sie nicht, solange die Capability fehlt. Es gibt keine Einstellung und keine Variable, die sie einschaltet. |

> [!NOTE]
> Die Meldung der Web-App unter **KI-Assistent ist für deinen Hub nicht eingeschaltet** sagt, dass
> ein Hub-Admin ihn einschalten kann. In der aktuellen Version gibt es dafür keinen Weg.

### Was die Apps lesen

Die meisten Capabilities beschreiben den Hub. Die Apps prüfen nicht jede einzelne. In den
aktuellen Apps:

| Die App prüft | Um zu entscheiden |
|---|---|
| `ai` | ob der KI-Assistent angezeigt wird (zusammen mit deiner Kontoeinstellung **aiEnabled**) |
| `sendWithDraft` | ob der Inhalt des Entwurfs mit der Sendeanfrage mitgeschickt wird. Wird ignoriert, wenn die App mit einer Geräte-Engine spricht (siehe unten). |
| `auth.passkeys` | ob Passkeys unter **Einstellungen → Konto** angeboten werden |
| `webPushPublicKey` | ob sich Browser-Benachrichtigungen einschalten lassen |
| `auth.oidc` | ob die Schaltfläche für Single Sign-on angezeigt wird |

### Geräte-Engines

Die Desktop- und Mobil-Apps betreiben im Direktmodus ihre eigene Mail-Engine. Die Engine
beantwortet auch `/api/v1/info`. Sie kopiert die Liste `capabilities` des Hubs, an den sie
angebunden ist, und ergänzt diese Felder:

| Feld | Bedeutung |
|---|---|
| `mode` | `"engine"` (ein Hub antwortet `"hub"` oder lässt es weg) |
| `hubUrl` | der Hub, zu dem diese Engine gehört |
| `engineVersion` | die Version der Engine |
| `hubOnline` | ob der Hub gerade erreichbar ist |
| `pendingChanges` | wie viele lokale Änderungen darauf warten, an den Hub gesendet zu werden |

Siehe [Offline- und Direktmodus](../apps/offline.md).

## Mail-Anbieter

Jedes Postfach wird von einem von vier Anbietertypen bedient. Sie unterscheiden sich darin, was
der Anbieter selbst speichern kann und wie schnell der Hub von neuen E-Mails erfährt.

| | IMAP und SMTP | Gmail (Google-API) | Microsoft (Graph) | JMAP |
|---|---|---|---|---|
| Eine Nachricht kann in mehreren Ordnern (Labels) liegen | nein | ja | nein | ja |
| Der Anbieter speichert gesendete E-Mails selbst | nur die Server von Gmail | ja | ja | ja |
| Live-Updates (Watch) | IMAP IDLE; aus, wenn der Server IDLE nicht unterstützt | IMAP-IDLE-„Türklingel" auf `imap.gmail.com:993`; aus, wenn IMAP für das Konto deaktiviert ist | IMAP-IDLE-„Türklingel" auf `outlook.office365.com:993`; aus, wenn IMAP für das Postfach oder den Tenant deaktiviert ist | Push (EventSource) |
| Regelmäßiges Sync-Intervall | 2 Minuten | 10 Sekunden | 45 Sekunden | 5 Minuten |
| Thread-IDs des Anbieters | nur die Server von Gmail (`X-GM-THRID`) | ja | ja | ja |
| Eigene Keywords (für Tags verwendet) | ja | nein (Tags verwenden Labels) | ja (Kategorien) | ja |
| Ordner anlegen | ja | ja | ja | ja |

Was das für dich bedeutet:

- **Verschieben und Labels.** Wo eine Nachricht in mehreren Ordnern liegen kann, behält sie beim
  Hinzufügen eines Ordners die anderen. Bei IMAP und Microsoft liegt jede Nachricht in genau einem
  Ordner, ein Verschieben ändert also, wo sie liegt.
- **Gesendete E-Mails.** Wo der Anbieter gesendete E-Mails nicht selbst speichert, lädt der Hub
  nach dem Senden eine Kopie in deinen Ordner „Gesendet" hoch. Deshalb bekommt ein einfacher
  IMAP-Server die Kopie von Postern und Gmail nicht.
- **Live-Updates und Sync-Intervall.** Der Hub synchronisiert jedes Postfach in jedem Fall im
  regelmäßigen Intervall, mit etwas zufälliger Streuung. Live-Updates wecken ihn früher, wenn neue
  E-Mails eintreffen. Sind Live-Updates aus, ist das Intervall die einzige Möglichkeit, wie der Hub
  neue E-Mails bemerkt. Die „Türklingel" bei Gmail und Microsoft ist eine einzelne Verbindung, die
  nur den Posteingang beobachtet. Sie lädt selbst keine E-Mails herunter.
- **Tags.** Tags werden als Keywords oder Labels zum Anbieter geschrieben, wenn der Anbieter eins
  von beiden unterstützt. Andernfalls bleiben sie auf deinem Hub, und andere Mail-Programme sehen
  sie nicht.
- **Threads.** Postern gruppiert Unterhaltungen nach der Thread-ID des Anbieters, wo es eine gibt,
  und immer zusätzlich nach den Headern `Message-ID`, `In-Reply-To` und `References`. Die Header
  funktionieren über alle deine Postfächer hinweg, eine Unterhaltung kann also mehrere umfassen.

Seiten zur Einrichtung der Anbieter: [Gmail](../providers/gmail.md), [Microsoft](../providers/microsoft.md),
[JMAP](../providers/jmap.md), [IMAP](../providers/imap.md).

## Einstellungsmodell

Einstellungen werden auf vier Ebenen gespeichert. Die ersten beiden laufen über den Endpunkt
`/api/v1/settings`, die anderen haben eigene Endpunkte.

| Ebene | Gilt für | Gespeichert | Geändert von |
|---|---|---|---|
| Kontoeinstellungen | dich, auf jedem Gerät | auf dem Hub, pro Nutzer | dir, unter **Einstellungen** in jeder App |
| Geräteeinstellungen | ein angemeldetes Gerät | auf dem Hub, pro Gerät | dir, auf diesem Gerät |
| Deine Einstellungen für Regeln, KI und Warnungen | dich | auf dem Hub, pro Nutzer | dir |
| Hub-Einstellungen | alle auf dem Hub | auf dem Hub | einem Admin, oder der Umgebung |
| Einstellungen der Desktop-App | ein Computer | `desktop.json` auf diesem Computer | **Optionen der Desktop-App** |

### So werden Konto- und Geräteeinstellungen gespeichert

Der Hub speichert nur die Werte, die du geändert hast (Overrides). Er führt sie mit den
Standardwerten zusammen, wenn eine App danach fragt.

- `GET /api/v1/settings` liefert `{"account": {...}, "device": {...}}` mit jedem ausgefüllten
  Schlüssel.
- `PATCH /api/v1/settings` nimmt `{"account": {...}, "device": {...}}` mit nur den Schlüsseln,
  die sich ändern sollen. Jeder Schlüssel wird geprüft. Ein ungültiger Wert lässt die ganze Anfrage
  mit `400` und einer Meldung wie `account.theme must be one of [system light dark]`
  fehlschlagen.
- Wenn du `null` für einen Schlüssel sendest, entfernt das deinen Override, und der Standardwert
  gilt wieder.
- Unbekannte Schlüssel werden ignoriert, damit ein älterer Hub Anfragen einer neueren App annimmt.
- Ein gespeicherter Wert, der nicht mehr gültig ist (zum Beispiel nach einem Downgrade), wird
  übersprungen, und der Standardwert wird verwendet.
- Änderungen erreichen deine anderen Geräte sofort über die Sync-Verbindung.

### Kontoeinstellungen

| Schlüssel | Werte | Standard | Was er steuert |
|---|---|---|---|
| `theme` | `system`, `light`, `dark` | `system` | Erscheinungsbild |
| `accent` | Hex-Farbe, `#rgb` oder `#rrggbb` | `#3b6cf6` | Akzentfarbe |
| `density` | `comfortable`, `compact` | `comfortable` | Dichte der Liste |
| `readingPane` | `right`, `bottom`, `off` | `right` | Wo eine geöffnete Nachricht angezeigt wird |
| `conversationView` | true oder false | `true` | Nachrichten zu Unterhaltungen gruppieren |
| `markReadOnOpen` | `immediately`, `delay`, `never` | `immediately` | Wann eine geöffnete Nachricht als gelesen markiert wird (`delay` sind 2 Sekunden) |
| `undoSendSeconds` | `0`, `5`, `10`, `20`, `30` | `10` | Zeitfenster für **Senden rückgängig** in Sekunden |
| `remoteImages` | `block`, `known`, `allow` | `known` | Externe Bilder: nie, nur von Leuten, denen du geschrieben oder die du erlaubt hast, immer |
| `splitInbox` | true oder false | `false` | **Aufgeteilter Posteingang** |
| `screener` | true oder false | `false` | **Screener** für Erstabsender |
| `swipeLeft` | `archive`, `trash`, `read`, `flag`, `snooze`, `none` | `archive` | Was das Wischen einer Nachricht nach links bewirkt |
| `swipeRight` | wie `swipeLeft` | `read` | Was das Wischen einer Nachricht nach rechts bewirkt |
| `swipeLeftLong`, `swipeRightLong` | `same` oder ein Wert von `swipeLeft` | `same` | Was ein langes (ganzes) Wischen bewirkt; `same` wiederholt das kurze |
| `shortcuts` | `default`, `outlook`, `off` | `default` | Tastenkürzel: die Standardtasten, die Tasten von Outlook oder aus |
| `customShortcuts` | Objekt aus Aktions-ID und Tastenkombination, höchstens 200 Einträge, jeder Name und Wert höchstens 64 Zeichen | `{}` | Deine eigenen Tastenkürzel |
| `notifyMode` | `all`, `vip`, `people`, `none` | `all` | Welche neuen E-Mails dich benachrichtigen (`people`: E-Mails von Personen, keine Newsletter oder automatischen Nachrichten, dazu VIPs) |
| `quietHours` | `{"enabled": bool, "start": "HH:MM", "end": "HH:MM"}` in 24-Stunden-Zeit | aus, `22:00` bis `07:00` | Keine Benachrichtigungen in diesem Zeitraum |
| `notifyPreviewOnMobile` | true oder false | `true` | Absender und Betreff in Benachrichtigungen auf dem Smartphone anzeigen (sie laufen dann über Apple oder Google) |
| `defaultReply` | `reply`, `replyAll` | `reply` | Standardaktion beim Antworten |
| `sendShortcut` | `mod+enter`, `enter` | `mod+enter` | Taste, die sendet (`enter` nur für schnelle Antworten in reinem Text) |
| `afterArchive` | `next`, `previous`, `list` | `next` | Was sich nach dem Archivieren einer Nachricht öffnet |
| `language` | `system` oder ein Sprach-Tag wie `de` oder `pt-BR` | `system` | Sprache der App |
| `timeFormat` | `system`, `12h`, `24h` | `system` | Uhrzeitformat |
| `aiEnabled` | true oder false | `false` | KI-Assistent verwenden (braucht die Capability `ai`, siehe oben) |
| `aiScreening` | `off`, `rate`, `spam` | `off` | Neue E-Mails von Unbekannten vom KI-Anbieter bewerten lassen; `spam` verschiebt klaren Betrug in den Spam |
| `hubMailCopy` | `auto`, `always` | `auto` | **Vollständige Kopie meiner E-Mails auf meinem Hub behalten**. `auto` behält nur eine vollständige Kopie, solange du die Web-App nutzt. Sonst beobachtet der Hub nur deine Posteingänge. Siehe [Speicher und Synchronisierung](../configuration.md#speicher-und-synchronisierung). |
| `timeZone` | eine IANA-Zeitzone oder leer | leer (die des Hubs) | Deine Zeitzone, von den Apps gesetzt; Ruhezeiten und Regelzeiten nutzen sie |
| `stripLinkTracking` | true oder false | `true` | Tracking-Parameter aus Links in empfangenen E-Mails entfernen |
| `warnExternalRecipients` | true oder false | `false` | Beim Verfassen vor Empfängern außerhalb deiner Domain warnen |
| `confirmBeforeSend` | true oder false | `false` | Vor jedem Senden nachfragen |
| `phishingReportAddress` | eine E-Mail-Adresse oder leer | leer | **Phishing melden** leitet die Nachricht auch hierhin weiter (nicht bei Microsoft 365) |
| `sendAndArchive` | true oder false | `false` | Eine Antwort archiviert auch die Unterhaltung |
| `readReceipts` | `ask`, `never` | `ask` | Wie Anfragen nach Lesebestätigungen beantwortet werden |
| `requestReadReceipts` | true oder false | `false` | Neue Nachrichten fordern eine Lesebestätigung an |
| `nudges` | true oder false | `true` | Vorschläge „Noch keine Antwort“ zu gesendeten E-Mails |
| `sortBy` | `date`, `from`, `subject`, `size` | `date` | Wonach E-Mail-Listen sortiert sind |
| `sortOrder` | `desc`, `asc` | `desc` | Richtung der Sortierung |
| `listLayout` | `rows`, `columns` | `rows` | Mailliste als Zeilen oder als Tabelle |
| `listColumns` | eine Liste aus `flag`, `attachment`, `from`, `subject`, `tags`, `date`, `mailbox`, `size` | alle außer `size` | Spalten der Tabelle, in dieser Reihenfolge |
| `dateGroups` | true oder false | `true` | Datumsüberschriften in Listen, die nach Datum sortiert sind |
| `previewLines` | `0` bis `3` | `2` | Vorschauzeilen je Unterhaltung |
| `showAvatars` | true oder false | `true` | Absenderbilder in Listen |
| `snoozeTimes` | `{"morning", "evening", "weekend", "weekendTime"}`; Zeiten `HH:MM`, `weekend` `sat` oder `sun` | `08:00`, `18:00`, `sat`, `09:00` | Uhrzeiten hinter den Auswahlen beim Zurückstellen |

Wo jede Einstellung in der App erscheint, steht unter [Einstellungen](../using/settings.md).

### Geräteeinstellungen

Jedes angemeldete Gerät hat seinen eigenen Satz. Ein Gerät kann nur seine eigenen lesen und ändern.

| Schlüssel | Werte | Standard | Was er steuert |
|---|---|---|---|
| `notifications` | true oder false | `true` | Benachrichtigungen auf diesem Gerät |
| `sound` | true oder false | `true` | Ton bei Benachrichtigungen |
| `cacheDays` | ganze Zahl von 1 bis 3650 | `90` | Für wie viele Tage dieses Gerät E-Mails für die Offline-Nutzung behält |
| `appLock` | true oder false | `false` | Die Desktop- oder Mobil-App mit Biometrie sperren |
| `imagesThroughHub` | true oder false | `false` | Direktmodus: externe Bilder über den Hub laden, solange er erreichbar ist |

### Regeleinstellungen

Pro Nutzer, bei `GET` und `PUT /api/v1/rules/settings`. `PUT` nimmt nur die Felder, die sich ändern
sollen.

| Feld | Werte | Standard | Was es steuert |
|---|---|---|---|
| `timeZone` | eine IANA-Zeitzone wie `Europe/Berlin`, oder leer | leer (die Zeitzone des Hubs, eine Geräte-Engine verwendet ihre eigene) | Zeitzone für zeitbasierte Regelbedingungen. Eine unbekannte Zone schlägt mit `Unknown time zone "..."` fehl. |
| `limits.perRulePerDay` | 1 bis 10000 | `100` | Nachrichten, die eine Regel pro Tag senden darf |
| `limits.perMailboxPerDay` | 1 bis 10000 | `200` | Nachrichten, die Regeln pro Tag von einem Postfach senden dürfen |
| `limits.breakerPerMinute` | 1 bis 1000 | `20` | Mehr Regel-Sendungen als dieser Wert in einer Minute pausieren das Senden von Regeln für das Postfach |
| `limits.breakerPauseMinutes` | 1 bis 1440 | `15` | Wie lange diese Pause dauert |
| `custodyRetentionDays` | 1 bis 3650 | `30` | Wie lange umgeleitete Originale und endgültig gelöschte E-Mails aufbewahrt werden. Aufgefangene E-Mails bleiben, bis du sie löschst. |
| `activityRetentionDays` | 1 bis 3650 | `90` | Wie lange das Aktivitätsprotokoll der Regeln aufbewahrt wird |

Siehe [Limits](../rules/limits.md) und [Aufgefangene E-Mails](../rules/captured-mail.md).

### KI-Einstellungen

Pro Nutzer, bei `GET` und `PUT /api/v1/ai/config`. Der API-Schlüssel wird verschlüsselt gespeichert
und nie zurückgegeben. Die Antwort sagt nur `hasKey`.

| Feld | Werte | Hinweise |
|---|---|---|
| `provider` | `anthropic`, `openai-compatible` | Alles andere schlägt mit `provider must be "anthropic" or "openai-compatible"` fehl. |
| `model` | Modellname | Erforderlich für `openai-compatible`. |
| `baseUrl` | URL | Erforderlich für `openai-compatible`. |
| `apiKey` | dein Schlüssel (nur schreibbar) | |

Diese Einstellungen haben keine Wirkung, solange der Hub `ai` nicht ankündigt.

### Warnkanäle

Pro Nutzer, bei `GET` und `PUT /api/v1/alerts/channels`. Warnungen (zum Beispiel eine pausierte
Sendewarteschlange oder ein Postfach, bei dem du dich neu anmelden musst) können zusätzlich zu
deinen Geräten an ntfy, Discord oder Gotify gehen. Geheimnisse (Tokens, die Webhook-URL von
Discord) sind nur schreibbar: Lässt du eins weg, bleibt es erhalten, ein leerer String löscht es.
Siehe [Warnungen](../rules/alerts.md).

| Kanal | Felder |
|---|---|
| `ntfy` | `enabled`, `server`, `topic`, `token` |
| `discord` | `enabled`, `webhookUrl` |
| `gotify` | `enabled`, `server`, `token` |

### Hub-Einstellungen

Diese gelten für alle auf dem Hub. Admins ändern sie im Admin-Bereich, siehe
[Admin-Bereich](../admin/admin-panel.md).

| Einstellung | Werte | Standard | Endpunkt |
|---|---|---|---|
| Name des Hubs | 1 bis 80 Zeichen nach dem Entfernen von Leerzeichen | bei der Einrichtung festgelegt | `PATCH /api/v1/admin/settings` mit `hubName`. Fehler: `Hub name must not be empty`, `Hub name is too long (max 80 characters)`. |
| Registrierung | `invite`, `closed` | `invite` | `PATCH /api/v1/admin/settings` mit `registration`. Alles andere schlägt mit `registration must be invite or closed` fehl. |
| Google-OAuth-Client | Client-ID und Secret | keiner | `PUT /api/v1/admin/providers/google` |
| Microsoft-OAuth-Client | Client-ID und Tenant | keiner | `PUT /api/v1/admin/providers/microsoft` |

Bei den OAuth-Clients gewinnt die Umgebung: Ist `POSTERN_GOOGLE_CLIENT_ID` (oder
`POSTERN_MICROSOFT_CLIENT_ID`) gesetzt, wird dieser Wert verwendet, und
`GET /api/v1/admin/providers` meldet `"source": "env"`. Ein im Admin-Bereich gespeicherter Client
meldet `"admin"`, und `"none"` heißt, dass keins von beiden gesetzt ist.

Alles andere, was für den ganzen Hub gilt, wird mit Umgebungsvariablen gesetzt. Siehe die
[Konfigurationsreferenz](../configuration.md).

### Einstellungen der Desktop-App

Die Desktop-App speichert ihre eigenen Einstellungen in `desktop.json` in ihrem Datenordner. Sie
werden nicht synchronisiert und erreichen den Hub nicht. Du änderst sie unter **Optionen der
Desktop-App**.

| Einstellung | Standard | Was sie steuert |
|---|---|---|
| Schnell verfassen von überall | aus, kein Tastenkürzel | Ein globales Tastenkürzel, das eine neue E-Mail öffnet |
| Symbol in der Menüleiste | an | Symbol in der Menüleiste (macOS) oder im Infobereich |
| Weiterlaufen | an | Unter Windows und Linux lässt das Schließen des Fensters Postern im Infobereich weiterlaufen |
| Beim Anmelden ausgeblendet starten | an | Beim Öffnen bei der Anmeldung ohne Fenster starten |
| Rechtschreibprüfung | an, Systemsprachen | Rechtschreibprüfung und bis zu 8 Sprachen |
| Zoomstufe | 0 (100 %) | Zoom der App-Fenster |

Dieselbe Datei merkt sich außerdem den Hub, den du verwendest, den Verbindungsmodus, die letzten
Hubs, Fensterpositionen und die lokalen Ports. Anmelde-Tokens werden getrennt in
`hub-tokens.json` gespeichert. Siehe [Desktop-App](../apps/desktop.md).
