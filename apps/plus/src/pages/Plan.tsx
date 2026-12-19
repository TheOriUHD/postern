import { useState } from "react";
import { Link, useNavigate } from "react-router";
import { useSession, useSignedIn } from "../app/session";
import { actionError, useStepUp } from "../app/stepup";
import { PeriodToggle, PlanPicker, planName } from "../components/plans";
import { SubStatusBadge, subSummary } from "../components/status";
import { Alert, Button, Dialog, Facts, PageHeader, Section } from "../components/ui";
import { api } from "../lib/api";
import { date, money, perPeriod, periodLabel } from "../lib/format";
import { t } from "../lib/i18n";
import type { Period, PlanId, Subscription } from "../lib/types";

export function PlanPage() {
  const { hub, subscription: sub, config } = useSignedIn();
  const { session, setSession } = useSession();
  const stepUp = useStepUp();
  const navigate = useNavigate();
  const [plan, setPlan] = useState<PlanId>(sub?.plan ?? "plus");
  const [period, setPeriod] = useState<Period>(sub?.period ?? "month");
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [confirmCancel, setConfirmCancel] = useState(false);

  const member = hub?.role === "member";
  const update = (s: Subscription) => session && setSession({ ...session, subscription: s });

  if (!sub) {
    return (
      <>
        <PageHeader title={t("Plan")} />
        <Section title={t("No plan yet")} description={t("Choose a plan to get your own Hub. The first {n} days are free.", { n: config.trialDays })}>
          <Link className="btn btn-primary" to="/signup">
            {t("Choose a plan")}
          </Link>
        </Section>
      </>
    );
  }

  const current = config.plans.find((p) => p.id === sub.plan);
  const subscribed = (sub.status === "active" || sub.status === "past_due") && !!sub.paymentMethod;
  const canSubscribe = sub.status === "trial" || sub.status === "read_only" || sub.status === "canceled" || (sub.status === "active" && !sub.paymentMethod);
  const ending = sub.cancelAtPeriodEnd || sub.status === "canceled";

  const run = async (key: string, fn: () => Promise<void>) => {
    setBusy(key);
    setError(null);
    setNotice(null);
    try {
      await fn();
    } catch (e) {
      const text = actionError(e);
      if (text) setError(text);
    } finally {
      setBusy(null);
    }
  };

  const unchanged = plan === sub.plan && period === sub.period;

  return (
    <>
      <PageHeader title={t("Plan")} description={member ? t("You're part of a Postern+ Family plan. Its owner manages the plan and billing.") : undefined} />
      {error && !confirmCancel && <Alert kind="error">{error}</Alert>}
      {notice && <Alert kind="success">{notice}</Alert>}

      <Section title={planName(config.plans, sub.plan)} actions={<SubStatusBadge status={sub.status} />}>
        <p className="muted">{subSummary(sub)}</p>
        <Facts
          items={[
            [t("Billing period"), periodLabel(sub.period)],
            ...(current ? ([[t("Price"), perPeriod(current.prices[sub.period], current.currency, sub.period)]] as [string, string][]) : []),
            ...(sub.coupon ? ([[t("Discount"), t("{code}: {n}% off", { code: sub.coupon.code, n: sub.coupon.percentOff })]] as [string, string][]) : []),
            ...(sub.status === "trial" && sub.trialEndsAt ? ([[t("Trial ends"), date(sub.trialEndsAt)]] as [string, string][]) : []),
            ...(sub.nextCharge && !member ? ([[t("Next charge"), t("{amount} on {date}", { amount: money(sub.nextCharge.amount, sub.nextCharge.currency), date: date(sub.nextCharge.at) })]] as [string, string][]) : []),
            ...(sub.plan === "family" ? ([[t("People"), t("{used} of {max}", { used: sub.members, max: sub.seats })]] as [string, string][]) : []),
          ]}
        />
        {!member && sub.status === "past_due" && (
          <Link className="btn btn-primary" to="/billing">
            {t("Update payment method")}
          </Link>
        )}
        {!member && ending && sub.status !== "read_only" && sub.status !== "deleted" && (
          <div className="button-row">
            <Button
              variant="primary"
              busy={busy === "resume"}
              onClick={() =>
                run("resume", async () => {
                  update(await api.post<Subscription>("/api/subscription/resume"));
                  setNotice(t("Your plan continues. Nothing else changes."));
                })
              }
            >
              {t("Keep my plan")}
            </Button>
          </div>
        )}
      </Section>

      {!member && sub.status !== "deleted" && (
        <Section
          title={canSubscribe ? t("Subscribe") : t("Change plan")}
          description={
            canSubscribe
              ? config.beta
                ? t("Postern+ is free during the beta: you add a card, nothing is charged.")
                : t("Pick a plan and period, then add a card on the next page.")
              : t("Changes apply right away. The price is adjusted for the rest of the current period.")
          }
        >
          <div className="stack">
            <PeriodToggle period={period} onChange={setPeriod} plans={config.plans} />
            <PlanPicker plans={config.plans} plan={plan} period={period} onChange={setPlan} showTrial={false} current={{ plan: sub.plan, period: sub.period }} />
            <div className="button-row">
              {canSubscribe ? (
                <Button
                  variant="primary"
                  busy={busy === "checkout"}
                  onClick={() =>
                    run("checkout", async () => {
                      const { url } = await api.post<{ url: string }>("/api/subscription/checkout", { plan, period });
                      navigate(url);
                    })
                  }
                >
                  {t("Continue to payment")}
                </Button>
              ) : (
                <Button
                  variant="primary"
                  disabled={unchanged || !subscribed}
                  busy={busy === "change"}
                  onClick={() =>
                    run("change", async () => {
                      update(await api.post<Subscription>("/api/subscription/change", { plan, period }));
                      setNotice(t("Your plan is now {plan}, billed {period}.", { plan: planName(config.plans, plan), period: periodLabel(period).toLowerCase() }));
                    })
                  }
                >
                  {unchanged ? t("This is your current plan") : t("Switch plan")}
                </Button>
              )}
            </div>
          </div>
        </Section>
      )}

      {!member && !ending && (sub.status === "trial" || sub.status === "active" || sub.status === "past_due") && (
        <Section title={sub.status === "trial" ? t("End your trial") : t("Cancel your plan")} description={sub.status === "trial" ? t("Your Hub becomes read-only now. You can still sign in and export your data for 14 days.") : t("Your plan keeps working until the end of the period you paid for. Then your Hub is read-only for 14 days before it is deleted.")}>
          <Button variant="danger" onClick={() => setConfirmCancel(true)}>
            {sub.status === "trial" ? t("End trial") : t("Cancel plan")}
          </Button>
        </Section>
      )}

      <Dialog open={confirmCancel} onClose={() => (setConfirmCancel(false), setError(null))} title={sub.status === "trial" ? t("End your trial now?") : t("Cancel your plan?")}>
        <div className="stack">
          {error && <Alert kind="error">{error}</Alert>}
          <p>
            {sub.status === "trial"
              ? t("Your Hub stops syncing mail right away. You can subscribe again any time in the next 14 days.")
              : sub.periodEndsAt
                ? t("Everything keeps working until {date}. You can change your mind until then.", { date: date(sub.periodEndsAt) })
                : t("You can change your mind until the period ends.")}
          </p>
          <div className="dialog-actions">
            <Button onClick={() => setConfirmCancel(false)}>{t("Keep my plan")}</Button>
            <Button
              variant="danger"
              busy={busy === "cancel"}
              onClick={() =>
                run("cancel", async () => {
                  const s = await stepUp((cred) => api.post<Subscription>("/api/subscription/cancel", cred));
                  update(s);
                  setConfirmCancel(false);
                  setNotice(sub.status === "trial" ? t("Your trial has ended. Your Hub is read-only.") : t("Your plan is cancelled. It ends on {date}.", { date: date(s.periodEndsAt) }));
                })
              }
            >
              {sub.status === "trial" ? t("End trial") : t("Cancel plan")}
            </Button>
          </div>
        </div>
      </Dialog>
    </>
  );
}
