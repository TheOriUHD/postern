// Tests for the feed Worker: node --test deploy/cloudflare/src/*.test.mjs
// The bucket is faked the way R2 behaves: get(key, { range, onlyIf }) with Headers, a body-less object when a
// precondition fails, an error for a range it can't satisfy.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import worker from './index.js';
import { pageRows, parseManifest, parseRange, targetKey } from './feed.js';

function bucket(objects) {
  const etag = (key) => `"etag-${key.length}"`;
  const reads = [];
  return {
    reads,
    async head(key) {
      return objects[key] === undefined ? null : { size: Buffer.byteLength(objects[key]) };
    },
    async get(key, options = {}) {
      reads.push(key);
      const raw = objects[key];
      if (raw === undefined) return null;
      const buf = Buffer.from(raw);
      const base = { size: buf.length, httpEtag: etag(key), uploaded: new Date('2026-12-06T10:00:00Z'), writeHttpMetadata() {} };
      const h = options.onlyIf instanceof Headers ? options.onlyIf : null;
      if (h?.get('if-none-match') === etag(key)) return base;
      let range;
      let body = buf;
      if (options.range) {
        // Like R2: an offset past the end is an error; a length past the end is cut.
        range = options.range;
        if (range.offset !== undefined && range.offset >= buf.length) throw new Error('InvalidRange');
        if (range.suffix !== undefined) body = buf.subarray(buf.length - Math.min(range.suffix, buf.length));
        else body = buf.subarray(range.offset, range.offset + (range.length ?? buf.length - range.offset));
      }
      return { ...base, range, body: new Uint8Array(body), text: async () => raw };
    },
  };
}

const manifest = {
  schema: 1,
  version: '0.9.0',
  date: '2026-12-08T10:00:00Z',
  notes: 'https://posternmail.app/changelog/#0.9.0',
  files: {
    'macos-universal-dmg': { file: '0.9.0/Postern-0.9.0.dmg', size: 2_500_000, sha512: 'x', sig: 'y' },
    'linux-x64-appimage': { file: '0.9.0/Postern-0.9.0-x86_64.AppImage', size: 10, sha512: 'x', sig: 'y' },
    'hub-linux-amd64': { file: '0.9.0/postern-hub_0.9.0_linux_amd64.tar.gz', size: 10, sha512: 'x', sig: 'y' },
    'hub-image': { image: 'ghcr.io/theoriuhd/postern-hub', tag: '0.9.0' },
    'some-future-target': { file: '0.9.0/future.bin', size: 1, sha512: 'x', sig: 'y' },
    'evil': { file: '../../install.sh', size: 1, sha512: 'x', sig: 'y' },
  },
};

const objects = {
  'stable/latest.json': JSON.stringify(manifest),
  'beta/latest.json': JSON.stringify({ ...manifest, version: '0.9.1-beta.1', files: { 'linux-x64-appimage': { file: '0.9.1-beta.1/Postern-0.9.1-beta.1-x86_64.AppImage', size: 3 } } }),
  'stable/0.9.0/Postern-0.9.0-x86_64.AppImage': '0123456789',
  'stable/0.9.0/Postern-0.9.0-x86_64.AppImage.sig': 'c2ln\n',
  'install.sh': '#!/usr/bin/env bash\necho install\n',
  'install.ps1': 'Write-Host install\n',
};

const env = () => ({ RELEASES: bucket(objects) });
const get = (path, init = {}, e = env()) => worker.fetch(new Request(`https://postern-updates.example.org${path}`, init), e);

test('serves the manifest with CORS open and a short cache', async () => {
  const res = await get('/stable/latest.json');
  assert.equal(res.status, 200);
  assert.equal(res.headers.get('access-control-allow-origin'), '*');
  assert.equal(res.headers.get('cache-control'), 'public, max-age=60');
  assert.match(res.headers.get('content-type'), /^application\/json/);
  assert.equal((await res.json()).version, '0.9.0');
  const pre = await get('/stable/latest.json', { method: 'OPTIONS', headers: { origin: 'https://posternmail.app', 'access-control-request-method': 'GET' } });
  assert.equal(pre.status, 204);
  assert.equal(pre.headers.get('access-control-allow-origin'), '*');
});

