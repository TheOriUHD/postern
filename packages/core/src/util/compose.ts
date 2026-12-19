import { htmlToText } from "./mailto";

/**
 * Words and phrases that mean "there is a file with this message", in the languages Postern
 * speaks and the ones its users write in most. One list for every app: PosternKit
 * (`AttachmentMention.swift`) and Postern.Core (`ComposeRules.cs`) carry the same list, in the
 * same order. They match as whole words, so "attachments" matches but "reattachment" does not.
 */
export const ATTACHMENT_WORDS: readonly string[] = [
  // English
  "attach",
  "attached",
  "attaching",
  "attachment",
  "attachments",
  "enclosed",
  "see the file",
  "i've included the file",
  // German
  "anbei",
  "angehängt",
  "anhang",
  "anhänge",
  "beigefügt",
  "beiliegend",
  // French
  "ci-joint",
  "ci-jointe",
  "pièce jointe",
  "pièces jointes",
  // Spanish
  "adjunto",
  "adjunta",
  "adjuntos",
  "archivo adjunto",
  // Italian
  "allegato",
  "allegati",
  "in allegato",
  // Dutch
  "bijgevoegd",
  "bijlage",
  // Portuguese
  "anexo",
  "anexado",
  "em anexo",
];

/** The list as one whole-word, case-insensitive pattern (letters and digits count as word characters, in any script). */
export const ATTACHMENT_PATTERN = `(?<![\\p{L}\\p{N}])(?:${[...ATTACHMENT_WORDS]
  .sort((a, b) => b.length - a.length)
  .map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&").replace(/ /g, "\\s+"))
  .join("|")})(?![\\p{L}\\p{N}])`;

const attachmentRe = new RegExp(ATTACHMENT_PATTERN, "iu");

/** Removes every <blockquote>, nested ones included, so quoted mail never counts as the user's words. */
export function stripQuotes(html: string): string {
  let out = "";
  let depth = 0;
  const tag = /<(\/?)blockquote\b[^>]*>/gi;
  let last = 0;
  for (let m = tag.exec(html); m; m = tag.exec(html)) {
    if (depth === 0) out += html.slice(last, m.index);
    depth = m[1] ? Math.max(0, depth - 1) : depth + 1;
    last = m.index + m[0].length;
  }
  if (depth === 0) out += html.slice(last);
  return out;
}

/** True when plain text mentions an attachment. */
export function textMentionsAttachment(text: string): boolean {
  return attachmentRe.test(text);
}

/** True when the message mentions an attachment ("attached", "see attachment", …) outside quoted text. */
export function mentionsAttachment(html: string): boolean {
  return textMentionsAttachment(htmlToText(stripQuotes(html)));
}

/** Characters a template shortcut may use: the Hub's rule (`compose/templates.go`), 1 to 32 letters, digits, _ or -. */
const SHORTCUT_CHARS = "[\\p{L}\\p{N}_-]";
const shortcutBeforeCaret = new RegExp(`(?:^|\\s);(${SHORTCUT_CHARS}{1,32})$`, "u");

/**
 * The template whose `;shortcut` was just typed, reading the text right before the caret.
 * The `;` must start a word, so "a;b" inside a word never fires.
 */
export function templateAtCaret<T extends { shortcut?: string | null }>(textBefore: string, templates: readonly T[]): T | undefined {
  const m = shortcutBeforeCaret.exec(textBefore);
  if (!m) return undefined;
  const typed = m[1]!.toLocaleLowerCase();
  return templates.find((x) => !!x.shortcut && x.shortcut.toLocaleLowerCase() === typed);
}
