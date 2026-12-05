import { textToHtml } from "@postern/core";

/** Ids of outbox items sent from this tab (to toast "Sent" when they go out). */
export const sentByMe = new Set<string>();

/** Plain-text body (mailto:) → editor HTML. */
export function bodyFromText(text: string): string {
  return text ? textToHtml(text) : "<p></p>";
}
