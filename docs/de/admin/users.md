---
description: Leute per Einladung oder über die Kommandozeile zu deinem Hub hinzufügen, Rollen verwalten, Passwörter und die Zwei-Faktor-Authentifizierung zurücksetzen und Konten löschen.
sidebar: Nutzer und Einladungen
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Nutzer und Einladungen

Ein Hub kann mehrere Personen beherbergen. Jede Person hat ihr eigenes Konto mit eigenen Postfächern,
Einstellungen, Geräten und einem eigenen Verschlüsselungsschlüssel. Diese Seite erklärt, wie Leute
ein Konto bekommen, was Admins für sie tun können und was passiert, wenn ein Konto gelöscht wird.

Das erste Konto erstellt der Einrichtungsassistent (siehe [Hub einrichten](../setup.md)). Alles
Weitere passiert im Admin-Bereich der Web-App (**Einstellungen → Admin**) oder mit
`postern-hub admin` auf dem Server.

## Rollen

Es gibt zwei Rollen:

| Rolle | Darf |
|---|---|
| **Mitglied** | Den Hub nutzen: eigene Postfächer hinzufügen, Mails lesen und senden, die eigenen Geräte, Passkeys und die Zwei-Faktor-Authentifizierung verwalten. |
| **Admin** | Alles, was ein Mitglied darf, plus den Admin-Bereich: Hub-Name, wer beitreten darf, Einladungen, Passwörter anderer Personen, Konten deaktivieren, die Anmelde-Clients für Google und Microsoft und die Liste aller Postfächer auf dem Hub mit ihrem Synchronisierungsstatus. |

Admins sehen Adresse, Besitzer und Synchronisierungsstatus jedes Postfachs auf dem Hub, aber nicht
die Mails anderer. Eine „Super-User“-Ansicht auf den Posteingang einer anderen Person gibt es nicht.

Regeln, die den Hub davor schützen, seinen letzten Admin zu verlieren:

- Wer den Einrichtungsassistenten abschließt, ist Admin.
- Das erste Konto, das mit `admin create-user` erstellt wird, ist immer ein Admin, auch ohne
  `--admin`.
- Der letzte aktive Admin kann nicht deaktiviert, herabgestuft oder gelöscht werden, solange andere
  Personen ein Konto haben. Der Hub antwortet „Dies ist der einzige Administrator. Mache zuerst
  einen anderen Nutzer zum Administrator.“
- Im Admin-Bereich kannst du dich nicht selbst deaktivieren oder zurücksetzen: Die Schaltflächen
  erscheinen nur neben anderen Personen.

> [!NOTE]
> Die Rolle eines bestehenden Kontos zu ändern ist im Admin-Bereich und in der CLI noch nicht
> möglich. Die API des Hubs akzeptiert es (`PATCH /api/v1/admin/users/{id}` mit
> `{"role": "admin"}`, siehe [API-Referenz](../reference/api.md)), aber es gibt keine Schaltfläche
> dafür. Um jemanden heute zum Admin zu machen, lade ihn mit der Rolle **Admin** ein oder erstelle
> ihn mit `--admin`.

## Wer beitreten darf: Registrierung

Die Einstellung **Neue Konten** unter **Einstellungen → Admin → Dein Hub** entscheidet, ob
Einladungslinks funktionieren. Sie hat zwei Werte:

| Wert | Angezeigt als | Bedeutung |
|---|---|---|
| `invite` | **Per Einladung** | Standard. Admins erstellen Einladungslinks; jeder Link erstellt ein Konto. Ohne einen kann sich niemand registrieren. |
| `closed` | **Geschlossen** | Niemand kann beitreten. Bestehende Einladungslinks funktionieren nicht mehr („Diese Einladung kann nicht verwendet werden“), bis du zurückschaltest. |

Eine offene Registrierung gibt es nicht: Ein Hub lässt Fremde nie selbstständig Konten erstellen.
Es gibt zwei Wege an der Einstellung vorbei, beide unter deiner Kontrolle als Admin:

