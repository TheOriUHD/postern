// Unit tests for the release tooling: node --test scripts/release/*.test.mjs
import assert from 'node:assert/strict';
import { generateKeyPairSync, createHash } from 'node:crypto';
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync, existsSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { after, test } from 'node:test';
import { channelProblem, collectPackages, compareVersions, isPrerelease, parseVersion, targetOf, verifyFeed, writeFeed } from './manifest.mjs';
import { betaFollows, contentTypeOf, planUploads, pool } from './publish-feed.mjs';
import { hashFile, isSigned, loadKey, publicKeyOf, readPublicKey, signPackage, signedMessage } from './signing.mjs';
import { setVersions, withVersion } from './versions.mjs';

const tmp = mkdtempSync(join(tmpdir(), 'postern-release-test-'));
after(() => rmSync(tmp, { recursive: true, force: true }));

const { privateKey } = generateKeyPairSync('ed25519');
const publicKey = publicKeyOf(privateKey);

test('the signed message is the contract’s', () => {
  assert.equal(signedMessage('Postern-0.9.0.dmg', 'abc=').toString('utf8'), 'postern-update:v1\nPostern-0.9.0.dmg\nabc=');
  assert.throws(() => signedMessage('0.9.0/Postern-0.9.0.dmg', 'abc='));
});

test('a signature verifies only for its key, file name and hash', () => {
  const sig = signPackage(privateKey, 'a.AppImage', 'HASH');
  assert.equal(isSigned(publicKey, 'a.AppImage', 'HASH', sig), true);
  assert.equal(isSigned(publicKey, 'a.AppImage', 'HASH', `${sig}\n`), true);
  assert.equal(isSigned(publicKey, 'b.AppImage', 'HASH', sig), false);
  assert.equal(isSigned(publicKey, 'a.AppImage', 'HASH2', sig), false);
  const other = publicKeyOf(generateKeyPairSync('ed25519').privateKey);
  assert.equal(isSigned(other, 'a.AppImage', 'HASH', sig), false);
  assert.equal(isSigned('not a key', 'a.AppImage', 'HASH', sig), false);
  assert.equal(isSigned(publicKey, 'a.AppImage', 'HASH', 'garbage'), false);
});

test('an Atelier-style signature (other prefix) does not pass', async () => {
  const { sign } = await import('node:crypto');
  const atelier = sign(null, Buffer.from('atelier-update:v1\na.AppImage\nHASH'), privateKey).toString('base64');
  assert.equal(isSigned(publicKey, 'a.AppImage', 'HASH', atelier), false);
});

test('the key loads from POSTERN_UPDATE_KEY_PEM or a file, and the repository’s public key matches the real one', () => {
  const pem = privateKey.export({ format: 'pem', type: 'pkcs8' }).toString();
  assert.equal(publicKeyOf(loadKey({ POSTERN_UPDATE_KEY_PEM: pem.replace(/\n/g, '\\n') })), publicKey);
  const file = join(tmp, 'k.pem');
  writeFileSync(file, pem);
  assert.equal(publicKeyOf(loadKey({ POSTERN_UPDATE_KEY: file })), publicKey);
  const rsa = generateKeyPairSync('rsa', { modulusLength: 1024 }).privateKey.export({ format: 'pem', type: 'pkcs8' }).toString();
  assert.throws(() => loadKey({ POSTERN_UPDATE_KEY_PEM: rsa }), /not ed25519/);
  const pub = readPublicKey(new URL('../../deploy/updates/update-signing.pub', import.meta.url).pathname);
  assert.equal(pub, 'B1UalMWyB2gDdPELJLKxRioCWRKE8eopiGxyT+VNVpM=');
});

test('hashFile gives the base64 sha512 and size', async () => {
  const file = join(tmp, 'h.bin');
  writeFileSync(file, 'hello');
  assert.deepEqual(await hashFile(file), { sha512: createHash('sha512').update('hello').digest('base64'), size: 5 });
});

