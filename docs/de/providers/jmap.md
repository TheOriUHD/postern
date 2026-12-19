---
description: Ein Postfach über JMAP mit einem API-Token verbinden: was funktioniert, welche Server es gibt und wo die Unterstützung für JMAP derzeit an Grenzen stößt.
sidebar: JMAP
---

# Über JMAP verbinden

JMAP ist ein modernes Mailprotokoll (RFC 8620 und RFC 8621), das IMAP und SMTP durch eine einzige HTTPS-API ersetzt und jede Änderung sofort an den Client meldet. Postern kann es anstelle von IMAP nutzen. Diese Seite erklärt, was funktioniert, wie du dich verbindest und was du erwarten kannst.

> [!IMPORTANT]
> Die JMAP-Unterstützung ist **weniger gründlich getestet** als Gmail, Microsoft und IMAP. Sie wird mit Fastmail genutzt. Macht ein JMAP-Postfach Probleme, ist es der bewährte Ausweg, dasselbe Konto über [IMAP](imap.md) zu verbinden.

## Welche Server

| Server | So verbindest du dich |
|---|---|
| **Fastmail** | In der App. Der Hub erkennt Fastmail und bietet **API-Token verwenden** an. Siehe [Fastmail](fastmail.md). |
| Andere JMAP-Server (zum Beispiel Stalwart oder Cyrus) | Nur über die API des Hubs, siehe [Andere JMAP-Server](#andere-jmap-server). Der Dialog zum Hinzufügen bietet JMAP nur für Fastmail an. |

## Was du brauchst

- Die **JMAP-Sitzungs-URL** des Servers, zum Beispiel `https://api.fastmail.com/jmap/session`. Sie muss `https://` verwenden.
- Einen **Token**, den der Server als Bearer-Token akzeptiert (`Authorization: Bearer …`), mit Zugriff zum Lesen und Ändern von E-Mails und zum Senden. Postern verbindet sich nicht mit Benutzername und Passwort über JMAP.

## Fastmail über JMAP verbinden

Die Kurzfassung (Einzelheiten auf der [Seite zu Fastmail](fastmail.md#option-a-api-token-jmap)):

### 1. Token erstellen

In Fastmail: **Einstellungen → Datenschutz & Sicherheit → Integrationen → API-Tokens → Neuer API-Token**, mit Zugriff auf **E-Mail** (nicht schreibgeschützt) und **E-Mail-Versand**.

> **Prüfen:** Du hast einen Token kopiert, der mit `fmu1-` beginnt.

> **Falls es nicht geklappt hat:** Siehe die [Seite zu Fastmail](fastmail.md).

### 2. Postfach hinzufügen

**Einstellungen → Postfächer → Postfach hinzufügen → Andere**, gib die Adresse ein, **Weiter**, **API-Token verwenden**. Füge den Token bei **API-Token** ein. **Serveradresse** öffnet das Feld **Serveradresse (JMAP-Sitzungs-URL)**, schon ausgefüllt. Klicke auf **Verbinden**.

Der Hub ruft die Sitzung ab und listet die Ordner einmal auf, bevor er etwas speichert.

> **Prüfen:** Der Dialog zeigt **you@fastmail.com ist verbunden**.

> **Falls es nicht geklappt hat:** **Die Anmeldung wurde abgelehnt** bedeutet, dass der Server den Token abgelehnt hat. **Der Mailserver antwortet nicht** bedeutet, dass die Sitzungs-URL falsch oder nicht erreichbar ist.

## Andere JMAP-Server

Der Dialog zum Hinzufügen bietet den Token nur für Fastmail an. Für einen anderen JMAP-Server fügst du das Postfach über die API des Hubs hinzu: `POST /api/v1/mailboxes` mit diesem Body (wie du dich an der API anmeldest, steht in der [API-Referenz](../reference/api.md)):

```json
{
  "kind": "jmap",
  "email": "you@example.com",
  "displayName": "Your Name",
  "sessionUrl": "https://mail.example.com/.well-known/jmap",
  "token": "your-token"
}
```

Der Hub prüft zuerst die Sitzung und den Token und antwortet mit dem neuen Postfach oder mit einem Fehler:

| Antwort | Bedeutung |
|---|---|
| „A https sessionUrl and token are required" | Die URL ist nicht `https://`, oder der Token ist leer. |
| „The server rejected the sign-in. …" (`auth_failed`) | Der Server hat den Token abgelehnt. |
| „Couldn't connect to mail.example.com: …" (`provider_error`) | Die Sitzungs-URL ließ sich nicht abrufen, oder der Server antwortete mit einem Fehler. |
| „This mailbox is already connected. Update its credentials instead." | Die Adresse ist schon über JMAP verbunden. |

Nach dem Hinzufügen erscheint das Postfach wie jedes andere in allen Apps, und **Anmeldung aktualisieren** unter **Einstellungen → Postfächer** fragt nach einem neuen Token.

## Was der Hub über JMAP macht

- **Sitzung.** Der Hub liest die Sitzung einmal und legt sie im Cache ab (API-, Upload-, Download- und Push-Adressen, das Mailkonto, die Limits des Servers). Er liest sie erneut, wenn der Server meldet, dass sie sich geändert hat.
- **Ordner** sind die Postfächer des Servers, und eine Nachricht kann in mehreren liegen (wie bei Gmail-Labels). Posteingang, Gesendet, Entwürfe, Archiv, Papierkorb und Spam findet der Hub über ihre Rollen. Archiv, Papierkorb und Spam werden angelegt, wenn sie fehlen.
- **Status.** Gelesen, markiert, beantwortet und Entwurf stammen aus den Keywords `$seen`, `$flagged`, `$answered` und `$draft`. Deine Tags werden als Keywords gespeichert. Als Spam markieren setzt `$junk`, als Nicht-Spam markieren setzt `$notjunk`.
- **Erstes Laden.** Die neuesten zuerst, Seite für Seite, mit Fortschrittsanzeige. Änderungen, die währenddessen passieren, werden übernommen.
- **Neue E-Mails und Änderungen** kommen für alle Ordner über den Push-Stream des Servers (JMAP EventSource). Ein Stream, der drei Minuten lang still bleibt, wird neu geöffnet. Der Hub prüft außerdem alle 5 Minuten.
- **Senden.** Die Nachricht wird hochgeladen, in den Entwürfen gespeichert, abgeschickt und dann vom Server nach „Gesendet" verschoben. Als Absender-Identität nimmt der Hub die, die zu deiner Von-Adresse passt: erst die exakte Adresse, dann eine `*@domain`-Identität, dann die erste Identität des Kontos. Schlägt das Abschicken fehl, wird der Entwurf wieder entfernt.
- **Unterhaltungen** stammen aus den Thread-IDs des Servers.
- **Geräte.** Die Desktop- und Mobil-Apps verbinden sich direkt mit dem JMAP-Server, mit demselben Token, den der Hub ihnen übergibt.

## Grenzen

- **Weniger gründlich getestet** als die anderen Verbindungsarten.
- Nur Bearer-Tokens; kein Benutzername mit Passwort, kein OAuth-Anmeldeablauf für JMAP-Server.
- Der Dialog zum Hinzufügen bietet JMAP nur für Fastmail an.
- Kann der Server keine Änderungen seit der letzten Synchronisierung melden (zum Beispiel nach langer Zeit ohne Verbindung), lädt der Hub die Nachrichtenliste neu. Nachrichten, die in dieser Lücke auf dem Server gelöscht wurden, bleiben unter Umständen in Postern.
- Kalender und Kontakte über JMAP werden nicht genutzt.

## Fehlerbehebung

| Symptom | Ursache | Lösung |
|---|---|---|
| **Die Anmeldung wurde abgelehnt.** | Der Token ist falsch, abgelaufen oder widerrufen. | Erstelle einen neuen Token; bei einem vorhandenen Postfach nutze **Anmeldung aktualisieren**. |
| Lesen funktioniert, Senden schlägt fehl | Der Token hat keinen Zugriff zum Abschicken, oder deine Von-Adresse ist auf dem Server keine Identität. | Erstelle einen Token mit Sendezugriff; füge die Adresse auf dem Server als Identität hinzu. |
| E-Mails von einem Alias zeigen eine andere Adresse | Der Server hat für diese Adresse keine Identität, deshalb wurde die erste Identität genommen. | Füge den Alias auf dem Server als Identität hinzu. |
| Gelöschte Nachrichten werden weiter angezeigt | Änderungen in einer Lücke wurden nicht gemeldet. | Lösche sie auch in Postern, oder entferne das Postfach und füge es neu hinzu. |
| Alles andere Seltsame | JMAP ist weniger gründlich getestet. | Verbinde das Konto stattdessen über [IMAP](imap.md) und melde das Problem. |
