/** Client-generated ids (UUID v4). Uses crypto.randomUUID when present (browsers, Node, Hermes with polyfill). */
export function uuid(): string {
  const c = (globalThis as { crypto?: Crypto }).crypto;
  if (c && typeof c.randomUUID === "function") return c.randomUUID();
  const bytes = new Uint8Array(16);
  if (c && typeof c.getRandomValues === "function") c.getRandomValues(bytes);
  else for (let i = 0; i < 16; i++) bytes[i] = Math.floor(Math.random() * 256);
  bytes[6] = (bytes[6]! & 0x0f) | 0x40;
  bytes[8] = (bytes[8]! & 0x3f) | 0x80;
  const hex = [...bytes].map((b) => b.toString(16).padStart(2, "0")).join("");
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}

function randomBytes(n: number): Uint8Array {
  const bytes = new Uint8Array(n);
  const c = (globalThis as { crypto?: Crypto }).crypto;
  if (c && typeof c.getRandomValues === "function") c.getRandomValues(bytes);
  else for (let i = 0; i < n; i++) bytes[i] = Math.floor(Math.random() * 256);
  return bytes;
}

/** Crockford base32, lowercase (the Hub's ULIDs are lowercased). */
const B32 = "0123456789abcdefghjkmnpqrstvwxyz";
let ulidLastTime = -1;
let ulidLastRandom: number[] = [];

/**
 * Lowercase ULID (26 chars: 10 time + 16 random), monotonic within the same millisecond —
 * the same shape as the Hub's `ids.New` (hub/internal/ids).
 */
export function ulid(now: number = Date.now()): string {
  let time = Math.max(0, Math.floor(now));
  let random: number[];
  if (time <= ulidLastTime && ulidLastRandom.length === 16) {
    // Same (or an earlier) millisecond: increment the previous randomness so ids stay sortable.
    time = ulidLastTime;
    random = [...ulidLastRandom];
    let i = 15;
    while (i >= 0 && random[i] === 31) random[i--] = 0;
    if (i >= 0) random[i] = random[i]! + 1;
  } else {
    const bytes = randomBytes(16);
    random = [...bytes].map((b) => b & 31);
  }
  ulidLastTime = time;
  ulidLastRandom = random;
  let t = "";
  for (let i = 0; i < 10; i++) {
    t = B32[time % 32]! + t;
    time = Math.floor(time / 32);
  }
  return t + random.map((v) => B32[v]).join("");
}

/**
 * Type prefixes of Hub-created entities (hub/internal/ids). Creates send a client-generated
 * `id` with these (offline-first, DIRECT-MODE.md §11.1) so a retried create is idempotent.
 */
export const ID_PREFIX = {
  identity: "idn",
  signature: "sig",
  space: "spc",
  tag: "tag",
  rule: "rul",
  split: "spl",
  template: "tpl",
  draft: "drf",
} as const;
export type IdKind = keyof typeof ID_PREFIX;

/** A new prefixed id in the Hub's format, e.g. newId("tag") → "tag_01jc3k5h2v8e9q1w2x3y4z5a6b". */
export function newId(kind: IdKind | (string & {})): string {
  const prefix = (ID_PREFIX as Record<string, string>)[kind] ?? kind;
  return `${prefix}_${ulid()}`;
}

/** Stable JSON stringify (sorted keys) — used for cache keys. */
export function stableKey(value: unknown): string {
  if (value === null || typeof value !== "object") return JSON.stringify(value) ?? "undefined";
  if (Array.isArray(value)) return `[${value.map(stableKey).join(",")}]`;
  const obj = value as Record<string, unknown>;
  const keys = Object.keys(obj)
    .filter((k) => obj[k] !== undefined && obj[k] !== "")
    .sort();
  return `{${keys.map((k) => `${JSON.stringify(k)}:${stableKey(obj[k])}`).join(",")}}`;
}

export function sleep(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const t = setTimeout(resolve, ms);
    signal?.addEventListener("abort", () => {
      clearTimeout(t);
      reject(new Error("aborted"));
    });
  });
}
