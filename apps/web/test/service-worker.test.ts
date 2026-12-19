import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

/** Runs public/sw.js against a small fake of the worker globals. */
function loadWorker() {
  const handlers = new Map<string, (e: unknown) => void>();
  const stores = new Map<string, Map<string, Response>>();
  const shown: { title: string; options: NotificationOptions }[] = [];
  const caches = {
    open: async (name: string) => {
      if (!stores.has(name)) stores.set(name, new Map());
      const m = stores.get(name)!;
      return {
        match: async (url: string) => m.get(url)?.clone(),
        put: async (url: string, r: Response) => void m.set(url, r),
        addAll: async () => undefined,
      };
    },
    keys: async () => [...stores.keys()],
    delete: async (k: string) => stores.delete(k),
    match: async () => undefined,
  };
  const self = {
    addEventListener: (type: string, fn: (e: unknown) => void) => handlers.set(type, fn),
    clients: { matchAll: async () => [], claim: async () => undefined },
    registration: { showNotification: async (title: string, options: NotificationOptions) => void shown.push({ title, options }) },
    skipWaiting: async () => undefined,
    location: { origin: "https://hub.test" },
  };
  const src = readFileSync(fileURLToPath(new URL("../public/sw.js", import.meta.url)), "utf8");
  new Function("self", "caches", src)(self, caches);
  const fire = async (type: string, e: object) => {
    let wait: Promise<unknown> = Promise.resolve();
    handlers.get(type)!({ ...e, waitUntil: (p: Promise<unknown>) => (wait = p) });
    await wait;
  };
  const push = (n: object) => fire("push", { data: { json: () => ({ notification: n }), text: () => "" } });
  return { fire, push, shown, stores };
}

describe("service worker pushes", () => {
  it("sound by default", async () => {
    const w = loadWorker();
    await w.push({ title: "Anna", body: "Hi" });
    expect(w.shown[0]?.options.silent).toBe(false);
  });

  it("silent when this device's Sound is off, and the setting survives an update", async () => {
    const w = loadWorker();
    await w.fire("message", { data: { type: "prefs", sound: false } });
    await w.push({ title: "Anna", body: "Hi" });
    expect(w.shown[0]?.options.silent).toBe(true);
    await w.fire("activate", {});
    expect(w.stores.has("mc-prefs")).toBe(true);
    await w.fire("message", { data: { type: "prefs", sound: true } });
    await w.push({ title: "Ben", body: "Yo" });
    expect(w.shown[1]?.options.silent).toBe(false);
  });
});
