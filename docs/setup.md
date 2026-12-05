---
description: Install the Postern Hub step by step with Docker Compose, on Debian, Ubuntu, Fedora or Raspberry Pi OS with systemd, or inside the desktop app, then create your account and back up the key.
sidebar: Setup guide
os: [docker, debian, fedora, raspi, desktop]
---

# Setup guide

This guide takes you from an empty machine to a running Hub with your admin account, a backed-up
master key and a plan for how your devices reach it. It takes 20 to 40 minutes, most of it
waiting for builds.

Choose how you want to run the Hub in the selector above. Every command on this page, and on
the other pages of these docs, follows that choice.

| Method | Good for |
|---|---|
| **Docker Compose** | Most servers. One folder, two volumes, nothing else on the host. Recommended. |
| **Debian and Ubuntu**, **Fedora and RHEL** | A Linux server or VM where you prefer a plain binary and a systemd service. |
| **Raspberry Pi OS** | A Raspberry Pi 4 or 5 at home, with the 64-bit system. |
| **Desktop app (built-in Hub)** | Trying Postern on one computer. The Hub runs only while the app is open and only that computer can reach it. |

> [!IMPORTANT]
> **No releases are published yet.** There are no prebuilt binaries, packages, container images
> or signed installers. This guide builds everything from the source code, which is the way
> that works today. When releases exist, the shorter paths are described in
> [Once releases exist](#once-releases-exist).

If you would rather have an AI coding agent do this for you, see
[Set up with an AI agent](setup-with-ai.md).

## Before you start

::: os docker
You need:

- A Linux machine that stays on (amd64 or arm64), with at least 2 GB of RAM for the build and
  a few GB of free disk space.
- **Docker Engine 23 or newer with the Compose plugin.** Install it with Docker's own
  instructions for your distribution: https://docs.docker.com/engine/install/. The Docker
  packages that some distributions ship are often too old or lack the Compose plugin.
- **Git.**
- A user that may run `docker`. The commands below run `docker` without `sudo`, which works
  when your user is in the `docker` group (Docker's
  [post-install steps](https://docs.docker.com/engine/install/linux-postinstall/)). If it is
  not, put `sudo` in front of every `docker` command.

Docker Desktop on macOS or Windows can run the same Compose file for testing, but the
supported server platform is Linux.
:::
::: os debian
You need:

- Debian 12 or newer, or Ubuntu 22.04 or newer, on amd64 or arm64, running systemd.
- At least 2 GB of RAM for the build (the web app is built with Node.js), and a few GB of free
  disk space.
- A user with `sudo` rights. Run the commands as that user, not as root: `sudo` appears
  exactly where root is needed.
:::
::: os fedora
You need:

- Fedora 40 or newer, or RHEL 9, Rocky Linux 9 or AlmaLinux 9, on amd64 or arm64.
- At least 2 GB of RAM for the build, and a few GB of free disk space.
- A user with `sudo` rights. Run the commands as that user, not as root.

SELinux can stay enforcing: the files are installed in places that get the right labels
automatically.
:::
::: os raspi
You need:

- A Raspberry Pi 4 or 5 with at least 4 GB of RAM (2 GB works for running the Hub, but the
  build may run out of memory).
- **Raspberry Pi OS 64-bit** (Bookworm or newer). The 32-bit system is not supported.
- A good SD card or, better, a USB SSD. The Hub writes its database often.
- A user with `sudo` rights (the user you created in Raspberry Pi Imager).

Building on the Pi takes 10 to 20 minutes. If you have a faster Linux or macOS computer, you
can build there instead: see [step 3](#3-build-the-hub).
:::
::: os desktop
You need a macOS, Windows or Linux computer, about 5 GB of free disk space and the developer
tools below. The built-in Hub:

- runs only while the desktop app is open, so rules, snoozes and send later only run then;
- listens on `127.0.0.1` only, so your phone and other computers cannot reach it;
- keeps its data in the app's data folder.

It is a good way to try Postern. When you want your phone too, move to a server later: see
[Backups and restore](admin/backups.md).
:::

## 1. Install the tools

::: os docker
Install Git with your distribution's package manager, for example:

```sh
sudo apt install -y git
```

On Fedora and RHEL use `sudo dnf install -y git`.

> **Check:** both commands print a version.
>
> ```sh
> git --version
> docker compose version
> ```

> **If it did not work:** `docker: 'compose' is not a docker command` means the Compose plugin
> is missing: install `docker-compose-plugin` from Docker's repository. `permission denied
> while trying to connect to the Docker daemon socket` means your user is not in the `docker`
> group: add it with `sudo usermod -aG docker "$USER"`, then log out and back in.
:::
::: os debian raspi
The build needs Git, Go 1.27 or newer and Node.js 24 with pnpm. The versions in the Debian and
Ubuntu repositories are too old, so Go and Node.js come from their official downloads, checked
against their published SHA-256 checksums.

```sh
sudo apt update
sudo apt install -y git curl ca-certificates jq xz-utils tar
```

Find out which processor you have, then install Go. The download's checksum is compared with
the one go.dev publishes before anything is unpacked.

```sh
case "$(uname -m)" in
  x86_64) GOARCH=amd64; NODEARCH=x64 ;;
  aarch64) GOARCH=arm64; NODEARCH=arm64 ;;
  *) echo "Unsupported processor: $(uname -m)" ;;
esac
cd /tmp
GO_JSON=$(curl -fsSL 'https://go.dev/dl/?mode=json')
GO_FILE=$(echo "$GO_JSON" | jq -r --arg a "$GOARCH" '.[0].files[] | select(.os == "linux" and .arch == $a and .kind == "archive") | .filename')
GO_SHA=$(echo "$GO_JSON" | jq -r --arg f "$GO_FILE" '.[0].files[] | select(.filename == $f) | .sha256')
curl -fsSLO "https://go.dev/dl/$GO_FILE"
echo "$GO_SHA  $GO_FILE" | sha256sum --check && sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf "$GO_FILE"
```

Then Node.js 24, the same way:

```sh
cd /tmp
NODE_DIST=https://nodejs.org/dist/latest-v24.x
curl -fsSLO "$NODE_DIST/SHASUMS256.txt"
NODE_FILE=$(grep -o "node-v24[0-9.]*-linux-$NODEARCH.tar.xz" SHASUMS256.txt | head -n 1)
curl -fsSLO "$NODE_DIST/$NODE_FILE"
grep " $NODE_FILE\$" SHASUMS256.txt | sha256sum --check && sudo mkdir -p /usr/local/lib/nodejs && sudo tar -C /usr/local/lib/nodejs --strip-components=1 --no-same-owner -xJf "$NODE_FILE"
sudo /usr/local/lib/nodejs/bin/corepack enable
```

Put both on your `PATH`, now and for future shells:

```sh
echo 'export PATH="$PATH:/usr/local/go/bin:/usr/local/lib/nodejs/bin"' >> ~/.bashrc
export PATH="$PATH:/usr/local/go/bin:/usr/local/lib/nodejs/bin"
```

> **Check:** each line prints `OK`, and the versions are Go 1.27 or newer, Node.js v24 and
> pnpm 11.
>
> ```sh
> go version
> node --version
> pnpm --version
> ```
>
> The first `pnpm` call may ask to download pnpm: answer `Y`.

> **If it did not work:** `sha256sum` printing `FAILED` means the download is damaged or not
> what was published. Nothing was installed. Delete the file in `/tmp` and run the block
> again; never skip the check. "Unsupported processor" on a Raspberry Pi means a 32-bit
> system: install Raspberry Pi OS 64-bit. `jq: command not found` means the first `apt` or
> `dnf` line did not finish.
:::
::: os fedora
The build needs Git, Go 1.27 or newer and Node.js 24 with pnpm. Go and Node.js come from their
official downloads, checked against their published SHA-256 checksums, so the version does not
depend on your release.

```sh
sudo dnf install -y git curl jq xz tar
```

Find out which processor you have, then install Go. The download's checksum is compared with
the one go.dev publishes before anything is unpacked.

```sh
case "$(uname -m)" in
  x86_64) GOARCH=amd64; NODEARCH=x64 ;;
  aarch64) GOARCH=arm64; NODEARCH=arm64 ;;
  *) echo "Unsupported processor: $(uname -m)" ;;
