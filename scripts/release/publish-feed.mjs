#!/usr/bin/env node
/**
 * Puts a feed folder (made by release.mjs, checked by verify-feed.mjs) into the R2 bucket, in the order that never
 * shows a client something that isn't there yet: the packages (each before its .sig), then the install script, then
 * `<channel>/latest.json` last. A stable release also becomes beta's `latest.json` when beta's is older or missing
 * (the Worker serves beta's packages from `stable/`).
 *
 *   node scripts/release/publish-feed.mjs <feed> --version 0.9.0 [--channel stable|beta]      the real bucket
 *   node scripts/release/publish-feed.mjs <feed> --version 0.9.0 --local --persist-to <dir>  wrangler dev's local bucket
 *
 * Needs `npx wrangler@4 login` (or CLOUDFLARE_API_TOKEN) for the real bucket. POSTERN_RELEASES_BUCKET overrides the
 * bucket's name.
 */
import { spawn } from 'node:child_process';
import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { compareVersions } from './manifest.mjs';

const ROOT = join(dirname(fileURLToPath(import.meta.url)), '..', '..');
export const WORKER_DIR = join(ROOT, 'deploy', 'cloudflare');
export const BUCKET = process.env.POSTERN_RELEASES_BUCKET ?? 'postern-releases';

export const CONTENT_TYPES = [
  [/\.json$/, 'application/json; charset=utf-8'],
  [/\.sig$/, 'text/plain; charset=utf-8'],
  [/\.sh$/, 'text/x-shellscript; charset=utf-8'],
  [/\.tar\.gz$/, 'application/gzip'],
  [/\.zip$/, 'application/zip'],
  [/\.dmg$/, 'application/x-apple-diskimage'],
  [/\.deb$/, 'application/vnd.debian.binary-package'],
  [/\.rpm$/, 'application/x-rpm'],
  [/\.exe$/, 'application/vnd.microsoft.portable-executable'],
];
export const contentTypeOf = (key) => CONTENT_TYPES.find(([re]) => re.test(key))?.[1] ?? 'application/octet-stream';

/** Whether a stable release should also become beta's manifest: beta has none, or an older version. */
export function betaFollows(stableVersion, betaVersion) {
  if (!betaVersion) return true;
  try {
    return compareVersions(stableVersion, betaVersion) > 0;
  } catch {
    return true;
  }
}

/**
 * What goes to the bucket, in steps that run one after the other: `packages` (pairs of package and .sig, side by
 * side), then `script`, then `manifests`.
 */
export function planUploads(feedDir, channel, version) {
  const dir = join(feedDir, channel, version);
  if (!existsSync(dir)) throw new Error(`${dir} does not exist`);
  const names = readdirSync(dir).filter((n) => statSync(join(dir, n)).isFile());
  const packages = names
    .filter((n) => !n.endsWith('.sig'))
    .map((n) => {
      const sig = `${n}.sig`;
      if (!names.includes(sig)) throw new Error(`${n} has no .sig`);
      return {
        size: statSync(join(dir, n)).size,
        files: [
          { key: `${channel}/${version}/${n}`, path: join(dir, n) },
          { key: `${channel}/${version}/${sig}`, path: join(dir, sig) },
        ],
      };
    })
    .sort((a, b) => b.size - a.size);
  const script = ['install.sh', 'install.ps1'].filter((n) => existsSync(join(feedDir, n))).map((n) => ({ key: n, path: join(feedDir, n) }));
  const manifest = join(feedDir, channel, 'latest.json');
  if (!existsSync(manifest)) throw new Error(`${manifest} does not exist`);
  const parsed = JSON.parse(readFileSync(manifest, 'utf8'));
  if (parsed.version !== version) throw new Error(`${channel}/latest.json is ${parsed.version}, not ${version}`);
  return { packages, script, manifests: [{ key: `${channel}/latest.json`, path: manifest }] };
}

/** Runs `worker` over `items`, `limit` at a time; the first error stops new work and is thrown when the rest are done. */
export async function pool(items, limit, worker) {
  const queue = [...items];
  const errors = [];
  await Promise.all(
    Array.from({ length: Math.max(1, Math.min(limit, queue.length)) }, async () => {
      while (!errors.length && queue.length) {
        const item = queue.shift();
        try {
          await worker(item);
        } catch (e) {
          errors.push(e);
        }
      }
    }),
  );
  if (errors.length) throw errors[0];
}

