import { afterEach, describe, expect, it } from "vitest";
import type { Folder, Space, ThreadSummary } from "@postern/protocol";
import { compareThreads, matchesQuery, type PredicateContext } from "../src/views";
import { queryKey } from "../src/threadCache";
import { setup, until } from "./helpers";

const folders = new Map<string, Folder>(
  (
    [
      ["f_inbox", "inbox"],
      ["f_archive", "archive"],
      ["f_trash", "trash"],
      ["f_spam", "spam"],
      ["f_sent", "sent"],
      ["f_custom", "custom"],
    ] as const
  ).map(([id, role]) => [id, { id, mailboxId: "m1", name: id, path: id, role, selectable: true, unreadCount: 0, totalCount: 0, favorite: false, hidden: false, sortOrder: 0 }]),
);
const spaces = new Map<string, Space>([["s1", { id: "s1", name: "Work", color: "#000", mailboxIds: ["m1"], sortOrder: 0 }]]);
const NOW = Date.parse("2026-11-08T12:00:00.000Z");
const ctx: PredicateContext = { folders, spaces, now: NOW };

function thread(p: Partial<ThreadSummary> = {}): ThreadSummary {
  return {
    id: "t1",
    subject: "Hello",
    snippet: "",
    participants: [],
    lastFrom: { email: "a@b.c" },
    messageCount: 1,
    unreadCount: 0,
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

describe("view predicates", () => {
  it("inbox excludes snoozed, screened, trashed and archived threads", () => {
    expect(matchesQuery(thread(), { view: "inbox" }, ctx)).toBe(true);
    expect(matchesQuery(thread({ snoozedUntil: "2026-11-09T08:00:00.000Z" }), { view: "inbox" }, ctx)).toBe(false);
    expect(matchesQuery(thread({ snoozedUntil: "2026-11-01T08:00:00.000Z" }), { view: "inbox" }, ctx)).toBe(true);
    expect(matchesQuery(thread({ screened: true }), { view: "inbox" }, ctx)).toBe(false);
    expect(matchesQuery(thread({ inInbox: false, folderIds: ["f_archive"] }), { view: "inbox" }, ctx)).toBe(false);
    expect(matchesQuery(thread({ folderIds: ["f_inbox", "f_trash"] }), { view: "inbox" }, ctx)).toBe(false);
  });

  it("splits by category; custom splits are undecidable", () => {
    expect(matchesQuery(thread({ category: "newsletters" }), { view: "inbox", split: "newsletters" }, ctx)).toBe(true);
    expect(matchesQuery(thread({ category: "people" }), { view: "inbox", split: "newsletters" }, ctx)).toBe(false);
    expect(matchesQuery(thread(), { view: "inbox", split: "spl_custom" }, ctx)).toBeUndefined();
  });

  it("covers starred, snoozed, follow-ups, screener, archive, trash, spam, sent, folder and tag views", () => {
    expect(matchesQuery(thread({ flagged: true }), { view: "starred" }, ctx)).toBe(true);
    expect(matchesQuery(thread({ flagged: true, folderIds: ["f_trash"] }), { view: "starred" }, ctx)).toBe(false);
    expect(matchesQuery(thread({ snoozedUntil: "2026-11-09T08:00:00.000Z" }), { view: "snoozed" }, ctx)).toBe(true);
    expect(matchesQuery(thread({ followUpAt: "2026-11-10T08:00:00.000Z" }), { view: "followups" }, ctx)).toBe(true);
    expect(matchesQuery(thread({ screened: true }), { view: "screener" }, ctx)).toBe(true);
    expect(matchesQuery(thread({ inInbox: false, folderIds: ["f_archive"] }), { view: "archive" }, ctx)).toBe(true);
    expect(matchesQuery(thread({ inInbox: false, folderIds: ["f_sent"] }), { view: "archive" }, ctx)).toBe(false);
    expect(matchesQuery(thread({ inInbox: false, folderIds: ["f_trash"] }), { view: "trash" }, ctx)).toBe(true);
    expect(matchesQuery(thread({ inInbox: false, folderIds: ["f_spam"] }), { view: "spam" }, ctx)).toBe(true);
    expect(matchesQuery(thread({ folderIds: ["f_sent"] }), { view: "sent" }, ctx)).toBe(true);
    expect(matchesQuery(thread({ folderIds: ["f_custom"] }), { view: "folder:f_custom" }, ctx)).toBe(true);
    expect(matchesQuery(thread({ tagIds: ["tg"] }), { view: "tag:tg" }, ctx)).toBe(true);
    expect(matchesQuery(thread(), { view: "search", q: "x" }, ctx)).toBeUndefined();
  });

  it("excludes wholly junked ordinary search rows without guessing explicit junk or mixed folders", () => {
    const junk = thread({ inInbox: false, folderIds: ["f_trash", "f_spam"] });
    expect(matchesQuery(junk, { view: "search", q: "invoice" }, ctx)).toBe(false);
    expect(matchesQuery(junk, { view: "search", q: "in:inbox invoice" }, ctx)).toBe(false);
    for (const q of ["in:trash invoice", "IN:SPAM", "invoice OR in:junk", "-in:bin", "in:(trash OR sent)"])
      expect(matchesQuery(junk, { view: "search", q }, ctx)).toBeUndefined();
    for (const folderIds of [["f_inbox", "f_trash"], ["f_trash", "unknown"], []])
      expect(matchesQuery(thread({ folderIds }), { view: "search", q: "invoice" }, ctx)).toBeUndefined();
  });

  it("applies mailbox and space filters", () => {
    expect(matchesQuery(thread(), { view: "inbox", mailbox: "m2" }, ctx)).toBe(false);
    expect(matchesQuery(thread(), { view: "inbox", space: "s1" }, ctx)).toBe(true);
    expect(matchesQuery(thread({ mailboxIds: ["m9"] }), { view: "inbox", space: "s1" }, ctx)).toBe(false);
    expect(matchesQuery(thread(), { view: "inbox", space: "unknown" }, ctx)).toBeUndefined();
  });

  it("sorts pinned first in the inbox, then newest first", () => {
    const a = thread({ id: "a", lastMessageAt: "2026-11-08T09:00:00.000Z", pinned: true });
    const b = thread({ id: "b", lastMessageAt: "2026-11-08T11:00:00.000Z" });
    expect([b, a].sort((x, y) => compareThreads(x, y, "inbox")).map((t) => t.id)).toEqual(["a", "b"]);
    expect([a, b].sort((x, y) => compareThreads(x, y, "all")).map((t) => t.id)).toEqual(["b", "a"]);
  });

  it("builds cache keys independent of cursor and key order", () => {
    expect(queryKey({ view: "inbox", space: "s1", cursor: "50" })).toBe(queryKey({ space: "s1", view: "inbox" }));
    expect(queryKey({ view: "inbox" })).not.toBe(queryKey({ view: "inbox", split: "people" }));
  });
});

describe("ThreadListCache", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });

  it("loads pages, paginates, and updates lists in place from thread changes", async () => {
    const { hub, client } = setup();
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    const inbox = { view: "inbox" as const };
    const archive = { view: "archive" as const };
    let notified = 0;
    const unsub = client.cache.subscribe(inbox, () => notified++);
    const unsubArchive = client.cache.subscribe(archive, () => undefined);
    cleanups.push(unsub, unsubArchive);
    await until(() => client.cache.getState(inbox).loaded && client.cache.getState(archive).loaded);
    const first = client.cache.getState(inbox);
    expect(first.ids.length).toBeGreaterThan(10);
    // Pinned thread first.
    expect(client.store.get("thread", first.ids[0]!)?.pinned).toBe(true);

    // Pagination on a long list.
    const all = { view: "all" as const };
    client.cache.subscribe(all, () => undefined);
    await until(() => client.cache.getState(all).loaded);
    const before = client.cache.getState(all).ids.length;
    expect(client.cache.getState(all).nextCursor).not.toBeNull();
    await client.cache.loadMore(all);
    expect(client.cache.getState(all).ids.length).toBeGreaterThan(before);

    // A new message arrives → appears at the top (below pinned) without a refetch.
    const fetchesBefore = hub.requests.filter((r) => r.path === "/threads").length;
    const tid = hub.deliver({ mailboxId: "mbx_work", from: { name: "Lena", email: "lena@northwind.studio" }, subject: "Fresh", text: "New!" });
    await until(() => client.cache.getState(inbox).ids.includes(tid));
    expect(client.cache.getState(inbox).ids.indexOf(tid)).toBe(1);
    expect(hub.requests.filter((r) => r.path === "/threads").length).toBe(fetchesBefore);
    expect(notified).toBeGreaterThan(0);

    // Archive moves it from inbox to archive (optimistically).
    client.commands.archive([tid]);
    expect(client.cache.getState(inbox).ids).not.toContain(tid);
    expect(client.cache.getState(archive).ids[0]).toBe(tid);
  });

  it("revalidates stale lists after an invalidate change", async () => {
    const { hub, client } = setup();
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    const q = { view: "inbox" as const, split: "people" };
    cleanups.push(client.cache.subscribe(q, () => undefined));
    await until(() => client.cache.getState(q).loaded);
    const fetches = () => hub.requests.filter((r) => r.path === "/threads").length;
    const n = fetches();
    hub.emit("invalidate", "upsert", "threads", { mailboxId: "mbx_work" });
    await until(() => fetches() > n);
    await until(() => client.cache.getState(q).status === "idle" && !client.cache.getState(q).stale);
  });

  it("persists and restores recent pages for instant start", async () => {
    const { hub, client } = setup();
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    const q = { view: "inbox" as const };
    cleanups.push(client.cache.subscribe(q, () => undefined));
    await until(() => client.cache.getState(q).loaded);
    await client.persistNow();

    const { MailClient } = await import("../src/client");
    const second = new MailClient({ client: "web", transport: hub.transport, socketFactory: hub.socketFactory, persistence: client.persistence, lifecycle: null });
    expect(await second.restore()).toBe(true);
    const restored = second.cache.getState(q);
    expect(restored.loaded).toBe(true);
    expect(restored.stale).toBe(true);
    expect(restored.ids.slice(0, 5)).toEqual(client.cache.getState(q).ids.slice(0, 5));
    expect(second.store.list("mailbox")).toHaveLength(3);
    second.stop();
  });
});
