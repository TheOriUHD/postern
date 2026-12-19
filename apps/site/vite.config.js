import { resolve } from "node:path";
import { defineConfig } from "vite";
import siteChrome from "./chrome/index.mjs";
import docs from "./docs-plugin/index.mjs";

const root = import.meta.dirname;

// A plain multi-page static site: every page is an HTML file, Vite only bundles and hashes
// the stylesheets and the small scripts. Everything under public/ is copied as is.
// The docs plugin adds /docs/ (from the repository's docs/*.md), llms.txt and sitemap.xml.
// The chrome plugin fills in the header, footer and icons every page shares (chrome/).
// German pages live under /de/, the German docs under /docs/de/.
export default defineConfig({
  root,
  base: "/",
  appType: "mpa",
  plugins: [siteChrome(), docs()],
  build: {
    outDir: "dist",
    emptyOutDir: true,
    assetsInlineLimit: 0,
    rollupOptions: {
      input: {
        home: resolve(root, "index.html"),
        privacy: resolve(root, "privacy/index.html"),
        download: resolve(root, "download/index.html"),
        plus: resolve(root, "plus/index.html"),
        notFound: resolve(root, "404.html"),
        deHome: resolve(root, "de/index.html"),
        dePrivacy: resolve(root, "de/privacy/index.html"),
        deDownload: resolve(root, "de/download/index.html"),
        dePlus: resolve(root, "de/plus/index.html"),
        deNotFound: resolve(root, "de/404.html"),
      },
    },
  },
  server: { port: 4321, strictPort: true, fs: { allow: [resolve(root, "../..")] } },
  preview: { port: 4173 },
});
