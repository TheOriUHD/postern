import { Smartphone } from "lucide-react";
import { ui } from "../../app/ui";
import { t } from "../../lib/i18n";
import { ProviderTiles } from "../mailboxes/providers";
import { SidebarButton } from "./ThreadList";

/** Three letters in the app's colours, fanned out: the welcome screen's only picture. */
function WelcomeArt() {
  const colors = ["var(--logo-1, #e0623f)", "var(--logo-2, #4b63e6)", "var(--logo-3, #169873)"];
  return (
    <svg className="welcome-art" viewBox="0 0 220 120" aria-hidden focusable="false">
      {colors.map((c, i) => (
        <g key={i} transform={`translate(${(i - 1) * 34} ${Math.abs(i - 1) * 8}) rotate(${(i - 1) * 8} 110 70)`}>
          <rect x="62" y="26" width="96" height="64" rx="10" fill="var(--raised)" stroke="var(--line-strong)" />
          <path d="M72 38 110 64 148 38" fill="none" stroke={c} strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" />
        </g>
      ))}
    </svg>
  );
}

/**
 * First run, no mailbox yet: one welcome across the list and the reading pane, with the providers
 * to pick from right away, instead of an empty inbox that looks broken.
 */
export function Welcome() {
  return (
    <section className="welcome" aria-labelledby="welcome-title">
      <header className="welcome-head drag-region">
        <SidebarButton />
      </header>
      <div className="welcome-scroll">
        <div className="welcome-inner">
          <WelcomeArt />
          <h1 id="welcome-title" className="welcome-title display">
            {t("Bring in your mail")}
          </h1>
          <p className="welcome-body">{t("Add the accounts you already have. Your mail stays with your provider; Postern puts it all in one inbox.")}</p>
          <ProviderTiles className="welcome-tiles" onPick={(p) => ui.set({ addMailboxOpen: true, addMailboxProvider: p })} />
          <div className="welcome-pair">
            <Smartphone aria-hidden />
            <span className="welcome-pair-text">{t("Postern on your phone or computer too?")}</span>
            <button type="button" className="btn btn-sm btn-ghost" onClick={() => ui.set({ pairOpen: true })}>
              {t("Connect a device")}
            </button>
          </div>
        </div>
      </div>
    </section>
  );
}
