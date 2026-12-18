# Self-hosting the Hub

This guide has moved. The documentation is now split into shorter pages, published at
<https://docs.posternmail.app/> and kept in this folder. Start with the
[setup guide](setup.md).

The sections below point to where each part of the old guide lives now, so older links keep
working.

## Requirements

[Requirements](requirements.md): hardware, operating systems and network.

## Install

[Setup guide](setup.md): one command installs the Hub on Debian, Ubuntu, Raspberry Pi OS,
Fedora or RHEL, in Docker or as a systemd service:

```sh
curl -fsSL https://updates.posternmail.app/install | sudo sh
```

Logged in as root, for example in a Proxmox container that has no `sudo`? Leave out `sudo`.

On Windows Server or Windows 10 and 11, in PowerShell as administrator
([Setup on Windows](setup-windows.md)):

```powershell
irm https://updates.posternmail.app/install.ps1 | iex
```

The installers are [deploy/install.sh](../deploy/install.sh) and
[deploy/install.ps1](../deploy/install.ps1). Building from source is in
[Build from source and development](development.md).

## First run

[Setup guide, step 5](setup.md#5-create-your-admin-account) and
[step 6](setup.md#6-back-up-the-master-key).

## Reaching your Hub

[Reaching your Hub](reach.md): Tailscale, a reverse proxy, Cloudflare Tunnel, or LAN only.

## HTTPS and passkeys

[HTTPS and passkeys](reach/https.md).

## Users and invites

[Users and invites](admin/users.md).

## Backups and restore

[Backups and restore](admin/backups.md).

## Upgrades

[Updates](updates.md) (automatic) and [Upgrades](admin/upgrades.md) (by hand).

## `doctor`

[Doctor](admin/doctor.md).

## Troubleshooting

[Troubleshooting](troubleshooting.md).
