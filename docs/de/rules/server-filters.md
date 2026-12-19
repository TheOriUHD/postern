---
description: Die Filter, die ein Postfach bei Gmail, Outlook, Fastmail oder in Sieve hat, laufen vor Posterns Regeln. Postern zeigt sie schreibgeschützt auf der Regelseite, mit einem Link, um sie beim Anbieter zu ändern.
sidebar: Serverfilter
---

# Serverfilter

Dein Mailanbieter hat vielleicht eigene Filter: Gmail-Filter, Outlook-Posteingangsregeln oder
Sieve-Skripte bei Fastmail und anderen Anbietern. Sie laufen auf den Servern des Anbieters, wenn
Mail ankommt, also **bevor** Postern sie sieht. Ein Serverfilter, der den Posteingang überspringt
oder Mail in einen Ordner ablegt, heißt: Eine Postern-Regel für neue Mail sieht diese Nachricht
nie im Posteingang.

Deshalb zeigt die Regelseite sie an, für jedes Postfach, das welche hat: „Dieses Postfach hat
außerdem 3 Serverfilter (Gmail)“. Klappe die Zeile auf für eine schreibgeschützte Liste mit Name,
einer einzeiligen Zusammenfassung und ob der Filter an ist, und **Bei Gmail verwalten** oder **Bei
Outlook verwalten**, um sie dort zu ändern. Postern ändert keine Serverfilter.

| Postfach | Was angezeigt wird | Zusammenfassung |
|---|---|---|
| Gmail, Google Workspace | Gmail-Filter | Worauf er passt und was er tut, etwa „From boss@example.com → label Work, skip Inbox“. |
| Outlook, Microsoft 365 | Posteingangsregeln in ihrer Reihenfolge | Name, Bedingungen und Aktionen, etwa „From boss@example.com → move to Work, stop processing more rules“. |
| Fastmail und andere JMAP-Anbieter mit Sieve | Sieve-Skripte | Wie viele Regeln das Skript hat und in welche Ordner es ablegt. |
| IMAP mit ManageSieve | Sieve-Skripte (das aktive zuerst) | Wie oben. |
| Andere Postfächer | Nichts | |

Die Zusammenfassungen kommen vom Hub und sind auf Englisch. Die von Sieve-Skripten sind grob:
„4 rules; files into Lists, Receipts“. Posterns eigener Block für die
[Abwesenheitsnotiz](../using/out-of-office.md) in einem Skript wird als solcher genannt.

## Berechtigung

Gmail und Outlook zeigen ihre Filter nur mit einer zusätzlichen Berechtigung, derselben, die die
Abwesenheitsnotiz braucht. Ohne sie zeigt die Regelseite **Postern erlauben, sie zu lesen**; die
Schaltfläche führt dich einmal zu Google oder Microsoft, um sie zu erteilen.

## Umstieg auf Postern-Regeln

Um Gmail-Filter oder ein Sieve-Skript als Postern-Regeln zu übernehmen, exportiere sie beim
Anbieter und importiere die Datei (siehe den Import auf der Regelseite). Schalte den Serverfilter
danach aus, sonst wirken beide auf dieselbe Mail.
