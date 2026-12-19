---
description: Eine Tour durch den Admin-Bereich der Web-App - Hub-Status und Warnungen, Hub-Name, Registrierung, Personen, Einladungen, die Anmelde-Clients für Google und Microsoft und die Postfachübersicht - mit allen Standardwerten.
sidebar: Admin-Bereich
---

# Der Admin-Bereich

Im Admin-Bereich der Web-App verwalten Admins den Hub. Diese Seite geht jeden Abschnitt durch,
erklärt, was die Werte bedeuten, und nennt die Standardwerte. Alles hier lässt sich auch auf
andere Weise vom Server aus erledigen oder ansehen; die passenden Seiten sind jeweils verlinkt.

Öffne ihn mit **Einstellungen → Admin** (unter **Hub** in der Einstellungsliste) oder rufe
`/settings/admin` auf deinem Hub auf. Nur Admins sehen ihn; Mitglieder, die die Adresse
öffnen, lesen „Nur Admins deines Hubs können diese Seite sehen.“ Die Desktop-App zeigt
denselben Bereich für den Hub, mit dem sie verbunden ist. Ist der Hub nicht erreichbar, zeigt
der Bereich statt der Abschnitte nur einen Hinweis („Diese Einstellungen, die Personen und die
Einladungen werden auf deinem Hub verwaltet“) mit einer Schaltfläche zum erneuten Versuch.

## Status

Ganz oben siehst du, wie es dem Hub geht.

| Feld | Was es zeigt |
|---|---|
| **Version** | Die Versionsangabe des Hubs. Ein Hub, der ohne Version aus dem Quellcode gebaut wurde, zeigt einen Platzhalter wie `0.0.0-docker` oder die Ausgabe von `git describe`. |
| **Läuft seit** | Zeit seit dem Start des Hub-Prozesses. |
| **Personen** | Anzahl der Konten. |
| **Datenbank** | Größe von `hub.db` samt Write-Ahead-Log. |
| **Mail-Speicher** | Größe von `blobs/`: verschlüsselte Nachrichtentexte, Anhänge und Uploads (höchstens alle 5 Minuten neu gezählt). |
| **Freier Speicherplatz** | Freier Platz auf dem Datenträger, auf dem das Datenverzeichnis liegt. |
| **Webadresse** | `POSTERN_PUBLIC_URL` oder **Nicht festgelegt**. |
| **Sichere Verbindung (https)** | **Ja**, wenn die öffentliche URL mit `https://` beginnt oder der Hub TLS selbst beendet. |
| **Mitteilungen aufs Handy** | Das Push-Relay: **Funktioniert**, **Nicht erreichbar** oder **Nicht eingerichtet** (kein `POSTERN_RELAY_URL`). Höchstens alle 5 Minuten geprüft. |
| **Letztes Backup** | Zeitpunkt des neuesten geplanten oder manuellen Backups im Backup-Verzeichnis oder **Nie**. |

### Warnungen

Über den Zahlen weisen gelbe Banner auf Probleme hin. Jedes verschwindet von selbst, sobald die
Ursache behoben ist.

| Warnung | Bedeutung und Lösung |
|---|---|
| „Keine öffentliche URL festgelegt (POSTERN_PUBLIC_URL): Links in Einladungen und Kopplungscodes verwenden die Adresse, mit der du den Hub geöffnet hast, und Passkeys funktionieren nur auf localhost.“ | Setze `POSTERN_PUBLIC_URL` auf die Adresse, die die Leute benutzen. Siehe [Konfiguration](../configuration.md). |
| „Keine öffentliche HTTPS-URL: Passkeys und Google-Anmeldung nicht verfügbar.“ | Die öffentliche URL nutzt `http://` und ist nicht `localhost`. Schalte HTTPS davor: [HTTPS](../reach/https.md). |
| „Weniger als 1 GB freier Speicherplatz im Datenverzeichnis.“ | Schaffe Platz oder verschiebe das Datenverzeichnis auf einen größeren Datenträger. Bei vollem Datenträger schlagen Synchronisierung und Backups fehl. |
| „Geplante Backups sind ausgeschaltet (POSTERN_BACKUP_INTERVAL=0).“ | Schalte sie wieder ein oder sichere auf anderem Weg. Siehe [Backups und Wiederherstellung](backups.md). |
| „Das letzte Backup ist älter als erwartet. Prüfe die Hub-Logs und das Backup-Verzeichnis.“ | Das neueste Backup ist älter als das Doppelte des Intervalls plus eine Stunde. Suche in den [Logs](logs.md) nach `scheduled backup failed`. |
| „Das Push-Relay ist nicht erreichbar: mobile Mitteilungen kommen verzögert.“ | Prüfe `POSTERN_RELAY_URL` und ob das Relay läuft. Siehe [Push-Relay](../relay.md). |
| „Die Master-Key-Datei ist für andere Nutzer lesbar. Führe aus: chmod 600 ...“ | Führe den angezeigten Befehl aus, und zwar als der Nutzer, dem die Datei gehört. |
| „Der Entwicklungsmodus ist an (POSTERN_DEV): Sicherheitsprüfungen sind gelockert.“ | Entferne `POSTERN_DEV` bei jedem Hub, den andere Leute nutzen. |

