---
description: Importiere deine MailManager-Regeln mit postern-hub import-mailmanager in Postern, für Docker, systemd und den eingebauten Hub der Desktop-App, und was dabei übernommen wird und was nicht.
sidebar: Import aus MailManager
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Import aus MailManager

Hast du MailManager benutzt, kann der Hub dessen Regeln übernehmen. Diese Seite erklärt, was der
Import tut, wie du ihn für deine Installationsmethode ausführst, wie du seinen Bericht liest und
wie du umstellst, ohne etwas doppelt zu senden.

## Was der Import macht

`postern-hub import-mailmanager` liest die Datenbankdatei von MailManager und legt aus deren Regeln
Postern-Regeln an. Die Datenbank von MailManager wird nur lesend geöffnet und nie verändert.

- **Postfächer werden über die Adresse zugeordnet.** Jedes MailManager-Postfach wird dem
  Postern-Postfach mit derselben E-Mail-Adresse zugeordnet, für den Postern-Nutzer, für den du
  importierst. Füge deine Postfächer zu Postern hinzu, bevor du importierst. Regeln von Postfächern,
  die Postern nicht hat, werden übersprungen.
- **Jede importierte Regel ist im Testmodus**, auch Regeln, die in MailManager live waren. Diese
  bekommen den Hinweis „Live in MailManager; im Testmodus importiert“. Ob eine Regel ein- oder
  ausgeschaltet ist, bleibt erhalten.
- **Ein erneuter Lauf ist sicher.** Jede importierte Regel bekommt eine ID, die aus der
  MailManager-Regel abgeleitet wird. Ein zweiter Lauf meldet früher importierte Regeln deshalb als
  „Schon früher importiert (bleibt, wie sie ist)“ und fasst sie nicht an, auch wenn du sie in
  Postern geändert hast. Nur neue Regeln werden hinzugefügt.
- Bedingungen, Ausnahmen und die Abgleich-Einstellung werden übernommen. Regeln werden in der
  Reihenfolge von MailManager importiert. Eine Regel ohne Bedingungen bekommt „Header From
  existiert“, was auf jede Nachricht zutrifft, mit einem Hinweis im Bericht.
- Eine MailManager-Regel für alle Konten, die in einen Ordner verschiebt oder kopiert, wird zu einer
  Postern-Regel pro Postfach, weil ein Ordner zu einem Postfach gehört. Postfächer ohne diesen
  Ordner werden mit „Not for ...“ vermerkt.

### Wie Aktionen zugeordnet werden

| MailManager-Aktion | Postern-Schritt |
|---|---|
| Redirect, Forward, Reply | **Umleiten**, **Weiterleiten**, **Automatisch antworten** |
| Capture, Delete | **Abfangen**, **Löschen** |
| Mark as read, Mark as unread | **Als gelesen markieren**, **Als ungelesen markieren** |
| Flag, Unflag | **Mit Stern markieren**, **Stern entfernen** |
| Notify | **Benachrichtigung senden** mit angehaktem **Auch an deine Warnkanäle senden** |
| Webhook | **Webadresse aufrufen** |
| Move | **In Ordner verschieben** |
| Copy | **In Ordner kopieren** |

Der Ordner einer Verschiebung oder Kopie wird im Postern-Postfach über seine ID beim Anbieter, seinen
Pfad, den Pfad mit `.` als `/` gelesen (ohne Beachtung der Groß- und Kleinschreibung) oder seinen
bloßen Namen gesucht.

### Was übersprungen wird

| Grund im Bericht | Was du tun kannst |
|---|---|
| it runs a script; Postern does not run scripts (use a webhook instead) | Baue sie mit **Webadresse aufrufen** und einem kleinen Empfänger nach. Siehe [Webhooks](webhooks.md). |
| no Postern mailbox with this address | Füge das Postfach in Postern hinzu und führe den Import erneut aus. |
| folder "Clients/Acme" is not in the mailbox | Lege den Ordner bei deinem Anbieter an, warte, bis Postern ihn synchronisiert hat, und führe den Import erneut aus. |
| Postern can't use it as it is: ... | Meist ein Muster, das die Mustersyntax von Postern nicht unterstützt, etwa ein Look-ahead. Erstelle die Regel von Hand neu. Siehe [Muster](conditions.md#muster). |
| an unknown action, a deleted account, or a definition that cannot be read | Erstelle die Regel von Hand neu. |

