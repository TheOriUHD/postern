---
description: Beliebige IMAP- und SMTP-Postfächer verbinden: was die automatische Erkennung prüft, Ports und Sicherheitsoptionen, Zertifikate, Ordnerzuordnung, IDLE und Fehlerbehebung.
sidebar: Beliebiger IMAP-Server
---

# Beliebigen IMAP-Server verbinden

Postern funktioniert mit jedem Standard-IMAP-Server zum Lesen und jedem SMTP-Server zum Senden: dem Server deines Webhosters, dem deiner Firma, einer Dovecot-Kiste zu Hause, GMX, WEB.DE, Posteo, mailbox.org, Zoho und vielen mehr. Diese Seite erklärt die Einstellungen, was der Hub für dich erkennt und was du tun kannst, wenn die Verbindung scheitert.

## Anbieter, die der Hub kennt

Bei diesen füllt der Hub alles aus und zeigt einen Hinweis dazu, was der Anbieter braucht:

| Anbieter | Adressen | IMAP | SMTP | Was du brauchst |
|---|---|---|---|---|
| GMX (Deutschland, Österreich, Schweiz) | `gmx.de`, `gmx.net`, `gmx.at`, `gmx.ch` | `imap.gmx.net:993` TLS | `mail.gmx.net:587` STARTTLS | Siehe [WEB.DE und GMX](webde-gmx.md). |
| GMX (international) | `gmx.com`, `gmx.us`, `gmx.co.uk`, `gmx.fr`, `gmx.es`, `gmx.it`, `gmx.ca`, `gmx.co.in` | `imap.gmx.com:993` TLS | `mail.gmx.com:587` STARTTLS | Siehe [WEB.DE und GMX](webde-gmx.md). |
| WEB.DE | `web.de`, `email.de` | `imap.web.de:993` TLS | `smtp.web.de:587` STARTTLS | Siehe [WEB.DE und GMX](webde-gmx.md). |
| mail.com | `mail.com`, `email.com` | `imap.mail.com:993` TLS | `smtp.mail.com:465` TLS | Ein Premium-Konto mit eingeschaltetem **Settings → POP3 & IMAP**. |
| T-Online | `t-online.de`, `magenta.de` | `secureimap.t-online.de:993` TLS | `securesmtp.t-online.de:465` TLS | Das eigene **Passwort für E-Mail-Programme** aus dem Telekom-Kundencenter, nicht der Telekom Login. |
| freenet | `freenet.de` | `mx.freenet.de:993` TLS | `mx.freenet.de:465` TLS | Schalte POP3/IMAP/SMTP in den Mail-Einstellungen von freenet ein. |
| Vodafone | `vodafone.de`, `vodafonemail.de`, `arcor.de`, `kabelmail.de` | `imap.vodafonemail.de:993` TLS | `smtp.vodafonemail.de:465` TLS | Dein E-Mail-Passwort. |
| IONOS | `online.de`, `onlinehome.de`, dort gehostete eigene Domains | `imap.ionos.de:993` TLS (`.com` außerhalb Deutschlands) | `smtp.ionos.de:465` TLS | Das Passwort des Postfachs, nicht das des Kundenkontos. |
| STRATO | dort gehostete eigene Domains | `imap.strato.de:993` TLS | `smtp.strato.de:465` TLS | Das Passwort des Postfachs, nicht das des Kunden-Logins. |
| ALL-INKL | dort gehostete eigene Domains | dein eigener Server, `w….kasserver.com:993` TLS | derselbe, Port 465 TLS | Das Passwort des Postfachs. |
| Magenta (Österreich) | `chello.at`, `upcmail.at` | `mail.mymagenta.at:993` TLS | `mail.mymagenta.at:465` TLS | Dein E-Mail-Passwort. |
| Posteo | `posteo.de` und die anderen Domains von Posteo | `posteo.de:993` TLS | `posteo.de:465` TLS | Dein Posteo-Passwort. |
| mailbox.org | `mailbox.org`, eigene Domains bei mailbox.org | `imap.mailbox.org:993` TLS | `smtp.mailbox.org:465` TLS | Dein mailbox.org-Passwort. |
| Zoho Mail | `zoho.com`, `zohomail.com` und regionale Domains; eigene Domains bei Zoho | `imap.zoho.com:993` TLS (regional: `.eu`, `.in`, `.com.au`, `.jp`, `.com.cn`; eigene Domains: `imappro.zoho.…`) | `smtp.zoho.com:465` TLS (eigene Domains: `smtppro.zoho.…`) | Aktiviere IMAP in Zoho Mail (**Mail Accounts → IMAP**); bei Zwei-Faktor-Authentifizierung brauchst du ein App-spezifisches Passwort. |
| Proton Mail | `proton.me`, `protonmail.com`, `protonmail.ch`, `pm.me`, eigene Domains bei Proton | `127.0.0.1:1143` STARTTLS | `127.0.0.1:1025` STARTTLS | Proton Mail Bridge (bezahlte Tarife), die dort läuft, wo der Hub sie erreicht. |