test('answers 304 to a manifest request with the current ETag', async () => {
  const first = await get('/stable/latest.json');
  const res = await get('/stable/latest.json', { headers: { 'if-none-match': first.headers.get('etag') } });
  assert.equal(res.status, 304);
  assert.equal(await res.text(), '');
});

test('serves packages whole and in byte ranges', async () => {
  const whole = await get('/stable/0.9.0/Postern-0.9.0-x86_64.AppImage');
  assert.equal(whole.status, 200);
  assert.equal(whole.headers.get('accept-ranges'), 'bytes');
  assert.equal(whole.headers.get('content-length'), '10');
  assert.equal(whole.headers.get('cache-control'), 'public, max-age=31536000, immutable');
  assert.equal(await whole.text(), '0123456789');

  const part = await get('/stable/0.9.0/Postern-0.9.0-x86_64.AppImage', { headers: { range: 'bytes=2-5' } });
  assert.equal(part.status, 206);
  assert.equal(part.headers.get('content-range'), 'bytes 2-5/10');
  assert.equal(part.headers.get('content-length'), '4');
  assert.equal(await part.text(), '2345');

  const open = await get('/stable/0.9.0/Postern-0.9.0-x86_64.AppImage', { headers: { range: 'bytes=7-' } });
  assert.equal(open.headers.get('content-range'), 'bytes 7-9/10');
  assert.equal(await open.text(), '789');

  const suffix = await get('/stable/0.9.0/Postern-0.9.0-x86_64.AppImage', { headers: { range: 'bytes=-3' } });
  assert.equal(suffix.status, 206);
  assert.equal(suffix.headers.get('content-range'), 'bytes 7-9/10');
  assert.equal(await suffix.text(), '789');

  const past = await get('/stable/0.9.0/Postern-0.9.0-x86_64.AppImage', { headers: { range: 'bytes=50-' } });
  assert.equal(past.status, 416);
  assert.equal(past.headers.get('content-range'), 'bytes */10');

  // A bucket that clamps instead of failing (wrangler dev's local R2): still 416.
  const clamping = { RELEASES: { ...bucket(objects), async get(key, o = {}) { return bucket(objects).get(key, { ...o, range: o.range?.offset >= 10 ? { offset: 0 } : o.range }); } } };
  assert.equal((await get('/stable/0.9.0/Postern-0.9.0-x86_64.AppImage', { headers: { range: 'bytes=50-' } }, clamping)).status, 416);

  const long = await get('/stable/0.9.0/Postern-0.9.0-x86_64.AppImage', { headers: { range: 'bytes=8-500' } });
  assert.equal(long.headers.get('content-range'), 'bytes 8-9/10');
  assert.equal(await long.text(), '89');

  for (const odd of ['bytes=0-1,4-5', 'items=0-1', 'bytes=5-2', 'bytes=-0']) {
    const res = await get('/stable/0.9.0/Postern-0.9.0-x86_64.AppImage', { headers: { range: odd } });
    assert.equal(res.status, 200, odd);
    assert.equal(await res.text(), '0123456789');
  }

  const head = await get('/stable/0.9.0/Postern-0.9.0-x86_64.AppImage', { method: 'HEAD' });
  assert.equal(head.status, 200);
  assert.equal(head.headers.get('content-length'), '10');
  assert.equal(await head.text(), '');
});

test('serves signatures as text', async () => {
  const res = await get('/stable/0.9.0/Postern-0.9.0-x86_64.AppImage.sig');
  assert.match(res.headers.get('content-type'), /^text\/plain/);
  assert.equal(await res.text(), 'c2ln\n');
});

test('a beta request for a file only stable has is served from stable', async () => {
  const res = await get('/beta/0.9.0/Postern-0.9.0-x86_64.AppImage', { headers: { range: 'bytes=0-0' } });
  assert.equal(res.status, 206);
  assert.equal(await res.text(), '0');
  assert.equal((await get('/beta/0.9.0/missing.bin')).status, 404);
});

test('/download/<target> redirects to the current file of that target', async () => {
  const res = await get('/download/linux-x64-appimage');
  assert.equal(res.status, 302);
  assert.equal(res.headers.get('location'), 'https://postern-updates.example.org/stable/0.9.0/Postern-0.9.0-x86_64.AppImage');
  const beta = await get('/download/linux-x64-appimage?channel=beta');
  assert.equal(beta.headers.get('location'), 'https://postern-updates.example.org/beta/0.9.1-beta.1/Postern-0.9.1-beta.1-x86_64.AppImage');
  for (const bad of ['/download/nope', '/download/hub-image', '/download/evil', '/download/linux-x64-appimage?channel=nightly', '/download/a/b']) {
    assert.equal((await get(bad)).status, 404, bad);
  }
});

