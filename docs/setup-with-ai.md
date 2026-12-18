---
description: Ready-to-copy prompts that let an AI coding agent with shell access install a Postern Hub for you, one per install method, with what it must ask you, what it must never do and how it checks its work.
sidebar: Set up with an AI agent
os: [docker, debian, fedora, raspi, windows, desktop]
---

# Set up with an AI agent

A coding agent with shell access on the Hub's machine (Claude Code, Codex, Gemini CLI, Cursor
and similar) can do the [setup guide](setup.md) for you: it runs Postern's installer with the
answers you give it. Copy the prompt below into the agent,
started on the machine where the Hub should run. The prompt follows the install method chosen
in the selector above.

The agent asks you a few questions first, then works through the steps and checks each one.
You stay in charge of three things it must not do for you: creating your admin account in the
browser, storing the master key backup, and connecting your mailboxes.

> [!WARNING]
> An agent with shell access can change anything your user can change, and with `sudo`
> anything at all. Run it on the machine you mean, read the commands it proposes before you
> approve them, and do not give it passwords, app passwords or tokens. Nothing in this setup
> needs them.

## The prompt

::: os docker
```prompt
You are setting up a Postern Hub on this Linux machine, running in Docker. Postern is a self-hosted mail client; the Hub is its server. You install the published release with Postern's installer, which checks the Hub's signature and keeps it up to date.

Documentation (plain Markdown, read these before you start and follow them over your own assumptions):
- https://docs.posternmail.app/agents.md (rules and facts for agents)
- https://docs.posternmail.app/setup.md (the setup guide, including "Installing without questions")
- https://docs.posternmail.app/llms.txt (index of every page)

Before you change anything, ask me in one message:
1. Is this the machine that should run the Hub, and does it stay on?
2. How should my devices reach the Hub: Tailscale (recommended), a domain with HTTPS through Caddy (which domain?), my own reverse proxy (which domain, and does it run on this machine?), Cloudflare Tunnel (which hostname?), or my home network only?
3. Which mailboxes do I want to connect (for example Gmail, Outlook, iCloud, an IMAP server)? You only need this to tell me what to prepare; I connect them myself.
Then wait for my answers.

Do the work in this order, and after every step run its "Check" from the guide and show me the result:
1. Confirm the system: uname -m must be x86_64 or aarch64 (on a Raspberry Pi, a 64-bit OS), and the distribution must be one the guide lists.
2. Download the installer without running it: curl -fsSLo install.sh https://updates.posternmail.app/install. Tell me what it will do, using the guide and the comments at the top of the file.
3. Run it without questions, with the options for my answers, for example: sudo sh install.sh --docker --access tailscale --yes (or --access domain --domain NAME [--email ADDRESS], --access proxy --domain NAME [--proxy-elsewhere], --access cloudflare --domain NAME, where I run the command myself because it needs my tunnel token in --tunnel-token, or --access lan). If Tailscale needs a sign-in, show me the link and wait for me. Check: the installer ends with "Postern Hub <version> is running." and cd /opt/postern && sudo docker compose ps shows the hub as healthy.
4. Do what the installer printed for my access method (for a reverse proxy or a Cloudflare Tunnel, show me the proxy or dashboard settings), following https://docs.posternmail.app/reach.md and its sub-page.
5. Run: cd /opt/postern && sudo docker compose exec hub postern-hub doctor and fix every problem it reports that is within this setup.
6. Tell me the address to open and that the setup code is on the installer's last screen (again with: cd /opt/postern && sudo docker compose exec hub postern-hub setup-code), so I can create my admin account myself.
7. Tell me to back up the master key, with the command (cd /opt/postern && sudo docker compose cp hub:/key/hub.key ~/hub.key) and the reminder to move it off this machine and delete the local copy.

Never:
- publish the Hub's plain HTTP port to the internet (no POSTERN_BIND=8080 or 0.0.0.0 on a machine with a public address, no router port forwarding to 8080, no tailscale funnel unless I ask for it);
- print, copy into chat, log or commit secrets: the master key, the setup code, POSTERN_*_SECRET values, tokens, passwords;
- skip or weaken a checksum, signature or TLS verification, or run a downloaded script without showing it to me first;
- set POSTERN_DEV, run postern-hub keygen --force, run the installer with --uninstall, or delete Docker volumes (postern_postern-data, postern_postern-key);
- create the admin account, choose passwords for me, or enter mailbox credentials.

When something fails, read /var/log/postern-install.log and the Hub's log (cd /opt/postern && sudo docker compose logs hub), look it up in https://docs.posternmail.app/troubleshooting.md, and explain the cause before you try a fix. The installer is safe to run again once the cause is fixed. Finish with a short report: what you installed and where, the Hub's address, the output of doctor, and what I still have to do.
```
:::
::: os debian fedora raspi
```prompt
You are setting up a Postern Hub on this Linux machine as a systemd service. Postern is a self-hosted mail client; the Hub is its server. You install the published release with Postern's installer, which checks the Hub's signature and keeps it up to date.

Documentation (plain Markdown, read these before you start and follow them over your own assumptions):
- https://docs.posternmail.app/agents.md (rules and facts for agents)
- https://docs.posternmail.app/setup.md (the setup guide, including "Installing without questions")
- https://docs.posternmail.app/llms.txt (index of every page)

Before you change anything, ask me in one message:
1. Is this the machine that should run the Hub, and does it stay on?
2. How should my devices reach the Hub: Tailscale (recommended), a domain with HTTPS through Caddy (which domain?), my own reverse proxy (which domain, and does it run on this machine?), Cloudflare Tunnel (which hostname?), or my home network only?
3. Which mailboxes do I want to connect (for example Gmail, Outlook, iCloud, an IMAP server)? You only need this to tell me what to prepare; I connect them myself.
Then wait for my answers.

Do the work in this order, and after every step run its "Check" from the guide and show me the result:
1. Confirm the system: uname -m must be x86_64 or aarch64 (on a Raspberry Pi, a 64-bit OS), systemd must be running, and the distribution must be one the guide lists.
2. Download the installer without running it: curl -fsSLo install.sh https://updates.posternmail.app/install. Tell me what it will do, using the guide and the comments at the top of the file.
3. Run it without questions, with the options for my answers, for example: sudo sh install.sh --native --access tailscale --yes (or --access domain --domain NAME [--email ADDRESS], --access proxy --domain NAME [--proxy-elsewhere], --access cloudflare --domain NAME, where I run the command myself because it needs my tunnel token in --tunnel-token, or --access lan). If Tailscale needs a sign-in, show me the link and wait for me. Check: the installer ends with "Postern Hub <version> is running.", systemctl is-active postern-hub says active, and curl -fsS http://127.0.0.1:8080/api/v1/info answers.
4. Do what the installer printed for my access method (for a reverse proxy or a Cloudflare Tunnel, show me the proxy or dashboard settings), following https://docs.posternmail.app/reach.md and its sub-page.
5. Run doctor as the service user: sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec /usr/local/bin/postern-hub doctor' and fix every problem it reports that is within this setup. Show me any change to /etc/postern/hub.env before you make it.
6. Tell me the address to open and that the setup code is on the installer's last screen (again with: sudo cat /var/lib/postern/setup-code), so I can create my admin account myself.
7. Tell me to back up the master key, with the command (sudo install -m 0600 -o "$USER" /var/lib/postern-key/hub.key ~/hub.key) and the reminder to move it off this machine and delete the local copy.

Never:
- expose the Hub's plain HTTP port to the internet (no POSTERN_LISTEN=0.0.0.0 on a machine with a public address, no firewall rule or router forwarding for 8080, no tailscale funnel unless I ask for it);
- print, copy into chat, log or commit secrets: the master key, the setup code, POSTERN_*_SECRET values, tokens, passwords;
- skip or weaken a checksum, signature or TLS verification, or run a downloaded script without showing it to me first;
- set POSTERN_DEV, run postern-hub keygen --force, run the installer with --uninstall, or delete /var/lib/postern or /var/lib/postern-key;
- disable SELinux, AppArmor or the firewall;
- create the admin account, choose passwords for me, or enter mailbox credentials.

When something fails, read /var/log/postern-install.log and the Hub's log (sudo journalctl -u postern-hub -n 100 --no-pager), look it up in https://docs.posternmail.app/troubleshooting.md, and explain the cause before you try a fix. The installer is safe to run again once the cause is fixed. Finish with a short report: what you installed and where, the Hub's address, the output of doctor, and what I still have to do.
```
:::
::: os windows
```prompt
You are setting up a Postern Hub on this Windows machine as a Windows service. Postern is a self-hosted mail client; the Hub is its server. You install the published release with Postern's Windows installer (install.ps1), which checks the Hub's signature and keeps it up to date. Use PowerShell as administrator.

Documentation (plain Markdown, read these before you start and follow them over your own assumptions):
- https://docs.posternmail.app/agents.md (rules and facts for agents)
- https://docs.posternmail.app/setup-windows.md (setup on Windows, including "Installing without questions")
- https://docs.posternmail.app/setup.md (the setup guide; its steps 4 to 8 apply on Windows too)
- https://docs.posternmail.app/llms.txt (index of every page)

Before you change anything, ask me in one message:
1. Is this the machine that should run the Hub, and does it stay on (no sleep)?
2. How should my devices reach the Hub: Tailscale (recommended), a domain with HTTPS through Caddy (which domain?), my own reverse proxy (which domain, and does it run on this machine?), Cloudflare Tunnel (which hostname?), or my home network only?
3. Which mailboxes do I want to connect (for example Gmail, Outlook, iCloud, an IMAP server)? You only need this to tell me what to prepare; I connect them myself.
Then wait for my answers.

Do the work in this order, and after every step run its check and show me the result:
1. Confirm the system: $env:PROCESSOR_ARCHITECTURE must be AMD64 or ARM64, (Get-CimInstance Win32_OperatingSystem).Caption must be a Windows the page lists, and the PowerShell session must run as administrator.
2. Download the installer without running it: irm https://updates.posternmail.app/install.ps1 -OutFile install.ps1. Tell me what it will do, using setup-windows.md and the comments at the top of the file.
3. Run it without questions, with the parameters for my answers, for example: .\install.ps1 -Yes -Access tailscale (or -Access domain -Domain NAME [-Email ADDRESS], -Access proxy -Domain NAME [-ProxyElsewhere], -Access cloudflare -Domain NAME, where I run the command myself because it needs my tunnel token in -TunnelToken, or -Access lan). If PowerShell refuses to run scripts, use powershell -ExecutionPolicy Bypass -File .\install.ps1 with the same parameters. If Tailscale needs a sign-in, show me the link and wait for me. Check: the installer ends with the address and the setup code, Get-Service PosternHub says Running, and curl.exe -fsS http://127.0.0.1:8080/api/v1/info answers.
4. Do what the installer printed for my access method (for a reverse proxy or a Cloudflare Tunnel, show me the proxy or dashboard settings), following https://docs.posternmail.app/reach.md and its sub-page.
5. Run doctor: & "C:\Program Files\Postern Hub\postern-hub.exe" doctor and fix every problem it reports that is within this setup. Show me any change to C:\ProgramData\Postern\Hub\hub.env before you make it, and restart the Hub after it with Restart-Service PosternHub.
6. Tell me the address to open and that the setup code is on the installer's last screen (again with: & "C:\Program Files\Postern Hub\postern-hub.exe" setup-code), so I can create my admin account myself.
7. Tell me to back up the master key, with the command (Copy-Item C:\ProgramData\Postern\Hub\key\hub.key $HOME\Desktop\hub.key) and the reminder to move it off this machine and delete the copy on the desktop.

Never:
- expose the Hub's plain HTTP port to the internet (no POSTERN_LISTEN=0.0.0.0 on a machine with a public address, no firewall rule for public networks or router forwarding for 8080, no tailscale funnel unless I ask for it);
- print, copy into chat, log or commit secrets: the master key, the setup code, POSTERN_*_SECRET values, tokens, passwords;
- skip or weaken a checksum, signature or TLS verification, or run a downloaded script without showing it to me first;
- set POSTERN_DEV, run postern-hub keygen --force, run the installer with -Uninstall, or delete C:\ProgramData\Postern\Hub;
- turn off Windows Firewall or Microsoft Defender, or loosen the access lists on C:\ProgramData\Postern\Hub;
- create the admin account, choose passwords for me, or enter mailbox credentials.

When something fails, read the installer's output and the Hub's log (Get-Content C:\ProgramData\Postern\Hub\logs\hub.log -Tail 100, and hub-crash.log next to it if the service doesn't start), look it up in https://docs.posternmail.app/troubleshooting.md, and explain the cause before you try a fix. The installer is safe to run again once the cause is fixed. Finish with a short report: what you installed and where, the Hub's address, the output of doctor, and what I still have to do.
```
:::
::: os desktop
```prompt
You are installing the Postern Linux app on this computer, so that I can use its built-in Hub ("No server? Run a Hub on this computer"). Postern is a self-hosted mail client. The built-in Hub exists only in the Linux app; the Mac and Windows apps need a Hub on a server.

Documentation (plain Markdown, read these before you start and follow them over your own assumptions):
- https://docs.posternmail.app/agents.md (rules and facts for agents)
- https://docs.posternmail.app/apps/desktop.md (the desktop apps; the Linux section covers the built-in Hub)

Before you change anything, tell me in one message what the built-in Hub can and cannot do (it runs only while the app is open, only this computer can reach it, phones cannot connect to it) and ask whether that is what I want, or whether I would rather run the Hub on a server. Then wait for my answer.

Then:
1. Check the system: uname -m must be x86_64 or aarch64, and this must be a Linux desktop.
2. Tell me to download the app from https://posternmail.app/download/ myself (the .deb for Debian and Ubuntu, otherwise the AppImage, for this architecture), and wait until I have.
3. Install it: sudo apt install ./Postern-*.deb in the folder I saved it to, or chmod +x Postern-*.AppImage. Check: the package is installed (dpkg -s postern) or the AppImage is executable.
4. Tell me to open Postern, choose "No server? Run a Hub on this computer", create my account, and then copy hub-key/hub.key from ~/.config/Postern to a safe place.

Never:
- print, copy into chat, log or commit secrets: the master key, tokens, passwords;
- skip or weaken a checksum, signature or TLS verification, or run a downloaded script without showing it to me first;
- use sudo except to install the package;
- create my account, choose passwords for me, or enter mailbox credentials.

When something fails, explain the cause before you try a fix. Finish with a short report: what you installed, and what I still have to do.
```
:::

