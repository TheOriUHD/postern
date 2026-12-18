/**
 * The feed a release produces (docs/dev/UPDATES.md › The feed, The manifest): which package is which target, the
 * folder layout that mirrors the bucket, `<channel>/latest.json`, and the check of all of it against the public key.
 *
 *   <feed>/install.sh
 *   <feed>/install.ps1
 *   <feed>/<channel>/latest.json
 *   <feed>/<channel>/<version>/<file>
 *   <feed>/<channel>/<version>/<file>.sig
 */
import { copyFileSync, existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from 'node:fs';
import { basename, join } from 'node:path';
import { hashFile, isSigned, signPackage } from './signing.mjs';

export const SCHEMA = 1;
export const CHANNELS = ['stable', 'beta'];
export const HUB_IMAGE = 'ghcr.io/theoriuhd/postern-hub';

/** Semver as the release takes it: 1.2.3, or 1.2.3-beta.4 (a prerelease, beta channel only). */
const VERSION = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$/;

export function parseVersion(v) {
  const m = VERSION.exec(String(v ?? ''));
  if (!m) return null;
  return { major: Number(m[1]), minor: Number(m[2]), patch: Number(m[3]), pre: m[4] ? m[4].split('.') : [] };
}

export const isPrerelease = (v) => (parseVersion(v)?.pre.length ?? 0) > 0;

/** Semver precedence: negative when a < b, 0 when equal, positive when a > b. Throws on a version that isn't one. */
export function compareVersions(a, b) {
  const x = parseVersion(a);
  const y = parseVersion(b);
  if (!x || !y) throw new Error(`not a version: ${x ? b : a}`);
  for (const k of ['major', 'minor', 'patch']) if (x[k] !== y[k]) return x[k] - y[k];
  if (!x.pre.length || !y.pre.length) return y.pre.length - x.pre.length;
  for (let i = 0; i < Math.max(x.pre.length, y.pre.length); i++) {
    const p = x.pre[i];
    const q = y.pre[i];
    if (p === undefined) return -1;
    if (q === undefined) return 1;
    const pn = /^\d+$/.test(p);
    const qn = /^\d+$/.test(q);
    if (pn && qn && Number(p) !== Number(q)) return Number(p) - Number(q);
    if (pn !== qn) return pn ? -1 : 1;
    if (p !== q) return p < q ? -1 : 1;
  }
  return 0;
}

/** Which channels a version may go to: prereleases only to beta. Returns an error message or null. */
export function channelProblem(version, channel) {
  if (!CHANNELS.includes(channel)) return `unknown channel "${channel}" (stable or beta)`;
  if (channel === 'stable' && isPrerelease(version)) return `${version} is a prerelease: release it with --channel beta`;
  return null;
}

/**
 * The manifest target of a package, from the part that built it and its file name, or null when it isn't one
 * the feed carries (checksums, SBOMs, the relay).
 */
export function targetOf(part, name) {
  const n = name.toLowerCase();
  switch (part) {
    case 'mac':
      if (n.endsWith('.dmg')) return 'macos-universal-dmg';
      if (n.endsWith('.zip')) return 'macos-universal-zip';
      return null;
    case 'windows':
      if (!n.endsWith('.exe')) return null;
      if (/arm64/.test(n)) return 'windows-arm64-setup';
      if (/x64|amd64|x86_64/.test(n)) return 'windows-x64-setup';
      return null;
    case 'linux': {
      const arch = /arm64|aarch64/.test(n) ? 'arm64' : /x86_64|amd64|x64/.test(n) ? 'x64' : null;
      if (!arch) return null;
      if (n.endsWith('.appimage')) return `linux-${arch}-appimage`;
      if (n.endsWith('.deb')) return `linux-${arch}-deb`;
      return null;
    }
    case 'hub': {
      if (!n.startsWith('postern-hub')) return null;
      let m = /^postern-hub_[^_]+_(linux|darwin)_(amd64|arm64)\.tar\.gz$/.exec(n);
      if (m) return `hub-${m[1]}-${m[2]}`;
      m = /^postern-hub_[^_]+_windows_(amd64|arm64)\.zip$/.exec(n);
      if (m) return `hub-windows-${m[1]}`;
      m = /^postern-hub_[^_]+_(amd64|arm64)\.deb$/.exec(n);
      if (m) return `hub-linux-${m[1]}-deb`;
      m = /^postern-hub-[^-].*\.(x86_64|aarch64)\.rpm$/.exec(n);
      if (m) return `hub-linux-${m[1] === 'x86_64' ? 'amd64' : 'arm64'}-rpm`;
      return null;
    }
    default:
      return null;
  }
}

/** The targets every complete release has (the rest are optional extras such as the Hub's .deb and .rpm). */
export const REQUIRED_TARGETS = [
  'macos-universal-zip',
  'macos-universal-dmg',
  'windows-x64-setup',
  'windows-arm64-setup',
  'linux-x64-appimage',
  'linux-x64-deb',
  'linux-arm64-appimage',
  'linux-arm64-deb',
  'hub-linux-amd64',
  'hub-linux-arm64',
  'hub-darwin-arm64',
  'hub-darwin-amd64',
  'hub-windows-amd64',
  'hub-windows-arm64',
];

/**
 * Picks the packages of each part: `parts` is `{ hub: [paths], linux: [...], mac: [...], windows: [...] }`. Returns
 * `{ packages: [{ target, path, name }], ignored: [names] }`; two files for one target are an error.
 */
export function collectPackages(parts) {
  const packages = [];
  const ignored = [];
  const seen = new Map();
  for (const [part, paths] of Object.entries(parts)) {
    for (const path of paths) {
      const name = basename(path);
      const target = targetOf(part, name);
      if (!target) {
        ignored.push(name);
        continue;
      }
      if (seen.has(target)) throw new Error(`two files for ${target}: ${seen.get(target)} and ${name}`);
      seen.set(target, name);
      packages.push({ target, path, name });
    }
  }
  return { packages, ignored };
}

/**
 * Lays out the feed for one release: copies each package into `<feed>/<channel>/<version>/`, signs it (`<file>.sig`)
 * and writes `<channel>/latest.json`. `image` adds the `hub-image` entry. Returns the manifest.
 */
export async function writeFeed({ feedDir, channel, version, date = new Date(), notes, packages, key, image = HUB_IMAGE, installScript, windowsInstallScript }) {
  const problem = channelProblem(version, channel);
  if (problem) throw new Error(problem);
  const dir = join(feedDir, channel, version);
  mkdirSync(dir, { recursive: true });
  const files = {};
  for (const p of [...packages].sort((a, b) => a.target.localeCompare(b.target))) {
    const dest = join(dir, p.name);
    if (p.path !== dest) copyFileSync(p.path, dest);
    const { sha512, size } = await hashFile(dest);
    const sig = signPackage(key, p.name, sha512);
    writeFileSync(`${dest}.sig`, `${sig}\n`);
    files[p.target] = { file: `${version}/${p.name}`, size, sha512, sig };
  }
  if (image) files['hub-image'] = { image, tag: version };
  const manifest = {
    schema: SCHEMA,
    version,
    date: (date instanceof Date ? date : new Date(date)).toISOString().replace(/\.\d{3}Z$/, 'Z'),
    notes: notes ?? `https://posternmail.app/changelog/#${version}`,
    files,
  };
  writeFileSync(join(feedDir, channel, 'latest.json'), `${JSON.stringify(manifest, null, 2)}\n`);
  if (installScript) copyFileSync(installScript, join(feedDir, 'install.sh'));
  if (windowsInstallScript) copyFileSync(windowsInstallScript, join(feedDir, 'install.ps1'));
  return manifest;
}

/**
 * Checks a feed folder the way a client would, against the public key: every entry of `<channel>/latest.json` must
 * name a file in the channel's folder whose size and sha512 match, whose `sig` verifies, and whose `.sig` file says
 * the same. Returns `{ manifest, problems, checked }`; no problems means it may be published.
 */
export async function verifyFeed(feedDir, channel, publicKey, { required = [] } = {}) {
  const problems = [];
  const path = join(feedDir, channel, 'latest.json');
  if (!existsSync(path)) return { manifest: null, problems: [`${channel}/latest.json is missing`], checked: 0 };
  let manifest;
  try {
    manifest = JSON.parse(readFileSync(path, 'utf8'));
  } catch (e) {
    return { manifest: null, problems: [`${channel}/latest.json is not JSON: ${e.message}`], checked: 0 };
  }
  if (manifest.schema !== SCHEMA) problems.push(`schema is ${manifest.schema}, expected ${SCHEMA}`);
  if (!parseVersion(manifest.version)) problems.push(`version "${manifest.version}" is not a version`);
  if (!manifest.files || typeof manifest.files !== 'object') return { manifest, problems: [...problems, 'no files'], checked: 0 };
  const listed = new Set();
  let checked = 0;
  for (const [target, entry] of Object.entries(manifest.files)) {
    if (target === 'hub-image') {
      if (entry.image !== HUB_IMAGE || entry.tag !== manifest.version) problems.push(`hub-image is ${entry.image}:${entry.tag}, expected ${HUB_IMAGE}:${manifest.version}`);
      if (entry.digest !== undefined && !/^sha256:[0-9a-f]{64}$/.test(entry.digest)) problems.push(`hub-image digest "${entry.digest}" is not a sha256 digest`);
      continue;
    }
    const where = `${target} (${entry?.file})`;
    const parts = typeof entry?.file === 'string' ? entry.file.split('/') : [];
    if (parts.length !== 2 || parts[0] !== manifest.version || parts.some((s) => !s || s === '.' || s === '..')) {
      problems.push(`${where}: file must be "<version>/<name>"`);
      continue;
    }
    const file = join(feedDir, channel, ...parts);
    listed.add(parts[1]);
    if (!existsSync(file)) {
      problems.push(`${where}: missing`);
      continue;
    }
    const { sha512, size } = await hashFile(file);
    if (size !== entry.size) problems.push(`${where}: size ${size}, manifest says ${entry.size}`);
    if (sha512 !== entry.sha512) problems.push(`${where}: sha512 differs from the manifest`);
    if (!isSigned(publicKey, parts[1], entry.sha512, entry.sig)) problems.push(`${where}: signature does not verify with the public key`);
    const sigFile = `${file}.sig`;
    if (!existsSync(sigFile)) problems.push(`${where}: no .sig file`);
    else if (readFileSync(sigFile, 'utf8').trim() !== entry.sig) problems.push(`${where}: .sig file differs from the manifest`);
    checked++;
  }
  for (const target of required) if (!manifest.files[target]) problems.push(`${target}: not in the release`);
  const versionDir = join(feedDir, channel, String(manifest.version));
  if (existsSync(versionDir)) {
    for (const name of readdirSync(versionDir)) {
      if (!statSync(join(versionDir, name)).isFile()) continue;
      const base = name.endsWith('.sig') ? name.slice(0, -4) : name;
      if (!listed.has(base)) problems.push(`${channel}/${manifest.version}/${name} is not in the manifest`);
    }
  }
  return { manifest, problems, checked };
}
