#!/usr/bin/env node
/**
 * The whole Postern release, from this Mac (docs/dev/RELEASING.md):
 *
 *   pnpm release <version> [--dry-run] [--channel stable|beta] [--skip <parts>] [--yes] [--notes <url>]
 *
 *   --dry-run       builds, signs and verifies everything into a local feed folder; commits, tags, pushes and
 *                   publishes nothing, and writes nothing in the working tree (the version is passed to the builds).
 *                   Parts whose build script is missing are skipped with a message.
 *   --channel       stable (default) or beta; a prerelease version (0.9.1-beta.1) only goes to beta.
 *   --skip          comma-separated: tests, hub, images, linux, mac, windows. A real release with a part skipped
 *                   publishes a manifest without that part's targets (those clients simply get no update).
 *   --yes           publish without asking (otherwise it asks once, after everything is built and verified).
 *   --notes <url>   the manifest's "notes" (default https://posternmail.app/changelog/#<version>).
 *   --notarize      dry runs too: have Apple notarize the Mac app (a dry run signs it only, by default).
 *
 * A release that stopped (a failed build, Apple still busy) continues when run again: the commit and tag it made
 * are found at HEAD and kept, and the Mac script picks its notarization up where it was.
 *
 * Order: checks → tests → version (real: commit + tag, local) → builds, side by side on three machines: the Linux
 * build machine (atelier-linux: Hub, relay, images, Linux app; scripts/release/linux-build.sh), this Mac (Mac app) and
 * the Windows machine (atelier-win: installers) → sign + latest.json → verify against deploy/updates/update-signing.pub → the question →
 * Hub image (pushed from the Linux build machine) → packages → install scripts → latest.json (last) → git push → GitHub release.
 *
 * Everything a step prints goes to ~/.postern-release/logs/<version>-<time>/ (one file per step); the signing key is
 * never printed or logged. Built files: ~/.postern-release/builds/<version>[-dry-run]/ (feed/ is the bucket's layout).
 */
