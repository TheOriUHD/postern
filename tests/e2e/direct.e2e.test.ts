// End-to-end verification of DIRECT MODE (docs/dev/DIRECT-MODE.md §10):
// the Hub runs in watch mode (no web sessions are used), a device engine
// (`hub engine`, as the desktop app runs it) gets credentials from the Hub vault
// and syncs mail directly from the devmail server.
// Run: node --test --test-concurrency=1 tests/e2e/direct.e2e.test.ts

import { describe, test, before, after } from "node:test";
import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { existsSync, readdirSync } from "node:fs";
import { startEnv, startEngine, Client, Devmail, waitFor, sleep, type Env, type EngineProc } from "./harness.ts";

const PASSWORD = "correct-horse-battery-staple";
let env: Env;
let dm: Devmail;
let hub: Client; // native (bearer) session on the Hub — no browser activity → watch mode
let engine: EngineProc;
let eng: Client; // the UI's view: talks only to the local engine
const S: Record<string, any> = {};

const cmd = (type: string, fields: Record<string, unknown>) => ({ id: randomUUID(), type, ...fields });
async function command(c: Client, type: string, fields: Record<string, unknown>) {
  const r = await c.post("/api/v1/commands", { commands: [cmd(type, fields)] });
  assert.ok(r.results[0]?.ok, `command ${type} failed: ${JSON.stringify(r.results[0]?.error)}`);
  return r.results[0];
}
const inbox = async (c: Client) => (await c.get("/api/v1/threads?view=inbox&limit=200")).threads as any[];

