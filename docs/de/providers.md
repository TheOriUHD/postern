---
description: So funktioniert das Hinzufügen eines Postfachs in Postern, welche Verbindungsarten es gibt, wo die Anmeldedaten liegen, welche Postfachstatus es gibt und wie Synchronisierung und Grenzen aussehen.
sidebar: Übersicht
---

# Postfächer verbinden

Ein Postfach ist ein E-Mail-Konto, aus dem Postern liest und von dem aus es sendet: eine Gmail-Adresse, ein Outlook-Konto, eine iCloud-Adresse oder ein beliebiges IMAP-Konto. Diese Seite erklärt, wie du ein Postfach hinzufügst, was nach dem Verbinden passiert und was die einzelnen Postfachstatus bedeuten. Die Seiten zu den einzelnen Anbietern führen dich Schritt für Schritt durch die Einrichtung.

## Anbieter auswählen

| Anbieter | Einfachster Weg | Außerdem möglich | Anleitung |
|---|---|---|---|
| Gmail (`@gmail.com`, `@googlemail.com`) | App-Passwort über IMAP | Mit Google anmelden, mit deinem eigenen Google-OAuth-Client | [Gmail](providers/gmail.md) |
| Google Workspace (deine Domain bei Google) | Mit Google anmelden, mit deinem eigenen internen OAuth-Client | App-Passwort, wenn dein Admin es erlaubt | [Google Workspace](providers/google-workspace.md) |
| Outlook.com, Hotmail, Live, MSN, Microsoft 365 | Mit Microsoft anmelden (braucht eine Microsoft-Client-ID auf dem Hub) | Anmeldung mit Code | [Microsoft](providers/microsoft.md) |
| iCloud Mail (`@icloud.com`, `@me.com`, `@mac.com`, iCloud+-Domains) | App-spezifisches Passwort | | [iCloud](providers/icloud.md) |
| Yahoo Mail und AOL | App-Passwort | | [Yahoo und AOL](providers/yahoo.md) |
| Fastmail | API-Token (JMAP) | App-Passwort über IMAP | [Fastmail](providers/fastmail.md) |
| GMX, WEB.DE, Posteo, mailbox.org, Zoho, Proton (Bridge), dein Hoster, dein eigener Server | Passwort oder App-Passwort über IMAP und SMTP | | [Beliebiger IMAP-Server](providers/imap.md) |
| Andere JMAP-Server | API-Token | | [JMAP](providers/jmap.md) |

Postern unterstützt weder POP3 noch Exchange Web Services (EWS).

## Postfach hinzufügen

Du kannst das Hinzufügen eines Postfachs in der Web-App und in der Desktop-App an mehreren Stellen starten:

- **Einstellungen → Postfächer → Postfach hinzufügen**
- die Schaltfläche **+** neben **Postfächer** in der Seitenleiste (der Hilfetext lautet **Postfach hinzufügen**)
- die Befehlspalette (⌘K oder Strg+K): **Postfach hinzufügen …**
- **Postfach hinzufügen** im leeren Posteingang, solange du noch kein Postfach hast

In der iOS- und der Android-App öffnest du **Einstellungen → Postfächer → Postfach hinzufügen**.

Der Dialog stellt dir dann ein paar Fragen:

