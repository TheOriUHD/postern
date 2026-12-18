---
description: Install a Postern Hub on Windows Server or Windows 10 and 11 with one PowerShell command, as a Windows service that starts with the machine and updates itself.
sidebar: Setup on Windows
---

# Setup on Windows

The Hub also runs on Windows, as a Windows service: it starts with the machine, runs without
anyone signed in and updates itself. This page covers what is different from the
[Setup guide](setup.md). Creating your account, adding mailboxes and installing the apps work
the same; the guide's steps 5 to 8 apply as written.

## What you need

| | |
|---|---|
| **Windows** | Windows Server 2019, 2022 or 2025 (Standard or Datacenter, with or without the Desktop Experience), or Windows 10 (1809 or newer) or 11. 64-bit Intel or AMD (x64) or ARM64. |
| **PowerShell** | Windows PowerShell 5.1, which every supported Windows has, or PowerShell 7. |
| **An administrator** | The installer creates services and sets folder permissions, so it runs in PowerShell **as administrator**. |
| **Memory and disk** | As on Linux: 1 GB of memory and a few GB of free disk. See [Requirements](requirements.md). |
| **Always on** | Turn off sleep on a PC or laptop. A server is fine as it is. |

## 1. Open PowerShell as administrator

On the machine, right-click **Start** and choose **Terminal (Admin)** or **Windows PowerShell
(Admin)**. On Server Core you are in a console already; run `powershell` if it shows `cmd`.
Over the network, Remote Desktop or `ssh` with an administrator account also works.

## 2. Run the installer

```powershell
irm https://updates.posternmail.app/install.ps1 | iex
```

It asks the same questions as on Linux, one screen each: **Machine**, **Access**, **Options** and
**Review**. Nothing changes until you confirm the review. The Hub always runs as a Windows
service here; Docker is not used.

> **Read it first:** download the script with
> `irm https://updates.posternmail.app/install.ps1 -OutFile install.ps1`, read it, then run
> `.\install.ps1` (if PowerShell refuses to run scripts:
> `powershell -ExecutionPolicy Bypass -File .\install.ps1`).

## 3. Answer the questions

**How will you and your devices reach the Hub?** The same five choices as on Linux:

