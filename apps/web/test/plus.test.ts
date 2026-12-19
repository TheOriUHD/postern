import { ApiError, type ApiClient } from "@postern/core";
import type { HubInfo, PlusDeleteAccountRequest, PlusStatus } from "@postern/protocol";
import { createElement } from "react";
import { renderToString } from "react-dom/server";
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";

/**
 * Postern+ in the web app: when the sign-in page offers "Continue with Postern+", what the
 * account section says for each plan state, and the steps of deleting the account (including
 * the Hub asking for a password, a 2FA code or the browser).
 */
const env = vi.hoisted(() => ({ signOut: vi.fn(async () => undefined) }));
vi.mock("../src/app/session", () => ({ useMC: () => ({ api: { plus: {} } }), useSession: () => ({ signOut: env.signOut }) }));
vi.mock("../src/app/client", () => ({ openExternal: vi.fn() }));

import { loadPlusStatus, PlusAccountSection, resetPlusStatusForTests } from "../src/features/plus/PlusAccount";
import { PlusSignInButton } from "../src/features/plus/PlusSignIn";
import { PlusWordmark } from "../src/features/plus/PlusWordmark";
import { plusDate, plusDeleteNext, plusDeletePageUrl, plusLoginAction, plusRows, plusStatusText, type PlusDeleteStep } from "../src/features/plus/model";
import { loadCatalog, setLocale, t } from "../src/lib/i18n";

const PORTAL = "https://plus.posternmail.app";
const auth = (oidc: { name: string } | null): HubInfo["auth"] => ({ password: true, passkeys: false, oidc, registration: "closed" });
const status = (over: Partial<PlusStatus> = {}): PlusStatus => ({ hosted: true, portalUrl: PORTAL, plan: "plus", status: "active", role: "owner", ...over });

afterEach(() => {
  setLocale("en");
  resetPlusStatusForTests();
});

beforeAll(() => loadCatalog("de"));

describe("Continue with Postern+ on the sign-in page", () => {
  it("isn't offered by a self-hosted Hub", () => {
    expect(plusLoginAction(null, "en")).toBeNull();
    expect(plusLoginAction({ auth: auth(null) }, "en")).toBeNull();
    expect(plusLoginAction({ hosted: false, auth: auth({ name: "Authentik" }) }, "en")).toBeNull();
  });

  it("starts the Hub's single sign-on through the portal when the Hub has it", () => {
    expect(plusLoginAction({ hosted: true, plusPortal: PORTAL, auth: auth({ name: "Postern+" }) }, "en")).toEqual({ kind: "oidc" });
  });

  it("otherwise opens the portal's sign-in page, in the UI language", () => {
    expect(plusLoginAction({ hosted: true, plusPortal: PORTAL, auth: auth(null) }, "de")).toEqual({ kind: "portal", url: `${PORTAL}/signin?lang=de` });
    expect(plusLoginAction({ hosted: true, plusPortal: "http://localhost:8790/", auth: auth(null) }, "en")).toEqual({ kind: "portal", url: "http://localhost:8790/signin" });
    // No portal in the Hub's info: the build's (or the default) portal; never an unsafe one.
    expect(plusLoginAction({ hosted: true, auth: auth(null) }, "en", "https://plus.example.test")).toEqual({ kind: "portal", url: "https://plus.example.test/signin" });
    expect(plusLoginAction({ hosted: true, plusPortal: "http://evil.example", auth: auth(null) }, "en")).toEqual({ kind: "portal", url: `${PORTAL}/signin` });
  });

  it("draws the button with the wordmark and its line", () => {
    const html = renderToString(createElement(PlusSignInButton, { onClick: () => undefined }));
    expect(html).toContain("Continue with");
    expect(html).toContain('aria-label="Postern+"');
    expect(html).toContain("We host your Hub. Sign in with your browser.");
    setLocale("de");
    const de = renderToString(createElement(PlusSignInButton, { onClick: () => undefined }));
    expect(de).toContain("Weiter mit");
    expect(de).toContain("Wir hosten deinen Hub. Melde dich im Browser an.");
  });

  it("the wordmark reads Postern+ and colours only the plus", () => {
    const html = renderToString(createElement(PlusWordmark, { size: 20 }));
    expect(html).toMatch(/role="img" aria-label="Postern\+"/);
    expect(html).toContain('class="plus-wordmark-plus"');
    expect(html).toContain("font-size:20px");
  });
});