test('/install serves the install script', async () => {
  for (const path of ['/install', '/install.sh']) {
    const res = await get(path);
    assert.equal(res.status, 200, path);
    assert.match(res.headers.get('content-type'), /^text\/x-shellscript/);
    assert.equal(await res.text(), '#!/usr/bin/env bash\necho install\n');
  }
  assert.equal((await get('/install', {}, { RELEASES: bucket({}) })).status, 404);
});

test('/install.ps1 serves the Windows install script as text', async () => {
  const res = await get('/install.ps1');
  assert.equal(res.status, 200);
  assert.match(res.headers.get('content-type'), /^text\/plain/);
  assert.equal(await res.text(), 'Write-Host install\n');
  assert.equal((await get('/install.ps1', {}, { RELEASES: bucket({}) })).status, 404);
  assert.equal((await get('/install.ps1/x')).status, 404);
});

test('the page lists the current files, the install command and a newer beta', async () => {
  const res = await get('/');
  assert.equal(res.status, 200);
  assert.match(res.headers.get('content-type'), /^text\/html/);
  const html = await res.text();
  assert.match(html, /Version 0\.9\.0, 2026-12-08/);
  assert.match(html, /href="\/stable\/0\.9\.0\/Postern-0\.9\.0-x86_64\.AppImage"/);
  assert.match(html, /href="\/stable\/0\.9\.0\/Postern-0\.9\.0\.dmg"/);
  assert.match(html, /2\.4 MB/);
  assert.match(html, /curl -fsSL https:\/\/postern-updates\.example\.org\/install \| sudo sh/);
  assert.match(html, /irm https:\/\/postern-updates\.example\.org\/install\.ps1 \| iex/);
  assert.match(html, /ghcr\.io\/theoriuhd\/postern-hub:0\.9\.0/);
  assert.match(html, /future\.bin/);
  assert.doesNotMatch(html, /\.\.\/\.\.\/install/);
  assert.match(html, /Beta: 0\.9\.1-beta\.1/);
  const empty = await (await get('/', {}, { RELEASES: bucket({}) })).text();
  assert.match(empty, /Nothing published yet/);
});

test('refuses other paths and methods, and never reads outside a channel', async () => {
  for (const bad of ['/stable', '/stable/0.9.0', '/stable/0.9.0/..%2Finstall.sh', '/nightly/latest.json', '/install.sh/x', '/stable/0.9.0/a/b', '/%E0%A4%A']) {
    assert.equal((await get(bad)).status, 404, bad);
  }
  assert.equal((await get('/stable/latest.json', { method: 'POST' })).status, 405);
});

test('a request reads at most two objects', async () => {
  const e = env();
  await get('/download/linux-x64-appimage', {}, e);
  await get('/', {}, e);
  assert.ok(e.RELEASES.reads.length <= 3, e.RELEASES.reads.join(','));
});

test('feed helpers', () => {
  assert.equal(parseRange(null), null);
  assert.deepEqual(parseRange('bytes=2-5'), { offset: 2, length: 4 });
  assert.deepEqual(parseRange('bytes=7-'), { offset: 7 });
  assert.deepEqual(parseRange('bytes=-3'), { suffix: 3 });
  assert.equal(parseRange('bytes=0-1,3-4'), 'ignore');
  assert.equal(parseManifest('{'), null);
  assert.equal(parseManifest('{"version":1,"files":{}}'), null);
  const m = parseManifest(JSON.stringify(manifest));
  assert.equal(targetKey(m, 'stable', 'hub-linux-amd64'), 'stable/0.9.0/postern-hub_0.9.0_linux_amd64.tar.gz');
  assert.equal(targetKey(m, 'stable', 'evil'), null);
  assert.equal(targetKey(m, 'stable', 'hub-image'), null);
  const rows = pageRows(m, 'stable');
  assert.deepEqual(rows.map((r) => r.target), ['macos-universal-dmg', 'linux-x64-appimage', 'hub-linux-amd64', 'some-future-target']);
});
