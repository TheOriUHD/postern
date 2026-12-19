---
description: Outlook.com- und Microsoft-365-Postfächer über Microsoft Graph verbinden, mit deiner eigenen Microsoft-Entra-App, Anmeldung im Browser oder per Anmeldecode.
sidebar: Microsoft 365 und Outlook
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Microsoft 365 und Outlook.com verbinden

Diese Seite behandelt Adressen von Outlook.com, Hotmail, Live und MSN sowie Arbeits- und Schulkonten bei Microsoft 365. Der Hub spricht über **Microsoft Graph** mit ihnen und meldet sich mit deinem Microsoft-Konto an. Passwörter und App-Passwörter funktionieren nicht: Microsoft hat die Passwort-Anmeldung für E-Mails bei diesen Konten abgeschaltet.

Bevor jemand ein Microsoft-Postfach hinzufügen kann, registriert der Admin des Hubs einmal eine kostenlose App in Microsoft Entra und gibt deren Client-ID an den Hub weiter. Postern liefert keine gemeinsame Microsoft-App mit.

## So funktioniert die Anmeldung

Es gibt zwei Wege, und der Dialog bietet an, was dein Hub kann:

| | Mit Microsoft anmelden (Browser) | Mit Code anmelden |
|---|---|---|
| Schaltfläche | **Mit Microsoft anmelden** | **Mit Microsoft per Code anmelden** (oder **Mit Microsoft anmelden**, wenn es der einzige Weg ist) |
| Was passiert | Die Anmeldeseite von Microsoft öffnet sich und schickt dich zurück zum Hub. | Postern zeigt einen kurzen Code; du gibst ihn auf einem beliebigen Gerät unter `microsoft.com/devicelogin` ein. |
| Voraussetzung | Der Hub, geöffnet über `https://` oder auf `localhost`, und ein Weiterleitungs-URI in der App-Registrierung | **Öffentliche Clientflows zulassen** in der App-Registrierung |
| Blockiert durch | Nichts Besonderes | Organisationen mit Entra-**Sicherheitsstandards** oder Richtlinien, die den Geräte-Code-Ablauf blockieren |

Hat der Hub eine `https://`-Adresse, steht die Anmeldung im Browser an erster Stelle und der Code ist der Ausweg. Bei einer einfachen `http://`-LAN-Adresse wird nur der Code angeboten. Die Handy-Apps nutzen immer den Code.

In beiden Fällen gehen die Tokens nur an deinen Hub. Das Gerät, auf dem du den Code eingibst, sieht sie nie.

## Was du brauchst

- Ein Microsoft-Konto, das App-Registrierungen in Microsoft Entra erstellen darf. Das kann jedes Microsoft-Konto (persönliche Konten bekommen ein Standardverzeichnis). In einer Firma muss unter Umständen ein Entra-Admin das übernehmen oder die App genehmigen.
- Admin-Rechte auf dem Hub.
- Für die Anmeldung im Browser: der Hub über `https://` (siehe [HTTPS](../reach/https.md)) und `POSTERN_PUBLIC_URL` auf diese Adresse gesetzt (siehe [Konfiguration](../configuration.md)).

## 1. App in Microsoft Entra registrieren

Anleitung von Microsoft: <https://learn.microsoft.com/en-us/entra/identity-platform/quickstart-register-app>.

1. Öffne <https://entra.microsoft.com/> und melde dich an.
2. Gehe zu **Entra ID → App-Registrierungen** (ältere Menüs: **Identität → Anwendungen → App-Registrierungen**) und klicke auf **Neue Registrierung**.
3. **Name:** `Postern Hub`.
4. **Unterstützte Kontotypen:** Wähle den, der zu den Postfächern passt, die du verbinden willst. Er bestimmt den Tenant-Wert in Schritt 4.

   | Unterstützte Kontotypen | Postfächer | Tenant-Wert |
   |---|---|---|
   | Konten in einem beliebigen Organisationsverzeichnis und persönliche Microsoft-Konten | Outlook.com und Arbeits- oder Schulkonten | `common` |
   | Nur persönliche Microsoft-Konten | Nur Outlook.com, Hotmail, Live | `consumers` |
   | Konten in einem beliebigen Organisationsverzeichnis | Arbeits- oder Schulkonten beliebiger Firmen | `organizations` |
   | Nur Konten in diesem Organisationsverzeichnis | Nur deine Firma | deine Tenant-ID oder Domain, zum Beispiel `example.com` |

