/** A bullet is the character itself: what is on screen is exactly what is sent. */
export const BULLET = "• ";

/**
 * What Return does in a bulleted list: at the end of a bulleted line it starts the next
 * bullet, on an empty bullet it ends the list. Null when `next` is not `prev` with one
 * Return typed into a bulleted line.
 *
 * The place of the Return comes from the two texts, not from the cursor: iOS may report
 * the new cursor before or after the new text.
 */
export function bulletReturn(prev: string, next: string): { text: string; caret: number } | null {
  if (next.length !== prev.length + 1) return null;
  let at = 0;
  while (at < prev.length && prev[at] === next[at]) at++;
  if (next[at] !== "\n" || next.slice(at + 1) !== prev.slice(at)) return null;
  // Between two line ends either position gives the same text: the first one is the end of a line.
  while (at > 0 && next[at - 1] === "\n") at--;

  const lineStart = prev.lastIndexOf("\n", at - 1) + 1;
  const line = prev.slice(lineStart, at);
  if (!line.startsWith(BULLET)) return null;
  if (line === BULLET) return { text: prev.slice(0, lineStart) + prev.slice(at), caret: lineStart };
  return { text: `${next.slice(0, at + 1)}${BULLET}${next.slice(at + 1)}`, caret: at + 1 + BULLET.length };
}
