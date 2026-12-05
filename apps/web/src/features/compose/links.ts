/**
 * Turn what someone typed into the link field into an address a mail can carry.
 * "example.com" → "https://example.com", "ada@example.com" → "mailto:ada@example.com".
 * Returns null for nothing, and for kinds of links that have no place in a message
 * (javascript:, data:, file: …).
 */
export function normalizeLink(input: string): string | null {
  const v = input.trim();
  if (!v || /\s/.test(v)) return null;
  if (/^(https?:\/\/|mailto:|tel:)\S+/i.test(v)) return v;
  if (/^[^\s@/:]+@[^\s@/:]+\.[^\s@/:]+$/.test(v)) return `mailto:${v}`;
  if (/^[a-z][a-z0-9+.-]*:/i.test(v) && !/^[^/:]+\.[^/:]+:\d+/.test(v)) return null;
  if (!/^[^\s/]+\.[^\s/.]{2,}/.test(v) && !/^localhost\b/i.test(v)) return null;
  return `https://${v}`;
}