5. Lass den **Umleitungs-URI** vorerst leer und klicke auf **Registrieren**.

> **Prüfen:** Die Seite **Übersicht** der App zeigt eine **Anwendungs-ID (Client)** (eine GUID wie `00000000-0000-0000-0000-000000000000`).

> **Wenn es nicht geklappt hat:** Ist **Neue Registrierung** ausgegraut, erlaubt deine Organisation Nutzern nicht, Apps zu registrieren. Frag einen Entra-Admin.

## 2. Authentifizierung einrichten

Öffne die Seite **Authentifizierung** der App.

1. **Für die Anmeldung mit Code:** Setze unter **Erweiterte Einstellungen** **Öffentliche Clientflows zulassen** auf **Ja** und klicke auf **Speichern**.
2. **Für die Anmeldung im Browser** (nur wenn dein Hub über `https://` oder auf `localhost` läuft): Klicke auf **Plattform hinzufügen → Mobil- und Desktopanwendungen**, gib einen benutzerdefinierten Umleitungs-URI ein und klicke auf **Konfigurieren**:

   ```text
   https://mail.example.com/api/v1/oauth/callback/microsoft
   ```

   Es ist die Adresse deines Hubs, gefolgt von `/api/v1/oauth/callback/microsoft`, genau so, ohne Schrägstrich am Ende. Nimm **Mobil- und Desktopanwendungen**, nicht **Web**: Der Hub meldet sich als öffentlicher Client ohne Secret an, und Microsoft lehnt das bei einem **Web**-Weiterleitungs-URI ab.

Du brauchst kein Client-Secret und kein Zertifikat.

> **Prüfen:** **Authentifizierung** zeigt **Öffentliche Clientflows zulassen: Ja** und, falls du ihn hinzugefügt hast, den Umleitungs-URI unter **Mobil- und Desktopanwendungen**.

> **Wenn es nicht geklappt hat:** Lässt du den Umleitungs-URI weg, scheitert die Anmeldung im Browser mit `AADSTS50011`, und du kannst weiterhin den Code nutzen.

## 3. Berechtigungen hinzufügen

Öffne **API-Berechtigungen → Berechtigung hinzufügen → Microsoft Graph → Delegierte Berechtigungen** und füge hinzu:

| Berechtigung | Wofür |
|---|---|
| `Mail.ReadWrite` | E-Mails lesen, markieren, verschieben, löschen, Ordner und Kategorien verwalten |
| `Mail.Send` | E-Mails senden |
| `User.Read` | Die Postfachadresse des Kontos lesen, das sich angemeldet hat |
| `offline_access` | Ein Refresh-Token erhalten, damit der Hub weiter synchronisiert, ohne dich erneut zu fragen |
| `IMAP.AccessAsUser.All` | Die Push-Verbindung: Der Hub hält eine IMAP-Verbindung offen, um sofort von neuen E-Mails zu erfahren |

Der Hub fragt bei der Anmeldung genau danach. Wenn du sie hier hinzufügst, kann ein Admin sie im Voraus für die ganze Organisation genehmigen. In einer Firma, in der Nutzer Apps nicht selbst zustimmen dürfen, klickt ein Admin auf derselben Seite auf **Administratoreinwilligung für (deine Organisation) erteilen**. Anleitung von Microsoft: <https://learn.microsoft.com/en-us/entra/identity/enterprise-apps/grant-admin-consent>.

> **Prüfen:** Die Liste zeigt die fünf Berechtigungen; mit Administratoreinwilligung steht bei jeder **Erteilt für (deine Organisation)**.

