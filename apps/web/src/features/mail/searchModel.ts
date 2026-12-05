/**
 * Search box and search-result logic without React: what Enter does, what the box shows after
 * leaving search, and which words of a query are marked in the results.
 */

export interface SuggestionLike {
  kind: string;
  insert: string;
}

export type EnterAction =
  /** Search for exactly what is typed. */
  | { kind: "submit"; query: string }
  /** Take the highlighted suggestion; `thenSubmit` when it completes the query. */
  | { kind: "apply"; index: number; thenSubmit: boolean }
  | { kind: "none" };

/**
 * Enter searches for what the user typed. A suggestion is only taken when the user moved onto
 * it with the arrow keys (`highlighted` ≥ 0); Tab is the key that completes.
 */
export function enterAction(input: { value: string; items: readonly SuggestionLike[]; highlighted: number; open: boolean }): EnterAction {
  const it = input.open && input.highlighted >= 0 ? input.items[input.highlighted] : undefined;
  if (it) {
    // "from:" still needs its value; a recent search or "from:anna@example.com" is complete.
    const complete = it.kind === "recent" || !it.insert.trimEnd().endsWith(":");
    return { kind: "apply", index: input.highlighted, thenSubmit: complete };
  }
  const query = input.value.trim();
  return query ? { kind: "submit", query } : { kind: "none" };
}

/** What the search box shows for a place in the app: the query on the search view, nothing elsewhere. */
export function searchBoxValue(view: string, q: string | undefined): string {
  return view === "search" ? (q ?? "") : "";
}

const VALUE_OPERATORS = new Set(["from", "to", "cc", "subject"]);

/**
 * The words of a query worth marking in a result row: free words, quoted phrases and the values
 * of from: / to: / cc: / subject:. Negated terms, OR, and filters such as has:attachment or
 * before:2026-01-01 are left out. Lower-cased, longest first, without duplicates.
 */
export function searchTerms(q: string | undefined): string[] {
  if (!q) return [];
  const out = new Set<string>();
  const re = /(-?)(?:([a-z_]+):)?(?:"([^"]*)"|(\S+))/gi;
  let m: RegExpExecArray | null;
  while ((m = re.exec(q))) {
    const negated = m[1] === "-";
    const op = m[2]?.toLowerCase();
    let value = (m[3] ?? m[4] ?? "").trim();
    if (negated || !value) continue;
    if (op && !VALUE_OPERATORS.has(op)) continue;
    if (!op && /^(or|and)$/i.test(value)) continue;
    value = value.replace(/^[()]+|[()]+$/g, "").replace(/^@/, "");
    if (value.length < 2) continue;
    out.add(value.toLowerCase());
  }
  return [...out].sort((a, b) => b.length - a.length);
}

export interface TextPart {
  text: string;
  hit: boolean;
}

/** Split `text` into plain and matching parts (case-insensitive). One part when nothing matches. */
export function highlightParts(text: string, terms: readonly string[]): TextPart[] {
  if (!text || !terms.length) return [{ text, hit: false }];
  const lower = text.toLowerCase();
  const parts: TextPart[] = [];
  let pos = 0;
  while (pos < text.length) {
    let at = -1;
    let len = 0;
    for (const term of terms) {
      const i = lower.indexOf(term, pos);
      // Earliest match wins; at the same place the longer term (they are sorted longest first).
      if (i >= 0 && (at < 0 || i < at)) {
        at = i;
        len = term.length;
      }
    }
    if (at < 0) break;
    if (at > pos) parts.push({ text: text.slice(pos, at), hit: false });
    parts.push({ text: text.slice(at, at + len), hit: true });
    pos = at + len;
  }
  if (pos < text.length) parts.push({ text: text.slice(pos), hit: false });
  return parts.length ? parts : [{ text, hit: false }];
}

/** "12 results", "50+ results" while more can be loaded, "No results". */
export function resultCount(loaded: number, complete: boolean): { n: number; more: boolean } {
  return { n: loaded, more: !complete && loaded > 0 };
}

/**
 * How pickers match what is typed, the same rule as the command palette: every typed word must
 * start a word of the item (best) or at least appear in it. 0 means no match (cmdk's contract).
 */
export function wordPrefixScore(value: string, search: string, keywords: readonly string[] = []): number {
  const v = `${value} ${keywords.join(" ")}`.toLowerCase();
  const terms = search.toLowerCase().trim().split(/\s+/).filter(Boolean);
  if (!terms.length) return 1;
  const words = v.split(/[\s@.:/_-]+/);
  let score = 0;
  for (const term of terms) {
    if (words.some((w) => w.startsWith(term))) score += 2;
    else if (v.includes(term)) score += 1;
    else return 0;
  }
  return score / (terms.length * 2);
}

/**
 * Searching from a list searches that list, like Gmail: the operator for the current view goes in
 * front of what was typed (visible, so it can be removed). The inbox and "All mail" search
 * everything. Returns "" when the view has no scope or the query already names a place.
 */
export function searchScope(view: string): string {
  switch (view) {
    case "sent":
    case "archive":
    case "trash":
    case "spam":
      return `in:${view}`;
    case "drafts":
      return "in:drafts";
    case "starred":
      return "is:starred";
    case "snoozed":
      return "is:snoozed";
  }
  if (view.startsWith("folder:")) return `in:${view.slice("folder:".length)}`;
  if (view.startsWith("tag:")) return `tag:${view.slice("tag:".length)}`;
  return "";
}

const PLACE_OPERATOR = /(^|\s)-?(in|is|tag|mailbox|space):\S/i;

/** The query to run for `typed` when searching from `view`. */
export function scopedQuery(typed: string, view: string, scopeOverride?: string): string {
  const q = typed.trim();
  const scope = view === "search" ? "" : (scopeOverride ?? searchScope(view));
  if (!q || !scope || PLACE_OPERATOR.test(q)) return q;
  return `${scope} ${q}`;
}

/** `q` without its place operators (in:, is:starred/snoozed, tag:), for "Search all mail instead". */
export function unscopedQuery(q: string): string {
  return q
    .replace(/(^|\s)(in:("[^"]*"|\S+)|is:(starred|snoozed)|tag:("[^"]*"|\S+))(?=\s|$)/gi, " ")
    .replace(/\s+/g, " ")
    .trim();
}

/** True when `q` is limited to one place that "Search all mail instead" can lift. */
export function hasScope(q: string | undefined): boolean {
  return !!q && unscopedQuery(q) !== q.trim() && !!unscopedQuery(q);
}
