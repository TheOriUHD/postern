---
description: Fastmail mit einem API-Token über JMAP (empfohlen) oder mit einem App-Passwort über IMAP und SMTP verbinden.
sidebar: Fastmail
---

# Fastmail verbinden

Fastmail bietet zwei Wege. Der Hub empfiehlt den API-Token, weil JMAP dem Hub Änderungen in allen Ordnern gleichzeitig meldet.

| | API-Token (JMAP) | App-Passwort (IMAP und SMTP) |
|---|---|---|
| Schaltfläche im Dialog | **API-Token verwenden** (mit **Empfohlen** markiert) | **Passwort verwenden** |
| Live-Updates | Push für alle Ordner | Push für den Posteingang (IDLE), andere Ordner alle 2 Minuten |
| Ordner | Eine Nachricht kann in mehreren Ordnern liegen (die Labels von Fastmail) | Ein Ordner pro Nachricht |
| Kopie in „Gesendet" | Fastmail legt sie ab | Der Hub speichert sie in „Gesendet" |

Die JMAP-Unterstützung in Postern ist neuer und weniger gründlich getestet als IMAP. Wenn etwas nicht stimmt, ist das App-Passwort der bewährte Weg. Siehe [JMAP](jmap.md).

Der Hub erkennt `fastmail.com` und viele weitere Domains von Fastmail (`fastmail.fm`, `fastmail.de`, `sent.com`, `messagingengine.com`, ...) sowie deine eigene Domain, wenn ihre MX-Einträge auf `*.messagingengine.com` zeigen.

## Option A: API-Token (JMAP)

### 1. Token erstellen

