# Releasing Postern

For the people who publish releases. How updates work for users is in [docs/updates.md](../updates.md); the
contract every part follows (feed layout, manifest, signatures, targets) is [UPDATES.md](UPDATES.md).

## One command

First add the version to the website's changelog (`apps/site/src/content/changelog.{en,de}.html`): every release
links to `https://posternmail.app/changelog/#<version>`.

```bash
pnpm release 0.9.0 --dry-run      # build, sign and verify everything into a local feed folder; publishes nothing
pnpm release 0.9.0                # the release: builds, verifies, asks once, then publishes
pnpm release 0.9.1-beta.1 --channel beta
```

`scripts/release/release.mjs` runs on the owner's Mac. Steps, in order:

| Step | What | Where |
|---|---|---|
| Checks | clean tree, on `main`, version is semver and newer than the feed's, tag not taken, signing key present **and** equal to `deploy/updates/update-signing.pub`, tools there (also on `atelier-linux` and `atelier-win`); for a real release also `gh` (with `write:packages`) and the wrangler login (it reads the bucket) | this Mac |
| Tests | `go test ./...` (hub), vitest (`@postern/core`, `@postern/web`), the desktop tests, the release tooling and Worker tests | this Mac |
| Version | `apps/web` and `apps/desktop` `package.json`; commit `release: <v>` and tag `v<v>` (local). The Hub gets it through `-ldflags` from the tag, the Mac app from `package.sh <v>` (MARKETING_VERSION), Windows from `package.ps1 -Version`. `apps/mobile` is not part of it (App Store). | this Mac |
| Hub | the repo synced with rsync to `~/postern-release` on `atelier-linux`, then `scripts/release/linux-build.sh`: GoReleaser builds the archives (linux and darwin, amd64 and arm64), `.deb` and `.rpm`, the relay; copied back with rsync | `atelier-linux` |
| Images | `postern-hub` and `postern-relay`, amd64 and arm64, built with `docker buildx` from the binaries above (`deploy/docker/Dockerfile.goreleaser`), loaded into Docker there | `atelier-linux` (arm64 runs emulated) |
| Linux app | `apps/desktop`: AppImage and `.deb`, x64 and arm64, with the Hub binary bundled; copied back with rsync | `atelier-linux` |
| Mac app | `apps/mac/scripts/package.sh <v> <outdir>`: universal, Developer ID, notarized (profile `atelier-notary`), stapled DMG and update zip | this Mac |
| Windows | `apps/windows/scripts/sync-to-windows.sh --with-hub` to `C:/build/postern-release` on `atelier-win`, then `package.ps1 -Version <v> -OutDir …` over ssh, the installers copied back with scp | `atelier-win` |
| Feed | every package copied to `feed/<channel>/<v>/`, signed (`<file>.sig`), `feed/<channel>/latest.json` written, `deploy/install.sh` copied to `feed/install.sh` | this Mac |
| Verify | every manifest entry's size, sha512 and signature, against the **public key in the repository** (not the private key that signed it); every file in the folder is in the manifest; a real release must have every target | this Mac |
| **The question** | what will be pushed and published; type `publish` (`--yes` skips it) | |
| Publish | 1. images pushed (`:<v>`, and for stable `:<major>.<minor>`, `:<major>`, `:latest`), the Hub image's digest added to `latest.json` as `hub-image.digest` 2. packages and their `.sig` to the bucket 3. `install.sh` 4. `<channel>/latest.json` **last** (and `beta/latest.json` too when beta's is older) 5. `git push` of `main` and the tag 6. the GitHub release on `TheOriUHD/postern` with the same files (plus `checksums.txt` and the relay archives) 7. a check of the live feed | |

The three machines build side by side: `atelier-linux` the Hub first, then the images and the Linux app (the Linux app
bundles the Hub and the images are made from it); this Mac the Mac app; `atelier-win` the Windows installers. Nothing
is published before the question; only the sources go to the two build machines. The images are pushed from
`atelier-linux`: the release signs Docker in there with `gh auth token` on stdin, pushes, and signs out again, and the
images are removed from it at the end (also after a dry run).

Flags: `--dry-run`, `--channel stable|beta` (a prerelease version only goes to beta), `--skip
tests,hub,images,linux,mac,windows`, `--yes`, `--notes <url>` (default
`https://posternmail.app/changelog/#<v>`), `--notarize` (dry runs sign the Mac app without notarizing it,
unless this is given). `pnpm release --help` prints them.

