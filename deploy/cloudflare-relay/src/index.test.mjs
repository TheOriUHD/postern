// Tests for the relay Worker: node --test deploy/cloudflare-relay/src/*.test.mjs
// D1 is node:sqlite with the real migration; Workers Rate Limiting is a counter; APNs is a fake that checks the
// provider token with the public half of a key made here (never a real key, never a real Apple request).
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { DatabaseSync } from 'node:sqlite';
import { test } from 'node:test';
import worker from './index.js';
import { normalize, resetCaches } from './relay.js';
import { buildPayload, classify } from './apns.js';

const MIGRATION = readFileSync(new URL('../migrations/0001_init.sql', import.meta.url), 'utf8');

function d1() {
  const db = new DatabaseSync(':memory:');
  db.exec(MIGRATION);
  const stmt = (sql, args = []) => ({
    bind: (...a) => stmt(sql, a),
    first: async () => db.prepare(sql).get(...args) ?? null,
    run: async () => {
      db.prepare(sql).run(...args);
      return { success: true };
    },
    all: async () => ({ results: db.prepare(sql).all(...args) }),
  });
  return { prepare: (sql) => stmt(sql), raw: db };
}

function limiter(limit) {
  const used = new Map();
  return {
    used,
    async limit({ key }) {
      const n = (used.get(key) ?? 0) + 1;
      used.set(key, n);
      return { success: n <= limit };
    },
  };
}

async function keyPair() {
  const kp = await crypto.subtle.generateKey({ name: 'ECDSA', namedCurve: 'P-256' }, true, ['sign', 'verify']);
  const der = Buffer.from(await crypto.subtle.exportKey('pkcs8', kp.privateKey)).toString('base64');
  const pem = `-----BEGIN PRIVATE KEY-----\n${der.match(/.{1,64}/g).join('\n')}\n-----END PRIVATE KEY-----\n`;
  return { pem, publicKey: kp.publicKey };
}

async function verifyJWT(publicKey, jwt) {
  const [h, c, s] = jwt.split('.');
  const dec = (x) => Buffer.from(x.replace(/-/g, '+').replace(/_/g, '/'), 'base64');
  const ok = await crypto.subtle.verify({ name: 'ECDSA', hash: 'SHA-256' }, publicKey, dec(s), new TextEncoder().encode(`${h}.${c}`));
  return { ok, header: JSON.parse(dec(h)), claims: JSON.parse(dec(c)) };
}

/** A fake APNs: answers per token from `answers` (default 200) and records every request. */
function fakeApple(answers = {}) {
  const calls = [];
  const fn = async (url, init) => {
    const token = url.split('/3/device/')[1];
    calls.push({ url, headers: init.headers, body: JSON.parse(init.body), token });
    const a = typeof answers[token] === 'function' ? answers[token](calls.length) : answers[token];
    if (a === 'network') throw new TypeError('network down');
    if (!a) return new Response(null, { status: 200 });
    return new Response(JSON.stringify({ reason: a.reason }), { status: a.status });
  };
  fn.calls = calls;
  return fn;
}

const TOKEN_A = 'a'.repeat(64);
const TOKEN_B = 'b'.repeat(64);