test('versions: parse, compare, prereleases, channels', () => {
  assert.deepEqual(parseVersion('0.9.0'), { major: 0, minor: 9, patch: 0, pre: [] });
  for (const bad of ['v0.9.0', '0.9', '0.9.0.1', '01.2.3', '0.9.0-', '', 'latest']) assert.equal(parseVersion(bad), null, bad);
  assert.ok(compareVersions('0.9.0', '0.8.9') > 0);
  assert.ok(compareVersions('0.10.0', '0.9.9') > 0);
  assert.ok(compareVersions('0.9.0', '0.9.0-beta.2') > 0);
  assert.ok(compareVersions('0.9.0-beta.10', '0.9.0-beta.2') > 0);
  assert.ok(compareVersions('0.9.0-beta.2', '0.9.0-alpha.5') > 0);
  assert.ok(compareVersions('0.9.0-beta', '0.9.0-beta.1') < 0);
  assert.equal(compareVersions('1.0.0', '1.0.0'), 0);
  assert.equal(isPrerelease('0.9.1-beta.1'), true);
  assert.equal(channelProblem('0.9.1-beta.1', 'stable'), '0.9.1-beta.1 is a prerelease: release it with --channel beta');
  assert.equal(channelProblem('0.9.1-beta.1', 'beta'), null);
  assert.equal(channelProblem('0.9.1', 'beta'), null);
  assert.match(channelProblem('0.9.1', 'nightly'), /unknown channel/);
});

test('targets from file names, per part', () => {
  const cases = [
    ['mac', 'Postern-0.9.0-mac.zip', 'macos-universal-zip'],
    ['mac', 'Postern-0.9.0.dmg', 'macos-universal-dmg'],
    ['windows', 'Postern-0.9.0-Setup-x64.exe', 'windows-x64-setup'],
    ['windows', 'Postern-0.9.0-Setup-arm64.exe', 'windows-arm64-setup'],
    ['linux', 'Postern-0.9.0-x86_64.AppImage', 'linux-x64-appimage'],
    ['linux', 'Postern-0.9.0-arm64.AppImage', 'linux-arm64-appimage'],
    ['linux', 'Postern-0.9.0-amd64.deb', 'linux-x64-deb'],
    ['linux', 'Postern-0.9.0-arm64.deb', 'linux-arm64-deb'],
    ['hub', 'postern-hub_0.9.0_linux_amd64.tar.gz', 'hub-linux-amd64'],
    ['hub', 'postern-hub_0.9.0_linux_arm64.tar.gz', 'hub-linux-arm64'],
    ['hub', 'postern-hub_0.9.0_darwin_arm64.tar.gz', 'hub-darwin-arm64'],
    ['hub', 'postern-hub_0.9.0_darwin_amd64.tar.gz', 'hub-darwin-amd64'],
    ['hub', 'postern-hub_0.9.0_amd64.deb', 'hub-linux-amd64-deb'],
    ['hub', 'postern-hub_0.9.0_arm64.deb', 'hub-linux-arm64-deb'],
    ['hub', 'postern-hub-0.9.0-1.x86_64.rpm', 'hub-linux-amd64-rpm'],
    ['hub', 'postern-hub-0.9.0-1.aarch64.rpm', 'hub-linux-arm64-rpm'],
    ['hub', 'postern-hub_0.9.0_windows_amd64.zip', 'hub-windows-amd64'],
    ['hub', 'postern-hub_0.9.0_windows_arm64.zip', 'hub-windows-arm64'],
    ['hub', 'postern-hub_0.9.0_windows_amd64.tar.gz', null],
    ['hub', 'postern-relay_0.9.0_linux_amd64.tar.gz', null],
    ['hub', 'checksums.txt', null],
    ['linux', 'Postern-0.9.0-x86_64.AppImage.blockmap', null],
    ['linux', 'latest-linux.yml', null],
    ['windows', 'Postern-0.9.0-Setup.exe', null],
  ];
  for (const [part, name, target] of cases) assert.equal(targetOf(part, name), target, `${part} ${name}`);
  assert.throws(() => collectPackages({ mac: ['/x/a.dmg', '/y/b.dmg'] }), /two files for macos-universal-dmg/);
});

