---
description: Upgrade a Postern Hub (automatically, with the installer, Docker, a package or from source), what happens on the first start of a new version, going back, version compatibility with the apps, and how to uninstall.
sidebar: Upgrades
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Upgrades

This page shows how to bring your Hub to a newer version, what the Hub does on its first start
after an upgrade, and how to go back or remove it.

Most Hubs need none of this: a Hub installed with the installer, or with Docker and the
compose file's `updater` service, [updates itself](#automatic-updates). The steps below are for
updating right away, for Hubs that don't update themselves, and for going back.

## Before you upgrade

1. Read the [release notes](https://github.com/TheOriUHD/postern/releases) for anything marked
   as a breaking change.
2. Make sure you have a recent backup and a copy of the key file somewhere other than the Hub's
   machine ([Backups and restore](backups.md)). The Hub copies its database before changing it,
   but not `blobs/` and not the key.
3. Note the version that runs now (**Settings → Admin → Status → Version**, or
   `postern-hub version`), in case you have to go back.

## Upgrade now

::: os docker
**Installed with the installer** (the Compose project in `/opt/postern`): run it with
`--update`. It downloads the newest release, checks its signature, updates `compose.yaml` and
the image, and restarts the Hub:

```sh
curl -fsSL https://updates.posternmail.app/install | sudo sh -s -- --update
```

Logged in as root, for example in a Proxmox container that has no `sudo`? Leave out `sudo`.

**Docker Compose by hand:** with `POSTERN_VERSION` set to `latest` (or not set), or to a line
such as `0.9`, pull the new image and recreate the container:

```sh
cd ~/postern
docker compose pull
docker compose up -d
```

With a fixed version such as `0.9.3`, change `POSTERN_VERSION` in `.env` to the new version
first. The image is `ghcr.io/theoriuhd/postern-hub`. The volumes, and with them your data and
key, stay. Old images pile up over time; `docker image prune` removes the untagged ones.
:::
::: os debian fedora raspi
**Installed with the installer:** run it with `--update`. It downloads the newest release,
checks its signature, replaces `/usr/local/bin/postern-hub` and restarts the Hub. If the new
Hub doesn't answer, it puts the old one back:

```sh
curl -fsSL https://updates.posternmail.app/install | sudo sh -s -- --update
```

Logged in as root, for example in a Proxmox container that has no `sudo`? Leave out `sudo`.

This also turns on self-updates for a Hub installed with an installer from before 0.9.7, which
didn't set them up. From then on the Hub updates itself (see [Automatic updates](#automatic-updates)).

**Installed as `mailclient-hub`** (before the rename): the same command moves it to Postern
first. It stops the old service, keeps a copy of the database, key and settings in
`/var/backups/postern-migration-<date>`, moves `/var/lib/mailclient` and
`/var/lib/mailclient-key` to `/var/lib/postern` and `/var/lib/postern-key`, carries
`/etc/mailclient/hub.env` over to `/etc/postern/hub.env` with the `MC_` names renamed to
`POSTERN_`, and starts the newest Hub as `postern-hub`. How people reach the Hub (proxy, tunnel,
port) stays as it was. If the new Hub doesn't answer, the old one is put back as it was. After
that it updates itself like any other Hub.

**Installed from a `.deb` or `.rpm`** (the program is `/usr/bin/postern-hub`): download the new
package from the [releases page](https://github.com/TheOriUHD/postern/releases) and install it
over the old one. It restarts a running Hub:

```sh
sudo apt install ./postern-hub_*.deb      # Debian, Ubuntu, Raspberry Pi OS
sudo dnf install ./postern-hub-*.rpm      # Fedora, RHEL
```
:::
::: os windows
**Installed with the Windows installer:** run it with `-Update`, in PowerShell as administrator.
It downloads the newest release, checks its signature, stops the Hub, replaces
`C:\Program Files\Postern Hub\postern-hub.exe` and starts it again. If the new Hub doesn't answer,
it puts the old one back:

```powershell
& ([scriptblock]::Create((irm https://updates.posternmail.app/install.ps1))) -Update
```

**Unpacked from the `.zip` by hand:** stop the Hub, replace `postern-hub.exe` with the one from
the new release's `.zip` and start it again. Such a Hub doesn't update itself; the
[Windows installer](../setup-windows.md) sets one up that does.
:::
::: os desktop
The built-in Hub is part of the Linux app and is updated with it: the `.deb` and the AppImage
from the download page update themselves (see [Desktop apps](../apps/desktop.md#updates)).
**Check for Updates…** in the **Help** menu looks right away.
:::

### Upgrade a Hub built from source

A Hub you built yourself doesn't update itself.

::: os docker
With the source checkout in `~/postern-src` and the Compose project in `~/postern`, pull, build
the image under the same tag, and recreate the container:

```sh
cd ~/postern-src
git pull
docker build -f deploy/docker/Dockerfile -t ghcr.io/theoriuhd/postern-hub:local .
cd ~/postern
docker compose up -d
```

`docker compose up -d` sees the new image behind the `local` tag and replaces the container.
Without a version build argument the admin panel shows `0.0.0-docker` as the version. To see
which commit runs, build with
`--build-arg VERSION=$(git describe --tags --always) --build-arg COMMIT=$(git rev-parse HEAD)`.
:::
::: os debian fedora raspi
With the source checkout in `~/postern`, pull, build, install the new binary and restart:

```sh
cd ~/postern
git pull
pnpm install --frozen-lockfile --filter "@postern/web..."
scripts/build-hub.sh
sudo install -m 0755 hub/bin/postern-hub /usr/local/bin/postern-hub
sudo systemctl restart postern-hub
```

`scripts/build-hub.sh` builds the web app, embeds it and writes one static binary to
`hub/bin/postern-hub`, with the version from `git describe`. If the build fails after a pull,
check whether the Go or Node version the project needs has changed (see
[Build from source](../development.md)).
:::
::: os windows
The Windows installer installs released versions only. To run a Hub you built yourself, see
[Build from source](../development.md).
:::
::: os desktop
For a Linux app you built yourself, pull the source, build it again as in
[Build from source](../development.md#desktop-app) and install the new package. Your data
folder is kept.
:::

> **Check:** open **Settings → Admin**. **Version** shows the new version and **Running for** a
> few seconds or minutes. Then run `postern-hub doctor` ([Doctor](doctor.md)): under
> **Database** it shows `schema up to date`.

> **If it did not work:** look at the log ([Logs](logs.md)). A failed migration makes the Hub
> exit with `error: migration <name>: ...`. The `pre-migrate-*.db` copy from that start is in the
> backup directory: see [Going back](#going-back).

## What happens on the first start

On every start the Hub compares its built-in database migrations with the ones already applied.
If there are new ones:

1. It writes `pre-migrate-<time>.db` (a consistent copy of the database, without `blobs/`) into the
   backup directory. If that fails, the Hub exits with `error: pre-migration backup: ...` and
   changes nothing.
2. It applies each new migration in its own transaction, in order.
3. It starts as usual.

A fresh install skips the copy. Migrations usually take seconds; on a large database, give the
first start a minute. `postern-hub doctor` run with the new binary before the restart lists the
migrations that are about to run ("N schema migration(s) pending: ... (applied automatically on
next start, after an automatic backup)").

The `pre-migrate-*.db` copies are never deleted automatically. Delete them once the new version
works, especially if you have promised people deletion of their data (see
[Backups and restore](backups.md#deleted-accounts-and-the-gdpr)).

## Going back

**Downgrades are not supported.** An older Hub does not refuse a database that a newer one has
changed; it would start on a schema it does not know, with unpredictable results. To go back to
an older version, go back to the database from before the upgrade too:

1. Stop the Hub.
2. Install the older version: with the installer,
   `curl -fsSL https://updates.posternmail.app/install | sudo sh -s -- --update --version X.Y.Z`;
   with the Windows installer, `-Update -Version X.Y.Z`;
   with Docker by hand, `POSTERN_VERSION=X.Y.Z` in `.env` and `docker compose up -d`; with a
   package, the older package from the releases page; from source, check out the old commit
   and build it. Turn off **Update automatically** first, or the Hub updates itself again.
3. Restore the `pre-migrate-*.db` written by the upgrade with `postern-hub restore --from
   <backup-dir>/pre-migrate-<time>.db` (see [Restore](backups.md#restore)). This replaces the
   database only and keeps `blobs/`.
4. Start the Hub.

Anything that happened between the upgrade and the restore is lost on the Hub.

## Versions of the Hub and the apps

The Hub serves the web app itself, so they always match. The desktop and mobile apps check the
Hub's API version (`apiVersion` in `/api/v1/info`, currently `1`) when they connect:

| Situation | What the Linux app says |
|---|---|
| Same API version | Connects. |
| Hub's API version is older | "Your Hub is too old for this app" with "Update your Hub, then connect again." |
| Hub's API version is newer | "Your Hub is newer than this app" with "Update Postern on this computer, then connect again." |

The Mac, Windows, iOS and Android apps don't compare the API version. Within one API version the
API is meant to change only by adding things, so an app usually works
with a somewhat older or newer Hub. New features of a newer app can need a newer Hub, so upgrade
the Hub first and the apps after it. The Hub also receives the security fixes, so keep it current.

## Knowing when there is a new version

The Hub asks Postern's download server (`https://updates.posternmail.app`) for the newest
version 20 seconds after it starts and then every 10 minutes. **Settings → Admin → Updates** shows
the running version, the newest one with a **What's new** link, and **Check now**. The request
carries nothing about your mail or accounts (see [Updates](../updates.md#what-a-check-sends)).
`POSTERN_UPDATE_FEED=off` turns the checks off.

**Channel**: **Stable** (the default) or **Beta**, which gets new versions first. Switching back
to Stable never installs an older version; the Hub waits until Stable catches up.

## Automatic updates

A Hub that can replace itself shows **Update automatically** (on by default) and **Update now**:

| Installed with | Updates itself? |
|---|---|
| The installer (0.9.7 or later, or any earlier install after one run of `--update`) | Yes. The Hub downloads the new binary and checks its signature; a small root service swaps it in and restarts the Hub. |
| The Windows installer | Yes. The Hub downloads the new program and checks its signature; the **Postern Hub updates** service swaps it in and restarts the Hub. See [Setup on Windows](../setup-windows.md#updates). |
| Docker, with the `updater` service of `compose.yaml` and the image tag `latest` | Yes. The updater pulls the new image and recreates the Hub. |
| Docker without the updater, or with `POSTERN_VERSION` pinned | No. The page shows `docker compose pull && docker compose up -d`. |
| The `.deb` or `.rpm` package | No. Install the new package with your package manager. |
| A Hub installed as `mailclient-hub` | Not yet. The page says to run the installer once, which moves it to Postern; then yes. |
| Built from source | No. The page shows the newest version; update as described above. |

An automatic update waits until your Hub is quiet: no message is being sent, no change is being
written to a mail provider and no backup is running. Open apps show that the Hub is updating
while it restarts, which takes a few seconds. If the new version doesn't start within two
minutes, the Hub goes back to the old one and says why on the Updates page. It tries that version
again after 5 minutes, then after 15, then once an hour, until a newer version comes out or you
press **Update now**.

Going back restores the program, not the database: see [Going back](#going-back) if a new
version changed it.

## Uninstall

Uninstalling removes the program. **Your data and key are always kept** until you delete them
yourself, so you can reinstall and carry on.

::: os docker
**Installed with the installer:**

```sh
curl -fsSL https://updates.posternmail.app/install | sudo sh -s -- --uninstall
```

It stops and removes the containers and keeps `/opt/postern` and the volumes. **Docker Compose
by hand:**

```sh
cd ~/postern
docker compose down
```

`docker compose down` removes the containers and keeps the volumes. To delete all data for good,
including the master key (make sure you no longer need any backup inside the volume):

```sh
docker volume rm postern_postern-data postern_postern-key
rm -rf ~/postern ~/postern-src      # or: sudo rm -rf /opt/postern
```
:::
::: os debian fedora raspi
**Installed with the installer:**

```sh
curl -fsSL https://updates.posternmail.app/install | sudo sh -s -- --uninstall
```

It removes the service units and the binary, and keeps the data, the key and the settings.
**From a package:** `sudo apt remove postern-hub` or `sudo dnf remove postern-hub`. **Built
from source:** remove the service and the binary:

```sh
sudo systemctl disable --now postern-hub
sudo rm /etc/systemd/system/postern-hub.service /usr/local/bin/postern-hub
sudo systemctl daemon-reload
```

None of these deletes the data, the key or the user, not even a purge. Kept until you remove
them: `/var/lib/postern` (data and backups), `/var/lib/postern-key` (master key),
`/etc/postern` (configuration), the `postern` user and a source checkout in `~/postern`. To
remove everything for good:

```sh
sudo rm -rf /var/lib/postern /var/lib/postern-key /etc/postern
sudo userdel postern
rm -rf ~/postern
```
:::
::: os windows
**Installed with the Windows installer**, in PowerShell as administrator:

```powershell
& ([scriptblock]::Create((irm https://updates.posternmail.app/install.ps1))) -Uninstall
```

It removes both services, the firewall rules the installer made and the program, and keeps
`C:\ProgramData\Postern\Hub` (data and backups, master key, `hub.env` and logs). To remove
everything for good:

```powershell
Remove-Item -Recurse -Force C:\ProgramData\Postern\Hub
```
:::
::: os desktop
Remove the app (`sudo apt remove postern`, or delete the AppImage). The built-in Hub's data
stays in the app's data folder, `~/.config/Postern` (`hub-data/` and `hub-key/`). Delete that
folder too if you want nothing left. It also contains the app's settings and its copy of your
mail.
:::