export function wrangler(args, { input } = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn('npx', ['--yes', 'wrangler@4', ...args], {
      cwd: WORKER_DIR,
      env: { ...process.env, npm_config_prefer_offline: 'true', WRANGLER_SEND_METRICS: 'false' },
      stdio: [input === undefined ? 'ignore' : 'pipe', 'pipe', 'pipe'],
    });
    const out = [];
    let err = '';
    child.stdout.on('data', (c) => out.push(c));
    child.stderr.on('data', (c) => (err += c));
    child.on('error', reject);
    child.on('close', (code) =>
      code === 0 ? resolve(Buffer.concat(out)) : reject(new Error(`wrangler ${args.slice(0, 4).join(' ')} failed (${code})\n${(Buffer.concat(out).toString() + err).trim().split('\n').slice(-10).join('\n')}`)),
    );
    if (input !== undefined) child.stdin.end(input);
  });
}

/** Puts one object, retrying a few times (Cloudflare's API now and then fails a big upload once). */
export async function putObject(key, path, where, { attempts = 3, log = console.log } = {}) {
  for (let attempt = 1; ; attempt++) {
    try {
      await wrangler(['r2', 'object', 'put', `${BUCKET}/${key}`, '--file', path, '--content-type', contentTypeOf(key), ...where]);
      return;
    } catch (e) {
      if (attempt >= attempts) throw e;
      log(`put ${key} failed (try ${attempt} of ${attempts}), trying again`);
      await new Promise((r) => setTimeout(r, 5000 * attempt));
    }
  }
}

/** The version in the bucket's `<channel>/latest.json`, or null when there is none. */
export async function bucketVersion(channel, where) {
  try {
    const out = await wrangler(['r2', 'object', 'get', `${BUCKET}/${channel}/latest.json`, '--pipe', ...where]);
    return JSON.parse(out.toString('utf8')).version ?? null;
  } catch {
    return null;
  }
}

/** Publishes the feed folder. `where` is wrangler's location flags (`--remote`, or `--local --persist-to <dir>`). */
export async function publishFeed({ feedDir, channel, version, where = ['--remote'], jobs = 3, log = console.log }) {
  const plan = planUploads(feedDir, channel, version);
  const started = Date.now();
  let count = 0;
  const put = async (f) => {
    await putObject(f.key, f.path, where, { log });
    count++;
    log(`put ${f.key}`);
  };
  await pool(plan.packages, jobs, async (pkg) => {
    for (const f of pkg.files) await put(f);
  });
  for (const f of plan.script) await put(f);
  let alsoBeta = false;
  if (channel === 'stable') {
    const beta = await bucketVersion('beta', where);
    alsoBeta = betaFollows(version, beta);
    if (alsoBeta) log(`beta has ${beta ?? 'no release'}: ${version} becomes beta's too`);
  }
  for (const f of plan.manifests) await put(f);
  if (alsoBeta) await put({ key: 'beta/latest.json', path: plan.manifests[0].path });
  log(`published ${count} objects to ${BUCKET} (${where.join(' ')}) in ${Math.round((Date.now() - started) / 1000)} s`);
  return { count, alsoBeta };
}

async function main() {
  const argv = process.argv.slice(2);
  const val = (name) => {
    const i = argv.indexOf(name);
    return i >= 0 ? argv[i + 1] : undefined;
  };
  const feedArg = argv.find((a, i) => !a.startsWith('--') && !['--version', '--channel', '--persist-to', '--jobs'].includes(argv[i - 1]));
  const feedDir = feedArg && resolve(feedArg);
  const version = val('--version');
  const channel = val('--channel') ?? 'stable';
  if (!feedDir || !version) {
    console.error('usage: node scripts/release/publish-feed.mjs <feed> --version <v> [--channel stable|beta] [--local --persist-to <dir>] [--jobs n]');
    process.exit(2);
  }
  const where = argv.includes('--local') ? ['--local', ...(val('--persist-to') ? ['--persist-to', resolve(val('--persist-to'))] : [])] : ['--remote'];
  await publishFeed({ feedDir, channel, version, where, jobs: Number(val('--jobs') ?? 3) });
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) await main();