1. **Wo liegt deine E-Mail?** Wähle **Google** (Gmail, Google Workspace), **Microsoft** (Outlook, Microsoft 365), **iCloud** (iCloud Mail, me.com) oder **Andere** (Fastmail, Yahoo, beliebiges IMAP).
2. **Deine E-Mail-Adresse.** Tippe die vollständige Adresse ein und klicke auf **Weiter** (bei Google und Microsoft heißt die Schaltfläche **Mit Google anmelden** oder **Mit Microsoft anmelden**).
3. **So meldest du dich an.** Der Hub schlägt deine Adresse nach (siehe [automatische Erkennung](#automatische-erkennung)) und bietet die Wege an, die für diesen Anbieter *und* diesen Hub funktionieren. Der beste steht oben und ist mit **Empfohlen** markiert. Gibt es nur einen möglichen Weg, springt der Dialog direkt dorthin.
4. **Anmelden.** Je nach gewähltem Weg: die Anmeldeseite von Google oder Microsoft, ein Code, den du auf der Seite von Microsoft eingibst, oder ein Passwortformular.
5. **Fertig.** Der Dialog zeigt **you@example.com ist verbunden** und einen Fortschrittsbalken, während deine E-Mails geladen werden. Du kannst Postern sofort nutzen; ältere E-Mails kommen nach und nach dazu. Klicke auf **Weiteres hinzufügen** für das nächste Postfach oder auf **Fertig**.

Bevor der Hub ein Passwort oder einen Token speichert, meldet er sich einmal beim Anbieter an und prüft es. Bei IMAP heißt das: eine Anmeldung am IMAP-Server und eine Verbindung zum SMTP-Server. Schlägt eines davon fehl, wird nichts gespeichert, und der Dialog zeigt den Grund (siehe [Fehler](#fehler-beim-hinzufügen)).

> [!NOTE]
> Deine E-Mails bleiben bei deinem Anbieter. Postern liest sie, behält eine lokale Kopie für schnelle Suche und die Nutzung ohne Verbindung und schreibt deine Änderungen (gelesen, archiviert, verschoben, gelöscht) zurück zum Anbieter.

### Die Verbindungsarten

| Anmeldeweg | Schaltfläche im Dialog | Was der Hub nutzt | Anbieter |
|---|---|---|---|
| Passwort oder App-Passwort | **Passwort verwenden** | IMAP zum Lesen, SMTP zum Senden | Jeder IMAP-Anbieter: iCloud, Yahoo, AOL, Gmail, Fastmail, GMX, dein eigener Server |
| Mit Google anmelden | **Mit Google anmelden** | Gmail-API, mit einem OAuth-Client, den du in Google Cloud erstellst | Gmail, Google Workspace |
| Mit Microsoft anmelden | **Mit Microsoft anmelden** | Microsoft Graph, mit einer App, die du in Microsoft Entra registrierst | Outlook.com, Microsoft 365 |
| Anmeldung mit Code | **Mit Microsoft per Code anmelden** | Microsoft Graph, über die Geräte-Code-Anmeldung von Microsoft | Outlook.com, Microsoft 365 |
| API-Token | **API-Token verwenden** | JMAP | Fastmail; andere JMAP-Server über die API |

Die Anmeldung mit Google und Microsoft erscheint nur, wenn der Hub-Admin sie eingerichtet hat (siehe [Gmail](providers/gmail.md) und [Microsoft](providers/microsoft.md)). Postern liefert keine gemeinsame Google- oder Microsoft-App mit: Jeder Hub nutzt seine eigene. Die Anmeldungen im Browser (Google und Microsoft ohne Code) setzen außerdem voraus, dass du den Hub über `https://` oder auf `localhost` öffnest, weil Google und Microsoft dich nur an solche Adressen zurückschicken. Sonst wird die Anmeldung mit Google nicht angeboten, und Microsoft weicht auf den Code aus.

Auf dem Handy fügst du Google-Konten in der Web-App deines Hubs hinzu: Die App öffnet sie für dich (**Web-App öffnen**), du fügst dort das Postfach hinzu, und es erscheint von selbst auf dem Handy. In der Desktop-App öffnet sich die Google-Seite in deinem normalen Browser. Dort musst du mit demselben Konto in der Web-App deines Hubs angemeldet sein. Die Anmeldung mit Code bei Microsoft funktioniert überall gleich.

### Automatische Erkennung

Wenn du deine Adresse eingibst, ermittelt der Hub den Anbieter und die Servereinstellungen. Er probiert der Reihe nach diese Quellen und nimmt die erste Antwort:

1. **Eine eingebaute Liste** großer Anbieter: Gmail, Outlook.com (und Hotmail, Live, MSN, Passport), iCloud, Yahoo, AOL, Fastmail samt Alias-Domains, GMX, WEB.DE, Posteo, mailbox.org, Zoho und Proton.
2. **Die MX-Einträge der Domain.** So erkennt er deine eigene Domain, wenn sie bei Google Workspace, Microsoft 365, iCloud+, Fastmail, Zoho, mailbox.org oder Proton liegt.
3. **Veröffentlichte Einstellungen**, die gleichzeitig abgefragt werden: Mozillas Anbieterdatenbank (die auch Thunderbird nutzt) für deine Domain, die eigene Autoconfig-Datei deiner Domain (`autoconfig.example.com` und `example.com/.well-known/autoconfig`), Mozillas Datenbank für die Firma hinter deinen MX-Servern und DNS-SRV-Einträge (`_imaps._tcp`, `_imap._tcp`, `_submissions._tcp`, `_submission._tcp`).
4. **Eine Vermutung aus dem MX-Host**: `imap.` und `smtp.` auf der Domain deines Mailservers, sofern es diese Namen gibt.
5. **Eine einfache Vermutung**: `imap.example.com` (oder `mail.example.com`) auf Port 993 mit TLS und `smtp.example.com` (oder `mail.example.com`) auf Port 587 mit STARTTLS.

Bei einer Vermutung weist der Dialog darauf hin („Für diese Domain wurden keine veröffentlichten Einstellungen gefunden. Diese Servernamen sind eine Vermutung; prüfe sie bei deinem Mail-Anbieter."). Öffne **Servereinstellungen** im Passwortformular, um sie zu prüfen oder zu ändern. Abfragen gehen nur an öffentliche `https://`-Adressen. Die Ergebnisse merkt sich der Hub pro Domain eine Stunde lang (eine Vermutung 10 Minuten).

Einzelheiten pro Anbieter, auch die genauen Server, stehen auf den Anbieterseiten und unter [Beliebiger IMAP-Server](providers/imap.md#was-die-automatische-erkennung-prüft).

### Fehler beim Hinzufügen

| Was der Dialog zeigt | Was es bedeutet | Was du tun kannst |
|---|---|---|
| **Die Anmeldung wurde abgelehnt.** Der Server hat die Anmeldung abgelehnt. Prüfe Benutzername und Passwort. Gmail, iCloud, Yahoo und viele andere verlangen ein App-spezifisches Passwort, wenn die Bestätigung in zwei Schritten aktiv ist. | Der Anbieter hat Benutzername und Passwort abgelehnt. | Nimm ein App-Passwort, nicht dein normales Passwort. Prüfe den **Benutzernamen** unter **Servereinstellungen**. |
| **Der Mailserver antwortet nicht.** Verbindung zu imap.example.com nicht möglich: Zeitüberschreitung. Prüfe Servername, Port und Sicherheitseinstellung. | Der Hub konnte den Server nicht rechtzeitig erreichen. | Prüfe Host, Port und Sicherheit unter **Servereinstellungen**. Der Server muss vom Rechner des Hubs aus erreichbar sein. |
| **Der Mailserver antwortet nicht.** Prüfe die Servereinstellungen unten und versuche es erneut. | Ein anderer Verbindungsfehler (abgelehnt, Zertifikat, falsche Sicherheitseinstellung). | Wie oben; siehe [Beliebiger IMAP-Server](providers/imap.md#fehlerbehebung). |
| **Diese Anmeldeart ist auf deinem Hub nicht eingerichtet.** | Für die Anmeldung mit Google oder Microsoft gibt es auf diesem Hub keinen Client, oder der Hub läuft nicht über `https://`. | Admins sehen die Schaltfläche **Anbietereinstellungen öffnen**. Alle anderen können ein App-Passwort nutzen oder den Admin fragen. |
| Dieses Postfach ist bereits verbunden. Aktualisiere stattdessen die Anmeldedaten. | Dieselbe Adresse ist auf demselben Weg schon verbunden. | Nutze **Anmeldung aktualisieren** am vorhandenen Postfach. |
| **Dein Hub ist nicht erreichbar.** | Die App hat keine Verbindung zu deinem Hub. | Siehe [Wenn der Hub nicht erreichbar ist](#wenn-der-hub-nicht-erreichbar-ist). |

## Wo deine Anmeldedaten liegen

Passwörter, App-Passwörter, API-Tokens sowie Refresh-Tokens von Google und Microsoft liegen auf deinem Hub, verschlüsselt mit einem Schlüssel, der zu deinem Postern-Konto gehört (siehe [Verschlüsselung](security/encryption.md)). Sie landen nie in den Logs des Hubs. Gibt Google oder Microsoft einen neuen Token aus, speichert der Hub ihn erneut verschlüsselt.

Die Apps für Desktop, iOS und Android holen E-Mails direkt von deinen Anbietern. Dazu laden sie die Anmeldedaten deiner Postfächer einmal vom Hub:

- Nur Apps, die mit deinem Passwort, einem Passkey oder Single Sign-on angemeldet sind, bekommen sie. (Eine App, die nur aus einer Browsersitzung heraus freigegeben wurde, soll sich zuerst richtig anmelden: „Melde dich auf diesem Gerät mit deinem Passwort, einem Passkey oder Single Sign-on an, um hier deine Postfach-Anmeldedaten zu nutzen.")
- Die Web-App bekommt sie nie.
- Jede Übergabe wird unter **Einstellungen → Sicherheit → Letzte Sicherheitsaktivität** als **Postfach-Anmeldedaten an eines deiner Geräte gesendet** protokolliert.

Bei Google-Postfächern bekommt die App außerdem die Google-Client-ID und das Secret des Hubs, damit sie den Token selbst erneuern kann. Wenn du ein Gerät entfernst, wird es abgemeldet. Damit ein übergebenes Passwort wertlos wird, änderst du es beim Anbieter und verbindest das Postfach neu.

## Postfach verwalten

Alles findest du unter **Einstellungen → Postfächer**. Jedes Postfach hat eine Karte mit Adresse, Anbieter, Status und diesen Einstellungen:

| Einstellung oder Schaltfläche | Was sie tut |
|---|---|
| **Farbe** | Die Farbe des Postfachs in der Seitenleiste und in der Nachrichtenliste. |
| **Absendername** | Der Name, den andere bei E-Mails sehen, die du von diesem Postfach sendest. Die erste Identität eines neuen Postfachs übernimmt ihn. |
| **Benachrichtigungen** | **Meinen Standard verwenden**, **Alle neuen E-Mails**, **Nur VIPs** oder **Keine** für dieses Postfach. Siehe [Benachrichtigungen](using/notifications.md). |
| **Pausieren** / **Fortsetzen** | Hält das Abrufen von E-Mails für dieses Postfach an, bis du es fortsetzt. Es wird nichts gelöscht. |
| **Erneut laden …** | Lädt alle E-Mails des Postfachs noch einmal vom Anbieter. Es wird nichts gelöscht, aber es dauert eine Weile und verbraucht Datenvolumen. Nutze es, wenn die Kopie in Postern nicht stimmt. |
| **Anmeldung aktualisieren** | Gib ein neues Passwort oder einen neuen Token ein oder melde dich erneut bei Google oder Microsoft an. |
| **Entfernen …** | Entfernt das Postfach aus Postern. |

Die Adresse selbst lässt sich nicht umbenennen: Sie ist das Konto. Um bei ausgehenden E-Mails einen anderen Namen zu zeigen, änderst du den **Absendernamen** oder bearbeitest die Identitäten (siehe unten).

### Erneut verbinden

Wenn ein Anbieter die Anmeldung nicht mehr akzeptiert (du hast dein Passwort geändert, das App-Passwort widerrufen oder ein Admin hat den Zugriff entfernt), zeigt das Postfach **Die Anmeldung funktioniert nicht mehr. Verbinde dich erneut, um weiter E-Mails zu empfangen.** und eine Schaltfläche **Erneut verbinden**. Die Seitenleiste zeigt neben dem Postfach **Erneut verbinden**, und du bekommst eine Benachrichtigung: **you@example.com erneut verbinden**.

Klicke auf **Erneut verbinden** (oder jederzeit auf **Anmeldung aktualisieren**):

- **Postfächer mit Passwort:** Gib das Passwort oder ein neues App-Passwort ein und klicke auf **Erneut verbinden**. Der Hub prüft es zuerst. Der Dialog fragt nur nach dem Passwort. Um die Servereinstellungen zu ändern, entfernst du das Postfach und fügst es neu hinzu.
- **API-Token (JMAP):** Gib einen neuen Token ein.
- **Google und Microsoft:** Klicke auf **Weiter zu Gmail** oder **Weiter zu Outlook** und melde dich erneut an. Melde dich mit derselben Adresse an: Meldest du dich als jemand anderes an, endet das mit „Du hast dich als other@example.com angemeldet, aber dieses Postfach gehört zu you@example.com." Bei Microsoft ohne Browser-Anmeldung durchläufst du den Code-Schritt noch einmal.

Nach erfolgreichem Verbinden zeigt das Postfach **Verbindung wird hergestellt …** und holt dann nach, was seit dem Ausfall fehlt.

### Entfernen

**Entfernen …** fragt nach einer Bestätigung (**Postfach entfernen**). E-Mails, Ordner, Identitäten und ausstehende Änderungen des Postfachs werden vom Hub und von all deinen Geräten gelöscht, und das Postfach wird aus jedem Bereich entfernt. **Beim Anbieter wird nichts gelöscht.** Wenn du dieselbe Adresse später wieder hinzufügst, werden ihre vorhandenen E-Mails nicht als neue E-Mails gemeldet.

Um Posterns Zugriff auch beim Anbieter zu widerrufen, löschst du dort das App-Passwort oder den Token oder entfernst die App in deinem Google- oder Microsoft-Konto (Links stehen auf den Anbieterseiten).

## Postfachstatus

Die Statuszeile unter jedem Postfach unter **Einstellungen → Postfächer**:

| Angezeigter Status | Zustand | Was es bedeutet |
|---|---|---|
| **Verbindung wird hergestellt …** | `connecting` | Gerade hinzugefügt, fortgesetzt oder erneut verbunden; die erste Synchronisierung startet. |
| **E-Mails werden geladen, 42 % fertig** | `backfilling` | Das erste Laden deiner vorhandenen E-Mails läuft, die neuesten zuerst. Neue E-Mails kommen währenddessen schon an. |
| **Auf dem neuesten Stand** (mit „geprüft …") | `live` | Synchronisiert. Neue E-Mails kommen an, wie unter [So kommt neue E-Mail an](#so-kommt-neue-e-mail-an) beschrieben. |
| **Probleme beim Abrufen neuer E-Mails. Es wird automatisch erneut versucht.** | `degraded` | Vorübergehende Fehler. Der Hub versucht es mit wachsenden Pausen erneut (von 2 Sekunden bis 5 Minuten). |
| **Die Anmeldung funktioniert nicht mehr. Verbinde dich erneut, um weiter E-Mails zu empfangen.** | `auth_error` | Der Anbieter hat die gespeicherte Anmeldung abgelehnt. Es wird nichts abgerufen, bis du [dich erneut verbindest](#erneut-verbinden). |
| **Pausiert. Es werden keine neuen E-Mails abgerufen.** | `paused` | Du hast es pausiert. |

Bei **Probleme beim Abrufen …** und **Die Anmeldung funktioniert nicht mehr …** zeigen die **Technischen Details** einen einfachen Satz zur Ursache:

| Technische Details | Ursache |
|---|---|
| Der Mail-Anbieter akzeptiert die Anmeldung für dieses Postfach nicht mehr. Verbinde es erneut, um weiter E-Mails zu empfangen. | Falsches oder widerrufenes Passwort, abgelaufener oder widerrufener Token. |
| Der Mailserver unter imap.example.com ist nicht erreichbar. Es wird erneut versucht. | Netzwerkfehler, DNS-Fehler, Zeitüberschreitung. |
| Mit dem Mailserver unter imap.example.com ist keine sichere Verbindung möglich. Prüfe Serveradresse und Sicherheitseinstellung dieses Postfachs. | Zertifikats- oder TLS-Problem. |
| Gmail begrenzt, wie schnell dieses Postfach synchronisiert werden kann. Die Synchronisierung läuft von selbst weiter; du musst nichts tun. | Der Anbieter drosselt die Anfragen. Wird nur angezeigt, wenn es 15 Minuten oder länger dauert. |
| Dieses Postfach ist beim Anbieter voll. Schaffe dort Platz, dann läuft die Synchronisierung weiter. | Der Anbieter meldet das Speicherkontingent als voll. |
| Gmail hat gerade Probleme. Es wird erneut versucht. | Serverfehler beim Anbieter. |
| Beim Synchronisieren ist etwas schiefgelaufen. Es wird erneut versucht. | Alles andere. Den vollständigen Fehler findest du im Log des Hubs und in der Synchronisierungsübersicht des Admins. |

Ein Postfach, das auf dem neuesten Stand ist, wechselt erst nach drei fehlgeschlagenen Prüfungen in Folge oder nach fünf Minuten voller Fehler zu **Probleme beim Abrufen …**. Eine einzelne Zeitüberschreitung löst also keine Warnung aus. Admins sehen den rohen Fehler jedes Postfachs unter **Einstellungen → Admin → Postfächer auf deinem Hub** (siehe [Admin-Bereich](admin/admin-panel.md)).

## Synchronisierung

### Das erste Laden

Ein neues Postfach lädt zuerst seine vorhandenen E-Mails, die neuesten zuerst, Ordner für Ordner (Posteingang zuerst, Papierkorb und Spam zuletzt). Standardmäßig holt der Hub deinen gesamten Verlauf. Der Hub-Admin kann das mit `POSTERN_BACKFILL_DAYS` begrenzen (siehe [Konfiguration](configuration.md)). Während des Ladens zeigt das Postfach seinen Fortschritt, und neue E-Mails kommen ganz normal an.

Die Nachrichtentexte der letzten 30 Tage holt der Hub im Hintergrund vor (`POSTERN_BODY_CACHE_DAYS`), außer bei Nachrichten über 8 MB. Alles andere wird geladen, wenn du es zum ersten Mal öffnest.

### Wie der Hub deine E-Mails aufbewahrt

Die Apps auf deinen Geräten holen E-Mails direkt von deinen Anbietern. Der Hub hält die Anmeldedaten, deine Einstellungen und den Zustand jeder Nachricht zwischen ihnen synchron, führt Regeln aus und sendet Benachrichtigungen. Eine vollständige Kopie deiner E-Mails behält er nur, solange du die Web-App oder die Apple-Watch-App nutzt:

- **7 Tage nach deiner letzten Nutzung der Web- oder Watch-App** synchronisiert der Hub jeden Ordner und lädt Nachrichtentexte, wie oben beschrieben.
- **Danach** beobachtet er nur noch den Posteingang jedes Postfachs (die letzten 7 Tage, ohne Nachrichtentexte). Das genügt für Benachrichtigungen, Regeln, den Screener und das Zurückstellen.
- **Nach 30 Tagen ohne beides** (`POSTERN_HUB_MAIL_COPY_DAYS`) löscht der Hub seine Kopie älterer E-Mails. Beim nächsten Öffnen der Web-App lädt er sie erneut.

Damit der Hub dauerhaft eine vollständige Kopie behält, aktiviere **Einstellungen → Lesen & Senden → Vollständige Kopie meiner E-Mails auf meinem Hub behalten**.

### So kommt neue E-Mail an

Jede Verbindungsart hat einen Push-Kanal, der die Synchronisierung weckt, sobald der Anbieter eine Änderung meldet, plus regelmäßige Prüfungen als Sicherheitsnetz:

| Verbindung | Push | Regelmäßige Prüfung |
|---|---|---|
| IMAP (Passwort) | IMAP IDLE auf dem Posteingang | alle 2 Minuten |
| Gmail (Mit Google anmelden) | IMAP IDLE auf `imap.gmail.com` als Türklingel | alle 10 Sekunden |
| Microsoft | IMAP IDLE auf `outlook.office365.com` als Türklingel | alle 45 Sekunden |
| JMAP | JMAP-Event-Stream (alle Ordner) | alle 5 Minuten |

Erlaubt der Anbieter die Push-Verbindung nicht (zum Beispiel, weil ein Admin IMAP abgeschaltet hat), arbeitet das Postfach nur mit den regelmäßigen Prüfungen weiter. Die Schaltfläche **Auf neue E-Mails prüfen** über der Nachrichtenliste (auf dem Handy: nach unten ziehen) prüft sofort.

### Änderungen, die du machst

Lesen, Markieren, Archivieren, Verschieben, Löschen und Taggen werden in Postern sofort angewendet und im Hintergrund zum Anbieter geschrieben. Tags werden zu Gmail-Labels, Outlook-Kategorien oder IMAP- und JMAP-Keywords. Gesendete E-Mails landen im Ordner „Gesendet" des Anbieters: Gmail, Microsoft und JMAP legen sie selbst ab, bei IMAP speichert der Hub dort eine Kopie.

## Identitäten und Aliase

Jedes Postfach hat mindestens eine Identität: seine eigene Adresse mit deinem Absendernamen. Unter **Einstellungen → Identitäten & Signaturen** kannst du pro Postfach:

- eine **Adresse hinzufügen** (einen Alias) mit eigenem Namen,
- für jede Adresse eine **Antwortadresse** und eine **Signatur** festlegen,
- mit **Als Standard festlegen** wählen, von welcher Adresse neue E-Mails ausgehen, und zusätzliche Adressen löschen.

Eine Antwort geht von der Adresse aus, an die die Nachricht gesendet wurde. Postern prüft Aliase nicht beim Anbieter: Der Anbieter muss das Senden von dieser Adresse erlauben. Bei Gmail richtest du das in Gmail unter **Einstellungen → Alle Einstellungen aufrufen → Konten und Import → E-Mail senden als** ein, bei Microsoft brauchst du Senderechte „Senden als" (sonst schlägt das Senden fehl), bei Fastmail und iCloud muss der Alias in deren Einstellungen eingerichtet sein.

## Wenn der Hub nicht erreichbar ist

Die Desktop- und Mobil-Apps können ein Passwort-Postfach hinzufügen, während der Hub nicht erreichbar ist: Der Dialog füllt gängige Servernamen aus (`imap.` und `smtp.` auf deiner Domain), die du prüfen sollst, die App verifiziert die Anmeldung selbst und übergibt sie später an den Hub. Die Anmeldung mit Google braucht den Hub („Für die Verbindung mit Google brauchst du deinen Hub, der gerade nicht erreichbar ist"). Siehe [Nutzung ohne Verbindung](apps/offline.md).

## Grenzen

- **Die eigenen Limits der Anbieter gelten.** Gmail misst die API-Nutzung pro Konto; Postern drosselt sich selbst (siehe [Gmail-Kontingent](providers/gmail.md#kontingent)). Microsoft und andere Anbieter können große Downloads bremsen; der Hub wartet und macht dann weiter.
- **Die Anmeldung mit Google über einen nicht verifizierten OAuth-Client** können höchstens 100 Google-Konten nutzen. Siehe [Gmail](providers/gmail.md#grenzen).
- **Die Nachrichtengröße beim Senden** hängt vom Anbieter ab. Über Microsoft Graph werden Nachrichten bis 150 MB gesendet. Siehe [E-Mails schreiben](using/compose.md).
- **Die Servereinstellungen eines Passwort-Postfachs** lassen sich nach dem Hinzufügen nicht mehr in der App bearbeiten: Entferne das Postfach und füge es neu hinzu.
- **JMAP** ist weniger gründlich getestet als die anderen Verbindungsarten. Siehe [JMAP](providers/jmap.md).