async function setup({ apple = fakeApple(), pushLimit = 120, env: extra = {} } = {}) {
  resetCaches();
  const { pem, publicKey } = await keyPair();
  let clock = Date.parse('2026-12-07T10:00:00Z');
  const waits = [];
  const env = {
    DB: d1(),
    PUSH_LIMIT: limiter(pushLimit),
    APNS_KEY: pem,
    APNS_KEY_ID: 'KEYID12345',
    APNS_TEAM_ID: 'TEAM123456',
    APNS_TOPIC: 'app.postern',
    APNS_SANDBOX: 'false',
    VERSION: 'test',
    __fetch: apple,
    __now: () => clock,
    __retryDelayMs: 1,
    ...extra,
  };
  const ctx = { waitUntil: (p) => waits.push(p) };
  const call = async (method, path, { body, secret, ip = '203.0.113.7', headers = {} } = {}) => {
    const h = new Headers(headers);
    if (body !== undefined && !h.has('content-type')) h.set('content-type', 'application/json');
    if (secret) h.set('authorization', `Bearer ${secret}`);
    h.set('cf-connecting-ip', ip);
    const res = await worker.fetch(new Request(`https://postern-relay.example${path}`, { method, headers: h, body: body === undefined ? undefined : typeof body === 'string' ? body : JSON.stringify(body) }), env, ctx);
    await Promise.all(waits.splice(0));
    const text = await res.text();
    return { status: res.status, headers: res.headers, json: text ? JSON.parse(text) : null };
  };
  const register = async (ip) => {
    const r = await call('POST', '/v1/register', { body: { hubName: 'Smith Family Mail', version: '0.9.3' }, ip });
    assert.equal(r.status, 200, JSON.stringify(r.json));
    return r.json;
  };
  return { env, apple, call, register, publicKey, tick: (ms) => (clock += ms), now: () => clock };
}

const mail = (token, extra = {}) => ({ platform: 'ios', token, payload: { type: 'mail', title: 'Priya Raman', subtitle: 'Lunch on Friday?', body: 'Shall we try…', threadId: 't1', ...extra }, collapseKey: 'c1', priority: 'high' });

test('healthz reports the database and APNs', async () => {
  const { call } = await setup();
  const r = await call('GET', '/healthz');
  assert.equal(r.status, 200);
  assert.deepEqual(r.json, { ok: true, apns: true, fcm: false, version: 'test' });
});

test('register returns an id and a secret and stores only the hash', async () => {
  const { register, env } = await setup();
  const { hubId, hubSecret } = await register();
  assert.match(hubId, /^hub_[a-z2-7]{26}$/);
  assert.ok(hubSecret.length >= 40);
  const row = env.DB.raw.prepare('SELECT * FROM hubs WHERE id = ?').get(hubId);
  assert.equal(row.name, 'Smith Family Mail');
  assert.equal(row.version, '0.9.3');
  assert.notEqual(row.secret_hash, hubSecret);
  assert.match(row.secret_hash, /^[0-9a-f]{64}$/);
  const callers = env.DB.raw.prepare('SELECT caller FROM register_log').all();
  assert.ok(callers.every((c) => !c.caller.includes('203.0.113.7')), 'addresses are stored hashed');
});

test('registration is limited per caller and frees up after an hour', async () => {
  const { call, register, tick } = await setup({ env: { RELAY_MAX_REGISTER_PER_HOUR: '2' } });
  await register('198.51.100.1');
  tick(10 * 60 * 1000);
  await register('198.51.100.1');
  const third = await call('POST', '/v1/register', { body: { hubName: 'x' }, ip: '198.51.100.1' });
  assert.equal(third.status, 429);
  assert.equal(third.json.error.code, 'rate_limited');
  assert.equal(third.headers.get('retry-after'), String(50 * 60));
  await register('198.51.100.2'); // another caller is not affected
  tick(50 * 60 * 1000 + 1);
  await register('198.51.100.1'); // the first one has aged out
});

test('registration can be closed', async () => {
  const { call } = await setup({ env: { RELAY_REGISTRATION: 'closed' } });
  const r = await call('POST', '/v1/register', { body: { hubName: 'x' } });
  assert.equal(r.status, 403);
  assert.equal(r.json.error.code, 'forbidden');
});

