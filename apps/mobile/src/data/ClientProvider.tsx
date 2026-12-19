import { MailClient, type Persistence } from "@postern/core";
import type { AuthResult } from "@postern/protocol";
import * as Notifications from "expo-notifications";
import { createContext, use, useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from "react";

import { clearAttachmentCache, pruneAttachmentCache } from "@/lib/attachmentCache";
import { CLIENT_KIND } from "@/lib/device";
import { acceptSealedAccountKey, forgetDeviceKeys, registerDeviceKey, saveUnlockConfig } from "@/lib/deviceKeys";
import { t } from "@/lib/i18n";
import { clearLocalDrafts, dropForeignLocalDrafts } from "@/lib/localDrafts";
import { clearSession, loadSession, saveSession, type StoredSession } from "@/lib/session";
import { disconnectWatch, publishPhoneState } from "@/lib/watch";

import { authAwareSocketFactory } from "./authSocket";
import { createDemoClient, disposeDemo } from "./demo";
import {
  connectRoute,
  ENGINE_UNAVAILABLE,
  engineAnswers,
  engineAvailable,
  engineData,
  engineHealth,
  FIRST_START_TIMEOUT_MS,
  hubApi,
  hubFallback,
  hubTokenValid,
  isSignedOutRoute,
  LAUNCH_START_TIMEOUT_MS,
  revokeAtHub,
  stopEngine,
  wipeEngine,
  type ClientRoute,
} from "./engine";
import { hydratePrefs, resetPrefs } from "./prefs";
import { onBeforeForeground, rnLifecycle } from "./rnLifecycle";
import { SQLitePersistence } from "./sqlitePersistence";

export type { ClientRoute } from "./engine";

type HubSession = Extract<StoredSession, { mode: "hub" }>;

export type SessionState =
  | { status: "loading" }
  | { status: "signedOut"; notice?: string }
  /**
   * `route` is null in demo mode. In direct mode `route.baseUrl` is "" until the
   * mail service on this device has started; saved mail is on screen meanwhile.
   */
  | { status: "signedIn"; session: StoredSession; client: MailClient; route: ClientRoute | null };

interface ClientContextValue {
  state: SessionState;
  /** Store a session obtained from app-login or pairing and start syncing. */
  signIn(hubUrl: string, auth: AuthResult, hubName?: string): Promise<void>;
  startDemo(): Promise<void>;
  /** Revoke the session on the Hub (when reachable) and wipe local data. */
  signOut(opts?: { notice?: string; remote?: boolean }): Promise<void>;
  /**
   * While mail is shown through the Hub because it could not be loaded on this
   * device: try the device again. Resolves true when that worked.
   */
  retryOnDevice(): Promise<boolean>;
}

const ClientContext = createContext<ClientContextValue | null>(null);

const REVOKED_NOTICE = t("This device was signed out from another device. Mail saved on it has been removed.");
const ENDED_NOTICE = t("Your session has ended. Please sign in again.");
/** How often a Hub fallback retries the in-app engine when the app comes to the foreground. */
const RETRY_DIRECT_MS = 60_000;
/** Two engine restarts within this window → give up on direct mode until the next retry. */
const RECOVER_WINDOW_MS = 30_000;

/**
 * One cache per route: thread IDs are local to each engine (DIRECT-MODE.md §4)
 * and the change-feed cursors differ, so the in-app engine's cache must never
 * be mixed with the Hub's.
 */
const DB_NAMES: Record<ClientRoute["mode"], string> = { hub: "mailclient.db", direct: "mailclient-direct.db" };
const persistences = new Map<ClientRoute["mode"], Persistence>();
function persistence(mode: ClientRoute["mode"]): Persistence {
  let p = persistences.get(mode);
  if (!p) {
    p = new SQLitePersistence(DB_NAMES[mode]);
    persistences.set(mode, p);
  }
  return p;
}
const allModes = Object.keys(DB_NAMES) as ClientRoute["mode"][];

/**
 * Zero-access (docs/dev/ZERO-ACCESS.md): the push handler can unlock the Hub without the app, and
 * the Hub learns this device's key (pushes are sealed to it). Best effort; done again at launch.
 */
function prepareDeviceKeys(session: HubSession): void {
  void saveUnlockConfig(session);
  void registerDeviceKey(session, hubApi(session));
}

/** Set by the provider: the server closed the WebSocket because the session ended. */
let onSessionClosed: ((code: number) => void) | null = null;

/**
 * The client for a route. A direct route without an address yet (`baseUrl` "")
 * gives a deferred client: it restores and shows saved mail at once, and its
 * requests wait until `retarget()` supplies the address of the in-app engine.
 */
function createClient(route: ClientRoute): MailClient {
  const hub = route.mode === "hub";
  return new MailClient({
    baseUrl: route.baseUrl,
    client: CLIENT_KIND,
    auth: { kind: "bearer", token: route.token || null },
    // Talking to the Hub itself ("through your Hub"): pass Cloudflare Access too. The
    // in-app engine adds it on its own Hub traffic; the local engine URL needs none.
    edgeHeaders: hub ? route.edgeHeaders : undefined,
    persistence: persistence(route.mode),
    lifecycle: rnLifecycle(),
    deferred: !hub && !route.baseUrl,
    socketFactory: authAwareSocketFactory((code) => onSessionClosed?.(code), hub ? route.edgeHeaders : undefined),
  });
}

/** Starts the in-app engine (or falls back to the Hub) and prepares the matching cache. */
async function resolveRoute(session: HubSession, timeoutMs: number): Promise<ClientRoute> {
  const { route, freshData } = await connectRoute(session, { timeoutMs });
  // A new engine database means new thread IDs: the old direct-mode cache is stale.
  if (route.mode === "direct" && freshData) await persistence("direct").clear().catch(() => undefined);
  return route;
}

// Whether the mail service on this device is (re)starting. Kept outside React state so the
// one line that shows it re-renders, not every screen that uses the client.
let starting = false;
const startingListeners = new Set<() => void>();
function setStarting(next: boolean): void {
  if (starting === next) return;
  starting = next;
  for (const l of [...startingListeners]) l();
}
const subscribeStarting = (cb: () => void) => {
  startingListeners.add(cb);
  return () => {
    startingListeners.delete(cb);
  };
};
const getStarting = () => starting;

/**
 * A client that was replaced: stopped already, and now emptied (after the new one has rendered),
 * so the save core runs on every trip to the background finds nothing to write (`persistNow`
 * returns early without a user). Its cache on disk is left as it is.
 */
function retire(client: MailClient, delayMs = 1000): void {
  setTimeout(() => client.store.reset(), delayMs);
}

export function ClientProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<SessionState>({ status: "loading" });
  const clientRef = useRef<MailClient | null>(null);
  const sessionRef = useRef<StoredSession | null>(null);
  const routeRef = useRef<ClientRoute | null>(null);
  /** The engine is being started or restarted: one at a time. */
  const busy = useRef(false);
  const lastRecover = useRef(0);
  const lastRetry = useRef(0);

  const attach = useCallback(async (session: StoredSession, route: ClientRoute | null, client: MailClient) => {
    const previous = clientRef.current;
    previous?.stop();
    clientRef.current = client;
    sessionRef.current = session;
    routeRef.current = route;
    // Saved mail first: the inbox renders at once (and offline) while sync catches up.
    await client.restore();
    if (clientRef.current !== client) return; // superseded meanwhile
    setState({ status: "signedIn", session, client, route });
    // A deferred client only notes this; it connects once it has an address.
    void client.start();
    // A stopped client still saves its store when the app leaves the foreground (core keeps that
    // listener). Empty the replaced one once the new one is on screen, so it can never write its
    // old lists over the cache the new client uses.
    if (previous && previous !== client) retire(previous);
  }, []);

  const signOut = useCallback(async (opts: { notice?: string; remote?: boolean } = {}) => {
    const client = clientRef.current;
    const session = sessionRef.current;
    const route = routeRef.current;
    clientRef.current = null;
    sessionRef.current = null;
    routeRef.current = null;
    setStarting(false);
    setState({ status: "signedOut", notice: opts.notice });
    await clearSession().catch(() => undefined);
    // Zero-access: the device key, the account key and what the push handler needed go too.
    await forgetDeviceKeys();
    // The Apple Watch signs out with its phone: the watch forgets its token, and its device sign-in
    // is revoked when this one is left deliberately. (A Hub with companion devices also ends the
    // watch's session with the phone's; an older Hub keeps a paired watch until it is revoked.)
    await disconnectWatch(opts.remote !== false && session?.mode === "hub" ? session : null).catch(() => undefined);
    publishPhoneState(null);
    // The next account starts with its own Space selection and its own notification question.
    resetPrefs();
    // Deliberate sign-out: unsent text must not stay on the phone. An expired or revoked session
    // (remote: false) keeps it for the same person to finish after signing in again.
    if (opts.remote !== false) clearLocalDrafts();
    // Opened attachments and the notifications on screen belong to the account that is leaving.
    clearAttachmentCache();
    void Notifications.dismissAllNotificationsAsync().catch(() => undefined);
    void Notifications.setBadgeCountAsync(0).catch(() => undefined);
    if (client) {
      if (opts.remote !== false && route?.mode === "direct" && session?.mode === "hub") {
        // Revoke at the Hub directly: works even when the local engine is wedged.
        await revokeAtHub(session);
        await client.wipe().catch(() => undefined);
      } else if (opts.remote !== false) {
        await client.logout().catch(() => client.wipe());
      } else {
        await client.wipe().catch(() => undefined);
      }
    }
    // Stop the in-app engine and delete its data (mail cache + sealed credentials),
    // and both route caches.
    await wipeEngine();
    await Promise.all(allModes.map((m) => persistence(m).clear().catch(() => undefined)));
    disposeDemo();
  }, []);

  /**
   * Starts (or restarts) the in-app engine for a direct client that is already on screen and
   * points the client at it. The store, the lists, navigation and scroll positions stay: only
   * the connection changes. If the engine cannot start, mail is loaded through the Hub
   * instead, which is another cache and therefore another client.
   */
  const connectDirect = useCallback(
    async (session: HubSession, client: MailClient, timeoutMs: number, opts: { cacheCleared?: boolean } = {}) => {
      setStarting(true);
      try {
        const { route, freshData } = await connectRoute(session, { timeoutMs });
        if (clientRef.current !== client) return; // signed out or replaced meanwhile
        if (isSignedOutRoute(route)) {
          await signOut({ remote: false, notice: REVOKED_NOTICE });
          return;
        }
        if (route.mode === "direct" && (!freshData || opts.cacheCleared)) {
          client.retarget({ baseUrl: route.baseUrl, token: route.token });
          routeRef.current = route;
          setState({ status: "signedIn", session, client, route });
          return;
        }
        // A new engine database (thread ids start over) or the Hub's copy: what is on screen
        // belongs to another database, so start from that one's cache. A new engine database
        // reuses this client's cache file: empty the client first, so it cannot save its old
        // lists into that file again when the app goes to the background.
        if (route.mode === "direct") {
          client.store.reset();
          await persistence("direct").clear().catch(() => undefined);
        }
        await attach(session, route, createClient(route));
      } finally {
        setStarting(false);
      }
    },
    [attach, signOut],
  );

  /**
   * The engine stopped or a 401 came through it. In direct mode a 401 can also
   * mean the engine restarted with a new local token, so ask the Hub itself
   * before wiping anything; otherwise restart the engine and point the same
   * client at it.
   */
  const recover = useCallback(
    async (reason: "unauthorized" | "stopped") => {
      const session = sessionRef.current;
      const route = routeRef.current;
      const client = clientRef.current;
      if (!client || session?.mode !== "hub") return;
      if (route?.mode !== "direct") {
        if (reason === "unauthorized") await signOut({ remote: false, notice: ENDED_NOTICE });
        return;
      }
      if (busy.current) return;
      busy.current = true;
      // Requests made from now on wait for the new address instead of failing against the old one.
      client.api.hold();
      try {
        if (engineHealth() === "signedOut") {
          await signOut({ remote: false, notice: REVOKED_NOTICE });
          return;
        }
        if (reason === "unauthorized" && (await hubTokenValid(session)) === false) {
          // Only if nothing else ended the session meanwhile (its notice, e.g. "signed out from
          // another device", must not be replaced by this one).
          if (clientRef.current === client) await signOut({ remote: false, notice: ENDED_NOTICE });
          return;
        }
        if (clientRef.current !== client) return; // signed out meanwhile
        // An engine that keeps failing right after a restart: stop bouncing, use the Hub.
        const now = Date.now();
        const flapping = now - lastRecover.current < RECOVER_WINDOW_MS;
        lastRecover.current = now;
        if (flapping) {
          await stopEngine();
          if (clientRef.current !== client) return;
          const next = hubFallback(session, "ERR_ENGINE_UNSTABLE", "it stopped answering");
          await attach(session, next, createClient(next));
          return;
        }
        await connectDirect(session, client, LAUNCH_START_TIMEOUT_MS);
      } finally {
        busy.current = false;
      }
    },
    [attach, connectDirect, signOut],
  );

  /** Hub fallback → direct mode once the engine starts; stays on the Hub client otherwise. */
  const retryOnDevice = useCallback(async (): Promise<boolean> => {
    const session = sessionRef.current;
    const client = clientRef.current;
    const route = routeRef.current;
    if (!client || session?.mode !== "hub" || route?.mode !== "hub" || route.fallback?.code === ENGINE_UNAVAILABLE) return false;
    if (busy.current) return false;
    busy.current = true;
    lastRetry.current = Date.now();
    try {
      const next = await resolveRoute(session, LAUNCH_START_TIMEOUT_MS);
      if (clientRef.current !== client) return false;
      if (isSignedOutRoute(next)) {
        await signOut({ remote: false, notice: REVOKED_NOTICE });
        return false;
      }
      if (next.mode !== "direct") return false;
      await attach(session, next, createClient(next));
      return true;
    } finally {
      busy.current = false;
    }
  }, [attach, signOut]);

  // WebSocket closed with 4001 (revoked) / 4401 (unauthorized): sign out, don't reconnect.
  // Ignored once the client is released: a local sign-out revokes the session itself,
  // and the resulting 4001 close must not be reported as "signed out from another device".
  useEffect(() => {
    onSessionClosed = (code) => {
      if (!clientRef.current) return;
      if (code === 4001) {
        void signOut({ remote: false, notice: REVOKED_NOTICE });
        return;
      }
      void recover("unauthorized");
    };
    return () => {
      onSessionClosed = null;
    };
  }, [signOut, recover]);

  // Restore the stored session on launch. Saved mail is shown as soon as it has been read from
  // the device; the in-app engine starts meanwhile and the client is pointed at it when it is up.
  useEffect(() => {
    let cancelled = false;
    const launch = async () => {
      const [session] = await Promise.all([loadSession(), hydratePrefs()]);
      if (cancelled) return;
      // Attachments opened days ago don't need to stay on the device.
      setTimeout(pruneAttachmentCache, 5000);
      if (!session) {
        setState({ status: "signedOut" });
        return;
      }
      if (session.mode === "demo") {
        await attach(session, null, createDemoClient());
        return;
      }
      prepareDeviceKeys(session);
      // Whatever goes wrong here must not leave the app on the splash screen.
      const data = engineAvailable() ? await engineData(session.hubUrl).catch(() => null) : null;
      if (cancelled) return;
      if (!data) {
        // No engine in this build: mail is loaded through the Hub, whose address is known.
        const route = hubFallback(session, ENGINE_UNAVAILABLE, "");
        await attach(session, route, createClient(route));
        return;
      }
      // The engine's database is gone (it wiped itself): the saved lists belong to the old one.
      if (data.fresh) await persistence("direct").clear().catch(() => undefined);
      const pending: ClientRoute = { mode: "direct", baseUrl: "", token: "", dataDir: data.dataDir };
      const client = createClient(pending);
      busy.current = true;
      try {
        await attach(session, pending, client);
        if (cancelled || clientRef.current !== client) return;
        await connectDirect(session, client, LAUNCH_START_TIMEOUT_MS, { cacheCleared: data.fresh });
      } finally {
        busy.current = false;
      }
    };
    // Nothing above should throw; if something does anyway, the app must not stay on the splash
    // screen. The stored session is kept, so the next launch tries again.
    launch().catch(() => {
      if (!cancelled) setState((s) => (s.status === "loading" ? { status: "signedOut" } : s));
    });
    return () => {
      cancelled = true;
    };
  }, [attach, connectDirect]);

  // Session ended on the Hub side (revoked from another device, expired token), or the
  // in-app engine went away while the app was open.
  useEffect(() => {
    if (state.status !== "signedIn") return;
    const { client, session } = state;
    if (session.mode === "demo") return;
    const offRevoked = client.sync.events.on("revoked", () => {
      if (clientRef.current !== client) return; // already signing out locally
      void signOut({ remote: false, notice: REVOKED_NOTICE });
    });
    const offUnauthorized = client.api.events.on("unauthorized", () => {
      if (clientRef.current !== client) return;
      void recover("unauthorized");
    });
    const offWsUnauthorized = client.sync.events.on("unauthorized", () => {
      if (clientRef.current !== client) return;
      void recover("unauthorized");
    });
    // A request got no answer. In direct mode the other end is the engine in this app: if it
    // is no longer running, restart it instead of reporting "offline".
    const offUnreachable = client.api.events.on("unreachable", () => {
      const route = routeRef.current;
      if (clientRef.current !== client || route?.mode !== "direct" || busy.current) return;
      if (engineHealth() === "stopped") {
        void recover("stopped");
        return;
      }
      // "Running" but not answering: its socket is gone (see engineAnswers). Restart it.
      void engineAnswers(route.baseUrl).then((ok) => {
        if (!ok && clientRef.current === client && routeRef.current === route && !busy.current) void recover("stopped");
      });
    });
    return () => {
      offRevoked();
      offUnauthorized();
      offWsUnauthorized();
      offUnreachable();
    };
  }, [state, signOut, recover]);

  // Back in the foreground, before the client syncs again. Direct mode: make sure the in-app
  // engine survived the suspension (iOS may reclaim its listening socket) or was revoked
  // meanwhile; a stopped engine is restarted and the same client pointed at it, so what is on
  // screen stays. Hub fallback after a failed engine start: try the device again (throttled).
  useEffect(
    () =>
      onBeforeForeground(() => {
        const route = routeRef.current;
        if (!clientRef.current || !route) return;
        if (route.mode === "direct") {
          if (busy.current) return;
          const health = engineHealth();
          if (health === "signedOut") void signOut({ remote: false, notice: REVOKED_NOTICE });
          else if (health === "stopped") void recover("stopped");
          else {
            // The engine says it runs; make sure it still answers after the suspension.
            const client = clientRef.current;
            void engineAnswers(route.baseUrl).then((ok) => {
              if (!ok && clientRef.current === client && routeRef.current === route && !busy.current) void recover("stopped");
            });
          }
        } else if (Date.now() - lastRetry.current > RETRY_DIRECT_MS) {
          void retryOnDevice();
        }
      }),
    [signOut, recover, retryOnDevice],
  );

  const signIn = useCallback(
    async (hubUrl: string, auth: AuthResult, hubName?: string) => {
      if (!auth.token) throw new Error(t("Your Hub didn't finish the sign-in. Please try again."));
      const session: HubSession = {
        mode: "hub",
        hubUrl,
        token: auth.token,
        userId: auth.user.id,
        deviceId: auth.device.id,
        hubName,
        ...(auth.edgeHeaders && Object.keys(auth.edgeHeaders).length ? { edgeHeaders: auth.edgeHeaders } : {}),
      };
      await saveSession(session);
      // Zero-access: the account key the sign-in page or the approving device sealed to this
      // device. Kept before the engine starts, so it can unlock a locked Hub at once.
      await acceptSealedAccountKey(auth.sealedAccountKey);
      // Another person signing in never sees the previous person's unsent text.
      dropForeignLocalDrafts(auth.user.id);
      // A fresh device token: whatever an earlier engine left behind is stale.
      await wipeEngine();
      await persistence("direct").clear().catch(() => undefined);
      // A different account than the cached one must never see the old cache.
      const p = persistence("hub");
      const snap = await p.get<{ userId?: string }>("store:snapshot").catch(() => undefined);
      if (snap?.userId && snap.userId !== auth.user.id) await p.clear().catch(() => undefined);
      // Nothing is saved on this device yet, so there is nothing to show before the engine is up:
      // the sign-in screen says "Setting up your mailboxes…" meanwhile.
      const route = await resolveRoute(session, FIRST_START_TIMEOUT_MS);
      if (isSignedOutRoute(route)) {
        await signOut({ remote: false });
        throw new Error(t("Your Hub didn't accept this device's sign-in. Please try again."));
      }
      lastRetry.current = Date.now();
      await attach(session, route, createClient(route));
      prepareDeviceKeys(session);
    },
    [attach, signOut],
  );

  const startDemo = useCallback(async () => {
    const session: StoredSession = { mode: "demo" };
    await saveSession(session);
    await attach(session, null, createDemoClient());
  }, [attach]);

  const value = useMemo<ClientContextValue>(
    () => ({ state, signIn, startDemo, signOut, retryOnDevice }),
    [state, signIn, startDemo, signOut, retryOnDevice],
  );
  return <ClientContext value={value}>{children}</ClientContext>;
}

