---
description: Jeder Regelschritt, was er bei Gmail, Microsoft, IMAP und JMAP tut, seine Felder und Limits, welche Schritte sich kombinieren lassen und die Risiken der Schritte, die E-Mails senden oder entfernen.
sidebar: Schritte
---

# Schritte

Schritte sind das, was eine Regel mit einer passenden Nachricht tut. Diese Seite listet jeden
Schritt im Menü **Dann** des Regel-Editors auf, sagt, was er bei deinem Mail-Anbieter bewirkt und
worauf du achten musst.

## So wirken Schritte zusammen

- Schritte laufen in der Reihenfolge, die der Editor zeigt, mit einer Ausnahme: Der Schritt, der
  die Nachricht aus ihrem Ordner nimmt, läuft zuletzt, egal wo er in der Liste steht.
- Eine Regel darf **nur einen** Schritt haben, der die Nachricht wegnimmt: **Umleiten**,
  **Abfangen**, **Löschen** oder eine Verschiebung (**Archivieren**, **In Ordner verschieben**,
  **In Spam verschieben** und in älteren Regeln **In den Papierkorb verschieben**). Das Menü
  kennzeichnet einen solchen Schritt mit **Nur einer**, sobald die Regel einen hat. Versuchst du,
  zwei zu speichern, lehnt der Hub das ab: „Eine Regel darf nur einen der Schritte Umleiten,
  Abfangen, Löschen oder eine Verschiebung enthalten (Archivieren, Papierkorb, Spam, In Ordner
  verschieben)“.
- **Als gelesen markieren** und **Als ungelesen markieren** können nicht in derselben Regel
  stehen, ebenso wenig **Mit Stern markieren** und **Stern entfernen**. Das Menü zeigt beim
  jeweils anderen **Widerspricht** an.
- **Tag**, **In Ordner kopieren**, **Weiterleiten** und **Webadresse aufrufen** lassen sich
  mehrfach hinzufügen. Jeden anderen Schritt gibt es nur einmal.
- Eine Regel darf bis zu 10 der neueren Schritte haben (alles außer Archivieren, In Ordner
  verschieben, In Spam verschieben, In den Papierkorb verschieben, Als gelesen markieren, Mit Stern
  markieren, Einfärben, Tag, Posteingangs-Tab und Mich benachrichtigen). Insgesamt erlaubt der Editor dabei
  20 Zeilen.
- Schritte, die noch nicht ausgefüllt sind (eine leere Adresse, kein Ordner gewählt), bleiben bei
  **Mit neueren E-Mails testen** außen vor, bis du sie ausfüllst.

### Welche Schritte wo laufen

Alle Schritte laufen auf dem Hub. War der Hub länger als zwei Minuten nicht erreichbar, führt eine
Desktop- oder Mobil-App die Regeln selbst aus, aber nur diese Schritte: **Archivieren**, **In
Ordner verschieben**, **In Spam verschieben**, **In den Papierkorb verschieben**, **Löschen** in
den Papierkorb, **Als gelesen markieren**, **Als ungelesen markieren**, **Mit Stern markieren**,
**Stern entfernen**, **Einfärben**, **Tag**, **Posteingangs-Tab** und **Mich benachrichtigen**. Die übrigen
(Umleiten, Weiterleiten, Automatisch antworten, Abfangen, In Ordner kopieren, Endgültig löschen,
Webadresse aufrufen, Benachrichtigung senden) laufen nur auf dem Hub, der die Nachricht
bearbeitet, wenn er wieder da ist.

### Schritte bei vorhandenen E-Mails

**Speichern und auf vorhandene E-Mails anwenden** führt Tag, Als gelesen markieren, Mit Stern
markieren, Einfärben, Archivieren, In Ordner verschieben, In Spam verschieben und In den Papierkorb
verschieben aus, dazu die Schritte Als ungelesen markieren, Stern entfernen, Löschen (in den
Papierkorb) und In Ordner kopieren. Schritte, die senden, eine Webadresse aufrufen, benachrichtigen,
abfangen oder endgültig löschen, laufen nur bei neuen E-Mails. Siehe [Eine Regel auf vorhandene E-Mails anwenden](../rules.md).

