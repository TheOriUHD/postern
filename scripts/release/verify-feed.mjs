#!/usr/bin/env node
/**
 * Checks a feed folder (local, before publishing) or the live feed (a URL) the way a client does: every entry of
 * `<channel>/latest.json` must have the size and sha512 it states, and a signature that verifies with the public key
 * in deploy/updates/update-signing.pub.
 *
 *   node scripts/release/verify-feed.mjs <feed folder> [--channel stable|beta] [--require-all]
 *   node scripts/release/verify-feed.mjs https://postern-updates.theoriginuhd.de [--channel stable]
 *
 * Exit code 0 when everything checks out, 1 otherwise.
 */
import { createHash } from 'node:crypto';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { REQUIRED_TARGETS, verifyFeed } from './manifest.mjs';
import { isSigned, readPublicKey } from './signing.mjs';

const ROOT = join(dirname(fileURLToPath(import.meta.url)), '..', '..');
export const PUBLIC_KEY_FILE = join(ROOT, 'deploy', 'updates', 'update-signing.pub');

/** The live feed, over HTTP: downloads every file (use it after publishing; it fetches everything once). */
export async function verifyRemote(base, channel, publicKey, fetchImpl = fetch) {
  const problems = [];
  const res = await fetchImpl(`${base}/${channel}/latest.json`, { cache: 'no-store' });
  if (!res.ok) return { manifest: null, problems: [`${channel}/latest.json: HTTP ${res.status}`], checked: 0 };
  const manifest = await res.json();
  let checked = 0;
  for (const [target, entry] of Object.entries(manifest.files ?? {})) {
    if (!entry.file) continue;
    const name = entry.file.split('/').pop();
    if (!isSigned(publicKey, name, entry.sha512, entry.sig)) problems.push(`${target}: signature does not verify`);
    const file = await fetchImpl(`${base}/${channel}/${entry.file}`);
    if (!file.ok) {
      problems.push(`${target}: HTTP ${file.status}`);
      continue;
    }
    const buf = Buffer.from(await file.arrayBuffer());
    if (buf.length !== entry.size) problems.push(`${target}: size ${buf.length}, manifest says ${entry.size}`);
    if (createHash('sha512').update(buf).digest('base64') !== entry.sha512) problems.push(`${target}: sha512 differs`);
    const sig = await fetchImpl(`${base}/${channel}/${entry.file}.sig`);
    if (!sig.ok || (await sig.text()).trim() !== entry.sig) problems.push(`${target}: .sig missing or different`);
    checked++;
  }
  return { manifest, problems, checked };
}

async function main() {
  const argv = process.argv.slice(2);
  const at = argv.indexOf('--channel');
  const channel = at >= 0 ? argv[at + 1] : 'stable';
  const where = argv.find((a, i) => !a.startsWith('--') && argv[i - 1] !== '--channel');
  if (!where) {
    console.error('usage: node scripts/release/verify-feed.mjs <feed folder | https://…> [--channel stable|beta] [--require-all]');
    process.exit(2);
  }
  const publicKey = readPublicKey(PUBLIC_KEY_FILE);
  const required = argv.includes('--require-all') ? REQUIRED_TARGETS : [];
  const result = /^https?:\/\//.test(where) ? await verifyRemote(where.replace(/\/$/, ''), channel, publicKey) : await verifyFeed(where, channel, publicKey, { required });
  if (result.manifest) {
    for (const [target, entry] of Object.entries(result.manifest.files ?? {})) {
      console.log(`${target.padEnd(22)} ${entry.file ?? `${entry.image}:${entry.tag}`}${entry.size ? ` (${entry.size} bytes)` : ''}`);
    }
  }
  if (result.problems.length) {
    for (const p of result.problems) console.error(`✗ ${p}`);
    process.exit(1);
  }
  console.log(`✓ ${channel} ${result.manifest.version}: ${result.checked} files, sizes, sha512 and signatures check out against ${PUBLIC_KEY_FILE.replace(`${ROOT}/`, '')}`);
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) await main();