describe("Direct mode end-to-end", { concurrency: 1 }, () => {
  before(async () => {
    env = await startEnv();
    dm = new Devmail(env.devmailHttp);
    hub = new Client(env.hubUrl, "ios");
  });

  after(async () => {
    if (process.env.E2E_VERBOSE) {
      console.log(env?.hubLogs.slice(-150).join("\n"));
      console.log(engine?.logs.slice(-150).join("\n"));
    }
    await engine?.stop().catch(() => undefined);
    await env?.stop();
  });

  test("set up the Hub from a native client and connect a mailbox (Hub verifies it)", async () => {
    const auth = await hub.post("/api/v1/setup", { hubName: "Direct Hub", name: "Pat", email: "pat@example.test", password: PASSWORD, client: "ios", deviceName: "Setup phone" });
    assert.ok(auth.token, "native setup returns a bearer token");
    hub.token = auth.token;
    const mb = await hub.post("/api/v1/mailboxes", {
      kind: "password", email: "you@work.test", displayName: "You", username: "you@work.test", password: "devpass",
      imap: { host: "127.0.0.1", port: env.imapPort, security: "none" },
      smtp: { host: "127.0.0.1", port: env.smtpPort, security: "none" },
    });
    S.mailbox = mb;
    const s = await hub.get("/api/v1/settings");
    assert.equal(s.account.hubMailCopy, "auto");
  });

  test("vault: native devices get credentials, and the access is logged", async () => {
    const v = await hub.get("/api/v1/vault/mailboxes");
    const entry = v.mailboxes.find((m: any) => m.mailboxId === S.mailbox.id);
    assert.equal(entry.password, "devpass");
    assert.equal(entry.imap.port, env.imapPort);
    const ev = await hub.get("/api/v1/account/security-events?limit=20");
    assert.ok(ev.events.some((e: any) => e.kind === "vault_access"), "vault access is logged");
  });

  test("the device engine starts, reports engine mode and syncs mail directly", async () => {
    // A dedicated device session for the engine (like the desktop app's app-login).
    const c = new Client(env.hubUrl, "desktop");
    const a = await c.post("/api/v1/auth/login", { email: "pat@example.test", password: PASSWORD, client: "ios", deviceName: "Engine laptop" });
    S.engineDeviceId = a.device.id;
    engine = await startEngine(env, a.token);
    eng = new Client(engine.url, "desktop");
    eng.token = engine.token;

    const info = await eng.get("/api/v1/info");
    assert.equal(info.mode, "engine");
    assert.equal(info.hubUrl, env.hubUrl);

    await waitFor("engine mailbox live", async () => {
      const { mailboxes } = await eng.get("/api/v1/mailboxes");
      const m = mailboxes.find((x: any) => x.id === S.mailbox.id);
      return m?.status === "live" && m.backfill.done;
    }, 120_000, 500);
    const t = await inbox(eng);
    assert.ok(t.length >= 10, `engine inbox has mail (${t.length})`);
    const { folders } = await eng.get("/api/v1/folders");
    const roles = new Set(folders.filter((f: any) => f.mailboxId === S.mailbox.id).map((f: any) => f.role));
    for (const r of ["inbox", "sent", "archive", "trash"]) assert.ok(roles.has(r), `engine sees folder role ${r}`);
    // Bodies come from the engine's own copy.
    const d = await eng.get(`/api/v1/threads/${t[0].id}`);
    const body = await eng.get(`/api/v1/messages/${d.messages[0].id}/body`);
    assert.ok(body.html || body.text);
  });

  test("the Hub only watches: inbox metadata, no full copy", async () => {
    const all = await hub.get("/api/v1/threads?view=all&limit=200");
    const engineAll = await eng.get("/api/v1/threads?view=all&limit=200");
    assert.ok(engineAll.threads.length > all.threads.length, `engine (${engineAll.threads.length}) holds more than the Hub (${all.threads.length})`);
    for (const t of all.threads) assert.ok(t.inInbox, "Hub keeps only inbox threads in watch mode");
  });

  test("new mail: the Hub notifies within 3 s and the engine shows it on its own", async () => {
    const ws = await hub.ws();
    await ws.next((m) => m.type === "hello", "hello");
    const subject = "Instant " + randomUUID().slice(0, 8);
    const t0 = Date.now();
    await dm.send({ from: "Alex Rivera <alex@client.test>", to: ["you@work.test"], subject, text: "Ping" });
    const n = await ws.next((m) => m.type === "notification" && JSON.stringify(m.notification).includes(subject), "notification", 15_000);
    const latency = Date.now() - t0;
    assert.ok(latency < 3000, `notification latency ${latency} ms`);
    assert.ok(n.notification.messageIdHeader, "notification carries messageIdHeader");
    const t = await waitFor("engine sees new mail", async () => (await inbox(eng)).find((x) => x.subject === subject), 15_000, 250);
    const lk = await eng.get(`/api/v1/threads/lookup?messageIdHeader=${encodeURIComponent(n.notification.messageIdHeader)}`);
    assert.equal(lk.threadId, t.id, "notification resolves to the engine's local thread");
    S.live = t;
    ws.close();
  });

  test("marks: snooze set on the device is stored on the Hub and woken by the Hub", async () => {
    const until = new Date(Date.now() + 4000).toISOString();
    await command(eng, "thread.snooze", { threadIds: [S.live.id], until });
    assert.ok(!(await inbox(eng)).some((x) => x.id === S.live.id), "hidden on the device");
    const { marks } = await hub.get("/api/v1/marks");
    assert.ok(marks.some((m: any) => m.snoozedUntil), "mark stored on the Hub");
    await waitFor("Hub wakes the snooze, device shows it again", async () => {
      const th = (await inbox(eng)).find((x) => x.id === S.live.id);
      return th && !th.snoozedUntil ? th : undefined;
    }, 30_000, 500);
  });

  test("control plane through the engine: tags, settings and rules (run once, by the Hub)", async () => {
    const before = await eng.get("/api/v1/sync/bootstrap");
    const tag = await eng.post("/api/v1/tags", { name: "Invoices", color: "#cc8800" }); // proxied to the Hub
    await eng.patch("/api/v1/settings", { account: { theme: "dark" } });
    await waitFor("tag + settings reach the engine feed", async () => {
      const ch = await eng.get(`/api/v1/sync/changes?cursor=${before.cursor}`);
      return ch.changes.some((c: any) => c.entity === "tag" && c.id === tag.id) && ch.changes.some((c: any) => c.entity === "settings" && c.data?.theme === "dark");
    }, 15_000, 300);
    const hubTags = await hub.get("/api/v1/tags");
    assert.ok(hubTags.tags.some((t: any) => t.id === tag.id), "tag lives on the Hub");

    await eng.post("/api/v1/rules", { name: "Invoices", enabled: true, query: "subject:invoice", mailboxIds: [], actions: { archive: true }, stopProcessing: false });
    const subject = "Invoice #" + Math.floor(Math.random() * 1e6);
    await dm.send({ from: "billing@vendor.test", to: ["you@work.test"], subject, text: "Attached." });
    await waitFor("rule archived it at the provider", async () => {
      const archive = await dm.messages("you@work.test", "Archive");
      return archive.filter((m: any) => m.subject === subject).length === 1;
    }, 30_000, 500);
    await sleep(2000);
    const archive = await dm.messages("you@work.test", "Archive");
    assert.equal(archive.filter((m: any) => m.subject === subject).length, 1, "exactly one copy: the rule ran once");
    await waitFor("engine reflects it", async () => {
      const p = await eng.get("/api/v1/threads?view=search&q=" + encodeURIComponent(`subject:"${subject}"`));
      return p.threads[0] && !p.threads[0].inInbox;
    }, 30_000, 500);
  });

  test("mail actions on the device go straight to the provider", async () => {
    const t = (await inbox(eng)).find((x) => x.unreadCount > 0) ?? (await inbox(eng))[0];
    const d = await eng.get(`/api/v1/threads/${t.id}`);
    await command(eng, "thread.archive", { threadIds: [t.id] });
    await waitFor("archive reached IMAP", async () => (await dm.messages("you@work.test", "Archive")).some((m: any) => m.subject === d.messages[0].subject), 30_000, 500);
  });

  test("the engine keeps working while the Hub is down", async () => {
    // Stop only the Hub; the engine still syncs from devmail with cached credentials.
    await env.restartHub(); // brief outage is enough to exercise reconnects
    const subject = "Offline-hub " + randomUUID().slice(0, 6);
    await dm.send({ from: "sam@team.test", to: ["you@work.test"], subject, text: "hi" });
    await waitFor("engine got it", async () => (await inbox(eng)).some((x) => x.subject === subject), 20_000, 300);
  });

  test("revoking the device signs the engine out and wipes its data", async () => {
    await hub.del(`/api/v1/devices/${S.engineDeviceId}`);
    const code = await Promise.race([engine.exitCode, sleep(20_000).then(() => "timeout")]);
    assert.equal(code, 3, "engine exits with code 3 after sign-out");
    assert.ok(engine.stdout.some((l) => l.includes('"signedOut"')), "engine printed signedOut");
    // engine.lock (a pid file) is kept on purpose by wipeDir; anything else must be gone.
    const left = (existsSync(engine.dataDir) ? readdirSync(engine.dataDir) : []).filter(
      (f) => f !== "engine.lock",
    );
    assert.equal(left.length, 0, `engine data wiped (left: ${left.join(",")})`);
  });

  // Last, because a browser session counts as web use and switches the Hub to full mode.
  test("vault refuses browser sessions; web use switches the Hub to full mode", async () => {
    const web = new Client(env.hubUrl, "web");
    await web.post("/api/v1/auth/login", { email: "pat@example.test", password: PASSWORD, client: "web" });
    await web.expectError("GET", "/api/v1/vault/mailboxes", undefined, 403);
    await waitFor("Hub backfills a full copy for the web app", async () => {
      const all = await web.get("/api/v1/threads?view=all&limit=200");
      return all.threads.some((t: any) => !t.inInbox);
    }, 120_000, 1000);
  });
});
