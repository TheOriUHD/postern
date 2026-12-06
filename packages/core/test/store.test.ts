import { describe, expect, it } from "vitest";
import type { Change, Counts, Message, ThreadSummary } from "@postern/protocol";
import { EntityStore, type OverlayEvent } from "../src/store";
import { deepEqual, shallowEqual, shareStructure } from "../src/util/equal";

function thread(id: string, p: Partial<ThreadSummary> = {}): ThreadSummary {
  return {
    id,
    subject: `Subject ${id}`,
    snippet: "…",
    participants: [{ name: "Ann", email: "ann@example.net" }],
    lastFrom: { name: "Ann", email: "ann@example.net" },
    messageCount: 1,
    unreadCount: 1,
    lastMessageAt: "2026-11-08T10:00:00.000Z",
    mailboxIds: ["m1"],
    folderIds: ["f_inbox"],
    tagIds: [],
    flagged: false,
    hasAttachments: false,
    draftCount: 0,
    inInbox: true,
    pinned: false,
    muted: false,
    category: "people",
    isVip: false,
    screened: false,
    ...p,
  };
}

function message(id: string, threadId: string, p: Partial<Message> = {}): Message {
  return {
    id,
    threadId,
    mailboxId: "m1",
    folderIds: ["f_inbox"],
    from: { email: "ann@example.net" },
    to: [],
    cc: [],
    bcc: [],
    replyTo: [],
    subject: "s",
    date: `2026-11-08T10:00:0${id.slice(-1)}.000Z`,
    snippet: "",
    seen: false,
    flagged: false,
    answered: false,
    isDraft: false,
    tagIds: [],
    attachments: [],
    size: 1,
    messageIdHeader: `<${id}@x>`,
    references: [],
    warnings: [],
    bodyState: "available",
    ...p,
  };
}

/** A fresh copy, as a refetch from the network delivers it. */
const fromNetwork = <T>(v: T): T => JSON.parse(JSON.stringify(v)) as T;

describe("structural helpers", () => {
  it("compares deeply and treats undefined like a missing key", () => {
    expect(deepEqual({ a: [1, { b: 2 }], c: undefined }, { a: [1, { b: 2 }] })).toBe(true);
    expect(deepEqual({ a: [1, 2] }, { a: [1, 2, 3] })).toBe(false);
    expect(deepEqual({ a: 1 }, { a: 1, b: 2 })).toBe(false);
    expect(shallowEqual([1, 2], [1, 2])).toBe(true);
    expect(shallowEqual({ a: [] }, { a: [] })).toBe(false);
  });

  it("shares every unchanged part of a changed value and never mutates its arguments", () => {
    const prev = { id: "t", tags: ["a", "b"], from: { email: "x@y.z" }, n: 1 };
    const same = shareStructure(prev, fromNetwork(prev));
    expect(same).toBe(prev);
    const next = Object.freeze({ id: "t", tags: Object.freeze(["a", "b"]), from: Object.freeze({ email: "x@y.z" }), n: 2 }) as unknown as typeof prev;
    const shared = shareStructure(prev, next);
    expect(shared).not.toBe(prev);
    expect(shared).toEqual(next);
    expect(shared.tags).toBe(prev.tags);
    expect(shared.from).toBe(prev.from);
  });
});

