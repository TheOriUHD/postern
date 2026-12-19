import { describe, expect, it } from "vitest";
import { ApiError } from "@postern/core";
import {
  deliverPlusCallback,
  resumePlusSignIn,
  runPlusSignIn,
  type PendingPlusSignIn,
  type PlusBrowserResult,
  type PlusSignInDeps,
} from "./plusSignIn";

const AUTH = { user: { id: "u1" }, device: { id: "d1" }, token: "t", sealedAccountKey: "sealed" } as never;

function memStore() {
  let v: PendingPlusSignIn | null = null;
  return { save: async (p: PendingPlusSignIn) => void (v = p), load: async () => v, clear: async () => void (v = null), peek: () => v };
}

function deps(over: Partial<PlusSignInDeps> & { browser?: (url: string) => Promise<PlusBrowserResult> } = {}) {
  const store = memStore();
  const calls: { url?: string; redeem?: unknown[] } = {};
  const d: PlusSignInDeps = {
    portal: "https://plus.posternmail.app",
    client: "android",
    deviceName: "Pixel 9",
    lang: "de",
    createPkce: async () => ({ verifier: "VER", challenge: "CH", state: "ST" }),
    devicePublicKey: async () => "PK",
    openBrowser: (url) => {
      calls.url = url;
      return over.browser ? over.browser(url) : new Promise(() => undefined);
    },
    closedBrowserCancels: false,
    pending: store,
    redeem: async (...a) => {
      calls.redeem = a;
      return AUTH;
    },
    ...over,
  };
  return { d, store, calls };
}

const HUB = "https://abc.hub.posternmail.app";
const cb = (q: string) => `postern://plus-callback?${q}`;
const tick = () => new Promise((r) => setTimeout(r, 0));

describe("runPlusSignIn", () => {
  it("opens the connect URL and redeems a callback from the browser result", async () => {
    const { d, calls, store } = deps({ browser: async () => ({ kind: "callback", url: cb(`hub=${encodeURIComponent(HUB)}&code=C1&state=ST`) }) });
    const out = await runPlusSignIn(d);
    expect(out).toMatchObject({ kind: "redeemed", hub: HUB });
    expect(calls.redeem).toEqual([HUB, "C1", "VER", null]);
    const u = new URL(calls.url!);
    expect(u.origin + u.pathname).toBe("https://plus.posternmail.app/app/connect");
    expect(Object.fromEntries(u.searchParams)).toMatchObject({ client: "android", device: "Pixel 9", redirect_uri: "postern://plus-callback", code_challenge: "CH", code_challenge_method: "S256", public_key: "PK", state: "ST", lang: "de" });
    expect(store.peek()).toBeNull();
  });

  it("takes a callback delivered as a link while waiting (Android) and ignores the browser closing", async () => {
    const { d } = deps({ browser: async () => ({ kind: "closed" }) });
    const p = runPlusSignIn(d);
    await tick();
    await tick();
    expect(deliverPlusCallback(cb(`hub=${encodeURIComponent(HUB)}&code=C2&state=ST`))).toBe(true);
    expect(await p).toMatchObject({ kind: "redeemed" });
    expect(deliverPlusCallback(cb("state=ST"))).toBe(false);
  });

  it("cancels silently when the iOS sheet closes", async () => {
    const { d } = deps({ browser: async () => ({ kind: "closed" }), closedBrowserCancels: true });
    expect(await runPlusSignIn(d)).toEqual({ kind: "cancelled" });
  });

  it("cancels on abort, and times out", async () => {
    const c = new AbortController();
    const p = runPlusSignIn(deps().d, c.signal);
    await tick();
    c.abort();
    expect(await p).toEqual({ kind: "cancelled" });
    expect(await runPlusSignIn(deps({ timeoutMs: 5 }).d)).toEqual({ kind: "failed", failure: { kind: "timeout" } });
  });

  it("maps callback problems", async () => {
    const run = (url: string) => runPlusSignIn(deps({ browser: async () => ({ kind: "callback", url }) }).d);
    expect(await run(cb(`hub=${encodeURIComponent(HUB)}&code=C&state=XX`))).toEqual({ kind: "failed", failure: { kind: "stateMismatch" } });
    expect(await run(cb("error=access_denied&state=ST"))).toEqual({ kind: "failed", failure: { kind: "denied" } });
    expect(await run(cb(`hub=${encodeURIComponent("https://evil.example.com")}&code=C&state=ST`))).toEqual({ kind: "failed", failure: { kind: "badHub" } });
  });

  it("maps redeem errors: expired, offline, other", async () => {
    const run = (err: unknown) =>
      runPlusSignIn(
        deps({
          browser: async () => ({ kind: "callback", url: cb(`hub=${encodeURIComponent(HUB)}&code=C&state=ST`) }),
          redeem: async () => {
            throw err;
          },
        }).d,
      );
    expect(await run(new ApiError(400, "bad_request" as never, "invalid code"))).toEqual({ kind: "failed", failure: { kind: "expired" } });
    expect(await run(new ApiError(0, "network" as never, "offline"))).toEqual({ kind: "failed", failure: { kind: "offline" } });
    expect(await run(new ApiError(500, "internal" as never, "boom"))).toEqual({ kind: "failed", failure: { kind: "other", message: "boom" } });
  });
});

describe("resumePlusSignIn", () => {
  it("finishes a saved request once, and ignores links without one", async () => {
    const store = memStore();
    const redeem = async () => AUTH;
    expect(await resumePlusSignIn(cb("state=ST"), { pending: store, redeem })).toBeNull();
    await store.save({ state: "S2", verifier: "V", portal: "https://plus.posternmail.app", startedAt: Date.now() });
    const url = cb(`hub=${encodeURIComponent(HUB)}&code=C&state=S2`);
    expect(await resumePlusSignIn(url, { pending: store, redeem })).toMatchObject({ kind: "redeemed", hub: HUB });
    expect(await resumePlusSignIn(url, { pending: store, redeem })).toBeNull();
  });

  it("refuses a saved request older than the timeout", async () => {
    const store = memStore();
    await store.save({ state: "S3", verifier: "V", portal: "https://plus.posternmail.app", startedAt: 0 });
    expect(await resumePlusSignIn(cb("state=S3"), { pending: store, redeem: async () => AUTH, now: () => 16 * 60_000 })).toEqual({ kind: "failed", failure: { kind: "timeout" } });
  });
});
