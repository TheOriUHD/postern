---
description: Jedes Feld, das das Push-Relay empfängt, speichert und an Apple und Google weitergibt, mit Vorschau an und aus, und was in seinen Logs steht.
sidebar: Was das Relay sieht
---

# Was das Relay sieht

Diese Seite listet genau auf, was durch das Push-Relay läuft, was es behält und was Apple und
Google von ihm bekommen. Sie beschreibt den Code in `hub/internal/platform/push.go` (was der
Hub sendet) und `relay/` (was das Relay damit macht). Den Gesamtablauf findest du unter
[So funktioniert Push](../relay.md).

Die Kurzfassung:

- Das Relay sieht nie deine E-Mails, die Adressen oder Zugangsdaten deiner Postfächer oder
  deine Anmeldung am Hub.
- Ohne Vorschau sagt ein Push nur, dass etwas passiert ist („New mail"), und trägt IDs, mit
  denen die App die Nachricht findet.
- Mit Vorschau (Standard) trägt ein Push zusätzlich Name und Adresse des Absenders, den
  Betreff und die ersten Wörter der Nachricht. Der Hub versiegelt diesen Text für den Schlüssel
  des Geräts, sodass das Relay und Apple oder Google nur „New mail" und einen verschlüsselten
  Block sehen, den die App auf dem Gerät öffnet. Nur ein Gerät ohne Schlüssel (ältere App oder
  Anmeldung) bekommt ihn lesbar.
- Das Relay speichert eine Zeile pro registriertem Hub und nichts über Geräte oder
  Nachrichten.

## Was der Hub sendet

### Bei der Registrierung

Einmal pro Hub und Relay-URL, `POST /v1/register`:

| Feld | Inhalt |
|---|---|
| `hubName` | Der Name deines Hubs aus **Einstellungen → Admin → Dein Hub** (Standard „Postern"). Steuerzeichen werden entfernt, und er wird auf 100 Zeichen gekürzt. |
| `version` | Die Version des Hubs. Auf 64 Zeichen gekürzt. |

Die Anfrage enthält keine Nutzerdaten. Das Relay antwortet mit einer zufälligen Hub-ID und
einem Secret.

### Bei jedem Push

`POST /v1/push` trägt `Authorization: Bearer <secret>`, einen `User-Agent` von
`Postern-Hub/<version>`, die Hub-ID und bis zu 100 Nachrichten, eine pro Gerät:

| Feld | Inhalt |
|---|---|
| `platform` | `ios` oder `android`. |
| `token` | Das Push-Token des Geräts von Apple oder Google. Ohne es lässt sich nichts zustellen. |
| `collapseKey` | Bei neuer Mail die ID der Nachricht (eine Mitteilung je Nachricht). Bei anderen Benachrichtigungen Art und Thread-ID, für die Zahl am Symbol `badge`. |
| `priority` | `high`; `normal` für Pushes, die nichts anzeigen. |
| `payload` | Siehe nächste Tabelle. |

Die Nutzdaten, Feld für Feld:

| Feld der Nutzdaten | Vorschau aus | Vorschau an (Standard) |
|---|---|---|
| `type` | `mail` | `mail` |
| `title` | Ein allgemeiner Titel: „New mail", „Follow-up reminder", „A snoozed conversation is back", „A message could not be sent" oder „Your mail needs attention" | Der Name des Absenders oder seine Adresse, wenn es keinen Namen gibt |
| `subtitle` | wird nicht gesendet | Der Betreff (bis zu 200 Zeichen) oder „(no subject)" |
| `body` | wird nicht gesendet | Die ersten Wörter der Nachricht, Leerraum zusammengefasst (bis zu 240 Zeichen) |
| `senderEmail` | wird nicht gesendet | Die Adresse des Absenders, kleingeschrieben |
| `threadId` | Die ID der Unterhaltung im Hub (eine zufällige ID wie `thr_...`) | gleich |
| `messageIdHeader` | Der `Message-ID`-Header der Nachricht | gleich |
| `badge` | Zahl der ungelesenen Unterhaltungen im Posteingang, wenn der Hub den ganzen Posteingang vorhält | ebenso |
| `mailboxId`, `messageId` | Die IDs des Hubs für Postfach und Nachricht | ebenso |
| `sound` | Der Mitteilungston | ebenso |
| `count` | Nur bei einer Sammelmitteilung über viele neue Nachrichten: wie viele | ebenso |

**Versiegelte Vorschauen.** Bei einem Gerät mit Schlüssel (die Apps für iPhone, iPad und
Android) ist `title` der allgemeine Titel, und `subtitle`, `body`, `senderEmail`,
`messageIdHeader` und der echte Titel reisen nur in `sealed`, verschlüsselt für dieses Gerät.
Die Spalte **Vorschau an** zeigt, was das Gerät nach dem Öffnen sieht.

Außer für Mail sendet der Hub einen `badge`-Push (nur die Zahl am Symbol, wenn du Mails anderswo
liest) und, bei Konten mit Verschlüsselungspasswort, einen stillen `wake`-Push, der die App
bittet, den Hub zu entsperren.

Bei keiner der beiden Einstellungen gesendet wird: die ganze Nachricht, Anhänge, Empfänger,
andere Header, die Adressen deiner Postfächer, Zugangsdaten der Postfächer, die Adresse deines
Hubs, dein Kontoname oder deine E-Mail-Adresse und alles über andere Nutzer.

> [!NOTE]
> `messageIdHeader` wird auch ohne Vorschau gesendet, damit Apps, die direkt mit deinem
> Anbieter verbunden sind, die Nachricht in ihrer eigenen Kopie finden. Eine `Message-ID` sieht
> meist wie `<random@mail.example.com>` aus und verrät deshalb oft die Domain des Systems, das
> die E-Mail gesendet hat.

Ein Gerät bekommt nur dann einen Push, wenn die Benachrichtigungseinstellungen des Nutzers ihn
erlauben (Modus, Ruhezeiten, Auswahl der Postfächer) und Benachrichtigungen für dieses Gerät
eingeschaltet sind.

## Was das Relay damit macht

1. Es prüft Hub-ID und Secret anhand seiner Datenbank und ob der Hub nicht deaktiviert ist.
2. Es prüft jede Nachricht: die Plattform, das Format des Tokens (APNs-Tokens müssen
   hexadezimal sein), den `type` und die Größen. Titel über 256 und Texte über 1024 Zeichen
   werden gekürzt.
3. Es rechnet die Nachrichten auf das Ratenlimit des Hubs an.
4. Es baut die Anfrage an Apple oder Google (unten), sendet sie und gibt für jede Nachricht
   zurück, ob sie zugestellt wurde und ob das Token ungültig ist.
5. Es addiert die Zahl der angenommenen Nachrichten zum Zähler des Hubs und setzt den Zeitpunkt
   des letzten Pushs. Beides wird einmal pro Minute in die Datenbank geschrieben.

Nichts über die Nachricht oder das Gerät wird irgendwo gespeichert. Die Nutzdaten existieren
nur für die Dauer der Anfrage im Arbeitsspeicher.

## Was das Relay speichert

`relay.db` (SQLite, in `RELAY_DATA_DIR`) hat eine einzige Tabelle, `hubs`, mit einer Zeile pro
registriertem Hub:

| Spalte | Inhalt |
|---|---|
| `id` | Die zufällige Hub-ID (`hub_...`). |
| `secret_hash` | SHA-256-Hash des Secrets des Hubs. Das Secret selbst wird nie gespeichert. |
| `name` | Der Name, den der Hub gesendet hat. |
| `version` | Die Version, die der Hub gesendet hat. |
| `created_at` | Wann er sich registriert hat. |
| `last_push_at` | Wann er zuletzt gepusht hat. |
| `pushes` | Wie viele Nachrichten er insgesamt gepusht hat. |
| `disabled` | Ob ein Betreiber ihn deaktiviert hat. |

Es gibt keine Tabelle mit Geräten, Tokens, Nutzern oder Nachrichten.

Nur im Arbeitsspeicher führt das Relay Zähler für die Ratenbegrenzung: einen pro Hub-ID und
einen pro Client-IP-Adresse für Registrierungen. Sie werden verworfen, sobald sie sich wieder
aufgefüllt haben, und gehen beim Neustart des Relays verloren.

### Aufbewahrung

| Daten | Wie lange |
|---|---|
| Nutzdaten und Geräte-Tokens | Nur, während die Anfrage bearbeitet wird. |
| Hub-Zeilen in `relay.db` | Bis der Betreiber `postern-relay hubs delete ID` ausführt. Es gibt kein automatisches Ablaufen. |
| Zähler für die Ratenbegrenzung | Im Arbeitsspeicher, bis sie aufgefüllt sind oder bis zu einem Neustart. |
| Logs | So lange, wie dein Log-System sie behält (journald oder Docker). Das Relay selbst schreibt keine Logdateien. |
| Nicht zugestellte Pushes bei Apple und Google | Das Relay bittet beide, einen Push nach 24 Stunden zu verwerfen, wenn das Handy nicht erreichbar war. |

## Logs

Das Relay schreibt seine Logs auf die Standardfehlerausgabe. Was es schreibt, nach Stufe:

| Stufe | Zeile | Felder |
|---|---|---|
| `info` | `starting` | Version, Listen-Adresse, Registrierungsmodus, APNs-Host, FCM-Projekt-ID, Push-Limit. |
| `info` | `hub registered` | Hub-ID, Version des Hubs. |
| `info` | `push` | Hub-ID, Zahl der Nachrichten, zugestellt, abgemeldet, fehlgeschlagen, Millisekunden. |
| `warn` | `push rate limited` | Hub-ID, Zahl der Nachrichten. |
| `warn` | `request` | Bei Serverfehlern (5xx): Methode, Pfad, Status, Millisekunden. |
| `debug` | `request` | Jede Anfrage: Methode, Pfad, Status, Millisekunden. |
| `debug` | `push failed` | Hub-ID, Plattform, ein 8-stelliger Fingerabdruck des Tokens (aus seinem SHA-256-Hash), HTTP-Status und Grund des Anbieters. |

Das Relay loggt nie Nutzdaten, Secrets, vollständige Geräte-Tokens, Query-Strings oder
Client-IP-Adressen. Ein Reverse-Proxy davor kann Client-Adressen (die IP deines Hubs) von sich
aus loggen; stelle das im Proxy ein.

Der Hub loggt `registered with push relay` (Relay-URL und Hub-ID) und auf Debug-Stufe
`relay push rejected` mit dem Fehlercode. Auch er loggt nie die Nutzdaten.

## Was Apple und Google sehen

Sie bekommen, was das Relay weitergibt, plus das, was jeder Push-Dienst sieht: die IP-Adresse
des Relays, die Uhrzeit und das Geräte-Token, das sie einem Gerät und einer App zuordnen
können.

### Apple (iOS)

Das Relay sendet für das Geräte-Token eine HTTP/2-Anfrage an `api.push.apple.com` (oder den
Sandbox-Host), signiert mit deinem APNs-Schlüssel:

| Header | Wert |
|---|---|
| `apns-topic` | Die Bundle-ID der App (`APNS_TOPIC`). |
| `apns-push-type` | `alert` (`background` bei einem `wake`-Push). |
| `apns-priority` | `10` (`5` bei einem `wake`-Push). |
| `apns-expiration` | 24 Stunden ab jetzt. |
| `apns-collapse-id` | Der Collapse-Key. |

Der Body:

| Schlüssel | Vorschau aus | Vorschau an |
|---|---|---|
| `aps.alert.title` | Allgemeiner Titel („New mail", ...) | Name des Absenders |
| `aps.alert.subtitle` | keiner | Betreff |
| `aps.alert.body` | keiner | Die ersten Wörter |
| `aps.sound` | der gewählte Ton | der gewählte Ton |
| `aps.thread-id` | Thread-ID | Thread-ID |
| `aps.category` | `mail` (die Tasten „Archivieren" und „Als gelesen markieren" der Mitteilung) | `mail` |
| `aps.mutable-content` | `1` | `1` |
| `type`, `hubId`, `threadId`, `messageIdHeader` | gesendet | gesendet |
| `senderEmail` | keiner | Adresse des Absenders |

Bei einer versiegelten Vorschau steht im Body „New mail" und `sealed`; die Erweiterung der App
öffnet es auf dem Handy und setzt Absender, Betreff und Text ein. `badge` und
`content-available` sind ebenfalls gesetzt, damit die App ihr Symbol aktualisieren und die Mail
holen kann.

Mit `mutable-content` kann die Mitteilungserweiterung der App die Mitteilung ändern, bevor
sie angezeigt wird. Mit Vorschau nutzt sie `senderEmail`, um das Bild des Absenders zu zeigen:
ein Foto aus den Kontakten des Handys, falls es eines gibt, sonst das Logo der Firma des
Absenders. Das Logo kommt von deinem eigenen Hub, der es über seinen Bild-Proxy lädt; das Handy
kontaktiert keinen Dritten, und das Relay ist nicht beteiligt. Öffentliche Maildienste wie
gmail.com werden nie abgefragt. Ohne Vorschau gibt es weder eine Absenderadresse noch eine
Abfrage.

### Google (Android)

Das Relay sendet eine Firebase-Cloud-Messaging-v1-Anfrage für dein Firebase-Projekt:

| Feld | Vorschau aus | Vorschau an |
|---|---|---|
| `notification.title` | Allgemeiner Titel | Name des Absenders |
| `notification.body` | keiner | Die ersten Wörter |
| `data.type`, `data.hubId`, `data.threadId` | gesendet | gesendet |
| `data.title`, `data.body` | nur `data.title` | beide |
| `android.priority` | `HIGH` | `HIGH` |
| `android.collapse_key`, `android.notification.tag` | Collapse-Key | Collapse-Key |
| `android.ttl` | `86400s` (24 Stunden) | `86400s` |

Betreff, `senderEmail` und `messageIdHeader` werden nie lesbar an Google weitergegeben. Bei
einer versiegelten Vorschau sendet das Relay eine reine Daten-Nachricht (ohne `notification`) mit
`sealed` in `data`, und die App baut die Mitteilung selbst. Ein Gerät ohne Schlüssel bekommt eine
Mitteilung mit Absender und den ersten Wörtern, aber ohne Betreff.

### So sendest du weniger

- Schalte die Vorschau aus: in der Web-App **Einstellungen → Benachrichtigungen → Absender und
  Betreff auf dem Handy anzeigen**, in der mobilen App **Einstellungen → Benachrichtigungen →
  Vorschau auf dem Handy anzeigen**. Die Einstellung gilt für alle deine Handys.
- Schalte die Benachrichtigungen für ein Gerät aus: **Einstellungen → Benachrichtigungen →
  Benachrichtigungen** in der mobilen App. Das Token des Geräts wird dann vom Hub entfernt.
- Setze `POSTERN_RELAY_URL` gar nicht. Dann geht nichts an ein Relay, an Apple oder an Google,
  und Handys zeigen neue E-Mails nur, wenn du die App öffnest.

## Was der Hub für Push speichert

Der Vollständigkeit halber: Die Geräte-Tokens liegen auf deinem Hub, in der Tabelle
`push_registrations` von `hub.db` (Gerät, Nutzer, Art, Token, Plattform). Sie sind auf
Anwendungsebene nicht verschlüsselt; siehe [Verschlüsselung im Ruhezustand](../security/encryption.md).
Das Secret des Relays wird mit dem Hauptschlüssel des Hubs verschlüsselt gespeichert.
