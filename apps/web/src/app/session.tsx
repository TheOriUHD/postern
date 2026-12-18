import { ApiError, isHubUnreachableError, type MailClient } from "@postern/core";
import type { AuthResult, HubInfo } from "@postern/protocol";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { clearUndo } from "../lib/undo";
import type { Boot } from "./client";
import { engineFrom, runStartup, type EngineInfo, type SessionStatus } from "./startup";
import { clearLocalTraces, writeLS } from "./ui";

export type { EngineInfo, SessionStatus };

/** Why the app went back to the sign-in page by itself. */
export type SignedOutReason = "expired" | "revoked";

interface SessionValue {
  status: SessionStatus;
  hub: HubInfo | null;
  /** Non-null when this app gets mail straight from the providers: no sign-in, setup or passkey screens; provider sign-in opens externally. */
  engine: EngineInfo | null;
  mc: MailClient;
  fake?: Boot["fake"];
  /** Call after any successful sign-in (login, setup, register, pairing, passkey). */
  signedIn: (result?: AuthResult) => Promise<void>;
  signOut: () => Promise<void>;
  retry: () => void;
  /** Ask again without going back to the start screen (automatic retries). Resolves once answered. */
  recheck: () => Promise<void>;
  /** We are showing cached data and haven't confirmed the session yet. */
  offlineStart: boolean;
  /** Set when the session ended without the user asking (shown on the sign-in page). */
  signedOutReason: SignedOutReason | null;
}

const Ctx = createContext<SessionValue | null>(null);

export function useSession(): SessionValue {
  const v = useContext(Ctx);
  if (!v) throw new Error("useSession outside provider");
  return v;
}

export function useMC(): MailClient {
  return useSession().mc;
}

export function useEngine(): EngineInfo | null {
  return useSession().engine;
}

const ENGINE_KEY = "mc-engine";
/** /info is only needed when nothing is saved on this device; give up after this long instead of ~90 s of retries. */
const INFO_DEADLINE_MS = 20_000;

function readKnownEngine(): EngineInfo | null {
  try {
    const raw = localStorage.getItem(ENGINE_KEY);
    const v = raw ? (JSON.parse(raw) as Partial<EngineInfo>) : null;
    return v && typeof v.hubUrl === "string" && typeof v.hubHost === "string" ? { hubUrl: v.hubUrl, hubHost: v.hubHost, version: v.version } : null;
  } catch {
    return null;
  }
}

function infoWithDeadline(mc: MailClient): Promise<HubInfo | null> {
  const ctrl = new AbortController();
  const timer = setTimeout(() => ctrl.abort(), INFO_DEADLINE_MS);
  return mc.api
    .info(ctrl.signal)
    .catch(() => null)
    .finally(() => clearTimeout(timer));
}

export function SessionProvider({ boot, children }: { boot: Boot; children: ReactNode }) {
  const { mc, fake } = boot;
  const [status, setStatus] = useState<SessionStatus>("booting");
  const [hub, setHub] = useState<HubInfo | null>(null);
  // Decided by the server that serves the app (/info). Remembered between runs so the first
  // frame, painted from the saved copy before /info answers, is already the right kind of app.
  const [engine, setEngineState] = useState<EngineInfo | null>(readKnownEngine);
  const [offlineStart, setOfflineStart] = useState(false);
  const [attempt, setAttempt] = useState(0);
  // Callers of recheck() waiting for the run their attempt started.
  const waiting = useRef<Array<() => void>>([]);
  const [signedOutReason, setSignedOutReason] = useState<SignedOutReason | null>(null);

  const statusRef = useRef(status);
  statusRef.current = status;

  const setEngine = useCallback((e: EngineInfo | null) => {
    setEngineState((prev) => (prev?.hubUrl === e?.hubUrl && prev?.version === e?.version ? prev : e));
    writeLS(ENGINE_KEY, e ? JSON.stringify(e) : null);
  }, []);

  useEffect(() => {
    let cancelled = false;
    const answered = waiting.current;
    waiting.current = [];
    void runStartup(
      {
        info: () => infoWithDeadline(mc),
        restore: () => mc.restore(),
        cachedHub: () => mc.store.getSingleton("hub"),
        knownEngine: readKnownEngine(),
        session: () =>
          mc.api.auth.session().then((s) => {
            mc.zeroAccess.setUser(s.user);
            return s;
          }),
        start: () => void mc.start(),
        wipe: () => mc.wipe(),
        applyInfo: (info) => mc.sync.applyInfo(info),
        isHubUnreachable: isHubUnreachableError,
        isNetworkError: (err) => err instanceof ApiError && err.isNetwork,
      },
      { status: setStatus, hub: setHub, engine: setEngine, offlineStart: setOfflineStart, cancelled: () => cancelled },
    ).finally(() => answered.forEach((done) => done()));
    return () => {
      cancelled = true;
    };
  }, [mc, attempt, setEngine]);

  // Session lost (401 on an authed call, revoked device, WS unauthorized).
  useEffect(() => {
    const lost = (reason: SignedOutReason) => () => {
      // Several of these can fire for one lost session (a 401 and the socket closing): act once.
      if (statusRef.current !== "signedIn") return;
      statusRef.current = "signedOut";
      setSignedOutReason(reason);
      clearUndo();
      clearLocalTraces();
      void mc.wipe();
      setStatus("signedOut");
    };
    const a = mc.sync.events.on("unauthorized", lost("expired"));
    const b = mc.sync.events.on("revoked", lost("revoked"));
    const c = mc.api.events.on("unauthorized", lost("expired"));
    return () => {
      a();
      b();
      c();
    };
  }, [mc]);

  // Keep hub info fresh from bootstrap.
  useEffect(
    () =>
      mc.store.subscribe("hub", () => {
        const next = mc.store.getSingleton("hub");
        setHub(next);
        // Sticky: a bootstrap may mirror the Hub's own info (mode "hub") through the device.
        const eng = engineFrom(next);
        if (eng) setEngine(eng);
      }),
    [mc, setEngine],
  );

  const signedIn = useCallback(
    async (result?: AuthResult) => {
      if (result?.token) mc.api.setToken(result.token);
      if (result?.user) mc.zeroAccess.setUser(result.user);
      setHub((h) => (h ? { ...h, setupRequired: false } : h));
      setSignedOutReason(null);
      setStatus("signedIn");
      await mc.start();
    },
    [mc],
  );

  const signOut = useCallback(async () => {
    await mc.logout();
    clearUndo();
    clearLocalTraces();
    setSignedOutReason(null);
    setStatus("signedOut");
  }, [mc]);

  const retry = useCallback(() => {
    // Back to the start screen with its spinner, so "Try again" visibly does something.
    setStatus("booting");
    setAttempt((n) => n + 1);
  }, []);

  const recheck = useCallback(
    () =>
      new Promise<void>((resolve) => {
        waiting.current.push(resolve);
        setAttempt((n) => n + 1);
      }),
    [],
  );

  const value = useMemo<SessionValue>(
    () => ({ status, hub, engine, mc, fake, signedIn, signOut, retry, recheck, offlineStart, signedOutReason }),
    [status, hub, engine, mc, fake, signedIn, signOut, retry, recheck, offlineStart, signedOutReason],
  );
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}
