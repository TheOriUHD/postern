---
description: Eine Tour durch jeden Einstellungsbildschirm der Postern-Web-App, mit jeder Einstellung, ihrer Wirkung, ihrem Standard und der Angabe, ob sie mit allen Geräten synchronisiert wird oder nur für ein Gerät gilt.
sidebar: Einstellungen im Überblick
---

# Einstellungen im Überblick

Diese Seite geht jeden Bildschirm unter **Einstellungen** in der Web-App durch, in der Reihenfolge
des Einstellungsmenüs, und nennt zu jeder Einstellung ihre Wirkung und ihren Standard. Die
Desktop- und Handy-Apps zeigen dieselben Einstellungen (die Handy-App zeigt weniger).

Öffne die Einstellungen mit dem Zahnrad unten in der Seitenleiste, mit `G` und dann `,` oder mit
**Einstellungen: …** in der Befehlspalette.

## Was synchronisiert wird und was nicht

| Art | Wo sie gespeichert ist | Beispiel |
|---|---|---|
| **Synchronisiert** | In deinem Konto auf dem Hub. Eine Änderung erscheint auf allen deinen Geräten. | Design, Senden rückgängig machen, Screener, Benachrichtigungsregeln, Tastenkürzel, Postfächer, Identitäten, Signaturen, Spaces, Tags, Vorlagen, Regeln. |
| **Dieses Gerät** | In deinem Konto auf dem Hub, für jedes Gerät getrennt. | **Benachrichtigungen in diesem Browser**, **Ton**. |
| **Nur dieser Browser oder diese App** | Lokal gespeichert, nicht auf dem Hub. | Der Space, den du gewählt hast, letzte Suchen, welche Postfächer in der Seitenleiste aufgeklappt sind. |

Die meisten Schalter und Auswahlen werden gespeichert, sobald du sie änderst. Textfelder werden
gespeichert, wenn du sie verlässt oder `Enter` drückst, und sagen **Gespeichert**. Schlägt das
Speichern fehl, springt die Einstellung zurück, und du siehst **Diese Einstellung wurde nicht
gespeichert.** mit dem Grund.

## Du

### Konto

**Dein Konto: eine Anmeldung für alle deine Postfächer, auf jedem Gerät.**

| Abschnitt | Einstellungen |
|---|---|
| **Profil** | **Name**; **E-Mail-Adresse für die Anmeldung** (zum Ändern gibst du dein **Aktuelles Passwort** ein: **Nötig, um die E-Mail-Adresse für die Anmeldung zu ändern.**). **Speichern**. |
| **Passwort** | **Aktuelles Passwort**, **Neues Passwort** (**Mindestens 10 Zeichen.**), **Passwort ändern**. **Beim Ändern werden deine anderen Geräte abgemeldet.** |
| **Deine Daten** | **Einstellungen exportieren → Herunterladen**: eine Datei mit deinen Postfächern (ohne Passwörter), Identitäten, Signaturen, Regeln, Vorlagen und Einstellungen. |
| **Konto löschen** | **Konto löschen…** entfernt dein Konto, die Anmeldungen deiner Postfächer und deine Einstellungen von deinem Hub und meldet jedes Gerät ab. Bei deinen Mail-Anbietern wird nichts gelöscht. Du bestätigst mit deinem Passwort. |

**Abmelden…** meldet diesen Browser (oder Computer) ab und entfernt die darin gespeicherte Mail.

Mehr zu Konten und Anmeldung: [Nutzer](../admin/users.md) und [Anmeldung](../admin/sign-in.md).

### Sicherheit

