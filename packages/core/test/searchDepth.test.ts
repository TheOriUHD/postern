import { describe, expect, it } from "vitest";
import { FakeHub } from "../src/fake";
import { queryHighlightTerms, SEARCH_OPERATORS } from "../src/util/query";
import { attachmentKind, chipActive, chipValue, clearChip, dateChip, setAttachmentChip, setChip, setChipValue, setDateChip, setUnreadChip } from "../src/util/queryEdit";
import { apiFor, loadRows, setup, until } from "./helpers";

describe("filter chips edit the query", () => {
  it("add a token at the end and show as active", () => {
    const q = setChipValue("invoice", "from", "anna@example.com");
    expect(q).toBe("invoice from:anna@example.com");
    expect(chipActive(q, "from")).toBe(true);
    expect(chipValue(q, "from")).toBe("anna@example.com");
    expect(chipActive(q, "to")).toBe(false);
  });

  it("replace a token of the same operator where it was", () => {
    expect(setChipValue("from:bob invoice", "from", "anna")).toBe("from:anna invoice");
    expect(setChipValue("from:bob invoice from:carl", "from", "anna")).toBe("from:anna invoice");
    expect(setChipValue("in:archive report", "folder", "Client work")).toBe('in:"Client work" report');
  });

  it("clear a chip and leave the rest alone", () => {
    expect(clearChip("invoice from:bob is:unread", "from")).toBe("invoice is:unread");
    expect(setUnreadChip("invoice is:unread", false)).toBe("invoice");
    expect(setChipValue("x mailbox:me@work.com", "mailbox", null)).toBe("x");
  });

  it("never touch negated terms the user typed", () => {
    expect(chipActive("-from:bob", "from")).toBe(false);
    expect(setChipValue("-from:bob invoice", "from", "anna")).toBe("-from:bob invoice from:anna");
  });

  it("take an OR with a removed token", () => {
    expect(clearChip("from:a OR from:b invoice", "from")).toBe("invoice");
    expect(clearChip("subject:x OR from:b", "from")).toBe("subject:x");
  });

  it("group has:attachment and the file kinds in one chip", () => {
    expect(setAttachmentChip("report has:attachment", "pdf")).toBe("report has:pdf");
    expect(chipValue("has:spreadsheet", "attachment")).toBe("spreadsheet");
    expect(chipValue("has:attachments", "attachment")).toBe("attachment");
    // has:invite and has:link are not attachment filters.
    expect(chipActive("has:invite", "attachment")).toBe(false);
    expect(setAttachmentChip("has:link has:image", null)).toBe("has:link");
  });

  it("write date presets as newer_than and ranges as after/before", () => {
    expect(setDateChip("x", "7d")).toBe("x newer_than:7d");
    expect(dateChip("x newer_than:7d")).toEqual({ kind: "preset", value: "7d" });
    const r = setDateChip("x newer_than:7d", { after: "2026-01-01", before: "2026-02-01" });
    expect(r).toBe("x after:2026-01-01 before:2026-02-01");
    expect(dateChip(r)).toEqual({ kind: "custom", after: "2026-01-01", before: "2026-02-01" });
    expect(dateChip("x")).toEqual({ kind: "any" });
    expect(setDateChip(r, null)).toBe("x");
    expect(setChip("", "date", ["after:2026-01-01"])).toBe("after:2026-01-01");
  });
});

describe("search operators and highlighting", () => {
  it("offer body: and the attachment kinds", () => {
    const ops = SEARCH_OPERATORS.map((o) => o.op);
    for (const op of ["body:", "has:pdf", "has:document", "has:spreadsheet", "has:presentation", "has:image"]) expect(ops).toContain(op);
  });

  it("mark free text and subject:/body: values only", () => {
    expect(queryHighlightTerms('budget from:anna subject:review body:"next steps" -draft OR in:archive has:pdf AND')).toEqual(["budget", "review", "next steps"]);
  });

  it("know attachment kinds by type and name", () => {
    expect(attachmentKind("a.pdf", "application/pdf")).toBe("pdf");
    expect(attachmentKind("photo.jpg", "image/jpeg")).toBe("image");
    expect(attachmentKind("x.xlsx", "application/octet-stream")).toBe("spreadsheet");
    expect(attachmentKind("x.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")).toBe("document");
    expect(attachmentKind("deck.pptx", "application/vnd.openxmlformats-officedocument.presentationml.presentation")).toBe("presentation");
    expect(attachmentKind("a.zip", "application/zip")).toBe("archive");
    expect(attachmentKind("blob", "application/octet-stream")).toBe("other");
  });
});

