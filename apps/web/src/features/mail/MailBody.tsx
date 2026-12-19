import { parseMailto, stripTrackingParams } from "@postern/core";
import { memo, useEffect, useLayoutEffect, useMemo, useRef } from "react";
import { useSettings } from "../../app/hooks";
import { t } from "../../lib/i18n";
import { bodyFromText } from "../compose/shared";
import { openCompose } from "../compose/store";
import { HtmlFrame } from "./HtmlFrame";
import {
  adaptElementForDark,
  INLINE_POLICY,
  inlineAllowed,
  MAIL_INLINE_CSS,
  mailCssProblem,
  mailElementProblem,
  mailTraits,
  pageBlocksInlineScript,
  scopeMailCss,
  tidyBlockedImages,
  wantsFrame,
} from "./mailHtml";

const XHTML = "http://www.w3.org/1999/xhtml";
/** Bigger messages use the frame (the page's own main thread stays responsive either way). */
const MAX_INLINE_ELEMENTS = 20000;

/**
 * A message's HTML body.
 *
 * It is drawn in the page, inside a shadow root: the message's styles cannot reach the app and
 * the app's cannot reach the message. That makes it part of the page for the keyboard and the
 * clipboard — shortcuts keep working after a click in the text, text can be selected and copied
 * like anywhere else — and the text shows at once, with images arriving as they load.
 *
 * Before that, the HTML (already sanitised twice by the engine) is checked once more here
 * against the same allow-list, on the browser's own parse (`mailElementProblem`,
 * `mailCssProblem`). A message with anything outside it is not drawn in the page: it goes to the
 * sandboxed frame (`HtmlFrame`), which runs no scripts and shares no origin. Nodes are moved
 * from the parsed document, never serialised and parsed again. Pages whose policy does not
 * block inline script never draw mail in the page (`pageBlocksInlineScript`).
 */

export type Tone = "light" | "dark" | "paper";

interface Built {
  /** The message's content, ready to attach. */
  root: HTMLDivElement;
  css: string;
  hasQuote: boolean;
}

const POSITION_OK = new Set(["", "static", "relative", "inherit", "initial", "unset"]);

/** Find quoted history: our own marker, Gmail / Apple Mail markers, or "On … wrote:" followed by a blockquote. */
function markQuote(root: HTMLElement): boolean {
  let q: Element | null = root.querySelector("[data-quote], .gmail_quote, blockquote[type='cite']");
  if (!q) {
    for (const b of root.querySelectorAll("blockquote")) {
      if (/wrote:\s*$|\bschrieb\b.*:\s*$|forwarded message|weitergeleitete nachricht/i.test(b.previousElementSibling?.textContent ?? "")) {
        q = b;
        break;
      }
    }
  }
  if (!q) return false;
  const prev = q.previousElementSibling;
  const head = prev && /wrote:\s*$|\bschrieb\b.*:\s*$/i.test(prev.textContent ?? "") ? prev : null;
  const all = (root.textContent ?? "").replace(/\s+/g, "").length;
  const quoted = (q.textContent ?? "").replace(/\s+/g, "").length + (head?.textContent ?? "").replace(/\s+/g, "").length;
  // Nothing but the quote (a forward without a note): show it.
  if (all - quoted <= 0) return false;
  q.classList.add("mc-quote");
  head?.classList.add("mc-quote-head");
  return true;
}

/**
 * Check and prepare a message for the page. null: something in it is not on the allow-list, so
 * it must go to the sandboxed frame instead.
 */
function buildInline(html: string, tone: Tone, origin: string): Built | null {
  const doc = new DOMParser().parseFromString(html, "text/html");
  let css = "";
  for (const s of doc.querySelectorAll("style")) {
    // Only the engine's own <style>, which it puts in front, as plain text.
    if (s.namespaceURI !== XHTML || s.attributes.length > 0 || s.children.length > 0) return null;
    css += s.textContent ?? "";
    s.remove();
  }
  if (mailCssProblem(css, origin)) return null;
  // Anything the parser moved into <head> other than styles is not mail content.
  if (doc.head.childNodes.length > 0) return null;
  // Template contents and shadow roots are not in the tree that is checked below.
  if (doc.querySelector("template") || doc.body.attributes.length > 0) return null;

  const adapt = tone === "dark";
  const all = [...doc.body.querySelectorAll("*")];
  if (all.length > MAX_INLINE_ELEMENTS) return null;
  // Every element first: one problem anywhere and the message goes to the frame untouched.
  for (const el of all) if (mailElementProblem(el, origin)) return null;
  for (const el of all) {
    const tag = el.localName;
    if (tag === "a") {
      el.setAttribute("target", "_blank");
      el.setAttribute("rel", "noopener noreferrer");
    }
    const style = (el as HTMLElement).style;
    if (style && style.length) {
      if (!POSITION_OK.has(style.position)) style.removeProperty("position");
    }
    if (adapt) adaptElementForDark(el);
  }
  // An image whose address was not one of ours: show the same quiet box as for blocked images.
  for (const img of doc.body.querySelectorAll("img:not([src])")) {
    const alt = img.getAttribute("alt")?.trim() ?? "";
    if (!alt && !img.getAttribute("width") && !img.getAttribute("height")) {
      img.remove();
      continue;
    }
    const box = doc.createElement("span");
    box.className = "mc-img-off";
    box.setAttribute("role", "img");
    box.setAttribute("aria-label", alt ? `${t("Image not loaded")}: ${alt}` : t("Image not loaded"));
    box.textContent = alt;
    img.replaceWith(box);
  }

  const root = document.createElement("div");
  root.className = "mc-body";
  root.append(...doc.body.childNodes);
  const hasQuote = markQuote(root);
  return { root, css: scopeMailCss(css, ".mc-body"), hasQuote };
}