test('push needs the Hub and its secret', async () => {
  const { call, register } = await setup();
  const { hubId, hubSecret } = await register();
  const body = { hubId, messages: [mail(TOKEN_A)] };
  assert.equal((await call('POST', '/v1/push', { body })).status, 401);
  assert.equal((await call('POST', '/v1/push', { body, secret: 'wrong' })).status, 401);
  assert.equal((await call('POST', '/v1/push', { body: { hubId: 'hub_nope', messages: [] }, secret: hubSecret })).status, 401);
  assert.equal((await call('POST', '/v1/push', { body: { messages: [] }, secret: hubSecret })).json.error.message, 'hubId is required');
  assert.equal((await call('POST', '/v1/push', { body: '{', secret: hubSecret })).status, 400);
  assert.equal((await call('POST', '/v1/push', { body: { hubId, messages: 'x' }, secret: hubSecret })).status, 400);
  assert.deepEqual((await call('POST', '/v1/push', { body: { hubId, messages: [] }, secret: hubSecret })).json, { results: [] });
});

test('a disabled Hub is refused', async () => {
  const { call, register, env } = await setup();
  const { hubId, hubSecret } = await register();
  env.DB.raw.prepare('UPDATE hubs SET disabled = 1 WHERE id = ?').run(hubId);
  const r = await call('POST', '/v1/push', { body: { hubId, messages: [mail(TOKEN_A)] }, secret: hubSecret });
  assert.equal(r.status, 403);
});

test('push sends to APNs with a valid provider token, the right headers and payload', async () => {
  const { call, register, apple, publicKey, env, now } = await setup();
  const { hubId, hubSecret } = await register();
  const r = await call('POST', '/v1/push', { body: { hubId, messages: [mail(TOKEN_A, { badge: 3, senderEmail: 'priya@example.test', messageIdHeader: '<m1@example.test>' })] }, secret: hubSecret });
  assert.equal(r.status, 200);
  assert.deepEqual(r.json, { results: [{ token: TOKEN_A, ok: true, unregistered: false }] });
  assert.equal(apple.calls.length, 1);
  const c = apple.calls[0];
  assert.equal(c.url, `https://api.push.apple.com/3/device/${TOKEN_A}`);
  assert.equal(c.headers['apns-topic'], 'app.postern');
  assert.equal(c.headers['apns-push-type'], 'alert');
  assert.equal(c.headers['apns-priority'], '10');
  assert.equal(c.headers['apns-collapse-id'], 'c1');
  assert.equal(c.headers['apns-expiration'], String(Math.floor(now() / 1000) + 86400));
  const v = await verifyJWT(publicKey, c.headers.authorization.replace(/^bearer /, ''));
  assert.ok(v.ok, 'the provider token verifies');
  assert.deepEqual(v.header, { alg: 'ES256', kid: 'KEYID12345' });
  assert.deepEqual(v.claims, { iss: 'TEAM123456', iat: Math.floor(now() / 1000) });
  assert.deepEqual(c.body, {
    aps: { alert: { title: 'Priya Raman', subtitle: 'Lunch on Friday?', body: 'Shall we try…' }, badge: 3, sound: 'default', 'thread-id': 't1', category: 'mail', 'mutable-content': 1, 'content-available': 1 },
    type: 'mail',
    hubId,
    threadId: 't1',
    messageIdHeader: '<m1@example.test>',
    senderEmail: 'priya@example.test',
  });
  const row = env.DB.raw.prepare('SELECT pushes, last_push_at FROM hubs WHERE id = ?').get(hubId);
  assert.equal(row.pushes, 1);
  assert.equal(row.last_push_at, new Date(now()).toISOString());
});

