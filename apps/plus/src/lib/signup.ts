/**
 * The sign-up flow as a state machine (pure, so it can be tested without a browser):
 * email → code → account → plan → hub → encryption → recovery → done.
 * A family invite skips the plan; someone who signed up earlier and comes back resumes at
 * whatever their session still needs.
 */
import type { Period, PlanId, Session } from "./types";

/** sessionStorage key for the sign-up in progress. */
export const SIGNUP_STORE = "postern-plus-signup";

export type SignupStep = "email" | "code" | "account" | "plan" | "hub" | "encryption" | "recovery" | "done";

export interface SignupState {
  step: SignupStep;
  email: string;
  signupId: string | null;
  signupToken: string | null;
  invite: string | null;
  plan: PlanId;
  period: Period;
  /** Set when the code expired or was tried too often: shown on the email step. */
  notice: "expired" | null;
}

export type SignupEvent =
  | { type: "started"; email: string; signupId: string }
  | { type: "verified"; signupToken: string }
  | { type: "session"; session: Session }
  | { type: "choose"; plan: PlanId; period: Period }
  | { type: "encryptionSet" }
  | { type: "recoverySaved"; session: Session | null }
  | { type: "changeEmail" }
  | { type: "expired" };

export function initialSignup(opts: { plan?: string | null; period?: string | null; invite?: string | null; email?: string }): SignupState {
  return {
    step: "email",
    email: opts.email ?? "",
    signupId: null,
    signupToken: null,
    invite: opts.invite || null,
    plan: opts.plan === "family" ? "family" : "plus",
    period: opts.period === "year" ? "year" : "month",
    notice: null,
  };
}

/** Which step a signed-in account is at, from what its session still needs. */
export function stepForSession(session: Session): SignupStep {
  const needs = session.needs ?? [];
  if (needs.includes("plan")) return "plan";
  if (needs.includes("hub")) return "hub";
  if (session.hub && session.hub.status !== "running") return "hub";
  if (needs.includes("encryption")) return session.hub ? "encryption" : "hub";
  return "done";
}

export function signupReducer(state: SignupState, event: SignupEvent): SignupState {
  switch (event.type) {
    case "started":
      return { ...state, step: "code", email: event.email, signupId: event.signupId, signupToken: null, notice: null };
    case "verified":
      if (state.step !== "code") return state;
      return { ...state, step: "account", signupToken: event.signupToken };
    case "session": {
      // The recovery key must be saved before anything moves on, even though the session
      // no longer "needs" encryption once it is set.
      if (state.step === "recovery") return state;
      const next = stepForSession(event.session);
      // Waiting for the Hub can end in encryption or done; never go back to earlier steps.
      return { ...state, step: next, signupId: null, signupToken: null };
    }
    case "choose":
      return { ...state, plan: event.plan, period: event.period };
    case "encryptionSet":
      return state.step === "encryption" ? { ...state, step: "recovery" } : state;
    case "recoverySaved":
      if (state.step !== "recovery") return state;
      return { ...state, step: event.session ? afterRecovery(event.session) : "done" };
    case "changeEmail":
      if (state.step !== "code") return state;
      return { ...state, step: "email", signupId: null, notice: null };
    case "expired":
      return { ...state, step: "email", signupId: null, signupToken: null, notice: "expired" };
  }
}

function afterRecovery(session: Session): SignupStep {
  const s = stepForSession(session);
  return s === "encryption" ? "done" : s;
}

/** What survives a reload (sessionStorage): never passwords or keys. */
export function persistable(s: SignupState): Partial<SignupState> {
  return { email: s.email, signupId: s.signupId, signupToken: s.signupToken, invite: s.invite, plan: s.plan, period: s.period, step: s.step === "code" || s.step === "account" ? s.step : undefined };
}

export function restore(base: SignupState, saved: unknown): SignupState {
  if (!saved || typeof saved !== "object") return base;
  const s = saved as Partial<SignupState>;
  const out: SignupState = { ...base };
  if (typeof s.email === "string") out.email = s.email;
  if (!base.invite && typeof s.invite === "string") out.invite = s.invite;
  if (s.step === "code" && typeof s.signupId === "string") {
    out.step = "code";
    out.signupId = s.signupId;
  } else if (s.step === "account" && typeof s.signupToken === "string") {
    out.step = "account";
    out.signupToken = s.signupToken;
  }
  return out;
}

/** Steps shown in the progress list (a family invite has no plan step). */
export function visibleSteps(invite: boolean): SignupStep[] {
  return invite ? ["email", "account", "encryption", "done"] : ["email", "account", "plan", "encryption", "done"];
}

/** Maps every step to the progress entry it belongs to. */
export function progressStep(step: SignupStep, invite: boolean): SignupStep {
  if (step === "code") return "email";
  if (step === "hub" || step === "plan") return invite ? "encryption" : "plan";
  if (step === "recovery") return "encryption";
  return step;
}
