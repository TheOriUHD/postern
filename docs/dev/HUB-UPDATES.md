# How the Hub updates itself

The Hub's part of [UPDATES.md](UPDATES.md) (the contract: feed, manifest, signing). Code:
`hub/internal/updates` (checks, installs, the root helper, the Docker updater),
`hub/internal/quiet` (what an install waits for), `apps/web/src/features/settings/Updates.tsx`
(Settings › Admin › Updates). Install files: `deploy/systemd/` (see its README) and
`deploy/docker/compose.yaml`.

## The loop

1. 20 seconds after start, then every 10 minutes, the Hub reads
   `<feed>/<channel>/latest.json` (`https://postern-updates.theoriginuhd.de`, or
   `POSTERN_UPDATE_FEED`; `POSTERN_UPDATE_FEED=off` turns checks off). The channel is the admin
   setting (`stable` by default, or `beta`); the newest version is always shown in Settings ›
   Admin › Updates, whatever else is set.
2. A version is offered when it is newer by semver than the running one; a prerelease
   (`0.9.1-beta.1`) only on `beta`. Never a downgrade, also not after switching back to stable. A
   Hub whose version isn't semver (`dev`, built from source) is never offered one.
3. With **Update automatically** on (the default) and the install method able to (below), the Hub
   downloads and checks the update, then **waits until it is quiet**, announces it, and hands
   over. **Update now** does the same at once, skipping a retry pause, and waits at most two
   minutes for quiet before going ahead (work in flight finishes during the graceful shutdown;
   an outbox item that didn't is recovered on the next start).
4. A failed update is remembered per version (`updates:failure` in the kv table): the next
   automatic try is after 5 minutes, then 15, then every hour. A newer version starts afresh.
   Before handing over, the Hub notes `updates:pending`; the Hub that starts next compares its
   version with it: the same means done, another means the install failed or was rolled back,
   which counts as a failure with the installer's reason.

## Quiet

Quiet means none of these is in flight (`quiet.Begin` around each):

| Kind | Where |
|---|---|
| `send` | an outbox item from its claim to its stored result (`compose/scheduler.go processItem`) |
| `provider write` | a queued operation being applied (`mail/ops.go execOp`), and everything through `WithAdapter` (sends, rule actions, invitation replies) and the rule helpers in `mail/rulemail.go` (import, add label) |
| `backup` | a backup being written (`platform/backup.go`) |

Sync and body fetches don't count: they are repeated after a restart. Queued operations that
wait for their turn don't either: they are stored and run after the restart. While the Hub
waits, the admin page says what for.

Just before handing over, the Hub sends `{type: "hub.updating", version, updating: true}` to every
WebSocket and sets `updating: true` in `/api/v1/info`, so apps can say "Your Hub is updating"
instead of "offline". If the install fails while the Hub keeps running, it sends
`updating: false`.

## Install methods

The Hub decides from how it runs (`updates.DetectMethod`), erring toward "manual":

| Method | How it is recognized | What happens |
|---|---|---|
| `systemd` | `POSTERN_SELF_UPDATE=systemd` (the drop-in that comes with the helper units), started by systemd (`INVOCATION_ID`), Linux | The Hub downloads, the root helper swaps (below). |
| `docker` | `POSTERN_UPDATER_URL` set (compose.yaml does) | The updater pulls and recreates (below). |
| `docker-manual` | in a container without an updater | Shows `docker compose pull && docker compose up -d`. |
| `package` | `/var/lib/dpkg/info/postern-hub.list`, or `/usr/bin/postern-hub` with `/usr/share/doc/postern-hub` | Shows "install the new package". The package manager owns the binary. |
| `desktop` | the desktop app's built-in Hub | Updated with the app. |
| `manual` | anything else: built from source, a binary named `mailclient-hub` | Shows the newest version and how to update by hand. |

A binary named `mailclient-hub` is always `manual` (checked first), and the root helper refuses
to replace it too. The owner's production Hub (0.8.0, `/usr/bin/mailclient-hub`,
`mailclient-hub.service`, `/etc/mailclient`, `MC_*` variables) therefore never downloads or
installs anything: after moving it to a release with this code it shows the newest version and
"update by hand". To let it update itself, migrate it to the `postern-hub` names and install the
units from `deploy/systemd/README.md`.

## systemd: the root helper

The Hub runs as the unprivileged user `postern` and never writes the root-owned binary.

