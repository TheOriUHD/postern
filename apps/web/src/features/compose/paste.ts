import { htmlToText } from "@postern/core";

/**
 * What a paste with files in it should become. Office apps (Excel, Word, Numbers, OneNote, Pages)
 * put a picture of the selection on the clipboard next to the real content: the picture is only a
 * preview for apps that can't read the content, so when there is text or a table, the content
 * wins. A screenshot, a copied file or an image copied from a page has no text and stays a picture.
 */
export function pasteTakesFiles(files: readonly { type: string }[], html: string, text: string): boolean {
  if (!files.length) return false;
  if (!files.every((f) => f.type.startsWith("image/"))) return true;
  if (html.trim()) {
    if (/<table[\s>]/i.test(html)) return false;
    return !htmlToText(html).trim();
  }
  // Plain text only: rows or columns (a spreadsheet range) are content; a single line next to an
  // image is usually the copied file's own name.
  return !/[\t\n]/.test(text.trim());
}
