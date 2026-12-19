import { ArrowRight } from "lucide-react";
import { Link } from "react-router";
import { useLoad } from "../app/hooks";
import { useFree, useSignedIn } from "../app/session";
import { Downloads, OpenWebApp } from "../components/downloads";
import { LockedNotice } from "../components/encryption";
import { planName } from "../components/plans";
import { HubStatusBadge, SubStatusBadge, subSummary } from "../components/status";
import { Alert, Facts, PageHeader, Section } from "../components/ui";
import { api } from "../lib/api";
import { bytes, count, money, date } from "../lib/format";
import { t } from "../lib/i18n";
import type { Encryption } from "../lib/types";

export function OverviewPage() {
  const { account, hub, subscription: sub, needs, config } = useSignedIn();
  const enc = useLoad<Encryption | null>(() => (hub?.status === "running" && hub.encryptionSet ? api.get<Encryption>("/api/encryption") : Promise.resolve(null)), [hub?.status, hub?.encryptionSet]);
  const plan = config.plans.find((p) => p.id === sub?.plan);
  const free = useFree();
  const first = account.name ? account.name.split(" ")[0] : "";

  return (
    <>
      <PageHeader title={first ? t("Hi {name}", { name: first }) : t("Your Postern+ account")} description={account.email} />

      {needs.length > 0 && (
        <Alert kind="info" title={t("Finish setting up")}>
          <p>{needs.includes("plan") ? (free ? t("Set up your own Hub to get started.") : t("Choose a plan to get your own Hub.")) : needs.includes("hub") ? t("Your Hub is starting.") : t("Choose your encryption password so your Hub can start syncing mail.")}</p>
          <Link className="btn btn-primary btn-sm" to="/signup">
            {t("Continue setup")}
            <ArrowRight aria-hidden="true" />
          </Link>
        </Alert>
      )}

      {enc.data?.locked && (
        <LockedNotice
          action={
            <Link className="btn btn-sm" to="/encryption">
              {t("Unlock")}
            </Link>
          }
        />
      )}

      <div className={free ? "stack" : "grid-2"}>
        {!free && (
          <Section
            title={t("Plan")}
            actions={
              <Link className="btn btn-sm" to="/plan">
                {hub?.role === "member" ? t("Details") : t("Manage")}
              </Link>
            }
          >
            {sub ? (
              <>
                <p className="lead">
                  <span className="display">{planName(config.plans, sub.plan)}</span> <SubStatusBadge status={sub.status} />
                </p>
                <p className="muted">{subSummary(sub)}</p>
                {sub.nextCharge && hub?.role !== "member" && (
                  <p className="muted">{t("Next charge: {amount} on {date}", { amount: money(sub.nextCharge.amount, sub.nextCharge.currency), date: date(sub.nextCharge.at) })}</p>
                )}
              </>
            ) : (
              <p className="muted">{t("No plan yet.")}</p>
            )}
          </Section>
        )}

        <Section title={t("Your Hub")} actions={hub && <HubStatusBadge status={hub.status} />}>
          {hub ? (
            <div className="stack">
              <p className="muted">{t("Your Hub syncs your mailboxes, sends notifications and keeps your apps in step. It runs only for you.")}</p>
              <p className="mono small break">{(config.webmailUrl ?? hub.url).replace(/^https?:\/\//, "")}</p>
              <div className="button-row">
                <OpenWebApp disabled={hub.status !== "running" || !hub.encryptionSet} />
              </div>
            </div>
          ) : (
            <p className="muted">{t("You don't have a Hub yet.")}</p>
          )}
        </Section>
      </div>

      {sub && plan && (
        <Section title={t("Usage")}>
          <Facts
            items={[
              [t("Mailboxes"), t("{used} of {max}", { used: count(sub.usage.mailboxes), max: count(plan.mailboxes) })],
              [t("Storage"), t("{used} of {max}", { used: bytes(sub.usage.storageBytes), max: bytes(plan.storageGb * 1e9) })],
              ...(sub.plan === "family" ? ([[t("People"), t("{used} of {max}", { used: count(sub.members), max: count(sub.seats) })]] as [string, string][]) : []),
            ]}
          />
        </Section>
      )}

      <Section title={t("Get the apps")} description={t("Choose “Continue with Postern+” in the app and sign in with your browser.")}>
        <Downloads config={config} />
      </Section>
    </>
  );
}
