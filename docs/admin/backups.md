---
description: What to back up on a Postern Hub, how scheduled and manual backups work, how to restore (also onto a new machine or from the desktop app to a server), off-site copies and what backups mean for deleted accounts.
sidebar: Backups and restore
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Backups and restore

A Hub keeps everything in two places: the **data directory** and the **master key file**. This
page shows how to back up both, how the Hub's automatic backups work, and how to restore them,
on the same machine or a new one.

Your mail itself lives at your providers (Gmail, Outlook, your IMAP server). A Hub backup
protects what only the Hub knows: accounts, mailbox sign-ins, settings, tags, Spaces, rules and
their history, drafts, the send queue, and the Hub's copy of mail. A Hub restored without its
mail copy downloads the mail again from the providers.

## What to back up

| | Data directory | Master key |
|---|---|---|
| Docker Compose | volume `postern_postern-data`, `/data` in the container | volume `postern_postern-key`, `/key/hub.key` in the container |
| Debian, Fedora, Raspberry Pi OS | `/var/lib/postern` | `/var/lib/postern-key/hub.key` |
| Windows (service) | `C:\ProgramData\Postern\Hub\data` | `C:\ProgramData\Postern\Hub\key\hub.key` |
| Desktop app (built-in Hub) | `hub-data/` in the app's data folder | `hub-key/hub.key` in the app's data folder |

The app's data folder is `~/Library/Application Support/Postern` on macOS, `%APPDATA%\Postern`
on Windows and `~/.config/Postern` on Linux.

> [!IMPORTANT]
> **Back up both, and keep them apart.** Everything sensitive in the data directory is encrypted
> with keys that the master key unlocks. A backup without the key cannot be read by a thief, and
> it cannot be read by you either. The Hub's backups never include the key file: copy it once,
> to a different place (a password manager works well), and again after every `rotate-key`.

## What a backup contains

The Hub writes each backup as a folder named after the time it was made (UTC):

```text
backups/
  backup-20261205-033000/
    hub.db          consistent copy of the accounts database
    mail.db         consistent copy of the mail index, still encrypted
    blobs/          encrypted message bodies, attachments and uploads
    manifest.json   format, Hub version, creation time, applied migrations, file counts
  pre-migrate-20261201-101500.db
```

The database copy is taken with SQLite's `VACUUM INTO` while the Hub runs, so it is consistent
without stopping anything. Files in `blobs/` are hard-linked when the backup folder is on the same
file system as the data directory: they take no extra space, and seven backups do not use seven
times the disk. Blob files are never changed in place, so a hard link is a real copy of the
content as it was. On another file system they are copied.

## Scheduled backups

The Hub makes a backup on its own every 24 hours, and the first one 5 minutes after its first
start. It keeps the newest 7 and deletes older `backup-*` folders.

| Variable | Default | Meaning |
|---|---|---|
| `POSTERN_BACKUP_INTERVAL` | `24h` | Time between backups, in Go duration syntax (`12h`, `168h`). `0` turns scheduled backups off. |
| `POSTERN_BACKUP_KEEP` | `7` | How many `backup-*` folders to keep. At least 1. |
| `POSTERN_BACKUP_DIR` | `<data-dir>/backups` | Where backups and `pre-migrate-*.db` copies go. |

After a restart the schedule continues from the newest backup in the folder. A failed backup
is logged as `scheduled backup failed`, and the admin panel warns when the newest backup is
older than twice the interval plus an hour.

To change these:

::: os docker
Add the variables to `~/postern/compose.override.yaml`. To keep backups outside the volume,
mount a host folder owned by the container's user (uid 10001):

```yaml
services:
  hub:
    environment:
      POSTERN_BACKUP_INTERVAL: 12h
      POSTERN_BACKUP_KEEP: "14"
      POSTERN_BACKUP_DIR: /backups
    volumes:
      - /srv/postern-backups:/backups
```

```sh
sudo install -d -o 10001 -g 10001 -m 0700 /srv/postern-backups
cd ~/postern
docker compose up -d
```

Blobs are copied, not hard-linked, into a folder on another file system, so each backup then
takes the full size of the mail store.
:::
::: os debian fedora raspi
Add the variables to `/etc/postern/hub.env`:

```ini
POSTERN_BACKUP_INTERVAL=12h
POSTERN_BACKUP_KEEP=14
POSTERN_BACKUP_DIR=/srv/postern-backups
```