## Das Schrittmenü

| Gruppe | Schritt | Hinweis im Menü | Sendet E-Mail | Entfernt die Nachricht |
|---|---|---|---|---|
| Verschieben oder entfernen | [Archivieren](#archivieren) | Posteingang überspringen. | | Aus dem Posteingang |
| | [In Ordner verschieben](#in-ordner-verschieben) | | | Aus ihrem Ordner |
| | [In Ordner kopieren](#in-ordner-kopieren) | | | |
| | [In Spam verschieben](#in-spam-verschieben) | | | Aus ihrem Ordner |
| | [Löschen](#löschen) | In den Papierkorb verschieben oder endgültig löschen. | | In den Papierkorb oder endgültig |
| | [Abfangen](#abfangen) | Eine Kopie auf deinem Hub behalten und die Nachricht aus dem Postfach nehmen. | | Endgültig (Kopie auf dem Hub) |
| Markieren | [Als gelesen markieren](#als-gelesen-und-als-ungelesen-markieren) | | | |
| | [Als ungelesen markieren](#als-gelesen-und-als-ungelesen-markieren) | | | |
| | [Mit Stern markieren](#mit-stern-markieren-und-stern-entfernen) | | | |
| | [Stern entfernen](#mit-stern-markieren-und-stern-entfernen) | | | |
| | [Einfärben](#einfärben) | Die Unterhaltung in der Liste einfärben. | | |
| | [Tag](#tag) | | | |
| | [Posteingangs-Tab](#posteingangs-tab) | In einen Tab des Posteingangs legen. | | |
| Mich oder einen anderen Dienst informieren | [Mich benachrichtigen](#mich-benachrichtigen) | Für diese E-Mail immer oder nie benachrichtigen. | | |
| | [Benachrichtigung senden](#benachrichtigung-senden) | Eine Benachrichtigung mit eigenem Text. | | |
| | [Webadresse aufrufen](#webadresse-aufrufen) | Einem anderen Dienst mitteilen, dass E-Mail eingetroffen ist. | | |
| E-Mail senden | [Umleiten](#umleiten) | Unverändert weitersenden, dann aus dem Postfach nehmen. | Ja | Endgültig (Kopie auf dem Hub) |
| | [Weiterleiten](#weiterleiten) | Eine Kopie an jemand anderen senden. | Ja | |
| | [Automatisch antworten](#automatisch-antworten) | Dem Absender mit einem festen Text antworten. | Ja | |

Die Schritte unter **E-Mail senden** tragen im Editor das Label **Sendet E-Mail**. Eine neue Regel
mit einem davon startet im [Testmodus](test-mode.md).

## Verschieben oder entfernen

### Archivieren

Nimmt die Nachricht aus dem Posteingang.

| Anbieter | Was passiert |
|---|---|
| Gmail | Das Label **Posteingang** wird entfernt. Die Nachricht bleibt in **Alle Nachrichten** und unter ihren anderen Labels. |
| Microsoft | Die Nachricht wird in den Ordner **Archiv** verschoben. |
| IMAP | Die Nachricht wird in den Archivordner verschoben. Markiert der Server keinen, wird ein Ordner namens `Archive` verwendet. Bei Gmail über IMAP wird das Label „Posteingang“ entfernt. |
| JMAP | Die Nachricht wird ins Archiv-Postfach gelegt (als `Archive` angelegt, falls es keins gibt) und aus dem Posteingang genommen. |

### In Ordner verschieben

Verschiebt die Nachricht in einen Ordner, den du wählst. Die Auswahl zeigt deine eigenen Ordner
und den Archivordner der Postfächer, die die Regel überwacht. Ein Ordner gehört zu einem Postfach.
Bei einer Nachricht in einem anderen Postfach schlägt die Verschiebung fehl mit „Das Verschieben
von E-Mails in einen Ordner eines anderen Postfachs wird noch nicht unterstützt. Wähle einen Ordner
in dem Postfach, zu dem die Unterhaltung gehört.“ Beschränke die Regel für eine Verschiebung
deshalb unter **In Postfächern** auf das Postfach des Ordners und lege für weitere Postfächer je
eine eigene Regel an.

| Anbieter | Was passiert |
|---|---|
| Gmail | Der Ordner ist ein Label: Das Label wird hinzugefügt und das Label **Posteingang** (oder das Label, aus dem die Nachricht kam) wird entfernt. |
| Microsoft, IMAP | Die Nachricht wird in den Ordner verschoben. |
| JMAP | Die Nachricht wird in das Postfach verschoben. |

### In Ordner kopieren

Legt eine Kopie der Nachricht in einen anderen Ordner und lässt das Original, wo es ist. Du kannst
diesen Schritt mehrfach hinzufügen. Läuft nur auf dem Hub.

| Anbieter | Was passiert |
|---|---|
| Gmail | Das Label des Ordners wird hinzugefügt. Gmail behält eine Nachricht mit zwei Labels, nicht zwei Kopien. |
| JMAP | Die Nachricht wird dem zweiten Postfach hinzugefügt. JMAP hält eine Nachricht in zwei Postfächern. |
| Microsoft, IMAP | Eine Kopie wird mit demselben Gelesen- und Stern-Status und demselben Datum in den Ordner hochgeladen. Ab dann sind es zwei getrennte Nachrichten. |

Eine fehlgeschlagene Kopie erscheint in der [Sendewarteschlange](sending-queue.md) mit **Kopieren
abbrechen**. Im Aktivitätsprotokoll gibt es für eine Kopie kein **Rückgängig**.

### In Spam verschieben

Verschiebt die Nachricht in den Spam-Ordner.

| Anbieter | Was passiert |
|---|---|
| Gmail | Das Label **Spam** wird hinzugefügt; **Posteingang** und **Papierkorb** werden entfernt. |
| Microsoft | Die Nachricht wird nach **Junk-E-Mail** verschoben. |
| IMAP | Die Nachricht bekommt das Schlüsselwort `$Junk`, wo der Server es erlaubt, und wird in den Junk-Ordner verschoben (`Junk`, wenn der Server keinen markiert). |
| JMAP | Die Nachricht wird in das Junk-Postfach verschoben und bekommt das Schlüsselwort `$junk`. |

### Löschen

Ohne Optionen verschiebt dieser Schritt die Nachricht in den Papierkorb. Mit angehaktem
**Endgültig löschen, statt in den Papierkorb zu verschieben** wird die Nachricht beim Anbieter
dauerhaft gelöscht.

**In den Papierkorb**: Gmail fügt das Label **Papierkorb** hinzu; Microsoft verschiebt nach
**Gelöschte Elemente**; IMAP verschiebt in den Papierkorb-Ordner (`Trash`, wenn der Server keinen
markiert); JMAP verschiebt ins Papierkorb-Postfach. Dein Anbieter leert den Papierkorb nach
eigenem Zeitplan (Gmail nach 30 Tagen).

**Endgültig**: Der Editor zeigt „Dein Hub bewahrt {n} Tage lang eine Kopie auf, sodass du sie
noch zurückholen kannst.“ Der Hub legt zuerst eine verschlüsselte Kopie der Nachricht ab, liest
sie wieder ein, prüft sie und löscht die Nachricht erst dann beim Anbieter. Die Kopie findest du
unter [Abgefangene E-Mails](captured-mail.md) bei **Endgültig gelöscht**, bis sie abläuft
(standardmäßig nach 30 Tagen, siehe
[Einstellungen für Limits und Speicher](limits.md#einstellungen-für-limits-und-speicher)). Läuft nur
auf dem Hub.

| Anbieter | Wie „endgültig“ löscht |
|---|---|
| Gmail | Dauerhaftes Löschen über die Gmail-API. Die Nachricht kommt nicht in den Papierkorb. |
| Microsoft | Dauerhaftes Löschen über Microsoft Graph. Sie kommt nicht nach **Gelöschte Elemente**. |
| IMAP | Die Nachricht wird als gelöscht markiert und expunged. Bei Gmail über IMAP wird sie zuerst in den Papierkorb verschoben und dort expunged, weil Gmail sonst nur ein Label entfernen würde. |
| JMAP | Die Nachricht wird vernichtet. |

> [!WARNING]
> Nachdem die Kopie des Hubs abgelaufen ist, kann Postern eine endgültig gelöschte Nachricht nicht
> wiederherstellen. Ob dein Anbieter sie noch wiederherstellen kann, hängt vom Anbieter ab.

### Abfangen

Behält die Nachricht auf deinem Hub und nimmt sie aus dem Postfach. Nutze das für E-Mails, die du
aufheben, aber nicht in deinem Mail-Konto haben willst, zum Beispiel um unter einer
Speicherquote zu bleiben. Läuft nur auf dem Hub.

Der Hub legt eine verschlüsselte Kopie ab, prüft sie und löscht die Nachricht dann beim Anbieter
auf dieselbe dauerhafte Weise wie bei **Endgültig löschen**. Anders als eine gelöschte Nachricht
bleibt eine abgefangene erhalten, bis du sie selbst unter
[Abgefangene E-Mails](captured-mail.md) löschst. Das Aktivitätsprotokoll zeigt „Abfangen (auf dem
Hub behalten)“.

> [!NOTE]
> Eine abgefangene Nachricht ist aus allen deinen Apps und aus dem Web-Mail deines Anbieters
> verschwunden. Es gibt sie nur auf deinem Hub. Nimm die Daten des Hubs in deine
> [Backups](../admin/backups.md) auf.

## Markieren

### Als gelesen und als ungelesen markieren

Setzen den Gelesen-Status der Nachricht. Gmail entfernt oder setzt das Label `UNREAD`, Microsoft
setzt `isRead`, IMAP setzt oder löscht `\Seen`, JMAP setzt oder löscht `$seen`.

### Mit Stern markieren und Stern entfernen

Setzen oder entfernen den Stern. Gmail nutzt das Label **Mit Stern**, Microsoft die Markierung,
IMAP `\Flagged` und JMAP `$flagged`.

### Einfärben

Färbt die Zeile der Unterhaltung in jeder E-Mail-Liste: Rot, Orange, Gelb, Grün, Blau, Lila oder
Grau. Die Farbe erscheint in allen deinen Apps. Mit dem Stern hat sie nichts zu tun, und sie liegt
nur auf deinem Hub: Andere Mailprogramme sehen sie nicht.

Setzen mehrere Regeln für dieselbe Nachricht eine Farbe, gilt die der ersten passenden Regel. Passt
eine spätere Nachricht der Unterhaltung zu einer Regel mit anderer Farbe, übernimmt die Zeile die
neue. Du kannst eine Unterhaltung auch
[von Hand einfärben](../using/inbox.md#unterhaltungen) oder die Farbe wieder entfernen.

### Tag

Fügt eines deiner [Tags](../using/tags.md) hinzu. Füge den Schritt mehrfach hinzu, um mehrere Tags
zu setzen. So wird das Tag beim Anbieter gespeichert:

| Anbieter | Gespeichert als |
|---|---|
| Gmail | Ein Gmail-Label mit dem Namen des Tags, angelegt, wenn es zum ersten Mal gebraucht wird |
| Microsoft | Eine Outlook-Kategorie |
| IMAP | Ein Schlüsselwort an der Nachricht, wenn der Server Schlüsselwörter erlaubt |
| JMAP | Ein Schlüsselwort an der Nachricht |

### Posteingangs-Tab

Legt die Nachricht in einen der Tabs des Posteingangs: **Personen**, **Benachrichtigungen** oder
**Newsletter**, in welchen Tab Postern sie auch von selbst gelegt hätte. Siehe
[Der Posteingang](../using/inbox.md). Wie **Mich benachrichtigen** wird dies entschieden, bevor
deine Geräte von der Nachricht erfahren.

## Mich oder einen anderen Dienst informieren

### Mich benachrichtigen

Für diese E-Mail **Immer** oder **Nie** benachrichtigen. **Immer** bittet deine Geräte, dafür zu
benachrichtigen, **Nie** hält sie still. Ohne diesen Schritt benachrichtigen E-Mails nicht, die
eine Regel archiviert, in Spam oder in den Papierkorb verschiebt oder aus dem Postfach nimmt.
Siehe [Benachrichtigungen](../using/notifications.md).

Dieser Schritt entscheidet, bevor deine Geräte von der Nachricht erfahren. Eine Regel, die den
Nachrichtentext brauchte (siehe
[Bedingungen](conditions.md#bedingungen-die-den-nachrichtentext-brauchen)), wird dafür zu spät
entschieden, und das Aktivitätsprotokoll zeigt sie als **Übersprungen**.

### Benachrichtigung senden

Sendet eine eigene Benachrichtigung an deine Geräte, unabhängig von der normalen Benachrichtigung
über neue E-Mails. Läuft nur auf dem Hub.

| Feld | Bedeutung |
|---|---|
| Text (Platzhalter „Wie bei neuen E-Mails“) | Optional, bis zu 500 Zeichen. Mit einem Text ist der Titel der Benachrichtigung dein Text und ihr Inhalt „Von“ und die Adresse des Absenders. Leer sieht sie aus wie eine Benachrichtigung über neue E-Mails: Absender als Titel, Anfang der Nachricht als Inhalt. |
| **Auch an deine Warnkanäle senden** | Schreibt auch in deinen ntfy-, Discord- oder Gotify-Kanal. Der Text dort lautet `Regel „Rechnungen“: dein Text`, ohne Text `Regel „Rechnungen“: „Betreff“ von sender@example.com`. Richte die Kanäle unter [Warnungen](alerts.md) ein. |

### Webadresse aufrufen

Sendet eine JSON-Nachricht an eine Webadresse deiner Wahl (einen Webhook). Der Editor sagt: „Erhält
den Namen der Regel, das Postfach, den Absender und den Betreff. Nie den Nachrichtentext.“ Läuft
nur auf dem Hub. Die Webadresse muss mit `http://` oder `https://` beginnen, darf höchstens 2.000
Zeichen lang sein und muss auf eine öffentliche Adresse zeigen, außer dein Admin erlaubt lokale.
Payload, Wiederholungen und Sicherheit findest du unter [Webhooks](webhooks.md).

## E-Mail senden

Alle drei Schritte senden aus dem Postfach, in dem die Nachricht eingetroffen ist, über den
Anbieter dieses Postfachs. Sie laufen nur auf dem Hub, gehen durch die
[Sendewarteschlange](sending-queue.md), zählen für die [Tageslimits](limits.md) und werden vom
[Schleifenschutz](limits.md#schleifenschutz) geprüft. Jede Nachricht, die eine Regel sendet, trägt
Header, die sie als automatisch kennzeichnen: `Auto-Submitted`, dazu `X-Postern-Id` und
`X-Postern-Rule`.

### Empfänger

**Umleiten** und **Weiterleiten** nehmen eine bis fünf Adressen, durch Kommas getrennt. Adressen
werden in Kleinbuchstaben gespeichert. Das Speichern wird abgelehnt, wenn eine davon eine Adresse
des Postfachs selbst ist (seine Adresse oder einer seiner Aliasse), weil die Nachricht sonst
zurückkäme und wieder auf die Regel träfe. Der Vergleich ignoriert Groß- und Kleinschreibung,
`+tag`-Teile und Punkte in Gmail-Adressen und behandelt `googlemail.com` wie `gmail.com`. Der
Fehler lautet zum Beispiel: „steps.0.to: you@example.com is this mailbox's own address, so the
message would come back and match again“.

### Umleiten

Sendet die Nachricht unverändert weiter und nimmt sie dann aus dem Postfach. Nutze das, um E-Mails
an eine andere Adresse zu übergeben, zum Beispiel an ein gemeinsames Support-Postfach.

| Feld | Bedeutung |
|---|---|
| **Umleiten an** | Eine bis fünf Adressen |
| **Vor den Betreff setzen** | Ein Text vor dem Betreff, standardmäßig `[REDIR]`, bis zu 50 Zeichen. Leer (Platzhalter „Nichts“) bleibt der Betreff, wie er ist. Wird nicht doppelt hinzugefügt, wenn der Betreff schon damit beginnt. |

Das bekommt der Empfänger:

- **Von** ist die Adresse deines Postfachs (sein Standardabsender), weil Anbieter es nicht
  erlauben, im Namen eines anderen zu senden. **Antwort an** ist das ursprüngliche Reply-To oder,
  ohne eins, der ursprüngliche Absender, sodass eine Antwort an den ursprünglichen Absender geht.
- **An** ist die Umleitungsadresse. Das ursprüngliche Cc und Bcc werden nicht mitgesendet.
- Nachrichtentext und Anhänge sind Byte für Byte das Original. Das ursprüngliche `Date` bleibt
  erhalten.
- Header, die an die ursprüngliche Zustellung gebunden sind, werden entfernt: `Received`, DKIM-
  und ARC-Signaturen, `Authentication-Results`, `Return-Path`, `Delivered-To`, `Resent-*` und
  Ähnliches. `X-Postern-Original-Message-Id` enthält die ursprüngliche Message-ID.

Die Reihenfolge der Ereignisse: Der Hub legt eine verschlüsselte Kopie ab und prüft sie, löscht
die Nachricht beim Anbieter (dauerhaft, wie bei **Endgültig löschen**) und sendet dann. Nach dem
Senden entfernt er die Kopie der Umleitung, die der Anbieter in deinen Ordner „Gesendet“ gelegt
hat, damit sich dein Ordner „Gesendet“ nicht mit Umleitungen füllt. Die Kopie des Hubs bleibt
standardmäßig 30 Tage in [Abgefangene E-Mails](captured-mail.md) bei **Umgeleitet**.

> [!WARNING]
> Eine Umleitung entfernt die Nachricht aus deinem Postfach. Ist die Zieladresse falsch, liegt die
> Nachricht noch auf deinem Hub: Nutze **Ins Postfach zurücklegen** in der Sendewarteschlange oder
> **Rückgängig** im Aktivitätsprotokoll. Eine Umleitung, die schon zugestellt wurde, lässt sich
> nicht zurückrufen.

### Weiterleiten

Sendet eine Kopie der Nachricht an andere Adressen. Das Original bleibt in deinem Postfach.

| Feld | Bedeutung |
|---|---|
| **Weiterleiten an** | Eine bis fünf Adressen |
| **Hinweis über der weitergeleiteten Nachricht (optional)** | Bis zu 5.000 Zeichen, über der weitergeleiteten Nachricht platziert |
| **Als Anhang weiterleiten** | Das Original als `.eml`-Datei anhängen, statt es zu zitieren |
| **Kopie in „Gesendet“ behalten** | Standardmäßig an. Ausgeschaltet entfernt der Hub die Weiterleitung nach dem Senden aus deinem Ordner „Gesendet“. |

Eine normale Weiterleitung hat den Betreff `Fwd: ` plus den ursprünglichen Betreff (außer er
beginnt schon mit `Fwd:` oder `FW:`), deinen Hinweis, einen Block „---------- Forwarded message
---------“ mit Von, Datum, Betreff, An und Cc, den ursprünglichen Text und HTML und die
ursprünglichen Anhänge. Als Anhang ist der Text dein Hinweis oder „Weitergeleitete Nachricht im
Anhang.“, und das Original hängt vollständig an.

### Automatisch antworten

Antwortet dem Absender mit einem festen Text, zum Beispiel während du abwesend bist.

| Feld | Bedeutung |
|---|---|
| **Antworttext** | Die Antwort, 1 bis 10.000 Zeichen, reiner Text. Es wird keine Signatur hinzugefügt. |
| **Kopie in „Gesendet“ behalten** | Standardmäßig an. Ausgeschaltet entfernt der Hub die Antwort nach dem Senden aus deinem Ordner „Gesendet“. |

Der Editor sagt: „Wird höchstens einmal am Tag an jeden Absender gesendet und nie an Newsletter
oder No-Reply-Adressen.“ Im Einzelnen wird in diesen Fällen keine Antwort gesendet:

| Aktivitätsdetail | Wann |
|---|---|
| Keine automatische Antwort auf E-Mails, die aus diesem Postfach gesendet wurden | Die Nachricht kam aus deinem eigenen Postfach |
| Die Nachricht hat keinen Absender, dem sich antworten lässt | Keine From- oder Reply-To-Adresse |
| Keine automatische Antwort auf automatische E-Mails oder Mailinglisten | `Auto-Submitted` mit einem anderen Wert als `no`, ein beliebiger `List-*`-Header, `Precedence: bulk`, `list` oder `junk`, oder `X-Auto-Response-Suppress` mit der Bitte um keine Antworten |
| Keine automatische Antwort an eine No-Reply-Adresse | Adressen wie `noreply@`, `no-reply@`, `do-not-reply@`, `mailer-daemon@`, `postmaster@`, `bounce@`, `listserv@`, `majordomo@`, `owner-...@`, `...-request@`, `...-bounces@` |
| Schleifenschutz: Der Absender ist dieses Postfach | Die Antwort würde an das Postfach selbst gehen |
| In den letzten 24 Stunden schon an sender@example.com geantwortet | Eine automatische Antwort aus diesem Postfach ging in den letzten 24 Stunden schon an diesen Absender (von einer beliebigen Regel) |
| Keine automatische Antwort auf einen Zustellbericht | Die vollständige Nachricht ist ein Bounce |

Die Antwort geht an das ursprüngliche Reply-To oder, ohne eins, an den Absender. Der Betreff ist
`Re: ` plus der ursprüngliche Betreff; `In-Reply-To` und `References` machen sie zum Teil der
Unterhaltung. Sie trägt außerdem `Auto-Submitted: auto-replied` und `X-Auto-Response-Suppress:
All`, damit andere Autoresponder nicht darauf antworten.

## Risiken auf einen Blick

| Schritt | Was schiefgehen kann | Was dich schützt |
|---|---|---|
| Umleiten | Eine falsche Adresse bekommt deine E-Mails; die Nachricht verlässt dein Postfach | Testmodus für neue Regeln, Prüfung auf eigene Adressen, verschlüsselte Kopie, **Ins Postfach zurücklegen**, **Rückgängig** |
| Weiterleiten | Eine falsche Adresse bekommt eine Kopie; eine Schleife zwischen zwei Postfächern | Testmodus, Schleifenschutz, Tageslimits, Pause bei Versandspitzen |
| Automatisch antworten | Newsletter oder Bots werden beantwortet oder es entsteht eine Schleife mit einem anderen Autoresponder | Keine Antworten auf automatische E-Mails und No-Reply-Adressen, einmal pro Tag je Absender, Schleifenschutz |
| Endgültig löschen, Abfangen | Eine zu breite Regel entfernt E-Mails, die du haben wolltest | Verschlüsselte Kopie auf dem Hub, **Rückgängig**, [Abgefangene E-Mails](captured-mail.md) |
| Webadresse aufrufen | Der Dienst erhält Absender und Betreff | Standardmäßig nur öffentliche Adressen; es wird kein Nachrichtentext gesendet |

Bevor du eine Regel, die E-Mails sendet oder entfernt, auf Live umstellst, lass sie einige Tage im
[Testmodus](test-mode.md) laufen.
