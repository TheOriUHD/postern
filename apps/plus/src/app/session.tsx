import { createContext, useCallback, useContext, useEffect, useMemo, useState, useSyncExternalStore, type ReactNode } from "react";
import { api, ApiError, onUnauthorized } from "../lib/api";
import { clearHintCookie } from "../lib/cookies";
import { getLang, isLang, onLangChange, savedLang, setLang } from "../lib/i18n";
import type { Config, Lang, Session } from "../lib/types";

interface SessionContext {
  config: Config | null;
  /** null: signed out. undefined: still checking. */
  session: Session | null | undefined;
  /** The config couldn't be loaded (the service is down). */
  bootError: unknown;
  setSession: (s: Session | null) => void;
  refresh: () => Promise<Session | null>;
  signOut: () => Promise<void>;
  lang: Lang;
  changeLang: (l: Lang) => void;
  retryBoot: () => void;
}

const Ctx = createContext<SessionContext | null>(null);

/** Billing is off: nothing about plans, trials or payment is shown. */
export function useFree(): boolean {
  return useSession().config?.billing === false;
}

export function useLang(): Lang {
  return useSyncExternalStore(onLangChange, getLang, getLang);
}

export function SessionProvider({ children }: { children: ReactNode }) {
  const [config, setConfig] = useState<Config | null>(null);
  const [session, setSessionState] = useState<Session | null | undefined>(undefined);
  const [bootError, setBootError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);
  const lang = useLang();

  const setSession = useCallback((s: Session | null) => {
    setSessionState(s);
    // The account's language wins unless the person picked one in this browser.
    if (s && !savedLang() && isLang(s.account.lang) && !new URLSearchParams(location.search).get("lang")) setLang(s.account.lang);
  }, []);

  const refresh = useCallback(async () => {
    try {
      const s = await api.get<Session>("/api/session", { quiet401: true });
      setSession(s);
      return s;
    } catch (e) {
      if (ApiError.is(e) && e.status === 401) {
        setSession(null);
        return null;
      }
      throw e;
    }
  }, [setSession]);

  useEffect(() => {
    let live = true;
    setBootError(null);
    Promise.all([api.get<Config>("/api/config"), api.get<Session>("/api/session", { quiet401: true }).catch((e) => (ApiError.is(e) && e.status === 401 ? null : Promise.reject(e)))])
      .then(([c, s]) => {
        if (!live) return;
        setConfig(c);
        setSession(s);
      })
      .catch((e) => live && setBootError(e));
    return () => {
      live = false;
    };
  }, [attempt, setSession]);

  // A 401 anywhere means the session ended: the guard sends the person to sign in.
  useEffect(() => onUnauthorized(() => setSessionState(null)), []);

  const signOut = useCallback(async () => {
    try {
      await api.post("/api/signout", {}, { quiet401: true });
    } catch {
      /* signed out locally either way */
    }
    clearHintCookie();
    setSessionState(null);
  }, []);

  const changeLang = useCallback(
    (l: Lang) => {
      setLang(l, true);
      if (session) void api.patch("/api/account", { lang: l }).catch(() => undefined);
    },
    [session],
  );

  const value = useMemo<SessionContext>(
    () => ({ config, session, bootError, setSession, refresh, signOut, lang, changeLang, retryBoot: () => setAttempt((n) => n + 1) }),
    [config, session, bootError, setSession, refresh, signOut, lang, changeLang],
  );
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useSession(): SessionContext {
  const c = useContext(Ctx);
  if (!c) throw new Error("useSession outside SessionProvider");
  return c;
}

/** Inside RequireSession: the session is there. */
export function useSignedIn(): Session & { setSession: (s: Session | null) => void; refresh: () => Promise<Session | null>; config: Config } {
  const { session, setSession, refresh, config } = useSession();
  if (!session || !config) throw new Error("useSignedIn outside RequireSession");
  return { ...session, setSession, refresh, config };
}
