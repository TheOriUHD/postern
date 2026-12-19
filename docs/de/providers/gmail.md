---
description: Ein persönliches Gmail-Konto mit einem App-Passwort oder mit der Google-Anmeldung über deinen eigenen Google-OAuth-Client verbinden.
sidebar: Gmail
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Gmail-Konto verbinden

Diese Seite verbindet ein persönliches `@gmail.com`- oder `@googlemail.com`-Konto. Für deine eigene Domain bei Google lies zusätzlich [Google Workspace](google-workspace.md). Es gibt zwei Wege:

| | App-Passwort (IMAP) | Mit Google anmelden (Gmail-API) |
|---|---|---|
| Einrichtung | 2 Minuten, pro Konto | etwa 15 Minuten, einmal pro Hub; danach ein Klick pro Konto |
| Du brauchst | Bestätigung in zwei Schritten für das Google-Konto | Ein Google-Cloud-Projekt und einen Hub, der über `https://` (oder `localhost`) geöffnet wird |
| Der Hub nutzt | IMAP (`imap.gmail.com`) und SMTP (`smtp.gmail.com`) | Die Gmail-API |
| Neue E-Mails | IMAP IDLE auf dem Posteingang, Prüfung alle 2 Minuten | IMAP IDLE als Türklingel, Prüfung alle 10 Sekunden |
| Labels | Werden als Ordner angezeigt | Echte Labels: Eine Nachricht kann in mehreren gleichzeitig liegen |
| Gut für | Die meisten Leute | Konten ohne App-Passwörter (Advanced Protection), mehrere Gmail-Konten, eine ganze Familie |

Fang mit dem App-Passwort an, wenn du unsicher bist. Du kannst später wechseln: Entferne das Postfach und füge es auf dem anderen Weg neu hinzu.

> [!NOTE]
> Postern liefert keine gemeinsame Google-App mit. Jeder Hub nutzt seinen eigenen OAuth-Client, den der Admin des Hubs in seinem eigenen Google-Cloud-Projekt erstellt. Deine Tokens laufen nur zwischen Google und deinem Hub (und deinen eigenen Geräten).

## Option A: App-Passwort

### Was du brauchst

