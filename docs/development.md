# Development

How the repository is organized, how to run everything locally, and how to test.
Before changing code, read the developer contract: [docs/dev/CONTRACT.md](dev/CONTRACT.md).
It defines ownership, API conventions and security invariants.

## Repository layout

```
Postern/
├─ hub/                     Go module postern/hub: the self-hosted server
│  ├─ cmd/hub/              entrypoint (serve, admin, backup, restore, doctor, keygen, rotate-key)
│  ├─ cmd/devmail/          local test mail server (IMAP + SMTP, seeded accounts)
│  └─ internal/
│     ├─ app/ config/ api/ httpx/ deps/ core/   wiring, config, HTTP server, shared interfaces
│     ├─ store/             SQLite + migrations (0xxx core, 1xxx platform, 2xxx mail)
│     ├─ vault/             encryption at rest, key file
│     ├─ changelog/         per-user change feed for client sync
│     ├─ platform/          accounts, auth, devices, settings, admin, WebSocket, push, CLI
│     ├─ webui/             the embedded web app (dist/ is filled by scripts/build-hub.sh)
│     ├─ mail/              sync engine, threads, search, commands; compose/ and automation/
│     ├─ provider/          provider adapter interfaces
│     └─ providers/         IMAP/SMTP, Gmail API, Microsoft Graph, JMAP, autodiscovery
├─ relay/                   Go module postern/relay: the push relay
├─ packages/
│  ├─ protocol/             the API contract (TypeScript types): the single source of truth
│  └─ core/                 platform-neutral TS client: API client, sync engine, stores, outbox
├─ apps/
│  ├─ web/                  React web app (built into the Hub binary)
│  ├─ desktop/              Electron app
│  └─ mobile/               Expo app (iOS + Android)
├─ deploy/                  Docker, Compose, systemd, Caddy/nginx/Traefik, Tailscale, installer
├─ scripts/                 build scripts (build-hub.sh, ...)
└─ docs/                    user docs; docs/dev/ is the developer contract
```

`go.work` ties the two Go modules together; the pnpm workspace (`apps/*`, `packages/*`) uses a
hoisted `node_modules` because React Native resolves packages most reliably that way.

## Prerequisites

- **Go 1.27** or newer
- **Node.js 24** or newer and **pnpm 11** (`corepack enable` picks the right pnpm version)
- For the mobile app: the Expo tooling (Xcode / Android Studio for simulators)

```sh
pnpm install
```

## Run it locally

Three terminals:

```sh
# 1. Local test mail server: IMAP on :1143, SMTP on :1025, seeded accounts, password "devpass"
cd hub && go run ./cmd/devmail

# 2. The Hub in development mode, data in ./data at the repo root
cd hub && POSTERN_DEV=1 go run ./cmd/hub --data-dir ../data

# 3. The web app with hot reload (proxies /api to :8080 and keeps the Host header so CSRF passes)
pnpm --filter @postern/web dev
```

Open the URL Vite prints, run the setup wizard, then add one of the devmail accounts as an
IMAP mailbox: host `localhost`, IMAP port `1143`, SMTP port `1025`, security **None**, password
`devpass`.

`POSTERN_DEV` relaxes checks that would otherwise get in the way locally (for example, private
addresses are allowed for autodiscovery and the image proxy) and turns on debug logs. The data
in `./data` is ignored by git; delete it to start over.

### Desktop app

```sh
pnpm --filter @postern/desktop dev
```

`dev` bundles with esbuild in watch mode and restarts Electron when the main process or the
preload changes (reload the window for connect/offline page changes). Connect it to
`http://localhost:8080` (the Hub, serving the embedded web build) or to the Vite dev server URL
for hot reload. In development the menu has **View → Toggle Developer Tools**; in a packaged
build set `POSTERN_DEVTOOLS=1`.

