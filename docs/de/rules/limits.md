---
description: Die Tageslimits und die Pause bei Versandspitzen für Regel-Mail, der Schleifenschutz, der verhindert, dass E-Mails im Kreis laufen, die Behandlung von Bounces und jede Einstellung unter Limits und Speicher.
sidebar: Limits und Schutzmaßnahmen
---

# Limits und Schutzmaßnahmen

Regeln, die E-Mails senden, können im großen Stil schiefgehen: eine zu breite Regel, zwei
Postfächer, die einander weiterleiten, ein Autoresponder, der einen anderen beantwortet. Diese
Seite beschreibt die Limits und Prüfungen, die das verhindern, und die Einstellungen, die sie
steuern.

## Einstellungen für Limits und Speicher

Öffne **Einstellungen → Regeln** und scrolle zu **Limits und Speicher**. Der Bereich sagt: „Regeln,
die E-Mails senden, stoppen an diesen Limits. Die E-Mail wartet in der Sendewarteschlange, und du
bekommst eine Warnung.“ Die Einstellungen gelten pro Nutzer und für alle deine Regeln.

| Einstellung | Standard | Erlaubt | Was sie bewirkt |
|---|---|---|---|
| **Pro Regel und Tag** | 100 Nachrichten | 1 bis 10.000 | Die meisten E-Mails, die eine Regel in 24 Stunden senden darf |
| **Pro Postfach und Tag** | 200 Nachrichten | 1 bis 10.000 | Die meisten Regel-Mails, die ein Postfach in 24 Stunden senden darf, alle Regeln zusammen |
| **Senden pausieren nach** … **pro Minute** | 20 | 1 bis 1.000 | Mehr Regel-Mails aus einem Postfach in einer Minute pausieren die Regel-Mail dieses Postfachs |
| **Pausieren für** … **Minuten** | 15 | 1 bis 1.440 | Wie lange die Pause dauert |
| **Entfernte E-Mails aufbewahren für** … **Tage** | 30 | 1 bis 3.650 | Wie lange der Hub umgeleitete und endgültig gelöschte E-Mails aufbewahrt. Siehe [Abgefangene E-Mails](captured-mail.md). |
| **Aktivitätsprotokoll aufbewahren für** … **Tage** | 90 | 1 bis 3.650 | Siehe [Aktivität und Rückgängig](activity.md) |
| **Zeitzone für „Empfangszeit“** | **Zeitzone deines Hubs** | Jede Zeitzone | Wird von den Bedingungen [Empfangszeit](conditions.md#empfangszeit), [Alter](conditions.md#alter) und [Empfangsdatum](conditions.md#empfangsdatum) verwendet |

Ändere einen Wert und wähle **Speichern**. Ein Wert, der keine ganze Zahl ab 1 ist, wird mit
„Verwende ganze Zahlen ab 1.“ abgelehnt. Ein Wert über dem Maximum wird vom Hub abgelehnt, zum
Beispiel mit „limits.perRulePerDay must be between 1 and 10000“.

Was als Regel-Mail zählt: alles, was **Umleiten**, **Weiterleiten** und **Automatisch antworten**
senden. Webhooks, Benachrichtigungen, Kopien und Abfangen zählen nicht.

## Tageslimits

Beide Tageslimits zählen über ein gleitendes 24-Stunden-Fenster, nicht pro Kalendertag: Eine
E-Mail, die um 14:05 gesendet wurde, zählt bis 14:05 am nächsten Tag.

Ist ein Limit erreicht, wird die nächste Regel-Mail nicht gesendet. Sie wartet in der
[Sendewarteschlange](sending-queue.md) als **Pausiert** mit „Ein Tageslimit wurde erreicht.“ und
einem dieser Details:

- „Die Regel hat ihr Limit von 100 E-Mails am Tag erreicht“
- „Das Postfach hat sein Limit von 200 Regel-Mails am Tag erreicht“

Du bekommst eine Warnung („Regel-Mail ist pausiert“), wenn zum ersten Mal ein Eintrag so
zurückgehalten wird. Der Eintrag geht von selbst raus, sobald der älteste Versand der letzten 24
Stunden aus dem Fenster fällt. Es geht nichts verloren, und du musst nichts tun, außer du willst
das Limit erhöhen.

> [!TIP]
> Erreicht eine Regel ihr Limit an einem gewöhnlichen Tag, sieh unter **Regelaktivität** nach,
> bevor du das Limit erhöhst. Eine Regel, die plötzlich viele E-Mails sendet, trifft meist auf mehr
> zu, als du wolltest.

## Pause bei Versandspitzen

Sendet ein Postfach in einer Minute mehr Regel-Mails, als **Senden pausieren nach** erlaubt,
pausiert der Hub alle Regel-Mail dieses Postfachs für **Pausieren für** Minuten. Einträge warten
als **Pausiert** mit „Das Senden ist pausiert, weil in kurzer Zeit viele Nachrichten rausgegangen
sind.“ und dem Detail „Das Senden aus diesem Postfach ist pausiert bis 2026-12-05T14:20:00Z (zu
viele Regel-Mails in einer Minute)“. Du bekommst die Warnung „Mehr als 20 Regel-Mails in einer
Minute: Das Senden aus diesem Postfach ist für 15 Minuten pausiert“.

Nach der Pause geht das Senden von selbst weiter. Die Pause bei Versandspitzen ist eine Bremse
für Schleifen, die der Schleifenschutz weiter unten nicht erwischt, zum Beispiel zwei Systeme, die
gegenseitig ihre Header umschreiben.

## Schleifenschutz

Vor jeder Umleitung und Weiterleitung prüft der Hub die Header der Nachricht. Er prüft einmal mit
den gespeicherten Headern und noch einmal mit der vollständigen Nachricht kurz vor dem Senden.
Greift ein Schutz, steht der Schritt im Aktivitätsprotokoll als **Übersprungen** mit einem dieser
Details. Die Nachricht bleibt, wo sie ist, und die Regeln nach dieser laufen weiter.

| Detail | Wann |
|---|---|
| Schleifenschutz: Diese Nachricht wurde von einer Regel dieses Hubs gesendet | Die Nachricht trägt den eigenen `X-Postern-Id`-Header dieses Hubs: Eine deiner Regeln hat sie gesendet, und sie ist zurückgekommen. |
| Schleifenschutz: Diese Nachricht wurde schon von 3 anderen Postern-Regeln weitergeleitet | Die Nachricht ist schon durch die Regeln von drei oder mehr anderen Postern-Hubs gelaufen. |
| Schleifenschutz: Automatische E-Mails (Auto-Submitted: auto-replied) werden nicht weitergeleitet | Die Nachricht hat einen `Auto-Submitted`-Header mit einem anderen Wert als `no`: eine Abwesenheitsnotiz, eine Benachrichtigung eines Programms, eine andere Umleitung. |
| Schleifenschutz: Zustellberichte werden nicht weitergeleitet | Ein Bounce: Der Absender ist `mailer-daemon` oder `postmaster`, die Nachricht ist ein Zustellbericht (`multipart/report`) oder sie hat einen leeren `Return-Path`. |

**Automatisch antworten** hat eigene Prüfungen: keine Antworten auf automatische E-Mails,
Mailinglisten, No-Reply-Adressen, dein eigenes Postfach und Zustellberichte, und höchstens eine
Antwort pro Tag je Absender und Postfach. Siehe [Schritte](steps.md#automatisch-antworten).

### Deine eigenen Adressen

Eine Umleitung oder Weiterleitung an eine Adresse des Postfachs, in dem die Nachricht liegt,
würde die Nachricht an dasselbe Postfach zustellen, wo die Regel wieder zutreffen würde. Der
Regel-Editor lehnt das Speichern eines solchen Schritts ab. Wurde eine Adresse erst später zur
eigenen Adresse des Postfachs (zum Beispiel ein neuer Alias), schlägt der Schritt zur Laufzeit mit
„Schleifenschutz: you@example.com ist eine Adresse des Postfachs, in dem diese Nachricht liegt“
fehl.

Der Vergleich ignoriert Groß- und Kleinschreibung sowie `+tag`-Teile. Bei Gmail-Adressen ignoriert
er auch Punkte im lokalen Teil und behandelt `googlemail.com` wie `gmail.com`. `You.Name+news@gmail.com`
zählt also als `youname@gmail.com`.

### Wie Regel-Mail markiert wird

Jede Nachricht, die eine Regel sendet, trägt diese Header, damit dieser Hub und andere sie
erkennen können:

| Header | Wert |
|---|---|
| `X-Postern-Id` | `<hub tag>/<queue item ID>`. Der Hub-Tag ist ein zufälliger Wert aus 12 Zeichen, der einmal pro Hub erzeugt wird. |
| `X-Postern-Rule` | Die ID der Regel |
| `Auto-Submitted` | `auto-forwarded` bei Umleitungen und Weiterleitungen, `auto-replied` bei automatischen Antworten |
| `X-Auto-Response-Suppress` | `All`, bei automatischen Antworten, damit Autoresponder von Microsoft Exchange nicht antworten |

Mail-Programme und Server, die RFC 3834 befolgen, senden auf E-Mails mit `Auto-Submitted` keine
automatischen Antworten. Das unterbricht auch auf der Gegenseite die meisten Schleifen.

## Bounces

14 Tage, nachdem eine Regel eine E-Mail gesendet hat, achtet der Hub im sendenden Postfach auf
Bounces. Ein Bounce, der zu einer Regel-Mail gehört, setzt den Warteschlangeneintrag auf **Braucht
dich**, löst die Warnung „Eine Regel-Mail kam als Bounce zurück: ...“ aus und verschiebt die
Bounce-Nachricht in den Papierkorb. Siehe [Sendewarteschlange](sending-queue.md#bounces).

## Was du siehst, wenn ein Schutz greift

| Wo | Was |
|---|---|
| [Regelaktivität](activity.md) | Einträge mit **Übersprungen** und einem Detail „Schleifenschutz: ...“ |
| [Sendewarteschlange](sending-queue.md) | Einträge mit **Pausiert** und dem Grund des Limits oder der Pause; **Braucht dich** bei Bounces |
| **Einstellungen → Regeln** unter **Braucht deine Aufmerksamkeit** | Die Warnung, auch an deine [Warnkanäle](alerts.md) gesendet |