| Abschnitt | Was er bewirkt |
|---|---|
| **Zwei-Faktor-Authentifizierung** | **Einrichten** fügt einen Code aus einer Authenticator-App hinzu, wenn du dich mit einem Passwort anmeldest. Die Wiederherstellungscodes speicherst du bei der Einrichtung. **Deaktivieren…** entfernt sie. |
| **Passkeys** | Melde dich mit Face ID, Touch ID, Windows Hello oder einem Sicherheitsschlüssel an. **Passkey hinzufügen**, **Entfernen**. Passkeys funktionieren nur, wenn dein Hub über `https://` geöffnet wird; in der Desktop-App verwaltest du sie in der Web-App (**Web-App öffnen**). |
| **Letzte Sicherheitsaktivität** | Letzte Ereignisse deines Kontos: Anmeldungen und fehlgeschlagene Anmeldungen, verbundene oder abgemeldete Geräte, Änderungen an Passwort, Zwei-Faktor-Authentifizierung und Passkeys, hinzugefügte oder entfernte Postfächer, Exporte und Apps, die Postfach-Anmeldungen abrufen. |

### Geräte

Jedes Gerät, auf dem du angemeldet bist, mit **jetzt aktiv** oder **zuletzt gesehen …** und
**Benachrichtigungen an**, wenn es Benachrichtigungen bekommt. **Dieses Gerät** markiert das, das
du gerade benutzt.

- **Umbenennen** ändert den Namen eines Geräts.
- **Abmelden…** beendet seine Sitzung sofort; die darauf gespeicherte Mail wird entfernt, sobald
  es sich das nächste Mal verbindet.
- **Gerät verbinden** zeigt einen Code, mit dem du ein neues Handy oder einen neuen Computer
  anmeldest; siehe [Geräte verbinden](../apps/pairing.md).

## E-Mail

### Postfächer

Die Mail-Konten, die du verbunden hast. **Postfach hinzufügen** verbindet ein weiteres; siehe
[Postfächer verbinden](../providers.md). Für jedes Postfach gilt:

| Einstellung | Was sie bewirkt | Standard |
|---|---|---|
| Statuszeile | Anbieter, Zustand (zum Beispiel aktiv, lädt mit Fortschrittsbalken, pausiert, Anmeldung nötig) und wann zuletzt geprüft wurde. **Technische Details** zeigt den Fehler des Anbieters. | |
| **Farbe** | Die Postfachfarbe für den Streifen, die Punkte und den Ungelesen-Balken. | Beim Hinzufügen vergeben |
| **Absendername** | Der Name, den Leute bei Mail sehen, die du von diesem Postfach sendest. | Vom Postfach |
| **Benachrichtigungen** | **Meinen Standard verwenden**, **Alle neuen E-Mails**, **Nur VIPs**, **Keine**. Siehe [Benachrichtigungen](notifications.md#pro-postfach). | **Meinen Standard verwenden** |

Schaltflächen:

| Schaltfläche | Was sie bewirkt |
|---|---|
| **Erneut verbinden** | Wird angezeigt, wenn du dich beim Postfach neu anmelden musst. |
| **Pausieren** / **Fortsetzen** | Hält den Empfang neuer Mail für dieses Postfach an oder startet ihn wieder. |
| **Erneut herunterladen…** | Lädt die gesamte Mail dieses Postfachs noch einmal vom Anbieter. Es wird nichts gelöscht, aber es dauert eine Weile und verbraucht Daten. |
| **Anmeldung aktualisieren** | Meldet dich neu an (Google, Microsoft) oder nimmt ein neues Passwort oder einen neuen API-Token entgegen. |
| **Entfernen…** | Entfernt das Postfach aus Postern auf allen deinen Geräten. Beim Anbieter wird nichts gelöscht. |

All das wird synchronisiert.

### Identitäten

Die Adressen, von denen du sendest, nach Postfach gruppiert. Jede hat **Name**, **Antwortadresse**
(optional), die Signatur für neue E-Mails und die für Antworten und Weiterleitungen, und **Als
Standard festlegen** oder Löschen bei Adressen, die nicht der Standard sind. **Adresse
hinzufügen** fügt einen Alias hinzu. Einzelheiten unter
[Verfassen](compose.md#identitäten-und-absenderadresse). Synchronisiert.

### Signaturen

Deine Signaturen in einer Liste: **Neue Signatur**, **Zeichnen**, bearbeiten, umbenennen,
duplizieren und löschen, und welche Adressen sie verwenden. Einzelheiten unter
[Verfassen](compose.md#signaturen). Synchronisiert.

### Digitale Signaturen

Füge ein S/MIME-Zertifikat einmal hinzu, und deine Mail wird auf jedem Gerät und im Web
signiert. Siehe [Eigene Mail signieren](compose.md#eigene-mail-signieren).

### Spaces

Gruppen von Postfächern mit eigenem Posteingang und eigenen Zählern. **Neuer Space**,
**Bearbeiten** (Name, Farbe, Postfächer), Löschen. Siehe [Spaces](inbox.md#spaces).
Synchronisiert; der gewählte Space gilt pro Browser oder App.

### Tags

Ein Satz Tags für alle Postfächer: umbenennen, einfärben, löschen und **Neuer Tag**. Siehe
[Tags](tags.md). Synchronisiert.

### Absender

Personen, die du als **VIP**, **Blockiert** oder **Bilder immer anzeigen** markiert hast, und
deine Screener-Entscheidungen (**Durchlassen**, **Aussortiert**). Suche mit **Absender suchen**,
filtere mit **Alle**, **VIP**, **Blockiert**, **Bilder immer anzeigen** und **Screener**. Jede
Zeile hat Schalter für VIP, Blockiert und Bilder immer anzeigen, **Durchlassen** oder
**Aussortieren** für eine Screener-Entscheidung und **Zurücksetzen**, um VIP, Blockiert und
Bilder immer anzeigen auf einmal auszuschalten. Jede Änderung bietet **Rückgängig** an. Domains,
die du mit **Immer von example.com laden** erlaubt hast, stehen hier ebenfalls. Synchronisiert.

### Aufgeteilter Posteingang

| Einstellung | Was sie bewirkt | Standard |
|---|---|---|
| **Aufgeteilter Posteingang** | Zeigt deinen Posteingang in Abschnitten. | Aus |
| **Tabs** | Die eingebauten **Personen**, **Benachrichtigungen** und **Newsletter** (jeder lässt sich ausschalten) und deine eigenen Tabs mit Namen und Suchabfrage (**Tab hinzufügen**). | Alle drei eingebauten an |

Siehe [Aufgeteilter Posteingang](inbox.md#aufgeteilter-posteingang). Synchronisiert.

### Weitere E-Mail-Bildschirme

**Abos** (siehe [Posteingang](inbox.md#abos)), **Importieren und exportieren** (siehe [Import und
Export](import-export.md)) und **Abwesenheitsnotiz** (siehe [Abwesenheit](out-of-office.md)).

### Vorlagen

Text, den du oft sendest, mit optionalem `;kürzel`. **Neue Vorlage**, **Bearbeiten**, Löschen.
Siehe [Vorlagen](later.md#vorlagen). Synchronisiert.

## Regeln

Diese Bildschirme gehören zu den Regeln, die auf deinem Hub laufen. Jeder hat eine eigene Seite:

| Bildschirm | Was es ist | Seite |
|---|---|---|
| **Regeln** | Deine Regeln in der Reihenfolge, in der sie laufen, mit **Neue Regel**, An/Aus, Reihenfolge, **Bearbeiten** und Löschen; darunter **Limits und Speicher**. | [Regeln](../rules.md), [Limits](../rules/limits.md) |
| **Regelaktivität** | Was Regeln getan haben oder getan hätten, mit Rückgängig. | [Aktivität](../rules/activity.md) |
| **Erfasste Mail** | Kopien, die Regeln aufbewahrt haben. | [Erfasste Mail](../rules/captured-mail.md) |
| **Sendewarteschlange** | Mail, die Regeln umleiten oder weiterleiten, und was deine Aufmerksamkeit braucht. | [Sendewarteschlange](../rules/sending-queue.md) |

## App

### Benachrichtigungen

| Einstellung | Gilt für | Standard |
|---|---|---|
| **Benachrichtige mich über**: **Alle neuen E-Mails**, **Nur Personen**, **Nur VIPs**, **Nichts** | Synchronisiert | **Alle neuen E-Mails** |
| **Ruhezeiten**, mit Start und Ende | Synchronisiert | Aus, 22:00 bis 07:00 Uhr |
| **Absender und Betreff auf dem Handy anzeigen** | Synchronisiert | An |
| **Benachrichtigungen in diesem Browser** / **Benachrichtigungen auf diesem Computer** | Dieses Gerät | An, sobald erlaubt |
| **Ton** | Dieses Gerät | An |
| **Standard-Mail-App** (Desktop-App) | Dieser Computer | |
| **Optionen der Desktop-App…** (Desktop-App) | Dieser Computer | |
| **Warnungen zu Regeln** | Synchronisiert | Nichts eingerichtet |

Einzelheiten unter [Benachrichtigungen](notifications.md) und [Regelwarnungen](../rules/alerts.md).

### Darstellung

**Mit allen deinen Geräten synchronisiert.**

| Einstellung | Auswahl | Standard |
|---|---|---|
| **Design** | **Hell**, **Dunkel**, **System** | **System** |
| **Akzentfarbe** | Die Farbe ausgewählter Elemente und Hauptschaltflächen: acht Farbfelder oder eine eigene Farbe. | Blau (`#3b6cf6`) |
| **Dichte** | **Komfortabel**, **Kompakt** (mehr Unterhaltungen auf dem Bildschirm, je eine Zeile) | **Komfortabel** |
| **Lesebereich** | **Rechts**, **Unten**, **Aus** (die Unterhaltung ersetzt die Liste) | **Rechts** |
| **Mailliste** | **Zeilen** (Absender, Betreff und Vorschau untereinander), **Spalten** (eine Tabelle, siehe [Spaltenlayout](inbox.md#spaltenlayout)) | **Zeilen** |
| **Über der Nachricht** | Was beim Scrollen einer Nachricht sichtbar bleibt: **Scrollt mit**, **Betreff bleibt stehen**, **Betreff und Absender bleiben stehen**. Nur für dieses Gerät. Unter Windows bleiben Betreff und Absender immer stehen. | **Scrollt mit** |
| **Gelesene Nachrichten einklappen** | In einer Unterhaltung werden nur die neueste und die ungelesenen Nachrichten vollständig geöffnet. | An |
| **Nachrichten zu Unterhaltungen gruppieren** | An oder aus | An |
| **Vorschauzeilen** | Zeilen Nachrichtentext unter dem Betreff | |
| **Absenderbilder**, **Nach Datum gruppieren** | An oder aus | An |
| **Zeitformat** | **System**, **12 Stunden**, **24 Stunden** | **System** |

### Lesen und Senden

**Mit allen deinen Geräten synchronisiert.**

| Abschnitt | Einstellung | Auswahl | Standard |
|---|---|---|---|
| **Lesen** | **Als gelesen markieren** | **Beim Öffnen**, **Nach 2 Sekunden**, **Nur auf mein Zeichen** | **Beim Öffnen** |
| | **Bilder in Nachrichten** | **Jedes Mal fragen**, **Von bekannten Personen laden**, **Immer laden**. Siehe [Externe Bilder](inbox.md#externe-bilder). | **Von bekannten Personen laden** |
| | **Nach dem Archivieren oder Löschen** | **Nächste (ältere) Unterhaltung öffnen**, **Vorherige (neuere) Unterhaltung öffnen**, **Zurück zur Liste** | Nächste (ältere) |
| | **Aufgeteilter Posteingang** | An oder aus (**Tabs auswählen** öffnet den aufgeteilten Posteingang) | Aus |
| | **Screener** | An oder aus. Siehe [Screener](screener.md). | Aus |
| | **Lesebestätigungen** (wenn jemand darum bittet) | **Nachfragen**, **Nie senden** | **Nachfragen** |
| | **Nachfassen bei Mails ohne Antwort vorschlagen** | An oder aus | An |
| **Datenschutz und Sicherheit** | **Tracking aus Links entfernen** | An oder aus | An |
| | **Phishing melden an** | Eine Adresse, optional | Leer |
| **Wischen** | **Nach links wischen** | **Archivieren**, **In den Papierkorb legen**, **Als gelesen oder ungelesen markieren**, **Mit Stern markieren**, **Zurückstellen**, **Nichts** | **Archivieren** |
| | **Nach rechts wischen** | Dasselbe | **Als gelesen oder ungelesen markieren** |
| | **Langes Wischen nach links**, **Langes Wischen nach rechts** | Wie kurzes Wischen oder eine beliebige Aktion | Wie kurzes Wischen |
| **Senden** | **Senden rückgängig machen** | **Aus**, **5 Sekunden**, **10 Sekunden**, **20 Sekunden**, **30 Sekunden** | **10 Sekunden** |
| | **Standardantwort** | **Antworten**, **Allen antworten**: was das Antwortfeld unter einer Unterhaltung startet | **Antworten** |
| | **Senden mit** | `⌘/Ctrl+Enter` oder `Enter` (dann beginnt `Shift+Enter` eine neue Zeile) | `⌘/Ctrl+Enter` |
| | **Vor Empfängern außerhalb meiner Organisation warnen**, **Vor dem Senden bestätigen** | An oder aus | Aus |
| | **Senden und archivieren**, **Für neue Nachrichten Lesebestätigung anfordern** | An oder aus | Aus |
| **Zeiten zum Zurückstellen** | **Morgens**, **Abends**, Tag und Zeit fürs Wochenende | | |
| **Wo deine Mail gespeichert wird** | **Vollständige Kopie meiner Mail auf meinem Hub behalten** | An oder aus | Aus |

Wischen funktioniert auf Touchscreens und in der Handy-App; mit der Maus passiert nichts.

**Vollständige Kopie meiner Mail auf meinem Hub behalten.** Die Desktop- und Handy-Apps holen Mail
direkt von deinen Anbietern. Der Hub behält nur dann eine vollständige Kopie deiner Mail, solange
du die Web-App nutzt: Für 7 Tage nach deinem letzten Besuch hält er alles aktuell; danach
beobachtet er nur noch deine Posteingänge (genug für Benachrichtigungen, Regeln, den Screener,
Zurückstellen und Nachfassen) und lässt den Rest, wie er war, bis `POSTERN_HUB_MAIL_COPY_DAYS`
(Standard 30) nach deinem letzten Besuch, dann verwirft er alles außerhalb des aktuellen
Posteingangs. Wenn du zur Web-App zurückkehrst, beginnt ein Aufholen. Aktiviere die Einstellung,
damit der Hub immer eine vollständige, aktuelle Kopie behält, zum Beispiel für schnellere
Websuchen nach einer Pause. Siehe [Konfiguration](../configuration.md).

### Tastenkürzel

**Einzeltasten-Kürzel** (standardmäßig an) und jedes Kürzel mit **Ändern**, **Entfernen** und
**Zurücksetzen**. Synchronisiert. Siehe [Tastenkürzel](shortcuts.md).

### KI-Assistent

Optional **Zusammenfassen**, **Übersetzen** und KI-Antwortentwürfe mit deinem eigenen
API-Schlüssel: Wähle einen **Anbieter** (auch einen OpenAI-kompatiblen oder lokalen) und ein
**Modell**, trage den **API-Schlüssel** ein und schalte **KI-Schaltflächen anzeigen** ein. Dein
Hub spricht mit dem KI-Dienst, und gesendet wird nur, wenn du eine dieser Schaltflächen drückst.

**Neue Mails auf Betrug prüfen** (Standard **Aus**) ist die einzige Ausnahme: Schaltest du es ein,
gehen neue Mails von Unbekannten zur Bewertung an deinen KI-Anbieter. Siehe [Eine zweite Meinung von
der KI](reading.md#eine-zweite-meinung-von-der-ki).

## Hub

### Admin

Wird nur Hub-Admins angezeigt: der Status des Hubs, Personen und Einladungen, die Anmeldung mit
Google und Microsoft und die Postfächer auf dem Hub. Siehe [Admin-Bereich](../admin/admin-panel.md).