The service may only write to its own folders. For a backup folder elsewhere, create it and allow
it in a drop-in (`sudo systemctl edit postern-hub`):

```sh
sudo install -d -o postern -g postern -m 0700 /srv/postern-backups
sudo systemctl edit postern-hub
```

```ini
[Service]
ReadWritePaths=/srv/postern-backups
```

```sh
sudo systemctl restart postern-hub
```

Blobs are copied, not hard-linked, into a folder on another file system.
:::
::: os windows
Add the variables to `C:\ProgramData\Postern\Hub\hub.env`:

```ini
POSTERN_BACKUP_INTERVAL=12h
POSTERN_BACKUP_KEEP=14
POSTERN_BACKUP_DIR=D:\PosternBackups
```

The Hub's account (`NT SERVICE\PosternHub`) can only write where an access list lets it. For a
backup folder elsewhere, create it and give it the same access list as the data folder, in PowerShell as
administrator:

```powershell
New-Item -ItemType Directory D:\PosternBackups
icacls D:\PosternBackups /inheritance:r /grant:r "*S-1-5-18:(OI)(CI)F" "*S-1-5-32-544:(OI)(CI)F" "NT SERVICE\PosternHub:(OI)(CI)M"
Restart-Service PosternHub
```

Blobs are copied, not hard-linked, into a folder on another drive.
:::
::: os desktop
The built-in Hub uses the defaults: a backup every 24 hours in `hub-data/backups/`, the newest 7
kept. They are only made while the app is open. They cannot be changed from the app. Your
computer's own backup (Time Machine, Windows File History) picks the folder up together with the
rest of the app's data folder, including `hub-key/hub.key`: see the note about keeping them apart
above.
:::

## Copies before an upgrade

