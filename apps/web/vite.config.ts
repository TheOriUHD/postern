import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

const HUB = process.env.POSTERN_HUB_URL ?? process.env.MC_HUB_URL ?? "http://127.0.0.1:8080";

/**
 * Preload the two text fonts used on first paint (Instrument Sans, Bricolage Grotesque; Latin
 * subset). Vite hashes the font files, so the tags are written into the built index.html from the bundle.
 */
function preloadFonts(): Plugin {
  const first = /(?:instrument-sans|bricolage-grotesque)-latin-(?:wght|wdth)-normal-[\w-]+\.woff2$/;
  return {
    name: "postern-preload-fonts",
    apply: "build",
    transformIndexHtml: {
      order: "post",
      handler(_html, ctx) {
        const files = Object.keys(ctx.bundle ?? {}).filter((f) => first.test(f));
        return files.map((f) => ({
          tag: "link",
          attrs: { rel: "preload", as: "font", type: "font/woff2", crossorigin: "", href: `${ctx.server ? "" : "/"}${f}` },
          injectTo: "head" as const,
        }));
      },
    },
  };
}

export default defineConfig({
  plugins: [react(), preloadFonts()],
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      // changeOrigin: false keeps the browser's Host header so the Hub's same-origin CSRF check passes.
      "/api": { target: HUB, changeOrigin: false, ws: true },
    },
  },
  preview: { port: 4173 },
  build: {
    outDir: "dist",
    assetsDir: "assets",
    sourcemap: false,
    target: "es2022",
    chunkSizeWarningLimit: 900,
  },
  test: {
    include: ["test/**/*.test.ts", "src/**/*.test.ts"],
    environment: "node",
  },
} as Parameters<typeof defineConfig>[0]);
