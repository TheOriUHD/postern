---
description: Die Teile von Postern (der Hub, die Apps, das optionale Push-Relay), wer welche Daten hält und was passiert, wenn Mail ankommt, wenn du sendest und wenn der Hub ausfällt.
---

# So funktioniert Postern

Postern besteht aus zwei Teilen: einem kleinen Serverprogramm, das du betreibst, dem **Hub**,
und den **Apps**, die sich bei ihm anmelden. Ein dritter, optionaler Teil, das **Push-Relay**,
bringt Mitteilungen auf Smartphones. Diese Seite erklärt, was jeder Teil tut und wo deine Daten
liegen, damit der Rest der Dokumentation verständlich wird.

Postern ist kein Mailserver. Es hostet keine Adressen und empfängt keine Mails über SMTP. Deine
Mails bleiben bei Gmail, Outlook, iCloud, Fastmail oder deinem eigenen Mailserver, und Postern
verbindet sich mit diesen Postfächern wie jedes andere Mailprogramm.

```text
   Your devices: real mail clients               Your server (Linux box, NAS, Pi, VPS)
┌───────────────────────────────┐             ┌──────────────────────────────────────────┐
│ Desktop / Mobile app          │  account,   │            Hub (one Go binary)           │
│  ┌─────────────────────────┐  │  settings,  │  accounts · devices · credentials vault  │
│  │ mail engine (same Go    │◀─┼─────────────┤  settings · rules · tags · drafts · marks│
│  │ code as the Hub)        │  │  sign-ins,  │  inbox watcher (instant IMAP IDLE)       │
│  │ local copy of your mail │  │  snoozes…   │  push · send later · snooze wake-ups     │
│  └───────────┬─────────────┘  │             │  web app (+ full mail copy while used)   │
│ Web app ─────┼────────────────┼────────────▶└───────────────┬──────────────────────────┘
└──────────────┼────────────────┘                             │ watches inboxes only
               │ connects directly                            │ (no copy of your mail)
               ▼                                              ▼
     Gmail · Outlook · iCloud · Yahoo · Fastmail · any IMAP/SMTP (or JMAP)
```

## Der Hub

Der Hub ist ein einziges Programm, `postern-hub`, mit einem Datenordner und einem Master-Key.
Du betreibst ihn auf einem Rechner, der durchläuft: einem Heimserver, einem NAS, einem
Raspberry Pi oder einem VPS. Er ist die **Steuerzentrale** deiner Installation:

- **Dein Konto.** Du meldest dich am Hub mit einem Passwort und einem zweiten Faktor an, mit
  einem Passkey oder per Single Sign-on. Ein Hub kann mehrere Personen versorgen, jede mit
  eigenen Postfächern, Einstellungen und einem eigenen Schlüssel.
- **Die Anmeldedaten deiner Postfächer.** Du verbindest jedes Postfach einmal, am Hub. Die
  Passwörter und Tokens liegen verschlüsselt auf dem Datenträger und gehen nur an Geräte, die
  du freigegeben hast.
- **Alles, was du einrichtest.** Bereiche, Identitäten, Signaturen, Tags, Regeln, Vorlagen,
  Entwürfe, Einstellungen und der Zustand jeder Unterhaltung (zurückgestellt, angepinnt,
  stummgeschaltet, Nachfassen) liegen im Hub und werden mit jedem Gerät synchronisiert.
- **Die Arbeit, die auch bei ausgeschalteten Geräten laufen muss.** Der Hub überwacht jeden
  Posteingang mit einer sofortigen IMAP-IDLE-Verbindung, sendet Push-Benachrichtigungen,
  wendet deine Regeln an, weckt zurückgestellte Unterhaltungen, erinnert dich ans Nachfassen
  und sendet geplante Mails.
- **Die Web-App.** Der Hub liefert die Web-App unter seiner eigenen Adresse aus. Ein Browser
  kann nicht mit Mailservern sprechen, deshalb nutzt die Web-App die Mail-Engine des Hubs.
  Solange du sie oder die Apple-Watch-App benutzt, hält der Hub eine vollständige Kopie deiner
  Mails.

Der Hub lauscht standardmäßig auf `127.0.0.1:8080`, sodass nur der Rechner selbst ihn erreicht.
Wie deine Geräte ihn erreichen, entscheidest du: [Den Hub erreichen](reach.md).

## Die Apps

| App | So bekommt sie deine Mails | Ohne den Hub |
|---|---|---|
| **Web** | Über die Engine des Hubs | Funktioniert nicht |
| **Desktop** (macOS, Windows, Linux) | Direkt von deinen Anbietern, mit eigener Kopie auf dem Computer | Funktioniert weiter, auch das Senden |
| **iOS und Android** | Direkt von deinen Anbietern, mit eigener Kopie auf dem Smartphone | Funktioniert weiter, auch das Senden |