Before the Hub changes its database schema (on the first start after an upgrade), it writes
`pre-migrate-<time>.db` into the backup directory. This is a copy of the database only, without
`blobs/`, and it is **never deleted automatically**. Remove old ones yourself once the new
version runs well. They are what you restore when an upgrade goes wrong (see
[Upgrades](upgrades.md#going-back)).

## Make a backup now

`postern-hub backup` writes a backup at once. It works while the Hub runs.

| Flag | Meaning |
|---|---|
| none | Write into `POSTERN_BACKUP_DIR` and delete the oldest so that `POSTERN_BACKUP_KEEP` remain. |
| `--out DIR` | Write into `DIR` instead (created if missing). Nothing is deleted. |

::: os docker
```sh
cd ~/postern
docker compose exec hub postern-hub backup --out /data/backups/manual
```
:::
::: os debian fedora raspi
```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub backup --out /var/lib/postern/backups/manual'
```
:::
::: os windows
In PowerShell as administrator:

```powershell
& "C:\Program Files\Postern Hub\postern-hub.exe" backup --out C:\ProgramData\Postern\Hub\data\backups\manual
```
:::
::: os desktop
The desktop app has no command for this. Use the newest folder in `hub-data/backups/`, or quit
the app and copy `hub-data/` as a whole.
:::

```text
✓ Backup written to /var/lib/postern/backups/manual/backup-20261205-153356 (957.0 KiB)
! The master key file /var/lib/postern-key/hub.key is NOT included. Back it up separately: without it the backup cannot be decrypted.
```

## Copy the key and a backup off the machine

First the key (once, and after every key rotation):

::: os docker
```sh
cd ~/postern
docker compose cp hub:/key/hub.key ./hub.key
chmod 600 hub.key
```

The copy in `~/postern/hub.key` belongs to you. Move it to your password manager or another
safe place, then delete it here.
:::
::: os debian fedora raspi
```sh
sudo install -m 0600 -o "$USER" /var/lib/postern-key/hub.key ~/hub.key
```

Move `~/hub.key` to your password manager or another safe place, then delete it here.
:::
::: os windows
In PowerShell as administrator:

```powershell
Copy-Item C:\ProgramData\Postern\Hub\key\hub.key $HOME\Desktop\hub.key
```

Move the copy on your desktop to your password manager or another safe place, then delete it
from the desktop.
:::
::: os desktop
Copy `hub-key/hub.key` from the app's data folder, for example on macOS:

```sh
cp ~/Library/Application\ Support/Postern/hub-key/hub.key ~/Desktop/postern-hub.key
```

Store the copy somewhere safe, away from your other backups.
:::

Then a backup folder:

::: os docker
```sh
cd ~/postern
docker compose exec hub ls /data/backups
docker compose cp hub:/data/backups/backup-20261205-033000 ./
```
:::
::: os debian fedora raspi
```sh
sudo ls /var/lib/postern/backups
sudo cp -a /var/lib/postern/backups/backup-20261205-033000 ~/
sudo chown -R "$USER": ~/backup-20261205-033000
```
:::
::: os windows
In PowerShell as administrator:

```powershell
Get-ChildItem C:\ProgramData\Postern\Hub\data\backups
Copy-Item -Recurse C:\ProgramData\Postern\Hub\data\backups\backup-20261205-033000 $HOME\Desktop\
```
:::
::: os desktop
The folders are in `hub-data/backups/` in the app's data folder. Copy one with your file manager.
:::

### Off-site copies

Copy the backup directory to another machine regularly. Two examples, run as root on the Hub's
machine. With **restic** to a NAS over SFTP:

::: os docker
```sh
sudo restic -r sftp:backup@nas.example.com:/srv/restic/postern init
sudo restic -r sftp:backup@nas.example.com:/srv/restic/postern backup /var/lib/docker/volumes/postern_postern-data/_data/backups
```

`/var/lib/docker/volumes/...` is where Docker keeps named volumes by default
(`docker volume inspect postern_postern-data` shows the path on your machine).
:::
::: os debian fedora raspi
```sh
sudo restic -r sftp:backup@nas.example.com:/srv/restic/postern init
sudo restic -r sftp:backup@nas.example.com:/srv/restic/postern backup /var/lib/postern/backups
```
:::
::: os windows
In PowerShell as administrator, with [restic for Windows](https://restic.net):

```powershell
restic -r sftp:backup@nas.example.com:/srv/restic/postern init
restic -r sftp:backup@nas.example.com:/srv/restic/postern backup C:\ProgramData\Postern\Hub\data\backups
```
:::
::: os desktop
Use your computer's backup tool for the app's data folder. If you want the Hub's backups on a
NAS, copy `hub-data/backups/` there with the tool you already use.
:::

Or with **rsync**. Use `-H` so the hard-linked blobs are copied once, not once per backup:

::: os docker
```sh
sudo rsync -aH --delete /var/lib/docker/volumes/postern_postern-data/_data/backups/ backup@nas.example.com:/srv/postern-backups/
```
:::
::: os debian fedora raspi
```sh
sudo rsync -aH --delete /var/lib/postern/backups/ backup@nas.example.com:/srv/postern-backups/
```
:::
::: os windows
rsync is not part of Windows. Copy to a network share with `robocopy` instead, in PowerShell as
administrator:

```powershell
robocopy C:\ProgramData\Postern\Hub\data\backups \\nas.example.com\postern-backups /MIR
```

robocopy doesn't keep hard links, so each backup takes the full size of the mail store on the
share. Run it daily from Task Scheduler, some time after the Hub's own backup.
:::
::: os desktop
Not needed for most people: see above.
:::

Run it from a daily cron job or systemd timer, some time after the Hub's own backup. Keep the
key out of that destination, or the off-site copy alone is enough to read everything.

## Restore

Restoring replaces the Hub's database and `blobs/` with those of a backup. The Hub must be
stopped. The command checks the backup's database first (`backup database is damaged` if not),
then moves the current database and blobs to `<data-dir>/pre-restore-<time>/` instead of deleting
them. Remove that folder yourself once everything works.

| Flag | Meaning |
|---|---|
| `--from PATH` | A backup folder (`backup-...`), any folder with a `hub.db` and optionally `blobs/`, or a single `.db` file such as `pre-migrate-....db`. A single file restores only the database and leaves the current `blobs/` in place. |
| `--yes` | Do not ask. Without it the command asks "Replace the Hub data in ... with ...? [y/N]" and stops without a terminal. |

The key file is not touched: the key in place must be the one that belongs to the backup.

::: os docker
```sh
cd ~/postern
docker compose stop hub
docker compose run --rm hub restore --from /data/backups/backup-20261205-033000
docker compose start hub
```

`docker compose run` starts a one-off container with the same volumes. The image's entry point
is `postern-hub`, so `restore ...` are its arguments.
:::
::: os debian fedora raspi
```sh
sudo systemctl stop postern-hub
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub restore --from /var/lib/postern/backups/backup-20261205-033000'
sudo systemctl start postern-hub
```
:::
::: os windows
In PowerShell as administrator:

```powershell
Stop-Service PosternHub
& "C:\Program Files\Postern Hub\postern-hub.exe" restore --from C:\ProgramData\Postern\Hub\data\backups\backup-20261205-033000
Start-Service PosternHub
```
:::
::: os desktop
There is no restore command in the app. Do by hand what `restore` does:

1. Quit Postern completely (on macOS **Postern → Quit Postern**; on Windows and Linux also from
   the tray icon). The built-in Hub stops with it.
2. In the app's data folder, open `hub-data/`. Make a folder `pre-restore` and move `hub.db`,
   `mail.db`, the files next to them that end in `-wal` or `-shm` (if present) and `blobs` into it.
3. Copy `hub.db`, `mail.db` (backups from older Hubs have none) and the `blobs` folder
   from the backup folder (for example `backups/backup-20261205-033000/`) into `hub-data/`.
4. Start Postern.

On macOS or Linux:

```sh
cd ~/Library/Application\ Support/Postern/hub-data
mkdir pre-restore
mv hub.db* mail.db* blobs pre-restore/
cp backups/backup-20261205-033000/*.db .
cp -R backups/backup-20261205-033000/blobs .
```

On Linux the folder is `~/.config/Postern/hub-data`.
:::

```text
✓ Restored /data/backups/backup-20261205-033000
  The previous database and blobs were kept in /data/pre-restore-20261205-154210
  Make sure /key/hub.key is the key file that belongs to this backup.
```

> **Check:** run `postern-hub doctor` ([Doctor](doctor.md)). The **Master key** line must say
> `matches the database`. Then sign in.

> **If it did not work:** "the data directory is in use by a running Hub: stop the Hub before
> restoring" means the Hub still runs. "does not look like a backup (no hub.db)" means `--from`
> points at the wrong folder. If `doctor` says "does not match this database (cannot decrypt
> ...): wrong key file?", put the right key in place: a backup made before a `rotate-key` needs
> the old key (`hub.key.bak` next to the current one).

After a restore, everything since the backup is gone from the Hub: accounts, devices, settings
and rules changed since then. Devices that signed in after the backup have to sign in again. Mail
catches up from the providers on its own.

## Restore onto a new machine

1. Install the Hub on the new machine as in [Set up your Hub](../setup.md), but **do not open the
   setup wizard**.
2. Copy the key file and a backup folder to the new machine (for example with `scp`).
3. Put both in place and restore:

::: os docker
Start once so Compose creates the volumes, then stop the Hub and copy the key and the backup into
the volumes with a one-off container of the same image (run in the folder that holds `hub.key` and
the backup folder):

```sh
cd ~/postern
docker compose up -d
docker compose stop hub
cd ~
docker run --rm --user 0 --entrypoint sh -v postern_postern-key:/key -v "$PWD":/src:ro ghcr.io/theoriuhd/postern-hub -c 'cp /src/hub.key /key/hub.key && chown 10001:10001 /key/hub.key && chmod 600 /key/hub.key'
docker run --rm --user 0 --entrypoint sh -v postern_postern-data:/data -v "$PWD":/src:ro ghcr.io/theoriuhd/postern-hub -c 'mkdir -p /data/backups && cp -a /src/backup-20261205-033000 /data/backups/ && chown -R 10001:10001 /data/backups'
cd ~/postern
docker compose run --rm hub restore --from /data/backups/backup-20261205-033000 --yes
docker compose start hub
```

The first start created a new, empty database and a new key; the steps above replace both.
:::
::: os debian fedora raspi
```sh
sudo systemctl stop postern-hub
sudo install -d -o postern -g postern -m 0700 /var/lib/postern /var/lib/postern-key /var/lib/postern/backups
sudo install -o postern -g postern -m 0600 ~/hub.key /var/lib/postern-key/hub.key
sudo cp -a ~/backup-20261205-033000 /var/lib/postern/backups/
sudo chown -R postern:postern /var/lib/postern/backups
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub restore --from /var/lib/postern/backups/backup-20261205-033000 --yes'
sudo systemctl start postern-hub
```
:::
::: os windows
Install with the [Windows installer](../setup-windows.md), then in PowerShell as administrator,
in the folder that holds `hub.key` and the backup folder:

```powershell
Stop-Service PosternHub
Copy-Item .\hub.key C:\ProgramData\Postern\Hub\key\hub.key -Force
Copy-Item -Recurse .\backup-20261205-033000 C:\ProgramData\Postern\Hub\data\backups\
& "C:\Program Files\Postern Hub\postern-hub.exe" restore --from C:\ProgramData\Postern\Hub\data\backups\backup-20261205-033000 --yes
Start-Service PosternHub
```

The installer started the Hub once, which created a new, empty database and a new key; the steps
above replace both.
:::
::: os desktop
To move the built-in Hub to another computer, install Postern there, start it once with **Run a
Hub on this computer** without setting it up, quit it, copy `hub-key/hub.key` over the new one
and restore as shown above.
:::

4. Set the same `POSTERN_PUBLIC_URL` as before and point your DNS, proxy or Tailscale name at the
   new machine. If the address stays the same, devices reconnect on their own and passkeys keep
   working. If it changes, everyone signs in at the new address and adds new passkeys.

## Move from the desktop app to a server

The desktop app's built-in Hub is fine for trying Postern on one computer. To use your phone too,
move it to a server:

1. Set up the server as in [Set up your Hub](../setup.md), without opening the setup wizard.
2. On the computer, take the newest folder in `hub-data/backups/` (check its date; anything changed
   after it stays behind) and `hub-key/hub.key` from the app's data folder.
3. Copy both to the server and follow [Restore onto a new machine](#restore-onto-a-new-machine).
4. In the desktop app, connect to the server's address instead of the built-in Hub and sign in
   with your usual email and password. Passkeys made for `localhost` do not work on the server:
   add new ones there.

## Test a restore

A backup you have never restored is a hope, not a backup. You can test one without touching the
running Hub, by restoring into a separate folder and pointing `doctor` at it:

::: os docker
```sh
cd ~/postern
docker compose exec hub postern-hub restore --from /data/backups/backup-20261205-033000 --data-dir /data/restore-test --yes
docker compose exec hub postern-hub doctor --data-dir /data/restore-test
docker compose exec hub rm -rf /data/restore-test
```
:::
::: os debian fedora raspi
```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub restore --from /var/lib/postern/backups/backup-20261205-033000 --data-dir /var/lib/postern/restore-test --yes'
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub doctor --data-dir /var/lib/postern/restore-test'
sudo rm -rf /var/lib/postern/restore-test
```
:::
::: os windows
In PowerShell as administrator:

```powershell
$hub = "C:\Program Files\Postern Hub\postern-hub.exe"
& $hub restore --from C:\ProgramData\Postern\Hub\data\backups\backup-20261205-033000 --data-dir C:\ProgramData\Postern\Hub\data\restore-test --yes
& $hub doctor --data-dir C:\ProgramData\Postern\Hub\data\restore-test
Remove-Item -Recurse -Force C:\ProgramData\Postern\Hub\data\restore-test
```
:::
::: os desktop
Not available from the app. Test on a server instead, with a copy of the backup and the key.
:::

The test needs as much free space as the backup (blobs are copied, not linked). In the `doctor`
output, look for `integrity check passed` under **Database** and `matches the database` under
**Master key**. Network warnings in the test are expected. Better still, once a year, restore onto
a spare machine and sign in.

## Deleted accounts and the GDPR

Deleting an account removes the person's data and their encryption key from the live Hub. It
does not reach into backups:

- the scheduled backups still hold the account until they rotate out, which takes
  `POSTERN_BACKUP_KEEP` times `POSTERN_BACKUP_INTERVAL` (7 days by default);
- `pre-migrate-*.db` copies hold it until you delete them (they are never deleted automatically);
- `pre-restore-*` folders in the data directory hold it until you delete them;
- your off-site copies hold it for as long as their own retention says.

Anyone with these and the master key can restore the account, including its mailbox sign-ins.
If you promise people that deletion is final, for example under the GDPR, write down how long
each copy lives, delete `pre-migrate-*.db` and `pre-restore-*` once an upgrade or restore went
well, and keep the off-site retention short enough to name.

## If the key is lost

Without the key file nothing encrypted can be read: not the mailbox sign-ins, not the stored
mail, not the Google client secret. There is no recovery. Your mail is still safe at your
providers: start a new Hub with a fresh data directory and new key, then have everyone connect
their mailboxes again.

To change the key on purpose (for example if it was exposed), use `postern-hub rotate-key`. See
[Encryption](../security/encryption.md).
