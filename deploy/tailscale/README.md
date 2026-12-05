# Reaching your Hub with Tailscale (recommended)

With [Tailscale](https://tailscale.com) your Hub is reachable from all your devices
but from nowhere else, and nothing on your network is exposed to the internet.
`tailscale serve` also gives you a real HTTPS certificate, so passkeys work.

## 1. Install Tailscale on the Hub machine and on your devices

Follow <https://tailscale.com/download>, sign in on each device with the same account
(or share the machine with family members), and enable **MagicDNS** and **HTTPS
Certificates** in the admin console (DNS page).

## 2. Keep the Hub local-only

The Hub should listen on localhost only, which is the default for the packages and the
Compose file:

```sh
# /etc/postern/hub.env (packages / install.sh)
POSTERN_LISTEN=127.0.0.1:8080
# Docker Compose (.env): POSTERN_BIND=127.0.0.1:8080  (default)
```

## 3. Serve it over HTTPS on your tailnet

```sh
sudo tailscale serve --bg 8080
tailscale serve status
```

This publishes `https://<machine>.<tailnet>.ts.net` → `http://127.0.0.1:8080`, with a
certificate for that MagicDNS name. WebSockets work out of the box.

## 4. Tell the Hub its URL

```sh
# /etc/postern/hub.env
POSTERN_PUBLIC_URL=https://hub.tailnet-1234.ts.net
POSTERN_TRUST_PROXY=true
```

Then restart: `sudo systemctl restart postern-hub` (Docker: put the same variables
in `.env` and run `docker compose up -d`).

Connect the apps to `https://hub.tailnet-1234.ts.net`.

## Docker without Tailscale on the host

You can also run Tailscale as a sidecar container. The simplest robust setup is still
Tailscale on the host plus `tailscale serve` as above.

## Tailscale Funnel (public access): use with care

`tailscale funnel 8080` makes the Hub reachable from the **public internet**. That is
only needed for provider webhooks. Do it only if every account uses a strong password
plus TOTP or passkeys, and you keep the Hub updated. Most people should stay with
`serve` (tailnet-only).

## Mobile push

Phones on cellular still get notifications: the Hub sends wake-ups through the push
relay over outbound connections, so it doesn't need to be publicly reachable.
