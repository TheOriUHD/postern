# Updates and downloads: the shared scheme

Status: the contract every part follows (Mac app, Windows app, Linux app, Hub, release tooling,
download page). Written 2026-12-06. Modeled on Atelier's (`~/Developer/atelier/docs/updates.md`,
`deploy/cloudflare/`, `apps/desktop/src/update-signature.ts`), which works well in practice.

## The idea

Installed apps and Hubs update themselves: a newer version downloads quietly in the background
and installs on restart (apps) or when the Hub is quiet (Hub). Downloads and updates come from
one small static host we control, **not** from GitHub, so they work while the repository is
private. Only packages signed with our key are ever installed.

## The feed

- A Cloudflare **R2 bucket** `postern-releases` behind a **Worker** (`deploy/cloudflare/`),
  served at **`https://updates.posternmail.app`** (a first-level subdomain, so the
  zone's Universal SSL covers it). Everything reads that base URL from one constant per code
  base, overridable with the environment variable `POSTERN_UPDATE_FEED` (Debug builds and tests
  point it at a local folder served over HTTP).
- The Worker only serves static files (byte ranges, so downloads resume) and does no work per
  request: Hubs ask it every few minutes. It also answers `GET /download/<target>` with a 302 to
  the current stable file for that target, which is what the website's buttons link to.
- Layout:

  ```
  stable/latest.json                 the manifest (below); beta/latest.json the same for beta
  stable/<version>/<file>            the packages
  stable/<version>/<file>.sig        the signature of each package (also inside the manifest)
  ```

  A stable release is copied into `beta/` too when beta's is older, so beta never lags.

## The manifest: `<channel>/latest.json`

```json
{
  "schema": 1,
  "version": "0.9.0",
  "date": "2026-12-08T10:00:00Z",
  "notes": "https://posternmail.app/changelog/#0.9.0",
  "files": {
    "macos-universal-zip":  { "file": "0.9.0/Postern-0.9.0-mac.zip", "size": 0, "sha512": "<base64>", "sig": "<base64>" },
    "macos-universal-dmg":  { "file": "0.9.0/Postern-0.9.0.dmg", "size": 0, "sha512": "…", "sig": "…" },
    "windows-x64-setup":    { "file": "0.9.0/Postern-0.9.0-Setup-x64.exe", "size": 0, "sha512": "…", "sig": "…" },
    "windows-arm64-setup":  { "file": "0.9.0/Postern-0.9.0-Setup-arm64.exe", "size": 0, "sha512": "…", "sig": "…" },
    "linux-x64-appimage":   { "file": "0.9.0/Postern-0.9.0-x86_64.AppImage", "size": 0, "sha512": "…", "sig": "…" },
    "linux-x64-deb":        { "file": "…" },
    "linux-arm64-appimage": { "file": "…" },
    "linux-arm64-deb":      { "file": "…" },
    "hub-linux-amd64":      { "file": "0.9.0/postern-hub_0.9.0_linux_amd64.tar.gz", "size": 0, "sha512": "…", "sig": "…" },
    "hub-linux-arm64":      { "file": "…" },
    "hub-darwin-arm64":     { "file": "…" },
    "hub-darwin-amd64":     { "file": "…" },
    "hub-windows-amd64":    { "file": "0.9.8/postern-hub_0.9.8_windows_amd64.zip", "size": 0, "sha512": "…", "sig": "…" },
    "hub-windows-arm64":    { "file": "…" },
    "hub-image":            { "image": "ghcr.io/theoriuhd/postern-hub", "tag": "0.9.0", "digest": "sha256:<64 hex>" }
  }
}
```

`file` is relative to the channel folder. `hub-image.digest` is the multi-arch image's digest, added after the
image is pushed (not in a dry run's manifest); a Hub may pull `image@digest` to get exactly that image. A target that is missing simply has no update this
release. Clients ignore unknown targets and fields; `schema` changes only on a breaking change.

## Signing

- One **Ed25519** key pair. The private key never enters the repository:
  `~/.postern-release/update-signing.key` (PEM, PKCS#8) on the owner's Mac, or the text in
  `POSTERN_UPDATE_KEY_PEM` for CI. Losing it means installed apps can't be updated any more,
  so it has to be backed up.
- The **public key** (raw 32 bytes, base64) is built into every client and the Hub:

  `B1UalMWyB2gDdPELJLKxRioCWRKE8eopiGxyT+VNVpM=`

  It is also in `deploy/updates/update-signing.pub`.
- The signed message is the UTF-8 bytes of

  ```
  postern-update:v1\n<file name, no folder>\n<sha512 of the file, base64>
  ```

  and `sig` is the base64 Ed25519 signature over it. A client downloads the manifest, checks
  that the entry's `sig` verifies with the built-in key **before** downloading, downloads the
  file, checks size and sha512, and refuses anything else. Same idea as Atelier
  (`atelier-update:v1`), different prefix so keys and packages can't be mixed up.

## When clients check

- Apps: at start, then every 30 minutes, unless the person turned off "Check for updates
  automatically". A manual "Check for updates" is always there (app menu on Mac, Settings).
- Hub: every 10 minutes when "Update automatically" is on (on by default); always shows the
  newest version in Settings › Admin.
- Channel: `stable` by default, `beta` as an option (apps: Settings; Hub: admin setting).
- Version comparison is semver; a prerelease (`0.9.1-beta.1`) is only offered on `beta`.

## What updates itself, per part

| Part | How | Owner of the code |
|---|---|---|
| **Mac app, direct download** (Developer ID, notarized DMG) | Downloads `macos-universal-zip` in the background, verifies it, unpacks beside the app, swaps the bundle in when the app quits or on **Restart** (a helper script, as Atelier's `bundle-swap.ts`), checks the new bundle's code signature and Team ID before the swap. Needs to be in a writable place (Applications); otherwise it offers the DMG. | `apps/mac` |
| **Mac app, App Store** | Apple updates it; the updater is compiled out of the App Store build. | `apps/mac` |
| **Windows app** | Per-user installer (no admin rights). Downloads `windows-<arch>-setup` in the background, verifies it, and runs it silently when the app quits or on **Restart**. | `apps/windows` |
| **Linux app** (Electron, `apps/desktop`) | AppImage replaced in place; `.deb` downloaded, installed with `pkexec`. Uses the same manifest and signature check (not GitHub). | `apps/desktop` |
| **Hub, installed with the installer** (systemd) | Downloads `hub-linux-<arch>`, verifies it, swaps the binary through a small root helper (the Hub itself runs unprivileged), restarts, and rolls back if the new Hub doesn't come up healthy. Waits until it is quiet (no send or sync step in flight). | `hub/` |
| **Hub on Windows, installed with install.ps1** (Windows service) | Downloads `hub-windows-<arch>` (a .zip), verifies it, and starts the on-demand PosternHubUpdate service (LocalSystem), which checks it again, moves the running `.exe` aside, writes the new one, restarts the PosternHub service and rolls back if the new Hub doesn't come up healthy. Same quiet-time rule. See [WINDOWS-HUB-PLAN.md](WINDOWS-HUB-PLAN.md). | `hub/`, `deploy/install.ps1` |
| **Hub in Docker** | An `updater` service in the compose file pulls `hub-image:<version>` and recreates the Hub, as Atelier's. Without it: `docker compose pull && docker compose up -d`. | `hub/`, `deploy/docker` |
| **iPhone, iPad, Watch** | App Store only. | — |

The apps also compare their version with their Hub's and say so when the Hub is older than
what they need.

## Releasing (one command)

`pnpm release <version>` (`scripts/release/`): checks a clean tree, builds every part
(Mac here, Windows on `atelier-win`, Linux and the Hub with GoReleaser), signs every package,
writes `latest.json`, uploads to R2, pushes the Hub image before the manifest (so a Hub never
sees a version whose image isn't there yet), and creates the GitHub release with the same
files. It asks once before anything is published.