esac
cd /tmp
GO_JSON=$(curl -fsSL 'https://go.dev/dl/?mode=json')
GO_FILE=$(echo "$GO_JSON" | jq -r --arg a "$GOARCH" '.[0].files[] | select(.os == "linux" and .arch == $a and .kind == "archive") | .filename')
GO_SHA=$(echo "$GO_JSON" | jq -r --arg f "$GO_FILE" '.[0].files[] | select(.filename == $f) | .sha256')
curl -fsSLO "https://go.dev/dl/$GO_FILE"
echo "$GO_SHA  $GO_FILE" | sha256sum --check && sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf "$GO_FILE"
```

Then Node.js 24, the same way:

```sh
cd /tmp
NODE_DIST=https://nodejs.org/dist/latest-v24.x
curl -fsSLO "$NODE_DIST/SHASUMS256.txt"
NODE_FILE=$(grep -o "node-v24[0-9.]*-linux-$NODEARCH.tar.xz" SHASUMS256.txt | head -n 1)
curl -fsSLO "$NODE_DIST/$NODE_FILE"
grep " $NODE_FILE\$" SHASUMS256.txt | sha256sum --check && sudo mkdir -p /usr/local/lib/nodejs && sudo tar -C /usr/local/lib/nodejs --strip-components=1 --no-same-owner -xJf "$NODE_FILE"
sudo /usr/local/lib/nodejs/bin/corepack enable
```

Put both on your `PATH`, now and for future shells:

```sh
echo 'export PATH="$PATH:/usr/local/go/bin:/usr/local/lib/nodejs/bin"' >> ~/.bashrc
export PATH="$PATH:/usr/local/go/bin:/usr/local/lib/nodejs/bin"
```

> **Check:** each line prints `OK`, and the versions are Go 1.27 or newer, Node.js v24 and
> pnpm 11.
>
> ```sh
> go version
> node --version
> pnpm --version
> ```
>
> The first `pnpm` call may ask to download pnpm: answer `Y`.

> **If it did not work:** `sha256sum` printing `FAILED` means the download is damaged or not
> what was published. Nothing was installed. Delete the file in `/tmp` and run the block
> again; never skip the check. "Unsupported processor" on a Raspberry Pi means a 32-bit
> system: install Raspberry Pi OS 64-bit. `jq: command not found` means the first `apt` or
> `dnf` line did not finish.
:::
::: os desktop
Install these with their official installers:

- **Git**: https://git-scm.com/downloads. On Windows, Git for Windows also gives you **Git
  Bash**: run every command below in Git Bash.
- **Go 1.27 or newer**: https://go.dev/dl/
- **Node.js 24**: https://nodejs.org/ (the LTS installer).
- On macOS, the command line tools: `xcode-select --install`.

Then turn on pnpm (it comes with Node.js through Corepack). On Windows run Git Bash as
administrator for this one command; on macOS and Linux use `sudo` if your Node.js was
installed system-wide:

```sh
corepack enable
```

> **Check:** each command prints a version: Go 1.27 or newer, Node.js v24, pnpm 11.
>
> ```sh
> git --version
> go version
> node --version
> pnpm --version
> ```

> **If it did not work:** "command not found" right after installing usually means the
> terminal was open before the installer ran. Open a new terminal. If `pnpm` asks whether to
> download pnpm, answer `Y`.
:::


## 2. Get the source code

::: os docker
The source goes in `~/postern-src`. The Compose project you run later gets its own folder,
`~/postern`.

```sh
git clone https://github.com/TheOriUHD/postern.git ~/postern-src
```

> **Check:** `ls ~/postern-src/deploy/docker` lists `Dockerfile` and `compose.yaml`.

> **If it did not work:** "Repository not found" or a password prompt means the repository is
> not reachable from this machine. Check the address and your network.
:::
::: os debian fedora raspi
```sh
git clone https://github.com/TheOriUHD/postern.git ~/postern
cd ~/postern
```

> **Check:** `ls scripts` lists `build-hub.sh`.

> **If it did not work:** "Repository not found" or a password prompt means the repository is
> not reachable from this machine. Check the address and your network.
:::
::: os desktop
```sh
git clone https://github.com/TheOriUHD/postern.git
cd postern
```

> **Check:** `ls apps/desktop` lists `package.json`.

> **If it did not work:** on Windows, make sure you are in Git Bash, not PowerShell or the
> Command Prompt.
:::

## 3. Build the Hub

::: os docker
Build the container image from the source. The Dockerfile builds the web app and the Hub
inside throwaway containers, so the host needs nothing but Docker. The tag
`ghcr.io/theoriuhd/postern-hub:local` is the name the Compose file uses with
`POSTERN_VERSION=local`.

```sh
cd ~/postern-src
docker build -f deploy/docker/Dockerfile -t ghcr.io/theoriuhd/postern-hub:local --build-arg VERSION="$(git describe --tags --always)" --build-arg COMMIT="$(git rev-parse HEAD)" .
```

This takes 5 to 15 minutes the first time.

> **Check:** the image exists and prints its version.
>
> ```sh
> docker image ls ghcr.io/theoriuhd/postern-hub
> docker run --rm ghcr.io/theoriuhd/postern-hub:local version
> ```

> **If it did not work:** "the --mount option requires BuildKit" means your Docker is older
> than version 23: update it. A build that stops during `pnpm install` or `go build` with a
> network error can simply be run again; finished stages are cached. "no space left on
> device" needs a few GB more free space, or `docker builder prune` to clear old build caches.
:::
::: os debian fedora
Install the web app's dependencies, then build. `scripts/build-hub.sh` builds the web app,
embeds it in the Hub and writes one static binary, `hub/bin/postern-hub`.

```sh
cd ~/postern
pnpm install --frozen-lockfile --filter "@postern/web..."
scripts/build-hub.sh
```

> **Check:** the binary runs and prints its version.
>
> ```sh
> hub/bin/postern-hub version
> ```

> **If it did not work:** `go is required` or `pnpm is required` means the `PATH` line from
> step 1 is missing in this shell: run the `export PATH=...` line again. A build that is
> killed without an error message ran out of memory: close other programs or add swap.
:::
::: os raspi
Install the web app's dependencies, then build. `scripts/build-hub.sh` builds the web app,
embeds it in the Hub and writes one static binary, `hub/bin/postern-hub`.

```sh
cd ~/postern
pnpm install --frozen-lockfile --filter "@postern/web..."
scripts/build-hub.sh
```

> **Check:** the binary runs and prints its version.
>
> ```sh
> hub/bin/postern-hub version
> ```

> **If it did not work:** `go is required` or `pnpm is required` means the `PATH` line from
> step 1 is missing in this shell: run the `export PATH=...` line again. A build that is
> killed without an error message ran out of memory: close other programs, add swap, or build
> on another computer as described below.

**Building on another computer.** On a faster Linux or macOS machine with the tools from step
1, clone the repository there and build for the Pi, then copy the binary over:

```sh
pnpm install --frozen-lockfile --filter "@postern/web..."
scripts/build-hub.sh --target linux/arm64
scp hub/bin/postern-hub-linux-arm64 pi@raspberrypi.local:postern-hub
```

On the Pi, clone the repository as in step 2 (the service file comes from it) and use
`~/postern-hub` instead of `hub/bin/postern-hub` in step 4.
:::
::: os desktop
Build the web app, the Hub for your computer and the desktop app with it. The last command
writes installers to `apps/desktop/release/`.

```sh
pnpm install
scripts/build-hub.sh --web-only
pnpm --filter @postern/desktop bundle-hub
pnpm --filter @postern/desktop dist
```

Then install your build: open the `.dmg` on macOS, run `Postern-Setup-<version>.exe` on
Windows, or install the `.deb`, `.rpm` or AppImage on Linux. The
[desktop app page](apps/desktop.md) lists every file and what macOS and Windows say about an
unsigned app.

> **Check:** `apps/desktop/release/` holds an installer for your system, and Postern opens
> after you install it.

> **If it did not work:** don't skip `bundle-hub`: without it the app has no built-in Hub and
> no mail engine. `go: command not found` means Go is not on the `PATH` of this terminal.
> More in [Desktop app](apps/desktop.md).
:::

## 4. Install and start the Hub

::: os docker
Create the Compose project. It holds only `compose.yaml` and `.env`; the data lives in two
Docker volumes.

```sh
mkdir -p ~/postern
cp ~/postern-src/deploy/docker/compose.yaml ~/postern/
cd ~/postern
printf 'POSTERN_VERSION=local\n' > .env
docker compose up -d
```

What you get:

- the Hub running as an unprivileged user (uid 10001) in a read-only container;
- the volume `postern_postern-data` (mounted at `/data`) for the database, the encrypted mail
  cache and backups;
- the volume `postern_postern-key` (mounted at `/key`) for the master key, kept apart on
  purpose;
- port 8080 published on `127.0.0.1` only. Nothing is reachable from your network yet.

> **Check:** after about 30 seconds the container is healthy and the Hub answers.
>
> ```sh
> docker compose ps
> curl -fsS http://127.0.0.1:8080/api/v1/info
> ```
>
> `docker compose ps` shows `(healthy)`, and `curl` prints JSON with `"setupRequired":true`.

> **If it did not work:** run `docker compose logs hub`. `pull access denied` or `manifest
> unknown` for `ghcr.io/theoriuhd/postern-hub` means Compose did not find your local image:
> check that `.env` contains `POSTERN_VERSION=local` and that step 3 finished. `port is
> already allocated` means something else uses port 8080: stop it, or set
> `POSTERN_BIND=127.0.0.1:8081` in `.env` and use that port below.
:::
::: os debian fedora raspi
Install the binary, create the `postern` system user, the configuration file and the data
folders, and install the hardened systemd service. These are the same steps the future
install script and packages perform.

```sh
cd ~/postern
sudo install -m 0755 hub/bin/postern-hub /usr/local/bin/postern-hub
sudo groupadd --system postern
sudo useradd --system --gid postern --home-dir /var/lib/postern --no-create-home --shell /usr/sbin/nologin --comment "Postern Hub" postern
sudo install -d -m 0750 -o root -g postern /etc/postern
sudo test -f /etc/postern/hub.env || sudo install -m 0640 -o root -g postern deploy/systemd/hub.env /etc/postern/hub.env
sudo install -d -m 0700 -o postern -g postern /var/lib/postern /var/lib/postern-key
sed 's|^ExecStart=/usr/bin/postern-hub|ExecStart=/usr/local/bin/postern-hub|' deploy/systemd/postern-hub.service | sudo tee /etc/systemd/system/postern-hub.service > /dev/null
sudo systemctl daemon-reload
sudo systemctl enable --now postern-hub
```

`groupadd` and `useradd` complain that the group or user already exists when you run this a
second time; that is harmless.

| What | Where |
|---|---|
| Binary | `/usr/local/bin/postern-hub` |
| Service | `/etc/systemd/system/postern-hub.service` |
| Configuration | `/etc/postern/hub.env` (root:postern, 0640) |
| Data | `/var/lib/postern` |
| Master key | `/var/lib/postern-key/hub.key`, created on the first start |

The Hub listens on `127.0.0.1:8080`. Nothing is reachable from your network yet.

> **Check:** the service is running and the Hub answers.
>
> ```sh
> systemctl status postern-hub --no-pager
> curl -fsS http://127.0.0.1:8080/api/v1/info
> ```
>
> `status` shows `active (running)`, and `curl` prints JSON with `"setupRequired":true`.

> **If it did not work:** read the log with `sudo journalctl -u postern-hub -n 50 --no-pager`.
> `status=203/EXEC` means systemd cannot find the binary: check that the `ExecStart` line in
> `/etc/systemd/system/postern-hub.service` says `/usr/local/bin/postern-hub`. `address already
> in use` means another program uses port 8080: set `POSTERN_LISTEN=127.0.0.1:8081` in
> `/etc/postern/hub.env` and restart. More in [Troubleshooting](troubleshooting.md).
:::
::: os desktop
Open Postern. On the connect screen, choose **No server? Run a Hub on this computer**. The app
starts the built-in Hub, picks a free port on `127.0.0.1`, and opens the Hub's setup in its
window.

> **Check:** the window shows the Hub's setup page with the step **Name your Hub**.

> **If it did not work:** if the link is missing, your build has no bundled Hub: repeat step 3
> with `bundle-hub`. If the window says the Hub could not start, **Open Log Folder** and read
> `hub.log`.
:::

## 5. Create your admin account

Whoever finishes the setup becomes the Hub's administrator. So that nobody else can do it
first, the setup asks for a **setup code** that only someone with access to the machine can
read. (Requests that come straight from the same machine, without a proxy in between, skip
it.)

::: os docker
Show the setup code:

```sh
cd ~/postern
docker compose exec hub postern-hub setup-code
```

Requests through Docker's port mapping do not count as "the same machine", so you will need
the code.
:::
::: os debian fedora raspi
Show the setup code:

```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub setup-code'
```

On RHEL and its rebuilds, `sudo` may not search `/usr/local/bin`: write
`/usr/local/bin/postern-hub` instead of `postern-hub` in commands like this one.
:::
::: os desktop
The built-in Hub is on your own computer, so it does not ask for a setup code.
:::

Next, open the setup page.

::: os docker debian fedora raspi
The Hub only listens on the machine itself, so:

- **If you have a browser on the Hub machine**, open `http://localhost:8080`.
- **On a server without a screen**, forward the port over SSH from your own computer, then
  open `http://localhost:8080` there:

  ```sh
  ssh -L 8080:127.0.0.1:8080 you@your-server
  ```

  Keep the SSH session open while you go through the setup.
