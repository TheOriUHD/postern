// APNs for the relay Worker: the ES256 provider token, the notification body and the mapping of Apple's answers,
// the same as relay/internal/apns (keep the two in step). Cloudflare's fetch reaches api.push.apple.com over HTTP/2.

export const PRODUCTION_URL = 'https://api.push.apple.com';
export const SANDBOX_URL = 'https://api.sandbox.push.apple.com';
export const MAX_PAYLOAD_BYTES = 4096;
export const DEFAULT_ALERT_TITLE = 'New mail';
export const SEALED_ALERT_BODY = 'Open Postern to view your mail.';

// Apple accepts a provider token for an hour and refuses new ones more often than every 20 minutes.
export const TOKEN_LIFETIME_MS = 40 * 60 * 1000;

const SEND_TIMEOUT_MS = 20_000;

export const ERR = Object.freeze({
  notConfigured: 'platform_not_configured',
  rateLimited: 'rate_limited',
  unavailable: 'provider_unavailable',
  invalid: 'invalid_message',
  invalidToken: 'invalid_token',
  tooLarge: 'payload_too_large',
  auth: 'provider_auth_failed',
  internal: 'internal',
});

const b64url = (bytes) => btoa(String.fromCharCode(...new Uint8Array(bytes))).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
const utf8 = (s) => new TextEncoder().encode(s);

/** Imports an APNs .p8 auth key (PEM, PKCS#8, P-256) for signing. */
export async function importKey(pem) {
  const body = String(pem)
    .replace(/-----(BEGIN|END) PRIVATE KEY-----/g, '')
    .replace(/\s+/g, '');
  if (!body) throw new Error('apns: the key is empty or not PEM');
  const der = Uint8Array.from(atob(body), (c) => c.charCodeAt(0));
  return crypto.subtle.importKey('pkcs8', der, { name: 'ECDSA', namedCurve: 'P-256' }, false, ['sign']);
}

/** An ES256 provider token: {"alg":"ES256","kid"} . {"iss","iat"}, signed (WebCrypto gives r||s as JWT wants it). */
export async function signToken(key, keyId, teamId, nowMs) {
  const signing = `${b64url(utf8(JSON.stringify({ alg: 'ES256', kid: keyId })))}.${b64url(utf8(JSON.stringify({ iss: teamId, iat: Math.floor(nowMs / 1000) })))}`;
  const sig = await crypto.subtle.sign({ name: 'ECDSA', hash: 'SHA-256' }, key, utf8(signing));
  return `${signing}.${b64url(sig)}`;
}

/** aps.sound for a payload's sound: '' (silent) for "none", a short bundled file name as is, else the default. */
export function apnsSound(s) {
  if (s === 'none') return '';
  return s && s.length <= 32 && /^[a-z0-9_.-]+\.(wav|caf|aiff)$/.test(s) ? s : 'default';
}

/**
 * The JSON body, apns-push-type and apns-priority for a message (relay/internal/apns BuildPayload):
 * "mail" is a visible alert with mutable-content (the notification service extension fetches the details from the
 * Hub; without a preview the title is "New mail"); "wake" is a background push, which Apple wants at priority 5;
 * "badge" sets the app icon's number and shows nothing.
 */