**Logs:** `~/.postern-release/logs/<version>-<time>/`, one file per step (`release.log` is the summary). The signing
key is never printed or logged. **Built files:** `~/.postern-release/builds/<version>[-dry-run]/`, with `feed/` in
the bucket's layout. A dry run removes the images it built; delete the `builds/` folder when you are done with it
(about 1 GB per version).

**A release that stopped** (a failed build, Apple still notarizing) continues when you run the same command again:
it finds its own commit and tag at `HEAD` and keeps them, and `package.sh` picks its notarization up where it was.
To abandon it instead: `git tag -d v<v> && git reset --hard HEAD~1`.

**A dry run** writes nothing in the working tree (the version is passed to the builds), works on any branch and
with uncommitted changes (it says so), and skips a part whose script is missing or whose machine doesn't answer,
with a message. A real release stops instead (or pass `--skip <part>`: that part's clients then get no update this
release).

### Try a feed locally

```bash
pnpm release 0.9.0 --dry-run
node scripts/release/verify-feed.mjs ~/.postern-release/builds/0.9.0-dry-run/feed           # the same check, again
node scripts/release/publish-feed.mjs ~/.postern-release/builds/0.9.0-dry-run/feed --version 0.9.0 \
  --local --persist-to /tmp/postern-r2                                                      # wrangler dev's local R2
cd deploy/cloudflare && npx wrangler@4 dev --local --persist-to /tmp/postern-r2 --port 8787
curl -I http://localhost:8787/download/linux-x64-appimage
```

An app or Hub pointed at it with `POSTERN_UPDATE_FEED=http://localhost:8787` updates from it.

### Check the live feed

```bash
node scripts/release/verify-feed.mjs https://updates.posternmail.app --channel stable   # downloads every file once
```

### Take a release back

Clients never install an older version, so a broken release is fixed with a newer one. To stop a release from
spreading while you make that, put the previous manifest back (the release's GitHub assets have every
`latest.json`):

```bash
cd deploy/cloudflare
npx wrangler@4 r2 object put postern-releases/stable/latest.json --file <previous latest.json> --content-type application/json --remote
```

## One-time setup

### 1. The update-signing key: back it up

The key pair exists: `~/.postern-release/update-signing.key` (private, PKCS#8 PEM, mode 600) and
`deploy/updates/update-signing.pub` (public, built into every client). **If the private key is lost, installed apps
and Hubs can never be updated again**: people would have to install a new build with a new key by hand. If it
leaks, anyone who also controls the feed can ship updates.

- Store a copy offline and one in the password manager (as a secure note: the file is 3 lines).
- Check a copy: `node -e "const c=require('crypto');const k=c.createPrivateKey(require('fs').readFileSync(process.argv[1],'utf8'));console.log(c.createPublicKey(k).export({format:'der',type:'spki'}).subarray(12).toString('base64'))" <file>`
  prints the public key; it must equal `deploy/updates/update-signing.pub`.
- For the GitHub fallback only: the key's text as the repository secret `UPDATE_SIGNING_KEY`
  (`gh secret set UPDATE_SIGNING_KEY < ~/.postern-release/update-signing.key`). Optional; without it the fallback
  attaches unsigned packages.

### 2. Cloudflare: the bucket and the Worker

You need the Cloudflare account that has the zone `posternmail.app`. Wrangler runs through `npx`; nothing is
installed globally.

```bash
cd deploy/cloudflare
npx wrangler@4 login                                   # opens the browser once
npx wrangler@4 r2 bucket create postern-releases
npx wrangler@4 deploy                                  # creates updates.posternmail.app (DNS record + certificate)
curl -sI https://updates.posternmail.app/      # 200, the download page ("Nothing published yet")
```

The Worker's route is a **custom domain** in `wrangler.toml`, so `wrangler deploy` makes the DNS record and the
certificate itself; `postern-updates` is a first-level subdomain, which the zone's Universal SSL certificate covers.
Leave the bucket **private** (no public `r2.dev` access): everything goes through the Worker.

**Without the custom domain** (another account, or to try it first): set `workers_dev = true` and remove `routes` in
`wrangler.toml`, deploy, and the feed is `https://postern-updates.<account-subdomain>.workers.dev`. Clients and the
release script take that address from `POSTERN_UPDATE_FEED`; the built-in default stays the custom domain, so a
release for everyone needs it.

The Worker only reads R2 (at most two reads a request) and has no other bindings or secrets; Hubs ask it every
10 minutes, which stays far inside the free tier. Its tests: `node --test deploy/cloudflare/src/*.test.mjs`.
Redeploy it (`npx wrangler@4 deploy`) when `deploy/cloudflare/src` or `wrangler.toml` changes; the release command
doesn't deploy it.

### 3. ghcr.io for the images

```bash
gh auth refresh -s write:packages
```

That is all: the release signs Docker on `atelier-linux` in with this token for the pushes and out again.

After the **first** push, make both packages public, or Hubs can't pull them (packages of a private repository start
private): GitHub › your profile › Packages › `postern-hub` › Package settings › Change visibility › Public; the same
for `postern-relay`.