- `postern-hub admin create-user` auf dem Server funktioniert in beiden Modi.
- Single Sign-on mit `POSTERN_OIDC_AUTO_REGISTER=true` erstellt in beiden Modi Konten für neue
  Leute aus deinem Identitätsanbieter. Siehe [Anmeldemethoden](sign-in.md#single-sign-on-oidc).

## Jemanden einladen

### Im Admin-Bereich

1. Öffne **Einstellungen → Admin** und klicke unter **Personen** auf **Jemanden einladen**.
2. Fülle optional **E-Mail-Adresse (optional)** aus. Mit einer Adresse kann nur diese Person den
   Link benutzen: Das Konto muss genau mit dieser E-Mail-Adresse erstellt werden. Lass das Feld
   leer für einen Link, den jeder benutzen kann.
3. Wähle die **Rolle**: **Mitglied** oder **Admin**.
4. Klicke auf **Einladungslink erstellen**. Der Dialog zeigt den Link („Schick diesen Link weiter.
   Er funktioniert einmal und läuft in 7 Tagen ab.“). Klicke auf **Link kopieren** und schick ihn
   der Person selbst. Der Hub versendet keine E-Mails.

Der Link sieht aus wie `https://mail.example.com/invite/7RTk4K-6ekKi_orMcTed`. Die Person öffnet
ihn, sieht **Beitreten** gefolgt vom Namen deines Hubs und gibt Name, E-Mail-Adresse und ein
Passwort mit mindestens 10 Zeichen ein. Sie ist sofort angemeldet und landet in der Web-App, wo
sie ihr erstes Postfach hinzufügen kann.

**Offene Einladungen** listet jede unbenutzte Einladung mit ihrer Adresse (oder „Jeder mit dem
Link“), ihrer Rolle und ihrem Ablaufdatum. **Link kopieren** kopiert ihn noch einmal; das
Papierkorb-Symbol widerruft ihn („Der Link funktioniert nicht mehr.“). Benutzte Einladungen
verschwinden aus der Liste.

> [!IMPORTANT]
> Der Link wird aus `POSTERN_PUBLIC_URL` gebaut. Ist die Variable nicht gesetzt, nimmt der Hub die
> Adresse, mit der dein Browser den Admin-Bereich geöffnet hat. Stell sicher, dass die Person
> diese Adresse erreichen kann: Ein Link, der mit `http://localhost:8080` beginnt, funktioniert nur
> auf dem Rechner des Hubs selbst.

### Auf der Kommandozeile

`postern-hub admin invite` erstellt dieselbe Art von Einladung.

| Flag | Standard | Bedeutung |
|---|---|---|
| `--email E` | keiner | Nur diese Adresse kann die Einladung benutzen. |
| `--role member\|admin` | `member` | Die Rolle des neuen Kontos. |

::: os docker
```sh
cd ~/postern
docker compose exec hub postern-hub admin invite --email alex@example.com --role member
```
:::
::: os debian fedora raspi
```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub admin invite --email alex@example.com --role member'
```
:::
::: os windows
In PowerShell als Administrator:

```powershell
& "C:\Program Files\Postern Hub\postern-hub.exe" admin invite --email alex@example.com --role member
```
:::
::: os desktop
Der eingebaute Hub der Desktop-App hat keine Kommandozeile. Nutze **Einstellungen → Admin →
Jemanden einladen** in der App. Bedenke, dass der eingebaute Hub nur auf `127.0.0.1` lauscht und
andere Leute ihn deshalb nicht von ihren Geräten erreichen können: Zieh zuerst auf einen Server um
(siehe [Backups und Wiederherstellung](backups.md#von-der-desktop-app-auf-einen-server-umziehen)).
:::

Die Ausgabe:

```text
✓ Invite created (member, valid until 2026-12-12T15:33Z)
  https://mail.example.com/invite/7RTk4K-6ekKi_orMcTed
```

Ohne `POSTERN_PUBLIC_URL` gibt er `Open <your Hub address>/invite/<code>` aus und eine Erinnerung,
die Variable zu setzen. Anders als der Admin-Bereich lehnt die CLI eine Adresse, die schon ein
Konto hat, nicht ab; eine solche Einladung lässt sich einfach nicht benutzen.

### Regeln für Einladungen

| Regel | Wert |
|---|---|
| Gültigkeit | 7 Tage ab der Erstellung. Unbenutzte abgelaufene Einladungen werden automatisch gelöscht. |
| Verwendungen | Eine. Die zweite Person, die den Link öffnet, bekommt „Diese Einladung ist ungültig, abgelaufen oder schon benutzt“. |
| E-Mail-Bindung | Bei einer Einladung mit E-Mail-Adresse bekommt jede andere Adresse „Diese Einladung gilt für eine andere E-Mail-Adresse“. |
| Registrierung geschlossen | Der Link zeigt „Diese Einladung kann nicht verwendet werden“. |
| Kontotyp | E-Mail-Adresse und Passwort. Zwei-Faktor-Authentifizierung und Passkeys kommen danach unter **Einstellungen → Sicherheit** dazu. |

## Konto auf der Kommandozeile erstellen

`postern-hub admin create-user` erstellt ein Konto direkt, ohne Einladung und ohne den
Einrichtungsassistenten. Es funktioniert bei geschlossener Registrierung und bevor der Hub je in
einem Browser geöffnet wurde.

| Flag | Pflicht | Bedeutung |
|---|---|---|
| `--email E` | ja | Die Anmelde-E-Mail-Adresse. Wird in Kleinbuchstaben gespeichert. Sie muss kein Postfach sein, das du verbindest. |
| `--name N` | ja | Anzeigename, bis zu 100 Zeichen. |
| `--password P` | nein | Mindestens 10 Zeichen. Ohne erzeugt der Hub eins (vier Gruppen aus je fünf Buchstaben und Ziffern) und gibt es aus. |
| `--admin` | nein | Macht das Konto zum Admin. Das erste Konto auf einem Hub ist immer ein Admin. |

::: os docker
```sh
cd ~/postern
docker compose exec hub postern-hub admin create-user --email alex@example.com --name "Alex Smith"
```
:::
::: os debian fedora raspi
```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub admin create-user --email alex@example.com --name "Alex Smith"'
```
:::
::: os windows
In PowerShell als Administrator:

```powershell
& "C:\Program Files\Postern Hub\postern-hub.exe" admin create-user --email alex@example.com --name "Alex Smith"
```
:::
::: os desktop
Nicht verfügbar: Der eingebaute Hub hat keine Kommandozeile. Erstelle das erste Konto im
Einrichtungsbildschirm der App und lade alle anderen unter **Einstellungen → Admin** ein.
:::

```text
✓ Created member alex@example.com (usr_01m93debcyh0ddt55f539tfqzt)
  Password: gEhdF-jKgmT-msm8w-dX5u5
  Ask the user to change it after signing in.
```

Gib das Passwort privat weiter. Die Person ändert es unter **Einstellungen → Konto → Passwort**.

> [!TIP]
> Vermeide `--password` auf gemeinsam genutzten Rechnern: Der Wert landet in deinem Shell-Verlauf
> und ist in der Prozessliste sichtbar, solange der Befehl läuft. Lass den Hub lieber eins erzeugen.

Mögliche Fehler:

| Meldung | Ursache |
|---|---|
| `--email: enter a valid email address` | Die Adresse ist leer oder fehlerhaft. |
| `--name is required` | `--name` fehlt oder ist leer. |
| `--password must be at least 10 characters` | Das Passwort ist zu kurz. |
| `An account with this email address already exists` | Jede E-Mail-Adresse kann ein Konto haben. |

## Konten auflisten

::: os docker
```sh
cd ~/postern
docker compose exec hub postern-hub admin list-users
```
:::
::: os debian fedora raspi
```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub admin list-users'
```
:::
::: os windows
In PowerShell als Administrator:

```powershell
& "C:\Program Files\Postern Hub\postern-hub.exe" admin list-users
```
:::
::: os desktop
Auf der Kommandozeile nicht verfügbar. **Einstellungen → Admin → Personen** listet alle auf.
:::

```text
EMAIL              NAME        ROLE    2FA   STATUS    CREATED     ID
you@example.com    Sam Smith   admin   totp  active    2026-11-02  usr_01m8...
alex@example.com   Alex Smith  member  -     disabled  2026-12-05  usr_01m9...
```

| Spalte | Werte |
|---|---|
| `2FA` | `totp`, wenn die Zwei-Faktor-Authentifizierung an ist, sonst `-`. Passkeys werden hier nicht angezeigt. |
| `STATUS` | `active`, `disabled` (ein Admin hat das Konto deaktiviert) oder `deleting` (von `delete-user` zum Löschen vorgemerkt, siehe unten). |

**Einstellungen → Admin → Personen** zeigt dieselben Leute mit der Anzahl ihrer Postfächer, ob die
Zwei-Faktor-Authentifizierung an ist und wann eines ihrer Geräte zuletzt gesehen wurde.

## Passwort zurücksetzen

Nutze das, wenn jemand sein Passwort vergessen hat. Das alte Passwort funktioniert sofort nicht
mehr, und **alle Geräte dieser Person werden abgemeldet**.

**Im Admin-Bereich:** **Einstellungen → Admin → Personen**, dann **Passwort zurücksetzen …** neben
der Person. Nach deiner Bestätigung zeigt ein Dialog einmalig ein temporäres Passwort („Gib es privat
weiter. Es wird nicht noch einmal angezeigt.“). Die Person meldet sich damit an und legt unter
**Einstellungen → Konto** ein neues fest.

**Auf der Kommandozeile:**

| Flag | Pflicht | Bedeutung |
|---|---|---|
| `--email E` | ja | Das Konto. |
| `--password P` | nein | Das neue Passwort (mindestens 10 Zeichen). Ohne wird ein temporäres erzeugt und ausgegeben. |

::: os docker
```sh
cd ~/postern
docker compose exec hub postern-hub admin reset-password --email alex@example.com
```
:::
::: os debian fedora raspi
```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub admin reset-password --email alex@example.com'
```
:::
::: os windows
In PowerShell als Administrator:

```powershell
& "C:\Program Files\Postern Hub\postern-hub.exe" admin reset-password --email alex@example.com
```
:::
::: os desktop
Auf der Kommandozeile nicht verfügbar. Ein anderer Admin kann **Passwort zurücksetzen …** unter
**Einstellungen → Admin** nutzen. Bist du die einzige Person auf dem eingebauten Hub und hast dein
Passwort vergessen, gibt es kein Zurücksetzen: siehe die [Seite zur Desktop-App](../apps/desktop.md).
:::

```text
✓ Password reset for alex@example.com; all of their devices were signed out.
  Temporary password: Pq7xK-mnRt3-ZbW9c-4hJkd
```

Die CLI ist der Weg zurück, wenn **du** der Admin bist, der das Passwort vergessen hat: Sie braucht
Zugriff auf den Server, kein Konto. Das Zurücksetzen erscheint im Sicherheitslog der Person als
„Passwort geändert“.

## Zwei-Faktor-Authentifizierung für jemanden ausschalten

Hat jemand seine Authenticator-App und seine Wiederherstellungscodes verloren, kann ein Admin die
Zwei-Faktor-Authentifizierung für diese Person ausschalten. Das geht nur auf der Kommandozeile;
im Admin-Bereich gibt es keine Schaltfläche dafür.

::: os docker
```sh
cd ~/postern
docker compose exec hub postern-hub admin disable-2fa --email alex@example.com
```
:::
::: os debian fedora raspi
```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub admin disable-2fa --email alex@example.com'
```
:::
::: os windows
In PowerShell als Administrator:

```powershell
& "C:\Program Files\Postern Hub\postern-hub.exe" admin disable-2fa --email alex@example.com
```
:::
::: os desktop
Nicht verfügbar: Der eingebaute Hub hat keine Kommandozeile.
:::

```text
✓ Two-factor authentication disabled for alex@example.com
```

Das entfernt das Authenticator-Geheimnis und alle Wiederherstellungscodes. Die Geräte der Person
bleiben angemeldet, und ihre Passkeys funktionieren weiter. Sie kann sich nur mit dem Passwort
anmelden und die Zwei-Faktor-Authentifizierung unter **Einstellungen → Sicherheit** neu einrichten.
Vergewissere dich, wer fragt, bevor du das tust: Es entfernt den zweiten Faktor, der das Konto
schützt.

## Konto deaktivieren

**Einstellungen → Admin → Personen → Deaktivieren …** sperrt ein Konto, ohne etwas zu löschen. Die
Person wird überall abgemeldet und kann sich nicht anmelden („Dieses Konto wurde deaktiviert.“),
bis du auf **Aktivieren** klickst. Ihre Postfächer, Mails und Einstellungen bleiben erhalten. Das
Deaktivieren sperrt nur die Anmeldung: Der Hub synchronisiert ihre Postfächer im Hintergrund
weiter. Einen CLI-Befehl dafür gibt es nicht.

## Konto löschen

Beim Löschen eines Kontos werden die Person und alles, was sie auf dem Hub hat, entfernt. Es gibt
zwei Wege:

- Die Person löscht ihr Konto selbst unter **Einstellungen → Konto → Konto löschen …**. Sie muss
  dazu ihr Passwort eingeben.
- Ein Admin führt `postern-hub admin delete-user` aus. Der Admin-Bereich hat keine
  Löschen-Schaltfläche.

| Flag | Bedeutung |
|---|---|
| `--email E` | Das Konto, das gelöscht werden soll (Pflicht). |
| `--yes` | Nicht nachfragen. Ohne fragt der Befehl „Delete … and ALL of their mailboxes, mail and settings? This cannot be undone. [y/N]“, und ohne Terminal bricht er mit „aborted (pass --yes to confirm non-interactively)“ ab. |

::: os docker
```sh
cd ~/postern
docker compose exec hub postern-hub admin delete-user --email alex@example.com
```
:::
::: os debian fedora raspi
```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub admin delete-user --email alex@example.com'
```
:::
::: os windows
In PowerShell als Administrator:

```powershell
& "C:\Program Files\Postern Hub\postern-hub.exe" admin delete-user --email alex@example.com
```
:::
::: os desktop
Auf der Kommandozeile nicht verfügbar. Eine Person kann ihr eigenes Konto unter
**Einstellungen → Konto → Konto löschen …** löschen.
:::

```text
✓ alex@example.com is signed out everywhere and scheduled for deletion.
  The running Hub deletes the account and its data within a minute.
```

Der Befehl meldet die Person sofort ab und markiert das Konto zum Löschen. Der laufende Hub
erledigt den Rest innerhalb einer Minute; ist der Hub gestoppt, geschieht das bei seinem nächsten
Start. `list-users` zeigt das Konto bis dahin als `deleting`.

### Was gelöscht wird

Vom Hub:

- das Konto, seine Geräte und Sitzungen, Passkeys, das Geheimnis der Zwei-Faktor-Authentifizierung
  und die Wiederherstellungscodes, das Sicherheitslog und die Einstellungen;
- jedes Postfach des Kontos mit seiner gespeicherten Anmeldung (Passwort oder OAuth-Token);
- die Kopie ihrer Mails auf dem Hub: Nachrichten, Unterhaltungen, Ordner, der Suchindex, Anhänge
  und die verschlüsselten Dateien in `blobs/`;
- ihre Tags, Spaces, Splits, Vorlagen, Identitäten, Absenderlisten, Regeln und der Regelverlauf,
  Entwürfe und Sendewarteschlangen;
- der eigene Verschlüsselungsschlüssel der Person.

Nicht gelöscht wird:

- **Mail bei den Anbietern.** Postern löscht nie jemandes Gmail-, Outlook- oder IMAP-Mails, wenn
  ein Konto entfällt. Tags, die Postern als IMAP-Keywords (`$MC_...`) gespeichert hat, bleiben auf
  dem Mailserver.
- **Kopien auf Geräten.** Desktop- und Mobil-Apps entfernen ihre lokale Kopie, wenn sie sich das
  nächste Mal verbinden und die Sitzung nicht mehr finden.
- **Backups.** Siehe unten.

> [!WARNING]
> **Gelöschte Konten bleiben in Backups.** Geplante Backups und die Kopien `pre-migrate-*.db`, die
> der Hub vor Upgrades macht, enthalten das Konto, seine Mails und seinen Verschlüsselungsschlüssel
> weiterhin. Wer diese Backups und den Master-Key des Hubs hat, kann sie wiederherstellen. Wenn du
> jemandem die Löschung zusicherst (zum Beispiel nach der DSGVO), lösche auch die Backups oder
> warte ihre Aufbewahrungsfrist ab. Siehe
> [Backups und Wiederherstellung](backups.md#gelöschte-konten-und-die-dsgvo).

## Daten und Schlüssel jeder Person

Jedes Konto bekommt bei der Erstellung einen eigenen zufälligen Datenschlüssel. Dieser Schlüssel
verschlüsselt die gespeicherten Postfach-Anmeldungen der Person, das Geheimnis der
Zwei-Faktor-Authentifizierung, ihre Passkeys und die Dateien in `blobs/` (Nachrichtentexte,
Anhänge, Uploads). Der Datenschlüssel selbst liegt in der Datenbank, verschlüsselt mit dem
Master-Key des Hubs (`hub.key`).

Was das in der Praxis heißt:

- Die Daten einer Person lassen sich nicht mit dem Schlüssel einer anderen entschlüsseln.
- Mit dem Löschen eines Kontos wird sein Schlüssel gelöscht, sodass jede übrig gebliebene
  verschlüsselte Datei dieser Person ab dann unlesbar ist.
- Alle hängen an der einen Master-Key-Datei. Geht sie verloren, kann niemandes Daten mehr gelesen
  werden. Sichere sie (siehe [Backups und Wiederherstellung](backups.md)).
- Die eigenen Exporte der Leute: **Einstellungen → Konto → Deine Daten → Herunterladen** gibt jeder
  Person eine JSON-Datei mit ihrem Profil, ihren Geräten, Passkey-Namen, dem Sicherheitslog, den
  Einstellungen, Postfächern (ohne Passwörter oder Tokens), Tags, Spaces, Regeln, Vorlagen und
  Entwürfen. Die Mails selbst enthält sie nicht.

Mehr zur Verschlüsselung: [Verschlüsselung](../security/encryption.md).
