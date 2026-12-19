// After `astro build`: the German 404 where static hosts look for it, the shared header and
// footer for the docs site (dist/chrome/), and a check that no local link is dead.
import { cpSync, existsSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join, relative } from 'node:path';

const dist = join(import.meta.dirname, '..', 'dist');
const read = file => readFileSync(join(dist, file), 'utf8');

if (existsSync(join(dist, 'de/404/index.html'))) {
  cpSync(join(dist, 'de/404/index.html'), join(dist, 'de/404.html'));
  rmSync(join(dist, 'de/404'), { recursive: true });
}

mkdirSync(join(dist, 'chrome'), { recursive: true });
const styles = new Set();
const scripts = new Set(['/theme.js']);
for (const [lang, file] of [['en', 'index.html'], ['de', 'de/index.html']]) {
  const html = read(file);
  const other = lang === 'en' ? '/de/' : '/';
  const part = pattern => {
    const found = pattern.exec(html);
    if (!found) throw new Error(`chrome: ${pattern} not found in ${file}`);
    // {{alt}} is the same page in the other language, as in apps/site/chrome.
    return found[0].replaceAll(`href="${other}"`, 'href="{{alt}}"') + '\n';
  };
  writeFileSync(join(dist, `chrome/header.${lang}.html`), part(/<header class="topbar[\s\S]*?<\/header>/));
  writeFileSync(join(dist, `chrome/footer.${lang}.html`), part(/<footer class="wrap[\s\S]*?<\/footer>/));
  for (const m of html.matchAll(/<link rel="stylesheet" href="([^"]+)"/g)) styles.add(m[1]);
  for (const m of html.matchAll(/<script type="module" src="([^"]+)"/g)) if (/Site\.astro/.test(m[1])) scripts.add(m[1]);
}
// The icons are inline SVG in the partials, so the sprite only carries the brand mark.
const mark = read('favicon.svg').replace(/<style>.*?<\/style>/s, '').replaceAll('class="b"', 'fill="currentColor"');
writeFileSync(join(dist, 'chrome/sprite.html'), `<svg width="0" height="0" aria-hidden="true" focusable="false"><symbol id="mark" viewBox="0 0 32 32">${mark.replace(/^[\s\S]*?<svg[^>]*>|<\/svg>\s*$/g, '')}</symbol></svg>\n`);
// Stable names for what the partials need.
writeFileSync(join(dist, 'chrome/chrome.css'), [...styles].map(read).join('\n'));
writeFileSync(join(dist, 'chrome/assets.json'), JSON.stringify({ styles: [...styles], scripts: [...scripts] }, null, 2) + '\n');

// Every local href and #anchor on every page has to exist.
const pages = readdirSync(dist, { recursive: true }).filter(f => f.endsWith('.html') && !f.startsWith('chrome'));
const problems = [];
for (const page of pages) {
  const here = '/' + page.replace(/index\.html$/, '');
  for (const [, href] of read(page).matchAll(/<a\s[^>]*?href="([^"]*)"/g)) {
    if (/^(https?:|mailto:)/.test(href)) continue;
    const url = new URL(href, 'http://site' + here);
    const file = url.pathname.endsWith('/') ? url.pathname + 'index.html' : url.pathname;
    if (!href || !existsSync(join(dist, file))) { problems.push(`${page}: ${href || '(empty)'}`); continue; }
    const id = url.hash.slice(1);
    // The download page's #macos, #windows and #linux pick a tab by script.
    if (id && !new RegExp(`id="(os-)?${id}"`).test(read(relative(dist, join(dist, file))))) problems.push(`${page}: ${href}`);
  }
}
if (problems.length) {
  console.error('Dead links:\n' + [...new Set(problems)].join('\n'));
  process.exit(1);
}
console.log(`postbuild: chrome partials written, ${pages.length} pages with no dead local links`);