### 4. This Mac

- **Go** (`hub/go.mod`'s version), **Node 24** and **pnpm** (`package.json`'s `packageManager`), `pnpm install` done.
- No Docker or GoReleaser needed here any more: both run on `atelier-linux`.
- **gh** signed in with access to `TheOriUHD/postern` (`gh auth status`).
- **Mac signing**: the Developer ID Application certificate in the login keychain and the notarization login saved
  as the keychain profile **`atelier-notary`** (both are there). Another profile: `APPLE_KEYCHAIN_PROFILE`. Keep the
  screen unlocked while notarizing (a locked keychain can't be read).

### 5. The Linux build machine

`atelier-linux` (Ubuntu 24.04, x86_64, user `builder`), reached by `ssh atelier-linux` with a key, with Go in
`/usr/local/go`, GoReleaser in `~/.local/bin` (the same version as on the Mac before: `goreleaser --version`), Node 24,
pnpm, rsync and Docker with buildx and arm64 emulation (`docker run --rm --platform linux/arm64 alpine uname -m` prints
`aarch64`). Releases build in `~/postern-release` (`POSTERN_RELEASE_LINUX_ROOT`; its `node_modules` is kept between
releases) into `~/postern-release-out/<v>`. The machine is shared with other projects: nothing outside those two
folders is touched. Another machine: `POSTERN_RELEASE_LINUX=<ssh host>`.

### 6. The Windows build machine

`atelier-win`, reached by `ssh atelier-win` with a key (PowerShell as the default shell), with the .NET 10 SDK, Go
and Inno Setup 6 (`apps/windows/scripts/package.ps1` lists them). Releases build in `C:/build/postern-release`
(`POSTERN_RELEASE_WINDOWS_ROOT`), apart from `C:/build/postern` where the app is developed. Another machine:
`POSTERN_RELEASE_WINDOWS=<ssh host>`.

## The GitHub workflow (fallback)

`.github/workflows/release.yml` is started by hand (Actions › Release (fallback) › Run workflow, with an existing
tag). It builds the Hub, the relay and their images with GoReleaser (and pushes the images, cosign-signed), and the
Linux app, and attaches them (with `.sig` files when `UPDATE_SIGNING_KEY` is set) to the GitHub release. It does
**not** touch the feed and has no Mac or Windows builds. To put its files on the feed from a Mac, download the
release's assets into a folder and run the feed steps by hand:

```bash
gh release download v0.9.0 --repo TheOriUHD/postern --dir assets --pattern '*.AppImage' --pattern '*.deb' --pattern '*.rpm' --pattern 'postern-hub_*.tar.gz'
node scripts/release/make-feed.mjs assets --version 0.9.0 --out feed     # signs again, writes stable/latest.json
node scripts/release/verify-feed.mjs feed
node scripts/release/publish-feed.mjs feed --version 0.9.0
```

## Files

| File | |
|---|---|
| `scripts/release/release.mjs` | the command |
| `scripts/release/manifest.mjs` | targets, versions, `writeFeed`, `verifyFeed` |
| `scripts/release/signing.mjs` | the key, the signed message, sign and verify |
| `scripts/release/publish-feed.mjs` | upload order to R2 (also `--local` for wrangler dev) |
| `scripts/release/verify-feed.mjs` | the check, for a folder or the live feed |
| `scripts/release/versions.mjs` | the version in the package files |
| `scripts/release/sign-files.mjs` | `.sig` files for a folder (the workflow) |
| `scripts/release/make-feed.mjs` | a feed folder from packages built elsewhere |
| `scripts/release/release-lib.test.mjs` | their tests (`pnpm test:release`, with the Worker's) |
| `deploy/cloudflare/` | the Worker (`src/index.js`, `src/feed.js`, tests) and `wrangler.toml` |
| `deploy/updates/update-signing.pub` | the public key |
| `.goreleaser.yaml` | Hub and relay builds |
| `apps/desktop/electron-builder.yml` | the Linux packages |
| `apps/desktop/scripts/update-e2e.sh` | the Linux updater end to end in Docker (A → B for the .deb and the AppImage, and a refused bad signature); needs several GB free, watch the disk |
