/**
 * Links in plain text. The same rule as the Mac and iOS apps (PosternKit TextLinks) and Windows
 * (TextLinks.cs): web addresses (with or without "https://" when they start with "www.") and
 * e-mail addresses; punctuation that ends the sentence is not part of the address, and a closing
 * bracket only is when the address opened it.
 */

export interface TextPiece {
  text: string;
  /** Set when the piece is a link. */
  href?: string;
}

const CANDIDATE = /(?:https?:\/\/|www\.)[^\s<>"。、，；：！？（）「」『』【】]+|[\p{L}\p{N}._%+-]+@[\p{L}\p{N}-]+(?:\.[\p{L}\p{N}-]+)*\.\p{L}{2,}/giu;

const PAIRS: Record<string, string> = { ")": "(", "]": "[", "}": "{" };

function trimEnd(s: string): string {
  let end = s.length;
  while (end > 0) {
    const c = s[end - 1]!;
    if (".,;:!?'’”»*_~|".includes(c)) {
      end--;
      continue;
    }
    const open = PAIRS[c];
    if (open) {
      const head = s.slice(0, end);
      if (head.split(c).length > head.split(open).length) {
        end--;
        continue;
      }
    }
    break;
  }
  return s.slice(0, end);
}

export function textLinks(text: string): TextPiece[] {
  const out: TextPiece[] = [];
  let at = 0;
  for (const m of text.matchAll(CANDIDATE)) {
    let found = m[0];
    let href: string;
    const web = /^(https?:\/\/|www\.)/i.exec(found);
    if (web) {
      // "awww.example" is not an address.
      if (web[1]!.toLowerCase() === "www." && /[\p{L}\p{N}@.\/-]$/u.test(text.slice(0, m.index))) continue;
      found = trimEnd(found);
      if (found.length <= web[1]!.length) continue;
      href = web[1]!.toLowerCase() === "www." ? `https://${found}` : found;
    } else {
      href = `mailto:${found}`;
    }
    if (m.index > at) out.push({ text: text.slice(at, m.index) });
    out.push({ text: found, href });
    at = m.index + found.length;
  }
  if (at < text.length) out.push({ text: text.slice(at) });
  return out;
}
