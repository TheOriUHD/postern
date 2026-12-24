# Website

The public site at **https://posternmail.app** and the documentation under `/docs/`. Astro, static
output, no trackers, nothing loaded from third parties. The one exception to "only this origin":
the download page reads `stable/latest.json` from the update server (`updates.posternmail.app`,
see docs/dev/UPDATES.md) for the version and file sizes.

```
apps/site/
  src/pages/, src/pages/de/       one file per page
  src/components/, src/i18n.ts    the home and download pages and their copy
  src/content/*.html              Postern+, changelog, privacy, imprint and 404 text (EN and DE)
  src/styles/                     site.css has the tokens, header and footer
  src/docs/                       the docs' script and styles
  docs-plugin/                    turns ../../docs/*.md into pages, with the site's header/footer
  public/                         copied as is: fonts/, img/, theme.js, _headers, _redirects ...
  scripts/postbuild.mjs           builds the docs after Astro, checks placeholders
  scripts/check-dist.mjs          runs after every build (see below)
  scripts/screenshots.mjs, webp.sh   how the screenshots are made
```

## Build

```sh
pnpm install
pnpm --filter ./apps/site build      # output: apps/site/dist/
pnpm --filter ./apps/site preview    # serves dist/ on http://localhost:4173
pnpm --filter ./apps/site dev        # live preview on http://localhost:4321
pnpm --filter ./apps/site check      # astro check
```

The docs in `dev` get their header and footer from the last build, so build once first.

The imprint and privacy pages hold `{{IMPRINT_STREET}}`, `{{IMPRINT_CITY}}` and
`{{IMPRINT_EMAIL}}` in this public repository. The build fails while one is left; to try the site
without them, run `ALLOW_PLACEHOLDERS=1 pnpm --filter ./apps/site build`. Never deploy that output.

**Deploy the folder `apps/site/dist/`** as static files at the domain root. It is self-contained.
The build fails if a page loads anything from another origin, links to a local file or anchor
that does not exist, or uses an inline script or style attribute (`scripts/check-dist.mjs`).

## What the server needs to do

- Serve `/x/` from `x/index.html`, and answer unknown paths with `404.html` and status 404.
- Send the headers in `dist/_headers` (Cloudflare Pages / Netlify format): a strict
  Content-Security-Policy, HSTS and caching rules. `dist/_redirects` sends `/docs/` to the docs host.

## Changelog

Every release links to `/changelog/#<version>`, so add the version to `src/content/changelog.en.html` and
`changelog.de.html` before releasing.

## Languages

Every English page `/x/` has a German twin `/de/x/`; the imprint's is `/de/impressum/`. German copy
uses the informal "du". German docs: `docs/de/<same path>.md` becomes `/docs/de/<page>/` in the
build, served as `https://docs.posternmail.app/de/<page>/`. A page without a German file is built
from the English text, with a note and a canonical link to the English page.

## Postern+

`/plus/` describes the hosted Hub (portal at `https://plus.posternmail.app`), an invite-only beta:
sign-up needs an access code. The header's **Sign in** goes to the account instead when the
portal's non-secret hint cookie `postern_plus=1` is present. The site itself sets no cookies.

## Writing

Plain, short sentences, sentence case, no em dashes, no hype. Only claim what the docs and code
support. Say **source-available** (PolyForm Noncommercial 1.0.0 plus the additional permission),
never "open source". Theme follows the system until the visitor picks one (`postern-site-theme`).
Fonts are under the SIL Open Font License (`public/fonts/LICENSE.txt`).

## Documentation

The docs are Markdown files in the repository's `docs/` folder, the single source for both
GitHub and the website. `docs/nav.json` lists every page, in sidebar order, grouped into
sections. Only files listed there become pages; `docs/dev/` (the developer contract and design
notes) and the short pointer files such as `docs/self-hosting.md` stay GitHub-only.

The code in `docs-plugin/` renders them at build time (markdown-it, highlight.js), with no
framework and no inline scripts or styles, so the site's strict CSP applies unchanged.

### What the build writes

| Path in `dist/` | What |
|---|---|
| `docs/index.html`, `docs/<page>/index.html` | Every page. `docs/a/b.md` becomes `/docs/a/b/`, `docs/index.md` becomes `/docs/`. |
| `docs/<page>.md`, `docs/<page>/index.md` | The page as plain Markdown, with absolute links (for agents and scripts). `/docs/index.md` is the start page. |
| `docs/search-index.json` | The search index, loaded the first time someone uses search. |
| `llms.txt` | An index of the docs in the [llms.txt](https://llmstxt.org) format, in sidebar order. |
| `llms-full.txt` | Every page's Markdown in one file. |
| `sitemap.xml`, `docs/sitemap.xml` | The site's pages and the docs pages, each with the date of its last commit. |
| `_astro/docs-*.js`, `_astro/docs-*.css` | The docs' script and styles (hashed, cached for a year). |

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

To retake them, start the web app (`pnpm --filter @postern/web dev`), then:

```sh
PLAYWRIGHT_CORE=/path/to/node_modules/playwright-core node apps/site/scripts/screenshots.mjs
apps/site/scripts/webp.sh
```

The script opens `?demo=1`, hides the demo strip in the sidebar and captures at 2x (the phone
at 3x). Look at every shot for anything that could be real personal data before you keep it.

`public/og.png` (1200×630) is the logo, the headline and the light inbox screenshot. Update it
by hand if the headline changes.
