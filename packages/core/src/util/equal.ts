/**
 * Structural helpers for JSON-like values (primitives, arrays, plain objects) — the shape of
 * everything the Hub sends. Used to keep object identities stable across refetches so UI rows
 * that did not change do not re-render.
 */

function isPlain(v: unknown): v is Record<string, unknown> {
  if (v === null || typeof v !== "object") return false;
  const p = Object.getPrototypeOf(v) as unknown;
  return p === Object.prototype || p === null;
}

/** Deep structural equality. A key holding `undefined` equals a missing key. */
export function deepEqual(a: unknown, b: unknown): boolean {
  if (Object.is(a, b)) return true;
  if (typeof a !== "object" || typeof b !== "object" || a === null || b === null) return false;
  if (Array.isArray(a)) {
    if (!Array.isArray(b) || a.length !== b.length) return false;
    for (let i = 0; i < a.length; i++) if (!deepEqual(a[i], b[i])) return false;
    return true;
  }
  if (Array.isArray(b) || !isPlain(a) || !isPlain(b)) return false;
  let n = 0;
  for (const k of Object.keys(a)) {
    if (a[k] === undefined) continue;
    n++;
    if (!deepEqual(a[k], b[k])) return false;
  }
  for (const k of Object.keys(b)) if (b[k] !== undefined) n--;
  return n === 0;
}

/** One level deep: arrays element by element, plain objects key by key (Object.is). */
export function shallowEqual(a: unknown, b: unknown): boolean {
  if (Object.is(a, b)) return true;
  if (typeof a !== "object" || typeof b !== "object" || a === null || b === null) return false;
  if (Array.isArray(a)) {
    if (!Array.isArray(b) || a.length !== b.length) return false;
    for (let i = 0; i < a.length; i++) if (!Object.is(a[i], b[i])) return false;
    return true;
  }
  if (Array.isArray(b) || !isPlain(a) || !isPlain(b)) return false;
  const ka = Object.keys(a);
  if (ka.length !== Object.keys(b).length) return false;
  for (const k of ka) if (!Object.is(a[k], b[k]) || !(k in b)) return false;
  return true;
}

/**
 * Structural sharing. Returns `prev` itself when `next` is deeply equal to it; otherwise a value
 * equal to `next` in which every unchanged nested array/object is the instance from `prev`.
 * Neither argument is mutated.
 */
export function shareStructure<T>(prev: T | undefined, next: T): T {
  if (prev === undefined || Object.is(prev, next)) return next;
  if (typeof prev !== "object" || typeof next !== "object" || prev === null || next === null) return next;
  if (Array.isArray(next)) {
    if (!Array.isArray(prev)) return next;
    let same = prev.length === next.length;
    let out: unknown[] | undefined;
    for (let i = 0; i < next.length; i++) {
      const n = next[i] as unknown;
      const s = i < prev.length ? shareStructure(prev[i] as unknown, n) : n;
      if (s !== n) {
        out ??= next.slice();
        out[i] = s;
      }
      if (same && s !== prev[i]) same = false;
    }
    return same ? prev : ((out ?? next) as T);
  }
  if (Array.isArray(prev) || !isPlain(prev) || !isPlain(next)) return next;
  let same = true;
  let out: Record<string, unknown> | undefined;
  let count = 0;
  for (const k of Object.keys(next)) {
    const n = next[k];
    if (n === undefined) continue;
    count++;
    const p = prev[k];
    const s = p === undefined ? n : shareStructure(p, n);
    if (s !== n) {
      out ??= { ...next };
      out[k] = s;
    }
    if (same && s !== p) same = false;
  }
  if (same) {
    let prevCount = 0;
    for (const k of Object.keys(prev)) if (prev[k] !== undefined) prevCount++;
    if (prevCount !== count) same = false;
  }
  return same ? prev : ((out ?? next) as T);
}