Der Hub weiß auch, was Yandex, Mail.ru, Naver, QQ Mail, NetEase (163, 126), Seznam, WP Poczta, Orange, Mailfence, AT&T und Yahoo! JAPAN verlangen, und erkennt eigene Domains bei Infomaniak, Migadu, Hostinger, Titan, Namecheap und Aruba. Viele weitere Anbieter findet die [automatische Erkennung](#was-die-automatische-erkennung-prüft). Tuta und HEY lassen keine anderen Mail-Apps zu; der Dialog sagt das.

Gmail, Microsoft, iCloud, Yahoo, AOL und Fastmail haben eigene Seiten: siehe [Postfächer verbinden](../providers.md).

### Proton Mail über Bridge

Proton Mail bietet IMAP nicht direkt an, die Bridge-App schon. Der Hinweis des Hubs lautet: „Proton Mail ist nur über Proton Mail Bridge erreichbar (bezahlte Tarife). Lass Bridge dort laufen, wo der Hub sie erreicht, nutze das Passwort, das Bridge anzeigt (nicht dein Proton-Passwort), und ersetze 127.0.0.1 durch die Adresse von Bridge, wenn Bridge auf einem anderen Rechner läuft. Bridge nutzt ein selbstsigniertes Zertifikat, deshalb ist die Zertifikatsprüfung dafür abgeschaltet."

`127.0.0.1` ist der eigene Rechner des Hubs. In Docker ist das der Hub-Container, nicht dein Server. Trage deshalb stattdessen die Adresse von Bridge unter **Servereinstellungen** ein. Bridge lauscht standardmäßig nur auf dem eigenen Rechner; wie du es erreichbar machst, steht in der Bridge-Dokumentation von Proton.

## Postfach hinzufügen

### 1. Dialog starten

**Einstellungen → Postfächer → Postfach hinzufügen**, wähle **Andere**, gib deine vollständige E-Mail-Adresse ein und klicke auf **Weiter**. Der Hub schlägt deine Einstellungen nach (siehe [Was die automatische Erkennung prüft](#was-die-automatische-erkennung-prüft)); das kann ein paar Sekunden dauern.

> **Prüfen:** Der Dialog zeigt das Passwortformular mit dem Titel **Verbinden** und dem Anbieter oder der Domain.

> **Wenn es nicht geklappt hat:** **Gib eine vollständige E-Mail-Adresse ein** bedeutet, dass die Adresse unvollständig ist. Nutze die Form `name@example.com`.

### 2. Servereinstellungen prüfen

Zeigt der Dialog einen Hinweis wie „Für diese Domain wurden keine veröffentlichten Einstellungen gefunden. Diese Servernamen sind eine Vermutung; prüfe sie bei deinem Mail-Anbieter.", öffne **Servereinstellungen** und vergleiche sie mit der Hilfeseite deines Anbieters:

| Feld | Was du eingibst |
|---|---|
| **Benutzername** | Meist deine vollständige E-Mail-Adresse (die Voreinstellung). Manche Hoster nutzen einen eigenen Anmeldenamen. |
| **Eingehend (IMAP)** | Servername, Port und Sicherheit, zum Beispiel `imap.example.com`, `993`, **TLS**. |
| **Ausgehend (SMTP)** | Servername, Port und Sicherheit, zum Beispiel `smtp.example.com`, `587`, **STARTTLS**. |

> **Prüfen:** Hostnamen, Ports und Sicherheit stimmen mit der Dokumentation deines Anbieters überein.

> **Wenn es nicht geklappt hat:** Veröffentlicht dein Anbieter keine Einstellungen, frag ihn, oder sieh in den Kontoeinstellungen einer anderen Mail-App nach, die schon funktioniert.

### 3. Passwort eingeben und verbinden

Gib das **Passwort** ein (oder das **App-Passwort**, wenn der Anbieter eines braucht; viele tun das bei Bestätigung in zwei Schritten), optional **Dein Name auf ausgehenden E-Mails**, und klicke auf **Verbinden**. Die Schaltfläche zeigt **Verbindung wird geprüft …**, während der Hub sich am IMAP-Server anmeldet und eine Verbindung zum SMTP-Server aufbaut. Gespeichert wird nur, wenn beides klappt.

> **Prüfen:** Der Dialog zeigt **you@example.com ist verbunden**, und **Einstellungen → Postfächer** zeigt, dass das Postfach E-Mails lädt.

> **Wenn es nicht geklappt hat:** Der Dialog nennt das Problem; siehe [Fehlerbehebung](#fehlerbehebung). Nach einem Verbindungsfehler öffnet er **Servereinstellungen** für dich.

## Ports und Sicherheit

| Sicherheit | Bedeutung | Übliche Ports |
|---|---|---|
| **TLS** | Verschlüsselt ab dem ersten Byte (implizites TLS) | IMAP 993, SMTP 465 |
| **STARTTLS** | Startet unverschlüsselt und wechselt dann zu TLS. Schlägt der Wechsel fehl, macht der Hub nicht weiter. | IMAP 143, SMTP 587 |
| **Keine** | Keine Verschlüsselung. Passwort und E-Mails laufen im Klartext über die Leitung. | IMAP 143, SMTP 25 oder 587 |

Nimm **TLS** oder **STARTTLS**. **Keine** ist für einen Testserver auf demselben Rechner gedacht; der Hub schreibt eine Warnung in sein Log, wenn es bei einem anderen Host verwendet wird. Der Hub nutzt TLS 1.2 oder neuer und prüft das Zertifikat des Servers gegen den Hostnamen, den du eingegeben hast.

Der Port muss zur Sicherheitseinstellung passen. 993 mit **STARTTLS** oder 587 mit **TLS** scheitert mit einer Zeitüberschreitung oder einem Fehler zur „sicheren Verbindung".

Der Hub meldet sich über die verschlüsselte Verbindung mit `AUTH PLAIN` an (oder mit `LOGIN`, wenn der Server nichts anderes anbietet). Ein Server, der für IMAP nur OAuth anbietet (wie Gmail und Microsoft ohne App-Passwort), lässt sich nicht mit einem Passwort nutzen.

## Selbstsignierte Zertifikate

Die App hat keinen Schalter, um ein ungültiges oder selbstsigniertes Zertifikat zu akzeptieren. Ein Server mit so einem Zertifikat scheitert mit **Mit dem Mailserver unter … ist keine sichere Verbindung möglich**. Das kannst du tun:

- **Am besten:** Gib dem Server ein echtes Zertifikat, zum Beispiel von Let's Encrypt, und nutze den Hostnamen, für den es ausgestellt wurde.
- **Proton Mail Bridge** ist die Ausnahme: Der Hub schaltet die Zertifikatsprüfung dafür automatisch ab, weil Bridge auf deinem eigenen Rechner immer ihr eigenes Zertifikat nutzt.
- Die API des Hubs akzeptiert beim Hinzufügen eines Passwort-Postfachs pro Server `"insecureSkipVerify": true` (`POST /api/v1/mailboxes`, siehe [API-Referenz](../reference/api.md)). Nutze das nur für einen Server in einem Netzwerk, dem du vertraust: Ohne die Prüfung kann sich jeder auf dem Weg als Server ausgeben und dein Passwort lesen.

## Was die automatische Erkennung prüft

Wenn du deine Adresse eingibst, probiert der Hub diese Quellen der Reihe nach und nimmt die erste Antwort:

1. **Eingebaute Liste**: die Anbieter aus der Tabelle oben sowie Gmail, Outlook.com, iCloud, Yahoo, AOL und Fastmail.
2. **MX-Einträge** deiner Domain, um Domains zu erkennen, die bei Google Workspace, Microsoft 365, iCloud+, Fastmail, Zoho, mailbox.org, Proton, IONOS, STRATO, ALL-INKL oder einem der anderen oben genannten Hoster liegen.
3. **Veröffentlichte Einstellungen**, alle gleichzeitig abgerufen, jeweils mit kurzer Zeitüberschreitung (4 Sekunden):
   - Mozillas Anbieterdatenbank für deine Domain (`https://autoconfig.thunderbird.net/v1.1/example.com`),
   - die eigene Autoconfig-Datei deiner Domain unter `https://autoconfig.example.com/mail/config-v1.1.xml` und `https://example.com/.well-known/autoconfig/mail/config-v1.1.xml` (mit der Platzhalter-Adresse `user@example.com`, nie mit deiner),
   - Mozillas Anbieterdatenbank für die Domain deines MX-Servers (deines Hosters), wobei Spamfilter-Dienste wie Mimecast oder Proofpoint übersprungen werden,
   - die DNS-SRV-Einträge `_imaps._tcp`, `_imap._tcp`, `_submissions._tcp` und `_submission._tcp` (RFC 6186 und RFC 8314).
4. **MX-Vermutung**: `imap.` und `smtp.` auf der Domain deines MX-Servers, wenn es diese Namen gibt („Die E-Mails für example.com verarbeitet host.example. Diese Servernamen sind eine Vermutung auf dieser Grundlage; prüfe sie bei deinem Mail-Anbieter.").
5. **Einfache Vermutung**: `imap.example.com` (oder `mail.example.com`) auf 993 mit TLS und `smtp.example.com` (oder `mail.example.com`) auf 587 mit STARTTLS.

Die Abfragen rufen nur öffentliche `https://`-Adressen ab: Der Hub scannt dein LAN nicht, folgt höchstens drei Weiterleitungen und liest höchstens 256 KB. Ergebnisse bleiben pro Domain eine Stunde gespeichert (Vermutungen 10 Minuten). Die automatische Erkennung schickt deine Adresse an niemanden; Mozillas Datenbank und deine Domain sehen nur den Domainnamen.

Bei einem Server in deinem LAN endet die automatische Erkennung mit einer Vermutung: Trage die Einstellungen selbst unter **Servereinstellungen** ein. Die Verbindung selbst darf an eine LAN-Adresse gehen.

## Was der Hub macht

- **Ordner.** Jeder Ordner, den du öffnen kannst, wird synchronisiert, der Posteingang zuerst, Papierkorb und Spam zuletzt. Container-Ordner, die keine E-Mails enthalten können, werden nicht synchronisiert. Ein Namespace-Präfix wie `INBOX.` (Courier, Cyrus) wird ausgeblendet.
- **Spezialordner** findet der Hub über die Special-Use-Flags des Servers (RFC 6154): `\Sent`, `\Drafts`, `\Trash`, `\Junk`, `\Archive`. Ohne sie geht er nach dem Namen, in vielen Sprachen, zum Beispiel:

  | Rolle | Namen (Beispiele) |
  |---|---|
  | Gesendet | Sent, Sent Items, Sent Messages, Sent Mail, Gesendet, Gesendete Objekte, Envoyés, Enviados, Inviati, Verzonden |
  | Entwürfe | Drafts, Draft, Entwürfe, Brouillons, Borradores, Bozze, Concepten |
  | Papierkorb | Trash, Deleted, Deleted Items, Deleted Messages, Bin, Papierkorb, Corbeille, Papelera, Cestino |
  | Spam | Spam, Junk, Junk E-mail, Bulk Mail, Spamverdacht, Unerwünscht, Courrier indésirable |
  | Archiv | Archive, Archives, Archiv, Archivo, Archivio, Archief |

  Auch Junk-E-Mail, Gelöschte Elemente und die anderen Namen von Outlook, Apple Mail und
  Thunderbird sind bekannt. Passen zwei Ordner (etwa `Sent` und `Sent Items`), nimmt der Hub
  einen weit oben, in dem E-Mails liegen, sonst den üblicheren Namen, und legt nie einen weiteren
  an.

  Archivieren verschiebt E-Mails in den Archivordner und legt `Archive` an, wenn es keinen gibt.
- **Neue E-Mails.** Der Hub hält eine zweite Verbindung in IMAP IDLE auf dem Posteingang offen, erneuert sie alle 25 Minuten und synchronisiert, sobald der Server eine Änderung meldet. Alle Ordner werden alle 2 Minuten geprüft. Ein Server ohne IDLE wird nur alle 2 Minuten geprüft.
- **Änderungen** am Gelesen- und Markiert-Status kommen über CONDSTORE, wenn der Server es unterstützt. Sonst vergleicht der Hub jede Minute die neuesten Nachrichten und alle 6 Stunden ganze Ordner.
- **Tags** werden als IMAP-Keywords gespeichert, wenn der Server eigene Keywords erlaubt.
- **Senden** läuft über SMTP. Danach speichert der Hub eine Kopie in deinem Ordner „Gesendet" (außer bei Gmail, dessen SMTP-Server das selbst übernimmt). Ein Server ohne SMTPUTF8 kann nicht an Adressen mit Nicht-ASCII-Zeichen senden.
- **Unterhaltungen** werden aus den Headern `Message-ID`, `In-Reply-To` und `References` aufgebaut.
- **Geräte.** Die Desktop- und Mobil-Apps verbinden sich direkt mit deinem Server, mit denselben Einstellungen und demselben Passwort, die der Hub ihnen übergibt. Der Server muss auch von diesen Geräten aus erreichbar sein, nicht nur vom Hub.

## Einstellungen später ändern

**Anmeldung aktualisieren** unter **Einstellungen → Postfächer** fragt nur nach einem neuen Passwort. Um Servernamen, Ports oder Benutzernamen zu ändern, entfernst du das Postfach und fügst es neu hinzu (auf dem Server wird nichts gelöscht).

> [!NOTE]
> Entwickler können einen lokalen Test-Mailserver starten: `go run ./cmd/devmail` in `hub/`. Er ist nicht für echte E-Mails gedacht. Siehe [Entwicklung](../development.md).

## Fehlerbehebung

| Meldung | Ursache | Lösung |
|---|---|---|
| **Die Anmeldung wurde abgelehnt.** Der Server hat die Anmeldung abgelehnt. Prüfe Benutzername und Passwort. … | Falscher Benutzername oder falsches Passwort, oder der Anbieter verlangt ein App-Passwort. | Prüfe den **Benutzernamen** (vollständige Adresse oder Anmeldename). Erstelle ein App-Passwort, wenn du die Bestätigung in zwei Schritten nutzt. Bei manchen Anbietern (GMX, WEB.DE, Zoho) muss IMAP zuerst eingeschaltet werden. |
| **Der Mailserver antwortet nicht.** Verbindung zu imap.example.com nicht möglich: Zeitüberschreitung. … | Falscher Host oder Port, eine Port-/Sicherheits-Kombination, die nicht passt, oder eine Firewall zwischen Hub und Server. | Prüfe das Paar (993 + TLS, 143 + STARTTLS). Teste vom Rechner des Hubs aus (siehe unten). |
| **Der Mailserver antwortet nicht.** Prüfe die Servereinstellungen unten und versuche es erneut. | Verbindung abgelehnt, unbekannter Host, Zertifikatsproblem oder SMTP-Fehler. | Prüfe die Servernamen. Klappt das Empfangen woanders, aber hier nicht, prüfe die Einstellungen unter **Ausgehend (SMTP)**: 465 = TLS, 587 = STARTTLS. |
| Postfach zeigt **Mit dem Mailserver unter … ist keine sichere Verbindung möglich** | Das Zertifikat passt nicht zum Hostnamen, ist abgelaufen oder selbstsigniert. | Nutze den Hostnamen aus dem Zertifikat, oder siehe [Selbstsignierte Zertifikate](#selbstsignierte-zertifikate). |
| Postfach zeigt **Der Mailserver unter … ist nicht erreichbar. Es wird erneut versucht.** | Netzwerkproblem oder der Server ist ausgefallen. | Warte ab; der Hub versucht es erneut. Dauert es an, teste die Verbindung vom Rechner des Hubs aus. |
| Postfach zeigt **Dieses Postfach ist beim Anbieter voll.** | Der Server meldet das Kontingent als überschritten. | Lösche E-Mails oder buche beim Anbieter mehr Speicher. |
| Senden scheitert mit „server does not support internationalized addresses" | Dem SMTP-Server fehlt SMTPUTF8, und ein Empfänger hat Nicht-ASCII-Zeichen. | Sende an die ASCII-Form der Adresse oder nutze einen anderen Server. |

So testest du vom Rechner des Hubs aus (ersetze Host und Port):

```sh
openssl s_client -connect imap.example.com:993 -servername imap.example.com
```

```sh
openssl s_client -starttls smtp -connect smtp.example.com:587 -servername smtp.example.com
```

Ein funktionierender Server gibt seine Zertifikatskette und eine Begrüßung wie `* OK` (IMAP) oder `250` (SMTP) aus. Eine Zeitüberschreitung bedeutet, dass der Port blockiert oder falsch ist. Bei Docker führst du den Test im Container oder auf dem Host aus; beide nutzen dasselbe Netzwerk, sofern du es nicht geändert hast.
