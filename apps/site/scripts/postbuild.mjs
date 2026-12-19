// After `astro build`: the German 404 where static hosts look for it, then the documentation
// (docs-plugin/) under dist/docs/ with the site's header and footer, llms.txt and the sitemaps.
// The imprint's address and contact are {{IMPRINT_...}} placeholders in the public source: the
// build fails while one is left, unless ALLOW_PLACEHOLDERS=1.
import { cpSync, existsSync, readdirSync, readFileSync, rmSync } from 'node:fs';
import { join } from 'node:path';
import { buildDocsSite } from '../docs-plugin/index.mjs';

const dist = join(import.meta.dirname, '..', 'dist');

if (existsSync(join(dist, 'de/404/index.html'))) {
  cpSync(join(dist, 'de/404/index.html'), join(dist, 'de/404.html'));
  rmSync(join(dist, 'de/404'), { recursive: true });
}

console.log(`postbuild: ${await buildDocsSite()} docs pages`);

const placeholders = readdirSync(dist, { recursive: true })
  .filter(f => f.endsWith('.html'))
  .flatMap(f => [...readFileSync(join(dist, f), 'utf8').matchAll(/\{\{IMPRINT_\w*\}\}/g)].map(m => `${f}: ${m[0]}`));
if (placeholders.length) {
  const list = [...new Set(placeholders)].join('\n  ');
  if (process.env.ALLOW_PLACEHOLDERS !== '1') {
    console.error(`Placeholders left (fill them in src/content/imprint.*.html and privacy.*.html, or set ALLOW_PLACEHOLDERS=1):\n  ${list}`);
    process.exit(1);
  }
  console.warn(`postbuild: WARNING, placeholders left:\n  ${list}`);
}
