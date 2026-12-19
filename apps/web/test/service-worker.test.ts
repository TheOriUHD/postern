import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

/** Runs public/sw.js against a small fake of the worker globals. */
function loadWorker(opts: { fetch?: (url: string, init: RequestInit) => Promise<Response>; clients?: Array<{ url: string; postMessage: (m: unknown) => void; focus: () => Promise<unknown> }> } = {}) {
  const handlers = new Map<string, (e: unknown) => void>();
  const stores = new Map<string, Map<string, Response>>();
  const shown: { title: string; options: NotificationOptions & { actions?: unknown[] } }[] = [];
  const opened: string[] = [];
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
    clients: { matchAll: async () => opts.clients ?? [], claim: async () => undefined, openWindow: async (url: string) => void opened.push(url) },
    crypto: { randomUUID: () => "cmd-1" },
    registration: { showNotification: async (title: string, options: NotificationOptions) => void shown.push({ title, options }) },
    skipWaiting: async () => undefined,
    location: { origin: "https://hub.test" },
  };
  const src = readFileSync(fileURLToPath(new URL("../public/sw.js", import.meta.url)), "utf8");
  new Function("self", "caches", "fetch", src)(self, caches, opts.fetch ?? (async () => new Response("{}", { status: 500 })));
  const fire = async (type: string, e: object) => {
    let wait: Promise<unknown> = Promise.resolve();
    handlers.get(type)!({ ...e, waitUntil: (p: Promise<unknown>) => (wait = p) });
    await wait;
  };
  const push = (n: object) => fire("push", { data: { json: () => ({ notification: n }), text: () => "" } });
  const click = (data: object, action = "") => fire("notificationclick", { action, notification: { data, close: () => undefined } });
  return { fire, push, click, shown, stores, opened };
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

describe("service worker notifications", () => {
  it("tags each message on its own and the summary with one fixed tag", async () => {
    const w = loadWorker();
    await w.push({ id: "n1", threadId: "t1", messageId: "m1", title: "Anna", body: "Hi" });
    await w.push({ id: "n2", threadId: "t1", messageId: "m2", title: "Anna", body: "Again" });
    await w.push({ id: "n3", count: 12, title: "12 more new messages", body: "" });
    expect(w.shown.map((s) => s.options.tag)).toEqual(["m1", "m2", "summary"]);
    expect(w.shown[0]?.options.actions?.length).toBe(3);
    expect(w.shown[2]?.options.actions).toBeUndefined();
  });

  it("is silent for a mailbox set to no sound", async () => {
    const w = loadWorker();
    await w.push({ id: "n1", threadId: "t1", title: "Anna", body: "Hi", sound: "none" });
    await w.push({ id: "n2", threadId: "t2", title: "Ben", body: "Hi", sound: "chime" });
    expect(w.shown.map((s) => s.options.silent)).toEqual([true, false]);
  });

  it("archives with the page's sign-in cookie and the client header", async () => {
    const calls: Array<{ url: string; init: RequestInit }> = [];
    const w = loadWorker({
      fetch: async (url, init) => {
        calls.push({ url, init });
        return new Response(JSON.stringify({ results: [{ id: "cmd-1", ok: true }] }), { status: 200 });
      },
    });
    await w.click({ threadId: "t1", messageId: "m1" }, "archive");
    expect(calls).toHaveLength(1);
    expect(calls[0]!.url).toBe("/api/v1/commands");
    expect(calls[0]!.init.credentials).toBe("same-origin");
    expect((calls[0]!.init.headers as Record<string, string>)["X-MC-Client"]).toBe("web");
    expect(JSON.parse(String(calls[0]!.init.body))).toEqual({ commands: [{ id: "cmd-1", type: "thread.archive", threadIds: ["t1"] }] });
    expect(w.opened).toEqual([]);
    await w.click({ threadId: "t1", messageId: "m1" }, "read");
    expect(JSON.parse(String(calls[1]!.init.body)).commands[0]).toEqual({ id: "cmd-1", type: "message.markRead", messageIds: ["m1"], read: true });
  });

  it("opens the conversation when the Hub refuses (signed out or locked)", async () => {
    const w = loadWorker({ fetch: async () => new Response("{}", { status: 401 }) });
    await w.click({ threadId: "t1" }, "archive");
    expect(w.opened).toEqual(["/mail/inbox/t1"]);
  });

  it("opens a reply, and the summary opens the Inbox", async () => {
    const w = loadWorker();
    await w.click({ threadId: "t1", messageId: "m1" }, "reply");
    await w.click({ summary: true });
    expect(w.opened).toEqual(["/mail/inbox/t1?reply=m1", "/mail/inbox"]);
    const posted: unknown[] = [];
    const w2 = loadWorker({ clients: [{ url: "https://hub.test/mail/inbox", postMessage: (m) => void posted.push(m), focus: async () => undefined }] });
    await w2.click({ threadId: "t1", messageId: "m1" }, "reply");
    expect(posted).toEqual([{ type: "reply", threadId: "t1", messageId: "m1" }]);
  });
});
