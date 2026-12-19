/** The non-secret "signed in to Postern+" hint the website reads (PLUS-CONTRACTS). */
export const HINT_COOKIE = "postern_plus";
export const HINT_DOMAIN = ".posternmail.app";

/**
 * Deletes the hint cookie. The service deletes it on sign-out too; this is the fallback.
 * Written twice because a cookie set for the parent domain and one set without a Domain
 * (development) are different cookies.
 */
export function clearHintCookie(doc: Pick<Document, "cookie"> = document): void {
  const expired = `${HINT_COOKIE}=; Max-Age=0; Expires=Thu, 01 Jan 1970 00:00:00 GMT; Path=/; SameSite=Lax`;
  doc.cookie = expired;
  doc.cookie = `${expired}; Domain=${HINT_DOMAIN}`;
}

export function hasHintCookie(doc: Pick<Document, "cookie"> = document): boolean {
  return doc.cookie.split(";").some((c) => c.trim().startsWith(`${HINT_COOKIE}=`) && c.trim() !== `${HINT_COOKIE}=`);
}
