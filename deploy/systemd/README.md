# systemd units for the Postern Hub

What an installer (deploy/install.sh, a setup wizard, a package) puts where, so the Hub runs
under systemd and, if wanted, updates itself. How the self-update works and why it is safe:
[docs/dev/HUB-UPDATES.md](../../docs/dev/HUB-UPDATES.md).

## Files

| File in this folder | Install as | Mode | Needed for |
|---|---|---|---|
| `postern-hub.service` | `/etc/systemd/system/postern-hub.service` | 0644 root | the Hub |
| `hub.env` | `/etc/postern/hub.env` (keep an existing one) | 0640 root:postern | the Hub |
| `postern-hub-update.path` | `/etc/systemd/system/postern-hub-update.path` | 0644 root | self-update |
| `postern-hub-update.service` | `/etc/systemd/system/postern-hub-update.service` | 0644 root | self-update |
| `postern-hub.service.d/self-update.conf` | `/etc/systemd/system/postern-hub.service.d/self-update.conf` | 0644 root | self-update |

The binary: `/usr/local/bin/postern-hub` (installer) or `/usr/bin/postern-hub` (package),
**owned by root, mode 0755, not writable by anyone else** (the update helper refuses to replace
anything else). Both `.service` files name `/usr/bin/postern-hub` in `ExecStart=`; an installer
that puts the binary elsewhere rewrites that line in **both** files the same way:

```sh
sed "s|^ExecStart=/usr/bin/postern-hub|ExecStart=$BIN_PATH|" postern-hub.service        > /etc/systemd/system/postern-hub.service
sed "s|^ExecStart=/usr/bin/postern-hub|ExecStart=$BIN_PATH|" postern-hub-update.service > /etc/systemd/system/postern-hub-update.service
```

The user `postern` (system user, no login shell) owns the data. The paths the units assume:

- `/var/lib/postern` — data (`StateDirectory=` of the Hub; the Hub downloads updates into
  `/var/lib/postern/update/`). If `POSTERN_DATA_DIR` points elsewhere, change
  `PathExists=` in the `.path` unit and `--state-dir` in the helper's `ExecStart=` to
  `<data dir>/update`.
- `/var/lib/postern-update` — the helper's own folder (previous binary, last result), created by
  systemd, readable by the Hub.

## Enable

```sh
systemctl daemon-reload
systemctl enable --now postern-hub-update.path   # self-update only
systemctl enable --now postern-hub
```

Order doesn't matter much; the path unit only acts once the Hub has downloaded an update.

## Self-update: on or off

The drop-in `self-update.conf` (it sets `POSTERN_SELF_UPDATE=systemd`) is what tells the Hub it
may hand updates to the helper. Install all three self-update files or none:

- **All three**: Settings › Admin › Updates offers "Update automatically" (on by default) and
  "Update now".
- **None**: the Hub still shows the newest version and says how to update by hand (run the
  installer again). Nothing is downloaded.

An admin turns it off later by removing the drop-in (`systemctl daemon-reload && systemctl
restart postern-hub`), or keeps it installed and switches "Update automatically" off.

Uninstall: `systemctl disable --now postern-hub-update.path`, then remove the three files and
`/var/lib/postern-update`.

## Packages (.deb, .rpm)

The packages install only `postern-hub.service` and `hub.env`: the package manager owns
`/usr/bin/postern-hub`, so the Hub doesn't replace it and Settings › Admin › Updates says to
install the new package. (An admin who wants self-updates anyway can add the three files above;
the package manager then sees a changed binary until the next package upgrade.)

## Installs from before the rename

A Hub installed as `mailclient-hub` (`/usr/bin/mailclient-hub`, `mailclient-hub.service`,
`/etc/mailclient`) is never updated from the admin page, with or without these files: the Hub
and the helper both refuse a binary named `mailclient-hub`. Its admin page says to run the
installer once: `install.sh --update` (or the menu) moves it to the layout above, data and
settings included, and from then on it updates itself (docs/admin/upgrades.md).
