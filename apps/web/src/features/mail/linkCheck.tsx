import { hostParts, linkHost } from "@postern/core";
import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { openExternal } from "../../app/client";
import { Dialog } from "../../components/ui";
import { t } from "../../lib/i18n";
import { createStore } from "../../lib/store";

/**
 * Links whose text shows one domain while they open another (the Hub marks them with
 * `data-mismatch`). A click asks first. Mail drawn in the page asks in a dialog here; mail in the
 * sandboxed frame cannot be listened to, so its marked links open the /link-check page instead,
 * which asks the same question in the new tab.
 */

export interface LinkToCheck {
  href: string;
  host: string;
  shown: string;
  /** A link in mail that is probably fake: ask before any of them opens. */
  risk?: boolean;
}

const store = createStore({ pending: null as LinkToCheck | null });

export function askBeforeOpening(link: LinkToCheck): void {
  store.set({ pending: link });
}

/** The real host of a link: the Hub's mark, else read from the address. */
export function hostOf(a: Element): string | null {
  return a.getAttribute("data-host") || linkHost(a.getAttribute("href") ?? "");
}

/** The address a marked link gets inside the sandboxed frame: our own page that asks first. */
export function frameLinkHref(origin: string, link: LinkToCheck): string {
  return `${origin}/link-check#${new URLSearchParams({ u: link.href, s: link.shown, ...(link.risk ? { r: "1" } : {}) }).toString()}`;
}

/**
 * Reads what `frameLinkHref` put in the address; null unless it is an http(s) link. Anyone can
 * write such an address into a mail, so the host shown is always read from the link itself.
 */
export function parseFrameLink(hash: string): LinkToCheck | null {
  const p = new URLSearchParams(hash.replace(/^#/, ""));
  const href = p.get("u") ?? "";
  const host = linkHost(href);
  if (!host) return null;
  return { href, host, shown: p.get("s") ?? "", ...(p.get("r") ? { risk: true } : {}) };
}

/** "login.paypal.com.<b>evil.de</b>": the part that decides who owns the address is bold. */
export function HostText({ host }: { host: string }) {
  const p = hostParts(host);
  return (
    <span className="host-text" dir="ltr">
      {p.sub}
      <b>{p.domain}</b>
      {p.port}
    </span>
  );
}

function CheckBody({ link }: { link: LinkToCheck }) {
  if (link.risk) {
    return (
      <p className="link-check-text">
        {t("This link opens {host}. The message is probably not from who it says it is.", { host: "[[host]]" })
          .split(/(\[\[host\]\])/)
          .map((part, i) => (part === "[[host]]" ? <HostText key={i} host={link.host} /> : part))}
      </p>
    );
  }
  return (
    <p className="link-check-text">
      {t("The link text shows {shown} but it opens {host}.", { shown: "[[shown]]", host: "[[host]]" })
        .split(/(\[\[shown\]\]|\[\[host\]\])/)
        .map((part, i) => (part === "[[shown]]" ? <b key={i}>{link.shown}</b> : part === "[[host]]" ? <HostText key={i} host={link.host} /> : part))}
    </p>
  );
}

/** The question, for mail drawn in the page. Rendered once by the signed-in shell. */
export function LinkCheckDialog() {
  const pending = store.useStore((s) => s.pending);
  const close = () => store.set({ pending: null });
  return (
    <Dialog
      open={!!pending}
      onOpenChange={(o) => !o && close()}
      title={t("Check this link")}
      footer={
        <>
          <button type="button" className="btn" onClick={close} autoFocus>
            {t("Cancel")}
          </button>
          <button
            type="button"
            className="btn btn-danger"
            onClick={() => {
              if (pending) openExternal(pending.href);
              close();
            }}
          >
            {t("Open {host}", { host: pending?.host ?? "" })}
          </button>
        </>
      }
    >
      {pending && <CheckBody link={pending} />}
    </Dialog>
  );
}

/** /link-check#u=…: opened by a marked link in a sandboxed message. */
export function LinkCheckPage() {
  const [link] = useState(() => parseFrameLink(location.hash));
  useEffect(() => {
    document.title = t("Check this link");
  }, []);
  if (!link) {
    return (
      <main className="link-check-page">
        <p>{t("This link can't be opened.")}</p>
      </main>
    );
  }
  return (
    <main className="link-check-page">
      <div className="link-check-card" role="alertdialog" aria-labelledby="lc-title">
        <h1 id="lc-title" className="dialog-title">
          {t("Check this link")}
        </h1>
        <CheckBody link={link} />
        <div className="dialog-footer">
          <button type="button" className="btn" autoFocus onClick={() => window.close()}>
            {t("Cancel")}
          </button>
          <button type="button" className="btn btn-danger" onClick={() => location.replace(link.href)}>
            {t("Open {host}", { host: link.host })}
          </button>
        </div>
      </div>
    </main>
  );
}

/**
 * Mail that is probably fake: a web link no longer leads anywhere by itself. It points at the
 * page that asks first (so a middle click or "open in new tab" asks too) and keeps the real
 * address for the dialog. Returns false for anything that isn't an http(s) link.
 */
export function holdLink(a: Element, origin: string): boolean {
  const href = a.getAttribute("href") ?? "";
  const host = /^https?:/i.test(href) ? linkHost(href) : null;
  if (!host) return false;
  const shown = a.getAttribute("data-mismatch") ?? "";
  a.setAttribute("data-held", href);
  a.setAttribute("data-host", host);
  a.setAttribute("href", frameLinkHref(origin, { href, host, shown, risk: true }));
  return true;
}

/** The real address of the link under the pointer, under the link. */
export function LinkHostTip({ tip }: { tip: { host: string; x: number; y: number; mismatch: boolean } | null }) {
  if (!tip) return null;
  return createPortal(
    <div className={tip.mismatch ? "link-tip is-mismatch" : "link-tip"} role="tooltip" style={{ left: Math.max(8, Math.min(tip.x, window.innerWidth - 320)), top: tip.y }}>
      <HostText host={tip.host} />
    </div>,
    document.body,
  );
}
