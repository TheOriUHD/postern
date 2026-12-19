// Vite plugin: the documentation under /docs/, built from the repository's docs/*.md, and
// the German documentation under /docs/de/, from docs/de/*.md (English where a page has no
// translation yet).
//   build: adds the docs entry (src/docs.js, which imports styles.css and docs.css), then
//          writes every page, the Markdown copies, the search index, llms.txt, llms-full.txt
//          and sitemap.xml into dist/ (see render.mjs).
//   dev:   renders the same files on request, so `vite dev` shows the docs with live reload.
import { join } from "node:path";
import { buildDocs, REPO_ROOT } from "./render.mjs";

const ENTRY = "src/docs.js";
const TYPES = { html: "text/html", md: "text/markdown", txt: "text/plain", json: "application/json", xml: "application/xml" };

export default function docs() {
  let root;
  return {
    name: "postern-docs",
    config(config) {
      root = config.root;
      const input = config.build?.rollupOptions?.input ?? {};
      return { build: { rollupOptions: { input: { ...input, docs: join(root, ENTRY) } } } };
    },
    generateBundle(_options, bundle) {
      const chunk = Object.values(bundle).find((c) => c.type === "chunk" && c.isEntry && c.name === "docs");
      if (!chunk) this.error("docs entry chunk not found");
      // The stylesheets of the entry and of the chunks it imports (styles.css is shared with
      // the other pages, so Vite puts it in its own file), in import order.
      const css = [];
      const seen = new Set();
      const collect = (c) => {
        if (!c || seen.has(c.fileName)) return;
        seen.add(c.fileName);
        for (const name of c.imports ?? []) collect(bundle[name]);
        for (const f of c.viteMetadata?.importedCss ?? []) if (!css.includes(`/${f}`)) css.push(`/${f}`);
      };
      collect(chunk);
      const { files, errors, pages } = buildDocs({ css, js: [`/${chunk.fileName}`] });
      if (errors.length) this.error(`docs: ${errors.length} problem(s):\n  ${errors.join("\n  ")}`);
      for (const [fileName, source] of files) this.emitFile({ type: "asset", fileName, source });
      this.info?.(`docs: ${pages.length} pages`);
    },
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
          const { files, errors } = buildDocs({ css: [], js: [`/${ENTRY}`] }, { docsHost: false });
          for (const e of errors) server.config.logger.warn(e);
          let key = path.slice(1);
          if (key.endsWith("/")) key += "index.html";
          else if (!files.has(key) && files.has(`${key}/index.html`)) {
            res.writeHead(301, { Location: `${path}/` }).end();
            return;
          }
          let body = files.get(key);
          if (body === undefined) return next();
          const ext = key.split(".").pop();
          if (ext === "html") body = await server.transformIndexHtml(path, body);
          res.writeHead(200, { "Content-Type": `${TYPES[ext] ?? "text/plain"}; charset=utf-8` }).end(body);
        } catch (err) {
          next(err);
        }
      });
    },
  };
}