Die Desktop- und Smartphone-Apps führen **dieselbe Mail-Engine wie der Hub** aus, fest in die
App eingebaut. Sie bekommen die Postfach-Anmeldedaten vom Hub und sprechen dann selbst mit
Gmail, Outlook oder deinem IMAP-Server. Das heißt **Direktmodus**. Alles, was nicht die Mail
selbst ist (Einstellungen, Regeln, Entwürfe, zurückgestellte Mails), läuft weiter über den Hub,
damit alle Geräte synchron bleiben. Mehr dazu unter [Apps](apps.md) und [Verhalten
offline](apps/offline.md).

Neue Geräte meldest du per **Verbinden** an: Ein bereits angemeldetes Gerät zeigt einen
QR-Code, das neue scannt ihn, und du bestätigst es. Siehe [Gerät verbinden](apps/pairing.md).

## Das Push-Relay

Apple und Google liefern nur Push-Mitteilungen aus, die mit den Schlüsseln des
App-Entwicklers signiert sind. Ein Hub, den du betreibst, kann diese Schlüssel nicht halten.
Deshalb schickt er eine kurze „Neue Mail“-Nachricht an ein **Push-Relay**, das sie an Apple
oder Google weiterreicht. Das Relay ist optional; ohne es holen Smartphones erst auf, wenn du
die App öffnest. Mit eingeschalteter Vorschau enthält die Nachricht Absender, Betreff und die
erste Zeile; ohne Vorschau enthält sie keinen Mail-Inhalt. Siehe [So funktioniert Push](relay.md)
und [Was das Relay sieht](relay/what-it-sees.md).

## Was wann passiert

**Neue Mail kommt an.** Die IMAP-IDLE-Verbindung zum Anbieter meldet es dem Hub innerhalb von
Sekunden. Der Hub wendet deine Regeln darauf an, sendet dann eine Push-Benachrichtigung und
informiert alle angemeldeten Apps über einen WebSocket. Desktop- und Smartphone-Apps holen die
Nachricht selbst beim Anbieter ab.

**Du sendest eine Nachricht.** Eine Desktop- oder Smartphone-App sendet sie selbst über deinen
Anbieter, nach Ablauf des Zeitfensters zum Rückgängigmachen. Eine Nachricht mit „Später
senden“ geht an den Hub, der sie pünktlich verschickt, auch wenn alle Geräte aus sind. Die
Web-App sendet über den Hub.

**Der Hub ist nicht erreichbar.** Desktop- und Smartphone-Apps lesen und senden weiter. Änderungen
an Einstellungen, zurückgestellten Mails und Entwürfen warten auf dem Gerät und werden
synchronisiert, sobald der Hub wieder da ist. Die Web-App, Push-Benachrichtigungen, Regeln und
geplante Sendungen warten auf den Hub.

**Ein Gerät ist verloren.** Widerrufe es unter **Einstellungen → Geräte** auf einem anderen
Gerät. Seine Sitzung endet, und die App löscht die Mails, die sie für diesen Hub gespeichert
hat, sobald sie den Hub das nächste Mal erreicht.

## Wo deine Daten liegen

| Daten | Wo |
|---|---|
| Deine Mails | Bei deinem Anbieter. Eine Kopie in jeder Desktop- und Smartphone-App. Eine vollständige Kopie im Hub nur, solange du die Web- oder Apple-Watch-App benutzt (oder immer, wenn du das einschaltest). |
| Postfach-Passwörter und Tokens | Verschlüsselt in der Datenbank des Hubs. Versiegelte Kopien auf Geräten, die du freigegeben hast. |
| Einstellungen, Regeln, Tags, Entwürfe, zurückgestellte Mails | In der Datenbank des Hubs, auf jedes Gerät gespiegelt. |
| Der Master-Key | Eine Datei neben dem Datenordner (nicht darin). Sichere sie getrennt. |
| Backups | Standardmäßig im Datenordner des Hubs, alle 24 Stunden. |

Details: [Verschlüsselung im Ruhezustand](security/encryption.md) und [Backups und
Wiederherstellung](admin/backups.md).

## Was Postern nicht tut

- **Deine Mails hosten.** Du brauchst ein Postfach bei einem Anbieter oder auf deinem eigenen
  Mailserver.
- **Einen eigenen Server voraussetzen.** Du kannst den Hub selbst betreiben oder ihn von
  [Postern+](https://posternmail.app/de/plus/) betreiben lassen: derselbe Hub, gehostet, und deine Daten
  sind mit einem Verschlüsselungspasswort versiegelt, das nur du kennst.
- **Nach Hause telefonieren.** Der Hub und die Apps haben keine Telemetrie. Ihre einzigen
  Verbindungen gehen zu deinen Mail-Anbietern, zu deinem Hub und, wenn du Push nutzt, zum Relay.

Das vollständige Design für Entwickler steht in
[docs/dev/DIRECT-MODE.md](../dev/DIRECT-MODE.md).