test('a mail push without a preview says "New mail"; a wake push is a background push', async () => {
  const { call, register, apple } = await setup();
  const { hubId, hubSecret } = await register();
  await call('POST', '/v1/push', { body: { hubId, messages: [{ platform: 'ios', token: TOKEN_A, payload: { type: 'mail' }, priority: 'normal' }, { platform: 'ios', token: TOKEN_B, payload: { type: 'wake' } }] }, secret: hubSecret });
  const byToken = Object.fromEntries(apple.calls.map((c) => [c.token, c]));
  assert.deepEqual(byToken[TOKEN_A].body.aps.alert, { title: 'New mail' });
  assert.equal(byToken[TOKEN_A].headers['apns-priority'], '5');
  assert.deepEqual(byToken[TOKEN_B].body, { aps: { 'content-available': 1 }, type: 'wake', hubId });
  assert.equal(byToken[TOKEN_B].headers['apns-push-type'], 'background');
  assert.equal(byToken[TOKEN_B].headers['apns-priority'], '5');
});

test('a badge push carries only the number', async () => {
  const { call, register, apple } = await setup();
  const { hubId, hubSecret } = await register();
  await call('POST', '/v1/push', { body: { hubId, messages: [{ platform: 'ios', token: TOKEN_A, payload: { type: 'badge', badge: 4977 } }] }, secret: hubSecret });
  assert.deepEqual(apple.calls[0].body, { aps: { badge: 4977, 'content-available': 1 }, type: 'badge', hubId });
  assert.equal(apple.calls[0].headers['apns-push-type'], 'alert');
});

test('the sandbox switch and the host override', async () => {
  const s = await setup({ env: { APNS_SANDBOX: 'true' } });
  const a = await s.register();
  await s.call('POST', '/v1/push', { body: { hubId: a.hubId, messages: [mail(TOKEN_A)] }, secret: a.hubSecret });
  assert.ok(s.apple.calls[0].url.startsWith('https://api.sandbox.push.apple.com/3/device/'));
});

test('invalid messages are answered per message, and dead tokens say unregistered', async () => {
  const { call, register, apple } = await setup();
  const { hubId, hubSecret } = await register();
  const r = await call('POST', '/v1/push', {
    body: {
      hubId,
      messages: [
        { platform: 'ios', token: 'zz', payload: { type: 'mail' } },
        { platform: 'pager', token: TOKEN_A, payload: { type: 'mail' } },
        { platform: 'ios', token: TOKEN_A, payload: { type: 'poke' } },
        { platform: 'ios', token: TOKEN_A, payload: { type: 'mail' }, priority: 'urgent' },
        { platform: 'ios', token: TOKEN_A, payload: { type: 'mail', badge: -1 } },
        { platform: 'ios', token: TOKEN_A, payload: { type: 'mail' }, collapseKey: 'x'.repeat(65) },
        { platform: 'android', token: 'fcm-token-1234567890', payload: { type: 'mail' } },
      ],
    },
    secret: hubSecret,
  });
  assert.deepEqual(
    r.json.results.map((x) => [x.error, x.unregistered]),
    [
      ['invalid_token', true],
      ['invalid_message', false],
      ['invalid_message', false],
      ['invalid_message', false],
      ['invalid_message', false],
      ['invalid_message', false],
      ['platform_not_configured', false],
    ],
  );
  assert.equal(apple.calls.length, 0);
});

test('Apple answers map to results like the Go relay', async () => {
  const tokens = { gone: 'c'.repeat(64), bad: 'd'.repeat(64), busy: 'e'.repeat(64), down: 'f'.repeat(64), net: '1'.repeat(64) };
  const apple = fakeApple({
    [tokens.gone]: { status: 410, reason: 'Unregistered' },
    [tokens.bad]: { status: 400, reason: 'BadDeviceToken' },
    [tokens.busy]: { status: 429, reason: 'TooManyRequests' },
    [tokens.down]: { status: 503, reason: 'ServiceUnavailable' },
    [tokens.net]: 'network',
  });
  const { call, register } = await setup({ apple });
  const { hubId, hubSecret } = await register();
  const r = await call('POST', '/v1/push', { body: { hubId, messages: Object.values(tokens).map((t) => mail(t)) }, secret: hubSecret });
  assert.deepEqual(
    r.json.results.map((x) => [x.ok, x.error, x.unregistered]),
    [
      [false, 'Unregistered', true],
      [false, 'BadDeviceToken', true],
      [false, 'rate_limited', false],
      [false, 'provider_unavailable', false],
      [false, 'provider_unavailable', false],
    ],
  );
  // 5xx and network errors are tried twice, the rest once.
  const count = (t) => apple.calls.filter((c) => c.token === t).length;
  assert.deepEqual([count(tokens.gone), count(tokens.bad), count(tokens.busy), count(tokens.down), count(tokens.net)], [1, 1, 1, 2, 2]);
});

