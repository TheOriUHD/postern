import { afterEach, describe, expect, it } from "vitest";
import { ApiError } from "../src/api";
import { FakeHub } from "../src/fake";
import { apiFor } from "./helpers";

describe("fake Hub: send flow extras, reactions, people, mailbox extras", () => {
  const hubs: FakeHub[] = [];
  afterEach(() => {
    while (hubs.length) hubs.pop()!.dispose();
  });
  const start = () => {
    const hub = new FakeHub({ start: "signedIn" });
    hubs.push(hub);
    hub.settings.undoSendSeconds = 0;
    return { hub, api: apiFor(hub) };
  };

  it("lists nudges and hides a dismissed one", async () => {
    const { api } = start();
    const { nudges } = await api.nudges.list();
    expect(nudges.length).toBeGreaterThan(0);
    const first = nudges[0]!;
    await api.nudges.dismiss(first.thread.id);
    expect((await api.nudges.list()).nudges.some((n) => n.thread.id === first.thread.id)).toBe(false);
  });

  it("answers a read-receipt request once", async () => {
    const { hub, api } = start();
    const [id] = [...hub.readReceipts.keys()];
    expect((await api.messages.body(id!)).readReceipt?.state).toBe("pending");
    expect(await api.messages.readReceipt(id!, false)).toEqual({ state: "declined" });
    expect((await api.messages.body(id!)).readReceipt?.state).toBe("declined");
  });

  it("sends a reaction that shows on the message and folds the reaction mail", async () => {
    const { hub, api } = start();
    const target = [...hub.messages.values()].find((m) => m.from.email === "kwame@acme-logistics.com" && !m.listUnsubscribe)!;
    const item = await api.messages.react(target.id, "👍");
    expect(item.status).toBe("sent");
    const detail = await api.threads.get(target.threadId);
    expect(detail.messages.find((m) => m.id === target.id)!.reactions).toEqual([expect.objectContaining({ emoji: "👍", mine: true, count: 1 })]);
    expect(detail.messages.some((m) => m.isReaction)).toBe(true);
    await expect(api.messages.react(target.id, "ok")).rejects.toBeInstanceOf(ApiError);
  });

  it("cleans up a conversation after a dry run", async () => {
    const { hub, api } = start();
    const tid = hub.allSummaries().find((t) => hub.threadMessages(t.id).filter((m) => m.seen && !m.attachments.length).length >= 3)?.id;
    if (!tid) return;
    const dry = await api.threads.cleanup(tid, true);
    const before = hub.threadMessages(tid).length;
    const done = await api.threads.cleanup(tid);
    expect(done.messageIds).toEqual(dry.messageIds);
    expect(hub.threadMessages(tid).length).toBe(before - dry.messageIds.length);
  });

  it("archives the conversation after send and archive", async () => {
    const { hub, api } = start();
    const s = hub.allSummaries().find((t) => t.inInbox && t.messageCount === 1)!;
    const m = hub.threadMessages(s.id)[0]!;
    const prefill = await api.compose.prefill({ mode: "reply", messageId: m.id });
    const d = await api.drafts.create({ ...prefill, to: [{ email: "x@example.com" }] });
    const item = await api.drafts.send(d.id, { archive: true });
    expect(item.archive).toBe(true);
    expect(hub.summary(s.id)!.inInbox).toBe(false);
  });

  it("copies template files for a draft and keeps attachmentIds on save", async () => {
    const { api } = start();
    const { templates } = await api.templates.list();
    const tpl = templates.find((t) => t.attachments?.length)!;
    const { attachments } = await api.templates.use(tpl.id);
    expect(attachments).toHaveLength(1);
    expect(attachments[0]!.id).not.toBe(tpl.attachments![0]!.id);
    const up = await api.uploads.create(new Blob(["x"], { type: "text/plain" }), { filename: "notes.txt" });
    const saved = await api.templates.update(tpl.id, { attachmentIds: [up.id] });
    expect(saved.attachments!.map((a) => a.filename)).toEqual(["notes.txt"]);
  });

  it("opens a person card by address with provider fields and files", async () => {
    const { api } = start();
    const card = await api.contacts.lookup("priya@northwind.studio");
    expect(card.contact.sources).toContain("microsoft");
    expect(card.contact.phones?.length).toBeGreaterThan(0);
    expect(card.recentThreads.length).toBeGreaterThan(0);
    expect(card.recentFiles?.length).toBeGreaterThan(0);
    await expect(api.contacts.lookup("nobody@nowhere.example")).rejects.toMatchObject({ status: 404 });
  });

  it("adds a shared mailbox, finds aliases and re-consents for extras", async () => {
    const { hub, api } = start();
    const shared = await api.mailboxes.addShared("mbx_work", { email: "support@northwind.studio", displayName: "Support" });
    expect(shared.sharedVia).toBe("mbx_work");
    expect([...hub.identities.values()].find((i) => i.mailboxId === shared.id)?.delegation).toBe("sendAs");
    await expect(api.mailboxes.addShared("mbx_personal", { email: "a@b.example" })).rejects.toMatchObject({ status: 403 });
    const gmail = await api.mailboxes.aliases("mbx_personal");
    expect(gmail.supported).toBe(true);
    expect(gmail.aliases.find((a) => a.primary)?.hasIdentity).toBe(true);
    await api.mailboxes.oauthStart({ provider: "microsoft", mailboxId: "mbx_work", grants: ["contacts", "cloudFiles", "sharedMailboxes"] });
    expect(hub.mailboxes.get("mbx_work")!.grants!.granted).toContain("cloudFiles");
    const link = await api.cloudLinks.create("mbx_work", { file: new Blob(["big"]), filename: "video.mov" });
    expect(link).toMatchObject({ filename: "video.mov", provider: "onedrive", scope: "organization" });
    await expect(api.cloudLinks.create("mbx_family", { file: new Blob(["x"]) })).rejects.toMatchObject({ status: 403 });
  });
});