### Was nicht importiert wird

Der Bericht endet mit dieser Liste:

- **Abgefangene E-Mails.** MailManager verschlüsselt sie mit einem eigenen Schlüssel. Lade zuerst
  in MailManager herunter, was du brauchst.
- **Warnkanäle.** Richte sie unter **Einstellungen → Benachrichtigungen** neu ein. Siehe
  [Warnungen](alerts.md).
- **Das Aktivitätsprotokoll** und **die Nutzer von MailManager**.

## Bevor du anfängst

- Postern hat den Nutzer, für den du importierst, und dieser Nutzer hat alle Postfächer
  hinzugefügt, deren Regeln du haben willst.
- Stoppe MailManager oder zumindest seine Regelverarbeitung, damit seine Datenbankdatei vollständig
  und unverändert bleibt, während du sie kopierst. Kopiere die Datenbankdatei (hier
  `mailmanager.db` genannt) auf den Rechner, auf dem der Hub läuft.
- Der Hub muss während des Imports gestoppt sein. Ein laufender Hub hält sein Datenverzeichnis
  belegt, und der Import bricht mit „the data directory is in use by a running Hub: stop the Hub,
  run the import, then start the Hub again“ ab.
- Hat der Hub mehrere Nutzer, brauchst du `--user you@example.com`. Bei einem Nutzer wird er
  automatisch gewählt.

Der Befehl:

```text
postern-hub import-mailmanager <mailmanager.db> [--user <email>] [--dry-run]
```

`--dry-run` meldet nur, was importiert würde, und verändert nichts. Führe es immer zuerst aus.

## Import ausführen

::: os docker
Der Container sieht keine Dateien auf dem Host. Kopiere die Datenbank deshalb in das Datenvolumen,
führe den Import in einem einmaligen Container aus, während der Hub gestoppt ist, und entferne
danach die Kopie.

1. Stoppe den Hub und kopiere die Datei ins Volumen. `docker compose cp` legt die Kopie als root
   an, mache sie also zuerst lesbar:

   ```sh
   cd ~/postern
   docker compose stop hub
   chmod 644 mailmanager.db
   docker compose cp mailmanager.db hub:/data/mailmanager.db
   ```

2. Führe einen Probelauf aus und lies den Bericht:

   ```sh
   docker compose run --rm hub import-mailmanager /data/mailmanager.db --dry-run
   ```

   Füge `--user you@example.com` hinzu, wenn der Hub mehrere Nutzer hat.

3. Führe den Import aus:

   ```sh
   docker compose run --rm hub import-mailmanager /data/mailmanager.db
   ```

4. Entferne die Kopie und starte den Hub:

   ```sh
   docker compose run --rm --entrypoint rm hub /data/mailmanager.db
   docker compose start hub
   ```

> **Prüfen:** Der Bericht endet mit einer Zeile wie „12 imported, 0 already there, 2 skipped.“, und
> **Einstellungen → Regeln** listet die importierten Regeln mit dem Label **Test** auf.

> **Wenn es nicht geklappt hat:** „does not look like a MailManager database (no rules and accounts
> tables)“ heißt, dass die Datei nicht die Datenbank von MailManager ist oder die Kopie
> unvollständig. „the data directory is in use by a running Hub“ heißt, dass der Hub noch läuft:
> Prüfe das mit `docker compose ps`. Schlägt `docker compose cp` fehl, weil der Container nicht
> existiert, starte den Hub einmal mit `docker compose up -d` und beginne dann wieder bei Schritt 1.
:::
::: os debian fedora raspi
Der Hub läuft als Nutzer `postern`, der die Datei lesen können muss.