:::
::: os desktop
The setup is already open in the app window.
:::

Then go through the three steps:

1. **Name your Hub**, for example "Smith family mail". Enter the setup code if it is asked for.
2. **Create your account**: your name, an email address and a password of at least 10
   characters. The email is your sign-in to the Hub; it does not have to be one of your
   mailboxes.
3. **Add a mailbox**. You can do this now or later. The Hub detects your provider from the
   address and shows the easiest way to connect it; see [Connect mailboxes](providers.md).

> **Check:** you see the inbox (empty until a mailbox is added) and **Settings → Admin**
> exists in the settings.

> **If it did not work:** "The setup code is wrong" means a typo, or an old code: run the
> setup-code command again and copy the current one. "Cross-origin request rejected" means the
> address in the browser and the Hub's idea of its address differ; during setup, use exactly
> `http://localhost:8080`. A page that never loads over SSH usually means the tunnel closed.

## 6. Back up the master key

The Hub encrypts your data with a master key that is created on the first start. Without it,
the data and every backup are unreadable, to a thief and to you. Copy it now, store it
somewhere else (a password manager works well), then delete the copy.

::: os docker
```sh
cd ~/postern
docker compose cp hub:/key/hub.key ./hub.key.backup
```

Move `hub.key.backup` off the machine, then delete it here with `rm hub.key.backup`.
:::
::: os debian fedora raspi
```sh
sudo install -m 0600 -o "$USER" /var/lib/postern-key/hub.key ~/hub.key.backup
```

