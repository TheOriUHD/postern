import { Image } from "@tiptap/extension-image";

/**
 * Pictures in the editors: inline, never data: addresses. The extension keeps `width` and
 * `height` (TipTap 3 has them as attributes), so a signature picture keeps the size the Hub chose
 * for it through editing and saving.
 */
export const MailImage = Image.configure({ inline: true, allowBase64: false });
