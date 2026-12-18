/**
 * Postern's update feed and download page (docs/dev/UPDATES.md): a Worker in front of the R2 bucket
 * `postern-releases`. It serves static files and nothing else per request, because every Hub asks it every few
 * minutes: no database, no signing, at most two reads from the bucket.
 *
 *   GET /                                  a plain page listing the current version's files
 *   GET /<channel>/latest.json             the manifest (CORS open, so the website can read it)
 *   GET /<channel>/<version>/<file>        a package or its .sig, with byte ranges (downloads resume)
 *   GET /download/<target>[?channel=beta]  302 to the current file for that target (the website's buttons)
 *   GET /install                           the Hub install script (deploy/install.sh, uploaded with each release)
 *   GET /install.ps1                       the Windows Hub install script (deploy/install.ps1, likewise)
 *
 * The bucket holds `stable/` and `beta/` and `install.sh` and `install.ps1`, put there by scripts/release (publish-feed.mjs). A stable
 * release writes `beta/latest.json` too when beta's is older, but its packages only into `stable/`: a file that isn't
 * under `beta/` is served from the same place under `stable/`.
 */
import { CHANNELS, contentType, isSafeSegment, parseManifest, parseRange, renderPage, targetKey } from './feed.js';

const MANIFEST_CACHE = 'public, max-age=60';
const PACKAGE_CACHE = 'public, max-age=31536000, immutable';
const SCRIPT_CACHE = 'public, max-age=300';

const CORS = {
  'access-control-allow-origin': '*',
  'access-control-allow-methods': 'GET, HEAD, OPTIONS',
  'access-control-allow-headers': 'if-none-match, range',
  'access-control-expose-headers': 'etag, content-length, content-range',
  'access-control-max-age': '86400',
};

const text = (body, status = 200, headers = {}) =>
  new Response(body, { status, headers: { 'content-type': 'text/plain; charset=utf-8', 'cache-control': 'no-store', ...headers } });

/**
 * One object from the bucket as a response: byte ranges (206), conditional requests (304), HEAD. Returns null when the
 * key isn't there.
 */
async function serve(request, env, key, { cache, type, extra = {} }) {
  let wanted = parseRange(request.headers.get('range'));
  if (wanted === 'ignore') wanted = null;
  const unsatisfiable = (size) => text('Range not satisfiable', 416, { 'content-range': `bytes */${size}`, ...extra });
  let object;
  try {
    object = await env.RELEASES.get(key, { ...(wanted ? { range: wanted } : {}), onlyIf: request.headers });
  } catch {
    // R2 refuses a range that starts past the end.
    const head = await env.RELEASES.head(key);
    return head ? unsatisfiable(head.size) : null;
  }
  if (!object) return null;
  if (wanted && 'offset' in wanted && wanted.offset >= object.size) {
    await object.body?.cancel?.();
    return unsatisfiable(object.size);
  }
  const headers = new Headers(extra);
  object.writeHttpMetadata(headers);
  if (type || !headers.has('content-type')) headers.set('content-type', type ?? contentType(key));
  headers.set('etag', object.httpEtag);
  headers.set('accept-ranges', 'bytes');
  headers.set('cache-control', cache);
  if (object.uploaded instanceof Date) headers.set('last-modified', object.uploaded.toUTCString());
  // A precondition that failed (If-None-Match matched): R2 hands back the object without its body.
  if (!('body' in object) || object.body == null) {
    if (request.headers.has('if-none-match') || request.headers.has('if-modified-since')) return new Response(null, { status: 304, headers });
    return new Response(null, { status: 412, headers });
  }
  if (wanted) {
    let start;
    let length;
    if ('suffix' in wanted) {
      length = Math.min(wanted.suffix, object.size);
      start = object.size - length;
    } else {
      start = wanted.offset;
      length = Math.min(wanted.length ?? object.size - start, object.size - start);
    }
    headers.set('content-range', `bytes ${start}-${start + length - 1}/${object.size}`);
    headers.set('content-length', String(length));
    return new Response(request.method === 'HEAD' ? null : object.body, { status: 206, headers });
  }
  headers.set('content-length', String(object.size));
  return new Response(request.method === 'HEAD' ? null : object.body, { status: 200, headers });
}

async function manifest(env, channel) {
  const object = await env.RELEASES.get(`${channel}/latest.json`);
  return object ? parseManifest(await object.text()) : null;
}

async function route(request, env) {
  const url = new URL(request.url);
  let segments;
  try {
    segments = url.pathname.split('/').filter(Boolean).map(decodeURIComponent);
  } catch {
    return text('Not found', 404);
  }
  const [first, ...rest] = segments;

  if (!first || (first === 'index.html' && rest.length === 0)) {
    const [stable, beta] = await Promise.all([manifest(env, 'stable'), manifest(env, 'beta')]);
    const body = renderPage({ stable, beta, origin: url.origin });
    return new Response(request.method === 'HEAD' ? null : body, {
      headers: { 'content-type': 'text/html; charset=utf-8', 'cache-control': MANIFEST_CACHE },
    });
  }

  // `curl -fsSL https://updates.posternmail.app/install | sudo sh`
  if ((first === 'install' || first === 'install.sh') && rest.length === 0) {
    return (await serve(request, env, 'install.sh', { cache: SCRIPT_CACHE, type: 'text/x-shellscript; charset=utf-8' })) ?? text('Not found', 404);
  }

  // `irm https://updates.posternmail.app/install.ps1 | iex` (PowerShell as administrator)
  if (first === 'install.ps1' && rest.length === 0) {
    return (await serve(request, env, 'install.ps1', { cache: SCRIPT_CACHE, type: 'text/plain; charset=utf-8' })) ?? text('Not found', 404);
  }

  if (first === 'download' && rest.length === 1) {
    const channel = url.searchParams.get('channel') ?? 'stable';
    if (!CHANNELS.includes(channel)) return text('Unknown channel', 404);
    const key = targetKey(await manifest(env, channel), channel, rest[0]);
    if (!key) return text(`No file for ${rest[0]} in ${channel}`, 404);
    return new Response(null, { status: 302, headers: { location: `${url.origin}/${key}`, 'cache-control': MANIFEST_CACHE } });
  }

  if (CHANNELS.includes(first)) {
    if (rest.length === 1 && rest[0] === 'latest.json') {
      return (await serve(request, env, `${first}/latest.json`, { cache: MANIFEST_CACHE, extra: CORS })) ?? text('Not found', 404, CORS);
    }
    if (rest.length === 2 && rest.every(isSafeSegment)) {
      const opts = { cache: PACKAGE_CACHE, extra: { 'access-control-allow-origin': '*' } };
      const found = await serve(request, env, `${first}/${rest[0]}/${rest[1]}`, opts);
      if (found) return found;
      if (first === 'beta') {
        const stable = await serve(request, env, `stable/${rest[0]}/${rest[1]}`, opts);
        if (stable) return stable;
      }
    }
  }
  return text('Not found', 404);
}

export default {
  async fetch(request, env) {
    if (request.method === 'OPTIONS') return new Response(null, { status: 204, headers: CORS });
    if (request.method !== 'GET' && request.method !== 'HEAD') return text('Method not allowed', 405, { allow: 'GET, HEAD, OPTIONS' });
    return route(request, env);
  },
};