1. Stoppe den Hub und lege die Datei dorthin, wo der Nutzer `postern` sie lesen kann:

   ```sh
   sudo systemctl stop postern-hub
   sudo install -o postern -g postern -m 0600 mailmanager.db /var/lib/postern/mailmanager.db
   ```

2. Führe einen Probelauf aus und lies den Bericht:

   ```sh
   sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub import-mailmanager /var/lib/postern/mailmanager.db --dry-run'
   ```

   Füge `--user you@example.com` vor dem schließenden Anführungszeichen hinzu, wenn der Hub mehrere
   Nutzer hat.

3. Führe den Import aus:

   ```sh
   sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub import-mailmanager /var/lib/postern/mailmanager.db'
   ```

4. Entferne die Kopie und starte den Hub:

   ```sh
   sudo rm /var/lib/postern/mailmanager.db
   sudo systemctl start postern-hub
   ```

> **Prüfen:** Der Bericht endet mit einer Zeile wie „12 imported, 0 already there, 2 skipped.“, und
> **Einstellungen → Regeln** listet die importierten Regeln mit dem Label **Test** auf.

> **Wenn es nicht geklappt hat:** „does not look like a MailManager database (no rules and accounts
> tables)“ heißt, dass die Datei nicht die Datenbank von MailManager ist. „the data directory is in
> use by a running Hub“ heißt, dass der Hub noch läuft: Prüfe das mit
> `systemctl status postern-hub`. Ein „permission denied“ heißt, dass der Nutzer `postern` die Datei
> nicht lesen kann: Wiederhole Schritt 1.
:::
::: os windows
Führe das in PowerShell als Administrator aus, im Ordner, der `mailmanager.db` enthält. Die Kopie
kommt in den Datenordner, wo das Konto des Hubs sie lesen kann.

1. Stoppe den Hub und kopiere die Datei in den Datenordner:

   ```powershell
   Stop-Service PosternHub
   Copy-Item mailmanager.db C:\ProgramData\Postern\Hub\data\mailmanager.db
   ```

2. Führe einen Probelauf aus und lies den Bericht:

   ```powershell
   & "C:\Program Files\Postern Hub\postern-hub.exe" import-mailmanager C:\ProgramData\Postern\Hub\data\mailmanager.db --dry-run
   ```

   Füge `--user you@example.com` hinzu, wenn der Hub mehrere Nutzer hat.

3. Führe den Import aus:

   ```powershell
   & "C:\Program Files\Postern Hub\postern-hub.exe" import-mailmanager C:\ProgramData\Postern\Hub\data\mailmanager.db
   ```

4. Entferne die Kopie und starte den Hub:

   ```powershell
   Remove-Item C:\ProgramData\Postern\Hub\data\mailmanager.db
   Start-Service PosternHub
   ```

> **Prüfen:** Der Bericht endet mit einer Zeile wie „12 imported, 0 already there, 2 skipped.“, und
> **Einstellungen → Regeln** listet die importierten Regeln mit dem Label **Test** auf.

> **Wenn es nicht geklappt hat:** „does not look like a MailManager database (no rules and accounts
> tables)“ heißt, dass die Datei nicht die Datenbank von MailManager ist. „the data directory is in
> use by a running Hub“ heißt, dass der Hub noch läuft: Prüfe das mit `Get-Service PosternHub` und
> stoppe ihn.
:::
::: os desktop
Die Desktop-App hat keinen Menüpunkt für den Import, aber du kannst das Programm des eingebauten
Hubs von einem Terminal aus starten, während die App geschlossen ist. Das funktioniert nur, wenn
deine Version der App den eingebauten Hub enthält.

1. Beende die App vollständig. Beim Beenden stoppt der eingebaute Hub.
2. Führe unter macOS einen Probelauf aus (die Pfade unten sind die Standardorte für Installation
   und Daten):

   ```sh
   "/Applications/Postern.app/Contents/Resources/hub/hub" import-mailmanager \
     --data-dir "$HOME/Library/Application Support/Postern/hub-data" \
     --key-file "$HOME/Library/Application Support/Postern/hub-key/hub.key" \
     ~/mailmanager.db --dry-run
   ```