Move `~/hub.key.backup` off the machine (for example with `scp`), then delete it here with
`rm ~/hub.key.backup`.
:::
::: os desktop
The key is `hub-key/hub.key` in the app's data folder:

| System | Folder |
|---|---|
| macOS | `~/Library/Application Support/Postern/hub-key/` |
| Windows | `%APPDATA%\Postern\hub-key\` |
| Linux | `~/.config/Postern/hub-key/` |

Copy `hub.key` from there to a safe place.
:::

> **Check:** you can find the key in its new place, and it is not in the same place as your
> data backups.

> **If it did not work:** "No such file" means the Hub has not started yet: finish step 4
> first. The key is created on the first start.

Backups of the data itself run every 24 hours by default. [Backups and
restore](admin/backups.md) explains how to copy them off the machine.

## 7. Decide how your devices reach the Hub

::: os docker debian fedora raspi
Right now only the machine itself can reach the Hub. That is deliberate: never publish the
Hub's plain HTTP port on the internet. Pick one way:

| Option | Good for | Guide |
|---|---|---|
| **Tailscale** | Most people. Nothing exposed publicly, HTTPS included, works on phones away from home. | [Tailscale](reach/tailscale.md) |
| **Reverse proxy and a domain** | A public HTTPS address (Caddy, nginx or Traefik). | [Reverse proxy](reach/reverse-proxy.md) |
| **Cloudflare Tunnel** | A public address without open ports. Cloudflare sees the traffic. | [Cloudflare Tunnel](reach/cloudflare.md) |
| **LAN only** | A desktop at home. No HTTPS, no passkeys, phones only sync at home. | [LAN only](reach/lan.md) |

Each guide ends with setting `POSTERN_PUBLIC_URL` to the address you use, and
`POSTERN_TRUST_PROXY=true` when something sits in front of the Hub. [Reaching your
Hub](reach.md) compares them in detail.
:::
::: os desktop
Nothing to do: the built-in Hub is only for this computer. To use your phone too, move to a
server later ([Backups and restore](admin/backups.md) explains moving the data and key).
:::

## 8. Secure your account

Your Hub account holds every mailbox, so give it more than a password. Once the Hub has its
final address, open **Settings → Security** and add a **passkey** (needs HTTPS or
`localhost`) or turn on **two-step verification** with an authenticator app. Passkeys are tied
to the address, so add them after step 7, not over the SSH tunnel. See
[Sign-in methods](admin/sign-in.md).

## 9. Add mailboxes and apps

- [Connect your mailboxes](providers.md): Gmail, Microsoft 365, iCloud, Yahoo, Fastmail, any
  IMAP server.
- [Use the web app](apps/web.md) at your Hub's address, or [the desktop app](apps/desktop.md).
- [Pair your phone](apps/pairing.md) by scanning a QR code.
- [Invite other people](admin/users.md) to your Hub.
- Run [doctor](admin/doctor.md) once to check the whole setup.

::: os docker
```sh
cd ~/postern
docker compose exec hub postern-hub doctor
```
:::
::: os debian fedora raspi
```sh
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub doctor'
```
:::
::: os desktop
The desktop app checks its built-in Hub itself. [Doctor](admin/doctor.md) shows how to run the
check by hand.
:::

## Once releases exist

These paths are prepared in the repository but **do not work yet**, because nothing has been
released. They are listed so you know what will change.

| Method | What it will be |
|---|---|
| Docker Compose | Download `deploy/docker/compose.yaml` and run `docker compose up -d`; the images `ghcr.io/theoriuhd/postern-hub` (amd64 and arm64) are pulled from GitHub's registry. Upgrades with `docker compose pull`. |
| Install script | `deploy/install.sh` downloads the release archive for your processor, verifies its SHA-256 checksum, and installs the binary, the `postern` user, `/etc/postern/hub.env` and the systemd service, like step 4 above. |
| Packages | `.deb` and `.rpm` packages that install `/usr/bin/postern-hub` and upgrade through `apt` or `dnf`. |
| Desktop app | Signed installers for macOS, Windows and Linux that update themselves. |

Releases will come with a `checksums.txt` signed with cosign. [Security](security.md) shows how
to verify it.

## What next

- [How Postern works](how-it-works.md) explains the parts you just installed.
- [Upgrades](admin/upgrades.md) shows how to update a Hub built from source.
- [Troubleshooting](troubleshooting.md) lists problems by symptom.
