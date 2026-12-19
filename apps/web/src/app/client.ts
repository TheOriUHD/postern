import { MailClient, MemoryPersistence, type Persistence } from "@postern/core";
import { IndexedDbPersistence } from "@postern/core/idb";
import type { ClientKind } from "@postern/protocol";
import { captureUndo } from "../lib/undo";

export type DemoStart = "signedIn" | "signedOut" | "setup";

/** Demo mode: ?demo=1 (signed in), ?demo=login, ?demo=setup, or VITE_DEMO=1. Sticky for the tab. */
function detectDemo(): DemoStart | null {
  const params = new URLSearchParams(location.search);
  const p = params.get("demo");
  if (p !== null) {
    if (p === "0" || p === "off") {
      sessionStorage.removeItem("mc-demo");
      return null;
    }
    const start: DemoStart = p === "login" ? "signedOut" : p === "setup" ? "setup" : "signedIn";
    sessionStorage.setItem("mc-demo", start);
    params.delete("demo");
    const qs = params.toString();
    history.replaceState(null, "", location.pathname + (qs ? `?${qs}` : "") + location.hash);
    return start;
  }
  const saved = sessionStorage.getItem("mc-demo") as DemoStart | null;
  if (saved) return saved;
  if (import.meta.env.VITE_DEMO === "1") return "signedIn";
  return null;
}

export const demoStart = detectDemo();
export const isDemo = demoStart !== null;

/**
 * Demo only: pretend the app gets its mail straight from the providers on this device, like the
 * desktop app — ?demo=1&engine=1, sticky for the tab; ?engine=0 turns it off.
 */
function detectDemoEngine(): boolean {
  if (!isDemo) return false;
  const params = new URLSearchParams(location.search);
  const p = params.get("engine");
  if (p !== null) {
    const on = p !== "0" && p !== "off";
    if (on) sessionStorage.setItem("mc-demo-engine", "1");
    else sessionStorage.removeItem("mc-demo-engine");
    params.delete("engine");
    const qs = params.toString();
    history.replaceState(null, "", location.pathname + (qs ? `?${qs}` : "") + location.hash);
    return on;
  }
  return sessionStorage.getItem("mc-demo-engine") === "1" || import.meta.env.VITE_DEMO_ENGINE === "1";
}

export const demoEngine = detectDemoEngine();
export const desktop = typeof window !== "undefined" ? window.mailclientDesktop : undefined;
export const clientKind: ClientKind = desktop ? "desktop" : "web";

/**
 * Desktop app on macOS: the window buttons are drawn over the page when the desktop app sets
 * <html data-mc-titlebar="inset"> (and data-mc-fullscreen in full screen). This page leaves
 * room for them and draws its own drag regions (app.css, base.css, WindowDragStrip in App.tsx);
 * the mark tells the desktop app not to add a strip of its own.
 */
if (desktop && typeof document !== "undefined") document.documentElement.setAttribute("data-mc-titlebar-aware", "");

export interface Boot {
  mc: MailClient;
  /** Present in demo mode (FakeHub instance, for the demo banner and tooling). */
  fake?: import("@postern/core/fake").FakeHub;
}

let bootPromise: Promise<Boot> | null = null;

export function boot(): Promise<Boot> {
  if (bootPromise) return bootPromise;
  bootPromise = (async () => {
    if (isDemo) {
      const { FakeHub } = await import("@postern/core/fake");
      const fake = new FakeHub({
        start: demoStart!,
        latency: [60, 180],
        liveMail: true,
        // Engine demo: the sidebar's demo strip can take the simulated Hub offline (offline-first UI).
        ...(demoEngine ? { engine: { hubUrl: "https://mail.ellis.family", replayMs: 1500 } } : {}),
      });
      const mc = new MailClient({
        client: clientKind,
        transport: fake.transport,
        socketFactory: fake.socketFactory,
        persistence: new MemoryPersistence(),
      });
      // Demo only: ?unbuilt=captured,queue,alerts answers 501 there, like a Hub without those parts (sticky for the tab).
      const unbuilt = new URLSearchParams(location.search).get("unbuilt");
      if (unbuilt !== null) sessionStorage.setItem("mc-demo-unbuilt", unbuilt);
      for (const p of (sessionStorage.getItem("mc-demo-unbuilt") ?? "").split(",")) {
        if (p === "captured" || p === "queue" || p === "alerts") fake.ruleData.notImplemented.add(p);
      }
      // A Microsoft shared mailbox opened through the work mailbox (signed-in demo only).
      if (demoStart === "signedIn") fake.addDemoSharedMailbox();
      (window as unknown as { __mc: unknown }).__mc = { mc, fake };
      captureUndo(mc.outbox);
      return { mc, fake };
    }
    let persistence: Persistence;
    try {
      persistence = new IndexedDbPersistence("postern");
    } catch {
      persistence = new MemoryPersistence();
    }
    const mc = new MailClient({ client: clientKind, persistence });
    // Z / ⌘Z: every undoable mail action is recorded where it is queued.
    captureUndo(mc.outbox);
    return { mc };
  })();
  return bootPromise;
}

/**
 * Whether this window is the one the user is working in. The desktop app answers for its own
 * window (a visible window behind another app is not focused); older desktop builds and browsers
 * fall back to `document.hasFocus()`.
 */
export function windowFocused(): boolean {
  if (desktop && typeof desktop.isFocused === "function") {
    try {
      return desktop.isFocused();
    } catch {
      /* fall back below */
    }
  }
  return typeof document !== "undefined" && document.hasFocus();
}

/**
 * Provider sign-in pages (Google) open in the system browser instead of this window: always in
 * the desktop app, whose window must not navigate away to another site, and whenever this
 * device gets its mail itself (`engine`), because the sign-in returns to the Hub's web app.
 */
export function providerSignInInBrowser(engine: unknown): boolean {
  return !!engine || !!desktop;
}

/**
 * Opens a link in the system browser: the desktop app hands it to the OS, a browser opens a new tab.
 * Used for provider sign-in pages in the desktop app, which must not navigate the app away.
 */
export function openExternal(url: string): void {
  if (desktop) desktop.openExternal(url);
  else window.open(url, "_blank", "noopener,noreferrer");
}