3. Führe denselben Befehl ohne `--dry-run` aus.
4. Starte die App wieder.

Unter Windows und Linux heißt das Programm `hub.exe` oder `hub` und liegt im Ordner
`resources/hub` der installierten App. Verwende statt des macOS-Ordners den Datenordner
`%APPDATA%\Postern` oder `~/.config/Postern`, mit `hub-data` und `hub-key/hub.key` darin.

> **Prüfen:** Der Bericht endet mit einer Zeile wie „12 imported, 0 already there, 2 skipped.“, und
> **Einstellungen → Regeln** in der App listet die importierten Regeln mit dem Label **Test** auf.

> **Wenn es nicht geklappt hat:** „the data directory is in use by a running Hub“ heißt, dass die
> App noch läuft: Beende sie vollständig. Existiert die Programmdatei nicht, hat deine Version
> keinen eingebauten Hub; führe den Import auf einem Hub aus, der mit einer der anderen Methoden
> installiert wurde.
:::

## Den Bericht lesen

Ein Probelauf gibt etwa Folgendes aus:

```text
Importing MailManager rules from /data/mailmanager.db for you@example.com
Dry run: nothing was changed.

Mailboxes:
  you@example.com → Postern mailbox mbx_01jf7a2b3c4d5e6f7g8h9j0k1m
  old@example.org → no Postern mailbox with this address (its rules are skipped)

Would be imported (in Test mode):
  + "Invoices to accounting" [you@example.com] → rul_01jf8k2m3n4p5q6r7s8t9v0w1x
      Live in MailManager; imported in Test mode
  + "Newsletters" [you@example.com] → rul_01jf8k2m3n4p5q6r7s8t9v0w2y

Skipped:
  - "Run backup script" [you@example.com]: it runs a script; Postern does not run scripts (use a webhook instead)

Not imported: captured mail (MailManager encrypts it with its own key; download it there first if you need it),
alert channels (set them up in Settings → Notifications), the activity log and MailManager users.

2 would be imported, 0 already there, 1 skipped.
The rules are in Test mode: they only record what they would do (Settings → Rules → Activity).
Compare with MailManager for a few days, then switch them to Live and stop MailManager's rules.
Never let both enforce the same redirect.
```

`+`-Zeilen sind Regeln, die angelegt werden (oder würden), mit Hinweisen darunter. `-`-Zeilen sind
übersprungene Regeln mit dem Grund. Das Aktivitätsprotokoll, das der Bericht erwähnt, findest du
unter **Einstellungen → Regelaktivität**.

| Fehler | Bedeutung |
|---|---|
| no Postern user you@example.com | `--user` nennt eine Adresse, die auf diesem Hub kein Postern-Konto hat. |
| this Hub has no users yet | Erstelle zuerst dein Konto. |
| this Hub has several users (...): choose one with --user | Füge `--user` mit einer der aufgelisteten Adressen hinzu. |
| --user needs an email address | `--user` war das letzte Argument. |

## Umstellen

1. Lass MailManager laufen und die importierten Regeln einige Tage im Testmodus.
2. Vergleiche **Einstellungen → Regelaktivität** in Postern mit dem Protokoll von MailManager. Jede
   Nachricht, auf die MailManager reagiert hat, sollte in Postern einen Eintrag **Simuliert** mit
   denselben Schritten haben.
3. Stimmen sie überein, gehst du Regel für Regel vor: Stelle sie in Postern auf **Live** und
   schalte sie gleichzeitig in MailManager aus.

> [!WARNING]
> Lass eine Regel nie in MailManager und Postern gleichzeitig live sein. Beide würden umleiten,
> weiterleiten oder antworten, und der Empfänger bekäme jede Nachricht doppelt. Eine Umleitung in
> beiden könnte die Nachricht außerdem löschen, bevor die andere ihre Kopie aufbewahrt hat.

Was du prüfen solltest, bevor du eine Regel auf Live umstellst, steht unter
[Testmodus](test-mode.md).
