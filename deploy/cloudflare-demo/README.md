# The App Review demo Hub (Cloudflare container)

A real Postern Hub with made-up mail for Apple's App Review (and anyone the owner gives the
sign-in), at `https://demo.posternmail.app`. Why and what goes into App Store Connect:
`docs/dev/APP-STORE.md`, "App Review access".

| File | |
|---|---|
| `Dockerfile` | the released Hub image (`HUB_VERSION`), `devmail` built from `hub/cmd/devmail`, the start script; the repository is the build context, `Dockerfile.dockerignore` lets in only what it needs |
| `demo-start.sh` | every start: devmail with two seeded mailboxes, the Hub on a private port to create the reviewer's account and add the mailboxes, then the Hub on :8080 |
| `src/index.js` | the Worker: one container (`DemoHub`, instance `review`), no internet access, kept warm by a cron request every 5 minutes |

The sign-in is `DEMO_EMAIL` (`wrangler.toml`) with the Worker secret `DEMO_PASSWORD`. Every
container start is a fresh demo, so a changed password or deleted mail comes back with the next
restart (a deploy restarts it).

## Deploy

Needs Docker (the image is built locally and pushed to Cloudflare's registry):

```sh
npm ci
npx wrangler@4 deploy                     # first time: --secrets-file <file with DEMO_PASSWORD=…>
npx wrangler@4 secret put DEMO_PASSWORD   # change the password later (restarts the demo)
curl -fsS https://demo.posternmail.app/api/v1/info
```

For a new Hub release, raise `HUB_VERSION` in the `Dockerfile` and deploy. A running container keeps
its settings until it stops: `curl -X POST -H "Authorization: Bearer $DEMO_PASSWORD"
https://demo.posternmail.app/__demo/reset` stops it, and the next request starts a fresh demo.

## Try it locally

```sh
docker build -f deploy/cloudflare-demo/Dockerfile -t postern-demo .     # from the repository root
docker run --rm -p 127.0.0.1:48090:8080 -e DEMO_EMAIL=review@example.com \
  -e DEMO_PASSWORD=<anything> -e POSTERN_PUBLIC_URL=http://127.0.0.1:48090 postern-demo
```
