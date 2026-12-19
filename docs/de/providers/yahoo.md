---
description: Yahoo Mail und AOL Mail mit einem App-Passwort über IMAP und SMTP verbinden.
sidebar: Yahoo und AOL
---

# Yahoo Mail und AOL verbinden

Yahoo Mail und AOL Mail verbinden sich über IMAP und SMTP mit einem **App-Passwort**, einem eigenen Passwort, das Yahoo oder AOL für Apps wie Postern erstellt. Postern hat keine Anmeldeseite für Yahoo oder AOL; dein normales Passwort funktioniert nicht.

Der Hub erkennt diese Adressen:

| Anbieter | Adressen |
|---|---|
| Yahoo Mail | `yahoo.com` und die Länderdomains (`yahoo.de`, `yahoo.co.uk`, ...), `ymail.com`, `rocketmail.com` |
| AOL Mail | `aol.com`, `aim.com` |

Yahoo! JAPAN (`yahoo.co.jp`) ist ein eigener Dienst; der Hub schlägt dessen Einstellungen nach wie bei jedem anderen Anbieter (siehe [Beliebiger IMAP-Server](imap.md)).

## Was du brauchst

- Deine Yahoo- oder AOL-Adresse und Zugriff auf die Seite zur Kontosicherheit.
- Bei manchen Konten muss die Bestätigung in zwei Schritten aktiv sein, damit App-Passwörter erscheinen.

## 1. App-Passwort erstellen

1. Öffne die Seite für App-Passwörter direkt:
   - Yahoo: <https://login.yahoo.com/account/security/app-passwords>
   - AOL: <https://login.aol.com/account/security/app-passwords>

   Oder melde dich an, öffne **Konto-Info → Kontosicherheit** und klicke auf **App-Passwort generieren** (bei manchen Konten: **App-Passwörter generieren und verwalten**).
2. Gib einen Namen wie `Postern` ein und klicke auf **Passwort generieren**.
3. Kopiere das Passwort (16 Buchstaben) und klicke auf **Fertig**. Yahoo und AOL zeigen es nur einmal.

Hilfe von Yahoo: <https://help.yahoo.com/kb/SLN15241.html>. Hilfe von AOL: <https://help.aol.com/articles/Create-and-manage-app-password>.

> **Prüfen:** Die Seite für App-Passwörter listet `Postern`.

> **Falls es nicht geklappt hat:** Gibt es keinen Link **App-Passwort generieren**, aktiviere zuerst auf derselben Seite **Kontosicherheit** die Bestätigung in zwei Schritten.

## 2. Postfach hinzufügen

1. **Einstellungen → Postfächer → Postfach hinzufügen**, wähle **Andere**, gib deine Adresse ein und klicke auf **Weiter**.
2. Der Dialog springt direkt zum Passwortformular, mit dem Hinweis „Yahoo Mail braucht ein App-Passwort: Öffne in deinem Yahoo-Konto die Kontosicherheit und generiere ein App-Passwort." (AOL: dasselbe mit „AOL"). **App-Passwort erstellen** öffnet die Seite aus Schritt 1.
3. Füge das App-Passwort bei **App-Passwort** ein, fülle optional **Dein Name auf ausgehenden E-Mails** aus und klicke auf **Verbinden**.

> **Prüfen:** Der Dialog zeigt **you@yahoo.com ist verbunden**, und **Einstellungen → Postfächer** zeigt, dass das Postfach E-Mails lädt.

> **Falls es nicht geklappt hat:** Siehe [Fehlerbehebung](#fehlerbehebung).

## Servereinstellungen

Der Hub füllt diese aus. Der Benutzername ist deine vollständige Adresse.

| | Yahoo | AOL | Port | Sicherheit |
|---|---|---|---|---|
| Eingehend (IMAP) | `imap.mail.yahoo.com` | `imap.aol.com` | 993 | TLS |
| Ausgehend (SMTP) | `smtp.mail.yahoo.com` | `smtp.aol.com` | 465 | TLS |

## Was der Hub mit Yahoo und AOL macht

- **Synchronisierung** über IMAP. Posteingang, Gesendet, Entwurf, Archiv, Papierkorb und Bulk Mail (Spam) erkennt er an ihren Special-Use-Flags oder Namen.
- **Neue E-Mails** kommen sofort über IMAP IDLE auf dem Posteingang an. Alle Ordner werden alle 2 Minuten geprüft.
- **Senden** läuft über SMTP. Danach speichert der Hub eine Kopie in deinem Ordner „Gesendet".
- **Tags** werden als IMAP-Keywords gespeichert, wo der Server das erlaubt.
- **Geräte.** Die Desktop- und Mobil-Apps verbinden sich direkt mit Yahoo oder AOL, mit demselben App-Passwort, das der Hub ihnen übergibt.

Unter **Einstellungen → Postfächer** tragen AOL-Postfächer die Bezeichnung **Yahoo**; der Dialog zum Hinzufügen selbst sagt **AOL Mail**.

## Grenzen

- Yahoo und AOL begrenzen, wie viele Verbindungen ein Konto gleichzeitig öffnen darf. Der Hub und jede Desktop- oder Mobil-App, die das Postfach synchronisiert, nutzen jeweils eigene Verbindungen. Zeigt das Postfach unter **Technische Details** **Der Mailserver unter imap.mail.yahoo.com begrenzt, wie schnell dieses Postfach synchronisiert werden kann**, ist das die Ursache; es legt sich von selbst.
- Die Sendelimits pro Tag sind die von Yahoo und AOL selbst.

## Fehlerbehebung

| Symptom | Ursache | Lösung |
|---|---|---|
| **Die Anmeldung wurde abgelehnt.** | Du hast dein normales Passwort verwendet, oder das App-Passwort wurde gelöscht. | Erstelle ein neues App-Passwort und füge es ein. |
| Das Postfach zeigt **Die Anmeldung funktioniert nicht mehr** | Du hast dein Passwort geändert oder das App-Passwort gelöscht. | Erstelle ein neues App-Passwort und wähle **Erneut verbinden**. |
| **Der Mailserver antwortet nicht.** | Der Hub erreicht die Server von Yahoo oder AOL nicht. | Prüfe den Internetzugang des Hubs und ob die ausgehenden Ports 993 und 465 offen sind. |
| **Probleme beim Abrufen neuer E-Mails**, und in den **Technischen Details** steht, dass der Mailserver begrenzt, wie schnell dieses Postfach synchronisiert werden kann | Zu viele offene Verbindungen zum Konto. | Schließe andere Mail-Apps, die das Konto nutzen, oder warte; der Hub versucht es erneut. |

Um die Verbindung zu trennen, entfernst du das Postfach in Postern und löschst das App-Passwort auf der Seite zur Kontosicherheit.