export function buildPayload(hubId, m) {
  const p = m.payload;
  let aps;
  let pushType;
  let priority;
  if (p.type === 'mail') {
    const alert = { title: p.title || DEFAULT_ALERT_TITLE };
    if (p.subtitle) alert.subtitle = p.subtitle;
    // Apple hands a push to the notification extension only for sure with a title and a body. A sealed preview has
    // no readable body, so a generic one stands in until the extension replaces it.
    const body = p.body || (p.sealed ? SEALED_ALERT_BODY : '');
    if (body) alert.body = body;
    aps = { alert };
    if (p.badge !== undefined && p.badge !== null) aps.badge = p.badge;
    const sound = apnsSound(p.sound);
    if (sound) aps.sound = sound;
    if (p.threadId) aps['thread-id'] = p.threadId;
    aps.category = 'mail'; // the app's Archive / Mark as Read buttons
    aps['mutable-content'] = 1;
    // Wakes the app briefly too, so it fetches the mail before anyone opens it.
    aps['content-available'] = 1;
    pushType = 'alert';
    priority = m.priority === 'normal' ? '5' : '10';
  } else if (p.type === 'badge') {
    // Only the icon's number: nothing is shown. The app is woken to clear notifications read elsewhere.
    aps = { badge: p.badge, 'content-available': 1 };
    pushType = 'alert';
    priority = '10';
  } else if (p.type === 'wake') {
    aps = { 'content-available': 1 };
    if (p.badge !== undefined && p.badge !== null) aps.badge = p.badge;
    pushType = 'background';
    priority = '5';
  } else {
    return { error: ERR.invalid };
  }
  const n = { aps, type: p.type };
  if (hubId) n.hubId = hubId;
  if (p.threadId) n.threadId = p.threadId;
  if (p.messageIdHeader) n.messageIdHeader = p.messageIdHeader;
  if (p.senderEmail) n.senderEmail = p.senderEmail;
  // Zero-access (docs/dev/ZERO-ACCESS.md): the preview sealed to the device; only its app can read it.
  if (p.sealed) n.sealed = p.sealed;
  if (p.reason) n.reason = p.reason;
  // For the app: Focus filters and the mailbox's sound, notification actions, summaries.
  if (p.mailboxId) n.mailboxId = p.mailboxId;
  if (p.messageId) n.messageId = p.messageId;
  if (p.sound) n.sound = p.sound;
  if (p.count) n.count = p.count;
  const body = JSON.stringify(n);
  if (utf8(body).length > MAX_PAYLOAD_BYTES) return { error: ERR.tooLarge };
  return { body, pushType, priority };
}

/** Maps an APNs error answer to an outcome, and whether one retry may help. */
export function classify(status, reason) {
  const out = { ok: false, unregistered: false, status, error: reason || `http_${status}` };
  if (status === 410 || reason === 'Unregistered' || reason === 'ExpiredToken') {
    out.unregistered = true;
  } else if (reason === 'BadDeviceToken') {
    // Malformed, or a token of the other APNs environment (a developer build against this production relay).
    out.unregistered = true;
  } else if (reason === 'ExpiredProviderToken' || reason === 'InvalidProviderToken') {
    return { out, retry: true };
  } else if (status === 429) {
    out.error = ERR.rateLimited;
  } else if (status >= 500) {
    out.error = ERR.unavailable;
    return { out, retry: true };
  } else if (status === 403 && !reason) {
    out.error = ERR.auth; // the relay's key, not the device's fault
  }
  return { out, retry: false };
}

/**
 * An APNs sender. tokens: { get(stale) → jwt } (shared provider token, see index.js). Retries once on a stale
 * provider token, on 5xx and on network errors, like relay/internal/apns.
 */
export function apnsSender({ base, topic, tokens, fetch: fetchImpl = fetch, now = Date.now, retryDelayMs = 500 }) {
  return async function send(hubId, m) {
    const built = buildPayload(hubId, m);
    if (built.error) return { ok: false, unregistered: false, error: built.error };
    let stale = '';
    let last;
    for (let attempt = 0; attempt < 2; attempt++) {
      if (attempt > 0) await new Promise((r) => setTimeout(r, retryDelayMs));
      let jwt;
      try {
        jwt = await tokens.get(stale);
      } catch {
        return { ok: false, unregistered: false, error: ERR.internal };
      }
      const headers = {
        authorization: `bearer ${jwt}`,
        'content-type': 'application/json',
        'apns-topic': topic,
        'apns-push-type': built.pushType,
        'apns-priority': built.priority,
        'apns-expiration': String(Math.floor(now() / 1000) + 24 * 3600),
      };
      if (m.collapseKey) headers['apns-collapse-id'] = m.collapseKey;
      let res;
      try {
        res = await fetchImpl(`${base}/3/device/${m.token}`, { method: 'POST', headers, body: built.body, signal: AbortSignal.timeout(SEND_TIMEOUT_MS) });
      } catch {
        last = { ok: false, unregistered: false, error: ERR.unavailable };
        stale = '';
        continue;
      }
      if (res.status === 200) {
        await res.body?.cancel?.();
        return { ok: true, unregistered: false, status: 200 };
      }
      let reason = '';
      try {
        reason = String((await res.json())?.reason ?? '');
      } catch {
        /* no JSON */
      }
      const { out, retry } = classify(res.status, reason);
      if (!retry) return out;
      last = out;
      stale = reason === 'ExpiredProviderToken' || reason === 'InvalidProviderToken' ? jwt : '';
    }
    return last;
  };
}
