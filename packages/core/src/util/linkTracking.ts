/**
 * Tracking parameters in links ("utm_source", "fbclid", "mc_eid", …). The Hub removes them from
 * links in HTML mail (AccountSettings.stripLinkTracking); the apps do the same when a link they
 * found themselves (plain-text mail, linkified addresses) is opened. Same list on every platform:
 * PosternKit (Apple), Postern.Core (Windows), the Hub.
 */
const EXACT = new Set(
  (
    "fbclid gclid gclsrc dclid gbraid wbraid msclkid mc_cid mc_eid _hsenc _hsmi __hstc __hssc __hsfp hsctatracking mkt_tok " +
    "yclid igshid _ga _gl oly_anon_id oly_enc_id rb_clickid s_cid vero_conv vero_id wickedid ttclid twclid li_fat_id epik " +
    "sc_cid ml_subscriber ml_subscriber_hash trk_contact trk_msg trk_module trk_sid"
  ).split(" "),
);

/** Whether a query parameter name is a tracking parameter (case-insensitive). */
export function isTrackingParam(name: string): boolean {
  const n = name.toLowerCase();
  return n.startsWith("utm_") || EXACT.has(n);
}

function decodeName(raw: string): string {
  try {
    return decodeURIComponent(raw.replace(/\+/g, " "));
  } catch {
    return raw;
  }
}

/**
 * The link without its tracking parameters, and how many were removed. Everything else stays as
 * written: the other parameters (in order, encoded as they were), the fragment. Only http(s) links
 * are touched.
 */
export function stripTrackingParamsCounted(url: string): { url: string; removed: number } {
  if (!/^https?:\/\//i.test(url.trim())) return { url, removed: 0 };
  const hash = url.indexOf("#");
  const fragment = hash >= 0 ? url.slice(hash) : "";
  const beforeHash = hash >= 0 ? url.slice(0, hash) : url;
  const q = beforeHash.indexOf("?");
  if (q < 0) return { url, removed: 0 };
  const base = beforeHash.slice(0, q);
  const parts = beforeHash.slice(q + 1).split("&");
  const kept: string[] = [];
  let removed = 0;
  for (const p of parts) {
    if (!p) continue;
    const eq = p.indexOf("=");
    const name = decodeName(eq >= 0 ? p.slice(0, eq) : p);
    if (isTrackingParam(name)) removed++;
    else kept.push(p);
  }
  if (!removed) return { url, removed: 0 };
  return { url: base + (kept.length ? "?" + kept.join("&") : "") + fragment, removed };
}

/** The link without its tracking parameters (see `stripTrackingParamsCounted`). */
export function stripTrackingParams(url: string): string {
  return stripTrackingParamsCounted(url).url;
}
