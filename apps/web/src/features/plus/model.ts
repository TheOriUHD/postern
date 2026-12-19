/**
 * Postern+ (the hosted Hub) in the web app, without React: which sign-in the login page leads
 * with, the account section's wording, and the steps of deleting the account.
 * Contract: docs/dev/private/PLUS-CONTRACTS.md; helpers shared by every app: @postern/core plus.ts.
 */
import { ApiError, plusPlanName, plusPortalUrl, plusSignInUrl, plusStepUp } from "@postern/core";
import type { HubInfo, PlusDeleteAccountRequest, PlusDeleteAccountResponse, PlusStatus } from "@postern/protocol";
import { errorText } from "../../lib/errors";
import { getLocale, t } from "../../lib/i18n";

/** The portal configured for this build (VITE_POSTERN_PLUS_URL), else the default. */
export function configuredPortal(): string {
  return plusPortalUrl((import.meta.env.VITE_POSTERN_PLUS_URL as string | undefined) ?? "");
}

/** The UI language as the portal takes it. */
export function plusLang(): "en" | "de" {
  return getLocale().toLowerCase().split("-")[0] === "de" ? "de" : "en";
}

/**
 * What "Continue with Postern+" does on this Hub's sign-in page, or null when the page shouldn't
 * show it. Only a Postern+ Hub offers it: on a self-hosted Hub the button would lead somewhere
 * that has nothing to do with that Hub. A Postern+ Hub signs its users in through the portal
 * (single sign-on, the portal is the identity provider): with it configured, the button starts
 * that sign-in and comes straight back here; without, it opens the portal's sign-in page.
 */
export type PlusLoginAction = { kind: "oidc" } | { kind: "portal"; url: string };

export function plusLoginAction(hub: Pick<HubInfo, "hosted" | "plusPortal" | "auth"> | null | undefined, lang: "en" | "de", fallbackPortal = configuredPortal()): PlusLoginAction | null {
  if (!hub?.hosted) return null;
  if (hub.auth?.oidc) return { kind: "oidc" };
  return { kind: "portal", url: plusSignInUrl(hub.plusPortal ? plusPortalUrl(hub.plusPortal) : fallbackPortal, lang) };
}

/** A date in a sentence: medium style, in the UI language ("Mar 12, 2027" / "12.03.2027"). */
export function plusDate(iso: string | undefined | null): string | null {
  if (!iso) return null;
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return null;
  return new Intl.DateTimeFormat(getLocale(), { dateStyle: "medium" }).format(d);
}

/** The Status row: what the plan is doing right now. */
export function plusStatusText(s: Pick<PlusStatus, "status" | "trialEndsAt" | "periodEndsAt">): string {
  switch (s.status) {
    case "trial": {
      const d = plusDate(s.trialEndsAt);
      return d ? t("Free trial until {date}", { date: d }) : t("Free trial");
    }
    case "active": {
      const d = plusDate(s.periodEndsAt);
      return d ? t("Active, renews on {date}", { date: d }) : t("Active");
    }
    case "past_due":
      return t("Payment due");
    case "canceled": {
      const d = plusDate(s.periodEndsAt);
      return d ? t("Ends on {date}", { date: d }) : t("Plan canceled");
    }
    case "read_only":
      return t("Read-only");
  }
}

/** The account section's rows, in order. */
export function plusRows(s: PlusStatus): { label: string; value: string; note?: string }[] {
  const rows: { label: string; value: string; note?: string }[] = [];
  if (!s.free) rows.push({ label: t("Plan"), value: plusPlanName(s.plan) });
  // While it's free the status only matters when syncing is paused.
  if (!s.free || s.status === "read_only") {
    rows.push({
      label: t("Status"),
      value: plusStatusText(s),
      ...(s.status === "read_only" ? { note: t("Syncing is paused. Manage your account to continue.") } : {}),
    });
  }
  if (s.role === "member") rows.push({ label: t("Member of a family plan"), value: "" });
  return rows;
}

/** The portal page where a forgotten encryption password is reset with the recovery key. */
export function plusEncryptionPageUrl(s: Pick<PlusStatus, "portalUrl">): string {
  return new URL("/encryption", plusPortalUrl(s.portalUrl)).toString();
}

/** The portal page where an account deletion can be finished in the browser. */
export function plusDeletePageUrl(s: Pick<PlusStatus, "portalUrl">): string {
  return new URL("/delete", plusPortalUrl(s.portalUrl)).toString();
}

// ───────────────────────────── deleting the account ──

/**
 * The delete dialog's steps: confirm → (step-up) → done, or an error. The Hub asks for a recent
 * proof of identity (403 reauth_required): a password when the account has one, else a 2FA code
 * or the browser (the portal's /delete page). Asked a second time without a password, only the
 * browser is left.
 */
export type PlusDeleteStep =
  | { kind: "confirm" }
  | { kind: "stepUp"; via: "password" | "code" | "browser"; error?: string }
  | { kind: "done"; deletesAt: string }
  | { kind: "error"; message: string };

export interface PlusDeleteApi {
  deleteAccount(req: PlusDeleteAccountRequest): Promise<PlusDeleteAccountResponse>;
}

/** Sends the request for `step` (with what the user typed) and returns the next step. */
export async function plusDeleteNext(api: PlusDeleteApi, step: PlusDeleteStep, input: { password?: string; code?: string } = {}): Promise<PlusDeleteStep> {
  let req: PlusDeleteAccountRequest = {};
  if (step.kind === "stepUp") {
    if (step.via === "password") req = { password: input.password ?? "" };
    else if (step.via === "code") req = { code: (input.code ?? "").replace(/\s/g, "") };
    else return step; // finished in the browser, nothing to send from here
  }
  try {
    const res = await api.deleteAccount(req);
    return { kind: "done", deletesAt: res.deletesAt };
  } catch (err) {
    const up = plusStepUp(err);
    if (up) {
      if (up.password) return { kind: "stepUp", via: "password", ...(step.kind === "stepUp" && step.via === "password" ? { error: up.message } : {}) };
      // Without a password: a code (or the browser) first; a code that didn't do it leaves the browser.
      if (step.kind === "stepUp" && step.via === "code") return { kind: "stepUp", via: "browser", error: up.message };
      return { kind: "stepUp", via: "code" };
    }
    // A wrong code or password is said in the step-up dialog itself, so the user can try again.
    if (step.kind === "stepUp" && err instanceof ApiError && (err.status === 400 || err.status === 401)) {
      return { ...step, error: errorText(err) };
    }
    return { kind: "error", message: errorText(err) };
  }
}
