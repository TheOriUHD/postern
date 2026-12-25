import { addressParts } from "@postern/core";
import type { Message, RiskLevel } from "@postern/protocol";
import { ShieldCheck, TriangleAlert } from "lucide-react";
import { cx } from "../../components/ui";
import { formatCount, N_, t } from "../../lib/i18n";

/**
 * Fake-mail warnings (Hubs with "scamCheck"): the mark on list rows, the address with the part
 * that says who owns it in bold, and the banner over an open message. Never colour alone, and
 * never a "safe" badge: no warning is no promise.
 */

const RISK_NAMES: Record<RiskLevel, string> = { dangerous: N_("Possible scam"), suspicious: N_("Suspicious") };
export const riskName = (risk: RiskLevel) => t(RISK_NAMES[risk]);

/** A filled red triangle for "dangerous", an orange outline one for "suspicious", with its word when there is room. */
export function RiskMark({ risk, word }: { risk: RiskLevel; word?: boolean }) {
  const label = riskName(risk);
  return (
    <span className={cx("risk-mark", `is-${risk}`)} title={label} role="img" aria-label={label}>
      {risk === "dangerous" ? (
        <svg viewBox="0 0 24 24" fill="currentColor" aria-hidden>
          <path fillRule="evenodd" d="M10.27 3.9a2 2 0 0 1 3.46 0l8.04 13.9a2 2 0 0 1-1.73 3H3.96a2 2 0 0 1-1.73-3ZM10.8 9v5.4h2.4V9Zm0 7v2.4h2.4V16Z" />
        </svg>
      ) : (
        <TriangleAlert aria-hidden />
      )}
      {word && (
        <span className="risk-word" aria-hidden>
          {label}
        </span>
      )}
    </span>
  );
}

/**
 * A sender's address with the owning domain bold and in full contrast, the rest quiet. On one
 * line the middle gives way first, so the domain is never cut off; `wrap` lets it break instead.
 */
export function SenderAddress({ email, senderDomain, wrap, className }: { email: string; senderDomain?: string; wrap?: boolean; className?: string }) {
  const { rest, domain } = addressParts(email, senderDomain);
  if (!domain) return <span className={cx("addr", wrap && "is-wrap", className)}>{email}</span>;
  return (
    <span className={cx("addr", "has-domain", wrap && "is-wrap", className)} dir="ltr" title={email}>
      <span className="addr-rest">{rest}</span>
      {wrap && <wbr />}
      <b className="addr-domain">{domain}</b>
    </span>
  );
}

/** The reasons to list: everything the Hub found; "first message from this address" only beside others, and last. */
export function riskReasons(m: Pick<Message, "warnings">): string[] {
  const text = (w: Message["warnings"][number]) => w.message?.trim() || t("Something about this message doesn't look right.");
  const main = m.warnings.filter((w) => w.kind !== "first_time_sender").map(text);
  return main.length ? [...main, ...m.warnings.filter((w) => w.kind === "first_time_sender").map(text)] : [];
}

export function aiLine(check: NonNullable<Message["aiCheck"]>): string {
  return check.verdict === "legit"
    ? t("AI check: nothing suspicious ({score} of 100)", { score: formatCount(check.score) })
    : t("AI check: {score} of 100 – {reason}", { score: formatCount(check.score), reason: check.reason });
}

export function RiskBanner({ m, risk, onSpam, onSafe }: { m: Message; risk: RiskLevel; /** Absent when it is in Spam already. */ onSpam?: () => void; onSafe: () => void }) {
  const reasons = riskReasons(m);
  const danger = risk === "dangerous";
  return (
    <div className={cx("banner", "risk-banner", `is-${risk}`)} role={danger ? "alert" : "note"}>
      <RiskMark risk={risk} />
      <div className="banner-body">
        <strong className="risk-title">{danger ? t("This is probably not from who it says it is") : t("Be careful with this message")}</strong>
        <div className="risk-from">
          <span className="risk-from-label">{t("Really sent from:")}</span> <SenderAddress email={m.from.email} senderDomain={m.senderDomain} wrap />
        </div>
        {(reasons.length > 0 || (m.aiCheck && m.aiCheck.verdict !== "legit")) && (
          <ul className="warn-list">
            {reasons.map((r, i) => (
              <li key={i}>{r}</li>
            ))}
            {m.aiCheck && m.aiCheck.verdict !== "legit" && <li>{aiLine(m.aiCheck)}</li>}
          </ul>
        )}
        {danger && <p className="risk-note">{t("Links and pictures in it stay off until you say it is safe.")}</p>}
        <div className="banner-actions">
          {onSpam && (
            <button type="button" className={cx("btn", "btn-sm", danger && "btn-primary")} onClick={onSpam}>
              {t("Move to Spam")}
            </button>
          )}
          <button type="button" className="btn btn-sm" onClick={onSafe}>
            <ShieldCheck aria-hidden /> {t("This is safe")}
          </button>
        </div>
      </div>
    </div>
  );
}