describe("EntityStore: identity-stable updates (D-011, M-008, W-008)", () => {
  it("keeps an entity's identity when a refetch brings the same content, and notifies nobody", () => {
    const s = new EntityStore();
    const t = thread("t1");
    s.upsert("thread", t);
    const first = s.get("thread", "t1");
    const all = s.all("thread");
    let calls = 0;
    s.subscribe("thread", () => calls++);
    s.subscribeEntity("thread", "t1", () => calls++);
    s.onChange(() => calls++);
    s.upsert("thread", fromNetwork(t));
    expect(s.get("thread", "t1")).toBe(first);
    expect(s.all("thread")).toBe(all);
    expect(calls).toBe(0);
  });

  it("shares unchanged nested arrays when an entity does change", () => {
    const s = new EntityStore();
    s.upsert("thread", thread("t1"));
    const before = s.get("thread", "t1")!;
    s.upsert("thread", fromNetwork({ ...before, unreadCount: 0 }));
    const after = s.get("thread", "t1")!;
    expect(after).not.toBe(before);
    expect(after.unreadCount).toBe(0);
    expect(after.participants).toBe(before.participants);
    expect(after.folderIds).toBe(before.folderIds);
  });

  it("a burst of 500 changes is one notification and leaves unchanged rows untouched", () => {
    const s = new EntityStore();
    const threads = Array.from({ length: 500 }, (_, i) => thread(`t${i}`));
    s.transaction(() => threads.forEach((t) => s.upsert("thread", t)));
    const before = threads.map((t) => s.get("thread", t.id)!);

    let collection = 0;
    let changes = 0;
    const rows = new Map<string, number>();
    s.subscribe("thread", () => collection++);
    s.onChange(() => changes++);
    for (const t of threads) s.subscribeEntity("thread", t.id, () => rows.set(t.id, (rows.get(t.id) ?? 0) + 1));

    // The change feed replays all 500; only 3 really differ.
    const burst: Change[] = threads.map((t, i) => ({ seq: i + 1, entity: "thread", op: "upsert", id: t.id, data: fromNetwork(i % 200 === 7 ? { ...t, unreadCount: 0 } : t) }));
    s.applyChanges(burst, 500);

    expect(collection).toBe(1);
    expect(changes).toBe(1);
    expect([...rows.keys()].sort()).toEqual(["t207", "t407", "t7"]);
    expect([...rows.values()]).toEqual([1, 1, 1]);
    threads.forEach((t, i) => {
      if (i % 200 === 7) expect(s.get("thread", t.id)).not.toBe(before[i]);
      else expect(s.get("thread", t.id)).toBe(before[i]);
    });
    expect(s.cursor).toBe(500);
  });

  it("calls a listener once per transaction even when it listens to several things", () => {
    const s = new EntityStore();
    let calls = 0;
    const l = () => calls++;
    s.subscribe("thread", l);
    s.subscribe("tag", l);
    s.subscribeEntity("thread", "t1", l);
    s.transaction(() => {
      s.upsert("thread", thread("t1"));
      s.upsert("tag", { id: "g", name: "G", color: "#000", sortOrder: 0 });
      s.notify(l);
    });
    expect(calls).toBe(1);
  });

  it("an optimistic overlay that matches the server's answer causes no second change", () => {
    const s = new EntityStore();
    s.upsert("thread", thread("t1", { unreadCount: 2 }));
    s.addOverlay({ id: "c1", threadIds: ["t1"], thread: (t) => ({ ...t, unreadCount: 0 }) });
    const optimistic = s.get("thread", "t1")!;
    expect(optimistic.unreadCount).toBe(0);
    let changes = 0;
    s.onChange(() => changes++);
    // The command's echo arrives, then the overlay is dropped: the visible thread never changes.
    s.applyChanges([{ seq: 2, entity: "thread", op: "upsert", id: "t1", data: thread("t1", { unreadCount: 0 }) }], 2);
    expect(s.get("thread", "t1")).toBe(optimistic);
    s.removeOverlay("c1", "confirmed");
    expect(s.get("thread", "t1")).toBe(optimistic);
    expect(changes).toBe(1); // the cursor moved; no thread id was reported
  });

  it("reports which changes came from the change feed and what a thread looked like before", () => {
    const s = new EntityStore();
    s.upsert("thread", thread("t1"));
    const seen: Array<{ ids: string[]; feed: string[]; prevUnread: number | undefined }> = [];
    s.onChange((c) => seen.push({ ids: [...c.threadIds], feed: [...c.feedThreadIds], prevUnread: c.previousThreads.get("t1")?.unreadCount }));
    s.upsert("thread", thread("t1", { unreadCount: 5 })); // a list / detail fetch
    s.applyChanges([{ seq: 3, entity: "thread", op: "upsert", id: "t1", data: thread("t1", { unreadCount: 0 }) }], 3);
    expect(seen).toEqual([
      { ids: ["t1"], feed: [], prevUnread: 1 },
      { ids: ["t1"], feed: ["t1"], prevUnread: 5 },
    ]);
  });

  it("replaceAll keeps unchanged entities and reports only real differences", () => {
    const s = new EntityStore();
    const tags = [
      { id: "a", name: "A", color: "#000", sortOrder: 0 },
      { id: "b", name: "B", color: "#111", sortOrder: 1 },
    ];
    s.replaceAll("tag", tags);
    const a = s.get("tag", "a");
    const map = s.all("tag");
    const version = s.version("tag");
    let calls = 0;
    s.subscribe("tag", () => calls++);
    s.replaceAll("tag", fromNetwork(tags));
    expect(calls).toBe(0);
    expect(s.all("tag")).toBe(map);
    expect(s.version("tag")).toBe(version);
    s.replaceAll("tag", [fromNetwork(tags[0]!), { ...tags[1]!, name: "Bee" }]);
    expect(calls).toBe(1);
    expect(s.get("tag", "a")).toBe(a);
    expect(s.get("tag", "b")?.name).toBe("Bee");
    s.replaceAll("tag", [tags[0]!]);
    expect(s.get("tag", "b")).toBeUndefined();
    expect(calls).toBe(2);
  });

  it("does not replace a singleton with an equal value (counts, settings)", () => {
    const s = new EntityStore();
    const counts: Counts = { views: { inbox: { total: 3, unread: 1 } }, splits: {}, mailboxes: { m1: { inboxUnread: 1 } }, tags: {} };
    s.setSingleton("counts", counts);
    const first = s.getSingleton("counts");
    let calls = 0;
    s.subscribe("counts", () => calls++);
    s.setSingleton("counts", fromNetwork(counts));
    expect(s.getSingleton("counts")).toBe(first);
    expect(calls).toBe(0);
    s.setSingleton("counts", { ...fromNetwork(counts), views: { inbox: { total: 3, unread: 0 } } });
    expect(calls).toBe(1);
    expect(s.getSingleton("counts")!.mailboxes).toBe(first!.mailboxes);
  });

  it("copies a collection only when someone asks for the whole map", () => {
    const s = new EntityStore();
    s.upsert("thread", thread("t1"));
    const a = s.all("thread");
    expect(s.all("thread")).toBe(a);
    s.upsert("thread", thread("t2"));
    const b = s.all("thread");
    expect(b).not.toBe(a);
    expect(a.size).toBe(1); // an earlier snapshot is never modified
    expect(b.size).toBe(2);
    expect([...s.values("thread")].map((t) => t.id)).toEqual(["t1", "t2"]);
  });
});