test('the provider token is shared through D1, kept for 40 minutes and replaced when Apple calls it expired', async () => {
  let first = true;
  const apple = fakeApple({ [TOKEN_B]: () => (first ? ((first = false), { status: 403, reason: 'ExpiredProviderToken' }) : undefined) });
  const { call, register, tick, env, publicKey } = await setup({ apple });
  const { hubId, hubSecret } = await register();
  await call('POST', '/v1/push', { body: { hubId, messages: [mail(TOKEN_A)] }, secret: hubSecret });
  const t1 = apple.calls[0].headers.authorization;
  const stored = env.DB.raw.prepare('SELECT jwt FROM provider_token WHERE id = 1').get();
  assert.equal(`bearer ${stored.jwt}`, t1);

  tick(39 * 60 * 1000);
  resetCaches(); // another Worker instance: it reads the token from D1
  await call('POST', '/v1/push', { body: { hubId, messages: [mail(TOKEN_A)] }, secret: hubSecret });
  assert.equal(apple.calls[1].headers.authorization, t1);

  tick(2 * 60 * 1000); // 41 minutes: a new one
  await call('POST', '/v1/push', { body: { hubId, messages: [mail(TOKEN_A)] }, secret: hubSecret });
  const t2 = apple.calls[2].headers.authorization;
  assert.notEqual(t2, t1);

  tick(1000); // Apple says expired: one new token, then it goes through
  const r = await call('POST', '/v1/push', { body: { hubId, messages: [mail(TOKEN_B)] }, secret: hubSecret });
  assert.equal(r.json.results[0].ok, true);
  const [rejected, retried] = apple.calls.slice(3).map((c) => c.headers.authorization);
  assert.equal(rejected, t2);
  assert.notEqual(retried, t2);
  assert.ok((await verifyJWT(publicKey, retried.replace(/^bearer /, ''))).ok);
});

test('pushes per Hub per minute: the rest of a request is rate limited, a request with none left gets 429', async () => {
  const { call, register } = await setup({ pushLimit: 2 });
  const { hubId, hubSecret } = await register();
  const r = await call('POST', '/v1/push', { body: { hubId, messages: [mail(TOKEN_A), mail(TOKEN_B), mail('c'.repeat(64))] }, secret: hubSecret });
  assert.deepEqual(r.json.results.map((x) => x.ok || x.error), [true, true, 'rate_limited']);
  const again = await call('POST', '/v1/push', { body: { hubId, messages: [mail(TOKEN_A)] }, secret: hubSecret });
  assert.equal(again.status, 429);
  assert.equal(again.headers.get('retry-after'), '60');
});

test('limits on size and count', async () => {
  const { call, register } = await setup();
  const { hubId, hubSecret } = await register();
  const many = await call('POST', '/v1/push', { body: { hubId, messages: Array.from({ length: 101 }, () => mail(TOKEN_A)) }, secret: hubSecret });
  assert.equal(many.status, 400);
  const big = await call('POST', '/v1/push', { body: JSON.stringify({ hubId, pad: 'x'.repeat(1 << 20) }), secret: hubSecret });
  assert.equal(big.status, 413);
  const type = await call('POST', '/v1/register', { body: 'hubName=x', headers: { 'content-type': 'text/plain' } });
  assert.equal(type.status, 415);
});

