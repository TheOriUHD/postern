// Pictures in message HTML that are not shown. Shared by the web app and the phone, so a
// blocked picture looks the same everywhere.

function attrValue(attrs: string, name: string): string | undefined {
  const m = new RegExp(`(?:^|\\s)${name}\\s*=\\s*(?:"([^"]*)"|'([^']*)'|([^\\s"'>]+))`, "i").exec(attrs);
  return m ? (m[1] ?? m[2] ?? m[3] ?? "") : undefined;
}

function cssSize(raw: string | undefined): { css: string; px: number | null } | null {
  const m = /^\s*([0-9]+(?:\.[0-9]+)?)\s*(%|px)?\s*$/.exec(raw ?? "");
  if (!m) return null;
  const n = Number(m[1]);
  return m[2] === "%" ? { css: `${n}%`, px: null } : { css: `${n}px`, px: n };
}

/**
 * An <img> without a source (remote images are off, or the image could not be fetched for this
 * message) becomes a quiet box of the same size with the image's description in it, instead of
 * the browser's broken-image icon. Spacer images and images that say nothing are removed.
 * Style it with the class `mc-img-off`.
 */
export function tidyBlockedImages(html: string, label = "Image not loaded"): string {
  if (!/<img\b/i.test(html)) return html;
  return html.replace(/<img\b([^>]*)>/gi, (all: string, raw: string) => {
    const attrs = raw.replace(/\/\s*$/, "");
    if ((attrValue(attrs, "src") ?? "").trim()) return all;
    const alt = (attrValue(attrs, "alt") ?? "").trim();
    const w = cssSize(attrValue(attrs, "width"));
    const h = cssSize(attrValue(attrs, "height"));
    const tiny = (w?.px ?? 99) <= 2 || (h?.px ?? 99) <= 2;
    if (tiny || (!alt && !w && !h)) return "";
    const own = attrValue(attrs, "style");
    const style = [w ? `width:${w.css}` : "", h ? `height:${h.css}` : "", own ?? ""].filter(Boolean).join(";");
    const quoted = (x: string) => x.replace(/"/g, "&quot;").replace(/</g, "&lt;");
    const name = quoted(alt ? `${label}: ${alt}` : label);
    return `<span class="mc-img-off" role="img" aria-label="${name}"${style ? ` style="${quoted(style)}"` : ""}>${alt.replace(/</g, "&lt;")}</span>`;
  });
}
