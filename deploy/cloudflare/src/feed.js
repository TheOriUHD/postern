/**
 * What the Worker knows about the feed (docs/dev/UPDATES.md), as plain functions without Worker APIs, so they can be
 * tested with node:test. The Worker itself is src/index.js.
 */

export const CHANNELS = ['stable', 'beta'];

/** The download page's groups and the order of the targets in them; targets it doesn't know go under "Other". */
export const GROUPS = [
  {
    label: 'macOS',
    targets: [
      ['macos-universal-dmg', 'Disk image (Apple silicon and Intel)'],
      ['macos-universal-zip', 'Zip (what the app updates itself with)'],
    ],
  },
  {
    label: 'Windows',
    targets: [
      ['windows-x64-setup', 'Installer, x64'],
      ['windows-arm64-setup', 'Installer, ARM64'],
    ],
  },
  {
    label: 'Linux app',
    targets: [
      ['linux-x64-appimage', 'AppImage, x64'],
      ['linux-arm64-appimage', 'AppImage, ARM64'],
      ['linux-x64-deb', 'Debian and Ubuntu (.deb), x64'],
      ['linux-arm64-deb', 'Debian and Ubuntu (.deb), ARM64'],
    ],
  },
  {
    label: 'Hub',
    targets: [
      ['hub-linux-amd64', 'Linux, x64 (.tar.gz)'],
      ['hub-linux-arm64', 'Linux, ARM64 (.tar.gz)'],
      ['hub-linux-amd64-deb', 'Linux, x64 (.deb)'],
      ['hub-linux-arm64-deb', 'Linux, ARM64 (.deb)'],
      ['hub-linux-amd64-rpm', 'Linux, x64 (.rpm)'],
      ['hub-linux-arm64-rpm', 'Linux, ARM64 (.rpm)'],
      ['hub-darwin-arm64', 'macOS, Apple silicon (.tar.gz)'],
      ['hub-darwin-amd64', 'macOS, Intel (.tar.gz)'],
      ['hub-windows-amd64', 'Windows, x64 (.zip)'],
      ['hub-windows-arm64', 'Windows, ARM64 (.zip)'],
    ],
  },
];

/** A path segment that may name a version folder or a file: no slashes, no dot-dot, nothing odd. */
const SEGMENT = /^[0-9A-Za-z][0-9A-Za-z._+-]{0,160}$/;
export const isSafeSegment = (s) => typeof s === 'string' && SEGMENT.test(s) && !s.includes('..');

/**
 * A `Range` header as R2 takes it (`{ offset, length }` or `{ suffix }`), `null` for none, or `'ignore'` for one we
 * don't serve as a range (several ranges, other units, nonsense): the whole file is the answer then, as HTTP allows.
 */
export function parseRange(header) {
  if (!header) return null;
  const m = /^bytes=(\d*)-(\d*)$/.exec(header.trim());
  if (!m || (m[1] === '' && m[2] === '')) return 'ignore';
  if (m[1] === '') return Number(m[2]) > 0 ? { suffix: Number(m[2]) } : 'ignore';
  const offset = Number(m[1]);
  if (m[2] === '') return { offset };
  const end = Number(m[2]);
  return end < offset ? 'ignore' : { offset, length: end - offset + 1 };
}

/** The manifest's text as an object, or null when it isn't one we can use. */
export function parseManifest(text) {
  if (!text) return null;
  try {
    const m = JSON.parse(text);
    if (!m || typeof m !== 'object' || typeof m.version !== 'string' || !m.files || typeof m.files !== 'object') return null;
    return m;
  } catch {
    return null;
  }
}

/**
 * The bucket key of a target's current file in a channel, or null: `files[target].file` is relative to the channel
 * folder (`0.9.0/Postern-0.9.0.dmg`), and must stay inside it.
 */
export function targetKey(manifest, channel, target) {
  const entry = manifest?.files?.[target];
  if (!entry || typeof entry.file !== 'string') return null;
  const parts = entry.file.split('/');
  if (parts.length !== 2 || !parts.every(isSafeSegment)) return null;
  return `${channel}/${entry.file}`;
}