test('titles and bodies are cut, not refused; payloads over 4 KB are refused', () => {
  const m = mail(TOKEN_A, { title: 'é'.repeat(300), body: 'b'.repeat(2000) });
  assert.equal(normalize(m).code, '');
  assert.equal(Array.from(m.payload.title).length, 256);
  assert.ok(m.payload.title.endsWith('…'));
  assert.equal(m.payload.body.length, 1024);
  const huge = mail(TOKEN_A, { subtitle: 's'.repeat(5000) });
  assert.equal(normalize(huge).code, 'payload_too_large');
});

test('unknown paths and wrong methods', async () => {
  const { call } = await setup();
  assert.equal((await call('GET', '/v1/push')).status, 405);
  assert.equal((await call('GET', '/nope')).status, 404);
});

test('nothing about tokens or payloads reaches the logs', async () => {
  const lines = [];
  const orig = { log: console.log, warn: console.warn, error: console.error };
  console.log = console.warn = console.error = (s) => lines.push(String(s));
  try {
    const { call, register } = await setup({ apple: fakeApple({ [TOKEN_B]: { status: 400, reason: 'BadDeviceToken' } }) });
    const { hubId, hubSecret } = await register();
    await call('POST', '/v1/push', { body: { hubId, messages: [mail(TOKEN_A), mail(TOKEN_B)] }, secret: hubSecret });
    const all = lines.join('\n');
    for (const s of [TOKEN_A, TOKEN_B, hubSecret, 'Priya Raman', 'Lunch on Friday', '203.0.113.7']) assert.ok(!all.includes(s), `log has ${s}`);
    assert.ok(all.includes(hubId));
  } finally {
    Object.assign(console, orig);
  }
});

test('payload and classify match the Go relay for edge cases', () => {
  assert.deepEqual(buildPayload('hub_x', { payload: { type: 'other' } }), { error: 'invalid_message' });
  assert.deepEqual(classify(403, '').out.error, 'provider_auth_failed');
  assert.equal(classify(403, 'InvalidProviderToken').retry, true);
  assert.equal(classify(500, '').out.error, 'provider_unavailable');
  assert.equal(classify(400, 'PayloadEmpty').out.error, 'PayloadEmpty');
});

test('a sealed preview and a wake reason reach the device unchanged', async () => {
  const { call, register, apple } = await setup();
  const { hubId, hubSecret } = await register();
  const sealed = 'AQ' + 'x'.repeat(300);
  await call('POST', '/v1/push', {
    body: { hubId, messages: [mail(TOKEN_A, { title: 'New mail', subtitle: undefined, body: undefined, sealed }), { platform: 'ios', token: TOKEN_B, payload: { type: 'wake', reason: 'unlock' } }] },
    secret: hubSecret,
  });
  assert.equal(apple.calls.length, 2);
  const byToken = Object.fromEntries(apple.calls.map((c) => [c.url.split('/').pop(), c.body]));
  assert.equal(byToken[TOKEN_A].sealed, sealed);
  assert.deepEqual(byToken[TOKEN_A].aps.alert, { title: 'New mail', body: 'Open Postern to view your mail.' });
  assert.equal(byToken[TOKEN_B].reason, 'unlock');
});

test('the mailbox, message, sound and summary count reach the device', () => {
  const build = (extra) => JSON.parse(buildPayload('hub_x', { payload: { type: 'mail', ...extra } }).body);
  const n = build({ mailboxId: 'mbx_1', messageId: 'msg_1', sound: 'chime.wav', count: 12 });
  assert.deepEqual([n.mailboxId, n.messageId, n.sound, n.count, n.aps.sound], ['mbx_1', 'msg_1', 'chime.wav', 12, 'chime.wav']);
  assert.equal('sound' in build({ sound: 'none' }).aps, false);
  assert.equal(build({ sound: '../x.wav' }).aps.sound, 'default');
  assert.equal(build({}).aps.sound, 'default');
});