describe("the account section", () => {
  const d = (iso: string) => plusDate(iso)!;

  it("says what the plan is doing", () => {
    expect(plusStatusText(status({ status: "trial", trialEndsAt: "2027-01-18T00:00:00Z" }))).toBe(`Free trial until ${d("2027-01-18T00:00:00Z")}`);
    expect(plusStatusText(status({ status: "trial" }))).toBe("Free trial");
    expect(plusStatusText(status({ status: "active" }))).toBe("Active");
    expect(plusStatusText(status({ status: "active", periodEndsAt: "2027-02-01T00:00:00Z" }))).toBe(`Active, renews on ${d("2027-02-01T00:00:00Z")}`);
    expect(plusStatusText(status({ status: "past_due" }))).toBe("Payment due");
    expect(plusStatusText(status({ status: "canceled", periodEndsAt: "2027-02-01T00:00:00Z" }))).toBe(`Ends on ${d("2027-02-01T00:00:00Z")}`);
    expect(plusStatusText(status({ status: "canceled" }))).toBe("Plan canceled");
    expect(plusStatusText(status({ status: "read_only" }))).toBe("Read-only");
    expect(d("2027-02-01T12:00:00Z")).toContain("2027");
    expect(plusDate("not a date")).toBeNull();
  });

  it("speaks German with German dates", () => {
    setLocale("de");
    expect(plusStatusText(status({ status: "active", periodEndsAt: "2027-02-01T12:00:00Z" }))).toBe("Aktiv, verlängert sich am 01.02.2027");
    expect(plusStatusText(status({ status: "read_only" }))).toBe("Nur lesen");
    expect(t("Delete your Postern+ account?")).toBe("Dein Postern+-Konto löschen?");
  });

  it("lists plan and status, the family member line and the read-only note", () => {
    const owner = plusRows(status({ plan: "family" }));
    expect(owner.map((r) => r.label)).toEqual(["Plan", "Status"]);
    expect(owner[0]!.value).toBe("Postern+ Family");
    const member = plusRows(status({ plan: "family", role: "member", status: "read_only" }));
    expect(member.map((r) => r.label)).toEqual(["Plan", "Status", "Member of a family plan"]);
    expect(member[1]!.note).toBe("Syncing is paused. Manage your account to continue.");
    setLocale("de");
    expect(plusRows(status())[0]).toEqual({ label: "Tarif", value: "Postern+" });
  });

  it("draws the owner's and the member's buttons", () => {
    const owner = renderToString(createElement(PlusAccountSection, { status: status() }));
    expect(owner).toContain('aria-label="Postern+"');
    expect(owner).toContain("Manage account");
    expect(owner).toContain("Opens your Postern+ account in the browser.");
    expect(owner).toContain("Delete account");
    expect(owner).not.toContain("Leave family plan");
    const member = renderToString(createElement(PlusAccountSection, { status: status({ role: "member", plan: "family" }) }));
    expect(member).toContain("Leave family plan");
    expect(member).toContain("Member of a family plan");
  });

  it("the browser finishes a deletion on the portal's /delete page", () => {
    expect(plusDeletePageUrl({ portalUrl: "https://plus.posternmail.app/" })).toBe("https://plus.posternmail.app/delete");
  });
});

describe("hosted detection", () => {
  const api = (status: () => Promise<PlusStatus>) => ({ plus: { status } }) as unknown as ApiClient;

  it("a self-hosted Hub (404) has no account section", async () => {
    expect(await loadPlusStatus(api(() => Promise.reject(new ApiError(404, "not_found", "Not found"))))).toBeNull();
    expect(await loadPlusStatus(api(() => Promise.reject(new ApiError(405, "invalid_request", "No"))))).toBeNull();
  });

  it("keeps the last known answer while the Hub can't be asked", async () => {
    expect(await loadPlusStatus(api(() => Promise.reject(new ApiError(0, "network", "offline"))))).toBeNull();
    expect(await loadPlusStatus(api(() => Promise.resolve(status())))).toEqual(status());
    expect(await loadPlusStatus(api(() => Promise.reject(new ApiError(0, "network", "offline"))))).toEqual(status());
  });
});

