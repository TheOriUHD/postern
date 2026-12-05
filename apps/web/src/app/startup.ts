import type { HubInfo } from "@postern/protocol";

export type SessionStatus = "booting" | "setup" | "signedOut" | "signedIn" | "unreachable";

/** Set when the app gets its mail straight from the providers on this device (the desktop app). */
export interface EngineInfo {
  /** The Hub this device is attached to, e.g. "https://mail.example.com". */
  hubUrl: string;
  /** Host part of hubUrl, for labels. */
  hubHost: string;
  version?: string;
}

export function engineFrom(info: HubInfo | null | undefined): EngineInfo | null {
  if (info?.mode !== "engine") return null;
  const hubUrl = info.hubUrl ?? "";
  let hubHost = hubUrl;
  try {
    hubHost = new URL(hubUrl).host;
  } catch {
    /* keep as-is */
  }
  return { hubUrl, hubHost, version: info.engineVersion };
}

export interface StartupDeps {
  /** GET /info. Resolves null when the server didn't answer in time (never rejects). */
  info(): Promise<HubInfo | null>;
  /** Load the copy of the mail saved on this device. True when there is one. */
  restore(): Promise<boolean>;
  /** Hub info from the restored copy. */
  cachedHub(): HubInfo | null;
  /** Remembered from the last run, so the first frame already knows which kind of app this is. */
  knownEngine: EngineInfo | null;
  /** GET /auth/session; rejects when signed out or unreachable. */
  session(): Promise<unknown>;
  /** Start syncing. */
  start(): void;
  wipe(): Promise<void>;
  applyInfo(info: HubInfo): void;
  isHubUnreachable(err: unknown): boolean;
  isNetworkError(err: unknown): boolean;
}

export interface StartupSink {
  status(s: SessionStatus): void;
  hub(h: HubInfo): void;
  engine(e: EngineInfo | null): void;
  /** Showing saved mail before the server has confirmed the session. */
  offlineStart(v: boolean): void;
  cancelled(): boolean;
}

/**
 * App start. The saved mail is shown first; the network is asked in parallel and only
 * decides when nothing is saved on this device. A slow or unreachable Hub never holds up
 * the inbox.
 */
export async function runStartup(deps: StartupDeps, sink: StartupSink): Promise<void> {
  const infoRequest = deps.info();
  const restored = await deps.restore();
  if (sink.cancelled()) return;

  if (restored) {
    const cached = deps.cachedHub();
    if (cached) sink.hub(cached);
    const cachedEngine = engineFrom(cached) ?? deps.knownEngine;
    if (cachedEngine) sink.engine(cachedEngine);
    sink.offlineStart(true);
    sink.status("signedIn");
    // Syncing reports by itself when the session turns out to be gone.
    deps.start();

    const info = await infoRequest;
    if (sink.cancelled() || !info) return;
    sink.offlineStart(false);
    sink.hub(info);
    deps.applyInfo(info);
    const engine = engineFrom(info);
    sink.engine(engine);
    if (info.setupRequired && !engine) {
      // The Hub was set up from scratch: the saved copy belongs to an account that no longer exists.
      await deps.wipe();
      if (!sink.cancelled()) sink.status("setup");
    }
    return;
  }

  const info = await infoRequest;
  if (sink.cancelled()) return;
  if (info) {
    sink.hub(info);
    deps.applyInfo(info);
  }
  const engine = info ? engineFrom(info) : deps.knownEngine;
  sink.engine(engine);
  if (info?.setupRequired && !engine) {
    sink.status("setup");
    return;
  }
  if (!info) {
    sink.status("unreachable");
    return;
  }
  try {
    await deps.session();
    if (sink.cancelled()) return;
    sink.status("signedIn");
    deps.start();
  } catch (err) {
    if (sink.cancelled()) return;
    if (engine && deps.isHubUnreachable(err)) {
      // This device holds the sign-in; its Hub being away doesn't sign anyone out.
      sink.status("signedIn");
      deps.start();
    } else if (deps.isNetworkError(err)) sink.status("unreachable");
    else sink.status("signedOut");
  }
}