describe("the fake Hub's search depth endpoints", () => {
  const hub = () => {
    const h = new FakeHub({ start: "signedIn" });
    h.serverSearchDelayMs = 0;
    return h;
  };

  it("announces the capabilities", async () => {
    const info = await apiFor(hub()).info();
    for (const c of ["searchTop", "searchServer", "savedSearches", "attachmentList"] as const) expect(info.capabilities).toContain(c);
  });

  it("matches has:pdf, has:spreadsheet and body:", async () => {
    const h = hub();
    const api = apiFor(h);
    const pdf = await api.threads.list({ view: "search", q: "has:pdf" });
    expect(pdf.threads.length).toBeGreaterThan(3);
    const sheets = await api.threads.list({ view: "search", q: "has:spreadsheet" });
    expect(sheets.threads.length).toBe(2);
    expect(sheets.threads.some((t) => /Q4/.test(t.subject))).toBe(true);
    const body = await api.threads.list({ view: "search", q: "body:NX7Q2L" });
    expect(body.threads.length).toBe(1);
    // body: only searches the text: a word that is only in subjects matches nothing.
    const subj = (await api.threads.list({ view: "search", q: "has:pdf" })).threads[0]!.subject.split(/\s+/).find((w) => w.length > 6)!;
    const bodyOnly = await api.threads.list({ view: "search", q: `body:"${subj}"` });
    const free = await api.threads.list({ view: "search", q: `"${subj}"` });
    expect(free.threads.length).toBeGreaterThanOrEqual(bodyOnly.threads.length);
  });

  it("answers top results by relevance, none without free text", async () => {
    const api = apiFor(hub());
    const top = await api.search.top({ q: "invoice" });
    expect(top.threads.length).toBeGreaterThan(0);
    expect(top.threads.length).toBeLessThanOrEqual(3);
    expect(top.threads[0]!.subject.toLowerCase()).toContain("invoice");
    expect((await api.search.top({ q: "is:unread" })).threads).toEqual([]);
  });

  it("searches on the server and says which mailboxes could not", async () => {
    const api = apiFor(hub());
    const local = (await api.threads.list({ view: "search", q: "invoice" })).threads.map((t) => t.id);
    const r = await api.search.server({ q: "invoice" });
    expect(r.threads.length).toBeGreaterThan(0);
    // It found an old conversation the engine didn't have, and stored it: it opens like any other.
    const fresh = r.threads.filter((t) => !local.includes(t.id));
    expect(fresh.length).toBe(1);
    expect((await api.threads.get(fresh[0]!.id)).thread.id).toBe(fresh[0]!.id);
    // Asked again: the same conversation, not another copy.
    expect((await api.search.server({ q: "invoice" })).threads.filter((t) => !local.includes(t.id)).map((t) => t.id)).toEqual([fresh[0]!.id]);
    expect(r.mailboxes.some((m) => m.status === "searched")).toBe(true);
    expect(r.mailboxes.some((m) => m.status === "failed" && !!m.error)).toBe(true);
  });

  it("keeps saved searches in the sidebar with their own view and counts", async () => {
    const api = apiFor(hub());
    const created = await api.splits.create({ name: "PDFs", query: "has:pdf", placement: "sidebar" });
    expect(created.placement).toBe("sidebar");
    const list = await api.threads.list({ view: `saved:${created.id}` });
    const search = await api.threads.list({ view: "search", q: "has:pdf" });
    expect(list.threads.map((t) => t.id)).toEqual(search.threads.map((t) => t.id));
    const counts = await api.counts();
    expect(counts.splits[created.id]!.total).toBe(list.threads.length);
    expect(counts.splits[created.id]!.unread).toBe(list.threads.filter((t) => t.unreadCount > 0).length);
    const moved = await api.splits.update(created.id, { placement: "inbox" });
    expect(moved.placement).toBe("inbox");
    await expect(api.threads.list({ view: `saved:${created.id}` })).rejects.toMatchObject({ code: "not_found" });
    await expect(api.splits.update("people", { placement: "sidebar" })).rejects.toMatchObject({ code: "invalid_request" });
  });

  it("lists attachments across mailboxes with filters and pages", async () => {
    const api = apiFor(hub());
    const all = await api.attachments.list({ limit: 200 });
    expect(all.attachments.length).toBeGreaterThan(8);
    expect(all.attachments.every((a) => !a.inline && a.contentType !== "text/calendar")).toBe(true);
    const dates = all.attachments.map((a) => a.date);
    expect([...dates].sort().reverse()).toEqual(dates);
    const pdfs = await api.attachments.list({ kind: "pdf" });
    expect(pdfs.attachments.length).toBeGreaterThan(0);
    expect(pdfs.attachments.every((a) => a.kind === "pdf")).toBe(true);
    const images = await api.attachments.list({ kind: "image" });
    expect(images.attachments.every((a) => a.contentType.startsWith("image/"))).toBe(true);
    const named = await api.attachments.list({ q: "budget" });
    expect(named.attachments.map((a) => a.filename)).toEqual(["Q4-budget-draft.xlsx", "Budget 2027.xlsx"]);
    const from = await api.attachments.list({ from: "ledgerly-nobody" });
    expect(from.attachments).toEqual([]);
    const p1 = await api.attachments.list({ limit: 3 });
    expect(p1.nextCursor).toBeTruthy();
    const p2 = await api.attachments.list({ limit: 3, cursor: p1.nextCursor });
    expect(p2.attachments[0]!.id).toBe(all.attachments[3]!.id);
  });
});

describe("a saved search on a client", () => {
  it("shows other conversations and a new count once its query changes (here or on another device)", async () => {
    const ctx = setup();
    await ctx.client.start();
    await until(() => ctx.client.sync.connection.get().live && !!ctx.store.get("split", "spl_saved_receipts"));
    const query = { view: "saved:spl_saved_receipts" as const };
    const unsub = await loadRows(ctx.client, query, 1);
    const before = ctx.client.cache.getState(query).ids.length;
    expect(before).toBeGreaterThan(1);
    // Another device narrows it down.
    await apiFor(ctx.hub).splits.update("spl_saved_receipts", { query: "subject:receipt from:bookshop-nobody" });
    await until(() => ctx.client.cache.getState(query).ids.length === 0 && ctx.store.getSingleton("counts")?.splits.spl_saved_receipts?.total === 0);
    unsub();
    ctx.client.stop();
    ctx.hub.dispose();
  });
});