describe("deleting the account", () => {
  const reauth = (password: boolean, message = "Confirm it") => new ApiError(403, "reauth_required", message, { password });
  /** An API that answers each request with the next scripted result, and records the requests. */
  const scripted = (...answers: (Error | string)[]) => {
    const calls: PlusDeleteAccountRequest[] = [];
    return {
      calls,
      deleteAccount: vi.fn(async (req: PlusDeleteAccountRequest) => {
        calls.push(req);
        const a = answers.shift();
        if (a instanceof Error) throw a;
        return { deletesAt: a ?? "2027-01-20T00:00:00Z", manageUrl: `${PORTAL}/delete` };
      }),
    };
  };
  const confirm: PlusDeleteStep = { kind: "confirm" };

  it("deletes right away after a recent sign-in", async () => {
    const api = scripted("2027-01-20T00:00:00Z");
    expect(await plusDeleteNext(api, confirm)).toEqual({ kind: "done", deletesAt: "2027-01-20T00:00:00Z" });
    expect(api.calls).toEqual([{}]);
  });

  it("asks for the password, and again after a wrong one", async () => {
    const api = scripted(reauth(true, "Enter your current password"), reauth(true, "Incorrect password"), "2027-01-20T00:00:00Z");
    const s1 = await plusDeleteNext(api, confirm);
    expect(s1).toEqual({ kind: "stepUp", via: "password" });
    const s2 = await plusDeleteNext(api, s1, { password: "wrong" });
    expect(s2).toEqual({ kind: "stepUp", via: "password", error: "Incorrect password" });
    const s3 = await plusDeleteNext(api, s2, { password: "right one" });
    expect(s3).toEqual({ kind: "done", deletesAt: "2027-01-20T00:00:00Z" });
    expect(api.calls).toEqual([{}, { password: "wrong" }, { password: "right one" }]);
  });

  it("without a password: a 2FA code, then only the browser", async () => {
    const api = scripted(reauth(false), reauth(false, "Incorrect verification code"));
    const s1 = await plusDeleteNext(api, confirm);
    expect(s1).toEqual({ kind: "stepUp", via: "code" });
    const s2 = await plusDeleteNext(api, s1, { code: "123 456" });
    expect(s2).toEqual({ kind: "stepUp", via: "browser", error: "Incorrect verification code" });
    expect(api.calls).toEqual([{}, { code: "123456" }]);
    // Nothing is sent from the browser-only step: the portal finishes it.
    expect(await plusDeleteNext(api, s2)).toBe(s2);
    expect(api.deleteAccount).toHaveBeenCalledTimes(2);
  });

  it("a code that works deletes", async () => {
    const api = scripted(reauth(false), "2027-01-20T00:00:00Z");
    const s1 = await plusDeleteNext(api, confirm);
    expect(await plusDeleteNext(api, s1, { code: "654321" })).toEqual({ kind: "done", deletesAt: "2027-01-20T00:00:00Z" });
  });

  it("other failures end in the error step, in words for a person", async () => {
    const api = scripted(new ApiError(500, "internal", "boom"));
    const s = await plusDeleteNext(api, confirm);
    expect(s.kind).toBe("error");
    expect((s as { message: string }).message).toBe("Something went wrong on your Hub. Try again in a moment.");
  });

  it("a missing password is said in the step-up dialog", async () => {
    const api = scripted(new ApiError(400, "invalid_request", "password is required"));
    const s = await plusDeleteNext(api, { kind: "stepUp", via: "password" }, { password: "" });
    expect(s).toMatchObject({ kind: "stepUp", via: "password" });
    expect((s as { error?: string }).error).toBeTruthy();
  });
});
