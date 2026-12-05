# Migrating from MailClient to Postern

MailClient is now called **Postern** (a postern is a small private gate in a castle wall:
your own private entrance for mail). The server is the **Postern Hub**.

**Nothing here is required.** A Postern Hub binary runs an existing MailClient install
unchanged: it still reads the old `MC_*` environment variables, the old paths keep working,
your data and master key need no conversion, and apps built before the rename can still sign
in. Rename things when it suits you, or never.

## What was renamed

| | Before | Now |
|---|---|---|
| Hub binary | `mailclient-hub` | `postern-hub` |
| systemd unit | `mailclient-hub.service` | `postern-hub.service` |
| Config file | `/etc/mailclient/hub.env` | `/etc/postern/hub.env` |
| Data directory | `/var/lib/mailclient` | `/var/lib/postern` |
| Key directory | `/var/lib/mailclient-key` | `/var/lib/postern-key` |
| System user | `mailclient` | `postern` |
| Hub environment variables | `MC_*` | `POSTERN_*` (`MC_*` still read) |
| Compose / installer variables | `MAILCLIENT_VERSION`, `_BIND`, `_DOMAIN`, `_REPO` | `POSTERN_*` (old names still read) |
| Desktop variables | `MAILCLIENT_THEME`, `_DEVTOOLS`, `_DISABLE_UPDATES` | `POSTERN_*` (old names still read) |
| Docker image | `ghcr.io/…/hub` | `ghcr.io/theoriuhd/postern-hub` |
| Docker volumes | `mailclient_mailclient-data`, `mailclient_mailclient-key` | `postern_postern-data`, `postern_postern-key` |
| App link scheme | `mailclient://` | `postern://` (`mailclient://` still accepted) |
| iOS / Android app id | `dev.mailclient.app` | `app.postern` |
| Desktop app id | `app.mailclient.desktop` | `app.postern.desktop` |

Unchanged on purpose, so existing installs and apps keep talking to each other: the HTTP API,
the `X-MC-Client` header, the `mc_session` / `mc_oidc` / `mc_local` cookies, the master key
file format, the `$MC_<tag>` IMAP keywords that store tags on your mail server, and the local
databases the apps keep on each device.

## Upgrade order

1. **Upgrade the Hub first.** A Postern Hub accepts sign-ins from both old and new apps. An
   older Hub does not know the `postern://` scheme, so new apps can't sign in to it.
2. Then update the apps.

## Hub installed with the .deb/.rpm package or install.sh

### Keep everything as it is (simplest)

Put the new binary where the old one was and restart. Unit, env file, paths and user stay:

```sh
sudo systemctl stop mailclient-hub
sudo install -m 0755 postern-hub /usr/bin/mailclient-hub   # or /usr/local/bin/mailclient-hub (install.sh)
sudo systemctl start mailclient-hub
sudo -u mailclient sh -c 'set -a; . /etc/mailclient/hub.env; exec mailclient-hub doctor'
```

The Hub reads the `MC_*` names from `/etc/mailclient/hub.env` as before.

### Move to the new names

Do this while the Hub is stopped, and keep the backup until the Hub runs fine again.

```sh
sudo systemctl disable --now mailclient-hub

# 1. Back up data, key and config (the key is needed to read the data).
sudo tar -C / -czf /root/mailclient-before-postern.tgz \
  var/lib/mailclient var/lib/mailclient-key etc/mailclient

# 2. Install the Postern Hub: the postern-hub .deb/.rpm, or `sudo bash install.sh`.
#    It creates the "postern" user, /etc/postern/hub.env and postern-hub.service,
#    but does not start the Hub.

# 3. Move the data and key over and hand them to the new user.
sudo rm -rf /var/lib/postern /var/lib/postern-key          # empty, created by the package
sudo mv /var/lib/mailclient /var/lib/postern
sudo mv /var/lib/mailclient-key /var/lib/postern-key
sudo chown -R postern:postern /var/lib/postern /var/lib/postern-key

# 4. Carry your settings over, with the new names and paths.
sudo cp /etc/mailclient/hub.env /etc/postern/hub.env
sudo sed -i -e 's/^\(#\?\)MC_/\1POSTERN_/' \
            -e 's#/var/lib/mailclient#/var/lib/postern#g' \
            -e 's#/etc/mailclient#/etc/postern#g' /etc/postern/hub.env
sudo chown root:postern /etc/postern/hub.env && sudo chmod 0640 /etc/postern/hub.env

# 5. Check, then start.
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub doctor'
sudo systemctl enable --now postern-hub
```

Then remove the old package (`apt remove mailclient-hub` / `dnf remove mailclient-hub`) or,
for install.sh, `/usr/local/bin/mailclient-hub` and `/etc/systemd/system/mailclient-hub.service`.
The old `mailclient` user can go too (`sudo userdel mailclient`).

**Rename the variables when you move the env file (step 4).** The new unit sets
`POSTERN_DATA_DIR`, `POSTERN_KEY_FILE` and `POSTERN_LISTEN` as defaults, and a `POSTERN_*` name
wins over its `MC_*` twin. An old `MC_DATA_DIR` line next to the new unit would be ignored and
the Hub would start with an empty data directory and a new key. `postern-hub doctor` and the
Hub's startup log warn about every `MC_*` variable that is ignored this way.

If you use a reverse proxy config from `deploy/`, its comments now point at
`/etc/postern/hub.env`; the proxy itself needs no change.

## Docker Compose

The new image keeps a `mailclient-hub` command next to `postern-hub`, and reads the old `MC_*`
variables, so an existing `compose.yaml` keeps working with only the image name changed.

To switch to the new `compose.yaml` and keep your data, tell it the old volume names in `.env`:

```sh
POSTERN_DATA_VOLUME=mailclient_mailclient-data
POSTERN_KEY_VOLUME=mailclient_mailclient-key
```

(`docker volume ls` shows yours; the prefix is the old project name.) Old `.env` lines such as
`MAILCLIENT_DOMAIN`, `MAILCLIENT_BIND`, `MC_PUBLIC_URL` are still read; rename them to
`POSTERN_*` when convenient. Run `docker compose exec hub postern-hub doctor` afterwards.

## Apps

- **Web app:** served by your Hub; it shows the new name after the Hub upgrade. Nothing to do.
- **Desktop:** the renamed app keeps using the old profile folder (`MailClient` in your
  application data folder) until a `Postern` one exists, so your Hubs, settings and the mail
  kept on this computer stay. It may ask you to sign in to your Hub once, because the
  operating system's key storage is tied to the app name.
- **iOS / Android:** the app has a new id (`app.postern`), so it installs next to the old one.
  Pair it again (scan the QR code under Connect a device) and remove the old app. The old app
  keeps working against an upgraded Hub until then.

Developers with a local `apps/mobile/ios` or `android` folder: regenerate it after pulling,
since the bundle id, scheme and icons come from `app.json` (`npx expo prebuild --clean`).

## Rolling back

The rename does not change the database or the key file. To go back, stop the Hub, restore the
old binary (and, if you moved them, the paths from your backup) and start the old unit again.
