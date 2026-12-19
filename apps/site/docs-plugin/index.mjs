// The documentation under /docs/, built from the repository's docs/*.md, and the German
// documentation under /docs/de/, from docs/de/*.md (English where a page has no translation yet).
//   build: scripts/postbuild.mjs calls buildDocsSite() after `astro build`. It bundles the docs'
//          script and styles (src/docs/docs.js) and writes every page, the Markdown copies, the
//          search index, llms.txt, llms-full.txt and both sitemaps into dist/ (see render.mjs).
//   dev:   docsDev() is a Vite plugin that renders the same files on request (live reload).
import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { build } from "vite";
import { headerScripts } from "./chrome.mjs";
import { buildDocs, REPO_ROOT } from "./render.mjs";

const ENTRY = "src/docs/docs.js";
const TYPES = { html: "text/html", md: "text/markdown", txt: "text/plain", json: "application/json", xml: "application/xml" };
const SITE_DIR = join(import.meta.dirname, "..");

export async function buildDocsSite() {
  const out = join(SITE_DIR, "dist");
  const result = await build({
    root: SITE_DIR,
    configFile: false,
    publicDir: false,
    logLevel: "warn",
    build: { outDir: out, emptyOutDir: false, assetsDir: "_astro", assetsInlineLimit: 0, rollupOptions: { input: { docs: join(SITE_DIR, ENTRY) } } },
  });
  const bundle = [result].flat().flatMap((r) => r.output);
  const entry = bundle.find((c) => c.type === "chunk" && c.isEntry);
  const css = [...(entry.viteMetadata?.importedCss ?? [])].map((f) => `/${f}`);
  const { files, errors, pages } = buildDocs({ css, js: [`/${entry.fileName}`, ...headerScripts()] });
  if (errors.length) throw new Error(`docs: ${errors.length} problem(s):\n  ${errors.join("\n  ")}`);
  for (const [name, source] of files) {
    const file = join(out, name);
    mkdirSync(dirname(file), { recursive: true });
    writeFileSync(file, source);
  }
  return pages.length;
}

export function docsDev() {
  return {
    name: "postern-docs",
    apply: "serve",
    configureServer(server) {
      server.watcher.add(join(REPO_ROOT, "docs"));
      server.watcher.on("change", (file) => {
        if (file.startsWith(join(REPO_ROOT, "docs"))) server.ws.send({ type: "full-reload" });
      });
      server.middlewares.use(async (req, res, next) => {
        const path = decodeURIComponent((req.url ?? "/").split("?")[0]);
        // The German docs: /de/docs/x/ on the site is /docs/de/x/ of the build.
        if (path === "/de/docs" || path.startsWith("/de/docs/")) {
          res.writeHead(301, { Location: `/docs/de${path.slice(8) || "/"}` }).end();
          return;
        }
        const wanted = ["/llms.txt", "/llms-full.txt", "/sitemap.xml"].includes(path) || path === "/docs" || path.startsWith("/docs/");
        if (!wanted) return next();
        if (path === "/docs") {
          res.writeHead(301, { Location: "/docs/" }).end();
          return;
        }
        try {
          const { files, errors } = buildDocs({ css: [], js: ["/@vite/client", `/${ENTRY}`] }, { docsHost: false });
          for (const e of errors) server.config.logger.warn(e);
          let key = path.slice(1);
          if (key.endsWith("/")) key += "index.html";
          else if (!files.has(key) && files.has(`${key}/index.html`)) {
            res.writeHead(301, { Location: `${path}/` }).end();
            return;
          }
          const body = files.get(key);
          if (body === undefined) return next();
          const ext = key.split(".").pop();
          res.writeHead(200, { "Content-Type": `${TYPES[ext] ?? "text/plain"}; charset=utf-8` }).end(body);
        } catch (err) {
          next(err);
        }
      });
    },
  };
}
