import type { ThreadSummary } from "@postern/protocol";
import { describe, expect, it } from "vitest";
import { inverseOf, overlayFor } from "../src/outbox";
import { newStore, setup, until } from "./helpers";

const thread = (id: string, risk?: ThreadSummary["risk"]) => ({ id, mailboxIds: [], folderIds: [], ...(risk ? { risk } : {}) }) as unknown as ThreadSummary;

describe("thread.markSafe", () => {
  it("takes the warning off at once, and undoes only where there was one", () => {
    const store = newStore();
    const o = overlayFor({ id: "c", type: "thread.markSafe", threadIds: ["a"], safe: true }, store)!;
    expect("risk" in o.thread!(thread("a", "dangerous"))!).toBe(false);
    expect(o.message!({ id: "m", risk: "dangerous" } as never)).toEqual({ id: "m", markedSafe: true });
    store.upsert("thread", thread("a", "dangerous"));
    store.upsert("thread", thread("b"));
    expect(inverseOf({ id: "c", type: "thread.markSafe", threadIds: ["a", "b"], safe: true }, store)).toEqual([{ type: "thread.markSafe", threadIds: ["a"], safe: false }]);
  });

  it("is kept by the Hub, and Undo brings the warning back", async () => {
    const { hub, client, store } = setup();
    const q = { view: "inbox" as const };
    await client.start();
    const stop = client.cache.subscribe(q, () => undefined);
    await until(() => client.cache.getState(q).loaded);
    const id = client.cache.getState(q).ids.find((i) => store.get("thread", i)?.risk === "dangerous")!;
    expect(id).toBeDefined();
    const h = client.commands.markSafe([id]);
    expect(store.get("thread", id)?.risk).toBeUndefined();
    await h.done;
    expect(hub.summary(id)?.risk).toBeUndefined();
    await h.undo();
    await until(() => hub.summary(id)?.risk === "dangerous" && store.get("thread", id)?.risk === "dangerous");
    stop();
    client.stop();
    hub.dispose();
  });

  it("the demo Hub has both kinds, and names who owns the sender's address", async () => {
    const { hub, client } = setup();
    expect(hub.hub.capabilities).toEqual(expect.arrayContaining(["scamCheck", "aiScreening", "listColumns"]));
    const all = [...hub.messages.values()];
    expect(all.some((m) => m.risk === "suspicious")).toBe(true);
    expect(all.find((m) => m.from.email === "noreply@dhl.paket-status.x7kqz2.top")).toMatchObject({ risk: "dangerous", senderDomain: "x7kqz2.top" });
    client.stop();
    hub.dispose();
  });

  it("checks with AI only once a provider is set up, and keeps the OpenAI address", async () => {
    const { hub, client } = setup();
    await client.start();
    const m = [...hub.messages.values()].find((x) => x.risk === "suspicious")!;
    await expect(client.api.ai.check(m.id)).rejects.toThrow();
    await client.api.ai.setConfig({ provider: "openai-compatible", baseUrl: "https://api.openai.com", apiKey: "test-key" });
    expect(await client.api.ai.config()).toMatchObject({ provider: "openai-compatible", baseUrl: "https://api.openai.com", hasKey: true });
    expect((await client.api.ai.check(m.id)).verdict).toBe("dangerous");
    expect(hub.messages.get(m.id)?.aiCheck?.score).toBeGreaterThan(50);
    client.stop();
    hub.dispose();
  });
});
