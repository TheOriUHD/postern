import type { Attachment, Draft, HubInfo } from "@postern/protocol";
import { ApiError } from "./api";
import { formatBytes } from "./util/dates";

// ───────────────────────────── thumbnails (GET /attachments/{id}?thumb=<px>) ──

/** The sizes (longer side, pixels) the server makes thumbnails in. */
export const THUMB_SIZES = [64, 128, 256, 512, 1024] as const;
export type ThumbSize = (typeof THUMB_SIZES)[number];

/** Above this the server answers the original instead of a thumbnail (and so does it for other types). */
export const THUMB_MAX_SOURCE_BYTES = 25 << 20;

/**
 * The thumbnail size to ask for so a picture fills a tile of `cssPx` (its longer side, in CSS
 * pixels or points) sharply at `pixelRatio`: the smallest allowed size that is at least that
 * many device pixels, at most 1024.
 */
export function thumbSize(cssPx: number, pixelRatio = 1): ThumbSize {
  const need = Math.ceil(Math.max(1, cssPx) * Math.max(1, Number.isFinite(pixelRatio) ? pixelRatio : 1));
  return THUMB_SIZES.find((s) => s >= need) ?? 1024;
}

/** Whether the server scales this attachment down for `?thumb=` (otherwise it answers the whole file). */
export function thumbScales(a: Pick<Attachment, "contentType" | "size">): boolean {
  return /^image\/(png|jpe?g|pjpeg|gif)$/i.test(a.contentType) && a.size <= THUMB_MAX_SOURCE_BYTES;
}

// ───────────────────────────── sizes ──

/**
 * An attachment's size for people: "2.4 MB", or "about 2.4 MB" while the server only knows an
 * estimate (a large part of an IMAP message that is not downloaded yet). `about` lets an app
 * pass its own (translated) wording.
 */
export function attachmentSize(a: Pick<Attachment, "size" | "sizeEstimated">, about: (size: string) => string = (s) => `about ${s}`): string {
  const s = formatBytes(a.size);
  return a.sizeEstimated ? about(s) : s;
}

/** The sum of several attachments' sizes, "about" when any of them is an estimate. */
export function attachmentsTotal(list: ReadonlyArray<Pick<Attachment, "size" | "sizeEstimated">>, about?: (size: string) => string): string {
  return attachmentSize({ size: list.reduce((n, a) => n + a.size, 0), sizeEstimated: list.some((a) => a.sizeEstimated) }, about);
}

// ───────────────────────────── save and send in one request ──

/**
 * Whether `POST /drafts/{id}/send` may carry `draft` (save and send in one request). Only when
 * the server says so: a server without the feature ignores `draft` and would send the version
 * it stored earlier. A device engine (`mode: "engine"`) passes its Hub's capabilities on but
 * sends from its own copy, so it never qualifies.
 */
export function canSendWithDraft(info: HubInfo | null | undefined): boolean {
  return !!info && info.mode !== "engine" && info.capabilities.includes("sendWithDraft");
}

/**
 * The newer draft a save or send was refused for (409 `conflict` carrying `details.draft`), or
 * null. A 409 without a draft ("already in the outbox") is not this.
 */
export function conflictDraft(err: unknown): Draft | null {
  if (!ApiError.is(err, "conflict")) return null;
  const d = (err.details as { draft?: Draft } | undefined)?.draft;
  return d && typeof d === "object" && typeof d.id === "string" ? d : null;
}