async function makeFeed(version = '0.9.0', channel = 'stable') {
  const src = join(tmp, `src-${version}-${Math.random().toString(36).slice(2)}`);
  mkdirSync(src, { recursive: true });
  const files = {
    linux: ['Postern-0.9.0-x86_64.AppImage', 'Postern-0.9.0-amd64.deb'],
    hub: ['postern-hub_0.9.0_linux_amd64.tar.gz', 'checksums.txt'],
  };
  const parts = {};
  for (const [part, names] of Object.entries(files)) {
    parts[part] = names.map((n) => {
      writeFileSync(join(src, n), `${n} contents`);
      return join(src, n);
    });
  }
  writeFileSync(join(src, 'install.sh'), '#!/bin/sh\n');
  const { packages, ignored } = collectPackages(parts);
  assert.deepEqual(ignored, ['checksums.txt']);
  const feedDir = join(src, 'feed');
  const manifest = await writeFeed({ feedDir, channel, version, date: new Date('2026-12-08T10:00:00.123Z'), packages, key: privateKey, installScript: join(src, 'install.sh') });
  return { feedDir, manifest };
}

test('writeFeed lays out the feed and the manifest the way the contract says', async () => {
  const { feedDir, manifest } = await makeFeed();
  assert.equal(manifest.schema, 1);
  assert.equal(manifest.version, '0.9.0');
  assert.equal(manifest.date, '2026-12-08T10:00:00Z');
  assert.equal(manifest.notes, 'https://posternmail.app/changelog/#0.9.0');
  assert.deepEqual(Object.keys(manifest.files).sort(), ['hub-image', 'hub-linux-amd64', 'linux-x64-appimage', 'linux-x64-deb']);
  assert.deepEqual(manifest.files['hub-image'], { image: 'ghcr.io/theoriuhd/postern-hub', tag: '0.9.0' });
  const e = manifest.files['linux-x64-appimage'];
  assert.equal(e.file, '0.9.0/Postern-0.9.0-x86_64.AppImage');
  assert.equal(e.size, Buffer.byteLength('Postern-0.9.0-x86_64.AppImage contents'));
  assert.equal(e.sha512, createHash('sha512').update('Postern-0.9.0-x86_64.AppImage contents').digest('base64'));
  assert.equal(isSigned(publicKey, 'Postern-0.9.0-x86_64.AppImage', e.sha512, e.sig), true);
  assert.equal(readFileSync(join(feedDir, 'stable', '0.9.0', 'Postern-0.9.0-x86_64.AppImage.sig'), 'utf8'), `${e.sig}\n`);
  assert.deepEqual(JSON.parse(readFileSync(join(feedDir, 'stable', 'latest.json'), 'utf8')), manifest);
  assert.ok(existsSync(join(feedDir, 'install.sh')));
  await assert.rejects(writeFeed({ feedDir, channel: 'stable', version: '1.0.0-beta.1', packages: [], key: privateKey }), /prerelease/);
});

