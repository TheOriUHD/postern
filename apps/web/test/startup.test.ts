import type { HubInfo } from "@postern/protocol";
import { describe, expect, it } from "vitest";
import { engineFrom, runStartup, type EngineInfo, type SessionStatus, type StartupDeps } from "../src/app/startup";

const hubInfo = (over: Partial<HubInfo> = {}): HubInfo => ({ name: "Home", setupRequired: false, ...over }) as HubInfo;

function harness(over: Partial<StartupDeps> = {}) {
  const log: string[] = [];
  let resolveInfo: (v: HubInfo | null) => void = () => undefined;
  const info = new Promise<HubInfo | null>((r) => (resolveInfo = r));
  const state = { status: "booting" as SessionStatus, engine: undefined as EngineInfo | null | undefined, offlineStart: false, cancelled: false };
  const deps: StartupDeps = {
    info: () => {
      log.push("info:asked");
      return info;
    },
    restore: async () => {
      log.push("restore");
      return true;
    },
    cachedHub: () => null,
    knownEngine: null,
    session: async () => {
      log.push("session");
    },
    start: () => log.push("start"),
    wipe: async () => {
      log.push("wipe");
    },
    applyInfo: () => log.push("applyInfo"),
    isHubUnreachable: () => false,
    isNetworkError: (e) => e === "network",
    ...over,
  };
  const sink = {
    status: (s: SessionStatus) => {
      state.status = s;
      log.push(`status:${s}`);
    },
    hub: () => undefined,
    engine: (e: EngineInfo | null) => {
      state.engine = e;
    },
    offlineStart: (v: boolean) => {
      state.offlineStart = v;
    },
    cancelled: () => state.cancelled,
  };
  return { log, state, run: () => runStartup(deps, sink), answer: (v: HubInfo | null) => resolveInfo(v) };
}

const tick = () => new Promise((r) => setTimeout(r, 0));

describe("app start", () => {
  it("shows the saved mail before the Hub has answered", async () => {
    const h = harness();
    const done = h.run();
    await tick();
    // /info is still pending: the app is already signed in from the saved copy and syncing.
    expect(h.state.status).toBe("signedIn");
    expect(h.state.offlineStart).toBe(true);
    expect(h.log).toEqual(["info:asked", "restore", "status:signedIn", "start"]);
    h.answer(hubInfo());
    await done;
    expect(h.state.offlineStart).toBe(false);
    expect(h.log).toContain("applyInfo");
    expect(h.state.status).toBe("signedIn");
  });

  it("asks the Hub in parallel, not after restoring", async () => {
    const h = harness();
    void h.run();
    expect(h.log[0]).toBe("info:asked");
  });

  it("keeps showing saved mail when the Hub never answers", async () => {
    const h = harness();
    const done = h.run();
    h.answer(null);
    await done;
    expect(h.state.status).toBe("signedIn");
    expect(h.state.offlineStart).toBe(true);
    expect(h.log).not.toContain("applyInfo");
  });

  it("without a saved copy: unreachable when the Hub is silent, session check when it answers", async () => {
    const silent = harness({ restore: async () => false });
    const a = silent.run();
    silent.answer(null);
    await a;
    expect(silent.state.status).toBe("unreachable");

    const fine = harness({ restore: async () => false });
    const b = fine.run();
    fine.answer(hubInfo());
    await b;
    expect(fine.log).toContain("session");
    expect(fine.state.status).toBe("signedIn");

    const out = harness({
      restore: async () => false,
      session: async () => {
        throw new Error("401");
      },
    });
    const c = out.run();
    out.answer(hubInfo());
    await c;
    expect(out.state.status).toBe("signedOut");

    const net = harness({
      restore: async () => false,
      session: async () => {
        throw "network";
      },
    });
    const d = net.run();
    net.answer(hubInfo());
    await d;
    expect(net.state.status).toBe("unreachable");
  });

  it("goes to setup for a fresh Hub, wiping a saved copy that belongs to the old one", async () => {
    const fresh = harness({ restore: async () => false });
    const a = fresh.run();
    fresh.answer(hubInfo({ setupRequired: true }));
    await a;
    expect(fresh.state.status).toBe("setup");

    const stale = harness();
    const b = stale.run();
    stale.answer(hubInfo({ setupRequired: true }));
    await b;
    expect(stale.log).toContain("wipe");
    expect(stale.state.status).toBe("setup");
  });

  it("knows from the last run that this app fetches mail itself, and lets /info correct it", async () => {
    const known: EngineInfo = { hubUrl: "https://mail.example.com", hubHost: "mail.example.com" };
    const h = harness({ knownEngine: known });
    const done = h.run();
    await tick();
    expect(h.state.engine).toEqual(known);
    h.answer(hubInfo());
    await done;
    expect(h.state.engine).toBeNull();
  });

  it("does nothing more once cancelled", async () => {
    const h = harness();
    h.state.cancelled = true;
    const done = h.run();
    h.answer(hubInfo());
    await done;
    expect(h.state.status).toBe("booting");
    expect(h.log).not.toContain("start");
  });

  it("reads the Hub address of a device that fetches mail itself", () => {
    expect(engineFrom(hubInfo())).toBeNull();
    expect(engineFrom({ ...hubInfo(), mode: "engine", hubUrl: "https://mail.example.com/", engineVersion: "1.2" } as HubInfo)).toEqual({ hubUrl: "https://mail.example.com/", hubHost: "mail.example.com", version: "1.2" });
  });
});
