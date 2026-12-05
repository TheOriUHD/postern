# Postern Hub behind Traefik

`compose.traefik.yaml` runs the Hub with Docker labels for an existing Traefik v3
instance. It assumes:

- an entrypoint called `websecure` (port 443),
- a certificate resolver called `letsencrypt`,
- Traefik's Docker provider attached to an external network called `traefik`.

Rename these in the labels if your Traefik uses different names.

```sh
POSTERN_DOMAIN=mail.example.com docker compose -f compose.traefik.yaml up -d
```

The file sets `POSTERN_PUBLIC_URL=https://$POSTERN_DOMAIN` and `POSTERN_TRUST_PROXY=true`, so
the Hub trusts the `X-Forwarded-*` headers that Traefik adds. Only enable
`POSTERN_TRUST_PROXY` when the Hub is reachable **only** through the proxy (this file
publishes no ports).

WebSockets (`/api/v1/ws`) need no extra configuration in Traefik.

**Uploads:** Traefik doesn't limit request bodies by default. If you added a `buffering`
middleware, allow at least 30 MB (`maxRequestBodyBytes: 31457280`).
