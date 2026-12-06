# Update feed Worker

The Worker at `https://postern-updates.theoriginuhd.de` in front of the R2 bucket `postern-releases`: the update
feed every Postern app and Hub reads, the download links of the website, the Hub install script and a plain download
page. The contract is [docs/dev/UPDATES.md](../../docs/dev/UPDATES.md); releasing and the one-time setup are in
[docs/dev/RELEASING.md](../../docs/dev/RELEASING.md).

| Request | Answer |
|---|---|
| `GET /` | a page listing the current stable version's files (and a newer beta) |
| `GET /<channel>/latest.json` | the manifest; `Access-Control-Allow-Origin: *`, `max-age=60`, ETag (`304` on `If-None-Match`) |
| `GET /<channel>/<version>/<file>` | a package or its `.sig`; byte ranges (`206`, `416`), immutable cache. A file not under `beta/` is served from `stable/` |
| `GET /download/<target>[?channel=beta]` | `302` to the current file of that target (the website's buttons) |
| `GET /install` (or `/install.sh`) | the Hub install script, `deploy/install.sh` as it was at the last release |
| `OPTIONS` | CORS preflight |

It does nothing per request but read R2 (one object, two for `/`), because every Hub asks it every 10 minutes.

- `src/index.js`: the routes. `src/feed.js`: manifest, targets and the page, without Worker APIs.
- `src/index.test.mjs`: `node --test deploy/cloudflare/src/*.test.mjs` (R2 is faked the way it behaves).
- Filled by `scripts/release/publish-feed.mjs` (packages, then `install.sh`, then `latest.json`).

```bash
npx wrangler@4 deploy                                   # after a change to src/ or wrangler.toml
npx wrangler@4 dev --local --persist-to /tmp/postern-r2  # local, with a bucket filled by publish-feed.mjs --local
```
