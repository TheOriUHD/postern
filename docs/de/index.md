---
description: Die Dokumentation von Postern, einem selbst gehosteten Mailprogramm für alle deine Postfächer. Installiere den Hub, verbinde Postfächer und Apps, schreibe Regeln und betreibe alles sicher.
sidebar: Übersicht
---

# Postern-Dokumentation

Postern ist ein Mailprogramm für Web, Desktop und Smartphone, mit einem kleinen Server, den du
selbst betreibst. Du installierst den **Hub** auf einem eigenen Rechner, verbindest deine
Postfächer einmal mit ihm, und alle Apps melden sich an deinem Hub an. Deine Mails und deine
Postfach-Passwörter kommen nie auf die Server des Projekts.

> [!WARNING]
> Postern ist in der Beta (0.10.x). Es fehlen noch Funktionen, das Verhalten ändert sich von
> Version zu Version, und manches funktioniert nicht. Lass deine Mails bei deinem Anbieter:
> Postern soll nie die einzige Kopie sein.

## Wo du anfängst

| Wenn du … willst | Lies |
|---|---|
| verstehen, was du gleich installierst | [So funktioniert Postern](how-it-works.md) und [Voraussetzungen](requirements.md) |
| einen Hub installieren | [Einrichtung](setup.md): ein Befehl auf Debian, Ubuntu, Fedora, RHEL oder Raspberry Pi OS |
| die Installation einem KI-Coding-Agenten überlassen | [Einrichten mit einem KI-Agenten](setup-with-ai.md) |
| den Hub von Smartphone und Laptop aus erreichen | [Den Hub erreichen](reach.md) |
| Gmail, Outlook, iCloud oder ein beliebiges IMAP-Postfach hinzufügen | [Postfächer verbinden](providers.md) |
| die Apps bekommen | [Die Download-Seite](https://posternmail.app/download/), den [App Store](https://apps.apple.com/app/id6843372124), [Apps](apps.md) und [Gerät verbinden](apps/pairing.md) |
| Mails automatisch filtern, weiterleiten oder umleiten | [Regeln](rules.md) |
| eine Einstellung oder einen Befehl nachschlagen | [Konfiguration](configuration.md) und [Befehlszeile](reference/cli.md) |
| ein Problem beheben | [Fehlerbehebung](troubleshooting.md) |

## Die Bereiche

- **Erste Schritte**: was Postern ist, was du brauchst und die Anleitung zur Einrichtung.
- **Den Hub erreichen**: Tailscale, ein Reverse-Proxy mit eigener Domain, Cloudflare Tunnel,
  nur im lokalen Netzwerk und HTTPS.
- **Postfächer verbinden**: eine Seite pro Anbieter, mit den genauen Schritten und
  Servereinstellungen.
- **Apps**: Web, Mac, Windows, Linux, iPhone und iPad, Android, Gerät verbinden und was
  offline funktioniert.
- **Postern benutzen**: der gemeinsame Posteingang und Bereiche, Suche, Verfassen, Zurückstellen
  und Später senden, der Screener, Tags, Tastenkürzel, Mitteilungen und Einstellungen.
- **Regeln**: Bedingungen, Schritte, Testmodus, das Aktivitätsprotokoll, die Sendewarteschlange,
  Grenzen, Warnungen und Webhooks.
- **Push-Relay**: wie Mitteilungen auf Smartphones gelangen und wie du ein eigenes Relay
  betreibst.
- **Administration**: Nutzer, Anmeldemethoden, das Admin-Panel, Backups, Upgrades, Logs und
  `doctor`.
- **Referenz**: alle Umgebungsvariablen, alle Befehle, Ports und Pfade, die HTTP-API und ihre
  Fähigkeiten sowie das Bauen aus dem Quellcode.
- **Sicherheit**: das Bedrohungsmodell, Verschlüsselung, wie Mails sicher angezeigt werden und
  eine Checkliste zur Härtung.

## Für KI-Agenten und Skripte

Jede Seite gibt es auch als reines Markdown: unter ihrer Adresse mit `.md` statt des
abschließenden Schrägstrichs, zum Beispiel [`/docs/setup.md`](https://docs.posternmail.app/setup.md).
[`/llms.txt`](https://docs.posternmail.app/llms.txt) listet alle Seiten auf, und
[`/llms-full.txt`](https://docs.posternmail.app/llms-full.txt) enthält alle in einer einzigen
Datei. Agenten, die einen Hub einrichten, beginnen am besten mit [Für KI-Agenten](agents.md).

## Begriffe in dieser Dokumentation

| Begriff | Bedeutung |
|---|---|
| **Hub** | Das Serverprogramm, das du betreibst (`postern-hub`). Es hält dein Konto, die Anmeldedaten deiner Postfächer (verschlüsselt), Einstellungen und Regeln und überwacht deine Posteingänge. Ein Hub kann mehrere Personen versorgen. |
| **App** | Der Client für Web, Mac, Windows, Linux, iOS oder Android. Die Desktop- und Smartphone-Apps verbinden sich direkt mit deinen Mail-Anbietern und halten eine eigene Kopie deiner Mails. |
| **Postfach** | Ein verbundenes E-Mail-Konto, zum Beispiel eine Gmail-Adresse oder ein IMAP-Konto. |
| **Bereich** | Eine Gruppe von Postfächern mit eigenem gemeinsamem Posteingang, etwa „Arbeit“ oder „Privat“. |
| **Push-Relay** | Ein kleiner Dienst, der „Neue Mail“-Signale über Apple und Google an Smartphones weiterleitet. Optional. |
| **Verbinden (Pairing)** | Ein neues Gerät anmelden, indem du einen QR-Code scannst oder einen kurzen Code eingibst, der auf einem bereits angemeldeten Gerät angezeigt wird. |

Den Quellcode findest du unter [github.com/TheOriUHD/postern](https://github.com/TheOriUHD/postern).
Diese Seiten werden aus den Markdown-Dateien im Ordner `docs/` gebaut.
