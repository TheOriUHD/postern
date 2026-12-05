import type { PairingCode } from "@postern/protocol";
import { Copy, Download, RefreshCw } from "lucide-react";
import { useEffect, useState } from "react";
import { desktop, openExternal } from "../../app/client";
import { useMC } from "../../app/session";
import { ui } from "../../app/ui";
import { Dialog, Spinner } from "../../components/ui";
import { APP_LINKS } from "../../lib/appLinks";
import { copyWithToast } from "../../lib/clipboard";
import { errorText } from "../../lib/errors";
import { t } from "../../lib/i18n";

export function QrCode({ value, size = 200 }: { value: string; size?: number }) {
  const [svg, setSvg] = useState<string | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let cancelled = false;
    setFailed(false);
    import("qrcode")
      .then((QR) => QR.toString(value, { type: "svg", margin: 1, errorCorrectionLevel: "M", color: { dark: "#17181c", light: "#ffffff" } }))
      .then((s) => {
        if (!cancelled) setSvg(s);
      })
      .catch(() => {
        if (!cancelled) setFailed(true);
      });
    return () => {
      cancelled = true;
    };
  }, [value]);
  return (
    <div className="qr" style={{ width: size, height: size }} role="img" aria-label={t("QR code")}>
      {/* The SVG is generated locally by the qrcode library from our own string. */}
      {svg ? <div dangerouslySetInnerHTML={{ __html: svg }} /> : failed ? <span className="hint">{t("The QR code couldn't be drawn. Use the code or the link instead.")}</span> : <Spinner />}
    </div>
  );
}

/** "Get the app" links: a QR code is no use without the app to scan it with. */
function GetTheApp() {
  return (
    <div className="get-app">
      <Download aria-hidden />
      <span className="get-app-label">{t("No app yet?")}</span>
      <ul className="get-app-links">
        {APP_LINKS.map((l) => (
          <li key={l.id}>
            <a
              href={l.url}
              target="_blank"
              rel="noopener noreferrer"
              onClick={(e) => {
                if (!desktop) return;
                e.preventDefault();
                openExternal(l.url);
              }}
            >
              {l.label}
            </a>
          </li>
        ))}
      </ul>
    </div>
  );
}

/** Seconds left until `until`. Ticks only while `active`, so a closed dialog costs nothing. */
function useCountdown(until: string | undefined, active: boolean): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!active || !until) return;
    setNow(Date.now());
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, [active, until]);
  return until ? Math.max(0, Math.round((Date.parse(until) - now) / 1000)) : 0;
}

/** Shows a one-time code and QR code for signing in on another device; the approval prompt arrives on this one. */
export function PairDeviceDialog() {
  const open = ui.useStore((s) => s.pairOpen);
  const mc = useMC();
  const [code, setCode] = useState<PairingCode | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);
  const left = useCountdown(code?.expiresAt, open);
  useEffect(() => {
    if (!open) return;
    let stale = false;
    setError(null);
    setCode(null);
    mc.api.pairing
      .create()
      .then((c) => {
        if (!stale) setCode(c);
      })
      .catch((e: unknown) => {
        if (!stale) setError(errorText(e));
      });
    return () => {
      stale = true;
    };
  }, [open, attempt, mc]);
  const expired = !!code && left === 0;
  return (
    <Dialog
      open={open}
      onOpenChange={(o) => ui.set({ pairOpen: o })}
      title={t("Connect a device")}
      description={t("Scan this with the Postern app on your phone, or open the link on another computer. Then approve the sign-in here.")}
      footer={
        <button type="button" className="btn btn-primary" onClick={() => ui.set({ pairOpen: false })}>
          {t("Done")}
        </button>
      }
    >
      {error ? (
        <div className="load-error" role="alert">
          <div className="load-error-text">
            <div className="load-error-title">{t("Couldn't create a code.")}</div>
            <div className="hint">{error}</div>
          </div>
          <button type="button" className="btn btn-sm" onClick={() => setAttempt((n) => n + 1)}>
            {t("Try again")}
          </button>
        </div>
      ) : (
        <div className="pair-box">
          {code && !expired ? (
            <QrCode value={code.qr} />
          ) : expired ? (
            <div className="qr qr-expired">{t("This code has expired")}</div>
          ) : (
            <div className="qr" style={{ width: 200, height: 200 }}>
              <Spinner />
            </div>
          )}
          <div className="pair-side">
            <div className="label">{t("Code")}</div>
            <div className="pair-code mono">{code?.code ?? "····-····"}</div>
            <div className="hint tabular" aria-live="off">
              {code && !expired ? t("Works for another {m}:{s}", { m: Math.floor(left / 60), s: String(left % 60).padStart(2, "0") }) : expired ? t("Get a new code to continue.") : t("Getting a code…")}
            </div>
            {code && !expired && (
              <button type="button" className="btn btn-sm" onClick={() => void copyWithToast(code.url, t("Link copied"))}>
                <Copy /> {t("Copy link")}
              </button>
            )}
            <button type="button" className={expired ? "btn btn-sm btn-primary" : "btn btn-sm btn-ghost"} onClick={() => setAttempt((n) => n + 1)}>
              <RefreshCw /> {t("New code")}
            </button>
          </div>
        </div>
      )}
      <GetTheApp />
    </Dialog>
  );
}
