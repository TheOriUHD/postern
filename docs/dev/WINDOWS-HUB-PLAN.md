# The Hub on Windows (plan)

Goal: a Hub on Windows Server (2019, 2022, 2025) or Windows 10 1809+/11 that is set up and kept
up to date like a Linux one: one installer command, a real Windows service, the key readable
only by the Hub, self-updates with rollback, and the same access choices as on Linux.

Before this: every release built `postern-hub_<v>_windows_amd64.zip`. It runs (checked on Server
2025 with 0.9.7) but only in a console window. It had no service, no installer and no self-update,
and its `doctor` and Status page reported the key file as readable by everyone, because Go
reports Windows files as mode 0666.

## Layout (the contract between installer, Hub and helper)

| What | Where |
| --- | --- |
| Program | `%ProgramFiles%\Postern Hub\postern-hub.exe` |
| Settings | `%ProgramData%\Postern\Hub\hub.env` (same names as `/etc/postern/hub.env`) |
| Data | `%ProgramData%\Postern\Hub\data` |
| Master key | `%ProgramData%\Postern\Hub\key\hub.key` |
| Logs | `%ProgramData%\Postern\Hub\logs\hub.log` (rotated at 20 MB, 3 kept) |
| Update helper | `%ProgramData%\Postern\Hub\update-helper` (`result.json`, `postern-hub.prev.exe`) |
| Installer state | `%ProgramData%\Postern\Hub\install.json`, log `install.log` |
| Caddy (domain mode) | `%ProgramData%\Postern\Caddy`, service PosternCaddy (`NT SERVICE\PosternCaddy`) |

Services:

- **PosternHub** ("Postern Hub"): `"<program>" serve`, account `NT SERVICE\PosternHub` (a virtual
  account: no password, no rights beyond what the ACLs below give), automatic (delayed) start,
  restarted by Windows after a crash (3 tries, 10 s apart).
- **PosternHubUpdate** ("Postern Hub updates"): `"<program>" update-apply`, LocalSystem, started on
  demand only. Its security descriptor also lets the PosternHub service SID start it and query it
  (`RPLCLORC`), and nothing else. It is the Windows `postern-hub-update.path` +
  `postern-hub-update.service`.

ACLs (inheritance off on the base folder). `%ProgramData%\Postern` itself is locked too (SYSTEM
and Administrators full, Users may only list it), so no ordinary user can create it first and
swap `Hub` underneath the LocalSystem helper:

| Folder | SYSTEM, Administrators | NT SERVICE\PosternHub |
| --- | --- | --- |
| `Postern\Hub` (and `hub.env`, `install.json`) | Full | Read |
| `data`, `key`, `logs` | Full | Modify |
| `update-helper` | Full | Read |

`hub.env` keys the installer writes: `POSTERN_DATA_DIR`, `POSTERN_KEY_FILE`, `POSTERN_LISTEN`,
`POSTERN_PUBLIC_URL`, `POSTERN_TRUST_PROXY`, `POSTERN_CLIENT_IP_HEADER` and
`POSTERN_TRUSTED_PROXIES` (cloudflare), and `POSTERN_SELF_UPDATE=windows`.

## The Hub (Go)

- `internal/winsvc`: runs a command under the Service Control Manager (`svc.Run`), stopping it
  on Stop/Shutdown. In service mode stderr goes to the log file. On other systems nothing
  changes.
- Env file: `--env-file PATH`, or `POSTERN_ENV_FILE`. On Windows the default is
  `%ProgramData%\Postern\Hub\hub.env` when it exists, for `serve`, `update-apply` and the admin
  commands (`doctor`, `setup-code`, `backup`…), so an administrator's PowerShell sees the same
  Hub as the service. Never for `engine` or the desktop app's built-in Hub. Values already in the
  environment win.
- File privacy (`internal/fsperm`): `Private(path)` is mode `&0o077 == 0` on Unix. On Windows it
  reads the DACL: private when no ACE grants read to anyone but SYSTEM, Administrators, the
  owner, the current user or a service SID (`S-1-5-80-…`). `MakePrivate(path)` sets that DACL
  (protected: SYSTEM, Administrators, the current user). `doctor`, the Status warnings and
  `vault.WriteKeyFile` use these. The advice differs per OS (chmod vs. run the installer again).