- Die Bestätigung in zwei Schritten, aktiviert für das Google-Konto.
- Ein Konto ohne Advanced Protection. Google bietet bei Advanced Protection keine App-Passwörter an und blendet sie bei Konten, die nur Sicherheitsschlüssel nutzen, unter Umständen aus. Nimm dann [Option B](#option-b-mit-google-anmelden).

### 1. Bestätigung in zwei Schritten aktivieren

Öffne <https://myaccount.google.com/signinoptions/twosv> (Google-Konto → **Sicherheit** → **Bestätigung in zwei Schritten**) und folge den Schritten.

> **Prüfen:** Die Seite **Sicherheit** zeigt **Bestätigung in zwei Schritten: Ein**.

> **Wenn es nicht geklappt hat:** Bei einem Arbeits- oder Schulkonto muss dein Admin die Bestätigung in zwei Schritten eventuell erlauben. Siehe [Google Workspace](google-workspace.md).

### 2. App-Passwort erstellen

1. Öffne <https://myaccount.google.com/apppasswords>. Melde dich erneut an, wenn Google danach fragt.
2. Gib einen Namen wie `Postern` ein und klicke auf **Erstellen**.
3. Kopiere das 16-stellige Passwort. Die Leerzeichen darin spielen keine Rolle.

Hilfe von Google: <https://support.google.com/accounts/answer/185833>.

> **Prüfen:** Google zeigt das Passwort in einem gelben Kasten, und der Name erscheint in der Liste der App-Passwörter.

> **Wenn es nicht geklappt hat:** „Die gesuchte Einstellung ist für dein Konto nicht verfügbar" bedeutet, dass die Bestätigung in zwei Schritten aus ist, dein Konto Advanced Protection nutzt oder dein Admin App-Passwörter abgeschaltet hat. Nimm [Option B](#option-b-mit-google-anmelden).

### 3. Postfach hinzufügen

1. Öffne in Postern **Einstellungen → Postfächer → Postfach hinzufügen**.
2. Wähle **Google** und gib deine Gmail-Adresse ein.
3. Hat dein Hub die Google-Anmeldung eingerichtet, heißt die Schaltfläche **Mit Google anmelden** und öffnet Google. Um stattdessen das App-Passwort zu nutzen, wähle **Andere**, gib die Adresse ein, klicke auf **Weiter** und wähle **Passwort verwenden**. Ohne Google-Anmeldung auf dem Hub springt der Dialog direkt zum Passwortformular.
4. Füge das App-Passwort bei **App-Passwort** ein, fülle optional **Dein Name auf ausgehenden E-Mails** aus und klicke auf **Verbinden**.

> **Prüfen:** Der Dialog zeigt **you@gmail.com ist verbunden** und einen Fortschrittsbalken. Unter **Einstellungen → Postfächer** zeigt das Postfach **Gmail · E-Mails werden geladen, …% fertig**.

> **Wenn es nicht geklappt hat:** **Die Anmeldung wurde abgelehnt** bedeutet, dass Google das App-Passwort nicht akzeptiert hat: Erstelle ein neues und füge es ohne dein normales Passwort ein. Hat Google dir eine „Kritische Sicherheitswarnung" geschickt, bestätige, dass du es warst, und versuche es erneut.

### Servereinstellungen

Der Hub füllt diese aus. Du brauchst sie nur für eine andere App oder zum Prüfen.

| | Server | Port | Sicherheit |
|---|---|---|---|
| Eingehend (IMAP) | `imap.gmail.com` | 993 | TLS |
| Ausgehend (SMTP) | `smtp.gmail.com` | 465 | TLS |
| Benutzername | deine vollständige Gmail-Adresse | | |

Änderst du dein Google-Passwort, widerruft Google alle App-Passwörter. Das Postfach zeigt dann **Die Anmeldung funktioniert nicht mehr**: Erstelle ein neues App-Passwort und nutze **Erneut verbinden**.

## Option B: Mit Google anmelden

Du erstellst als Admin des Hubs in Google Cloud einen kleinen OAuth-Client, den nur dein Hub nutzt. Er bleibt unverifiziert, was für den persönlichen Gebrauch in Ordnung ist. Danach kann jeder auf deinem Hub Gmail-Konten mit **Mit Google anmelden** hinzufügen.

### Was du brauchst

- Ein Google-Konto, dem das Google-Cloud-Projekt gehört (irgendein Konto, es muss nicht das Postfach sein).
- Deinen Hub, geöffnet über `https://` oder auf `localhost`. Google leitet nur an solche Adressen weiter. Die Adresse muss nicht aus dem Internet erreichbar sein: Eine Tailscale-Adresse wie `https://hub.tailnet-1234.ts.net` funktioniert. Reine IP-Adressen und `http://192.168.1.20` funktionieren nicht. Siehe [Deinen Hub erreichen](../reach.md) und [HTTPS](../reach/https.md).
- `POSTERN_PUBLIC_URL`, gesetzt auf diese Adresse, damit der Weiterleitungs-URI gleich bleibt, egal wie du den Hub öffnest (siehe [Konfiguration](../configuration.md)). Ohne sie nimmt der Hub die Adresse der Anfrage.
- Admin-Rechte auf dem Hub.

Die Konsole von Google ändert sich von Zeit zu Zeit. Die Namen unten entsprechen den Seiten der **Google Auth Platform**; Googles eigene Anleitung findest du unter <https://developers.google.com/workspace/guides/configure-oauth-consent>.

### 1. Projekt erstellen und Gmail-API aktivieren

1. Öffne <https://console.cloud.google.com/> und melde dich an.
2. Öffne oben die Projektauswahl und klicke auf **Neues Projekt**. Nenne es `Postern Hub`, klicke auf **Erstellen** und wähle dann das neue Projekt aus.
3. Öffne **APIs & Dienste → Bibliothek**, suche nach **Gmail API**, öffne sie und klicke auf **Aktivieren**.

> **Prüfen:** **APIs & Dienste → Aktivierte APIs und Dienste** listet die **Gmail API**.

> **Wenn es nicht geklappt hat:** Achte darauf, dass das neue Projekt in der Projektauswahl ausgewählt ist. Das Aktivieren einer API kann eine Minute dauern.

### 2. Zustimmungsbildschirm konfigurieren

Öffne die **Google Auth Platform** (der Menüeintrag hieß früher **OAuth-Zustimmungsbildschirm**). Klicke auf **Jetzt starten**, wenn du danach gefragt wirst.

1. **Branding:** App-Name `Postern Hub`, deine E-Mail-Adresse als Support-E-Mail-Adresse und als Kontakt des Entwicklers. Speichern.
2. **Zielgruppe:** Nutzertyp **Extern**.
3. **Zielgruppe → Veröffentlichungsstatus:** Klicke auf **App veröffentlichen** und bestätige, sodass der Status **In Produktion** lautet. Du musst die App nicht zur Verifizierung einreichen.
4. **Datenzugriff → Bereiche hinzufügen oder entfernen:** Füge unter **Bereiche manuell hinzufügen** `https://mail.google.com/` ein, klicke auf **Zur Tabelle hinzufügen**, dann auf **Aktualisieren** und **Speichern**.

> [!WARNING]
> Lass die App nicht im Status **Test** mit Testnutzern. Im Test beendet Google jede Anmeldung nach 7 Tagen: Jedes Gmail-Postfach zeigt dann einmal pro Woche **Die Anmeldung funktioniert nicht mehr**. Google dokumentiert das unter <https://developers.google.com/identity/protocols/oauth2#expiration>.

Der Hub fragt bei der Anmeldung diese Bereiche an:

| Bereich | Wofür |
|---|---|
| `https://mail.google.com/` | Voller Gmail-Zugriff: lesen, labeln, archivieren, senden und endgültig löschen. Engere Bereiche können nicht endgültig löschen. Er deckt auch die IMAP-Verbindung ab, die der Hub für Push nutzt. |
| `openid`, `email` | Um zu erfahren, welche Gmail-Adresse sich angemeldet hat. |

`openid` und `email` brauchen keinen Eintrag auf der Seite **Datenzugriff**.

> **Prüfen:** **Zielgruppe** zeigt **Veröffentlichungsstatus: In Produktion**, und **Datenzugriff** listet `https://mail.google.com/` unter den eingeschränkten Bereichen.

> **Wenn es nicht geklappt hat:** Fehlt **App veröffentlichen**, bist du in einem Workspace-Projekt mit Nutzertyp **Intern**; das passt nur für Workspace-Konten (siehe [Google Workspace](google-workspace.md)).

#### Optional: Kalender und Postfacheinstellungen

Zwei Funktionen bitten ein Postfach um eine weitere Berechtigung, erst wenn jemand sie nutzt:
**Kalender verbinden** bei einer [Kalendereinladung](../using/invites.md) sowie die
[Abwesenheitsnotiz](../using/out-of-office.md) und Serverfilter. Um sie anzubieten:

1. **APIs & Dienste → Bibliothek:** aktiviere die **Google Calendar API** (die Gmail API deckt
   die Postfacheinstellungen ab).
2. **Datenzugriff → Bereiche hinzufügen oder entfernen:** füge diese beiden unter **Bereiche
   manuell hinzufügen** hinzu, dann **Aktualisieren** und **Speichern**.

| Bereich | Wofür |
|---|---|
| `https://www.googleapis.com/auth/calendar.events` | Einladungen in Google Kalender beantworten, Einladungen eintragen, die dort noch fehlen, abgesagte Termine entfernen und deine Termine auf Überschneidungen prüfen. |
| `https://www.googleapis.com/auth/gmail.settings.basic` | Gmails Abwesenheitsnotiz lesen und ändern und Gmails Filter lesen. |

Ohne sie funktioniert E-Mail wie bisher: Einladungen werden per E-Mail beantwortet, und die
Abwesenheitsnotiz kommt von deinem Hub. Google führt `calendar.events` als vertraulich und
`gmail.settings.basic` als eingeschränkt, wie `https://mail.google.com/`; ein Hub für dich und
einige Leute braucht auch dafür keine Überprüfung.

### 3. OAuth-Client erstellen

1. Öffne in Postern **Einstellungen → Admin** und suche **Anmeldung mit Google und Microsoft**. Kopiere unter **Google (Gmail)** den Weiterleitungs-URI aus Schritt 4 (die Kopieren-Schaltfläche daneben).
2. Öffne in der Google Auth Platform **Clients → Client erstellen**.
3. **Anwendungstyp:** **Webanwendung**. **Name:** `Postern Hub`.
4. **Autorisierte Weiterleitungs-URIs → URI hinzufügen:** Füge den Weiterleitungs-URI ein. Er ist die Adresse deines Hubs, gefolgt von `/api/v1/oauth/callback/google`, zum Beispiel:

   ```text
   https://mail.example.com/api/v1/oauth/callback/google
   ```

   Er muss exakt stimmen: `https`, Host, Port, Pfad, kein Schrägstrich am Ende.
5. Klicke auf **Erstellen**. Kopiere die **Client-ID** und das **Client-Secret** (oder lade die JSON-Datei herunter: Google zeigt das Secret später unter Umständen nicht mehr an).

**Autorisierte JavaScript-Quellen** brauchst du nicht.

> **Prüfen:** **Clients** listet `Postern Hub` als Webanwendung mit deinem Weiterleitungs-URI.

> **Wenn es nicht geklappt hat:** Beginnt der Weiterleitungs-URI in Postern mit `http://` und ist nicht `localhost`, richte zuerst HTTPS ein. Google lehnt solche URIs ab.

### 4. Den Client an deinen Hub übergeben

Füge ihn entweder im Admin-Bereich ein oder lege ihn in der Konfiguration des Hubs fest. Ein Wert in der Konfiguration hat Vorrang: Der Admin-Bereich zeigt dann **In der Konfiguration des Hubs festgelegt**, und seine Felder sind gesperrt.

**Im Admin-Bereich:** **Einstellungen → Admin → Anmeldung mit Google und Microsoft → Google (Gmail)**: Füge die **Client-ID** und das **Client-Secret** ein und klicke auf **Speichern**. Das Secret wird mit dem Schlüssel des Hubs verschlüsselt gespeichert.

**In der Konfiguration:**

::: os docker
Füge die beiden Variablen zu `~/postern/compose.override.yaml` hinzu (leg die Datei an, falls sie nicht existiert):

```yaml
services:
  hub:
    environment:
      POSTERN_GOOGLE_CLIENT_ID: "1234567890-abc.apps.googleusercontent.com"
      POSTERN_GOOGLE_CLIENT_SECRET: "GOCSPX-your-secret"
```

Übernimm die Änderung:

```sh
cd ~/postern && docker compose up -d
```
:::
::: os debian fedora raspi
Füge die beiden Variablen zu `/etc/postern/hub.env` hinzu (die Datei hat sie schon, auskommentiert):

```sh
sudo nano /etc/postern/hub.env
```

```ini
POSTERN_GOOGLE_CLIENT_ID=1234567890-abc.apps.googleusercontent.com
POSTERN_GOOGLE_CLIENT_SECRET=GOCSPX-your-secret
```

Übernimm die Änderung:

```sh
sudo systemctl restart postern-hub
```
:::
::: os windows
Füge die beiden Variablen zu `C:\ProgramData\Postern\Hub\hub.env` hinzu. In PowerShell als Administrator:

```powershell
notepad C:\ProgramData\Postern\Hub\hub.env
```

```ini
POSTERN_GOOGLE_CLIENT_ID=1234567890-abc.apps.googleusercontent.com
POSTERN_GOOGLE_CLIENT_SECRET=GOCSPX-your-secret
```

Übernimm die Änderung:

```powershell
Restart-Service PosternHub
```
:::
::: os desktop
Die Desktop-App verwaltet die Konfiguration ihres Hubs, nutze also den Admin-Bereich. Der eingebaute Hub läuft unter `http://localhost:<port>`, was Google akzeptiert. Der Weiterleitungs-URI im Admin-Bereich enthält diesen Port. Die App behält denselben Port über Neustarts hinweg, solange er frei ist; muss sie einmal einen anderen wählen, füge den neuen Weiterleitungs-URI auch dem Google-Client hinzu.
:::

> **Prüfen:** Der Admin-Bereich zeigt **Google (Gmail)** mit dem Chip **Eingerichtet** (oder **In der Konfiguration des Hubs festgelegt**).

> **Wenn es nicht geklappt hat:** **Die Google-Anmeldung wurde nicht gespeichert. clientSecret is required** bedeutet, dass du nur die Client-ID eingegeben hast. Füge auch das Secret ein.

### 5. Gmail-Konto hinzufügen

1. **Einstellungen → Postfächer → Postfach hinzufügen**, wähle **Google**, gib deine Gmail-Adresse ein und klicke auf **Mit Google anmelden**.
2. Google warnt: **Google hat diese App nicht überprüft**. Das ist erwartet: Es ist deine eigene App. Klicke auf **Erweitert**, dann auf **Weiter zu Postern Hub (unsicher)**.
3. Erlaube den Zugriff auf dein Gmail (setze das Häkchen, falls Google eines anzeigt) und klicke auf **Weiter**.
4. Google schickt dich zurück zu Postern, das **Postfach verbunden. Deine E-Mails werden jetzt geladen.** zeigt.

In der Desktop-App öffnet sich die Google-Seite in deinem normalen Browser. In diesem Browser musst du mit demselben Postern-Konto in der Web-App deines Hubs angemeldet sein. Tippe unter iOS und Android auf **Web-App öffnen** und füge das Postfach dort hinzu; es erscheint dann von selbst auf dem Handy.

> **Prüfen:** **Einstellungen → Postfächer** zeigt die Adresse mit **Gmail · E-Mails werden geladen, …% fertig** und danach **Auf dem neuesten Stand**.

> **Wenn es nicht geklappt hat:** Siehe [Fehlerbehebung](#fehlerbehebung).

Wiederhole Schritt 5 für jedes Gmail-Konto. Alle auf dem Hub nutzen denselben Client.

## Was der Hub mit Gmail macht

### Mit der Google-Anmeldung (Gmail-API)

- **Ordner und Labels.** Die Labels von Gmail sind Ordner in Postern. Posteingang, Gesendet, Entwürfe, Spam, Papierkorb, Markiert und Wichtig werden erkannt. Eine Nachricht kann mehrere Labels tragen. Die Kategorie-Tabs von Gmail (Werbung, Soziale Netzwerke, ...) werden nicht als Ordner angezeigt, und archivierte E-Mails ohne Label liegen nur in „Alle Nachrichten".
- **Aktionen.** Archivieren entfernt das Label „Posteingang". Tags werden als Gmail-Labels gespeichert. Endgültiges Löschen funktioniert wegen des vollen Bereichs `https://mail.google.com/`. Gmail kennt kein Flag „beantwortet", daher wird dieser Status nicht zurückgeschrieben.
- **Unterhaltungen** stammen aus den eigenen Unterhaltungs-IDs von Gmail.
- **Neue E-Mails.** Der Hub hält eine IMAP-Verbindung zu `imap.gmail.com` offen und wartet auf Neuigkeiten im Posteingang (der Pub/Sub-Push von Google bräuchte einen Hub, der aus dem Internet erreichbar ist). Wenn es klingelt, oder alle 10 Sekunden, fragt er die Gmail-API nach Änderungen. Ist IMAP für das Konto abgeschaltet, laufen die 10-Sekunden-Prüfungen allein weiter.
- **Senden** läuft über die Gmail-API. Gmail legt die Kopie selbst in „Gesendet" ab.
- **Geräte.** Die Desktop- und Mobil-Apps synchronisieren Gmail direkt mit demselben OAuth-Client. Der Hub übergibt ihnen das Refresh-Token sowie Client-ID und Secret.

### Mit einem App-Passwort (IMAP)

- Gmail-Labels erscheinen als IMAP-Ordner. **Alle Nachrichten**, **Wichtig** und **Markiert** werden nicht als Ordner synchronisiert, weil sie E-Mails aus anderen Ordnern wiederholen. Archivieren verschiebt eine Nachricht nach „Alle Nachrichten".
- Unterhaltungen nutzen die Thread-IDs von Gmail (die Erweiterung `X-GM-THRID`).
- Der SMTP-Server von Gmail speichert gesendete E-Mails selbst, deshalb legt der Hub keine zweite Kopie an.
- Neue E-Mails: IMAP IDLE auf dem Posteingang, alle Ordner werden alle 2 Minuten geprüft.

## Kontingent

Gmail misst die API-Nutzung pro Google-Konto: 15.000 Einheiten pro Minute und Nutzer. Der Hub und jedes Gerät, das dasselbe Postfach synchronisiert, schöpfen aus demselben Budget, weil sie denselben OAuth-Client nutzen. Postern drosselt sich selbst, damit es das Limit selten erreicht:

| Wer | Anteil am Budget pro Nutzer |
|---|---|
| Der Hub | 60 % |
| Jede Desktop- oder Mobil-App | 30 % |

Dinge, auf die du wartest (eine Nachricht öffnen, senden und Ähnliches), gehen zuerst; das erste Laden und die Arbeit im Hintergrund warten, bis sie dran sind. Antwortet Google trotzdem mit „rate limit exceeded", pausiert der Hub (und beachtet dabei Retry-After von Google), halbiert sein Tempo und wird langsam wieder schneller. **Gmail begrenzt, wie schnell dieses Postfach synchronisiert werden kann. Die Synchronisierung läuft von selbst weiter; du musst nichts tun.** siehst du nur, wenn die Drosselung 15 Minuten oder länger dauert.

`POSTERN_GMAIL_QUOTA_SHARE` überschreibt den Anteil für den Prozess, der die Variable liest, als Bruchteil des Limits pro Nutzer (zum Beispiel `0.8`; Werte über 1 zählen als 1). Setze sie auf dem Hub nur, wenn du weißt, dass kein Gerät dieselben Gmail-Konten synchronisiert; sonst lass sie in Ruhe.

Dokumentation von Google zum Kontingent: <https://developers.google.com/gmail/api/reference/quota>.

## Grenzen

- Ein unverifizierter OAuth-Client kann über seine gesamte Lebensdauer von höchstens **100 Google-Konten** genutzt werden. Das reicht für einen Haushalt locker. Für eine Organisation nimm [eine interne App in Google Workspace](google-workspace.md).
- Alle sehen die Warnung **Google hat diese App nicht überprüft** einmal, wenn sie sich verbinden.
- Die Google-Anmeldung wird nicht angeboten, wenn der Hub über einfaches `http://` auf einer LAN-Adresse geöffnet wird. Der Dialog bietet dann nur das App-Passwort an.
- Die Google-Anmeldung braucht den Hub online: Eine App kann sie nicht starten, solange der Hub nicht erreichbar ist („Für die Verbindung mit Google brauchst du deinen Hub, der gerade nicht erreichbar ist").

## Fehlerbehebung

| Symptom | Ursache | Lösung |
|---|---|---|
| Google zeigt **Fehler 400: redirect_uri_mismatch** | Der Weiterleitungs-URI im Google-Client ist nicht genau der aus dem Admin-Bereich. | Kopiere ihn unter **Einstellungen → Admin** erneut und füge ihn dem Client hinzu. Prüfe `POSTERN_PUBLIC_URL`, Port und `https`. |
| Google zeigt **Zugriff blockiert: … hat den Google-Verifizierungsprozess nicht abgeschlossen** | Die App ist noch im Status **Test**, und du bist kein Testnutzer. | Veröffentliche sie (Schritt 2). |
| Das Postfach zeigt nach etwa einer Woche **Die Anmeldung funktioniert nicht mehr** | Die App war im Test, als du dich verbunden hast. | Veröffentliche sie und wähle dann beim Postfach **Erneut verbinden**. |
| **Diese Anmeldeart ist auf deinem Hub nicht eingerichtet.** | Der Hub hat keinen Google-Client, oder er läuft nicht über `https://` oder auf `localhost`. | Schritt 4, oder richte HTTPS ein. Die Meldung des Hubs lautet „Die Google-Anmeldung ist auf diesem Hub nicht eingerichtet" oder „Die Google-Anmeldung braucht einen Hub, der über HTTPS (oder auf localhost) erreichbar ist. Nutze stattdessen ein App-Passwort mit IMAP oder richte HTTPS ein." |
| **Postfach konnte nicht verbunden werden. Die Google-Anmeldung wurde abgebrochen.** | Du hast auf der Seite von Google auf **Abbrechen** geklickt. | Starte neu. |
| **Postfach konnte nicht verbunden werden. Google hat die Anmeldung abgelehnt. Prüfe die App-Registrierung und versuche es erneut.** | Google hat den Austausch des Codes abgelehnt: falsches Client-Secret, oder der Client wurde gelöscht. | Füge Client-ID und Secret erneut ein. |
| **Postfach konnte nicht verbunden werden. Dieser Anmeldelink ist abgelaufen. Bitte versuche es erneut.** | Es sind mehr als 10 Minuten vergangen, oder der Link wurde schon benutzt. | Starte neu. |
| **Postfach konnte nicht verbunden werden. Melde dich am Hub mit dem Konto an, das das Hinzufügen des Postfachs gestartet hat, und versuche es erneut.** | Der Browser, der von Google zurückgekommen ist, ist als jemand anderes oder gar nicht am Hub angemeldet (typisch bei der Desktop-App). | Melde dich in diesem Browser mit deinem Konto in der Web-App des Hubs an und starte neu. |
| **Postfach konnte nicht verbunden werden. Der Anbieter hat keinen Offline-Zugriff gewährt. Entferne den Zugriff der App in deinen Kontoeinstellungen und versuche es erneut.** | Google hat kein Refresh-Token ausgegeben. | Entferne **Postern Hub** unter <https://myaccount.google.com/permissions> und melde dich erneut an. |
| **Postfach konnte nicht erneut verbunden werden. Du hast dich als … angemeldet, aber dieses Postfach gehört zu ….** | Du hast auf der Seite von Google ein anderes Google-Konto gewählt. | Verbinde dich erneut und wähle das richtige Konto. |
| Google zeigt **Diese App ist blockiert** oder **admin_policy_enforced** | Ein Workspace-Admin blockiert die App. | Siehe [Google Workspace](google-workspace.md). |
| **Die Anmeldung wurde abgelehnt** bei einem App-Passwort | Falsches oder widerrufenes App-Passwort. | Erstelle ein neues App-Passwort. |

Um die Verbindung zu trennen, entfernst du das Postfach in Postern und widerrufst dann den Zugriff unter <https://myaccount.google.com/permissions> (bei der Google-Anmeldung) oder löschst das App-Passwort unter <https://myaccount.google.com/apppasswords>.
