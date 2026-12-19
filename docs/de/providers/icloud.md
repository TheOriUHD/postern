---
description: iCloud Mail (icloud.com, me.com, mac.com und eigene iCloud+-Domains) mit einem App-spezifischen Passwort verbinden.
sidebar: iCloud
---

# iCloud Mail verbinden

iCloud Mail funktioniert über IMAP und SMTP mit einem **App-spezifischen Passwort**, einem eigenen Passwort, das Apple für Apps wie Postern erstellt. Diese Seite behandelt Adressen mit `@icloud.com`, `@me.com` und `@mac.com` sowie eigene Domains bei iCloud+.

## Was du brauchst

- Einen Apple-Account mit **Zwei-Faktor-Authentifizierung** (bei fast allen Accounts aktiv).
- Deine iCloud-Mail-Adresse. Die E-Mail-Adresse deines Apple-Accounts ist nicht immer deine iCloud-Mail-Adresse: Meldest du dich bei Apple zum Beispiel mit einer Gmail-Adresse an, ist das Postfach, das du verbinden musst, deine `@icloud.com`-Adresse. Du findest sie auf dem iPhone unter **Einstellungen → (dein Name) → iCloud → iCloud Mail** oder in iCloud Mail auf <https://www.icloud.com/mail>.

## 1. App-spezifisches Passwort erstellen

1. Melde dich auf <https://account.apple.com/> an.
2. Öffne **Anmeldung und Sicherheit → App-spezifische Passwörter**.
3. Klicke auf **App-spezifisches Passwort generieren** (oder auf die Schaltfläche **+**), nenne es `Postern` und klicke auf **Erstellen**. Gib dein Apple-Account-Passwort ein, falls du danach gefragt wirst.
4. Kopiere das Passwort. Es sieht so aus: `abcd-efgh-ijkl-mnop`. Apple zeigt es nur einmal.

Hilfe von Apple: <https://support.apple.com/en-us/102654>.

> **Prüfen:** Die Liste unter **App-spezifische Passwörter** enthält `Postern`.

> **Falls es nicht geklappt hat:** Fehlt **App-spezifische Passwörter**, ist die Zwei-Faktor-Authentifizierung für deinen Apple-Account aus. Schalte sie zuerst ein.

## 2. Postfach hinzufügen

Auf dem iPhone oder iPad: **Einstellungen → Postfächer → Postfach hinzufügen**, gib deine iCloud-Mail-Adresse ein, tippe auf **Weiter**, füge das App-spezifische Passwort ein und tippe auf **Postfach hinzufügen**. Die folgenden Schritte gelten für die Web-App.

1. **Einstellungen → Postfächer → Postfach hinzufügen** und wähle **iCloud**.
2. Gib deine iCloud-Mail-Adresse ein und klicke auf **Weiter**. Der Dialog springt direkt zum Passwortformular. Sein Hinweis lautet: „iCloud Mail braucht ein App-spezifisches Passwort: Melde dich auf account.apple.com an, öffne Anmeldung und Sicherheit → App-spezifische Passwörter und erstelle eins. Dein Apple-Account muss die Zwei-Faktor-Authentifizierung nutzen." **App-Passwort erstellen** öffnet die Seite von Apple.
3. Füge das App-spezifische Passwort bei **App-Passwort** ein. Die Bindestriche spielen keine Rolle.
4. Fülle optional **Dein Name auf ausgehenden E-Mails** aus und klicke dann auf **Verbinden**.

> **Prüfen:** Der Dialog zeigt **you@icloud.com ist verbunden**. **Einstellungen → Postfächer** zeigt **iCloud · E-Mails werden geladen, …% fertig** und danach **Auf dem neuesten Stand**.

