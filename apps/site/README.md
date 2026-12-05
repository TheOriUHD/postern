# Website

The public site at **https://postern.theoriginuhd.de**: a home page and a privacy page. Plain
HTML and CSS, one small script, built with Vite. No framework, no trackers, nothing loaded from
other servers.

```
apps/site/
  index.html, privacy/index.html, 404.html   the pages
  src/styles.css, src/main.js                bundled and hashed into dist/assets/
  public/                                    copied as is: fonts/, img/, favicon.svg, og.png,
                                             theme.js, robots.txt, sitemap.xml, _headers
  scripts/check-dist.mjs                     runs after every build (see below)
  scripts/screenshots.mjs, scripts/webp.sh   how the screenshots are made
```

## Build

```sh
pnpm install
pnpm --filter ./apps/site build      # output: apps/site/dist/
pnpm --filter ./apps/site preview    # serves dist/ on http://localhost:4173
pnpm --filter ./apps/site dev        # live preview on http://localhost:4321
```

**Deploy the folder `apps/site/dist/`** as static files at the domain root. It is self-contained:
every page, font and image is inside it. The build fails if a page loads anything from another
origin, links to a local file that does not exist, or uses an inline script or style attribute
(`scripts/check-dist.mjs`).

## What the server needs to do

- Serve `/privacy/` from `privacy/index.html` (any static server does this for a directory).
- Answer unknown paths with `404.html` and status 404.
- Send these headers. `dist/_headers` has them in the Cloudflare Pages / Netlify format; for
  other servers, set them by hand:

```
Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; font-src 'self'; connect-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'
X-Content-Type-Options: nosniff
Referrer-Policy: strict-origin-when-cross-origin
Permissions-Policy: camera=(), microphone=(), geolocation=(), interest-cohort=()
Cross-Origin-Opener-Policy: same-origin
Strict-Transport-Security: max-age=31536000; includeSubDomains
```

- Caching: `/assets/*` and `/fonts/*` never change under the same name
  (`Cache-Control: public, max-age=31536000, immutable`); `/img/*` can be cached for a day; the
  HTML files should be revalidated (`no-cache` or a short max-age).
- No redirects are needed. Optionally redirect `www.` to the bare domain and `/privacy` to
  `/privacy/`.

The JSON-LD block in `index.html` is data, not a script, so the CSP above does not need
`'unsafe-inline'`.

## Look and copy

- Identity comes from the app: its icon (the gate with the three mailbox chevrons), the
  neutral greys and type of `apps/web/src/styles/tokens.css` (Bricolage Grotesque for titles,
  Instrument Sans for text, JetBrains Mono for commands), and the three mailbox colours as the
  only saturated element: the "unread spectrum" on top of the hero screenshot, the mailbox
  spine on list rows, and the threads in the "How it works" gate.
- Light and dark follow the system; the switch in the header remembers a choice in
  `localStorage` (`postern-site-theme`). `public/theme.js` sets it before the first paint.
- Fonts are the Latin subsets from the `@fontsource-variable` packages, under the SIL Open Font
  License (`public/fonts/LICENSE.txt`).
- Writing: plain, short sentences, sentence case, no em dashes, no hype. Only claim what the
  docs and code support. Say **source-available** (PolyForm Noncommercial 1.0.0 plus the
  additional permission), never "open source". Keep the status honest (early beta, apps not in
  stores yet).
- The one animation (dots moving along the gate threads) is off with reduced motion.

## Screenshots

`public/img/` holds real screenshots of the web app in demo mode (fictional data from
`packages/core/src/fake`). The project README embeds the same files, so keep the names:

| File | What it shows |
|---|---|
| `inbox-light.webp`, `inbox-dark.webp` | Unified inbox with an open message, light and dark (2560×1600) |
| `thread.webp` | A three-message conversation, sidebar hidden (2560×1600) |
| `search.webp` | Search limited to one mailbox, with "Search all mail instead" (2560×1600) |
| `rules.webp` | The rule editor: a redirect rule in Test mode with "Test against recent mail" (2560×2000) |
| `queue.webp` | Settings, Sending queue, with the steps and actions of each item (2560×1600) |
| `phone.webp` | The inbox at phone width, 390 px at 3x (1170×2532) |

Each has a smaller copy for `srcset` (`*-1280.webp`, `phone-600.webp`).

To retake them, start the web app (`pnpm --filter @postern/web dev`), then:

```sh
PLAYWRIGHT_CORE=/path/to/node_modules/playwright-core node apps/site/scripts/screenshots.mjs
apps/site/scripts/webp.sh
```

The script opens `?demo=1`, hides the demo strip in the sidebar and captures at 2x (the phone
at 3x). Look at every shot for anything that could be real personal data before you keep it.

`public/og.png` (1200×630) is the logo, the headline and the light inbox screenshot. Update it
by hand if the headline changes.