| Script | What it does |
|---|---|
| `build` | Bundle main, preload and the local pages into `dist/` |
| `typecheck` / `test` | `tsc --noEmit`; unit tests for the URL/navigation/notification policy (`node --test`) |
| `smoke` | Launch with a throwaway profile, check the connect screen, start a fake Hub, connect, exercise `window.mailclientDesktop` and the link policy, then exit (`SMOKE OK`). If a Hub binary is bundled it also starts, connects to and stops it. `screenshot` does the same and saves `release/connect.png` and `release/connect-error.png`. |
| `dist` | Installers for the current OS into `release/` (`-- --dir` for an unpacked app only). Unsigned unless `CSC_LINK`/`WIN_CSC_LINK` is set. |
| `bundle-hub` | Cross-compile the Hub into `resources/hub/<os>-<arch>/` for "Run a Hub on this computer" (`-- --with-web` to build the web app first) |
| `icons` | Regenerate app, tray and badge icons from the SVG sources |

Code layout: `src/main` (windows, navigation policy, IPC, tray, menu, embedded Hub, updater),
`src/preload` (the `DesktopBridge` for Hub pages, a small API for the local pages),
`src/renderer` (connect and offline pages), `packaging/` (icons and entitlements used by
electron-builder; not `build/`, which git ignores).

### Mobile app

```sh
pnpm --filter @postern/mobile start     # or: ios, android
```

The app needs to reach your Hub from the simulator or phone. Use your machine's LAN address
and start the Hub with `POSTERN_LISTEN=0.0.0.0:8080`. In development mode the Hub also accepts
`exp://` redirect URIs for browser sign-in.

### Push relay

```sh
cd relay && go run ./cmd/relay        # listens on :8090, data in ./relay-data
```

Without APNs/FCM credentials it still accepts registrations and reports
`platform_not_configured` for pushes. Point a Hub at it with `POSTERN_RELAY_URL=http://localhost:8090`.
See [relay.md](relay.md).

## Tests and checks

Go (run for the packages you changed; `./...` may fail while other areas are mid-change):

```sh
cd hub && go build ./... && go vet ./... && go test ./...
cd hub && go test ./internal/mail/...                 # one subsystem
cd relay && go vet ./... && go test ./...
go run golang.org/x/vuln/cmd/govulncheck@latest ./...  # inside hub/ or relay/
```

TypeScript:

```sh
pnpm typecheck        # every package
pnpm test             # Vitest where present
pnpm lint
```

CI (`.github/workflows/ci.yml`) runs Go tests, `go vet` and `govulncheck` for the Hub and the
relay, pnpm typecheck/test/build, and cross-compiles the Hub for every release target.

## Building

```sh
pnpm build:web                     # web app → apps/web/dist
scripts/build-hub.sh               # copies the web build into the Hub, builds hub/bin/postern-hub
scripts/build-hub.sh --target linux/amd64,linux/arm64    # → hub/bin/postern-hub-linux-amd64, ...
```

`build-hub.sh` builds a static binary (`CGO_ENABLED=0`, `-trimpath`) with version information
from `git describe`. Options: `--target os/arch[,...]`, `--out DIR`, `--name NAME`,
`--skip-web`, `--version V`.

Docker image (from the repository root):

```sh
docker build -f deploy/docker/Dockerfile -t postern-hub .
```

Releases are built by GoReleaser (`.goreleaser.yaml`) when a `v*` tag is pushed: archives,
`.deb`/`.rpm` packages, multi-arch images on GHCR, checksums, cosign signatures and SBOMs.

## Conventions in short

- The TypeScript protocol (`packages/protocol/src/index.ts`) is the source of truth. Change it
  first, then both sides.
- JSON is camelCase; arrays are never `null`.
- Never run `go mod tidy` on a shared module; add dependencies with `go get module@version`.
- SQL migrations use your subsystem's number range and are never edited once committed.
- Never log credentials, tokens or message content.

All the details are in [CONTRACT.md](dev/CONTRACT.md).
