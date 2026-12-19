/**
 * Quoted history in plain-text bodies. The Hub reports where it starts (`MessageBody.quoteLine`);
 * `textQuoteLine` is the client's fallback for Hubs that don't.
 */

/** A reply header: "On Tue, … wrote:", "Am 12.12.2026 um 09:14 schrieb Lena:", Outlook's separators. */
const HEADER =
  /^\s*(?:on\b.{0,240}\bwrote:\s*$|am\b.{0,240}\bschrieb\b.{0,240}:\s*$|-{2,}\s*(?:original message|ursprüngliche nachricht|forwarded message|weitergeleitete nachricht)\s*-{2,}\s*$|(?:from|von):\s.+$)/i;

const QUOTED = /^\s*>/;

function visible(lines: readonly string[]): number {
  return lines.reduce((n, l) => n + l.replace(/\s+/g, "").length, 0);
}

/**
 * The 0-based line where the trailing quoted history starts: a reply header line followed by
 * quoted (">") lines or the rest of the message, or the first run of ">" lines that reaches the
 * end (blank lines and a signature-free tail allowed). null when there is none, or when it would
 * be everything (a forward without a note).
 */
export function textQuoteLine(text: string): number | null {
  const lines = text.split("\n");
  let start: number | null = null;
  for (let i = 0; i < lines.length; i++) {
    const l = lines[i]!;
    if (HEADER.test(l)) {
      // "From:" alone is only a header inside an Outlook block (followed by Sent/Gesendet or Date).
      if (/^\s*(?:from|von):/i.test(l) && !/^\s*(?:sent|gesendet|date|datum):/i.test(lines[i + 1] ?? "")) continue;
      start = i;
      break;
    }
    if (QUOTED.test(l)) {
      // Only a run of ">" lines that nothing new follows is history.
      const rest = lines.slice(i);
      if (rest.every((r) => QUOTED.test(r) || !r.trim())) {
        start = i;
        break;
      }
    }
  }
  if (start === null) return null;
  if (visible(lines.slice(0, start)) === 0) return null;
  return start;
}

/** A text body split at its quoted history (the Hub's `quoteLine` first, else the client's own). */
export function splitTextQuote(text: string, quoteLine?: number | null): { main: string; quote: string } {
  const lines = text.split("\n");
  const at = typeof quoteLine === "number" && quoteLine > 0 && quoteLine < lines.length ? quoteLine : textQuoteLine(text);
  if (at === null || at <= 0) return { main: text, quote: "" };
  return { main: lines.slice(0, at).join("\n").replace(/\s+$/, ""), quote: lines.slice(at).join("\n") };
}