import { spawn, spawnSync } from 'node:child_process';
import { copyFileSync, createWriteStream, existsSync, mkdirSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { homedir } from 'node:os';
import { basename, dirname, join } from 'node:path';
import { createInterface } from 'node:readline/promises';
import { fileURLToPath } from 'node:url';
import { REQUIRED_TARGETS, channelProblem, collectPackages, compareVersions, parseVersion, targetOf, verifyFeed, writeFeed } from './manifest.mjs';
import { publishFeed } from './publish-feed.mjs';
import { keySource, loadKey, publicKeyOf, readPublicKey } from './signing.mjs';
import { PUBLIC_KEY_FILE } from './verify-feed.mjs';
import { PACKAGE_FILES, setVersions } from './versions.mjs';

const ROOT = join(dirname(fileURLToPath(import.meta.url)), '..', '..');
const HOME = process.env.POSTERN_RELEASE_HOME ?? join(homedir(), '.postern-release');
const FEED = (process.env.POSTERN_UPDATE_FEED ?? 'https://updates.posternmail.app').replace(/\/$/, '');
const REPO = 'TheOriUHD/postern';
const WIN_HOST = process.env.POSTERN_RELEASE_WINDOWS ?? 'atelier-win';
// Its own folder, apart from C:/build/postern where the Windows app is developed, so a release never builds into a
// folder someone is working in.
const WIN_ROOT = process.env.POSTERN_RELEASE_WINDOWS_ROOT ?? 'C:/build/postern-release';
// Everything Linux (the Hub and relay, their images, the Linux app) is built on the Linux build machine, in a copy of
// the repo synced there; the images are pushed from there too. scripts/release/linux-build.sh does the building.
const LINUX_HOST = process.env.POSTERN_RELEASE_LINUX ?? 'atelier-linux';
const LINUX_ROOT = process.env.POSTERN_RELEASE_LINUX_ROOT ?? 'postern-release'; // relative to the builder's home
const IMAGES = { hub: { repo: 'ghcr.io/theoriuhd/postern-hub', dockerfile: 'deploy/docker/Dockerfile.goreleaser', binary: 'postern-hub', title: 'Postern Hub' }, relay: { repo: 'ghcr.io/theoriuhd/postern-relay', dockerfile: 'relay/Dockerfile.goreleaser', binary: 'postern-relay', title: 'Postern Push Relay' } };
const ARCHES = ['amd64', 'arm64'];
const PARTS = ['tests', 'hub', 'images', 'linux', 'mac', 'windows'];

// ── arguments ───────────────────────────────────────────────────────────────
let mainLog = null;
const argv = process.argv.slice(2);
const value = (name) => {
  const i = argv.indexOf(name);
  return i >= 0 ? argv[i + 1] : undefined;
};
if (argv.includes('--help') || argv.includes('-h')) {
  console.log(readFileSync(fileURLToPath(import.meta.url), 'utf8').split('\n').slice(2, 22).map((l) => l.replace(/^ \* ?/, '')).join('\n'));
  process.exit(0);
}
const version = argv.find((a, i) => !a.startsWith('--') && !['--channel', '--skip', '--notes'].includes(argv[i - 1]));
const dryRun = argv.includes('--dry-run');
const channel = value('--channel') ?? 'stable';
const skip = new Set((value('--skip') ?? '').split(',').filter(Boolean));
const notes = value('--notes');
for (const s of skip) if (!PARTS.includes(s)) fail(`--skip: unknown part "${s}" (${PARTS.join(', ')})`);
if (!version || !parseVersion(version)) fail(`usage: pnpm release <version> [--dry-run] [--channel stable|beta] [--skip …] [--yes]\n  "${version ?? ''}" is not a version like 0.9.0 or 0.9.1-beta.1`);
const problem = channelProblem(version, channel);
if (problem) fail(problem);

const stamp = new Date().toISOString().replace(/[:.]/g, '-').slice(0, 19);
const LOGS = join(HOME, 'logs', `${version}${dryRun ? '-dry-run' : ''}-${stamp}`);
const WORK = join(HOME, 'builds', `${version}${dryRun ? '-dry-run' : ''}`);
const PARTS_DIR = join(WORK, 'parts');
const FEED_DIR = join(WORK, 'feed');
mkdirSync(LOGS, { recursive: true });
mainLog = createWriteStream(join(LOGS, 'release.log'), { flags: 'a' });

// ── output ──────────────────────────────────────────────────────────────────
function say(line = '') {
  console.log(line);
  mainLog?.write(`${line}\n`);
}
const step = (title) => say(`\n▸ ${title}`);
const note = (text) => say(`  ${text}`);
const warn = (text) => say(`  ! ${text}`);
function fail(message) {
  process.exitCode = 1;
  console.error(`\n✗ ${message}`);
  if (mainLog) mainLog.end(`✗ ${message}\n`, () => process.exit(1));
  else process.exit(1);
  throw new Error(message); // stops the caller until the log is flushed and the process exits
}

/** Runs a command, its output into `<logs>/<log>.log`; rejects with the last lines when it fails. */
function run(cmd, args, { cwd = ROOT, env = {}, log, input } = {}) {
  const file = join(LOGS, `${log ?? basename(cmd)}.log`);
  const out = createWriteStream(file, { flags: 'a' });
  out.write(`\n$ ${cmd} ${args.join(' ')}\n`);
  return new Promise((resolve, reject) => {
    const child = spawn(cmd, args, { cwd, env: { ...process.env, ...env }, stdio: [input === undefined ? 'ignore' : 'pipe', 'pipe', 'pipe'] });
    let tail = '';
    let stdout = '';
    const keep = (c) => {
      out.write(c);
      tail = (tail + c).slice(-4000);
    };
    child.stdout.on('data', (c) => {
      keep(c);
      stdout += c;
    });
    child.stderr.on('data', keep);
    child.on('error', (e) => {
      out.end();
      reject(new Error(`${cmd}: ${e.message}`));
    });
    child.on('close', (code) => {
      out.end();
      if (code === 0) resolve(stdout);
      else reject(new Error(`${cmd} ${args.slice(0, 3).join(' ')} failed (${code}); log: ${file}\n${tail.trim().split('\n').slice(-15).join('\n')}`));
    });
    if (input !== undefined) child.stdin.end(input);
  });
}
const quiet = (cmd, args, opts = {}) => spawnSync(cmd, args, { cwd: ROOT, encoding: 'utf8', ...opts });
const has = (cmd) => quiet('sh', ['-c', `command -v ${cmd}`]).status === 0;
const elapsed = (t) => `${Math.round((Date.now() - t) / 1000)} s`;
const mb = (n) => `${(n / 1024 / 1024).toFixed(1)} MB`;

/** What a part does when it can't run: a dry run skips it with a message, a real release stops. */
const skipped = new Map();
let resuming = false;
function cannot(part, why) {
  if (dryRun || skip.has(part)) {
    skipped.set(part, why);
    warn(`${part}: skipped (${why})`);
    return false;
  }
  fail(`${part}: ${why}\n  (pass --skip ${part} to release without it)`);
}

// ── 1. checks ───────────────────────────────────────────────────────────────
async function preflight() {
  step(`Checks (${dryRun ? 'dry run' : 'release'} ${version} → ${channel})`);
  const dirty = quiet('git', ['status', '--porcelain']).stdout.trim();
  if (dirty) {
    const n = dirty.split('\n').length;
    if (dryRun) warn(`the working tree has ${n} uncommitted change(s): fine for a dry run, a release needs a clean tree`);
    else fail(`the working tree has ${n} uncommitted change(s); commit or stash them first:\n${dirty}`);
  } else note('working tree clean');
  const branch = quiet('git', ['rev-parse', '--abbrev-ref', 'HEAD']).stdout.trim();
  if (branch !== 'main') {
    if (dryRun) warn(`on branch ${branch}: a release is made from main`);
    else fail(`on branch ${branch}: releases are made from main`);
  }
  if (quiet('git', ['rev-parse', '-q', '--verify', `refs/tags/v${version}`]).status === 0) {
    const at = quiet('git', ['rev-parse', `v${version}^{commit}`]).stdout.trim();
    const head = quiet('git', ['rev-parse', 'HEAD']).stdout.trim();
    if (dryRun) warn(`tag v${version} exists already`);
    else if (at === head) {
      resuming = true;
      note(`v${version} is at HEAD: continuing that release`);
    } else fail(`tag v${version} exists already, on another commit`);
  }

  // The newest version on the feed: a release must be newer.
  try {
    const res = await fetch(`${FEED}/${channel}/latest.json`, { signal: AbortSignal.timeout(8000) });
    if (res.ok) {
      const live = (await res.json()).version;
      if (compareVersions(version, live) <= 0) (dryRun ? warn : fail)(`${channel} has ${live} already; ${version} is not newer`);
      else note(`${channel} has ${live}; ${version} is newer`);
    } else note(`${channel} has no release yet (HTTP ${res.status})`);
  } catch (e) {
    warn(`the feed ${FEED} doesn't answer (${e.cause?.code ?? e.message}): first release, or not deployed yet`);
  }

  // The signing key, and that it is the one the clients trust.
  let key;
  try {
    key = loadKey();
  } catch (e) {
    fail(`no update-signing key (${keySource()}): ${e.message}`);
  }
  const trusted = readPublicKey(PUBLIC_KEY_FILE);
  if (publicKeyOf(key) !== trusted) fail(`the signing key (${keySource()}) is not the one in deploy/updates/update-signing.pub`);
  note(`signing key ${keySource()} matches deploy/updates/update-signing.pub`);

  for (const tool of ['go', 'node', 'pnpm']) if (!has(tool)) fail(`${tool} is missing`);
  if (skip.has('hub')) {
    // The Linux app bundles the Hub and the images are the Hub: both need it.
    for (const p of ['images', 'linux']) if (!skip.has(p)) cannot(p, 'needs the Hub build (--skip hub)');
  }
  if (!skip.has('hub')) {
    const tools = quiet('ssh', ['-o', 'BatchMode=yes', '-o', 'ConnectTimeout=8', LINUX_HOST,
      'export PATH=/usr/local/go/bin:$HOME/.local/bin:$PATH; for t in go goreleaser node pnpm rsync; do command -v $t >/dev/null || echo "$t is missing"; done; docker buildx version >/dev/null 2>&1 || echo "docker buildx is missing"']);
    if (tools.status !== 0) cannot('hub', `ssh ${LINUX_HOST} doesn't answer (the Linux build machine builds the Hub, the images and the Linux app)`);
    else if (tools.stdout.trim()) cannot('hub', `${LINUX_HOST}: ${tools.stdout.trim().split('\n').join(', ')}`);
    if (skipped.has('hub')) for (const p of ['images', 'linux']) if (!skip.has(p)) skipped.set(p, 'needs the Hub build');
  }
  if (!skip.has('mac')) {
    if (!existsSync(join(ROOT, 'apps/mac/scripts/package.sh'))) cannot('mac', 'apps/mac/scripts/package.sh does not exist yet');
    else if (quiet('pgrep', ['-f', 'apps/mac/scripts/package.sh']).status === 0) cannot('mac', 'another apps/mac/scripts/package.sh is running (it shares its build folders)');
  }
  if (!skip.has('windows')) {
    if (!existsSync(join(ROOT, 'apps/windows/scripts/package.ps1'))) cannot('windows', 'apps/windows/scripts/package.ps1 does not exist yet');
    else if (quiet('ssh', ['-o', 'BatchMode=yes', '-o', 'ConnectTimeout=8', WIN_HOST, 'echo ok']).status !== 0) cannot('windows', `ssh ${WIN_HOST} doesn't answer`);
  }
  if (!dryRun) {
    if (quiet('gh', ['auth', 'status']).status !== 0) fail('gh is not signed in (gh auth login)');
    const who = await run('npx', ['--yes', 'wrangler@4', 'r2', 'bucket', 'info', 'postern-releases'], { cwd: join(ROOT, 'deploy/cloudflare'), log: 'wrangler' }).catch((e) => e);
    if (who instanceof Error) fail(`wrangler can't reach the bucket postern-releases (npx wrangler@4 login):\n${who.message}`);
    // The images are pushed from the Linux build machine with this token (docker login there, logout afterwards).
    const auth = quiet('gh', ['auth', 'status']);
    if (!skip.has('images') && !/write:packages/.test(auth.stdout + auth.stderr)) fail('gh has no write:packages scope for pushing the images (gh auth refresh -s write:packages)');
  }
  return key;
}

// ── 2. tests ────────────────────────────────────────────────────────────────
async function tests() {
  if (skip.has('tests')) return warn('tests: skipped (--skip tests)');
  step('Tests');
  const t = Date.now();
  await Promise.all([
    run('go', ['test', '-count=1', './...'], { cwd: join(ROOT, 'hub'), env: { GOWORK: 'off' }, log: 'test-hub' }).then(() => note('hub: go test ./... passed')),
    run('pnpm', ['--filter', '@postern/core', 'test'], { log: 'test-core' }).then(() => note('core: vitest passed')),
    run('pnpm', ['--filter', '@postern/web', 'test'], { log: 'test-web' }).then(() => note('web: vitest passed')),
    run('pnpm', ['--filter', '@postern/desktop', 'test'], { log: 'test-desktop' }).then(() => note('desktop: node --test passed')),
    run('node', ['--test', 'scripts/release/release-lib.test.mjs', 'deploy/cloudflare/src/index.test.mjs', 'deploy/cloudflare-relay/src/index.test.mjs'], { log: 'test-release' }).then(() => note('release tooling, feed Worker and relay Worker: passed')),
  ]);
  note(`all tests passed (${elapsed(t)})`);
}

// ── 3. version ──────────────────────────────────────────────────────────────
async function setVersion() {
  step('Version');
  if (dryRun) {
    note(`dry run: the tree stays as it is; the builds get ${version} passed in`);
    note(`a release sets it in ${PACKAGE_FILES.join(', ')}, commits "release: ${version}" and tags v${version} (locally; pushed after the question)`);
    return;
  }
  if (resuming) return note(`kept the commit and tag v${version} from the earlier run`);
  const changed = setVersions(ROOT, version);
  for (const c of changed) note(`${c.file}: ${c.from} → ${c.to}`);
  if (changed.length) await run('git', ['commit', '-m', `release: ${version}`, '--', ...changed.map((c) => c.file)], { log: 'git' });
  await run('git', ['tag', '-a', `v${version}`, '-m', `Postern ${version}`], { log: 'git' });
  note(`committed and tagged v${version} (local)`);
}

// ── 4. builds ───────────────────────────────────────────────────────────────
const onLinux = (command, opts = {}) => run('ssh', ['-o', 'BatchMode=yes', LINUX_HOST, command], { log: 'linux', ...opts });
const LINUX_OUT = `${LINUX_ROOT}-out/${version}`;

/**
 * Everything Linux, on the Linux build machine (scripts/release/linux-build.sh): the Hub and relay with GoReleaser
 * (archives, .deb/.rpm), their images (loaded into Docker there, pushed after the question) and the Linux app.
 * Returns the image tags.
 */
async function buildOnLinux() {
  if (skip.has('hub') || skipped.has('hub')) return [];
  const t = Date.now();
  // A copy of the repo, history included (GoReleaser reads the tag); node_modules there is kept between releases.
  await onLinux(`mkdir -p ${LINUX_ROOT}`);
  await run('rsync', ['-a', '--delete', '--filter=:- .gitignore', '--exclude=node_modules', '-e', 'ssh -o BatchMode=yes', `${ROOT}/`, `${LINUX_HOST}:${LINUX_ROOT}/`], { log: 'linux' });
  // rsync's .gitignore filter knows no "!" re-includes, so tracked files such as deploy/docker/.env.example stay
  // behind, and GoReleaser refuses a tree that misses them. The copy's own git puts back every tracked file and
  // drops files no longer in the repo (ignored ones, node_modules among them, stay).
  await onLinux(`cd ${LINUX_ROOT} && git checkout -q -- . && git clean -fdq && test -z "$(git status --porcelain)"`);
  const token = dryRun ? undefined : `${quiet('gh', ['auth', 'token']).stdout.trim()}\n`;
  await onLinux(`bash ${LINUX_ROOT}/scripts/release/linux-build.sh ${version} ${dryRun ? 'dry' : 'release'} ~/${LINUX_OUT}`, { input: token });
  for (const part of ['hub', 'linux']) {
    const out = join(PARTS_DIR, part);
    rmSync(out, { recursive: true, force: true });
    mkdirSync(out, { recursive: true });
    await run('rsync', ['-a', '-e', 'ssh -o BatchMode=yes', `${LINUX_HOST}:${LINUX_OUT}/${part}/`, `${out}/`], { log: 'linux' });
  }
  const hubFiles = readdirSync(join(PARTS_DIR, 'hub'));
  note(`Hub: ${hubFiles.length} files (${hubFiles.filter((n) => targetOf('hub', n)).length} for the feed)`);
  note(`Linux app: ${readdirSync(join(PARTS_DIR, 'linux')).join(', ')}`);
  const tags = (await onLinux(`cat ${LINUX_OUT}/images.txt`)).split('\n').filter(Boolean);
  for (const tag of tags) note(`built ${tag} (on ${LINUX_HOST})`);
  note(`${LINUX_HOST} done (${elapsed(t)})`);
  if (skip.has('images')) return [];
  return tags.map((tag) => {
    const [name, img] = Object.entries(IMAGES).find(([, i]) => tag.startsWith(`${i.repo}:`));
    return { name, arch: tag.split('-').pop(), tag, repo: img.repo };
  });
}

/** The Mac app: apps/mac/scripts/package.sh <version> <outdir> (signed, notarized DMG and update zip). */
async function buildMac() {
  if (skip.has('mac') || skipped.has('mac')) return;
  const t = Date.now();
  const out = join(PARTS_DIR, 'mac');
  rmSync(out, { recursive: true, force: true });
  mkdirSync(out, { recursive: true });
  const notarize = !dryRun || argv.includes('--notarize');
  if (!notarize) note('Mac: signed, not notarized (dry run; --notarize to rehearse that too)');
  try {
    await run('bash', [join(ROOT, 'apps/mac/scripts/package.sh'), version, out, ...(notarize ? [] : ['--no-notarize'])], { log: 'mac' });
  } catch (e) {
    if (/failed \(2\)/.test(e.message)) fail(`Apple hasn't finished notarizing the Mac app. Run the same command again later: the release continues where it stopped.`);
    throw e;
  }
  note(`Mac app: ${readdirSync(out).join(', ')} (${elapsed(t)})`);
}

/** The Windows installers, on the Windows machine: sync, package.ps1, copy back. */
async function buildWindows() {
  if (skip.has('windows') || skipped.has('windows')) return;
  const t = Date.now();
  const out = join(PARTS_DIR, 'windows');
  rmSync(out, { recursive: true, force: true });
  mkdirSync(out, { recursive: true });
  const remoteOut = `${WIN_ROOT}-out/${version}`;
  await run('bash', [join(ROOT, 'apps/windows/scripts/sync-to-windows.sh'), '--with-hub', WIN_HOST, WIN_ROOT], { log: 'windows' });
  const winPath = (p) => p.replace(/\//g, '\\');
  await run('ssh', [WIN_HOST, `pwsh -NoProfile -File ${winPath(`${WIN_ROOT}/apps/windows/scripts/package.ps1`)} -Version ${version} -OutDir ${winPath(remoteOut)}`], { log: 'windows' });
  const back = join(WORK, 'windows-copy');
  rmSync(back, { recursive: true, force: true });
  await run('scp', ['-q', '-r', `${WIN_HOST}:${remoteOut}`, back], { log: 'windows' });
  for (const n of readdirSync(back)) if (targetOf('windows', n)) copyFileSync(join(back, n), join(out, n));
  rmSync(back, { recursive: true, force: true });
  note(`Windows: ${readdirSync(out).join(', ') || 'no installers'} (${elapsed(t)})`);
}

const filesIn = (dir) => (existsSync(dir) ? readdirSync(dir).filter((n) => statSync(join(dir, n)).isFile()).map((n) => join(dir, n)) : []);

// ── 5. sign, manifest, verify ───────────────────────────────────────────────
async function feed(key) {
  step('Sign and write the feed');
  rmSync(FEED_DIR, { recursive: true, force: true });
  const { packages, ignored } = collectPackages({
    hub: filesIn(join(PARTS_DIR, 'hub')),
    linux: filesIn(join(PARTS_DIR, 'linux')),
    mac: filesIn(join(PARTS_DIR, 'mac')),
    windows: filesIn(join(PARTS_DIR, 'windows')),
  });
  if (!packages.length) fail('nothing was built');
  const install = join(ROOT, 'deploy/install.sh');
  const installWin = join(ROOT, 'deploy/install.ps1');
  const manifest = await writeFeed({ feedDir: FEED_DIR, channel, version, notes, packages, key, image: skip.has('images') || skipped.has('images') ? null : IMAGES.hub.repo, installScript: existsSync(install) ? install : undefined, windowsInstallScript: existsSync(installWin) ? installWin : undefined });
  if (!existsSync(install)) warn('deploy/install.sh is missing: no install script in this release');
  if (!existsSync(installWin)) warn('deploy/install.ps1 is missing: no Windows install script in this release');
  note(`${packages.length} packages signed; ${channel}/latest.json written; not in the feed: ${ignored.join(', ') || 'nothing'}`);

  step('Verify every signature, size and sha512 against deploy/updates/update-signing.pub');
  const required = dryRun ? [] : REQUIRED_TARGETS.filter((t) => !partSkippedFor(t));
  const result = await verifyFeed(FEED_DIR, channel, readPublicKey(PUBLIC_KEY_FILE), { required });
  if (result.problems.length) fail(`the feed does not verify:\n  ${result.problems.join('\n  ')}`);
  note(`✓ ${result.checked} files check out`);
  const missing = REQUIRED_TARGETS.filter((t) => !manifest.files[t]);
  if (missing.length) warn(`not in this release: ${missing.join(', ')}`);
  return manifest;
}

function partSkippedFor(target) {
  const part = target.startsWith('macos') ? 'mac' : target.startsWith('windows') ? 'windows' : target.startsWith('linux') ? 'linux' : 'hub';
  return skip.has(part) || skipped.has(part);
}

function summary(manifest, images) {
  step(`${dryRun ? 'Dry run' : 'Ready to publish'}: Postern ${version} → ${channel}`);
  for (const [target, e] of Object.entries(manifest.files)) {
    say(`  ${target.padEnd(22)} ${e.file ? `${e.file.padEnd(48)} ${mb(e.size).padStart(9)}` : `${e.image}:${e.tag}`}`);
  }
  if (images.length) note(`images: ${images.map((i) => i.tag).join(', ')}`);
  if (skipped.size) for (const [part, why] of skipped) warn(`${part} skipped: ${why}`);
}

// ── 6. publish ──────────────────────────────────────────────────────────────
async function ask() {
  if (argv.includes('--yes')) return true;
  const rl = createInterface({ input: process.stdin, output: process.stdout });
  const answer = await rl.question(`\nPublish Postern ${version} to ${channel}: push the images, upload to the bucket, push v${version} and create the GitHub release? Type "publish": `);
  rl.close();
  mainLog?.write(`answer: ${answer}\n`);
  return answer.trim() === 'publish';
}

async function pushImages(images) {
  if (!images.length) return;
  step(`Hub image, from ${LINUX_HOST} (before the feed, so a Hub never sees a version whose image is missing)`);
  // Signed in to ghcr.io on the build machine only for these pushes; the token comes on stdin and is removed again.
  await onLinux('docker login ghcr.io -u TheOriUHD --password-stdin', { input: `${quiet('gh', ['auth', 'token']).stdout.trim()}\n`, log: 'images-push' });
  try {
    for (const i of images) {
      await onLinux(`docker push ${i.tag}`, { log: 'images-push' });
      note(`pushed ${i.tag}`);
    }
    const stable = channel === 'stable';
    const { major, minor } = parseVersion(version);
    for (const repo of new Set(images.map((i) => i.repo))) {
      const sources = images.filter((i) => i.repo === repo).map((i) => i.tag);
      const tags = [version, ...(stable ? [`${major}.${minor}`, `${major}`, 'latest'] : [])];
      await onLinux(`docker buildx imagetools create ${tags.map((t) => `-t ${repo}:${t}`).join(' ')} ${sources.join(' ')}`, { log: 'images-push' });
      note(`${repo}: ${tags.join(', ')}`);
    }
    // The Hub image's digest goes into latest.json (hub-image.digest), so a Hub can pull exactly that image. It exists
    // only now; latest.json is uploaded after this, so it is never published without it.
    const hub = images.find((i) => i.repo === IMAGES.hub.repo);
    if (hub) {
      const out = await onLinux(`docker buildx imagetools inspect ${IMAGES.hub.repo}:${version} --format '{{json .Manifest}}'`, { log: 'images-push' });
      const digest = JSON.parse(out).digest;
      if (!/^sha256:[0-9a-f]{64}$/.test(digest ?? '')) fail(`no digest for ${IMAGES.hub.repo}:${version} (${out.slice(0, 200)})`);
      const path = join(FEED_DIR, channel, 'latest.json');
      const manifest = JSON.parse(readFileSync(path, 'utf8'));
      manifest.files['hub-image'] = { ...manifest.files['hub-image'], digest };
      writeFileSync(path, `${JSON.stringify(manifest, null, 2)}\n`);
      note(`${IMAGES.hub.repo}:${version} is ${digest} (added to latest.json)`);
    }
  } finally {
    await onLinux('docker logout ghcr.io', { log: 'images-push' }).catch(() => {});
  }
}

async function githubRelease(manifest) {
  step(`GitHub release v${version} on ${REPO}`);
  const dir = join(FEED_DIR, channel, version);
  const assets = [...readdirSync(dir).map((n) => join(dir, n)), join(FEED_DIR, channel, 'latest.json')];
  for (const n of readdirSync(join(PARTS_DIR, 'hub'))) if (/^(checksums\.txt|postern-relay_.*)$/.test(n)) assets.push(join(PARTS_DIR, 'hub', n));
  const body = [
    `Postern ${version}. What's new: ${manifest.notes}`,
    '',
    `Downloads and updates come from ${FEED}; every file there and here has an Ed25519 signature (\`.sig\`) that the apps and the Hub check before installing (docs/dev/UPDATES.md).`,
    `Hub image: \`${IMAGES.hub.repo}:${version}\``,
  ].join('\n');
  await run('gh', ['release', 'create', `v${version}`, '--repo', REPO, '--verify-tag', '--title', `Postern ${version}`, '--notes', body, ...(channel === 'beta' ? ['--prerelease'] : []), ...assets], { log: 'github' });
  note(`created with ${assets.length} files`);
}

/** After publishing: the live manifest is ours and every file has the size it should. */
async function checkLive(manifest) {
  step('Check the live feed');
  const res = await fetch(`${FEED}/${channel}/latest.json`, { cache: 'no-store' });
  const live = res.ok ? await res.json() : null;
  if (live?.version !== version) return warn(`${FEED}/${channel}/latest.json says ${live?.version ?? `HTTP ${res.status}`}`);
  for (const [target, e] of Object.entries(manifest.files)) {
    if (!e.file) continue;
    const head = await fetch(`${FEED}/${channel}/${e.file}`, { method: 'HEAD' });
    if (!head.ok || Number(head.headers.get('content-length')) !== e.size) warn(`${target}: ${head.status}, ${head.headers.get('content-length')} bytes`);
  }
  note(`✓ ${FEED}/${channel}/latest.json is ${version} and its files are there (full check: node scripts/release/verify-feed.mjs ${FEED} --channel ${channel})`);
}

// ── main ────────────────────────────────────────────────────────────────────
const started = Date.now();
say(`Postern release ${version} → ${channel}${dryRun ? ' (dry run)' : ''}; log ${LOGS}`);
const key = await preflight();
let images = [];
try {
  await tests();
  await setVersion();
  mkdirSync(PARTS_DIR, { recursive: true });
  step(`Builds, side by side: Hub, images and Linux app on ${LINUX_HOST}, the Mac app here, Windows on ${WIN_HOST}`);
  await Promise.all([buildOnLinux().then((b) => (images = b)), buildMac(), buildWindows()]);
  const manifest = await feed(key);
  summary(manifest, images);

  if (dryRun) {
    step('Dry run: nothing pushed or published');
    note(`a release would now: push ${images.length ? images.map((i) => i.tag).join(', ') + ' and the version tags' : 'no images'};`);
    note(`upload ${FEED_DIR}/${channel}/${version}/* then install.sh and install.ps1 then ${channel}/latest.json to the bucket postern-releases;`);
    note(`push main and v${version}; create the GitHub release on ${REPO}.`);
    note(`feed folder: ${FEED_DIR}`);
    note(`try it: node scripts/release/publish-feed.mjs ${FEED_DIR} --version ${version} --channel ${channel} --local --persist-to <dir>`);
    note(`        then (cd deploy/cloudflare && npx wrangler@4 dev --local --persist-to <dir>)`);
  } else {
    if (!(await ask())) {
      say(`\nNot published. The commit and tag v${version} are local; the files stay in ${WORK}. Run again to publish, or undo with: git tag -d v${version} && git reset --hard HEAD~1`);
      process.exit(1);
    }
    await pushImages(images);
    step('Update feed: packages, install scripts, latest.json last');
    await publishFeed({ feedDir: FEED_DIR, channel, version, where: ['--remote'], log: note });
    step('git push');
    await run('git', ['push', 'origin', 'HEAD:main'], { log: 'git' });
    await run('git', ['push', 'origin', `v${version}`], { log: 'git' });
    note(`pushed main and v${version}`);
    await githubRelease(manifest);
    await checkLive(manifest);
  }
  // Disk: the parts are copies of what the feed folder holds.
  for (const part of ['linux', 'mac', 'windows']) rmSync(join(PARTS_DIR, part), { recursive: true, force: true });
  say(`\n✓ ${dryRun ? 'Dry run' : 'Release'} ${version} done in ${elapsed(started)}. Log: ${LOGS}`);
} catch (e) {
  if (!process.exitCode) console.error(`\n✗ ${e.message}`);
  mainLog?.write(`✗ ${e.message}\n`);
  process.exitCode = 1;
} finally {
  // The build machine keeps nothing: the images are pushed (or not wanted) by now, a rerun builds them again.
  if (images.length) quiet('ssh', ['-o', 'BatchMode=yes', LINUX_HOST, `docker image rm ${images.map((i) => i.tag).join(' ')} >/dev/null 2>&1; rm -rf ${LINUX_OUT}`]);
  mainLog.end();
}
