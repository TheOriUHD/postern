/**
 * Where a link really goes. The Hub marks every http(s) link in a message with `data-host` (the
 * real host, punycode kept) and `data-mismatch` (the domain the link text shows, when that
 * differs from where it goes). These helpers are the client's fallback for bodies without the
 * marks, and split a host so the part that decides who owns it can be shown bold.
 */

/** Second-level labels under which domains are registered (example.co.uk, example.com.au). */
const SECOND_LEVEL = new Set(["co", "com", "org", "net", "ac", "gov", "edu", "ne", "or", "gv", "go", "gob", "nic", "mil", "ltd", "plc", "nom", "sch", "info", "biz"]);

/** Suffixes with their own registrations that are not two-letter country codes. */
const MULTI_SUFFIXES = new Set(["github.io", "gitlab.io", "pages.dev", "workers.dev", "netlify.app", "vercel.app", "herokuapp.com", "blogspot.com", "azurewebsites.net", "cloudfront.net", "appspot.com", "firebaseapp.com", "web.app", "s3.amazonaws.com"]);

function isIp(host: string): boolean {
  return /^\d{1,3}(\.\d{1,3}){3}$/.test(host) || host.startsWith("[");
}

/**
 * The host of an http(s) address as the Hub reports it: lower case, ASCII (an IDN becomes
 * `xn--…`, so a lookalike shows as what it is), the port only when it is not the default.
 * null for anything that is not an http(s) URL.
 */
export function linkHost(href: string): string | null {
  const s = href.trim();
  if (!/^https?:\/\//i.test(s)) return null;
  try {
    const u = new URL(s);
    if (u.protocol !== "http:" && u.protocol !== "https:") return null;
    // URL already gives the punycode form of an internationalised name.
    return u.host.toLowerCase() || null;
  } catch {
    return null;
  }
}

/**
 * The registrable domain of a host ("mail.google.co.uk" → "google.co.uk"): a close approximation
 * of the public suffix list (the Hub uses the full list). An IP address is its own domain.
 */
export function registrableDomain(host: string): string {
  const h = host.toLowerCase().replace(/:\d+$/, "").replace(/\.$/, "");
  if (!h || isIp(h)) return h;
  const labels = h.split(".").filter(Boolean);
  if (labels.length <= 2) return labels.join(".");
  for (const suffix of MULTI_SUFFIXES) {
    if (h.endsWith(`.${suffix}`)) {
      const n = suffix.split(".").length + 1;
      return labels.slice(-n).join(".");
    }
  }
  const tld = labels[labels.length - 1]!;
  const sld = labels[labels.length - 2]!;
  const n = tld.length === 2 && SECOND_LEVEL.has(sld) ? 3 : 2;
  return labels.slice(-n).join(".");
}

/**
 * A host split for display: everything before the registrable domain, the registrable domain
 * (shown bold), and the port. "login.paypal.com.evil.de" → ["login.paypal.com.", "evil.de", ""].
 */
export function hostParts(host: string): { sub: string; domain: string; port: string } {
  const m = /^(.*?)(:\d+)?$/.exec(host) ?? [host, host, ""];
  const name = m[1] ?? host;
  const port = m[2] ?? "";
  const domain = registrableDomain(name);
  const sub = name.length > domain.length ? name.slice(0, name.length - domain.length) : "";
  return { sub, domain, port };
}

/**
 * The domain a link's visible text shows, when the text itself looks like an address
 * ("paypal.com", "https://bank.de/login", "www.x.de"); null for ordinary words.
 */
export function shownDomain(text: string): string | null {
  const s = text.trim().replace(/^[<(\["']+|[>)\]"'.,;:!?]+$/g, "");
  if (!s || /\s/.test(s) || s.includes("@")) return null;
  const withScheme = /^[a-z][a-z0-9+.-]*:\/\//i.test(s) ? s : `https://${s}`;
  const host = linkHost(withScheme);
  if (!host) return null;
  const name = host.replace(/:\d+$/, "");
  // A domain name: at least two labels and a top-level label of letters (or punycode).
  if (!/^[a-z0-9-]+(\.[a-z0-9-]+)+$/.test(name) || !/\.(?:[a-z]{2,}|xn--[a-z0-9-]+)$/.test(name)) return null;
  return name.replace(/^www\./, "");
}

/**
 * The client's own check, for bodies the Hub did not mark: the domain the text shows when it
 * differs from the registrable domain the link opens, else null.
 */
export function linkMismatch(href: string, text: string): string | null {
  const host = linkHost(href);
  const shown = shownDomain(text);
  if (!host || !shown) return null;
  return registrableDomain(shown) === registrableDomain(host) ? null : shown;
}
