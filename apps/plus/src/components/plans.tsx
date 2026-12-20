import { Check } from "lucide-react";
import { useId } from "react";
import { money } from "../lib/format";
import { t } from "../lib/i18n";
import type { Period, Plan, PlanId } from "../lib/types";
import { cx } from "./ui";

export function planName(plans: Plan[] | undefined, id: PlanId | null | undefined): string {
  if (!id) return "";
  return plans?.find((p) => p.id === id)?.name ?? (id === "family" ? "Postern+ Family" : "Postern+");
}

export function PeriodToggle({ period, onChange, plans }: { period: Period; onChange: (p: Period) => void; plans: Plan[] }) {
  const name = useId();
  // Yearly is ten months' price for twelve (API.md plans): say how many months that saves.
  const first = plans[0];
  const months = first ? Math.round(12 - first.prices.year / first.prices.month) : 0;
  return (
    <fieldset className="segmented">
      <legend className="sr-only">{t("Billing period")}</legend>
      {(["month", "year"] as const).map((p) => (
        <label key={p} className={cx("segment", period === p && "is-on")}>
          <input type="radio" name={name} value={p} checked={period === p} onChange={() => onChange(p)} />
          <span>{p === "month" ? t("Monthly") : t("Yearly")}</span>
          {p === "year" && months > 0 && <span className="segment-note">{months === 1 ? t("1 month free") : t("{n} months free", { n: months })}</span>}
        </label>
      ))}
    </fieldset>
  );
}

export function planFeatures(p: Plan): string[] {
  return [
    p.people === 1 ? t("For 1 person") : t("For up to {n} people", { n: p.people }),
    t("Up to {n} mailboxes", { n: p.mailboxes }),
    t("{n} GB of storage", { n: p.storageGb }),
    t("Apps for iPhone, iPad, Mac, Windows, Android and the web"),
    t("Encrypted with your own password"),
  ];
}

/** Radio cards for the plans. */
export function PlanPicker({ plans, plan, period, onChange, trialDays, showTrial = true, current }: { plans: Plan[]; plan: PlanId; period: Period; onChange: (plan: PlanId) => void; trialDays?: number; showTrial?: boolean; current?: { plan: PlanId; period: Period } | null }) {
  const name = useId();
  return (
    <fieldset className="plan-picker">
      <legend className="sr-only">{t("Plan")}</legend>
      {plans.map((p) => {
        const isCurrent = current?.plan === p.id && current.period === period;
        return (
          <label key={p.id} className={cx("plan-card", plan === p.id && "is-on")}>
            <input type="radio" name={name} value={p.id} checked={plan === p.id} onChange={() => onChange(p.id)} />
            <span className="plan-card-head">
              <span className="plan-card-name display">{p.name}</span>
              {isCurrent && <span className="badge badge-accent">{t("Current plan")}</span>}
            </span>
            <span className="plan-card-price">
              <span className="plan-card-amount display tabular">{money(p.prices[period], p.currency)}</span>
              <span className="plan-card-per">{period === "month" ? t("per month") : t("per year")}</span>
            </span>
            {showTrial && trialDays ? <span className="plan-card-trial">{t("{n} days free, no card", { n: trialDays })}</span> : null}
            <ul className="plan-card-features">
              {planFeatures(p).map((f) => (
                <li key={f}>
                  <Check aria-hidden="true" />
                  {f}
                </li>
              ))}
            </ul>
          </label>
        );
      })}
    </fieldset>
  );
}
