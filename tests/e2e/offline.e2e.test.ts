// End-to-end verification of OFFLINE-FIRST devices (docs/dev/DIRECT-MODE.md §11):
// with the Hub stopped, a device engine keeps working as a standalone mail client
// (send, undo, drafts, tags, settings, snooze, rules) and syncs everything once the
// Hub is back — to the Hub and on to a second device.
// Run: node --test --test-concurrency=1 tests/e2e/offline.e2e.test.ts  (takes ~4 min)

import { describe, test, before, after } from "node:test";
import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { startEnv, startEngine, Client, Devmail, waitFor, sleep, type Env, type EngineProc } from "./harness.ts";

const PASSWORD = "correct-horse-battery-staple";
let env: Env;
let dm: Devmail;
let hub: Client;
let A: EngineProc; // the device used while the Hub is down
let B: EngineProc; // a second device that must catch up afterwards
let a: Client;
let b: Client;
const S: Record<string, any> = {};

const ulid = () => (Date.now().toString(32) + randomUUID().replace(/-/g, "")).slice(0, 26).toLowerCase();
async function command(c: Client, type: string, fields: Record<string, unknown>) {
  const r = await c.post("/api/v1/commands", { commands: [{ id: randomUUID(), type, ...fields }] });
  assert.ok(r.results[0]?.ok, `command ${type}: ${JSON.stringify(r.results[0]?.error)}`);
}
const inbox = async (c: Client) => (await c.get("/api/v1/threads?view=inbox&limit=200")).threads as any[];
async function device(name: string) {
  const login = await new Client(env.hubUrl, "ios").post("/api/v1/auth/login", { email: "pat@example.test", password: PASSWORD, client: "ios", deviceName: name });
  const e = await startEngine(env, login.token, name);
  const c = new Client(e.url, "desktop");
  c.token = e.token;
  await waitFor(`${name} live`, async () => {
    const { mailboxes } = await c.get("/api/v1/mailboxes");
    return mailboxes.length > 0 && mailboxes.every((m: any) => m.status === "live" && m.backfill.done);
  }, 120_000, 500);
  return { e, c };
}

