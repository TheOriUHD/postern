import { describe, expect, it } from "vitest";
import { initialSignup, persistable, progressStep, restore, signupReducer, stepForSession, type SignupEvent, type SignupState } from "../src/lib/signup";
import type { Session } from "../src/lib/types";

function session(over: Partial<Session> = {}): Session {
  return {
    account: { id: "acc_1", email: "a@example.com", name: "A", lang: "en", createdAt: "", operator: false, totpEnabled: false, passkeyCount: 0, recoveryCodesLeft: 0, pendingEmail: null },
    hub: null,
    subscription: null,
    needs: [],
    recommend2fa: true,
    ...over,
  };
}
const hub = (status: "provisioning" | "running" | "failed") => ({ id: "k3x7qmb2pa", url: "https://k3x7qmb2pa.hub.posternmail.app", status, role: "owner" as const, encryptionSet: false, hubUserId: "usr_1" });

const run = (s: SignupState, ...events: SignupEvent[]) => events.reduce(signupReducer, s);

describe("sign-up state machine", () => {
  it("preselects the plan from the URL", () => {
    expect(initialSignup({ plan: "family", period: "year" })).toMatchObject({ plan: "family", period: "year", step: "email" });
    expect(initialSignup({ plan: "bogus", period: null })).toMatchObject({ plan: "plus", period: "month" });
  });

  it("walks the whole flow for a new customer", () => {
    let s = initialSignup({});
    s = run(s, { type: "started", email: "a@example.com", signupId: "su_1" });
    expect(s.step).toBe("code");
    s = run(s, { type: "verified", signupToken: "tok" });
    expect(s.step).toBe("account");
    s = run(s, { type: "session", session: session({ needs: ["plan"] }) });
    expect(s.step).toBe("plan");
    expect(s.signupToken).toBeNull();
    s = run(s, { type: "choose", plan: "family", period: "year" });
    expect(s).toMatchObject({ plan: "family", period: "year", step: "plan" });
    s = run(s, { type: "session", session: session({ hub: hub("provisioning"), needs: ["hub", "encryption"] }) });
    expect(s.step).toBe("hub");
    s = run(s, { type: "session", session: session({ hub: hub("running"), needs: ["encryption"] }) });
    expect(s.step).toBe("encryption");
    s = run(s, { type: "encryptionSet" });
    expect(s.step).toBe("recovery");
    // The session no longer needs encryption, but the recovery key must be saved first.
    s = run(s, { type: "session", session: session({ hub: { ...hub("running"), encryptionSet: true }, needs: [] }) });
    expect(s.step).toBe("recovery");
    s = run(s, { type: "recoverySaved", session: session({ hub: { ...hub("running"), encryptionSet: true }, needs: [] }) });
    expect(s.step).toBe("done");
  });

  it("skips the plan for a family invite", () => {
    let s = initialSignup({ invite: "inv_1" });
    s = run(s, { type: "started", email: "b@example.com", signupId: "su" }, { type: "verified", signupToken: "t" });
    s = run(s, { type: "session", session: session({ hub: { ...hub("running"), role: "member" }, needs: ["encryption"] }) });
    expect(s.step).toBe("encryption");
    expect(progressStep("hub", true)).toBe("encryption");
    expect(progressStep("hub", false)).toBe("plan");
  });

  it("goes back to the email step when the code expires", () => {
    const s = run(initialSignup({}), { type: "started", email: "a@example.com", signupId: "su" }, { type: "expired" });
    expect(s).toMatchObject({ step: "email", notice: "expired", signupId: null, email: "a@example.com" });
  });

  it("lets the person change the address only while waiting for the code", () => {
    const s = run(initialSignup({}), { type: "started", email: "a@example.com", signupId: "su" }, { type: "changeEmail" });
    expect(s.step).toBe("email");
    const t = run(initialSignup({}), { type: "verified", signupToken: "x" });
    expect(t.step).toBe("email");
  });

  it("resumes a returning account at what it still needs", () => {
    expect(stepForSession(session({ needs: ["plan"] }))).toBe("plan");
    expect(stepForSession(session({ hub: hub("failed"), needs: [] }))).toBe("hub");
    expect(stepForSession(session({ hub: hub("running"), needs: ["encryption"] }))).toBe("encryption");
    expect(stepForSession(session({ needs: ["encryption"] }))).toBe("hub");
    expect(stepForSession(session({ hub: hub("running"), needs: [] }))).toBe("done");
  });

  it("keeps only safe fields across a reload", () => {
    const s = run(initialSignup({}), { type: "started", email: "a@example.com", signupId: "su" }, { type: "verified", signupToken: "tok" });
    const saved = JSON.parse(JSON.stringify(persistable(s)));
    expect(Object.keys(saved).sort()).toEqual(["email", "invite", "period", "plan", "signupId", "signupToken", "step"].sort());
    expect(restore(initialSignup({}), saved)).toMatchObject({ step: "account", signupToken: "tok", email: "a@example.com" });
    expect(restore(initialSignup({}), { step: "recovery" }).step).toBe("email");
    expect(restore(initialSignup({}), "garbage").step).toBe("email");
  });
});
