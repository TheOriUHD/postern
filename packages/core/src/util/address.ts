import type { Address } from "@postern/protocol";

const EMAIL_RE = /^[^\s@<>(),;:"[\]]+@[^\s@<>(),;:"[\]]+\.[^\s@<>(),;:"[\]]+$/;

export function isValidEmail(email: string): boolean {
  return EMAIL_RE.test(email.trim());
}

/** "Ada Lovelace" <ada@example.com> — quotes the name when needed. */
export function formatAddress(a: Address): string {
  if (!a.name || a.name === a.email) return a.email;
  const needsQuotes = /[",;:<>@()[\]\\]/.test(a.name);
  const name = needsQuotes ? `"${a.name.replace(/(["\\])/g, "\\$1")}"` : a.name;
  return `${name} <${a.email}>`;
}

export function formatAddressList(list: Address[]): string {
  return list.map(formatAddress).join(", ");
}

/** Short display name: the name, else the local part of the address. */
export function displayName(a: Address | undefined, opts: { me?: string[]; meLabel?: string } = {}): string {
  if (!a) return "";
  if (opts.me && opts.me.some((m) => m.toLowerCase() === a.email.toLowerCase())) return opts.meLabel ?? "me";
  if (a.name && a.name.trim()) return a.name.trim();
  const local = a.email.split("@")[0] ?? a.email;
  return local;
}

const ARTICLES = new Set(["the", "a", "an", "die", "der", "das", "den", "le", "la", "les", "l", "el", "los", "las", "il", "lo", "gli", "de", "het", "een", "o", "os", "as", "your", "my", "our", "team", "dein", "ihr", "mein", "unser"]);
const ORGANISATION = new Set([
  "inc", "inc.", "ltd", "ltd.", "llc", "gmbh", "ag", "co", "co.", "corp", "corp.", "plc", "sa", "bv", "ab", "oy",
  "team", "support", "help", "helpdesk", "service", "services", "customer", "customers", "news", "newsletter", "newsletters",
  "digest", "daily", "weekly", "monthly", "notifications", "notification", "alerts", "alert", "updates", "update",
  "info", "information", "mail", "mailer", "noreply", "no-reply", "bot", "app", "store", "shop", "bank", "group",
  "club", "magazine", "insights", "billing", "accounts", "account", "security", "sales", "marketing", "office",
  "admin", "administrator", "community", "foundation", "university", "school", "hotel", "airlines", "via", "and", "&",
  "online", "official", "hq", "labs", "studio", "media", "press", "times", "post", "journal", "report", "review",
]);
const PARTICLES = new Set(["van", "von", "der", "den", "de", "da", "di", "du", "del", "della", "la", "le", "ter", "ten", "bin", "al", "zu", "y", "e"]);

/**
 * Whether a sender name reads as a person's ("Ada Lovelace", "Jean-Luc Picard"). "The Daily
 * Byte", "GitHub Notifications" or "ACME Support" do not: cut to their first word they would
 * say nothing ("The"). The Mac app has the same rule (PersonName in PosternKit).
 */
export function looksPersonal(name: string): boolean {
  const words = name.trim().split(/\s+/).filter(Boolean);
  if (words.length < 2 || words.length > 4) return false;
  const norm = (w: string) => w.toLowerCase().replace(/^[,:;]+|[,:;]+$/g, "");
  if (ARTICLES.has(norm(words[0]!))) return false;
  for (let i = 0; i < words.length; i++) {
    const w = words[i]!;
    const lower = norm(w);
    if (ORGANISATION.has(lower)) return false;
    if (!/^[\p{L}'’.-]+$/u.test(w)) return false;
    if (i > 0 && PARTICLES.has(lower)) continue;
    if (!/^\p{Lu}/u.test(w)) return false;
    const letters = w.replace(/[^\p{L}]/gu, "");
    // An acronym ("IBM", "AWS") is a company, not a first name.
    if (letters.length >= 2 && letters === letters.toUpperCase() && letters !== letters.toLowerCase()) return false;
  }
  return true;
}

/** First name for compact participant lists ("Ada, Grace, me"); a name that is not a person's stays whole. */
export function firstName(a: Address | undefined, opts: { me?: string[]; meLabel?: string } = {}): string {
  const full = displayName(a, opts);
  if (!a?.name) return full;
  if (full === (opts.meLabel ?? "me")) return full;
  const clean = full.replace(/^["']+|["']+$/g, "").trim();
  const parts = clean.split(",").map((x) => x.trim()).filter(Boolean);
  // "Lovelace, Ada"
  if (parts.length === 2 && looksPersonal(`${parts[1]} ${parts[0]}`)) return parts[1]!.split(/\s+/)[0]!;
  if (!looksPersonal(clean)) return clean;
  return clean.split(/\s+/)[0] ?? clean;
}

/** Two-letter initials for avatars. */
export function initials(a: Address | undefined): string {
  if (!a) return "?";
  const name = a.name?.trim();
  if (name) {
    const parts = name.replace(/[^\p{L}\p{N}\s'-]/gu, "").split(/\s+/).filter(Boolean);
    if (parts.length >= 2) return (parts[0]![0]! + parts[parts.length - 1]![0]!).toUpperCase();
    if (parts.length === 1) return parts[0]!.slice(0, 2).toUpperCase();
  }
  return (a.email[0] ?? "?").toUpperCase();
}

export function domainOf(email: string): string {
  const at = email.lastIndexOf("@");
  return at >= 0 ? email.slice(at + 1).toLowerCase() : "";
}

/** Second-level labels under which domains are registered (example.co.uk). */
const SECOND_LEVEL = new Set(["co", "com", "org", "net", "ac", "gov", "edu", "ne", "or", "gv"]);

/**
 * The site a sender address belongs to: "news.email.amazon.co.uk" → "amazon.co.uk". A close
 * approximation of the registrable domain (the Hub uses the full public suffix list).
 */
export function siteDomainOf(email: string): string {
  const labels = domainOf(email).split(".").filter(Boolean);
  if (labels.length <= 2) return labels.join(".");
  const sld = labels[labels.length - 2]!;
  const n = SECOND_LEVEL.has(sld) && labels[labels.length - 1]!.length === 2 ? 3 : 2;
  return labels.slice(-n).join(".");
}

/** Public mail services where anyone can get an address (never allowed as a whole). */
const FREEMAIL = new Set(
  (
    "gmail.com googlemail.com yahoo.com ymail.com outlook.com hotmail.com live.com msn.com icloud.com me.com mac.com aol.com mail.com " +
    "email.com gmx.de gmx.net gmx.com web.de proton.me protonmail.com pm.me fastmail.com zoho.com yandex.ru mail.ru t-online.de " +
    "orange.fr free.fr qq.com 163.com 126.com posteo.de mailbox.org tutanota.com hotmail.de hotmail.co.uk hotmail.fr hotmail.it " +
    "hotmail.es outlook.de outlook.fr outlook.it outlook.es live.de live.co.uk live.fr live.nl yahoo.de yahoo.co.uk yahoo.fr " +
    "yahoo.it yahoo.es aol.de gmx.at gmx.ch gmx.fr mail.de freenet.de arcor.de online.de tutanota.de tuta.io proton.ch"
  ).split(" "),
);

export function isFreemailDomain(domain: string): boolean {
  return FREEMAIL.has(domain.toLowerCase());
}

export function sameAddress(a: Address | string, b: Address | string): boolean {
  const ea = (typeof a === "string" ? a : a.email).trim().toLowerCase();
  const eb = (typeof b === "string" ? b : b.email).trim().toLowerCase();
  return ea === eb;
}

/**
 * Parse one address: `Name <a@b.c>`, `"Last, First" <a@b.c>`, `a@b.c`, `<a@b.c>`.
 * Returns null when no valid address is present.
 */
export function parseAddress(input: string): Address | null {
  const s = input.trim();
  if (!s) return null;
  const angle = /^(.*)<([^<>]+)>\s*$/.exec(s);
  if (angle) {
    const email = angle[2]!.trim();
    if (!isValidEmail(email)) return null;
    let name = angle[1]!.trim();
    if (name.startsWith('"') && name.endsWith('"')) name = name.slice(1, -1).replace(/\\(["\\])/g, "$1");
    return name ? { name, email } : { email };
  }
  const bare = s.replace(/^mailto:/i, "");
  return isValidEmail(bare) ? { email: bare } : null;
}

/** Split a list on commas/semicolons/newlines while respecting quotes and angle brackets. */
export function splitAddressList(input: string): string[] {
  const out: string[] = [];
  let cur = "";
  let inQuote = false;
  let depth = 0;
  for (let i = 0; i < input.length; i++) {
    const ch = input[i]!;
    if (ch === '"' && input[i - 1] !== "\\") inQuote = !inQuote;
    else if (!inQuote && ch === "<") depth++;
    else if (!inQuote && ch === ">") depth = Math.max(0, depth - 1);
    if (!inQuote && depth === 0 && (ch === "," || ch === ";" || ch === "\n")) {
      if (cur.trim()) out.push(cur.trim());
      cur = "";
      continue;
    }
    cur += ch;
  }
  if (cur.trim()) out.push(cur.trim());
  return out;
}

export function parseAddressList(input: string): { valid: Address[]; invalid: string[] } {
  const valid: Address[] = [];
  const invalid: string[] = [];
  for (const part of splitAddressList(input)) {
    const a = parseAddress(part);
    if (a) valid.push(a);
    else invalid.push(part);
  }
  return { valid, invalid };
}

export function dedupeAddresses(list: Address[]): Address[] {
  const seen = new Set<string>();
  const out: Address[] = [];
  for (const a of list) {
    const k = a.email.toLowerCase();
    if (seen.has(k)) continue;
    seen.add(k);
    out.push(a);
  }
  return out;
}

/** A stable hue (0–359) for a string, for avatar colors. */
export function hueFor(s: string): number {
  let h = 0;
  for (let i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) >>> 0;
  return h % 360;
}