describe("Offline-first devices", { concurrency: 1 }, () => {
  before(async () => {
    env = await startEnv();
    dm = new Devmail(env.devmailHttp);
    hub = new Client(env.hubUrl, "ios");
    const auth = await hub.post("/api/v1/setup", { name: "Pat", email: "pat@example.test", password: PASSWORD, client: "ios", deviceName: "Setup" });
    hub.token = auth.token;
    for (const email of ["you@work.test", "you@personal.test"]) {
      await hub.post("/api/v1/mailboxes", {
        kind: "password", email, password: "devpass", displayName: "You",
        imap: { host: "127.0.0.1", port: env.imapPort, security: "none" },
        smtp: { host: "127.0.0.1", port: env.smtpPort, security: "none" },
      });
    }
    ({ e: A, c: a } = await device("device-a"));
    ({ e: B, c: b } = await device("device-b"));
  });

  after(async () => {
    if (process.env.E2E_VERBOSE) console.log([...(A?.logs ?? []), ...(env?.hubLogs ?? [])].slice(-200).join("\n"));
    await A?.stop().catch(() => undefined);
    await B?.stop().catch(() => undefined);
    await env?.stop();
  });

  test("the Hub goes away; the device notices", async () => {
    const ws = await a.ws();
    await ws.next((m) => m.type === "hello", "hello");
    await env.stopHub();
    S.hubDownAt = Date.now();
    await ws.next((m) => m.type === "engine.status" && m.hubOnline === false, "engine.status offline", 40_000);
    const info = await a.get("/api/v1/info");
    assert.equal(info.hubOnline, false);
    ws.close();
  });

  test("reading, receiving and mail actions keep working", async () => {
    const before = await inbox(a);
    assert.ok(before.length > 5);
    const subject = "Offline inbound " + randomUUID().slice(0, 6);
    await dm.send({ from: "alex@client.test", to: ["you@work.test"], subject, text: "hello" });
    const t = await waitFor("new mail on device", async () => (await inbox(a)).find((x) => x.subject === subject), 20_000, 300);
    await command(a, "thread.archive", { threadIds: [t.id] });
    await waitFor("archived at provider", async () => (await dm.messages("you@work.test", "Archive")).some((m: any) => m.subject === subject), 20_000, 300);
  });

  test("sending works without the Hub (straight from the device)", async () => {
    const { identities } = await a.get("/api/v1/identities");
    const idn = identities.find((i: any) => i.email === "you@work.test");
    const subject = "Sent while the Hub was down " + randomUUID().slice(0, 6);
    const draft = await a.post("/api/v1/drafts", { id: "drf_" + ulid(), identityId: idn.id, to: [{ email: "you@personal.test" }], cc: [], bcc: [], subject, html: "<p>Offline send works.</p>", attachmentIds: [] });
    assert.equal(draft.subject, subject);
    const ob = await a.post(`/api/v1/drafts/${draft.id}/send`, { undoSeconds: 0 });
    assert.equal(ob.owner, "device");
    await waitFor("delivered to recipient", async () => (await dm.messages("you@personal.test", "INBOX")).some((m: any) => m.subject === subject), 30_000, 300);
    await waitFor("copy in the sender's Sent folder", async () => (await dm.messages("you@work.test", "Sent")).some((m: any) => m.subject === subject), 30_000, 300);
    S.sentSubject = subject;
  });

  test("undo send works without the Hub", async () => {
    const { identities } = await a.get("/api/v1/identities");
    const idn = identities.find((i: any) => i.email === "you@work.test");
    const subject = "Undone " + randomUUID().slice(0, 6);
    const draft = await a.post("/api/v1/drafts", { id: "drf_" + ulid(), identityId: idn.id, to: [{ email: "you@personal.test" }], cc: [], bcc: [], subject, html: "<p>x</p>", attachmentIds: [] });
    const ob = await a.post(`/api/v1/drafts/${draft.id}/send`, { undoSeconds: 20 });
    const back = await a.post(`/api/v1/outbox/${ob.id}/cancel`);
    assert.equal(back.id, draft.id, "draft comes back");
    await sleep(3000);
    assert.ok(!(await dm.messages("you@personal.test", "INBOX")).some((m: any) => m.subject === subject), "nothing was sent");
  });

  test("tags, settings, snooze and a scheduled send are saved locally and queued", async () => {
    const tag = await a.post("/api/v1/tags", { id: "tag_" + ulid(), name: "Made offline", color: "#22aa66" });
    S.tag = tag;
    assert.ok((await a.get("/api/v1/tags")).tags.some((t: any) => t.id === tag.id), "tag visible on the device");
    const s = await a.patch("/api/v1/settings", { account: { theme: "dark" } });
    assert.equal(s.account.theme, "dark");
    const t = (await inbox(a))[0];
    S.snoozed = t;
    await command(a, "thread.snooze", { threadIds: [t.id], until: new Date(Date.now() + 3600_000).toISOString() });
    assert.ok(!(await inbox(a)).some((x) => x.id === t.id), "snoozed thread hidden on the device");

    const { identities } = await a.get("/api/v1/identities");
    const idn = identities.find((i: any) => i.email === "you@work.test");
    S.laterSubject = "Scheduled offline " + randomUUID().slice(0, 6);
    const d = await a.post("/api/v1/drafts", { id: "drf_" + ulid(), identityId: idn.id, to: [{ email: "you@personal.test" }], cc: [], bcc: [], subject: S.laterSubject, html: "<p>later</p>", attachmentIds: [] });
    const ob = await a.post(`/api/v1/drafts/${d.id}/send`, { sendAt: new Date(Date.now() + 150_000).toISOString(), undoSeconds: 0 });
    assert.equal(ob.owner, "device", "device owns it while the Hub is away");
    S.laterOutbox = ob;

    S.rule = await a.post("/api/v1/rules", { id: "rul_" + ulid(), name: "Offline rule", enabled: true, query: "subject:offrule", mailboxIds: [], actions: { archive: true }, stopProcessing: false });
    const info = await a.get("/api/v1/info");
    assert.ok(info.pendingChanges >= 5, `pending changes counted (${info.pendingChanges})`);
  });

  test("after 2 minutes without the Hub, the device runs rules itself", async () => {
    const wait = S.hubDownAt + 125_000 - Date.now();
    if (wait > 0) await sleep(wait);
    const subject = "offrule " + randomUUID().slice(0, 6);
    await dm.send({ from: "billing@vendor.test", to: ["you@work.test"], subject, text: "rule me" });
    await waitFor("rule archived it", async () => (await dm.messages("you@work.test", "Archive")).some((m: any) => m.subject === subject), 30_000, 500);
  });

  test("the Hub comes back: queued changes replay and reach the other device", async () => {
    await env.startHub();
    await waitFor("device back online and queue drained", async () => {
      const info = await a.get("/api/v1/info");
      return info.hubOnline && info.pendingChanges === 0;
    }, 60_000, 500);
    assert.ok((await hub.get("/api/v1/tags")).tags.some((t: any) => t.id === S.tag.id), "tag reached the Hub with its client id");
    assert.equal((await hub.get("/api/v1/settings")).account.theme, "dark", "setting reached the Hub");
    assert.ok((await hub.get("/api/v1/rules")).rules.some((r: any) => r.id === S.rule.id), "rule reached the Hub");
    const { marks } = await hub.get("/api/v1/marks");
    assert.ok(marks.some((m: any) => m.snoozedUntil), "snooze reached the Hub");

    await waitFor("device B got the tag and the setting", async () => {
      const tags = (await b.get("/api/v1/tags")).tags;
      const settings = await b.get("/api/v1/settings");
      return tags.some((t: any) => t.id === S.tag.id) && settings.account.theme === "dark";
    }, 30_000, 500);
    const sub = S.snoozed.subject;
    await waitFor("device B hides the snoozed thread too", async () => !(await inbox(b)).some((x) => x.subject === sub), 30_000, 500);
  });

  test("the scheduled send was handed to the Hub and goes out on time", async () => {
    await waitFor("handed over", async () => {
      const { items } = await hub.get("/api/v1/outbox");
      return items.find((x: any) => x.subject === S.laterSubject && x.owner === "hub");
    }, 30_000, 500);
    await waitFor("delivered once", async () => {
      const msgs = await dm.messages("you@personal.test", "INBOX");
      return msgs.filter((m: any) => m.subject === S.laterSubject).length === 1;
    }, 180_000, 1000);
    await sleep(5000);
    const msgs = await dm.messages("you@personal.test", "INBOX");
    assert.equal(msgs.filter((m: any) => m.subject === S.laterSubject).length, 1, "sent exactly once");
  });

  test("the message sent while offline was not sent again", async () => {
    const msgs = await dm.messages("you@personal.test", "INBOX");
    assert.equal(msgs.filter((m: any) => m.subject === S.sentSubject).length, 1);
  });
});
