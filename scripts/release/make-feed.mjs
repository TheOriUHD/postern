#!/usr/bin/env node
/**
 * Makes a feed folder from packages that were built elsewhere (the GitHub workflow fallback, or a part rebuilt by
 * hand): recognizes each file's target by its name, signs it and writes `<channel>/latest.json`. `pnpm release` does
 * the same as part of its run.
 *
 *   node scripts/release/make-feed.mjs <folder with packages> --version 0.9.0 [--channel stable] [--out feed] [--no-image]
 *
 * Then: node scripts/release/verify-feed.mjs <out> && node scripts/release/publish-feed.mjs <out> --version 0.9.0
 */
import { existsSync, readdirSync, statSync } from 'node:fs';
import { basename, dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { collectPackages, writeFeed } from './manifest.mjs';
import { keySource, loadKey } from './signing.mjs';

const ROOT = join(dirname(fileURLToPath(import.meta.url)), '..', '..');
const argv = process.argv.slice(2);
const val = (n) => (argv.includes(n) ? argv[argv.indexOf(n) + 1] : undefined);
const dir = argv.find((a, i) => !a.startsWith('--') && !['--version', '--channel', '--out'].includes(argv[i - 1]));
const version = val('--version');
if (!dir || !version) {
  console.error('usage: node scripts/release/make-feed.mjs <folder> --version <v> [--channel stable|beta] [--out <feed>] [--no-image]');
  process.exit(2);
}
const files = readdirSync(dir).filter((n) => !n.endsWith('.sig') && statSync(join(dir, n)).isFile()).map((n) => resolve(dir, n));
const part = (f) => {
  const n = basename(f);
  if (n.startsWith('postern-hub')) return 'hub';
  if (/\.(AppImage|deb)$/.test(n)) return 'linux';
  if (/\.(dmg|zip)$/.test(n)) return 'mac';
  if (/\.exe$/.test(n)) return 'windows';
  return 'other';
};
const parts = { hub: [], linux: [], mac: [], windows: [] };
for (const f of files) parts[part(f)]?.push(f);
const { packages, ignored } = collectPackages(parts);
let key;
try {
  key = loadKey();
} catch (e) {
  console.error(`no update-signing key (${keySource()}): ${e.message}`);
  process.exit(1);
}
const out = resolve(val('--out') ?? 'feed');
const install = join(ROOT, 'deploy', 'install.sh');
const installWin = join(ROOT, 'deploy', 'install.ps1');
const manifest = await writeFeed({ feedDir: out, channel: val('--channel') ?? 'stable', version, packages, key, image: argv.includes('--no-image') ? null : undefined, installScript: existsSync(install) ? install : undefined, windowsInstallScript: existsSync(installWin) ? installWin : undefined });
console.log(`${Object.keys(manifest.files).length} entries in ${out}; ignored: ${ignored.join(', ') || 'nothing'}`);