1. **Hub**: takes `hub-linux-<arch>` from the manifest, checks that the file name is exactly
   `postern-hub_<version>_linux_<arch>.tar.gz` (the name is inside the signed message, so a signed
   archive of another version or platform can't be passed off), **verifies the Ed25519 signature
   before downloading**, downloads into `/var/lib/postern/update/` while hashing, checks size and
   sha512, and writes `request.json` (version, the manifest entry, an id).
2. **`postern-hub-update.path`** sees `request.json` and starts **`postern-hub-update.service`**
   (root, oneshot, hardened: only `CAP_DAC_OVERRIDE`/`CAP_DAC_READ_SEARCH`, read-only system
   except the binary's folder, no network). It runs the **installed** binary as
   `postern-hub update-apply`, which:
   - takes `request.json` (removes it first, so the path unit doesn't fire again) without
     following symlinks;
   - accepts only a version newer than its own, for its own CPU, with a valid signature;
   - reads the archive (no symlinks) into memory once and checks signature, size and sha512 on
     that copy, so the Hub's user can't swap it after the check; takes `postern-hub` from it;
   - replaces only its own executable, which must be root-owned and not group/world writable;
   - keeps the old binary as `/var/lib/postern-update/postern-hub.prev`, swaps atomically,
     `systemctl restart postern-hub`;
   - waits up to 2 minutes for `/var/lib/postern/update/running.json` with the new version,
     written by the new Hub once it listens (after migrations);
   - otherwise puts the old binary back, writes the reason to
     `/var/lib/postern-update/result.json` (before restarting, so the old Hub reads it), runs
     `systemctl reset-failed` and restarts.
3. **Hub**: if it is still running a minute later with `request.json` untouched, the helper
   isn't installed ("Is postern-hub-update.path enabled?"); after 5 minutes it gives up. Both
   count as failures.

A rollback restores the binary, not the database: a migration the new version ran stays
(the Hub copied the database to `pre-migrate-*.db` first, see docs/admin/upgrades.md).

## Docker: the updater

`compose.yaml` has an `updater` service: the Hub's own image run as `postern-hub updater` (no
separate image to publish), as root for the Docker socket, without capabilities, on an
`internal` network shared only with the Hub. On first start it writes a random token to the
`postern-updater` volume, which the Hub mounts read-only; every request carries it.

- `GET /status`: job state, the Hub's image, and `problem` when it can't update this Hub.
- `POST /pull?version=X[&digest=sha256:…]`: pulls `ghcr.io/theoriuhd/postern-hub:X` (or exactly
  `@digest`, tagged `:X`) while the Hub keeps running.
- `POST /update?version=X`: retags the image as the compose file's tag, recreates the Hub's
  container through the Engine API with the same config, mounts (anonymous volumes included),
  networks and aliases, and waits up to 2 minutes for the new Hub's `/api/v1/info` to report
  `X`. Otherwise it removes the new container, renames and starts the old one, and moves the tag
  back. The Hub asks for the reason when it starts again.

It updates only a Hub running `ghcr.io/theoriuhd/postern-hub:latest`. A pinned
`POSTERN_VERSION` or an image built from source is reported as the problem, and the admin page
shows the manual commands. Because the tag `latest` follows the new image, a later
`docker compose up -d` keeps the new version (on the beta channel, a later
`docker compose pull` goes back to the newest stable image's `latest`). The updater doesn't
update itself: `docker compose up -d` recreates it from the new `latest` the next time.

The image itself carries no Ed25519 signature: the Docker path trusts the registry (and the
digest from the manifest when present); the images are cosign-signed by the release.

## API

- `GET /api/v1/admin/updates` → `HubUpdateStatus` (packages/protocol)
- `PATCH /api/v1/admin/updates` `{auto?, channel?}`
- `POST /api/v1/admin/updates/check`
- `POST /api/v1/admin/updates/install` (202; 409 when it can't)
- `/api/v1/info` keeps `version`; apps compare it with `hubIsOlderThan()` from
  `@postern/core` (a non-semver version such as `dev` is never called old).

## Testing

- `cd hub && go test ./internal/updates ./internal/quiet`: manifest, semver and channels,
  signatures against a real release signature (`testdata/`, signed once with the release key),
  wrong key, tampered, missing; backoff; rollback decision; the helper on a temp dir with a fake
  `systemctl`; the updater against a fake Engine API.
- End to end (done by hand, Docker on a Mac): a Debian container with systemd running the units
  as in `deploy/systemd/README.md`, a local feed with signed 0.9.1 and a deliberately broken 0.9.2;
  and `compose.yaml` plus an override pointing the images at a local registry. Knobs for that:
  `POSTERN_UPDATE_FEED`, `POSTERN_UPDATE_CHECK_INTERVAL=5s`, the helper's `--timeout`,
  `POSTERN_UPDATER_IMAGE`, `POSTERN_UPDATER_HEALTH_TIMEOUT`.