1. Melde dich bei Fastmail an und öffne **Einstellungen → Datenschutz & Sicherheit → Integrationen** (<https://app.fastmail.com/settings/security/integrations>).
2. Klicke unter **API-Tokens** auf **Verwalten** und dann auf **Neuer API-Token**.
3. Nenne ihn `Postern`. Gib ihm Zugriff auf **E-Mail** (nicht schreibgeschützt) und **E-Mail-Versand** (nötig zum Senden).
4. Klicke auf **Generieren** (Fastmail fragt eventuell nach deinem Passwort) und kopiere den Token. Er beginnt mit `fmu1-`. Fastmail zeigt ihn nur einmal.

Hilfecenter von Fastmail: <https://www.fastmail.help/> (suche nach „API tokens").

> **Prüfen:** Die Liste der API-Tokens zeigt `Postern` mit Zugriff auf E-Mail und E-Mail-Versand.

> **Falls es nicht geklappt hat:** Findest du **API-Tokens** nicht, nutze stattdessen das App-Passwort (Option B).

### 2. Postfach hinzufügen

1. **Einstellungen → Postfächer → Postfach hinzufügen**, wähle **Andere**, gib deine Fastmail-Adresse ein und klicke auf **Weiter**.
2. Wähle **API-Token verwenden**. Der Dialog sagt: „Am besten: Erstelle in Fastmail einen API-Token (Einstellungen → Datenschutz & Sicherheit → Integrationen → API-Tokens) mit Zugriff auf E-Mail und E-Mail-Versand für sofortige Updates über JMAP. Alternativ erstelle ein App-Passwort für IMAP/SMTP."
3. Füge den Token bei **API-Token** ein und klicke auf **Verbinden**. Lass die **Serveradresse** unverändert (`https://api.fastmail.com/jmap/session`).
4. Das Formular für den Token hat kein Namensfeld. Lege den Namen, den andere auf deinen E-Mails sehen, danach unter **Einstellungen → Postfächer → Absendername** fest.

> **Prüfen:** Der Dialog zeigt **you@fastmail.com ist verbunden**; **Einstellungen → Postfächer** zeigt **Fastmail · E-Mails werden geladen, …% fertig**.

> **Falls es nicht geklappt hat:** **Die Anmeldung wurde abgelehnt** bedeutet, dass der Token falsch oder widerrufen ist oder keinen Zugriff hat. Erstelle einen neuen mit beiden Zugriffsarten.

## Option B: App-Passwort (IMAP und SMTP)

### 1. App-Passwort erstellen

1. Öffne in Fastmail **Einstellungen → Datenschutz & Sicherheit → Integrationen** und klicke unter **App-Passwörter** auf **Neues App-Passwort**.
2. Nenne es `Postern` und wähle den Zugriff **E-Mail (IMAP/POP/SMTP)**.
3. Klicke auf **Generieren** und kopiere das Passwort.

> **Prüfen:** Die Liste der App-Passwörter zeigt `Postern`.

> **Falls es nicht geklappt hat:** Achte darauf, eine Zugriffsart zu wählen, die IMAP und SMTP einschließt.

### 2. Postfach hinzufügen

1. **Einstellungen → Postfächer → Postfach hinzufügen**, wähle **Andere**, gib deine Adresse ein, klicke auf **Weiter** und wähle **Passwort verwenden**.
2. Füge das App-Passwort bei **App-Passwort** ein, fülle optional **Dein Name auf ausgehenden E-Mails** aus und klicke auf **Verbinden**.

> **Prüfen:** **Einstellungen → Postfächer** zeigt **Fastmail · E-Mails werden geladen, …% fertig**.

> **Falls es nicht geklappt hat:** Siehe [Fehlerbehebung](#fehlerbehebung).

## Servereinstellungen

| | Server | Port | Sicherheit |
|---|---|---|---|
| JMAP-Sitzungs-URL | `https://api.fastmail.com/jmap/session` | 443 | HTTPS |
| Eingehend (IMAP) | `imap.fastmail.com` | 993 | TLS |
| Ausgehend (SMTP) | `smtp.fastmail.com` | 465 | TLS |
| Benutzername (IMAP) | deine vollständige Fastmail-Adresse | | |

## Was der Hub mit Fastmail macht

**Über JMAP:**

- Ordner sind die Postfächer von Fastmail; eine Nachricht kann in mehreren liegen. Posteingang, Gesendet, Entwürfe, Archiv, Papierkorb und Spam erkennt er an ihren Rollen. Fehlt das Archiv, legt der Hub es beim ersten Archivieren an.
- Tags werden als JMAP-Keywords gespeichert. Die Status gelesen, markiert und beantwortet werden in beide Richtungen synchronisiert.
- Neue E-Mails und alle anderen Änderungen kommen über den Push-Stream von Fastmail. Der Hub prüft außerdem alle 5 Minuten.
- Senden: Die Nachricht wird hochgeladen, abgeschickt und von Fastmail nach „Gesendet" verschoben. Fastmail wählt die Absender-Identität, die zu deiner Von-Adresse passt: die exakte Adresse, dann eine `*@domain`-Identität, dann deine erste Identität.
- Spam: Als Spam markieren verschiebt die Nachricht nach Spam und setzt das Keyword `$junk`; als Nicht-Spam markieren setzt `$notjunk`.

**Über IMAP:** wie bei [jedem IMAP-Server](imap.md#was-der-hub-macht): IMAP IDLE auf dem Posteingang, alle Ordner alle 2 Minuten geprüft, eine Kopie gesendeter E-Mails in „Gesendet" gespeichert.

## Aliase und eigene Domains

- Bei einer eigenen Domain auf Fastmail nimmst du deine Fastmail-Anmeldeadresse (oder die eigene Adresse) als Postfachadresse; der Hub erkennt Fastmail an deinen MX-Einträgen.
- Um von einem Alias aus zu senden, richte ihn zuerst in den Einstellungen von Fastmail als Absender-Identität ein und füge ihn dann in Postern unter **Einstellungen → Identitäten & Signaturen → Adresse hinzufügen** hinzu. Über JMAP wird eine Adresse, die Fastmail nicht kennt, mit deiner ersten Identität gesendet.

## Fehlerbehebung

| Symptom | Ursache | Lösung |
|---|---|---|
| **Die Anmeldung wurde abgelehnt.** (API-Token) | Der Token ist falsch, widerrufen oder hat keinen Zugriff auf E-Mail. | Erstelle einen neuen Token mit **E-Mail** und **E-Mail-Versand**. |
| Lesen funktioniert, Senden schlägt fehl (API-Token) | Dem Token fehlt **E-Mail-Versand**. | Erstelle einen neuen Token mit beiden Zugriffsarten und nutze **Anmeldung aktualisieren**. |
| **Die Anmeldung wurde abgelehnt.** (App-Passwort) | Falsches Passwort, oder der Zugriff des App-Passworts schließt IMAP und SMTP nicht ein. | Erstelle ein neues App-Passwort mit **E-Mail (IMAP/POP/SMTP)**. |
| E-Mails, die von einem Alias gesendet wurden, zeigen deine Hauptadresse | Der Alias ist keine Absender-Identität bei Fastmail. | Füge ihn zuerst in Fastmail hinzu. |
| Bei einem JMAP-Postfach stimmt etwas nicht | JMAP ist weniger gründlich getestet. | Nutze **Erneut laden …**; bleibt das Problem, verbinde dich stattdessen mit einem App-Passwort und melde das Problem. |

Um die Verbindung zu trennen, entfernst du das Postfach in Postern und löschst den Token oder das App-Passwort unter **Einstellungen → Datenschutz & Sicherheit → Integrationen**.
