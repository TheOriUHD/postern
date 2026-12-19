import { mentionsAttachment } from "@postern/core";

/**
 * True when the text promises a file that isn't there. Pictures in the text (inline, with a
 * Content-ID, or still uploading as one) are not the file the words promise.
 */
export function forgotAttachment(body: string, attachments: readonly { contentId?: string | null }[], includeOriginal: boolean, uploads: readonly { inline?: boolean }[]): boolean {
  if (includeOriginal) return false;
  if (attachments.some((a) => !a.contentId) || uploads.some((u) => !u.inline)) return false;
  return mentionsAttachment(body);
}
