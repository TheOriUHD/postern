// Postern's official push relay as a Cloudflare Worker; index.js is the entry point (docs/dev/APP-STORE.md). The same API as the Go relay in
// relay/ (docs/dev/CONTRACT.md, "Push relay API"): POST /v1/register, POST /v1/push, GET /healthz, with the same
// limits, error codes and results, so a Hub only needs POSTERN_RELAY_URL.
//
// State (D1, migrations/): the registered Hubs (id, SHA-256 of the secret), the last hour of registrations per caller
// (hashed address) and the shared APNs provider token. No device tokens, no payloads; logs carry Hub ids and
// counts, never a token, a payload or an address.
import { ERR, PRODUCTION_URL, SANDBOX_URL, TOKEN_LIFETIME_MS, apnsSender, importKey, signToken } from './apns.js';

export const MAX_MESSAGES = 100;
const MAX_TITLE = 256;
const MAX_BODY = 1024;
const MAX_COLLAPSE_KEY_BYTES = 64;
const MAX_THREAD_ID_BYTES = 128;
const MAX_TOKEN_BYTES = 4096;
const MAX_PAYLOAD_BYTES = 4096;
const MAX_PUSH_BODY = 1 << 20;
const MAX_REGISTER_BODY = 4 << 10;
const SEND_CONCURRENCY = 16;
const HOUR_MS = 3600 * 1000;

const enc = new TextEncoder();
const bytes = (s) => enc.encode(s).length;

function json(status, value, headers = {}) {
  return new Response(JSON.stringify(value), {
    status,
    headers: { 'content-type': 'application/json; charset=utf-8', 'cache-control': 'no-store', ...headers },
  });
}
const apiError = (status, code, message, headers) => json(status, { error: { code, message } }, headers);

function log(level, msg, fields = {}) {
  console[level === 'error' ? 'error' : level === 'warn' ? 'warn' : 'log'](JSON.stringify({ level, msg, ...fields }));
}

async function sha256Hex(s) {
  const d = await crypto.subtle.digest('SHA-256', enc.encode(s));
  return [...new Uint8Array(d)].map((b) => b.toString(16).padStart(2, '0')).join('');
}

function sameString(a, b) {
  if (a.length !== b.length) return false;
  let diff = 0;
  for (let i = 0; i < a.length; i++) diff |= a.charCodeAt(i) ^ b.charCodeAt(i);
  return diff === 0;
}

function randomBytes(n) {
  return crypto.getRandomValues(new Uint8Array(n));
}

