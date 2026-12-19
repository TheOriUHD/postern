import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

/** The Postern+ service; it serves the built portal and its API on the same origin. */
const SERVICE = process.env.POSTERN_PLUS_URL ?? "http://localhost:8790";

/**
 * Preload the two fonts used on first paint (Instrument Sans, Bricolage Grotesque; Latin subset).
 * Vite hashes the font files, so the tags are written into the built index.html from the bundle.
 */
function preloadFonts(): Plugin {
  const first = /(?:instrument-sans|bricolage-grotesque)-latin-(?:wght|wdth)-normal-[\w-]+\.woff2$/;
  return {
    name: "postern-plus-preload-fonts",
    apply: "build",
    transformIndexHtml: {
      order: "post",
      handler(_html, ctx) {
        const files = Object.keys(ctx.bundle ?? {}).filter((f) => first.test(f));
        return files.map((f) => ({
          tag: "link",
          attrs: { rel: "preload", as: "font", type: "font/woff2", crossorigin: "", href: `/${f}` },
          injectTo: "head" as const,
        }));
      },
    },
  };
}

// changeOrigin: false keeps the browser's Host header, so the service's same-origin check passes.
const proxied = { target: SERVICE, changeOrigin: false };

export default defineConfig({
  base: "/",
  plugins: [react(), preloadFonts()],
  server: {
    port: 5190,
    strictPort: true,
    proxy: {
      "/api": proxied,
      "/oauth": proxied,
      "/.well-known": proxied,
      "/webhooks": proxied,
    },
  },
  preview: { port: 4190 },
  build: {
    outDir: "dist",
    assetsDir: "assets",
    sourcemap: false,
    target: "es2022",
    chunkSizeWarningLimit: 900,
  },
  test: {
    include: ["test/**/*.test.{ts,tsx}"],
    environment: "node",
  },
} as Parameters<typeof defineConfig>[0]);
