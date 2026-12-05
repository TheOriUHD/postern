# Reaching your Hub with Cloudflare Tunnel

Cloudflare Tunnel publishes the Hub on your own domain without opening any ports.
Trade-off: Cloudflare terminates TLS, so your traffic (including mail you read in the
web app) passes through Cloudflare in decrypted form. If that bothers you, use
Tailscale (`deploy/tailscale/README.md`) or your own reverse proxy instead.

```sh
cloudflared tunnel login
cloudflared tunnel create postern
cloudflared tunnel route dns postern mail.example.com
```

`~/.cloudflared/config.yml`:

```yaml
tunnel: postern
credentials-file: /root/.cloudflared/<tunnel-id>.json
ingress:
  - hostname: mail.example.com
    service: http://127.0.0.1:8080
  - service: http_status:404
```

```sh
sudo cloudflared service install
```

Hub configuration (`/etc/postern/hub.env`):

```sh
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
POSTERN_TRUSTED_PROXIES=127.0.0.1,::1
POSTERN_CLIENT_IP_HEADER=CF-Connecting-IP
POSTERN_LISTEN=127.0.0.1:8080
```

`CF-Connecting-IP` carries the visitor's real address; the Hub uses it for rate limits and the
security log (an `X-Forwarded-For` entry the visitor made up is never used).

WebSockets work through tunnels without extra settings. Cloudflare limits request
bodies to 100 MB on the free plan, which is well above the Hub's 25 MB default upload limit.
## Lock it with Cloudflare Access

So that the Hub's address answers nobody but you and your apps:

1. **Zero Trust → Access → Service credentials → Service tokens**: create a token (for
   example "Postern apps", duration *Non-expiring*). Note the Client ID and Secret.
2. **Access → Applications → Add → Self-hosted**: domain `mail.example.com` (the whole host,
   no path), identity provider *One-time PIN* (or your own), session duration as you like.
   Policies, in this order:
   - *Service Auth* (action) → include **Service Token** = the token from step 1. This is
     how the apps get in.
   - *Allow* → include **Emails** = your address(es). This is how browsers get in.
   Leave "Return 401 response for Service Auth policies" **off**: apps recognize Access by
   its redirect to the sign-in page, and a 401 would look like a revoked session.
3. Hub configuration (`/etc/postern/hub.env`, file mode 0640 root:postern):

   ```sh
   POSTERN_ACCESS_CLIENT_ID=<client id>.access
   POSTERN_ACCESS_CLIENT_SECRET=<client secret>
   ```

4. Restart the Hub. Pair phones by **scanning the QR code** in the web app (Settings →
   Devices → Connect a device): it carries the Access token. Desktop apps and the "sign in with
   browser" path show the Access email step once, then receive the token from the Hub.

Check from outside: without the token every request is redirected to
`https://<team>.cloudflareaccess.com/…`; with it you reach the Hub:

```sh
curl -sI https://mail.example.com/api/v1/info | head -1        # 302
curl -s -H "CF-Access-Client-Id: …" -H "CF-Access-Client-Secret: …" https://mail.example.com/api/v1/info
```

Rotating the token: create a new one, add it to the Service Auth policy next to the old one,
update the two variables and restart, re-pair devices, then delete the old token. Typing a
pairing code (instead of scanning) cannot work behind Access: the phone has no token yet.