const BASE32 = 'abcdefghijklmnopqrstuvwxyz234567';
function base32(buf) {
  let bits = 0;
  let value = 0;
  let out = '';
  for (const b of buf) {
    value = (value << 8) | b;
    bits += 8;
    while (bits >= 5) {
      out += BASE32[(value >>> (bits - 5)) & 31];
      bits -= 5;
    }
  }
  if (bits > 0) out += BASE32[(value << (5 - bits)) & 31];
  return out;
}
const b64url = (buf) => btoa(String.fromCharCode(...buf)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');

/** Trims, drops control characters and caps a free-text field (code points, like the Go relay's runes). */
export function clean(v, max) {
  const s = String(v ?? '')
    .trim()
    .replace(/[\u0000-\u001f\u007f�]/g, '');
  const cps = Array.from(s);
  return cps.length > max ? cps.slice(0, max).join('') : s;
}

function truncate(s, max) {
  const t = typeof s.toWellFormed === 'function' ? s.toWellFormed().replace(/�/g, '') : s;
  const cps = Array.from(t);
  return cps.length <= max ? t : `${cps.slice(0, max - 1).join('')}…`;
}

const isHex = (t) => /^[0-9a-fA-F]+$/.test(t);
export const validAPNsToken = (t) => t.length >= 32 && t.length <= 200 && t.length % 2 === 0 && isHex(t);
export const validFCMToken = (t) => t.length >= 16 && t.length <= MAX_TOKEN_BYTES && /^[\x21-\x7e]+$/.test(t);

const optString = (v) => v === undefined || v === null || typeof v === 'string';

/** The request shape the Go relay's JSON decoding accepts; anything else is "Invalid JSON body". */
function wellFormed(req) {
  if (!req || typeof req !== 'object' || Array.isArray(req)) return false;
  if (!optString(req.hubId)) return false;
  if (req.messages === undefined || req.messages === null) return true;
  if (!Array.isArray(req.messages)) return false;
  for (const m of req.messages) {
    if (!m || typeof m !== 'object' || Array.isArray(m)) return false;
    if (!optString(m.platform) || !optString(m.token) || !optString(m.collapseKey) || !optString(m.priority)) return false;
    const p = m.payload ?? {};
    if (typeof p !== 'object' || Array.isArray(p)) return false;
    for (const k of ['type', 'title', 'subtitle', 'body', 'senderEmail', 'threadId', 'messageIdHeader', 'sealed', 'reason', 'mailboxId', 'messageId', 'sound']) if (!optString(p[k])) return false;
    for (const k of ['badge', 'count']) if (p[k] !== undefined && p[k] !== null && !Number.isInteger(p[k])) return false;
  }
  return true;
}

/** Validates and trims one message (relay/internal/server normalize). Returns an error code, or '' when it can go. */
export function normalize(m) {
  m.token ??= '';
  m.payload = { ...(m.payload ?? {}) };
  if (m.platform === 'ios') {
    if (!validAPNsToken(m.token)) return { code: ERR.invalidToken, unregistered: true };
  } else if (m.platform === 'android') {
    if (!validFCMToken(m.token)) return { code: ERR.invalidToken, unregistered: true };
  } else return { code: ERR.invalid, unregistered: false };
  if (![undefined, null, '', 'high', 'normal'].includes(m.priority)) return { code: ERR.invalid, unregistered: false };
  const p = m.payload;
  const badgeOnly = p.type === 'badge' && m.platform === 'ios' && Number.isInteger(p.badge);
  if (p.type !== 'mail' && p.type !== 'wake' && !badgeOnly) return { code: ERR.invalid, unregistered: false };
  if (bytes(m.collapseKey ?? '') > MAX_COLLAPSE_KEY_BYTES || bytes(p.threadId ?? '') > MAX_THREAD_ID_BYTES) return { code: ERR.invalid, unregistered: false };
  if (p.badge !== undefined && p.badge !== null && (p.badge < 0 || p.badge > 99_999)) return { code: ERR.invalid, unregistered: false };
  if (p.title) p.title = truncate(p.title, MAX_TITLE);
  if (p.body) p.body = truncate(p.body, MAX_BODY);
  if (bytes(JSON.stringify(p)) > MAX_PAYLOAD_BYTES) return { code: ERR.tooLarge, unregistered: false };
  return { code: '', unregistered: false };
}

async function readJSON(request, limit) {
  const ct = request.headers.get('content-type');
  if (ct && !ct.toLowerCase().startsWith('application/json')) return { error: apiError(415, 'invalid_request', 'Content-Type must be application/json') };
  const declared = Number(request.headers.get('content-length') ?? 0);
  if (declared > limit) return { error: apiError(413, 'too_large', 'Request body too large') };
  const buf = await request.arrayBuffer();
  if (buf.byteLength > limit) return { error: apiError(413, 'too_large', 'Request body too large') };
  try {
    return { value: JSON.parse(new TextDecoder().decode(buf)) };
  } catch {
    return { error: apiError(400, 'invalid_request', 'Invalid JSON body') };
  }
}

const bool = (v) => ['1', 'true', 'yes', 'on'].includes(String(v ?? '').trim().toLowerCase());
const int = (v, d) => {
  const n = Number.parseInt(String(v ?? ''), 10);
  return Number.isFinite(n) && n > 0 ? n : d;
};

// ── the APNs provider token, shared through D1 ──────────────────────────────

let memoToken = null; // { jwt, issuedAt } of this isolate
let memoKey = null; // { pem, key }

/**
 * Every Worker instance uses the token in D1 while it is fresh, so Apple sees one refresh every 40 minutes however
 * many instances run. stale: the token Apple just refused; it is replaced only if it is still the stored one.
 */
export function providerTokens(env, now) {
  return {
    async get(stale = '') {
      const t = now();
      if (memoToken && t - memoToken.issuedAt < TOKEN_LIFETIME_MS && memoToken.jwt !== stale) return memoToken.jwt;
      const row = await env.DB.prepare('SELECT jwt, issued_at FROM provider_token WHERE id = 1').first();
      if (row && t - row.issued_at < TOKEN_LIFETIME_MS && row.jwt !== stale) {
        memoToken = { jwt: row.jwt, issuedAt: row.issued_at };
        return row.jwt;
      }
      if (!memoKey || memoKey.pem !== env.APNS_KEY) memoKey = { pem: env.APNS_KEY, key: await importKey(env.APNS_KEY) };
      const jwt = await signToken(memoKey.key, env.APNS_KEY_ID, env.APNS_TEAM_ID, t);
      // Only replace the row that was read: when another instance got there first, use its token.
      const prev = row?.issued_at ?? -1;
      await env.DB.prepare(
        'INSERT INTO provider_token (id, jwt, issued_at) VALUES (1, ?1, ?2) ON CONFLICT (id) DO UPDATE SET jwt = excluded.jwt, issued_at = excluded.issued_at WHERE provider_token.issued_at = ?3',
      )
        .bind(jwt, t, prev)
        .run();
      const now2 = await env.DB.prepare('SELECT jwt, issued_at FROM provider_token WHERE id = 1').first();
      const use = now2 ?? { jwt, issued_at: t };
      memoToken = { jwt: use.jwt, issuedAt: use.issued_at };
      return use.jwt;
    },
  };
}

/** Forgets this isolate's cached token and key (tests). */
export function resetCaches() {
  memoToken = null;
  memoKey = null;
}

function apnsConfigured(env) {
  return Boolean(env.APNS_KEY && env.APNS_KEY_ID && env.APNS_TEAM_ID && env.APNS_TOPIC);
}

function senders(env, now) {
  const out = {};
  if (apnsConfigured(env)) {
    out.ios = apnsSender({
      base: env.APNS_BASE_URL || (bool(env.APNS_SANDBOX) ? SANDBOX_URL : PRODUCTION_URL),
      topic: env.APNS_TOPIC,
      tokens: providerTokens(env, now),
      fetch: env.__fetch ?? fetch,
      now,
      retryDelayMs: env.__retryDelayMs ?? 500,
    });
  }
  return out;
}

// ── handlers ────────────────────────────────────────────────────────────────

async function health(env) {
  try {
    await env.DB.prepare('SELECT 1').first();
  } catch {
    return json(503, { ok: false });
  }
  return json(200, { ok: true, apns: apnsConfigured(env), fcm: false, version: env.VERSION || 'worker' });
}

async function register(request, env, now) {
  if (String(env.RELAY_REGISTRATION ?? 'open').toLowerCase() === 'closed') return apiError(403, 'forbidden', 'Registration is closed on this relay');
  const max = int(env.RELAY_MAX_REGISTER_PER_HOUR, 10);
  const t = now();
  const caller = await sha256Hex(`postern-relay:${request.headers.get('cf-connecting-ip') ?? 'unknown'}`);
  await env.DB.prepare('DELETE FROM register_log WHERE at <= ?1').bind(t - HOUR_MS).run();
  const recent = await env.DB.prepare('SELECT COUNT(*) AS n, MIN(at) AS oldest FROM register_log WHERE caller = ?1').bind(caller).first();
  if ((recent?.n ?? 0) >= max) {
    const retry = Math.max(1, Math.ceil(((recent.oldest ?? t) + HOUR_MS - t) / 1000));
    return apiError(429, 'rate_limited', 'Too many registrations, try again later', { 'retry-after': String(retry) });
  }
  await env.DB.prepare('INSERT INTO register_log (caller, at) VALUES (?1, ?2)').bind(caller, t).run();
  const body = await readJSON(request, MAX_REGISTER_BODY);
  if (body.error) return body.error;
  const req = body.value && typeof body.value === 'object' ? body.value : {};
  if (!optString(req.hubName) || !optString(req.version)) return apiError(400, 'invalid_request', 'Invalid JSON body');
  const id = `hub_${base32(randomBytes(16))}`;
  const secret = b64url(randomBytes(32));
  const name = clean(req.hubName, 100);
  const version = clean(req.version, 64);
  await env.DB.prepare('INSERT INTO hubs (id, secret_hash, name, version, created_at) VALUES (?1, ?2, ?3, ?4, ?5)')
    .bind(id, await sha256Hex(secret), name, version, new Date(t).toISOString())
    .run();
  log('info', 'hub registered', { hubId: id, hubVersion: version });
  return json(200, { hubId: id, hubSecret: secret });
}

async function pushHandler(request, env, ctx, now) {
  const auth = request.headers.get('authorization') ?? '';
  const secret = auth.length > 7 && auth.slice(0, 7).toLowerCase() === 'bearer ' ? auth.slice(7).trim() : '';
  if (!secret) return apiError(401, 'unauthorized', 'Missing bearer secret');
  const body = await readJSON(request, MAX_PUSH_BODY);
  if (body.error) return body.error;
  const req = body.value;
  if (!wellFormed(req)) return apiError(400, 'invalid_request', 'Invalid JSON body');
  if (!req.hubId || req.hubId.length > 64) return apiError(400, 'invalid_request', 'hubId is required');
  const hub = await env.DB.prepare('SELECT id, secret_hash, disabled FROM hubs WHERE id = ?1').bind(req.hubId).first();
  if (!hub || !sameString(await sha256Hex(secret), hub.secret_hash)) return apiError(401, 'unauthorized', 'Unknown hub or wrong secret');
  if (hub.disabled) return apiError(403, 'forbidden', 'This hub is disabled on the relay');
  const messages = req.messages ?? [];
  if (messages.length === 0) return json(200, { results: [] });
  if (messages.length > MAX_MESSAGES) return apiError(400, 'invalid_request', 'At most 100 messages per request');

  const results = messages.map((m) => ({ token: m.token ?? '', ok: false, unregistered: false }));
  const toSend = [];
  messages.forEach((m, i) => {
    const { code, unregistered } = normalize(m);
    if (code) Object.assign(results[i], { error: code, unregistered });
    else toSend.push(i);
  });

  // Pushes per Hub per minute (Workers Rate Limiting, one unit per message).
  let granted = 0;
  for (; granted < toSend.length; granted++) {
    const { success } = await env.PUSH_LIMIT.limit({ key: hub.id });
    if (!success) break;
  }
  if (granted === 0 && toSend.length > 0) {
    log('warn', 'push rate limited', { hubId: hub.id, messages: toSend.length });
    return apiError(429, 'rate_limited', 'Push rate limit exceeded', { 'retry-after': '60' });
  }
  for (const i of toSend.slice(granted)) results[i].error = ERR.rateLimited;
  const sending = toSend.slice(0, granted);

  const start = now();
  const send = senders(env, now);
  let next = 0;
  async function worker() {
    while (next < sending.length) {
      const i = sending[next++];
      const m = messages[i];
      const sender = send[m.platform];
      if (!sender) {
        results[i].error = ERR.notConfigured;
        continue;
      }
      let out;
      try {
        out = await sender(hub.id, m);
      } catch (e) {
        log('error', 'sender failed', { platform: m.platform, err: String(e?.message ?? e) });
        out = { ok: false, unregistered: false, error: ERR.internal };
      }
      results[i].ok = Boolean(out.ok);
      results[i].unregistered = Boolean(out.unregistered);
      if (!out.ok) results[i].error = out.error || ERR.internal;
    }
  }
  await Promise.all(Array.from({ length: Math.min(SEND_CONCURRENCY, sending.length) }, worker));

  let ok = 0;
  let unreg = 0;
  let failed = 0;
  for (const r of results) {
    if (r.ok) ok++;
    else if (r.unregistered) unreg++;
    else failed++;
    if (r.ok) delete r.error;
  }
  if (granted > 0) {
    const t = now();
    ctx.waitUntil(
      env.DB.prepare('UPDATE hubs SET pushes = pushes + ?1, last_push_at = ?2 WHERE id = ?3')
        .bind(granted, new Date(t).toISOString(), hub.id)
        .run()
        .catch((e) => log('warn', 'record pushes', { hubId: hub.id, err: String(e?.message ?? e) })),
    );
  }
  log('info', 'push', { hubId: hub.id, messages: messages.length, ok, unregistered: unreg, failed, ms: now() - start });
  return json(200, { results });
}

const ROUTES = { '/v1/register': 'POST', '/v1/push': 'POST', '/healthz': 'GET' };

export const handler = {
  async fetch(request, env, ctx) {
    const now = env.__now ?? Date.now;
    const { pathname } = new URL(request.url);
    const method = ROUTES[pathname];
    if (!method) return apiError(404, 'not_found', 'Not found');
    if (request.method !== method && !(method === 'GET' && request.method === 'HEAD')) {
      return apiError(405, 'method_not_allowed', 'Method not allowed', { allow: method });
    }
    try {
      if (pathname === '/healthz') return await health(env);
      if (pathname === '/v1/register') return await register(request, env, now);
      return await pushHandler(request, env, ctx, now);
    } catch (e) {
      log('error', 'internal', { path: pathname, err: String(e?.message ?? e) });
      return apiError(500, 'internal', 'Internal error');
    }
  },
};
