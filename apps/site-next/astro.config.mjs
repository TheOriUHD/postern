import { defineConfig } from 'astro/config';

export default defineConfig({
  site: 'https://posternmail.app',
  devToolbar: { enabled: false },
  // The site's CSP allows no inline scripts or style sheets, so every one is a file.
  build: { inlineStylesheets: 'never' },
  vite: { build: { assetsInlineLimit: 0 } },
});