export function useSession(): ClientContextValue {
  const ctx = use(ClientContext);
  if (!ctx) throw new Error("useSession outside ClientProvider");
  return ctx;
}

/** The signed-in client. Only call inside screens that render after sign-in. */
export function useClient(): MailClient {
  const { state } = useSession();
  if (state.status !== "signedIn") throw new Error("useClient while signed out");
  return state.client;
}

export function useMaybeClient(): MailClient | null {
  const { state } = useSession();
  return state.status === "signedIn" ? state.client : null;
}

export function useIsDemo(): boolean {
  const { state } = useSession();
  return state.status === "signedIn" && state.session.mode === "demo";
}

/** Where the client talks to: the in-app engine ("direct") or the Hub. Null in demo mode / signed out. */
export function useClientRoute(): ClientRoute | null {
  const { state } = useSession();
  return state.status === "signedIn" ? state.route : null;
}

/**
 * Base URL of the API the client uses (engine or Hub), for resolving /api/… URLs in mail HTML.
 * Null until the in-app engine has started (and in demo mode / signed out).
 */
export function useApiBase(): string | null {
  return useClientRoute()?.baseUrl || null;
}

/**
 * True while the mail service on this device is starting or restarting. Saved mail is on
 * screen and requests wait; nothing has failed.
 */
export function useMailStarting(): boolean {
  return useSyncExternalStore(subscribeStarting, getStarting, getStarting);
}

/**
 * Request headers for a native download (`File.downloadFileAsync`) from the API the client
 * uses: the bearer token and, when talking to a Hub behind an access gateway, its headers.
 */
export function useDownloadHeaders(): Record<string, string> {
  const { state } = useSession();
  return useMemo(() => {
    if (state.status !== "signedIn") return {};
    const headers: Record<string, string> = {};
    if (state.route?.mode === "hub" && state.route.edgeHeaders) Object.assign(headers, state.route.edgeHeaders);
    const token = state.client.api.token;
    if (token) headers.Authorization = `Bearer ${token}`;
    return headers;
  }, [state]);
}