> **Wenn es nicht geklappt hat:** Ohne `IMAP.AccessAsUser.All` funktioniert alles weiter, aber neue E-Mails werden nur von den regelmäßigen Prüfungen (alle 45 Sekunden) aufgenommen.

Zwei weitere Berechtigungen sind optional. Der Hub bittet ein Postfach erst darum, wenn jemand die
Funktion nutzt: **Kalender verbinden** bei einer [Kalendereinladung](../using/invites.md) sowie
die [Abwesenheitsnotiz](../using/out-of-office.md) und Serverfilter.

| Berechtigung | Wofür |
|---|---|
| `Calendars.ReadWrite` | Einladungen im Outlook-Kalender beantworten (mit Notiz oder vorgeschlagener neuer Zeit), abgesagte Termine entfernen und deinen Kalender auf Überschneidungen prüfen |
| `MailboxSettings.ReadWrite` | Outlooks automatische Antworten lesen und ändern und die Posteingangsregeln lesen |

Füge sie genauso hinzu und erteile auch für sie die Administratoreinwilligung, wo Nutzer nicht
selbst zustimmen dürfen. Ohne sie werden Einladungen per E-Mail beantwortet, und die
Abwesenheitsnotiz kommt von deinem Hub.

## 4. Client-ID an deinen Hub übergeben

Nutze entweder den Admin-Bereich oder die Konfiguration des Hubs. Ein Wert in der Konfiguration hat Vorrang: Der Admin-Bereich zeigt dann **In der Konfiguration des Hubs festgelegt**, und seine Felder sind gesperrt.

**Im Admin-Bereich:** **Einstellungen → Admin → Anmeldung mit Google und Microsoft → Microsoft (Outlook, Microsoft 365)**: Füge die **Anwendungs-ID (Client)** ein, gib den Tenant-Wert aus Schritt 1 ein (leer bedeutet `common`) und klicke auf **Speichern**.

**In der Konfiguration:**

::: os docker
Füge die Variablen zu `~/postern/compose.override.yaml` hinzu (leg die Datei an, falls sie nicht existiert):

```yaml
services:
  hub:
    environment:
      POSTERN_MICROSOFT_CLIENT_ID: "00000000-0000-0000-0000-000000000000"
      POSTERN_MICROSOFT_TENANT: "common"
```

Übernimm die Änderung:

```sh
cd ~/postern && docker compose up -d
```
:::
::: os debian fedora raspi
Füge die Variablen zu `/etc/postern/hub.env` hinzu (sie stehen dort schon, auskommentiert):

```sh
sudo nano /etc/postern/hub.env
```

```ini
POSTERN_MICROSOFT_CLIENT_ID=00000000-0000-0000-0000-000000000000
POSTERN_MICROSOFT_TENANT=common
```

Übernimm die Änderung:

```sh
sudo systemctl restart postern-hub
```
:::
::: os windows
Füge die Variablen zu `C:\ProgramData\Postern\Hub\hub.env` hinzu. In PowerShell als Administrator:

```powershell
notepad C:\ProgramData\Postern\Hub\hub.env
```

```ini
POSTERN_MICROSOFT_CLIENT_ID=00000000-0000-0000-0000-000000000000
POSTERN_MICROSOFT_TENANT=common
```

Übernimm die Änderung:

```powershell
Restart-Service PosternHub
```
:::
::: os desktop
Die Desktop-App verwaltet die Konfiguration ihres Hubs, nutze also den Admin-Bereich. Der eingebaute Hub läuft unter `http://localhost:<port>`. Für die Anmeldung im Browser fügst du `http://localhost:<port>/api/v1/oauth/callback/microsoft` mit diesem Port als Umleitungs-URI hinzu; die Anmeldung mit Code funktioniert auch ohne.
:::