## What the agent will ask you

| Question | Why |
|---|---|
| Is this the right machine? | The Hub should run on a machine that stays on. |
| How do your devices reach the Hub? | Decides between Tailscale, a reverse proxy, Cloudflare Tunnel and LAN only, and with that `POSTERN_PUBLIC_URL`. See [Reaching your Hub](reach.md). |
| Which mailboxes? | Some providers need preparation, such as an app password or your own OAuth app. See [Connect mailboxes](providers.md). |

## What stays with you

- **Creating the admin account.** You open the setup page, enter the setup code and choose
  your password. The agent only tells you where.
- **The master key backup.** The agent gives you the command; you move the copy somewhere safe,
  apart from your data backups.
- **Mailboxes and devices.** You connect mailboxes and pair your phone in the apps.

## After the agent is done

Read its report, then check the result yourself:

::: os docker
```sh
cd /opt/postern
sudo docker compose ps
sudo docker compose exec hub postern-hub doctor
```
:::
::: os debian fedora raspi
```sh
systemctl status postern-hub --no-pager
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec /usr/local/bin/postern-hub doctor'
```
:::
::: os windows
In PowerShell as administrator:

```powershell
Get-Service PosternHub
& "C:\Program Files\Postern Hub\postern-hub.exe" doctor
```
:::
::: os desktop
Open Postern and choose **No server? Run a Hub on this computer**. The setup page opens in the
app window.
:::

Then continue with [step 5 of the setup guide](setup.md#5-create-your-admin-account).

## Writing your own prompt

If you adapt the prompt, keep its three parts: what to ask first, the order of steps with a
check after each, and the list of things never to do. [For AI agents](agents.md) has the facts
an agent needs (paths, commands, invariants) in one page, and every page of these docs is
available as Markdown at its address with `.md`, so an agent can read exactly what you read.
