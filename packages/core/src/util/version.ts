/**
 * Semantic versions (semver.org), as the Hub compares them (hub/internal/updates/semver.go).
 * Apps use them to tell when their Hub is older than they need: HubInfo.version.
 */

interface Parsed {
  core: [number, number, number];
  pre: string[];
}

function parse(v: string): Parsed | null {
  const m = /^v?(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z.-]*)?$/.exec(v.trim());
  if (!m) return null;
  return { core: [Number(m[1]), Number(m[2]), Number(m[3])], pre: m[4] ? m[4].split(".") : [] };
}

/** Whether `v` is a semantic version ("0.9.0", "0.9.1-beta.2"); a Hub built from source reports "dev". */
export function isVersion(v: string): boolean {
  return parse(v) !== null;
}

/** -1, 0 or 1 by semver precedence; null when either isn't a version. */
export function compareVersions(a: string, b: string): -1 | 0 | 1 | null {
  const x = parse(a);
  const y = parse(b);
  if (!x || !y) return null;
  for (let i = 0; i < 3; i++) if (x.core[i] !== y.core[i]) return x.core[i]! < y.core[i]! ? -1 : 1;
  if (!x.pre.length || !y.pre.length) return x.pre.length === y.pre.length ? 0 : x.pre.length ? -1 : 1;
  for (let i = 0; i < Math.min(x.pre.length, y.pre.length); i++) {
    const p = x.pre[i]!;
    const q = y.pre[i]!;
    const pn = /^\d+$/.test(p);
    const qn = /^\d+$/.test(q);
    if (pn && qn) {
      if (Number(p) !== Number(q)) return Number(p) < Number(q) ? -1 : 1;
    } else if (pn !== qn) return pn ? -1 : 1;
    else if (p !== q) return p < q ? -1 : 1;
  }
  return x.pre.length === y.pre.length ? 0 : x.pre.length < y.pre.length ? -1 : 1;
}

/**
 * Whether a Hub running `hubVersion` is older than `needed`. A version that doesn't parse (a Hub
 * built from source: "dev") is never called old: the app can't know, and the Hub's owner can.
 */
export function hubIsOlderThan(hubVersion: string | undefined, needed: string): boolean {
  return compareVersions(hubVersion ?? "", needed) === -1;
}
