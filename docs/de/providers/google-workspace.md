---
description: Google-Workspace-Konten mit deinem eigenen internen OAuth-Client oder einem App-Passwort verbinden, und die Admin-Einstellungen in Workspace, die sie blockieren können.
sidebar: Google Workspace
---

# Google-Workspace-Konto verbinden

Google-Workspace-Konten (deine eigene Domain, gehostet bei Google) funktionieren wie [persönliche Gmail-Konten](gmail.md), mit einem Vorteil: Wenn du das Workspace verwaltest, kann dein OAuth-Client eine **interne** App sein. Interne Apps brauchen keine Verifizierung, zeigen keine Warnung, kennen keine Grenze von 100 Konten und lassen Anmeldungen nicht nach 7 Tagen ablaufen. Diese Seite behandelt, was bei Workspace anders ist.

| Weg | Wann |
|---|---|
| **Interner OAuth-Client** (empfohlen) | Du bist Workspace-Admin, oder der Admin erstellt den Client für dich. |
| **App-Passwort** | Dein Admin erlaubt die Bestätigung in zwei Schritten und App-Passwörter, und IMAP ist aktiviert. |
| **Externer OAuth-Client** | Derselbe Hub muss auch persönliche `@gmail.com`-Konten per Google-Anmeldung verbinden. Siehe [Persönliches Gmail und Workspace auf einem Hub](#persönliches-gmail-und-workspace-auf-einem-hub). |

## So erkennt Postern Workspace

Wenn du `you@example.com` eingibst, schlägt der Hub die MX-Einträge der Domain nach. Zeigen sie auf Google (`*.google.com` oder `*.googlemail.com`), nennt der Dialog den Anbieter **Google Workspace** (zum Beispiel **Google Workspace verbinden**) und zeigt: „Diese Domain nutzt Google Workspace. Melde dich mit Google an und nutze dafür deinen eigenen OAuth-Client (als interne App, ohne Verifizierung), oder nutze ein App-Passwort über IMAP, falls dein Administrator es erlaubt."

Unter **Einstellungen → Postfächer** trägt das Postfach in beiden Fällen die Bezeichnung **Gmail**.

## Option A: Interner OAuth-Client

### Was du brauchst

- Ein Workspace-Admin-Konto (oder einen Admin, der die Schritte 1 bis 3 für dich erledigt).
- Deinen Hub, geöffnet über `https://` oder auf `localhost`, und `POSTERN_PUBLIC_URL` auf diese Adresse gesetzt. Siehe [Gmail: Was du brauchst](gmail.md#was-du-brauchst-1).
- Admin-Rechte auf dem Hub.

### 1. Projekt in deiner Organisation erstellen

1. Öffne <https://console.cloud.google.com/> und melde dich mit deinem Workspace-Konto an.
2. Klicke in der Projektauswahl auf **Neues Projekt**. Wähle unter **Organisation** (oder **Standort**) deine Workspace-Organisation. Nenne das Projekt `Postern Hub` und klicke auf **Erstellen**.
3. Öffne **APIs & Dienste → Bibliothek**, suche nach **Gmail API** und klicke auf **Aktivieren**.

> **Prüfen:** Die Projektauswahl zeigt `Postern Hub` unter deiner Organisation, und **Aktivierte APIs und Dienste** listet die **Gmail API**.

> **Falls es nicht geklappt hat:** Erscheint deine Organisation nicht, darf dein Konto dort keine Projekte erstellen. Bitte einen Workspace-Admin um die Rolle **Projektersteller**.

### 2. Zustimmungsbildschirm als intern konfigurieren

1. Öffne die **Google Auth Platform** und klicke auf **Jetzt starten**, falls du dazu aufgefordert wirst.
2. **Branding:** App-Name `Postern Hub`, Support-E-Mail-Adresse und Kontakt des Entwicklers.
3. **Zielgruppe:** Nutzertyp **Intern**. Interne Apps haben weder den Status „Test" noch „In Produktion" und brauchen keine Verifizierung.
4. **Datenzugriff → Bereiche hinzufügen oder entfernen:** Füge `https://mail.google.com/` unter **Bereiche manuell hinzufügen** hinzu, dann **Aktualisieren** und **Speichern**.

> **Prüfen:** Unter **Zielgruppe** steht **Nutzertyp: Intern**.

> **Falls es nicht geklappt hat:** **Intern** wird nur für Projekte innerhalb einer Workspace-Organisation angeboten. Gehe zurück zu Schritt 1.

### 3. Client erstellen und deinem Hub geben

Folge [Gmail, Schritt 3](gmail.md#3-oauth-client-erstellen) und [Gmail, Schritt 4](gmail.md#4-den-client-an-deinen-hub-übergeben) unverändert: ein Client vom Typ **Webanwendung** mit dem Weiterleitungs-URI aus **Einstellungen → Admin → Anmeldung mit Google und Microsoft**, dann die Client-ID und das Secret im Admin-Bereich oder in `POSTERN_GOOGLE_CLIENT_ID` und `POSTERN_GOOGLE_CLIENT_SECRET`.

> **Prüfen:** Der Admin-Bereich zeigt **Google (Gmail)** als **Eingerichtet** oder **In der Konfiguration des Hubs festgelegt**.

> **Falls es nicht geklappt hat:** Siehe die [Fehlerbehebung für Gmail](gmail.md#fehlerbehebung).

### 4. App in der Admin-Konsole erlauben (wenn deine Organisation Apps einschränkt)

Wenn deine Organisation einschränkt, welche Apps auf Google-Daten zugreifen dürfen, markiere den Client als vertrauenswürdig:

1. Öffne die Google-Admin-Konsole, <https://admin.google.com/>.
2. Gehe zu **Sicherheit → Zugriffs- und Datenkontrolle → API-Steuerung**.
3. Klicke auf **Zugriff durch Drittanbieter-Apps verwalten**, dann auf **App hinzufügen → OAuth-Appname oder Client-ID**.
4. Suche nach deiner Client-ID, wähle sie aus, lege fest, für wen sie gilt, und setze sie auf **Vertrauenswürdig**.

Hilfe von Google: <https://support.google.com/a/answer/7281227>.

> **Prüfen:** Die App erscheint in der Liste mit dem Zugriff **Vertrauenswürdig**.

> **Falls es nicht geklappt hat:** Änderungen in der Admin-Konsole können eine Weile dauern, bis sie wirken. Warte ab und versuche die Anmeldung noch einmal.

### 5. Postfach hinzufügen

**Einstellungen → Postfächer → Postfach hinzufügen**, wähle **Google**, gib deine Arbeitsadresse ein und klicke auf **Mit Google anmelden**. Interne Apps zeigen keine Warnung „nicht verifiziert". Erlaube den Zugriff, und du bist zurück in Postern.

> **Prüfen:** **Einstellungen → Postfächer** zeigt die Adresse mit **E-Mails werden geladen, …% fertig**.

> **Falls es nicht geklappt hat:** Siehe [Fehlerbehebung](#fehlerbehebung).

## Option B: App-Passwort

### 1. Sicherstellen, dass dein Admin es erlaubt

In der Google-Admin-Konsole:

- **Sicherheit → Authentifizierung → Bestätigung in zwei Schritten**: **Nutzern erlauben, die Bestätigung in zwei Schritten zu aktivieren** muss aktiviert sein. Organisationen, die nur Sicherheitsschlüssel erzwingen, blenden App-Passwörter unter Umständen aus.
- **Apps → Google Workspace → Gmail → Zugriff für Endnutzer**: **POP- und IMAP-Zugriff** muss für deine Nutzer aktiviert sein. Hilfe von Google: <https://support.google.com/a/answer/105694>.

> **Prüfen:** Du kannst mit deinem Arbeitskonto <https://myaccount.google.com/apppasswords> öffnen.

> **Falls es nicht geklappt hat:** „Die gesuchte Einstellung ist für dein Konto nicht verfügbar" bedeutet, dass App-Passwörter für dich nicht erlaubt sind. Nutze Option A.

### 2. App-Passwort erstellen und Postfach hinzufügen

Folge [Gmail, Option A](gmail.md#option-a-app-passwort) ab Schritt 1. Wähle im Dialog **Andere** und gib deine Arbeitsadresse ein, damit du **Passwort verwenden** wählen kannst (bei **Google** geht es direkt zur Google-Anmeldung, wenn der Hub sie hat).

| | Server | Port | Sicherheit |
|---|---|---|---|
| Eingehend (IMAP) | `imap.gmail.com` | 993 | TLS |
| Ausgehend (SMTP) | `smtp.gmail.com` | 465 | TLS |
| Benutzername | deine vollständige Arbeitsadresse | | |

> **Prüfen:** Das Postfach zeigt **Gmail · E-Mails werden geladen, …% fertig**.

> **Falls es nicht geklappt hat:** **Die Anmeldung wurde abgelehnt** bedeutet meist, dass der IMAP-Zugriff für dein Konto deaktiviert oder das App-Passwort falsch ist.

## Was der Hub mit Workspace macht

Dasselbe wie bei [Gmail](gmail.md#was-der-hub-mit-gmail-macht). Ein Unterschied ist in Organisationen wichtiger: Bei der Anmeldung mit Google nutzt der Hub eine IMAP-Verbindung zu `imap.gmail.com`, um schnell von neuen E-Mails zu erfahren. Hat dein Admin IMAP abgeschaltet, funktioniert die Anmeldung trotzdem, und der Hub prüft stattdessen alle 10 Sekunden über die Gmail-API auf Änderungen.

Aliase deines Workspace-Kontos (zum Beispiel `sales@example.com`) kannst du unter **Einstellungen → Identitäten & Signaturen** hinzufügen. Gmail muss sie ebenfalls als **E-Mail senden als**-Adressen kennen, sonst sendet es mit deiner Hauptadresse.

## Persönliches Gmail und Workspace auf einem Hub

Ein Hub hat **einen** Google-OAuth-Client. Ein interner Client akzeptiert nur Konten aus seiner eigenen Organisation, daher können persönliche `@gmail.com`-Konten ihn nicht nutzen. Wähle eines davon:

- den internen Client für Workspace-Konten und **App-Passwörter** für persönliches Gmail, oder
- einen **externen Client „In Produktion"** für alle. Die Grenze von 100 Konten und die Warnung „nicht verifizierte App" gelten dann auch für die Workspace-Konten (siehe [Gmail: Grenzen](gmail.md#grenzen)).

## Fehlerbehebung

| Symptom | Ursache | Lösung |
|---|---|---|
| Google zeigt **Fehler 403: org_internal** | Du hast dich mit einem Konto außerhalb der Organisation des Clients angemeldet. | Nutze ein Konto dieser Organisation oder einen externen Client. |
| Google zeigt **Diese App ist blockiert** oder **admin_policy_enforced** | Deine Organisation schränkt Apps von Drittanbietern ein. | Schritt 4: Markiere den Client als **Vertrauenswürdig**. |
| Seite für App-Passwörter nicht verfügbar | App-Passwörter sind für dich deaktiviert, oder die Bestätigung in zwei Schritten ist aus. | Frage deinen Admin oder nutze Option A. |
| **Die Anmeldung wurde abgelehnt** bei einem App-Passwort | IMAP ist für dein Konto deaktiviert, oder das Passwort ist falsch. | Prüfe **POP- und IMAP-Zugriff** in der Admin-Konsole; erstelle ein neues App-Passwort. |
| E-Mails kommen mit einigen Sekunden Verzögerung an | IMAP ist aus, daher prüft der Hub alle 10 Sekunden, statt auf die Meldung von IMAP zu warten. | Du musst nichts tun, oder aktiviere IMAP für das Konto. |

Weitere Meldungen und ihre Lösungen stehen in der [Fehlerbehebung für Gmail](gmail.md#fehlerbehebung).