test('verifyFeed passes a good feed and catches every kind of tampering', async () => {
  const { feedDir } = await makeFeed();
  const ok = await verifyFeed(feedDir, 'stable', publicKey);
  assert.deepEqual(ok.problems, []);
  assert.equal(ok.checked, 3);
  assert.match((await verifyFeed(feedDir, 'stable', publicKey, { required: ['macos-universal-zip'] })).problems.join(), /macos-universal-zip: not in the release/);

  const other = publicKeyOf(generateKeyPairSync('ed25519').privateKey);
  assert.match((await verifyFeed(feedDir, 'stable', other)).problems.join('\n'), /signature does not verify/);

  const dir = join(feedDir, 'stable', '0.9.0');
  writeFileSync(join(dir, 'Postern-0.9.0-amd64.deb'), 'tampered contents!!');
  writeFileSync(join(dir, 'stray.bin'), 'x');
  const manifestPath = join(feedDir, 'stable', 'latest.json');
  const m = JSON.parse(readFileSync(manifestPath, 'utf8'));
  m.files['hub-linux-amd64'].sig = m.files['linux-x64-appimage'].sig;
  m.files['linux-x64-appimage'].file = '../evil.AppImage';
  writeFileSync(manifestPath, JSON.stringify(m));
  const bad = (await verifyFeed(feedDir, 'stable', publicKey)).problems.join('\n');
  assert.match(bad, /linux-x64-deb .*size/);
  assert.match(bad, /linux-x64-deb .*sha512 differs/);
  assert.match(bad, /hub-linux-amd64 .*signature does not verify/);
  assert.match(bad, /hub-linux-amd64 .*\.sig file differs/);
  assert.match(bad, /linux-x64-appimage .*file must be/);
  assert.match(bad, /stray\.bin is not in the manifest/);
});

test('the upload plan puts packages before their signatures and the manifest last', async () => {
  const { feedDir } = await makeFeed();
  const plan = planUploads(feedDir, 'stable', '0.9.0');
  assert.equal(plan.packages.length, 3);
  for (const p of plan.packages) {
    assert.equal(p.files.length, 2);
    assert.ok(p.files[1].key.endsWith('.sig') && p.files[1].key === `${p.files[0].key}.sig`);
  }
  assert.deepEqual(plan.script.map((s) => s.key), ['install.sh']);
  assert.deepEqual(plan.manifests.map((s) => s.key), ['stable/latest.json']);
  assert.throws(() => planUploads(feedDir, 'stable', '0.9.1'), /does not exist/);
  assert.equal(contentTypeOf('stable/latest.json'), 'application/json; charset=utf-8');
  assert.equal(contentTypeOf('stable/0.9.0/a.tar.gz'), 'application/gzip');
  assert.equal(contentTypeOf('stable/0.9.0/a.AppImage'), 'application/octet-stream');
});

test('a stable release becomes beta’s only when beta is older', () => {
  assert.equal(betaFollows('0.9.0', null), true);
  assert.equal(betaFollows('0.9.0', '0.9.0-beta.3'), true);
  assert.equal(betaFollows('0.9.0', '0.8.5'), true);
  assert.equal(betaFollows('0.9.0', '0.9.1-beta.1'), false);
  assert.equal(betaFollows('0.9.0', '0.9.0'), false);
});

test('pool runs at most n at once and stops after a failure', async () => {
  let running = 0;
  let peak = 0;
  const done = [];
  await pool([1, 2, 3, 4, 5], 2, async (n) => {
    running++;
    peak = Math.max(peak, running);
    await new Promise((r) => setTimeout(r, 5));
    done.push(n);
    running--;
  });
  assert.equal(peak, 2);
  assert.equal(done.length, 5);
  await assert.rejects(pool([1, 2, 3], 1, async (n) => { if (n === 2) throw new Error('boom'); done.push(n); }), /boom/);
});

test('setVersions changes only the package’s own version, keeping the file as it is', () => {
  const root = join(tmp, 'repo');
  mkdirSync(join(root, 'a'), { recursive: true });
  const text = '{\n  "name": "x",\n  "version": "0.1.0",\n  "dependencies": {\n    "y": "1.0.0"\n  },\n  "nested": { "version": "7.7.7" }\n}\n';
  writeFileSync(join(root, 'a', 'package.json'), text);
  assert.deepEqual(setVersions(root, '0.9.0', ['a/package.json']), [{ file: 'a/package.json', from: '0.1.0', to: '0.9.0' }]);
  assert.equal(readFileSync(join(root, 'a', 'package.json'), 'utf8'), text.replace('"0.1.0"', '"0.9.0"'));
  assert.deepEqual(setVersions(root, '0.9.0', ['a/package.json']), []);
  assert.equal(withVersion('{\n  "name": "x"\n}\n', '1.0.0'), null);
});