describe("EntityStore: fine-grained subscriptions", () => {
  it("subscribeEntity fires for that entity only (add, change, overlay, remove)", () => {
    const s = new EntityStore();
    s.upsert("thread", thread("t1"));
    s.upsert("thread", thread("t2"));
    let one = 0;
    let two = 0;
    const off = s.subscribeEntity("thread", "t1", () => one++);
    s.subscribeEntity("thread", "t2", () => two++);
    s.upsert("thread", thread("t2", { flagged: true }));
    expect([one, two]).toEqual([0, 1]);
    s.addOverlay({ id: "o", threadIds: ["t1"], thread: (t) => ({ ...t, flagged: true }) });
    expect([one, two]).toEqual([1, 1]);
    s.removeOverlay("o");
    expect(one).toBe(2);
    s.remove("thread", "t1");
    expect(one).toBe(3);
    off();
    s.upsert("thread", thread("t1"));
    expect(one).toBe(3);
  });

  it("threadMessages returns the same array until that thread's messages change", () => {
    const s = new EntityStore();
    const d1 = { thread: thread("t1"), messages: [message("m1", "t1"), message("m2", "t1")] };
    const d2 = { thread: thread("t2"), messages: [message("m3", "t2")] };
    s.putThreadDetail(d1);
    s.putThreadDetail(d2);
    const a = s.threadMessages("t1")!;
    expect(a.map((m) => m.id)).toEqual(["m1", "m2"]);
    let one = 0;
    let any = 0;
    s.subscribeThreadMessages("t1", () => one++);
    s.subscribe("threadMessages", () => any++);

    s.putThreadDetail(fromNetwork(d1)); // refetch, nothing new
    s.upsert("message", message("m3", "t2", { seen: true })); // another thread
    expect(s.threadMessages("t1")).toBe(a);
    expect(one).toBe(0);
    expect(any).toBe(1);

    s.upsert("message", message("m2", "t1", { seen: true }));
    const b = s.threadMessages("t1")!;
    expect(b).not.toBe(a);
    expect(b[0]).toBe(a[0]);
    expect(b[1]!.seen).toBe(true);
    expect(one).toBe(1);

    s.upsert("message", message("m4", "t1")); // a new message of a loaded thread is attached
    expect(s.threadMessages("t1")!.map((m) => m.id)).toEqual(["m1", "m2", "m4"]);
    expect(one).toBe(2);
    expect(s.threadMessages("nope")).toBeUndefined();
  });

  it("select() re-renders only when the selected value changes", () => {
    const s = new EntityStore();
    s.upsert("thread", thread("t1", { unreadCount: 2 }));
    s.upsert("thread", thread("t2", { unreadCount: 0 }));
    const unreadIds = s.select((st) => [...st.values("thread")].filter((t) => t.unreadCount > 0).map((t) => t.id), { keys: ["thread"], isEqual: shallowEqual });
    const first = unreadIds.getSnapshot();
    expect(first).toEqual(["t1"]);
    expect(unreadIds.getSnapshot()).toBe(first);
    let calls = 0;
    const off = unreadIds.subscribe(() => calls++);
    s.upsert("thread", thread("t1", { unreadCount: 2, flagged: true })); // not what is selected
    expect(calls).toBe(0);
    expect(unreadIds.getSnapshot()).toBe(first);
    s.upsert("thread", thread("t2", { unreadCount: 1 }));
    expect(calls).toBe(1);
    expect(unreadIds.getSnapshot()).toEqual(["t1", "t2"]);
    off();
    s.upsert("thread", thread("t2", { unreadCount: 0 }));
    expect(calls).toBe(1);

    const hubName = s.select((st) => st.getSingleton("user")?.name ?? null);
    let names = 0;
    hubName.subscribe(() => names++);
    s.upsert("thread", thread("t3"));
    expect(names).toBe(0);
    s.setSingleton("user", { id: "u", email: "a@b.c", name: "A", role: "admin", totpEnabled: false, passkeyCount: 0, createdAt: "" });
    expect(names).toBe(1);
    expect(hubName.getSnapshot()).toBe("A");
  });

  it("tells overlay listeners what a thread looked like before and after", () => {
    const s = new EntityStore();
    s.upsert("thread", thread("t1"));
    const events: OverlayEvent[] = [];
    s.onOverlay((e) => events.push(e));
    s.addOverlay({ id: "o", threadIds: ["t1"], thread: (t) => ({ ...t, unreadCount: 0 }) });
    s.removeOverlay("o", "confirmed");
    expect(events.map((e) => [e.phase, e.reason, e.threads[0]!.before?.unreadCount, e.threads[0]!.after?.unreadCount])).toEqual([
      ["add", undefined, 1, 0],
      ["remove", "confirmed", 0, 1],
    ]);
  });

  it("a thread detail fetched before a change-feed entry does not override it", () => {
    const s = new EntityStore();
    s.putThreadDetail({ thread: thread("t1", { unreadCount: 1 }), messages: [message("m1", "t1")] });
    const since = s.feedMark();
    // While the next fetch is out, the feed marks the thread read and adds a message to it.
    s.applyChanges(
      [
        { seq: 1, entity: "message", op: "upsert", id: "m1", data: message("m1", "t1", { seen: true }) },
        { seq: 2, entity: "message", op: "upsert", id: "m2", data: message("m2", "t1", { seen: true }) },
        { seq: 3, entity: "thread", op: "upsert", id: "t1", data: thread("t1", { unreadCount: 0, messageCount: 2 }) },
      ],
      3,
    );
    s.putThreadDetail({ thread: thread("t1", { unreadCount: 1 }), messages: [message("m1", "t1")] }, since);
    expect(s.get("thread", "t1")?.unreadCount).toBe(0);
    expect(s.threadMessages("t1")!.map((m) => [m.id, m.seen])).toEqual([
      ["m1", true],
      ["m2", true],
    ]);
    // A fetch that left after those entries applies as usual.
    s.putThreadDetail({ thread: thread("t1", { unreadCount: 1 }), messages: [message("m1", "t1")] }, s.feedMark());
    expect(s.get("thread", "t1")?.unreadCount).toBe(1);
  });

  it("fills in restored thread details without overriding newer data", () => {
    const s = new EntityStore();
    s.upsert("thread", thread("t1"));
    s.upsert("thread", thread("t2"));
    s.putThreadDetail({ thread: thread("t2"), messages: [message("m9", "t2", { seen: true })] });
    s.upsert("message", message("m1", "t1", { seen: true })); // arrived by sync before the restore finished
    s.restoreThreadDetails([
      { threadId: "t1", ids: ["m1", "m2"], messages: [message("m1", "t1"), message("m2", "t1")] },
      { threadId: "t2", ids: ["m8"], messages: [message("m8", "t2")] },
      { threadId: "gone", ids: ["m7"], messages: [message("m7", "gone")] },
    ]);
    expect(s.threadMessages("t1")!.map((m) => [m.id, m.seen])).toEqual([
      ["m1", true],
      ["m2", false],
    ]);
    expect(s.threadMessages("t2")!.map((m) => m.id)).toEqual(["m9"]);
    expect(s.hasThreadDetail("gone")).toBe(false);
  });
});