/** The content type of a file the bucket holds, by name, for objects uploaded without one. */
export function contentType(key) {
  const name = key.split('/').pop() ?? '';
  if (name.endsWith('.json')) return 'application/json; charset=utf-8';
  if (name.endsWith('.sig') || name.endsWith('.txt')) return 'text/plain; charset=utf-8';
  if (name.endsWith('.sh')) return 'text/x-shellscript; charset=utf-8';
  if (name.endsWith('.tar.gz') || name.endsWith('.tgz')) return 'application/gzip';
  if (name.endsWith('.zip')) return 'application/zip';
  if (name.endsWith('.dmg')) return 'application/x-apple-diskimage';
  if (name.endsWith('.deb')) return 'application/vnd.debian.binary-package';
  if (name.endsWith('.rpm')) return 'application/x-rpm';
  if (name.endsWith('.exe')) return 'application/vnd.microsoft.portable-executable';
  return 'application/octet-stream';
}

const escape = (s) => String(s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]);

export function formatSize(bytes) {
  if (typeof bytes !== 'number' || !Number.isFinite(bytes) || bytes <= 0) return '';
  if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`;
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

/** The rows of the download page for one channel's manifest: `{ group, target, label, href, name, size }`. */
export function pageRows(manifest, channel) {
  if (!manifest) return [];
  const known = new Set(GROUPS.flatMap((g) => g.targets.map(([t]) => t)));
  const rows = [];
  const add = (group, target, label) => {
    const key = targetKey(manifest, channel, target);
    if (!key) return;
    const entry = manifest.files[target];
    rows.push({ group, target, label, href: `/${key}`, name: key.split('/').pop(), size: formatSize(entry.size) });
  };
  for (const g of GROUPS) for (const [target, label] of g.targets) add(g.label, target, label);
  for (const target of Object.keys(manifest.files).sort()) if (!known.has(target)) add('Other', target, target);
  return rows;
}

/** The plain download page at `/`. `origin` is the Worker's own address, for the install command. */
export function renderPage({ stable, beta, origin }) {
  const section = (manifest, channel) => {
    const rows = pageRows(manifest, channel);
    if (!rows.length) return '<p class="muted">Nothing published yet.</p>';
    let html = '';
    let group = '';
    for (const r of rows) {
      if (r.group !== group) {
        html += `${group ? '</ul>' : ''}<h3>${escape(r.group)}</h3><ul>`;
        group = r.group;
      }
      html += `<li><a href="${escape(r.href)}">${escape(r.name)}</a> <span class="muted">${escape(r.label)}${r.size ? ` · ${escape(r.size)}` : ''}</span></li>`;
    }
    return `${html}</ul>`;
  };
  const image = stable?.files?.['hub-image'];
  const imageLine =
    image && typeof image.image === 'string' && typeof image.tag === 'string'
      ? `<p>Docker: <code>${escape(image.image)}:${escape(image.tag)}</code></p>`
      : '';
  const version = stable ? `Version ${escape(stable.version)}${stable.date ? `, ${escape(String(stable.date).slice(0, 10))}` : ''}` : 'No release yet';
  const notes = stable && typeof stable.notes === 'string' && /^https:\/\//.test(stable.notes) ? `<p><a href="${escape(stable.notes)}">What's new</a></p>` : '';
  const betaPart =
    beta && (!stable || beta.version !== stable.version)
      ? `<h2>Beta: ${escape(beta.version)}</h2>${section(beta, 'beta')}`
      : '';
  return `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Postern downloads</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:44rem;margin:3rem auto;padding:0 1.25rem;color:#1f1e1d}h1{font-size:1.6rem;margin:0}h2{margin-top:2rem}h3{font-size:1rem;margin:1.25rem 0 .25rem}ul{list-style:none;padding:0;margin:0}li{padding:.35rem 0;border-top:1px solid #e5e2dc}.muted{color:#6b6862;font-size:.9rem}code{background:#f3f1ed;padding:.1rem .3rem;border-radius:4px;font-size:.9rem}a{color:#2b5fab}</style>
<h1>Postern</h1><p>Self-hosted mail: the Hub and its apps. Installed apps and Hubs update themselves from here, and only install packages signed with Postern's key.</p>
<h2>${version}</h2>${notes}
<p>Install the Hub on Linux: <code>curl -fsSL ${escape(origin)}/install | sudo sh</code></p>
<p>On Windows, in PowerShell as administrator: <code>irm ${escape(origin)}/install.ps1 | iex</code></p>${imageLine}
${section(stable, 'stable')}
${betaPart}
<p class="muted">Every file has a signature beside it (<code>.sig</code>) and is listed with its size and SHA-512 in <a href="/stable/latest.json">latest.json</a>.</p></html>`;
}
