# The official push relay (Cloudflare Worker)

Postern's own relay for the apps the project signs (TestFlight and the App Store), at
`https://postern-relay.theoriginuhd.de`. It speaks the same API as the Go relay in `relay/`
(`docs/dev/CONTRACT.md`, "Push relay API"), so a Hub only needs
`POSTERN_RELAY_URL=https://postern-relay.theoriginuhd.de`. Why it exists and what is left:
`docs/dev/APP-STORE.md`. For your own builds, run your own relay instead
(`docs/relay/run-your-own.md`).

| File | |
|---|---|
| `src/relay.js` | register, push, health, limits, the shared APNs provider token |
| `src/apns.js` | the ES256 provider token, the notification body, Apple's answers (kept in step with `relay/internal/apns`) |
| `src/index.js` | the entry point (only the default export: the runtime takes named exports for entry points) |
| `migrations/` | D1: `hubs`, `register_log` (hashed caller, one hour), `provider_token` |
| `src/index.test.mjs` | `node --test`; D1 as `node:sqlite`, a fake APNs, never a real key. Part of `pnpm test:release`. |

What it keeps: per Hub its id, the SHA-256 of its secret, its name and version, a push counter
and the time of its last push. No device tokens, no payloads; logs have Hub ids and counts,
never a token, a payload or an address. Android (FCM) is not part of it yet and answers
`platform_not_configured`.

## Set up (once)

From this folder, signed in with `npx wrangler@4 login` to the account that has the zone
`theoriginuhd.de`:

```sh
npx wrangler@4 d1 create postern-relay          # put the database_id into wrangler.toml
npx wrangler@4 d1 migrations apply postern-relay --remote
npx wrangler@4 secret put APNS_KEY < AuthKey_2F2T52FY74.p8
npx wrangler@4 deploy
curl -fsS https://postern-relay.theoriginuhd.de/healthz    # {"ok":true,"apns":true,...}
```

`APNS_SANDBOX` is `false`: TestFlight and App Store builds. A developer build (Xcode, signed
for development) has sandbox tokens; Apple answers `BadDeviceToken` for them here and the Hub
drops the registration.

## Operate

- Logs: `npx wrangler@4 tail` (or Workers → postern-relay → Logs in the dashboard).
- A Hub that misbehaves: `npx wrangler@4 d1 execute postern-relay --remote --command
  "UPDATE hubs SET disabled = 1 WHERE id = 'hub_…'"` (it gets 403 from then on).
- Registered Hubs: `... --command "SELECT id, name, version, created_at, last_push_at, pushes, disabled FROM hubs"`.
- Close registration for a while: `RELAY_REGISTRATION = "closed"` in `wrangler.toml`, deploy.

## Test locally

```sh
npx wrangler@4 d1 migrations apply postern-relay --local --persist-to /tmp/relay-state
# .dev.vars (git-ignored): APNS_KEY="<a test key, never the real one>" and APNS_BASE_URL=http://127.0.0.1:<fake APNs>
npx wrangler@4 dev --local --persist-to /tmp/relay-state
```
