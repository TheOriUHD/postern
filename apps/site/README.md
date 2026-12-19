# Website

The public site at **https://posternmail.app**: a home page, a privacy page and the
documentation under `/docs/`. Plain HTML and CSS, two small scripts, built with Vite. No
framework, no trackers, nothing loaded from third parties. The one exception to "only this
origin": the download page reads `stable/latest.json` from the update server
(`updates.posternmail.app`, see docs/dev/UPDATES.md) for the version and file sizes.

```
apps/site/
  index.html, download/index.html,
  privacy/index.html, 404.html               the pages
  src/styles.css, src/main.js                bundled and hashed into dist/assets/
  src/download.js                            the download page's tabs, version and sizes
  src/docs.js, src/docs.css                  the docs' script and styles (entry: src/docs.js)
  docs-plugin/                               the Vite plugin that turns ../../docs/*.md into pages
  public/                                    copied as is: fonts/, img/, favicon.svg, og.png,
                                             theme.js, docs-os.js, robots.txt, _headers
  scripts/check-dist.mjs                     runs after every build (see below)
  scripts/screenshots.mjs, scripts/webp.sh   how the screenshots are made
```

The documentation's text lives in the repository's `docs/` folder, not here. See
[Documentation](#documentation) below.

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

  On `/download/`, `connect-src` also allows `https://updates.posternmail.app`, so the
  page can read the version and sizes (the update server must answer `stable/latest.json` with
  `Access-Control-Allow-Origin`). Without it, the page still works, just without them.

- Caching: `/assets/*` and `/fonts/*` never change under the same name
  (`Cache-Control: public, max-age=31536000, immutable`); `/img/*` can be cached for a day; the
  HTML files should be revalidated (`no-cache` or a short max-age). The same goes for
  everything under `/docs/` (pages, Markdown copies, search index); `/llms.txt` and
  `/llms-full.txt` can be cached for an hour. `_headers` has these rules.
- Content types: `.md` as `text/markdown; charset=utf-8`, `.txt` as
  `text/plain; charset=utf-8`, `.json` as `application/json`. Most static hosts do this by
  default; `_headers` sets it explicitly for the two llms files.
- Serve `/docs/x/` from `docs/x/index.html`, like `/privacy/`, and redirect `/docs/x` to
  `/docs/x/` (most static hosts do this for directories).
- No redirects are needed. Optionally redirect `www.` to the bare domain and `/privacy` to
  `/privacy/`.

The JSON-LD block in `index.html` is data, not a script, so the CSP above does not need
`'unsafe-inline'`.

## Languages and shared parts

The site is in English and German. Every English page `/x/` has a German twin `/de/x/`
(`de/index.html`, `de/download/`, `de/privacy/`, `de/plus/`, `de/404.html`). German copy uses
the informal "du" and the glossary in `docs/dev/private/GLOSSARY-DE.md` (main checkout).

The header, footer and icon sprite live once, in `chrome/` (`header.en.html`,
`header.de.html`, `footer.*.html`, `sprite.html`). Pages mark where they go with
`<!--@sprite-->`, `<!--@header-->`, `<!--@footer-->` and, in `<head>`, `<!--@alternates-->`
(the hreflang links); `chrome/index.mjs` fills them in at build time from the page's
`<html lang>` and path, and the docs use the same parts. The language switch in the header and
footer goes to the same page in the other language.

German docs: `docs/de/<same path>.md` becomes `/docs/de/<page>/` in the build, which the docs
host serves as `https://docs.posternmail.app/de/<page>/` (`/de/docs/...` on the site redirects
there). A page without a German file is built from the English text, with a note, a canonical
link to the English page and no hreflang. Section labels come from `docs/de/nav.json` (same
shape as `docs/nav.json`) if it exists, else from the list in `docs-plugin/render.mjs`.

## Postern+

`/plus/` sells the hosted Hub (portal at `https://plus.posternmail.app`). The **Postern+** entry
in the header links to the portal's sign-in page; `src/main.js` (and `src/docs.js`) send it to
the account instead when the portal's non-secret hint cookie `postern_plus=1` is present. The
site itself still sets no cookies. Plan buttons link to
`/signup?plan=plus|family&period=month|year` (German pages add `&lang=de`). The monthly / yearly
switch is two radio buttons and CSS `:has()`, so it works without scripts. The yellow of the
plus: `--plus` (`#B38600` on light, `#F5C518` on dark), only for the mark; `--plus-ink` for text.

## Look and copy

- A product page, not a readme: a short centred headline, the app itself as the hero, few
  words per section and one action ("Get started", which opens the setup guide in `/docs/`).
- White page, near-black ink, the app's blue for actions. Instrument Sans for everything,
  JetBrains Mono for commands. The three mailbox colours are the only other colour: the spine
  on list points and the threads through the gate in "A small server of your own".
- Screenshots sit in tinted panels ("stages") and are cropped by them.
- Light is the default for everyone. The switch in the header turns on dark and remembers it
  in `localStorage`; the system setting is not followed.
- Fonts are the Latin subsets from the `@fontsource-variable` packages, under the SIL Open Font
  License (`public/fonts/LICENSE.txt`).
- Writing: plain, short sentences, sentence case, no em dashes, no hype. Only claim what the
  docs and code support. Say **source-available** (PolyForm Noncommercial 1.0.0 plus the
  additional permission), never "open source". Keep the status honest (early beta, apps not in
  stores yet).
- The one animation (dots moving along the gate threads) is off with reduced motion.

## Documentation

The docs are Markdown files in the repository's `docs/` folder, the single source for both
GitHub and the website. `docs/nav.json` lists every page, in sidebar order, grouped into
sections. Only files listed there become pages; `docs/dev/` (the developer contract and design
notes) and the short pointer files such as `docs/self-hosting.md` stay GitHub-only.

The plugin in `docs-plugin/` renders them at build time (markdown-it, highlight.js), with no
framework and no inline scripts or styles, so the site's strict CSP applies unchanged.

### What the build writes

| Path in `dist/` | What |
|---|---|
| `docs/index.html`, `docs/<page>/index.html` | Every page. `docs/a/b.md` becomes `/docs/a/b/`, `docs/index.md` becomes `/docs/`. |
| `docs/<page>.md`, `docs/<page>/index.md` | The page as plain Markdown, with absolute links (for agents and scripts). `/docs/index.md` is the start page. |
| `docs/search-index.json` | The search index, loaded the first time someone uses search. |
| `llms.txt` | An index of the docs in the [llms.txt](https://llmstxt.org) format, in sidebar order. |
| `llms-full.txt` | Every page's Markdown in one file. |
| `sitemap.xml` | Home, privacy and every docs page, each with the date of its last commit. |
| `assets/docs-*.js`, `assets/docs-*.css` | The docs' script and styles (hashed, cached for a year). |

The build fails if a page in `nav.json` is missing, a link between pages or to an anchor is
broken, a repository file a page links to does not exist, an em dash appears in the text, or
a variant group on a page with a method selector does not cover every method.

### Writing a page

- Start with a short frontmatter block, then one `# Title` in sentence case:

  ```md
  ---
  description: One sentence that says what the page covers (meta description, llms.txt).
  sidebar: Short label        # optional, defaults to the title
  os: [docker, debian, fedora, raspi, desktop]   # optional: shows the method selector
  ---

  # Connect a Gmail account
  ```

- Links: write relative links to other `.md` files (`[Gmail](providers/gmail.md#app-password)`).
  They work on GitHub, and the build turns them into site URLs. Relative links to other
  repository files (`../deploy/caddy/Caddyfile`) become links to the file on GitHub. Anchors
  are GitHub's: the heading text in lower case, spaces as hyphens, punctuation removed.
- Notes use GitHub's alert syntax: `> [!NOTE]`, `> [!TIP]`, `> [!IMPORTANT]`, `> [!WARNING]`,
  `> [!CAUTION]`.
- A blockquote that starts with `**Check:**` or `**If it did not work:**` is shown as a check
  or a fix box. Every setup step ends with both.
- Code blocks always name a language (`sh`, `yaml`, `ini`, `json`, `nginx`, `text`, ...). Every
  block gets a copy button, so `sh` blocks contain only commands: no `$` prompts, and output
  goes in a separate `text` block.
- Pictures: link the files in `apps/site/public/img/` relatively
  (`![Alt text](../apps/site/public/img/rules.webp)`); they are served from `/img/`.

### Install methods (the selector)

A page whose frontmatter has `os:` shows a selector at the top. The choice is stored in
`localStorage` (`postern-docs-os`) and applies on every page. Wrap the text that differs:

```md
::: os docker
Docker Compose text and commands.
:::
::: os debian fedora raspi
Text shared by the three systemd installs.
:::
::: os desktop
What to do with the desktop app's built-in Hub.
:::
```

Consecutive `::: os` blocks form a group, and every group must cover each method in the
page's `os:` list. Without JavaScript all variants are shown, each under its name.

| Id | Label |
|---|---|
| `docker` | Docker Compose |
| `debian` | Debian and Ubuntu |
| `fedora` | Fedora and RHEL |
| `raspi` | Raspberry Pi OS |
| `desktop` | Desktop app (built-in Hub) |

### Writing style

Plain, short sentences. Sentence case headings. No hype and no em dashes. Name UI elements in
bold as they appear (**Settings → Mailboxes**). Only document what the code does today, and say
plainly what does not exist yet.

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
