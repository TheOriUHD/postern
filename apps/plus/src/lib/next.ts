/**
 * Where to go after signing in: `?next=` from the URL. Only paths on this origin, never another
 * site ("//evil.example", "https://…", "/\\evil").
 */
export function safeNext(next: string | null | undefined, fallback = "/"): string {
  if (!next) return fallback;
  if (!next.startsWith("/") || next.startsWith("//") || next.startsWith("/\\")) return fallback;
  for (let i = 0; i < next.length; i++) if (next.charCodeAt(i) < 0x20) return fallback;
  try {
    const u = new URL(next, "https://portal.invalid");
    if (u.origin !== "https://portal.invalid") return fallback;
    const out = u.pathname + u.search + u.hash;
    // The parser resolves dot segments ("/.//evil.example"), so check what comes out as well.
    if (out.startsWith("//") || out.startsWith("/\\")) return fallback;
    return out;
  } catch {
    return fallback;
  }
}

/** Paths the service answers itself (OIDC, API): leave the single-page app to reach them. */
export function isServerPath(path: string): boolean {
  return /^\/(oauth|api|\.well-known|webhooks|webmail)(\/|$|\?)/.test(path);
}

/** Adds ?next= to a portal path when there is somewhere to come back to. */
export function withNext(path: string, next: string | null | undefined): string {
  const n = safeNext(next, "");
  if (!n || n === "/") return path;
  return `${path}${path.includes("?") ? "&" : "?"}next=${encodeURIComponent(n)}`;
}

/** A redirect target from the service (the checkout's returnUrl): a path on this origin only. */
export function returnPath(url: string | null | undefined, origin: string, fallback: string): string {
  if (!url) return fallback;
  try {
    const u = new URL(url, origin);
    if (u.origin !== origin) return fallback;
    return safeNext(u.pathname + u.search + u.hash, fallback);
  } catch {
    return fallback;
  }
}