- Free disk space on Windows (`GetDiskFreeSpaceEx`).
- Updates:
  - `ArchiveName` is `.zip` for Windows. `ExtractBinary` reads a zip too, and takes
    `postern-hub.exe`.
  - `MethodWindows` applies when `POSTERN_SELF_UPDATE=windows`, on Windows, as a service, with
    an absolute exe path.
  - The Hub's side is the systemd installer with the target `hub-windows-<arch>`. After writing
    `request.json` it starts PosternHubUpdate. The helper folder is the Windows one.
  - The helper on Windows:
    - checks the request exactly as on Linux;
    - requires that it runs as LocalSystem and that the binary's owner is SYSTEM, Administrators
      or TrustedInstaller;
    - stops PosternHub, then moves the running exe aside (Windows allows renaming a running image,
      not overwriting it) and writes the new one;
    - starts PosternHub and waits for `running.json` of the new version;
    - on failure: stops the Hub, puts the old exe back, starts it, and writes the reason;
    - cleans up leftover `.old` files on its next run;
    - refuses a program for another processor (the PE header's machine type) before the swap;
    - holds `<data>\update` open so it can't be swapped for a junction, and refuses links.
  - HowTo texts for Windows: the installer's `-Update` command.
- Release build: windows/arm64 as well as amd64.

## The installer (`deploy/install.ps1`)

`irm https://updates.posternmail.app/install.ps1 | iex` in PowerShell as administrator; with
options: `& ([scriptblock]::Create((irm https://updates.posternmail.app/install.ps1))) -Update`.
PowerShell 5.1 (Server 2019's) and 7.

- Same flow and wording as `install.sh`: Machine, Access, Options, Review, then steps.
  - Access: lan (with a firewall rule for Domain and Private networks), proxy (this machine or
    elsewhere), tailscale (installs the MSI if missing, `tailscale serve --bg`), cloudflare
    (installs cloudflared's MSI if missing, `cloudflared service install TOKEN`), domain (Caddy
    for Windows as a service, firewall for 80 and 443).
  - Options: port, channel, version.
  - Parameters mirror the Linux flags: `-Access -Address -Domain -Email -ProxyElsewhere
    -TunnelToken -Port -Channel -Version -Yes -Update -Uninstall -Help`.
- Download: `latest.json` from the feed, then target `hub-windows-amd64|arm64`.
  - The Ed25519 signature is checked over `postern-update:v1\n<file>\n<sha512>`, with a small
    C# verifier (System.Numerics; PowerShell has no Ed25519), then the size and sha512.
- Install: create the services and the ACLs, write `hub.env`, start the Hub, wait for
  `/api/v1/info`, show the setup code and the address, and save `install.json`.
- Update: stop the Hub, swap the exe (keeping the old one), start, check health; roll back on
  failure. It also brings an older Windows install to this layout.
- Uninstall: removes the services, firewall rules and program folder, and keeps the data
  (prints how to delete it).

## Release and feed

- `.goreleaser.yaml`: windows/arm64 too.
- `manifest.mjs` gets the targets `hub-windows-amd64` and `hub-windows-arm64` (`.zip`). They are
  required from now on.
- `install.ps1` goes into the feed next to `install.sh`. The feed Worker serves `/install.ps1`
  (`text/plain`), and the download page mentions it.
- Docs: requirements, setup (a Windows section), faq, upgrades, configuration (`POSTERN_ENV_FILE`),
  `docs/updates.md`, README.

## Test (Windows Server 2025, atelier-win, fake data only)

1. Install with `-Yes -Access lan`. Check: services, their accounts, ACLs (`icacls`), the
   firewall rule, the setup code, and that sign-up works.
2. `doctor` as administrator: key private, disk space shown.
3. Self-update: point the Hub at a local test feed (`POSTERN_UPDATE_FEED`) with a newer test
   version signed with a test key (a test build with that key built in). Update Now → new version
   running. A broken new version → rolled back, with the reason shown.
4. `-Update` and `-Uninstall` from the installer.
5. Reboot survival (the service starts by itself), if the box can be rebooted.
