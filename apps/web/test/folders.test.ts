import type { Folder } from "@postern/protocol";
import { beforeEach, describe, expect, it } from "vitest";
import { canNest, deleteQuestion, favoriteFolders, followFolder, isMoveTarget, moveDestinations, nameProblem, nameTaken, pushRecent, readRecents, recentTargets, rememberMoveTarget, RECENTS_KEY, sidebarFolders, subtreeIds } from "../src/features/mail/folderModel";

let n = 0;
function folder(p: Partial<Folder> & { path: string }): Folder {
  const name = p.path.split("/").pop()!;
  return { id: `fld_${++n}`, mailboxId: "mbx_a", name, role: "custom", selectable: true, unreadCount: 0, totalCount: 0, favorite: false, hidden: false, sortOrder: n, ...p };
}

function tree() {
  const inbox = folder({ path: "Inbox", role: "inbox" });
  const sent = folder({ path: "Sent", role: "sent" });
  const trash = folder({ path: "Trash", role: "trash" });
  const clients = folder({ path: "Clients" });
  const acme = folder({ path: "Clients/Acme", parentId: clients.id });
  const acmeOld = folder({ path: "Clients/Acme/Old", parentId: acme.id });
  const hiring = folder({ path: "Hiring" });
  const hidden = folder({ path: "Receipts", hidden: true });
  const other = folder({ path: "Elsewhere", mailboxId: "mbx_b" });
  return { inbox, sent, trash, clients, acme, acmeOld, hiring, hidden, other, all: [inbox, sent, trash, clients, acme, acmeOld, hiring, hidden, other] };
}