> **Falls es nicht geklappt hat:** Siehe [Fehlerbehebung](#fehlerbehebung).

### Eigene Domains (iCloud+)

Nutzt deine eigene Domain iCloud Mail (ihre MX-Einträge zeigen auf `*.mail.icloud.com`), erkennt der Hub das und verwendet dieselben Server. Gib die eigene Adresse in Schritt 2 ein. Lehnt iCloud die Anmeldung ab, öffne **Servereinstellungen** und setze den **Benutzernamen** auf deine `@icloud.com`-Adresse: Der Dialog weist darauf hin: „Wenn die Anmeldung fehlschlägt, nutze deine @icloud.com-Adresse als Benutzernamen."

Du kannst auch die `@icloud.com`-Adresse verbinden und die eigenen Adressen unter **Einstellungen → Identitäten & Signaturen → Adresse hinzufügen** ergänzen, damit du von ihnen aus senden kannst.

## Servereinstellungen

Der Hub füllt diese aus.

| | Server | Port | Sicherheit |
|---|---|---|---|
| Eingehend (IMAP) | `imap.mail.me.com` | 993 | TLS |
| Ausgehend (SMTP) | `smtp.mail.me.com` | 587 | STARTTLS |
| Benutzername | deine iCloud-Mail-Adresse | | |
| Passwort | das App-spezifische Passwort | | |

Referenz von Apple: <https://support.apple.com/en-us/102525>.

## Was der Hub mit iCloud macht

- **Synchronisierung** über IMAP. Posteingang, Gesendet, Entwürfe, Archiv, Gelöscht und Junk erkennt er an ihren Special-Use-Flags oder Namen.
- **Neue E-Mails** kommen sofort über IMAP IDLE auf dem Posteingang an. Alle Ordner werden alle 2 Minuten geprüft.
- **Senden** läuft über `smtp.mail.me.com`. Danach speichert der Hub eine Kopie in deinem Ordner „Gesendet".
- **Tags** werden als IMAP-Keywords gespeichert, wenn der Server das erlaubt.
- **Geräte.** Die Desktop- und Mobil-Apps verbinden sich direkt mit iCloud, mit demselben App-spezifischen Passwort, das der Hub ihnen übergibt.

## Grenzen

- Apple begrenzt, wie viele E-Mails ein iCloud-Konto pro Tag senden darf und wie viele Empfänger eine Nachricht haben darf. Postern ändert diese Grenzen nicht.
- Wenn du das Passwort deines Apple-Accounts änderst, werden alle App-spezifischen Passwörter widerrufen. Das Postfach zeigt dann **Die Anmeldung funktioniert nicht mehr**: Erstelle ein neues Passwort und wähle **Erneut verbinden**.
- Apple erlaubt nur eine begrenzte Zahl aktiver App-spezifischer Passwörter. Widerrufe die, die du nicht mehr nutzt.

## Fehlerbehebung

| Symptom | Ursache | Lösung |
|---|---|---|
| **Die Anmeldung wurde abgelehnt.** | Du hast das Passwort deines Apple-Accounts verwendet, das App-spezifische Passwort wurde widerrufen, oder der Benutzername ist falsch. | Erstelle ein neues App-spezifisches Passwort. Setze bei einer eigenen Domain den **Benutzernamen** auf deine `@icloud.com`-Adresse. |
| **Die Anmeldung wurde abgelehnt**, obwohl das Passwort neu ist | Die Adresse ist die E-Mail-Adresse deines Apple-Accounts, nicht deine iCloud-Mail-Adresse. | Nutze deine `@icloud.com`-Adresse. |
| **Der Mailserver antwortet nicht.** | Der Hub erreicht `imap.mail.me.com` oder `smtp.mail.me.com` nicht. | Prüfe den Internetzugang des Hubs und ob die ausgehenden Ports 993 und 587 offen sind. |
| Das Postfach zeigt **Die Anmeldung funktioniert nicht mehr** | Du hast das Passwort deines Apple-Accounts geändert oder das App-spezifische Passwort widerrufen. | Erstelle ein neues und wähle **Erneut verbinden**. |
| Senden von einer eigenen Adresse schlägt fehl | Die Adresse ist in iCloud Mail nicht eingerichtet. | Füge sie zuerst in den iCloud-Mail-Einstellungen hinzu, dann unter **Einstellungen → Identitäten & Signaturen**. |

Um die Verbindung zu trennen, entfernst du das Postfach in Postern und widerrufst das App-spezifische Passwort auf <https://account.apple.com/> (**Anmeldung und Sicherheit → App-spezifische Passwörter**).
