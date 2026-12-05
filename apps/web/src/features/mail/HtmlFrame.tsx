import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { toast } from "sonner";
import { t } from "../../lib/i18n";
import { formatKeys } from "../../lib/shortcuts";
import { watchFrameFocus } from "./frameFocus";
import type { Tone } from "./MailBody";
import {
  adaptElementForDark,
  ALLOWED_ATTRS,
  ALLOWED_TAGS,
  cssDeclarationsProblem,
  DARK_FRAME_COLORS,
  frameDarkCss,
  frameDocument,
  MAIL_CONTAINER,
  MAIL_FRAME_CSS,
  mailCssProblem,
  neutraliseCss,
  safeImageSrc,
  scopeMailCss,
} from "./mailHtml";

/**
 * A message in a sandboxed iframe: sandbox="allow-popups allow-popups-to-escape-sandbox" — no
 * scripts, no same-origin. Used for mail that is not drawn in the page (see `MailBody` and
 * `INLINE_POLICY` in mailHtml.ts).
 *
 * The page cannot read a sandboxed frame's size, so a script-free copy is laid out in a hidden
 * shadow root of the same width and its height is used. The copy's width rules ask the copy's
 * own box (container queries), like the frame's ask the frame, so both lay out alike.
 *
 * The text shows as soon as the frame has parsed it; images arrive after. The frame never keeps
 * the keyboard: see frameFocus.ts.
 */

/**
 * The measuring copy lives in the page (hidden and inert), so it gets the same allow-list as mail
 * drawn in the page, applied by removing rather than refusing: elements outside it go with
 * their content, attributes outside it go, links lose their address, images keep only the
 * engine's own addresses, and CSS that fails the check cannot load anything.
 */
function inertCopy(html: string, origin: string): { styles: string; body: DocumentFragment } {
  const doc = new DOMParser().parseFromString(html, "text/html");
  let styles = "";
  doc.querySelectorAll("style").forEach((s) => {
    const css = s.textContent ?? "";
    const scoped = scopeMailCss(css, ".mc-body");
    styles += mailCssProblem(css, origin) ? neutraliseCss(scoped) : scoped;
    s.remove();
  });
  for (const el of [...doc.body.querySelectorAll("*")]) {
    if (!el.isConnected) continue;
    if (el.namespaceURI !== "http://www.w3.org/1999/xhtml" || !ALLOWED_TAGS.has(el.localName)) {
      el.remove();
      continue;
    }
    for (const attr of [...el.attributes]) {
      const n = attr.name.toLowerCase();
      if (!ALLOWED_ATTRS.has(n) || n === "href") el.removeAttribute(attr.name);
      else if ((n === "src" || n === "background") && !safeImageSrc(attr.value, origin)) el.removeAttribute(attr.name);
      else if (n === "style" && cssDeclarationsProblem(attr.value, origin)) el.setAttribute("style", neutraliseCss(attr.value));
    }
  }
  const frag = document.createDocumentFragment();
  while (doc.body.firstChild) frag.appendChild(doc.body.firstChild);
  return { styles, body: frag };
}

const TWIN_CSS = MAIL_FRAME_CSS.replace(/html,body\{/g, ".mc-body{").replace(/(^|\n)body\{/g, "$1.mc-body{").replace(/:root\{[^}]*\}/g, "");

/**
 * Dark theme, simple message: the colours that only work on white go, and the frame's base styles
 * take the theme's text colours. The result goes only into the sandboxed frame, which runs nothing.
 */
function darkFrameDocument(html: string): string {
  const doc = new DOMParser().parseFromString(html, "text/html");
  for (const el of doc.querySelectorAll("*")) adaptElementForDark(el);
  const root = getComputedStyle(document.documentElement);
  const read = (name: string, fallback: string) => root.getPropertyValue(name).trim() || fallback;
  const css = frameDarkCss({
    ink: read("--ink", DARK_FRAME_COLORS.ink),
    muted: read("--muted", DARK_FRAME_COLORS.muted),
    line: read("--line-strong", DARK_FRAME_COLORS.line),
    link: read("--accent-text", DARK_FRAME_COLORS.link),
  });
  return frameDocument(doc.head.innerHTML + doc.body.innerHTML, location.origin, css);
}

/**
 * `tone` is chosen like the in-page drawing's (MailBody): light theme as sent, a simple message in
 * the dark theme in the theme's colours, a designed one on a light "paper" sheet.
 */
export function HtmlFrame({ html, tone, title }: { html: string; tone: Tone; title: string }) {
  const doc = useMemo(() => (tone === "dark" ? darkFrameDocument(html) : frameDocument(html, location.origin)), [html, tone]);
  const measureRef = useRef<HTMLDivElement>(null);
  const [height, setHeight] = useState(60);

  // Keys keep working after a click in the frame; ⌘C after selecting in it still copies.
  useEffect(
    () =>
      watchFrameFocus({
        onLend: () => {
          const keys = formatKeys("mod+c")[0]?.join("") ?? "⌘C";
          toast(t("Press {keys} again to copy from this message.", { keys }), { id: "frame-copy", duration: 2500 });
        },
      }),
    [],
  );

  useLayoutEffect(() => {
    const host = measureRef.current;
    if (!host) return;
    // Never focusable, never read out: the copy is only measured.
    host.setAttribute("inert", "");
    const shadow = host.shadowRoot ?? host.attachShadow({ mode: "open" });
    const { styles, body } = inertCopy(html, location.origin);
    const style = document.createElement("style");
    style.textContent = `.mc-root{container:${MAIL_CONTAINER} / inline-size}${TWIN_CSS}${styles}`;
    const root = document.createElement("div");
    root.className = "mc-root";
    const wrapper = document.createElement("div");
    wrapper.className = "mc-body";
    wrapper.style.cssText = "display:flow-root;margin:0;padding:2px 1px 6px";
    wrapper.appendChild(body);
    root.appendChild(wrapper);
    shadow.replaceChildren(style, root);
    const update = () => setHeight(Math.ceil(wrapper.getBoundingClientRect().height) + 6);
    update();
    const ro = new ResizeObserver(update);
    ro.observe(wrapper);
    // Images change the height as they load.
    const onLoad = () => update();
    wrapper.addEventListener("load", onLoad, true);
    void document.fonts?.ready.then(update).catch(() => undefined);
    return () => {
      ro.disconnect();
      wrapper.removeEventListener("load", onLoad, true);
    };
  }, [html]);

  return (
    <div className={tone === "paper" ? "frame-wrap is-paper" : "frame-wrap"}>
      <div ref={measureRef} className="frame-measure" aria-hidden />
      <iframe className={tone === "dark" ? "mail-frame is-dark" : "mail-frame"} title={title} sandbox="allow-popups allow-popups-to-escape-sandbox" srcDoc={doc} style={{ height }} referrerPolicy="no-referrer" />
    </div>
  );
}