`POSTERN_MICROSOFT_TENANT` akzeptiert `common`, `organizations`, `consumers`, eine Tenant-ID oder eine Domain. Der Admin-Bereich lehnt Werte mit `/`, `?`, `#`, `:` oder Leerzeichen ab („Ungültiger Tenant").

> **Prüfen:** Der Admin-Bereich zeigt **Microsoft (Outlook, Microsoft 365)** als **Eingerichtet** oder **In der Konfiguration des Hubs festgelegt**.

> **Wenn es nicht geklappt hat:** **Die Microsoft-Anmeldung wurde nicht gespeichert**, gefolgt von einem Grund; korrigiere den genannten Wert.

## 5. Postfach hinzufügen

1. **Einstellungen → Postfächer → Postfach hinzufügen**, wähle **Microsoft**, gib deine Adresse ein und klicke auf **Mit Microsoft anmelden**.
2. **Anmeldung im Browser:** Die Seite von Microsoft öffnet sich. Wähle oder gib dein Konto ein, melde dich an und akzeptiere die Berechtigungen. Du kommst zurück zu Postern: **Postfach verbunden. Deine E-Mails werden jetzt geladen.** In der Desktop-App öffnet sich die Seite in deinem normalen Browser, in dem du mit demselben Postern-Konto in der Web-App deines Hubs angemeldet sein musst.
3. **Anmeldung mit Code:** Postern zeigt **Öffne die Anmeldeseite von Microsoft und gib diesen Code ein:** und einen Code wie `F4K9QX2M`. Klicke auf **Code kopieren**, dann auf **microsoft.com/devicelogin öffnen** (jedes Gerät funktioniert), füge den Code ein, melde dich an und akzeptiere. Postern zeigt **Warte darauf, dass du auf der Seite von Microsoft fertig wirst …** und dann **you@outlook.com ist verbunden**. Auf dem Handy tippst du auf **Code kopieren und Anmeldung öffnen**.

Der Code ist etwa 15 Minuten gültig.

> **Prüfen:** **Einstellungen → Postfächer** zeigt die Adresse mit **Outlook · E-Mails werden geladen, …% fertig** und danach **Auf dem neuesten Stand**.

> **Wenn es nicht geklappt hat:** Siehe [Fehlerbehebung](#fehlerbehebung).

## Servereinstellungen

Du musst nichts eingeben: Der Hub nutzt Microsoft Graph unter `https://graph.microsoft.com/v1.0` und für Push IMAP auf `outlook.office365.com`, Port 993, TLS. Zur Referenz, die IMAP- und SMTP-Server, die Microsoft veröffentlicht:

| | Server | Port | Sicherheit |
|---|---|---|---|
| IMAP | `outlook.office365.com` | 993 | TLS |
| SMTP (Outlook.com) | `smtp-mail.outlook.com` | 587 | STARTTLS |
| SMTP (Microsoft 365) | `smtp.office365.com` | 587 | STARTTLS |

Postern nutzt sie nicht mit einem Passwort.

## Was der Hub mit Microsoft macht

- **Konto erkennen.** Adressen von Outlook.com, Hotmail, Live, Windows Live, MSN und Passport sind bekannt. Deine eigene Domain wird als Microsoft 365 erkannt, wenn ihre MX-Einträge auf `*.protection.outlook.com` zeigen; der Dialog sagt dann: „Diese Domain nutzt Microsoft 365. Melde dich mit deinem Arbeits- oder Schulkonto an (OAuth). Manche Organisationen verlangen, dass ein Administrator die App zuerst genehmigt."
- **Ordner.** Alle E-Mail-Ordner und Unterordner werden synchronisiert. Posteingang, Gesendete Elemente, Entwürfe, Archiv, Gelöschte Elemente und Junk-E-Mail erkennt er. Postausgang, Unterhaltungsverlauf und Synchronisierungsprobleme lässt er aus. Jede Nachricht liegt in genau einem Ordner.
- **Tags** werden als Outlook-Kategorien gespeichert.
- **Unterhaltungen** stammen aus den Unterhaltungs-IDs von Outlook.
- **Status „beantwortet"** gibt es über Graph nicht, daher kann Postern ihn bei Microsoft-Postfächern weder anzeigen noch setzen.
- **Neue E-Mails.** Der eigene Push von Graph braucht einen Hub, der aus dem Internet erreichbar ist. Deshalb hält der Hub eine IMAP-Verbindung zu `outlook.office365.com` offen und wartet auf Neuigkeiten im Posteingang. Wenn es klingelt, oder alle 45 Sekunden, fragt er Graph nach Änderungen. Ist IMAP für das Postfach abgeschaltet, laufen die 45-Sekunden-Prüfungen allein weiter.
- **Senden** läuft über Graph. Exchange speichert die Kopie in „Gesendete Elemente". Nachrichten über 4 MB werden in Teilen gesendet (Entwurf, dann Anhänge über Upload-Sitzungen), bis 150 MB.
- **Geräte.** Die Desktop- und Mobil-Apps synchronisieren Microsoft-Postfächer direkt; der Hub übergibt ihnen das Refresh-Token und die Client-ID.

Postfächer, die verbunden wurden, bevor der Hub `IMAP.AccessAsUser.All` angefragt hat, haben keine Push-Verbindung. Nutze einmal **Anmeldung aktualisieren**, um die Einwilligung zu erteilen; bis dahin gelten die 45-Sekunden-Prüfungen.

## Grenzen

- Microsoft drosselt starke Nutzung von Graph. Der Hub wartet, wie Microsoft es verlangt, und macht dann weiter. **Outlook begrenzt, wie schnell dieses Postfach synchronisiert werden kann** siehst du nur, wenn es 15 Minuten oder länger dauert.
- Das Senden ist auf 150 MB pro Nachricht begrenzt, zusätzlich zu den Größenlimits deiner Organisation.
- Ein volles Microsoft-Postfach zeigt **Dieses Postfach ist beim Anbieter voll. Schaffe dort Platz, dann läuft die Synchronisierung weiter.**

## Fehlerbehebung

### Meldungen in Postern

| Meldung | Ursache | Lösung |
|---|---|---|
| **Diese Anmeldeart ist auf deinem Hub nicht eingerichtet.** | Auf dem Hub gibt es keine Microsoft-Client-ID („Die Microsoft-Anmeldung ist auf diesem Hub nicht eingerichtet. Ein Administrator kann in Einstellungen → Anbieter eine Microsoft-Client-ID hinterlegen."), oder die Anmeldung im Browser wurde auf einem Hub ohne `https://` gestartet. | Schritt 4. Die Einstellung steht unter **Einstellungen → Admin**. |
| Der Dialog fragt bei einer Outlook-Adresse nach einem Passwort | Der Hub hat keine Microsoft-Client-ID und weicht deshalb auf IMAP mit Passwort aus, was Microsoft ablehnt. | Richte die Client-ID ein (Schritte 1 bis 4) und starte neu. |
| **Microsoft hat die Anmeldung nicht gestartet. Prüfe Client-ID und Tenant.** | Microsoft hat die Code-Anfrage abgelehnt. | Prüfe Client-ID, Tenant-Wert und **Öffentliche Clientflows zulassen**. |
| **Der Code ist abgelaufen. Starte neu, um einen neuen zu bekommen.** | Du bist nicht innerhalb der Gültigkeit des Codes (etwa 15 Minuten) fertig geworden. | Starte neu. |
| **Die Anmeldung wurde abgelehnt.** | Du oder ein Admin hat die Berechtigungen abgelehnt. | Starte neu und akzeptiere, oder bitte um Administratoreinwilligung. |
| **Der Hub wurde während der Anmeldung neu gestartet. Starte neu.** | Der Hub wurde neu gestartet, während er auf den Code wartete. | Starte neu. |
| **Die Postfachadresse dieses Microsoft-Kontos konnte nicht gelesen werden.** | Das Konto hat kein Exchange-Postfach, oder `User.Read` wurde nicht erteilt. | Nimm ein Konto mit Postfach; prüfe die Berechtigungen. |
| **Postfach konnte nicht verbunden werden. Die Microsoft-Anmeldung wurde abgebrochen.** | Du hast auf der Seite von Microsoft abgebrochen. | Starte neu. |
| **Postfach konnte nicht verbunden werden. Die Microsoft-Anmeldung ist fehlgeschlagen: …** | Microsoft hat einen Fehler gemeldet; der `AADSTS`-Code steht im Text. | Siehe die Tabelle unten. |
| **Postfach konnte nicht verbunden werden. Microsoft hat die Anmeldung abgelehnt. Prüfe die App-Registrierung und versuche es erneut.** | Der Austausch des Codes ist fehlgeschlagen, meist weil die Weiterleitung als **Web** statt als **Mobil- und Desktopanwendungen** registriert ist. | Korrigiere Schritt 2. |
| **Postfach konnte nicht verbunden werden. Melde dich am Hub mit dem Konto an, das das Hinzufügen des Postfachs gestartet hat, und versuche es erneut.** | Der Browser, der von Microsoft zurückgekommen ist, ist nicht als du am Hub angemeldet. | Melde dich in diesem Browser in der Web-App des Hubs an und starte neu. |
| **Die Anmeldung funktioniert nicht mehr. Verbinde dich erneut, um weiter E-Mails zu empfangen.** | Passwortänderung, widerrufene Einwilligung oder eine Richtlinie, die die Sitzung beendet hat. | **Erneut verbinden** und noch einmal anmelden. |

### Microsoft-Fehlercodes

| Code | Bedeutung | Lösung |
|---|---|---|
| `AADSTS7000218` | Die Anfrage braucht ein Client-Secret: **Öffentliche Clientflows zulassen** ist aus. | Schritt 2, Punkt 1. |
| `AADSTS50011` | Der Umleitungs-URI passt nicht zur Registrierung. | Füge den genauen URI unter **Mobil- und Desktopanwendungen** hinzu (Schritt 2). |
| `AADSTS700016` | Die App wird im Verzeichnis nicht gefunden: falsche Client-ID, oder der Tenant passt nicht zu den Kontotypen. | Prüfe Client-ID und Tenant-Wert (Tabelle in Schritt 1). |
| `AADSTS50020` | Das Konto gehört nicht zu dem Tenant, den die App erlaubt. | Nimm `common` (mit passenden Kontotypen) oder den richtigen Tenant. |
| `AADSTS65001` | Die Einwilligung fehlt, und Nutzer dürfen nicht selbst einwilligen. | Ein Admin erteilt die Einwilligung (Schritt 3). |
| `AADSTS530035` oder „blocked by security defaults" | Die Organisation blockiert die Anmeldung mit Code. | Nutze die Anmeldung im Browser (braucht `https://`) oder bitte einen Admin, sie zu erlauben. |
| `AADSTS90002` | Der Tenant existiert nicht. | Korrigiere `POSTERN_MICROSOFT_TENANT` oder den Tenant im Admin-Bereich. |

Microsofts Nachschlageseite für jeden Code: <https://login.microsoftonline.com/error>.

### Weitere Symptome

| Symptom | Ursache | Lösung |
|---|---|---|
| „Need admin approval" auf der Seite von Microsoft | Deine Organisation erlaubt Nutzern nicht, Apps zuzustimmen. | Ein Admin erteilt die Einwilligung (Schritt 3). |
| Neue E-Mails erscheinen erst nach bis zu einer Minute | Keine Push-Verbindung: IMAP ist für das Postfach aus, oder das Postfach wurde verbunden, bevor die IMAP-Berechtigung angefragt wurde. | Schalte IMAP im Exchange Admin Center ein (Postfach → **E-Mail-Apps verwalten**), dann **Anmeldung aktualisieren**. |
| Senden von einem Alias schlägt fehl | Das Postfach hat kein Recht „Senden als" für diese Adresse. | Erteile das Recht in Exchange oder sende von der Hauptadresse. |

Um die Verbindung zu trennen, entfernst du das Postfach in Postern. Um den Zugriff des Hubs bei Microsoft zu widerrufen: persönliche Konten unter <https://account.live.com/consent/Manage>, Arbeitskonten unter <https://myapps.microsoft.com>.
