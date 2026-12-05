import { resolve } from "node:path";
import { defineConfig } from "vite";

const root = import.meta.dirname;

// A plain multi-page static site: every page is an HTML file, Vite only bundles and hashes
// the stylesheet and the one small script. Everything under public/ is copied as is.
export default defineConfig({
  root,
  base: "/",
  appType: "mpa",
  build: {
    outDir: "dist",
    emptyOutDir: true,
    assetsInlineLimit: 0,
    rollupOptions: {
      input: {
        home: resolve(root, "index.html"),
        privacy: resolve(root, "privacy/index.html"),
        notFound: resolve(root, "404.html"),
      },
    },
  },
  server: { port: 4321, strictPort: true },
  preview: { port: 4173 },
});
