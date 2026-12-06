#!/usr/bin/env node
/**
 * Writes `<file>.sig` beside every package in a folder (.AppImage, .deb, .rpm, .tar.gz, .zip, .dmg, .exe), in the
 * format the clients check (docs/dev/UPDATES.md › Signing), with POSTERN_UPDATE_KEY_PEM or the key file. For the
 * GitHub workflow fallback; `pnpm release` signs by itself while it writes the feed.
 *
 *   node scripts/release/sign-files.mjs <folder>
 */
import { readdirSync, statSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { hashFile, keySource, loadKey, signPackage } from './signing.mjs';

const dir = process.argv[2];
if (!dir) {
  console.error('usage: node scripts/release/sign-files.mjs <folder>');
  process.exit(2);
}
let key;
try {
  key = loadKey();
} catch (e) {
  console.error(`no update-signing key (${keySource()}): ${e.message}`);
  process.exit(1);
}
const names = readdirSync(dir).filter((n) => /\.(AppImage|deb|rpm|tar\.gz|zip|dmg|exe)$/.test(n) && statSync(join(dir, n)).isFile());
if (!names.length) {
  console.error(`no packages in ${dir}`);
  process.exit(1);
}
for (const name of names) {
  const { sha512 } = await hashFile(join(dir, name));
  writeFileSync(join(dir, `${name}.sig`), `${signPackage(key, name, sha512)}\n`);
  console.log(`signed ${name}`);
}
