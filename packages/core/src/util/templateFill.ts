/**
 * Template placeholders (protocol TEMPLATE_PLACEHOLDERS): `{first name}`, `{{Datum}}`, … are
 * filled in on the device when a template is inserted. Shared rules and test vectors:
 * packages/protocol/testdata/template-placeholders.json (every app passes all of them).
 */
import { TEMPLATE_PLACEHOLDERS } from "@postern/protocol";

export type TemplatePlaceholder = keyof typeof TEMPLATE_PLACEHOLDERS;

export interface TemplateFillContext {
  /** The first To recipient; `name` preferably from the address book. */
  to?: { name?: string | null; email: string } | null;
  /** The sending identity. */
  identity?: { name?: string | null; email: string } | null;
  /** The device clock (local time). */
  now?: Date;
  /** App language: dates and times are written in it. */
  lang?: "en" | "de";
  /** HTML input: values are HTML-escaped. */
  html?: boolean;
  /**
   * What {cursor} becomes (default: nothing). An editor passes a unique marker and then puts
   * the caret where it ends up.
   */
  cursorMarker?: string;
}

export interface TemplateFillResult {
  text: string;
  /** Where {cursor} was (offset in `text`, after filling), or null without one. */
  cursor: number | null;
}

/** "First_Name" / "first name" / "first-name" → "firstname". */
export function normalizePlaceholderKey(key: string): string {
  return key.toLowerCase().replace(/[\s_-]+/g, "");
}

const KEY_TO_PLACEHOLDER = (() => {
  const map = new Map<string, TemplatePlaceholder>();
  for (const [ph, names] of Object.entries(TEMPLATE_PLACEHOLDERS) as Array<[TemplatePlaceholder, readonly string[]]>) {
    for (const n of names) map.set(normalizePlaceholderKey(n), ph);
    map.set(normalizePlaceholderKey(ph), ph);
  }
  return map;
})();

/** Which placeholder a written key means ("Vorname" → "firstName"), or null for an unknown one. */
export function placeholderFor(key: string): TemplatePlaceholder | null {
  return KEY_TO_PLACEHOLDER.get(normalizePlaceholderKey(key)) ?? null;
}

const PLACEHOLDER_RE = /\{\{([^{}\r\n]{1,40})\}\}|\{([^{}\r\n]{1,40})\}/g;

interface PersonName {
  first?: string;
  last?: string;
  name?: string;
}

const capitalize = (w: string) => (w ? w.charAt(0).toUpperCase() + w.slice(1).toLowerCase() : w);

/** First / last / full name from a display name (and the address, for recipients). */
export function splitPersonName(displayName: string | null | undefined, email?: string, localPartFallback = true): PersonName {
  let n = (displayName ?? "").trim();
  while (n.length >= 2 && ((n.startsWith('"') && n.endsWith('"')) || (n.startsWith("'") && n.endsWith("'")))) n = n.slice(1, -1).trim();
  if (!n || (email && n.toLowerCase() === email.trim().toLowerCase())) {
    if (!localPartFallback || !email) return {};
    const local = email.trim().split("@")[0] ?? "";
    const m = /^(\p{L}+)[._](\p{L}+)$/u.exec(local);
    if (!m) return {};
    const first = capitalize(m[1]!);
    const last = capitalize(m[2]!);
    return { first, last, name: `${first} ${last}` };
  }
  const comma = n.indexOf(",");
  if (comma >= 0) {
    const last = n.slice(0, comma).trim();
    const first = n.slice(comma + 1).trim();
    if (first && last) return { first, last, name: `${first} ${last}` };
  }
  const words = n.split(/\s+/).filter(Boolean);
  return { first: words[0], last: words.length >= 2 ? words[words.length - 1] : undefined, name: n };
}

const MONTHS = {
  en: ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"],
  de: ["Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"],
};
const WEEKDAYS = {
  en: ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"],
  de: ["Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"],
};

function dateValue(d: Date, lang: "en" | "de"): string {
  const month = MONTHS[lang][d.getMonth()]!;
  return lang === "de" ? `${d.getDate()}. ${month} ${d.getFullYear()}` : `${month} ${d.getDate()}, ${d.getFullYear()}`;
}

function timeValue(d: Date, lang: "en" | "de"): string {
  const mm = String(d.getMinutes()).padStart(2, "0");
  if (lang === "de") return `${String(d.getHours()).padStart(2, "0")}:${mm}`;
  const h = d.getHours() % 12 || 12;
  return `${h}:${mm} ${d.getHours() < 12 ? "AM" : "PM"}`;
}

const escapeHtml = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

/** The value of every placeholder that is known in this context. */
export function placeholderValues(ctx: TemplateFillContext): Partial<Record<TemplatePlaceholder, string>> {
  const lang = ctx.lang ?? "en";
  const now = ctx.now ?? new Date();
  const out: Partial<Record<TemplatePlaceholder, string>> = {
    date: dateValue(now, lang),
    weekday: WEEKDAYS[lang][now.getDay()]!,
    time: timeValue(now, lang),
  };
  if (ctx.to?.email) {
    const p = splitPersonName(ctx.to.name, ctx.to.email);
    if (p.first) out.firstName = p.first;
    if (p.last) out.lastName = p.last;
    if (p.name) out.name = p.name;
    out.email = ctx.to.email.trim();
  }
  if (ctx.identity) {
    const own = (ctx.identity.name ?? "").trim();
    if (own) out.myName = own;
    const p = splitPersonName(own, ctx.identity.email, false);
    if (p.first) out.myFirstName = p.first;
    if (ctx.identity.email) out.myEmail = ctx.identity.email.trim();
  }
  return out;
}

/**
 * Fill the placeholders of a template text (subject or HTML body). Unknown placeholders and
 * known ones without a value stay exactly as written; {cursor} is removed (or replaced with
 * `ctx.cursorMarker`) and its position returned.
 */
export function fillTemplate(input: string, ctx: TemplateFillContext = {}): TemplateFillResult {
  const values = placeholderValues(ctx);
  let cursor: number | null = null;
  let out = "";
  let last = 0;
  for (const m of input.matchAll(PLACEHOLDER_RE)) {
    const at = m.index ?? 0;
    out += input.slice(last, at);
    last = at + m[0].length;
    const ph = placeholderFor(m[1] ?? m[2] ?? "");
    if (ph === "cursor") {
      if (cursor === null) cursor = out.length;
      out += ctx.cursorMarker ?? "";
      continue;
    }
    const v = ph ? values[ph] : undefined;
    out += v === undefined ? m[0] : ctx.html ? escapeHtml(v) : v;
  }
  out += input.slice(last);
  return { text: out, cursor };
}

/** Does the text contain any placeholder this app knows? */
export function hasPlaceholders(input: string): boolean {
  for (const m of input.matchAll(PLACEHOLDER_RE)) if (placeholderFor(m[1] ?? m[2] ?? "")) return true;
  return false;
}
