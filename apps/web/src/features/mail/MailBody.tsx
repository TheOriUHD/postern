import { linkHost, parseMailto, splitTextQuote, stripTrackingParams, textLinks } from "@postern/core";
import { MoreHorizontal } from "lucide-react";
import { memo, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useSettings } from "../../app/hooks";
import { t } from "../../lib/i18n";
import { bodyFromText } from "../compose/shared";
import { openCompose } from "../compose/store";
import { HtmlFrame } from "./HtmlFrame";
import { askBeforeOpening, frameLinkHref, holdLink, hostOf, LinkHostTip } from "./linkCheck";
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
  ownBackground,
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

/**
 * Find quoted history: the Hub's marker (`data-quote`, on exactly one element that holds the
 * header line and everything after it), else Gmail / Apple Mail markers, or "On … wrote:" /
 * "Am … schrieb …:" followed by a blockquote (Hubs without the marker).
 */
function markQuote(root: Element): boolean {
  let q: Element | null = root.querySelector("[data-quote]") ?? root.querySelector(".gmail_quote, blockquote[type='cite']");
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
function buildInline(html: string, tone: Tone, origin: string, held: boolean): Built | null {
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
      // Only our own mark counts, never one the message brought along.
      el.removeAttribute("data-held");
      if (held) holdLink(el, origin);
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
  /** Probably fake mail: every web link asks first. */
  held?: boolean;
  /** Tells the message card whether there is quoted history to unfold. */
  onQuote?: (hasQuote: boolean) => void;
}

/**
 * The HTML for the sandboxed frame, which runs nothing and can't be listened to: the quoted
 * history is left out while it is folded, and links whose text shows another domain lead to the
 * page that asks first (/link-check) instead of straight to the address.
 */
function prepareForFrame(html: string, showQuote: boolean, origin: string, held: boolean): { html: string; hasQuote: boolean } {
  const doc = new DOMParser().parseFromString(html, "text/html");
  const hasQuote = markQuote(doc.body);
  let changed = false;
  if (hasQuote && !showQuote) {
    for (const el of doc.body.querySelectorAll(".mc-quote, .mc-quote-head")) el.remove();
    changed = true;
  }
  if (held) for (const a of doc.body.querySelectorAll("a[href], area[href]")) changed = holdLink(a, origin) || changed;
  for (const a of held ? [] : doc.body.querySelectorAll("a[data-mismatch]")) {
    const href = a.getAttribute("href") ?? "";
    const host = hostOf(a);
    if (!host) continue;
    a.setAttribute("href", frameLinkHref(origin, { href, host, shown: a.getAttribute("data-mismatch") ?? "" }));
    changed = true;
  }
  if (!changed) return { html, hasQuote };
  return { html: doc.head.innerHTML + doc.body.innerHTML, hasQuote };
}

export const MailBody = memo(function MailBody({ html, dark, title, showQuote, held = false, onQuote }: Props) {
  const tidy = useMemo(() => tidyBlockedImages(html, t("Image not loaded")), [html]);
  const traits = useMemo(() => mailTraits(tidy), [tidy]);
  const tone: Tone = !dark ? "light" : traits.designed ? "paper" : "dark";
  const built = useMemo(() => {
    if (!inlineAllowed(INLINE_POLICY, pageBlocksInlineScript()) || wantsFrame(traits)) return null;
    try {
      return buildInline(tidy, tone, location.origin, held);
    } catch {
      return null;
    }
  }, [tidy, traits, tone, held]);

  const framed = useMemo(() => {
    if (built) return null;
    try {
      return prepareForFrame(tidy, showQuote, location.origin, held);
    } catch {
      return { html: tidy, hasQuote: false };
    }
  }, [built, tidy, showQuote, held]);

  const hasQuote = built?.hasQuote ?? framed?.hasQuote ?? false;
  useEffect(() => {
    onQuote?.(hasQuote);
  }, [hasQuote, onQuote]);

  if (!built) return <HtmlFrame html={framed?.html ?? tidy} tone={tone} title={title} />;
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
      host.classList.remove("is-flush");
      frame.classList.remove("is-flush");
      if (ownBackground(body)) {
        host.classList.add("is-flush");
        frame.classList.add("is-flush");
      }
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

  const [tip, setTip] = useState<{ host: string; x: number; y: number; mismatch: boolean } | null>(null);
  useEffect(() => {
    const host = hostRef.current;
    if (!host) return;
    const link = (e: Event): HTMLAnchorElement | null => {
      const first = e.composedPath()[0];
      return first instanceof Element ? first.closest<HTMLAnchorElement>("a[href]") : null;
    };
    // The real address under the pointer, the part that decides who owns it in bold.
    let shown: Element | null = null;
    const onOver = (e: PointerEvent) => {
      if (e.pointerType === "touch") return;
      const a = link(e);
      if (a === shown) return;
      shown = a;
      const real = a ? hostOf(a) : null;
      if (!a || !real) return setTip(null);
      const r = a.getBoundingClientRect();
      setTip({ host: real, x: r.left, y: r.bottom + 6, mismatch: a.hasAttribute("data-mismatch") });
    };
    const onLeave = () => {
      shown = null;
      setTip(null);
    };
    const onClick = (e: MouseEvent) => {
      onLeave();
      const a = link(e);
      const href = a?.getAttribute("href") ?? "";
      // Probably fake mail: every web link asks first, and says where it really goes.
      const kept = a?.getAttribute("data-held");
      if (a && kept) {
        e.preventDefault();
        setTip(null);
        askBeforeOpening({ href: kept, host: hostOf(a) ?? "", shown: "", risk: true });
        return;
      }
      // Text that shows one domain on a link that opens another: ask first.
      const mismatch = a?.getAttribute("data-mismatch");
      if (a && mismatch) {
        const real = hostOf(a);
        if (real) {
          e.preventDefault();
          setTip(null);
          askBeforeOpening({ href, host: real, shown: mismatch });
          return;
        }
      }
      // The Hub cleans links in HTML mail; an older Hub doesn't, so clean them on the way out too.
      if (a && stripRef.current && /^https?:/i.test(href)) {
        const clean = stripTrackingParams(href);
        if (clean !== href) a.setAttribute("href", clean);
        return;
      }
      // mailto: links write the message here instead of leaving for another mail app.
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
    host.addEventListener("pointerover", onOver);
    host.addEventListener("pointerleave", onLeave);
    // Scrolling moves the link away from its tip.
    const scroller = host.closest(".reading-scroll, .embedded-scroll");
    scroller?.addEventListener("scroll", onLeave, { passive: true });
    // So do keys (text size, the next conversation) and a resized window.
    window.addEventListener("keydown", onLeave);
    window.addEventListener("resize", onLeave);
    return () => {
      host.removeEventListener("click", onClick);
      host.removeEventListener("keydown", onKeyDown);
      host.removeEventListener("pointerover", onOver);
      host.removeEventListener("pointerleave", onLeave);
      scroller?.removeEventListener("scroll", onLeave);
      window.removeEventListener("keydown", onLeave);
      window.removeEventListener("resize", onLeave);
    };
  }, []);

  return (
    <>
      <div ref={hostRef} className={paper ? "mail-inline is-paper" : "mail-inline"} role="document" aria-label={title} />
      <LinkHostTip tip={tip} />
    </>
  );
}

function TextRun({ text, held }: { text: string; held?: boolean }) {
  const parts = useMemo(() => textLinks(text), [text]);
  // Links found here never went through the Hub's cleanup: remove tracking parameters (Settings → Reading).
  const strip = useSettings().stripLinkTracking !== false;
  return (
    <>
      {parts.map(({ text: p, href }, i) =>
        !href || (held && href.startsWith("mailto:")) ? (
          <span key={i}>{p}</span>
        ) : href.startsWith("mailto:") ? (
          <a
            key={i}
            href={href}
            onClick={(e) => {
              const m = parseMailto(href);
              if (!m) return;
              e.preventDefault();
              openCompose({ initial: { to: m.to } });
            }}
          >
            {p}
          </a>
        ) : (
          <a
            key={i}
            href={held ? heldHref(href) : strip ? stripTrackingParams(href) : href}
            target="_blank"
            rel="noopener noreferrer"
            onClick={
              held
                ? (e) => {
                    e.preventDefault();
                    askBeforeOpening({ href, host: linkHost(href) ?? "", shown: "", risk: true });
                  }
                : undefined
            }
          >
            {p}
          </a>
        ),
      )}
    </>
  );
}

/**
 * Plain-text body with links made clickable (rendered as React text, so no HTML injection). The
 * quoted history (from `quoteLine`, else found here) is folded behind "…".
 */
const heldHref = (href: string) => frameLinkHref(location.origin, { href, host: linkHost(href) ?? "", shown: "", risk: true });

export const TextBody = memo(function TextBody({ text, quoteLine, held }: { text: string; quoteLine?: number; held?: boolean }) {
  const { main, quote } = useMemo(() => splitTextQuote(text, quoteLine), [text, quoteLine]);
  const [open, setOpen] = useState(false);
  return (
    <div className="text-body" dir="auto">
      <TextRun text={main} held={held} />
      {quote && (
        <>
          {"\n"}
          <button type="button" className="quote-toggle msg-quote-toggle" onClick={() => setOpen((o) => !o)} aria-expanded={open}>
            <MoreHorizontal aria-hidden />
            <span className="sr-only">{open ? t("Hide quoted text") : t("Show quoted text")}</span>
          </button>
          <span className={open ? "text-quote" : "text-quote is-folded"}>
            {"\n"}
            <TextRun text={quote} held={held} />
          </span>
        </>
      )}
    </div>
  );
});