describe("folder management", () => {
  it("finds a folder's subfolders", () => {
    const f = tree();
    expect(subtreeIds(f.all, f.clients.id)).toEqual(new Set([f.clients.id, f.acme.id, f.acmeOld.id]));
  });

  it("offers valid move destinations: not itself, its subfolders or its parent; inbox only off Gmail; hidden only when shown", () => {
    const f = tree();
    const imap = moveDestinations(f.acme, f.all, { provider: "imap" });
    expect(imap.topLevel).toBe(true);
    expect(imap.parents.map((x) => x.path)).toEqual(["Inbox", "Hiring"]);
    expect(moveDestinations(f.acme, f.all, { provider: "gmail" }).parents.map((x) => x.path)).toEqual(["Hiring"]);
    expect(moveDestinations(f.acme, f.all, { provider: "imap" }, true).parents.map((x) => x.path)).toEqual(["Inbox", "Hiring", "Receipts"]);
    const top = moveDestinations(f.hiring, f.all, { provider: "imap" });
    expect(top.topLevel).toBe(false);
    expect(top.parents.map((x) => x.path)).toEqual(["Inbox", "Clients", "Clients/Acme", "Clients/Acme/Old"]);
  });

  it("lets a folder be dragged into another folder of the same mailbox only", () => {
    const f = tree();
    expect(canNest(f.hiring, f.acme, f.all, { provider: "imap" })).toBe(true);
    expect(canNest(f.clients, f.acmeOld, f.all, { provider: "imap" })).toBe(false);
    expect(canNest(f.acme, f.clients, f.all, { provider: "imap" })).toBe(false); // already there
    expect(canNest(f.hiring, f.other, f.all, { provider: "imap" })).toBe(false);
    expect(canNest(f.hiring, f.trash, f.all, { provider: "imap" })).toBe(false);
    expect(canNest(f.hiring, f.inbox, f.all, { provider: "gmail" })).toBe(false);
    expect(canNest(f.inbox, f.hiring, f.all, { provider: "imap" })).toBe(false); // system folders stay
    expect(canNest(f.acme, null, f.all, { provider: "imap" })).toBe(true);
    expect(canNest(f.hiring, null, f.all, { provider: "imap" })).toBe(false);
  });

  it("checks names like the Hub", () => {
    const f = tree();
    expect(nameProblem("  ")).toBe("Enter a folder name.");
    expect(nameProblem("a/b")).toBe("A folder name can't contain / or \\.");
    expect(nameProblem("Projects")).toBeNull();
    expect(nameTaken(f.all, "mbx_a", f.clients.id, "acme")).toBe(true);
    expect(nameTaken(f.all, "mbx_a", f.clients.id, "acme", f.acme.id)).toBe(false);
    expect(nameTaken(f.all, "mbx_a", undefined, "Acme")).toBe(false);
  });

  it("says what deleting does with the subfolders and the mail", () => {
    const f = tree();
    const q = deleteQuestion(f.clients, f.all, { folderDelete: "trash" });
    expect(q.title).toBe("Delete “Clients”?");
    expect(q.subfolders).toBe(2);
    expect(q.description).toBe("“Clients” and its 2 subfolders are deleted. Its mail moves to the trash.");
    expect(deleteQuestion(f.acme, f.all, { folderDelete: "keep" }).description).toBe("“Acme” and its 1 subfolder are deleted. Conversations keep their other labels and stay in All Mail.");
    expect(deleteQuestion(f.hiring, f.all, undefined).description).toBe("“Hiring” is deleted. Its mail moves to the trash.");
  });

  it("moves conversations only into real folders, not Sent or hidden ones", () => {
    const f = tree();
    expect(isMoveTarget(f.acme)).toBe(true);
    expect(isMoveTarget(f.inbox)).toBe(true);
    expect(isMoveTarget(f.sent)).toBe(false);
    expect(isMoveTarget(f.hidden)).toBe(false);
  });

  describe("recent move targets", () => {
    beforeEach(() => {
      // A plain in-memory localStorage (the tests run without a DOM).
      const data = new Map<string, string>();
      (globalThis as { localStorage?: unknown }).localStorage = {
        getItem: (k: string) => data.get(k) ?? null,
        setItem: (k: string, v: string) => void data.set(k, v),
        removeItem: (k: string) => void data.delete(k),
      };
      localStorage.removeItem(RECENTS_KEY);
    });
    it("keeps the last five, newest first, each once", () => {
      expect(pushRecent(["a", "b", "c"], "b")).toEqual(["b", "a", "c"]);
      expect(pushRecent(["a", "b", "c", "d", "e"], "f")).toEqual(["f", "a", "b", "c", "d"]);
      for (const id of ["1", "2", "3", "4", "5", "6", "2"]) rememberMoveTarget(id);
      expect(readRecents()).toEqual(["2", "6", "5", "4", "3"]);
    });
    it("drops folders that are gone or hidden", () => {
      const f = tree();
      const map = new Map(f.all.map((x) => [x.id, x]));
      expect(recentTargets(["fld_gone", f.hidden.id, f.acme.id, f.sent.id], map)).toEqual([f.acme]);
    });
  });

  it("sidebar: hidden folders only when shown, inbox never (the mailbox row is the inbox)", () => {
    const f = tree();
    const mine = f.all.filter((x) => x.mailboxId === "mbx_a");
    const shown = sidebarFolders(mine, false);
    expect(shown.system.map((x) => x.path)).toEqual(["Sent", "Trash"]);
    expect(shown.custom.map((r) => [r.folder.path, r.depth])).toEqual([
      ["Clients", 0],
      ["Clients/Acme", 1],
      ["Clients/Acme/Old", 2],
      ["Hiring", 0],
    ]);
    expect(sidebarFolders(mine, true).custom.map((r) => r.folder.path)).toContain("Receipts");
  });

  it("sidebar: favorites of the mailboxes on screen, in mailbox order", () => {
    const f = tree();
    const all = [{ ...f.other, favorite: true }, { ...f.hiring, favorite: true }, { ...f.hidden, favorite: true }, f.acme];
    expect(favoriteFolders(all, [{ id: "mbx_a" }, { id: "mbx_b" }], false).map((x) => x.path)).toEqual(["Hiring", "Elsewhere"]);
    expect(favoriteFolders(all, [{ id: "mbx_b" }, { id: "mbx_a" }], true).map((x) => x.path)).toEqual(["Elsewhere", "Hiring", "Receipts"]);
    expect(favoriteFolders(all, [{ id: "mbx_b" }], false).map((x) => x.path)).toEqual(["Elsewhere"]);
  });

  it("follows the folder on screen to its new id after a rename", () => {
    const f = tree();
    const renamedAcme = { ...f.acmeOld, id: "fld_new", path: "Customers/Acme/Old" };
    const now = [f.inbox, renamedAcme];
    expect(followFolder(f.acmeOld, now, { mailboxId: "mbx_a", from: "Clients", to: "Customers" })).toBe(renamedAcme);
    expect(followFolder(f.acmeOld, now, null)).toBeNull();
    expect(followFolder(f.acmeOld, now, { mailboxId: "mbx_b", from: "Clients", to: "Customers" })).toBeNull();
  });
});