| Choice | On Windows |
|---|---|
| **This machine's address on your network** | Opens the Hub's port in Windows Firewall for private and domain networks (not public ones). |
| **A domain with HTTPS** | Installs [Caddy](https://caddyserver.com) as a Windows service that gets the certificate, and opens ports 80 and 443. |
| **Behind your own reverse proxy** | The Hub listens on 127.0.0.1, or on the network with a firewall rule when the proxy runs on another machine (IIS with Application Request Routing, nginx, Caddy…). |
| **Only on Tailscale** | Installs Tailscale for Windows if it is missing, and serves the Hub on your tailnet with HTTPS. |
| **Cloudflare Tunnel** | Installs cloudflared as a Windows service with your tunnel's token, unless it already runs. |

[Reaching your Hub](reach.md) explains each way. The options and the review are the same as in
the [Setup guide](setup.md#options-and-review).

When it is done, the installer prints the address to open and the setup code, as on Linux.
Continue with [step 4 of the Setup guide](setup.md#4-open-the-address).

## Where things are

| What | Where |
|---|---|
| Program | `C:\Program Files\Postern Hub\postern-hub.exe` |
| Settings | `C:\ProgramData\Postern\Hub\hub.env` (the [Configuration](configuration.md) variables, one `NAME=value` per line) |
| Data and backups | `C:\ProgramData\Postern\Hub\data` |
| Master key | `C:\ProgramData\Postern\Hub\key\hub.key` |
| Logs | `C:\ProgramData\Postern\Hub\logs\hub.log` (updates: `update.log`; a crash: `hub-crash.log`). Each log is started anew at 20 MB, keeping the last 3. |
| Services | **Postern Hub** (`PosternHub`) and **Postern Hub updates** (`PosternHubUpdate`, starts only to install an update); with a domain, also Caddy (`PosternCaddy`) |
| Caddy (domain only) | `C:\ProgramData\Postern\Caddy` |
| Firewall rules | `PosternHub-TCP-<port>` for the Hub's port; with a domain, the rules for ports 80 and 443 |
| The installer's log | `C:\ProgramData\Postern\Hub\install.log` |

The Hub runs as its own service account, `NT SERVICE\PosternHub`. It has no password, and it can
read its settings and write its data, key and logs, and nothing else. Only SYSTEM,
Administrators and that account can open `C:\ProgramData\Postern\Hub`, so other people who
sign in to the machine can't read your mail or the key.

After changing `hub.env`, restart the Hub:

```powershell
Restart-Service PosternHub
```

## The commands on Windows

Run these in PowerShell as administrator. They read `hub.env` by themselves, so they work on the
installed Hub:

| Task | Command |
|---|---|
| Show the setup code | `& "C:\Program Files\Postern Hub\postern-hub.exe" setup-code` |
| Check the Hub | `& "C:\Program Files\Postern Hub\postern-hub.exe" doctor` |
| Watch the log | `Get-Content C:\ProgramData\Postern\Hub\logs\hub.log -Wait -Tail 50` |
| Copy the master key to your desktop | `Copy-Item C:\ProgramData\Postern\Hub\key\hub.key $HOME\Desktop\hub.key` |
| Back up now | `& "C:\Program Files\Postern Hub\postern-hub.exe" backup` |

Copy the master key off the machine as [step 6 of the Setup guide](setup.md#6-back-up-the-master-key)
says, then delete the copy on the desktop.

## Updates

The Hub updates itself, as on Linux: it checks every 10 minutes, verifies the signature, waits
until no mail is being sent or synced, then hands the new version to the **Postern Hub updates**
service. That service checks the signature again, swaps the program, restarts the Hub and goes
back to the old version if the new one doesn't start. **Settings › Admin › Updates** in the web
app (and **Hub Administration › Updates** in the Mac app) shows it and has **Update Now**.

To update right now from PowerShell (as administrator):

```powershell
& ([scriptblock]::Create((irm https://updates.posternmail.app/install.ps1))) -Update
```

If the new version doesn't start, the installer puts the old one back. To go back to an older
version yourself, add `-Version X.Y.Z` to that command.

To change how the Hub is reached, its port or the update channel, run the installer again
without parameters and choose **Change how it is set up**. Your data stays.

## Installing without questions

The installer takes the same choices as parameters. Run it like the update command above, with
the parameters at the end:

```powershell
& ([scriptblock]::Create((irm https://updates.posternmail.app/install.ps1))) -Yes -Access lan
```

| Parameter | Meaning |
|---|---|
| `-Access lan\|domain\|proxy\|tailscale\|cloudflare` | How people reach the Hub |
| `-Address HOST` | `lan`: the address devices use (default: this machine's IP address) |
| `-Domain NAME` | `domain`, `proxy`, `cloudflare`: the host name, for example `mail.example.com` |
| `-Email ADDRESS` | `domain`: email for Let's Encrypt notices (optional) |
| `-ProxyElsewhere` | `proxy`: the proxy runs on another machine |
| `-TunnelToken TOKEN` | `cloudflare`: the tunnel's token (or `POSTERN_TUNNEL_TOKEN`) |
| `-Port N` | The Hub's port on this machine (default 8080) |
| `-Channel stable\|beta` | The update channel |
| `-Version X.Y.Z` | Install this version instead of the newest |
| `-Yes` | No questions: use the parameters and the defaults |
| `-Update` | Update the installed Hub now |
| `-Uninstall` | Remove the Hub; your data and settings stay |

## Remove the Hub

```powershell
& ([scriptblock]::Create((irm https://updates.posternmail.app/install.ps1))) -Uninstall
```

This removes both services, the firewall rules the installer made and the program. Your data,
key and settings stay in `C:\ProgramData\Postern\Hub`; the installer prints how to delete them
too.

## Other ways

- **WSL or a Linux VM:** the Linux installer also works inside WSL 2 (Windows Server 2022 and
  newer, Windows 10 and 11) or a Hyper-V virtual machine. The Windows installer is simpler and
  needs neither.
- **By hand:** each release has `postern-hub_<version>_windows_<arch>.zip`. Unpacked, the Hub
  runs in a console window (`postern-hub.exe serve`), but it doesn't start with the machine or
  update itself. Use the installer for a Hub other devices rely on.