`postern-hub doctor` prüft dieselben Dinge und mehr direkt auf dem Server: siehe [Doctor](doctor.md).

## Dein Hub

| Einstellung | Standard | Bedeutung |
|---|---|---|
| **Name** | `Postern` (oder das, was du im Einrichtungsassistenten eingegeben hast) | Wird auf der Anmeldeseite, in Mitteilungen, als Name der Einträge in Authenticator-Apps und als Name der Website für Passkeys angezeigt. 1 bis 80 Zeichen. Klicke auf **Speichern**. |
| **Neue Konten** | **Per Einladung** | **Per Einladung**: Admins fügen Leute mit einem Einladungslink hinzu. **Geschlossen**: Niemand kann beitreten, und offene Einladungslinks funktionieren nicht mehr. Wird gespeichert, sobald du klickst. Siehe [Nutzer und Einladungen](users.md#wer-beitreten-darf-registrierung). |

Der Name steht in der Datenbank des Hubs, nicht in einer Konfigurationsdatei. Authenticator-Einträge
und Passkeys, die vor einer Umbenennung entstanden sind, behalten den alten Namen in ihrer
Bezeichnung; sie funktionieren weiterhin.

## Personen

Jedes Konto, das älteste zuerst. Jede Zeile zeigt den Namen, ein **Admin**-Label bei Admins und
ein **Deaktiviert**-Label bei deaktivierten Konten, dann die E-Mail-Adresse, die Anzahl der
Postfächer, „Zwei-Faktor-Authentifizierung an“, falls aktiv, und wann zuletzt eines ihrer Geräte
gesehen wurde.

Schaltflächen neben allen außer dir selbst:

| Schaltfläche | Was passiert |
|---|---|
| **Passwort zurücksetzen …** | Nach der Bestätigung („Ihr aktuelles Passwort funktioniert sofort nicht mehr.“) zeigt ein Dialog einmalig ein temporäres Passwort. Alle Geräte der Person werden abgemeldet. |
| **Deaktivieren …** | Die Person wird überall abgemeldet und kann sich nicht mehr anmelden, bis du auf **Aktivieren** klickst. Postfächer und Einstellungen bleiben erhalten. Den letzten Admin kannst du nicht deaktivieren. |
| **Aktivieren** | Erlaubt einer deaktivierten Person wieder die Anmeldung. |

**Jemanden einladen** öffnet den Einladungsdialog: eine optionale E-Mail-Adresse (**E-Mail-Adresse
(optional)**: „Mit Adresse kann nur diese Person den Link benutzen.“) und die **Rolle** (**Mitglied**
oder **Admin**). **Einladungslink erstellen** zeigt den Link zum Kopieren. Siehe
[Nutzer und Einladungen](users.md#jemanden-einladen).

Nicht im Bereich enthalten (nutze die Kommandozeile, siehe [Nutzer und Einladungen](users.md)):

- ein Konto löschen (`postern-hub admin delete-user`; Leute können ihr Konto auch selbst löschen);
- die Zwei-Faktor-Authentifizierung einer Person ausschalten (`postern-hub admin disable-2fa`);
- die Rolle eines bestehenden Kontos ändern (noch nicht möglich, außer über die API).

## Offene Einladungen

Unbenutzte Einladungen, die noch nicht abgelaufen sind, die neueste zuerst, mit der Adresse oder
„Jeder mit dem Link“, der Rolle und dem Ablaufdatum. **Link kopieren** kopiert den Link noch
einmal. Das Papierkorb-Symbol widerruft die Einladung nach einer Bestätigung. Einladungen
laufen nach 7 Tagen ab und gelten nur einmal.

## Anmeldung mit Google und Microsoft

Das sind die OAuth-Clients, die Leute brauchen, um Gmail- und Outlook-Postfächer per Anmeldung
bei Google oder Microsoft hinzuzufügen („Ohne das können sie trotzdem ein App-Passwort benutzen.“).
Sie dienen nicht dazu, sich am Hub selbst anzumelden.

Jeder Anbieter hat ein Status-Label:

| Label | Bedeutung |
|---|---|
| **Nicht eingerichtet** | Kein Client. Die Anmeldeschaltfläche des Anbieters wird beim Hinzufügen eines Postfachs nicht angeboten. |
| **Eingerichtet** | Ein Client wurde hier im Admin-Bereich gespeichert. |
| **In der Konfiguration des Hubs festgelegt** | Der Client kommt aus Umgebungsvariablen. Die Felder sind ausgegraut; ändere stattdessen die Variablen. Umgebungsvariablen haben immer Vorrang vor hier gespeicherten Werten. |

### Google (Gmail)

Der Bereich listet die Schritte auf und zeigt die genaue Weiterleitungs-URI zum Registrieren,
mit Kopierschaltfläche: `{öffentliche URL}/api/v1/oauth/callback/google`. Füge die
**Client-ID** und den **Client-Secret** ein und klicke auf **Speichern**. Um später nur die ID
zu ändern, lass das Secret-Feld leer (es zeigt Punkte, wenn ein Secret gespeichert ist); das
gespeicherte Secret bleibt erhalten.

Das Secret liegt verschlüsselt mit dem Master-Key in der Datenbank. Google akzeptiert nur eine
HTTPS-Weiterleitungs-URI (oder `localhost`), deshalb wird die Google-Anmeldung nur angeboten,
wenn der Hub über HTTPS erreichbar ist. Komplette Anleitung: [Gmail](../providers/gmail.md).

Gleichwertige Variablen: `POSTERN_GOOGLE_CLIENT_ID` und `POSTERN_GOOGLE_CLIENT_SECRET`, immer
zusammen gesetzt.

### Microsoft (Outlook, Microsoft 365)

Füge die **Anwendungs-ID (Client)** und den Mandanten ein (Standard `common`; möglich sind auch
`organizations`, `consumers` oder deine Mandanten-ID bzw. Domain) und klicke auf **Speichern**.
Die Leute melden sich mit einem Code auf der Seite von Microsoft an, deshalb gibt es weder eine
Weiterleitungs-URI noch ein Secret. Komplette Anleitung: [Microsoft](../providers/microsoft.md).

Gleichwertige Variablen: `POSTERN_MICROSOFT_CLIENT_ID` und `POSTERN_MICROSOFT_TENANT`.

> [!NOTE]
> Der Bereich hat keine Schaltfläche, um einen gespeicherten Client zu entfernen. Du kannst ihn
> durch einen anderen ersetzen oder mit den Umgebungsvariablen überschreiben.

## Postfächer auf deinem Hub

Eine Tabelle aller Postfächer auf dem Hub, damit du Probleme siehst, bevor es jemand merkt:

| Spalte | Bedeutung |
|---|---|
| **Postfach** | Die Adresse, mit der Farbe des Postfachs. |
| **Besitzer** | Die Anmelde-E-Mail-Adresse der Person, der es gehört. |
| **Status** | „Auf dem neuesten Stand“, „Mails werden geladen, N % erledigt“, „Verbindung wird hergestellt …“, „Neue Mails lassen sich gerade nicht abrufen. Es wird automatisch erneut versucht.“, „Die Anmeldung funktioniert nicht mehr. Verbinde das Postfach neu, um weiter Mails zu erhalten.“ oder „Pausiert. Es werden keine neuen Mails abgerufen.“ **Technische Details** zeigt den Fehlertext des Anbieters. |
| **Nachrichten** | Wie viele Nachrichten dieses Postfachs der Hub gespeichert hat. Der Hub hält nur eine vollständige Kopie, solange sein Besitzer die Web-App nutzt, deshalb kann die Zahl weit unter der tatsächlichen liegen. |
| **Rückstand** | Zeit seit dem letzten abgeschlossenen Abgleich des Postfachs. |

Nur der Besitzer kann die Anmeldung eines Postfachs reparieren: Bitte die Person, **Einstellungen →
Postfächer** zu öffnen und es neu zu verbinden. Admins können die Postfächer anderer weder lesen
noch ändern.

## Was der Admin-Bereich nicht hat

Damit du nicht danach suchst:

- **Keine Update-Meldung.** Der Hub prüft nicht auf neue Versionen, und der Bereich zeigt nur
  die laufende Version. Siehe [Upgrades](upgrades.md#neue-version-erkennen).
- **Keine Schaltflächen für Backup oder Wiederherstellung.** Backups laufen nach Zeitplan;
  Wiederherstellungen passieren auf dem Server. Siehe [Backups und Wiederherstellung](backups.md).
- **Keine Log-Ansicht.** Siehe [Logs](logs.md).
- **Keine Single-Sign-on-Einstellungen.** Single Sign-on wird mit `POSTERN_OIDC_*`-Variablen
  eingerichtet: [Anmeldemethoden](sign-in.md#single-sign-on-oidc).
- **Keine Servereinstellungen** wie öffentliche URL, Push-Relay, TLS oder Speichergrenzen. Das
  sind Umgebungsvariablen: [Konfiguration](../configuration.md).

## Standardwerte auf einen Blick

| Einstellung | Standard | Wo ändern |
|---|---|---|
| Hub-Name | `Postern` | **Dein Hub → Name** oder der Einrichtungsassistent |
| Neue Konten | Per Einladung | **Dein Hub → Neue Konten** |
| Rolle bei Einladungen | Mitglied | Einladungsdialog |
| Gültigkeit einer Einladung | 7 Tage | Fest |
| Google-Client | Nicht eingerichtet | Dieser Bereich oder `POSTERN_GOOGLE_*` |
| Microsoft-Client | Nicht eingerichtet, Mandant `common` | Dieser Bereich oder `POSTERN_MICROSOFT_*` |
