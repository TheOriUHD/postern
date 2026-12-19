import { afterEach, describe, expect, it } from "vitest";
import type { ApiError } from "../src/api";
import { setup, until } from "./helpers";

describe("folder management in the demo Hub", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });
  async function started() {
    const ctx = setup();
    cleanups.push(() => {
      ctx.client.stop();
      ctx.hub.dispose();
    });
    await ctx.client.start();
    await until(() => ctx.client.sync.connection.get().live);
    return ctx;
  }
  const byPath = (hub: ReturnType<typeof setup>["hub"], mailboxId: string, path: string) => [...hub.folders.values()].find((f) => f.mailboxId === mailboxId && f.path === path);
  const status = async (p: Promise<unknown>) => {
    try {
      await p;
      return 200;
    } catch (e) {
      return (e as ApiError).status;
    }
  };

  it("creates folders and subfolders, refusing a name that is taken", async () => {
    const { hub, api, store } = await started();
    const top = await api.folders.create({ mailboxId: "mbx_family", name: "Garden" });
    const sub = await api.folders.create({ mailboxId: "mbx_family", name: "Cakes", parentId: top.id });
    expect(sub.path).toBe("Garden/Cakes");
    expect(sub.parentId).toBe(top.id);
    expect(await status(api.folders.create({ mailboxId: "mbx_family", name: "garden" }))).toBe(409);
    // Gmail: labels don't nest under the inbox.
    const gmailInbox = [...hub.folders.values()].find((f) => f.mailboxId === "mbx_personal" && f.role === "inbox")!;
    expect(await status(api.folders.create({ mailboxId: "mbx_personal", name: "X", parentId: gmailInbox.id }))).toBe(400);
    await until(() => !!store.get("folder", sub.id));
  });

  it("renames with new ids on IMAP-like mailboxes, moving mail and subfolders along", async () => {
    const { hub, api, store } = await started();
    const top = await api.folders.create({ mailboxId: "mbx_family", name: "Garden" });
    const sub = await api.folders.create({ mailboxId: "mbx_family", name: "Cakes", parentId: top.id });
    const tid = [...hub.meta.keys()].find((t) => [...hub.messages.values()].some((m) => m.threadId === t && m.mailboxId === "mbx_family"))!;
    await api.commands([{ id: "c1", type: "thread.move", threadIds: [tid], folderId: sub.id }]);
    const renamed = await api.folders.rename(top.id, { name: "Cooking" });
    expect(renamed.id).not.toBe(top.id);
    expect(renamed.path).toBe("Cooking");
    const newSub = byPath(hub, "mbx_family", "Cooking/Cakes")!;
    expect(newSub.id).not.toBe(sub.id);
    expect(newSub.parentId).toBe(renamed.id);
    expect(hub.folders.has(top.id)).toBe(false);
    expect([...hub.messages.values()].filter((m) => m.threadId === tid).every((m) => m.folderIds.includes(newSub.id))).toBe(true);
    await until(() => !store.get("folder", top.id) && !!store.get("folder", newSub.id));
    expect(store.get("thread", tid)?.folderIds).toContain(newSub.id);

    // Moving to the top level, and not into itself.
    const moved = await api.folders.rename(newSub.id, { parentId: null });
    expect(moved.path).toBe("Cakes");
    expect(moved.parentId).toBeUndefined();
    expect(await status(api.folders.rename(renamed.id, { parentId: renamed.id }))).toBe(400);
    // System folders stay as they are.
    const inbox = [...hub.folders.values()].find((f) => f.mailboxId === "mbx_family" && f.role === "inbox")!;
    expect(await status(api.folders.rename(inbox.id, { name: "In" }))).toBe(400);
    expect(await status(api.folders.remove(inbox.id))).toBe(400);
  });

  it("keeps ids on Gmail and Outlook", async () => {
    const { hub, api } = await started();
    const acme = byPath(hub, "mbx_work", "Clients/Acme")!;
    const renamed = await api.folders.rename(acme.id, { name: "Acme Corp" });
    expect(renamed.id).toBe(acme.id);
    expect(renamed.path).toBe("Clients/Acme Corp");
  });

  it("deletes a folder with its subfolders: mail to the trash, or (Gmail) only the label", async () => {
    const { hub, api, store } = await started();
    const clients = byPath(hub, "mbx_work", "Clients")!;
    const acme = byPath(hub, "mbx_work", "Clients/Acme")!;
    const acmeMail = [...hub.messages.values()].filter((m) => m.folderIds.includes(acme.id));
    expect(acmeMail.length).toBeGreaterThan(0);
    const res = await api.folders.remove(clients.id);
    expect(res.deletedIds).toEqual(expect.arrayContaining([clients.id, acme.id]));
    const trash = [...hub.folders.values()].find((f) => f.mailboxId === "mbx_work" && f.role === "trash")!;
    for (const m of acmeMail) expect(hub.messages.get(m.id)!.folderIds).toEqual([trash.id]);
    await until(() => !store.get("folder", acme.id));

    const label = await api.folders.create({ mailboxId: "mbx_personal", name: "Keep" });
    const tid = [...hub.messages.values()].find((m) => m.mailboxId === "mbx_personal")!.threadId;
    const before = [...hub.messages.values()].filter((m) => m.threadId === tid).map((m) => m.folderIds);
    for (const m of [...hub.messages.values()].filter((x) => x.threadId === tid)) hub.messages.set(m.id, { ...m, folderIds: [...m.folderIds, label.id] });
    await api.folders.remove(label.id);
    expect([...hub.messages.values()].filter((m) => m.threadId === tid).map((m) => m.folderIds)).toEqual(before);
  });

  it("colour, favorite and hidden are folder prefs", async () => {
    const { hub, api, store } = await started();
    const invoices = byPath(hub, "mbx_work", "Invoices")!;
    const next = await api.folders.update(invoices.id, { color: "#e5484d", favorite: true, hidden: true });
    expect(next).toMatchObject({ color: "#e5484d", favorite: true, hidden: true });
    await until(() => store.get("folder", invoices.id)?.color === "#e5484d");
  });

  it("thread.move to another mailbox copies the mail there and trashes the original", async () => {
    const { hub, api, store } = await started();
    const target = await api.folders.create({ mailboxId: "mbx_family", name: "From work" });
    const tid = [...hub.messages.values()].find((m) => m.mailboxId === "mbx_work" && m.folderIds.length)!.threadId;
    const count = [...hub.messages.values()].filter((m) => m.threadId === tid).length;
    const res = await api.commands([{ id: "c3", type: "thread.move", threadIds: [tid], folderId: target.id }]);
    expect(res.results[0]?.ok).toBe(true);
    const copies = [...hub.messages.values()].filter((m) => m.mailboxId === "mbx_family" && m.folderIds.includes(target.id));
    expect(copies).toHaveLength(count);
    const trash = [...hub.folders.values()].find((f) => f.mailboxId === "mbx_work" && f.role === "trash")!;
    for (const m of [...hub.messages.values()].filter((x) => x.threadId === tid)) expect(m.folderIds).toEqual([trash.id]);
    await until(() => !!store.get("thread", copies[0]!.threadId));
  });
});