interface Props {
  html: string;
  dark: boolean;
  title: string;
  /** Quoted history is folded away unless this is true. */
  showQuote: boolean;
  /** Tells the message card whether there is quoted history to unfold. */
  onQuote?: (hasQuote: boolean) => void;
}

export const MailBody = memo(function MailBody({ html, dark, title, showQuote, onQuote }: Props) {
  const tidy = useMemo(() => tidyBlockedImages(html, t("Image not loaded")), [html]);
  const traits = useMemo(() => mailTraits(tidy), [tidy]);
  const tone: Tone = !dark ? "light" : traits.designed ? "paper" : "dark";
  const built = useMemo(() => {
    if (!inlineAllowed(INLINE_POLICY, pageBlocksInlineScript()) || wantsFrame(traits)) return null;
    try {
      return buildInline(tidy, tone, location.origin);
    } catch {
      return null;
    }
  }, [tidy, traits, tone]);

  const hasQuote = built?.hasQuote ?? false;
  useEffect(() => {
    onQuote?.(hasQuote);
  }, [hasQuote, onQuote]);

  if (!built) return <HtmlFrame html={tidy} tone={tone} title={title} />;
  return <InlineMail built={built} paper={tone === "paper"} showQuote={showQuote} title={title} />;
});

function InlineMail({ built, paper, showQuote, title }: { built: Built; paper: boolean; showQuote: boolean; title: string }) {
  const hostRef = useRef<HTMLDivElement>(null);
  const strip = useSettings().stripLinkTracking !== false;
  const stripRef = useRef(strip);
  stripRef.current = strip;

  // Attach the message. Running twice (development) is harmless: the same nodes are put back.
  useLayoutEffect(() => {
    const host = hostRef.current;
    if (!host) return;
    const shadow = host.shadowRoot ?? host.attachShadow({ mode: "open" });
    const style = document.createElement("style");
    style.textContent = MAIL_INLINE_CSS + built.css;
    const frame = document.createElement("div");
    frame.className = paper ? "mc-root is-paper" : "mc-root";
    frame.append(built.root);
    shadow.replaceChildren(style, frame);

    // A message wider than the pane (a fixed 600px layout) is scaled down to fit instead of scrolling sideways.
    let raf = 0;
    const fit = () => {
      raf = 0;
      const body = built.root;
      body.style.removeProperty("zoom");
      const room = frame.clientWidth;
      const need = body.scrollWidth;
      if (room > 0 && need > room + 1) body.style.setProperty("zoom", String(Math.max(0.4, room / need)));
    };
    const later = () => {
      if (!raf) raf = requestAnimationFrame(fit);
    };
    fit();
    let width = host.clientWidth;
    const ro = new ResizeObserver(() => {
      if (host.clientWidth === width) return;
      width = host.clientWidth;
      later();
    });
    ro.observe(host);
    // Images can widen a message as they arrive.
    built.root.addEventListener("load", later, true);
    return () => {
      ro.disconnect();
      built.root.removeEventListener("load", later, true);
      if (raf) cancelAnimationFrame(raf);
    };
  }, [built, paper]);

  useLayoutEffect(() => {
    built.root.classList.toggle("mc-hide-quote", !showQuote);
  }, [built, showQuote]);

  useEffect(() => {
    const host = hostRef.current;
    if (!host) return;
    const link = (e: Event): HTMLAnchorElement | null => {
      const first = e.composedPath()[0];
      return first instanceof Element ? first.closest<HTMLAnchorElement>("a[href]") : null;
    };
    // mailto: links write the message here instead of leaving for another mail app.
    const onClick = (e: MouseEvent) => {
      const a = link(e);
      const href = a?.getAttribute("href") ?? "";
      // The Hub cleans links in HTML mail; an older Hub doesn't, so clean them on the way out too.
      if (a && stripRef.current && /^https?:/i.test(href)) {
        const clean = stripTrackingParams(href);
        if (clean !== href) a.setAttribute("href", clean);
        return;
      }
      if (!/^mailto:/i.test(href)) return;
      const m = parseMailto(href);
      if (!m) return;
      e.preventDefault();
      openCompose({ initial: { to: m.to, cc: m.cc, bcc: m.bcc, subject: m.subject, html: bodyFromText(m.body) } });
    };
    // Enter on a link in the message opens the link, not the conversation highlighted in the list.
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Enter" && link(e)) e.stopPropagation();
    };
    host.addEventListener("click", onClick);
    host.addEventListener("keydown", onKeyDown);
    return () => {
      host.removeEventListener("click", onClick);
      host.removeEventListener("keydown", onKeyDown);
    };
  }, []);

  return <div ref={hostRef} className={paper ? "mail-inline is-paper" : "mail-inline"} role="document" aria-label={title} />;
}

/** Plain-text body with links made clickable (rendered as React text, so no HTML injection). */
export const TextBody = memo(function TextBody({ text }: { text: string }) {
  const parts = useMemo(() => text.split(/(https?:\/\/[^\s<>()]+)/g), [text]);
  // Links found here never went through the Hub's cleanup: remove tracking parameters (Settings → Reading).
  const strip = useSettings().stripLinkTracking !== false;
  return (
    <div className="text-body" dir="auto">
      {parts.map((p, i) =>
        /^https?:\/\//.test(p) ? (
          <a key={i} href={strip ? stripTrackingParams(p) : p} target="_blank" rel="noopener noreferrer">
            {p}
          </a>
        ) : (
          <span key={i}>{p}</span>
        ),
      )}
    </div>
  );
});
