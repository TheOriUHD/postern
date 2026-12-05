import type { Contact } from "@postern/protocol";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { contactAddress, ContactLookup, LOOKUP_DELAY_MS, lookupQuery, selectableContacts } from "../src/features/compose/contactLookup";

const contact = (id: string, email: string, extra: Partial<Contact> = {}): Contact => ({ id, emails: [email], vip: false, blocked: false, allowImages: false, screening: "none", messageCount: 1, sentCount: 0, ...extra });

function setup() {
  const requests: Array<{ q: string; signal: AbortSignal; resolve: (list: Contact[]) => void }> = [];
  const results: Array<{ q: string; n: number }> = [];
  const lookup = new ContactLookup<Contact>({
    search: (q, signal) => new Promise<Contact[]>((resolve) => requests.push({ q, signal, resolve })),
    onResults: (q, list) => results.push({ q, n: list.length }),
  });
  return { lookup, requests, results };
}

beforeEach(() => {
  vi.useFakeTimers();
});
afterEach(() => {
  vi.useRealTimers();
});

describe("recipient suggestions: when the field asks for contacts (W-004)", () => {
  it("asks nothing while the field is empty, however often it is told so", async () => {
    const { lookup, requests, results } = setup();
    // An open, idle composer: the field re-renders, the scheduler is told "" again and again.
    for (let i = 0; i < 10_000; i++) lookup.set("");
    await vi.advanceTimersByTimeAsync(5000);
    expect(requests).toHaveLength(0);
    expect(results).toHaveLength(0);
  });

  it("sends exactly one request once typing stops", async () => {
    const { lookup, requests } = setup();
    lookup.set("a");
    await vi.advanceTimersByTimeAsync(40);
    lookup.set("an");
    await vi.advanceTimersByTimeAsync(LOOKUP_DELAY_MS - 1);
    expect(requests).toHaveLength(0);
    await vi.advanceTimersByTimeAsync(1);
    expect(requests.map((r) => r.q)).toEqual(["an"]);
  });

  it("does not ask again for the same text: not on re-render, not after the answer, not ever", async () => {
    const { lookup, requests, results } = setup();
    lookup.set("an");
    await vi.advanceTimersByTimeAsync(LOOKUP_DELAY_MS);
    // The old loop: every render re-ran the effect and restarted the request.
    for (let i = 0; i < 1000; i++) lookup.set("an");
    requests[0]!.resolve([contact("c1", "anna@example.com")]);
    await vi.advanceTimersByTimeAsync(0);
    for (let i = 0; i < 1000; i++) lookup.set(" an ");
    await vi.advanceTimersByTimeAsync(10_000);
    expect(requests).toHaveLength(1);
    expect(results).toEqual([{ q: "an", n: 1 }]);
  });

  it("drops the answer to text that has changed in the meantime, and aborts its request", async () => {
    const { lookup, requests, results } = setup();
    lookup.set("an");
    await vi.advanceTimersByTimeAsync(LOOKUP_DELAY_MS);
    lookup.set("ann");
    expect(requests[0]!.signal.aborted).toBe(true);
    requests[0]!.resolve([contact("c1", "andy@example.com")]);
    await vi.advanceTimersByTimeAsync(LOOKUP_DELAY_MS);
    expect(requests.map((r) => r.q)).toEqual(["an", "ann"]);
    expect(results).toEqual([]);
    requests[1]!.resolve([contact("c2", "anna@example.com")]);
    await vi.advanceTimersByTimeAsync(0);
    expect(results).toEqual([{ q: "ann", n: 1 }]);
  });

  it("clears the suggestions once when the field is emptied, without asking", async () => {
    const { lookup, requests, results } = setup();
    lookup.set("an");
    await vi.advanceTimersByTimeAsync(LOOKUP_DELAY_MS);
    requests[0]!.resolve([contact("c1", "anna@example.com")]);
    await vi.advanceTimersByTimeAsync(0);
    lookup.set("");
    lookup.set("");
    await vi.advanceTimersByTimeAsync(1000);
    expect(requests).toHaveLength(1);
    expect(results).toEqual([
      { q: "an", n: 1 },
      { q: "", n: 0 },
    ]);
  });

  it("stops for good when the field goes away", async () => {
    const { lookup, requests, results } = setup();
    lookup.set("an");
    lookup.dispose();
    await vi.advanceTimersByTimeAsync(1000);
    lookup.set("anna");
    await vi.advanceTimersByTimeAsync(1000);
    expect(requests).toHaveLength(0);
    expect(results).toHaveLength(0);
  });

  it("does not look up a list that is being typed or pasted", () => {
    expect(lookupQuery("  anna ")).toBe("anna");
    expect(lookupQuery("a@x.org, b")).toBe("");
    expect(lookupQuery("a@x.org; b")).toBe("");
    expect(lookupQuery("   ")).toBe("");
  });

  it("offers only contacts that can still be added", () => {
    const list = [contact("c1", "anna@example.com"), contact("c2", "bob@example.com", { blocked: true }), contact("c3", "Cy@Example.com"), { ...contact("c4", "dee@example.com"), emails: ["dee@example.com", "dee@work.example"] }];
    const taken = [{ email: "ANNA@example.com" }, { email: "dee@example.com" }];
    const open = selectableContacts(list, taken, ["cy@example.com"]);
    expect(open.map((c) => c.id)).toEqual(["c4"]);
    // The suggestion stands for the address that is not in the field yet.
    expect(contactAddress(open[0]!, taken)).toEqual({ email: "dee@work.example" });
  });
});
