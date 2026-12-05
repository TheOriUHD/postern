// @postern/core against the real Hub and the devmail test server.
//
// Drives the shared client data layer (Postern, SyncEngine, ThreadListCache, Outbox) as the
// apps do, with a memory persistence, and compares what the client shows with what the Hub
// itself lists. The FakeHub unit tests prove the logic; this proves it against real keyset
// cursors, real change feeds and a real WebSocket.
//
// Run: node --test --test-concurrency=1 tests/e2e/core.e2e.test.ts   (pnpm test:core-e2e)
// Needs Go (builds the Hub and devmail) and the repo's node_modules (esbuild bundles core).
// E2E_KEEP=1 keeps the work dir; E2E_VERBOSE=1 prints Hub logs at the end.

import { describe, test, before, after } from "node:test";
import assert from "node:assert/strict";
import { spawn, execFileSync, type ChildProcess } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { isDeepStrictEqual } from "node:util";
import { ROOT, freePort, waitFor, sleep, Client, Devmail } from "./harness.ts";
import type * as CoreModule from "../../packages/core/src/index.ts";
import type { ThreadSummary, ThreadListQuery } from "../../packages/protocol/src/index.ts";

type Core = typeof CoreModule;
type MailClient = CoreModule.MailClient;

const PASSWORD = "correct-horse-battery-staple";
const EMAIL = "pat@example.test";
/** Messages devmail seeds per account: enough for an inbox several pages deep. */
const PER_ACCOUNT = Number(process.env.E2E_PER_ACCOUNT ?? 2000);

let core: Core;
let work: string;
let hubUrl: string;
let devmailHttp: string;
let imapPort: number;
let smtpPort: number;
let hubPort: number;
let dataDir: string;
let hubBin: string;
let hub: ChildProcess | undefined;
let devmail: ChildProcess | undefined;
const hubLogs: string[] = [];
let admin: Client;
let dm: Devmail;
let token: string;
let mailboxId: string;
const clients: MailClient[] = [];

function spawnLogged(bin: string, args: string[], env: Record<string, string>, name: string, logs: string[]): ChildProcess {
  const child = spawn(bin, args, { env: { ...process.env, ...env }, stdio: ["ignore", "pipe", "pipe"] });
  const onData = (d: Buffer) => {
    for (const line of d.toString().split("\n")) if (line.trim()) logs.push(`[${name}] ${line}`);
    if (logs.length > 4000) logs.splice(0, logs.length - 4000);
  };
  child.stdout?.on("data", onData);
  child.stderr?.on("data", onData);
  return child;
}

async function startHub(): Promise<void> {
  hub = spawnLogged(hubBin, ["serve", "--data-dir", dataDir, "--listen", `127.0.0.1:${hubPort}`], { POSTERN_DEV: "1", POSTERN_LOG_LEVEL: "info", POSTERN_BACKUP_INTERVAL: "0" }, "hub", hubLogs);
  await waitFor("hub /api/v1/info", async () => (await fetch(`${hubUrl}/api/v1/info`)).ok, 30_000);
}

async function stopHub(): Promise<void> {
  const h = hub;
  if (!h || h.exitCode !== null) return;
  h.kill("SIGTERM");
  await new Promise((r) => h.once("exit", r));
}

/** A socket factory for Node's WebSocket that can be told to fail (to simulate a dead link). */
function sockets() {
  const open = new Set<WebSocket>();
  let blocked = false;
  const factory = (url: string) => {
    if (blocked) throw new Error("socket blocked by the test");
    const ws = new WebSocket(url);
    open.add(ws);
    ws.addEventListener("close", () => open.delete(ws));
    return ws as unknown as CoreModule.SocketLike;
  };
  return {
    factory,
    get count() {
      return open.size;
    },
    /** Drop every open socket the way a lost network does (no close handshake from us). */
    dropAll() {
      for (const ws of open) ws.close(4000, "test drop");
    },
    block(on: boolean) {
      blocked = on;
    },
  };
}

function newClient(opts: Partial<CoreModule.MailClientOptions> = {}): MailClient {
  const mc = new core.MailClient({
    baseUrl: hubUrl,
    client: "ios",
    auth: { kind: "bearer", token },
    persistence: new core.MemoryPersistence(),
    lifecycle: null,
    socketFactory: (url) => new WebSocket(url) as unknown as CoreModule.SocketLike,
    ...opts,
  });
  clients.push(mc);
  return mc;
}

/** The Hub's own listing of a view, all pages, in order. */
async function serverList(query: ThreadListQuery): Promise<ThreadSummary[]> {
  const out: ThreadSummary[] = [];
  let cursor: string | undefined;
  for (let i = 0; i < 100; i++) {
    const q = new URLSearchParams({ view: query.view, limit: "200" });
    if (query.q) q.set("q", query.q);
    if (query.mailbox) q.set("mailbox", query.mailbox);
    if (query.split) q.set("split", query.split);
    if (cursor) q.set("cursor", cursor);
    const page = await admin.get(`/api/v1/threads?${q}`);
    out.push(...page.threads);
    if (!page.nextCursor) break;
    cursor = page.nextCursor;
  }
  return out;
}

function dupes(ids: readonly string[]): string[] {
  const seen = new Set<string>();
  const d: string[] = [];
  for (const id of ids) {
    if (seen.has(id)) d.push(id);
    seen.add(id);
  }
  return d;
}

/** Page a list down to at least `rows` rows the way a scrolling list does (setViewport). */
async function scrollTo(mc: MailClient, q: ThreadListQuery, rows: number, step = 40): Promise<void> {
  let first = 0;
  for (let i = 0; i < 200; i++) {
    const s = mc.cache.getState(q);
    if (s.ids.length >= rows || (s.loaded && s.nextCursor === null)) return;
    first = Math.min(first + step, Math.max(0, s.ids.length - 10));
    mc.cache.setViewport(q, first, first + 20);
    await waitFor("page loaded", async () => !mc.cache.getState(q).loadingMore, 30_000, 20);
    if (mc.cache.getState(q).loadMoreError) throw mc.cache.getState(q).loadMoreError;
  }
}

/** Assert the client's loaded rows are exactly the server's first rows: same ids, same order. */
function assertPrefix(local: readonly string[], server: ThreadSummary[], label: string): void {
  assert.deepEqual(dupes(local), [], `${label}: no thread twice`);
  const want = server.slice(0, local.length).map((t) => t.id);
  if (local.length > server.length) assert.fail(`${label}: client shows ${local.length} rows, server has ${server.length}`);
  for (let i = 0; i < local.length; i++) {
    if (local[i] !== want[i]) {
      const missing = want.filter((id) => !local.includes(id));
      const extra = local.filter((id) => !want.includes(id));
      if (process.env.E2E_VERBOSE) {
        const key = new Map(server.map((t, j) => [t.id, `${j} ${t.sortKey}`]));
        for (let j = Math.max(0, i - 3); j < Math.min(local.length, i + 45); j++) console.log(j, local[j], key.get(local[j]!) ?? "not on server", "|", want[j], server[j]?.sortKey);
        console.log("extra rows on the server at", extra.map((id) => key.get(id)).slice(0, 50).join("; "));
      }
      assert.fail(`${label}: first difference at row ${i} (client ${local[i]}, server ${want[i]}); missing ${missing.length} [${missing.slice(0, 5)}], extra ${extra.length} [${extra.slice(0, 5)}]`);
    }
  }
}

describe("@postern/core against the real Hub", { concurrency: 1 }, () => {
  before(async () => {
    work = mkdtempSync(join(tmpdir(), "mc-core-e2e-"));
    // Bundle core (TypeScript with parameter properties, extensionless imports) for Node.
    const bundle = join(work, "core.mjs");
    execFileSync(join(ROOT, "node_modules/.bin/esbuild"), [join(ROOT, "packages/core/src/index.ts"), "--bundle", "--platform=node", "--format=esm", "--log-level=warning", `--outfile=${bundle}`], { stdio: "inherit" });
    core = (await import(pathToFileURL(bundle).href)) as Core;

    hubBin = join(work, "hub");
    const devmailBin = join(work, "devmail");
    execFileSync("go", ["build", "-o", hubBin, "./cmd/hub"], { cwd: join(ROOT, "hub"), stdio: "inherit" });
    execFileSync("go", ["build", "-o", devmailBin, "./cmd/devmail"], { cwd: join(ROOT, "hub"), stdio: "inherit" });
    let httpPort: number;
    [imapPort, smtpPort, httpPort, hubPort] = await Promise.all([freePort(), freePort(), freePort(), freePort()]);
    devmailHttp = `http://127.0.0.1:${httpPort}`;
    devmail = spawnLogged(devmailBin, ["--imap", `127.0.0.1:${imapPort}`, "--smtp", `127.0.0.1:${smtpPort}`, "--http", `127.0.0.1:${httpPort}`, "--per-account", String(PER_ACCOUNT)], {}, "devmail", hubLogs);
    await waitFor("devmail", async () => (await fetch(`${devmailHttp}/accounts`)).ok, 60_000);
    dataDir = join(work, "data");
    hubUrl = `http://127.0.0.1:${hubPort}`;
    await startHub();
    dm = new Devmail(devmailHttp);

    admin = new Client(hubUrl, "web");
    await admin.post("/api/v1/setup", { hubName: "Core E2E", name: "Pat Example", email: EMAIL, password: PASSWORD, client: "web", deviceName: "e2e admin" });
    const mb = await admin.post("/api/v1/mailboxes", {
      kind: "password",
      email: "you@work.test",
      displayName: "You",
      username: "you@work.test",
      password: "devpass",
      imap: { host: "127.0.0.1", port: imapPort, security: "none" },
      smtp: { host: "127.0.0.1", port: smtpPort, security: "none" },
    });
    mailboxId = mb.id;
    await waitFor(
      "mailbox backfilled",
      async () => {
        const { mailboxes } = await admin.get("/api/v1/mailboxes");
        const m = mailboxes.find((x: { id: string }) => x.id === mb.id);
        return m?.status === "live" && m.backfill.done;
      },
      300_000,
      500,
    );
    // A device token, as the phone app holds (desktop and web use a cookie).
    const auth = await new Client(hubUrl, "ios").post("/api/v1/auth/login", { email: EMAIL, password: PASSWORD, client: "ios", deviceName: "core e2e" });
    assert.ok(auth.token, "phone login hands out a bearer token");
    token = auth.token;
  });

  after(async () => {
    for (const mc of clients) mc.stop();
    if (process.env.E2E_VERBOSE) console.log(hubLogs.slice(-300).join("\n"));
    await stopHub().catch(() => undefined);
    devmail?.kill("SIGTERM");
    await sleep(300);
    if (!process.env.E2E_KEEP) rmSync(work, { recursive: true, force: true });
    else console.log("kept e2e work dir:", work);
  });

  const INBOX: ThreadListQuery = { view: "inbox" };
  let mc: MailClient;
  let net: ReturnType<typeof counting>;
  let socks: ReturnType<typeof sockets>;
  const violations: string[] = [];

  test("first sync: the inbox pages down while the Hub is still backfilling, then equals the Hub's own list", async () => {
    net = counting();
    socks = sockets();
    mc = newClient({ transport: net.transport, socketFactory: socks.factory });
    const unauthorized: unknown[] = [];
    mc.sync.events.on("unauthorized", () => unauthorized.push(1));
    await mc.start();
    // Every notification: never a thread twice (the invariant the UI relies on for keys).
    cleanups.push(watchList(mc, INBOX, violations));
    await waitFor("inbox loaded", async () => mc.cache.getState(INBOX).loaded);
    // Pages while the Hub is still adding older mail (the list may look complete for a while).
    const early = mc.cache.getState(INBOX).ids.length;
    await scrollTo(mc, INBOX, 600);
    const mid = mc.cache.getState(INBOX).ids.length;

    // The backfill ends with an invalidation; once the Hub is quiet the client must agree with it.
    await quiesce();
    await settle(mc, INBOX);
    await scrollTo(mc, INBOX, 600);
    await walk(mc, INBOX);
    const server = await serverList(INBOX);
    console.log(`first sync: ${early} rows at first paint, ${mid} while backfilling, ${mc.cache.getState(INBOX).ids.length} after; the Hub lists ${server.length}`);
    assert.ok(server.length >= 600, `the Hub lists ${server.length} inbox threads`);
    assertPrefix(mc.cache.getState(INBOX).ids, server, "after the first sync");
    assert.deepEqual(violations, []);
    assert.equal(unauthorized.length, 0);
    assert.equal(mc.sync.connection.get().live, true, "WebSocket is live");
  });

  test("deep in the list: new mail, a reply, own and remote archive / flag / snooze / spam, then refresh: same ids, same order, identities kept", async () => {
    const q = INBOX;
    const ids0 = [...mc.cache.getState(q).ids];
    assert.ok(ids0.length >= 500);
    mc.cache.setViewport(q, 460, 485, { autoLoadMore: false });
    const before = new Map(ids0.map((id) => [id, mc.store.get("thread", id)!]));
    const firstInView = ids0[460]!;

    // New mail, and a reply to a thread on screen (it moves to the top).
    const replyTo = ids0[470]!;
    const detail = await admin.get(`/api/v1/threads/${replyTo}`);
    const last = detail.messages[detail.messages.length - 1];
    const stamp = Date.now().toString(36);
    for (let i = 0; i < 3; i++) await dm.send({ from: `New ${i} <new${i}@example.net>`, to: ["you@work.test"], subject: `Fresh ${stamp} ${i}`, text: "Hello" });
    await dm.send({ from: "Replier <replier@example.net>", to: ["you@work.test"], subject: `Re: ${last.subject}`, text: "A reply", inReplyTo: last.messageIdHeader });

    // This device: archive two rows on screen and the rows on both sides of a page boundary
    // (row 449 ends the 9th page: its cursor anchors the next one), flag two, snooze one.
    const own = { archive: [ids0[475]!, ids0[476]!, ids0[449]!, ids0[450]!], flag: [ids0[478]!, ids0[479]!], snooze: ids0[481]! };
    const handles = [
      mc.commands.archive(own.archive),
      mc.commands.flag(own.flag),
      mc.commands.snooze([own.snooze], new Date(Date.now() + 2 * 86_400_000)),
    ];
    // Another device: archive a row at the top and one far below the viewport, mark one spam,
    // snooze one — the client hears about these through the change feed only.
    const remote = { archive: [ids0[10]!, ids0[300]!], spam: ids0[301]!, snooze: ids0[302]! };
    await adminCommand("thread.archive", { threadIds: remote.archive });
    await adminCommand("thread.spam", { threadIds: [remote.spam], spam: true });
    await adminCommand("thread.snooze", { threadIds: [remote.snooze], until: new Date(Date.now() + 86_400_000).toISOString() });

    // Optimistic at once: gone from the list before the server answered.
    for (const id of own.archive) assert.ok(!mc.cache.getState(q).ids.includes(id), "archived row left the list at once");
    const results = await Promise.all(handles.map((h) => h.done));
    for (const r of results) assert.ok(r.ok, `command accepted: ${JSON.stringify(r)}`);

    await waitFor("new mail at the Hub", async () => (await serverList(q)).some((t) => t.subject === `Fresh ${stamp} 2`), 60_000);
    await waitFor("reply threaded", async () => (await serverList(q))[0]?.id === replyTo || (await serverList(q)).slice(0, 5).some((t) => t.id === replyTo), 60_000);
    await quiesce();
    await settle(mc, q);
    await walk(mc, q);

    const server = await serverList(q);
    const local = mc.cache.getState(q).ids;
    assertPrefix(local, server, "after changes deep in the list");
    for (const id of [...own.archive, own.snooze, ...remote.archive, remote.spam, remote.snooze]) assert.ok(!local.includes(id), `${id} left the inbox`);
    for (const id of own.flag) assert.equal(mc.store.get("thread", id)?.flagged, true);
    assert.equal(local[0] === replyTo || local.slice(0, 5).includes(replyTo), true, "the replied thread moved to the top");
    // The rows on screen did not jump: the first visible row is where the server has it.
    assert.equal(local.indexOf(firstInView), server.findIndex((t) => t.id === firstInView));
    // Unchanged threads kept their objects (no re-render for rows that did not change).
    const byId = new Map(server.map((t) => [t.id, t]));
    let same = 0;
    let kept = 0;
    for (const [id, old] of before) {
      const now = byId.get(id);
      if (!now || !isDeepStrictEqual(stripUndefined(now), stripUndefined(old))) continue;
      same++;
      if (mc.store.get("thread", id) === old) kept++;
    }
    assert.ok(same > 400, `${same} threads unchanged on the server`);
    assert.equal(kept, same, "every unchanged thread kept its identity");
    assert.equal(mc.store.overlayThreadIds().size, 0, "no optimistic overlay left");
    assert.deepEqual(violations, []);
  });

  test("CommandBatchResult.cursor: the optimistic change stays until the store has reached it", async () => {
    const q = INBOX;
    const id = mc.cache.getState(q).ids[3]!;
    const r = await mc.api.commands([{ id: core.uuid(), type: "thread.flag", threadIds: [id], flagged: true }]);
    assert.equal(typeof r.cursor, "number", "the Hub returns the change-feed position after the batch");
    await waitFor("store reached the batch cursor", async () => mc.store.cursor >= r.cursor!, 20_000, 20);
    assert.equal(mc.store.get("thread", id)?.flagged, true);

    const h = mc.commands.flag([id], false);
    assert.equal(mc.store.get("thread", id)?.flagged, false, "optimistic");
    const res = await h.done;
    assert.ok(res.ok);
    await waitFor("overlay dropped", async () => !mc.store.hasOverlay(h.id), 20_000, 20);
    assert.equal(mc.store.get("thread", id)?.flagged, false, "no flicker back once the overlay is gone");
    assert.equal(mc.store.baseThread(id)?.flagged, false, "the server's own state arrived first");
  });

  test("the socket drops: the client reconnects by itself and catches up", async () => {
    const q = INBOX;
    await waitFor("live", async () => mc.sync.connection.get().live);
    socks.block(true);
    socks.dropAll();
    await waitFor("not live", async () => !mc.sync.connection.get().live, 10_000, 20);
    // Meanwhile on another device: archive the top row; and new mail arrives.
    const top = mc.cache.getState(q).ids[0]!;
    await adminCommand("thread.archive", { threadIds: [top] });
    const subject = `While away ${Date.now().toString(36)}`;
    await dm.send({ from: "Away <away@example.net>", to: ["you@work.test"], subject, text: "Hi" });
    await waitFor("mail at the Hub", async () => (await serverList(q)).some((t) => t.subject === subject), 60_000);
    socks.block(false);
    await waitFor("live again", async () => mc.sync.connection.get().live, 40_000, 50);
    await waitFor("caught up", async () => {
      const ids = mc.cache.getState(q).ids;
      return !ids.includes(top) && ids.slice(0, 5).some((id) => mc.store.get("thread", id)?.subject === subject);
    }, 20_000, 50);
    await settle(mc, q);
    assertPrefix(mc.cache.getState(q).ids, await serverList(q), "after reconnect");
    assert.deepEqual(violations, []);
  });

  test("checkMail and pull to refresh", async () => {
    assert.deepEqual(await mc.checkMail(), [mailboxId]);
    assert.deepEqual(await mc.checkMail(mailboxId), [mailboxId]);
    const r = await mc.refresh(INBOX);
    assert.equal(r.ok, true);
    assert.equal(r.timedOut, false);
    assert.deepEqual(r.checking, [mailboxId]);
  });

  test("newestBody: opening a thread is one request and the newest body is there at once", async () => {
    const id = mc.cache.getState(INBOX).ids[7]!;
    const mark = net.log.length;
    const d = await mc.loadThread(id);
    const newest = d.messages[d.messages.length - 1]!;
    assert.equal(d.newestBody?.messageId, newest.id, "the Hub sends the newest body with the detail");
    assert.ok(mc.peekBody(newest.id), "in the body cache without asking");
    const body = await mc.getBody(newest.id);
    assert.ok(body.html || body.text);
    assert.deepEqual(net.log.slice(mark).filter((u) => u.includes("/body")), [], "no separate body request");
    assert.ok(mc.store.threadMessages(id)?.length);
  });

  test("send with baseUpdatedAt: a newer save elsewhere answers 409 with that draft, nothing is sent", async () => {
    const identityId = (await admin.get("/api/v1/identities")).identities[0].id;
    const input = { identityId, to: [{ email: "friend@example.net" }], cc: [], bcc: [], subject: `Draft ${Date.now()}`, html: "<p>mine</p>", attachmentIds: [] };
    const d1 = await mc.api.drafts.create(input);
    // Another device saves a newer version.
    await sleep(1100);
    const d2 = await admin.put(`/api/v1/drafts/${d1.id}`, { ...input, html: "<p>theirs</p>", baseUpdatedAt: d1.updatedAt });
    assert.notEqual(d2.updatedAt, d1.updatedAt);
    const err = await mc.api.drafts.send(d1.id, { baseUpdatedAt: d1.updatedAt }).then(
      () => null,
      (e: unknown) => e,
    );
    assert.ok(err instanceof core.ApiError, "refused");
    assert.equal((err as CoreModule.ApiError).status, 409);
    assert.equal(core.conflictDraft(err)?.html.includes("theirs"), true, "the 409 carries the newer draft");
    assert.ok(core.userMessage(err).length > 0);
    assert.ok((await mc.api.drafts.list()).drafts.some((d) => d.id === d1.id), "still a draft");
    // With the version it now knows, the send goes out.
    const item = await mc.api.drafts.send(d1.id, { baseUpdatedAt: d2.updatedAt, undoSeconds: 0 });
    assert.ok(item.id);
    const info = await mc.api.info();
    if (core.canSendWithDraft(info)) {
      const d3 = await mc.api.drafts.create({ ...input, subject: `One request ${Date.now()}` });
      const sent = await mc.api.drafts.send(d3.id, { draft: { ...input, subject: d3.subject, html: "<p>final</p>", baseUpdatedAt: d3.updatedAt }, undoSeconds: 0 });
      assert.ok(sent.id);
    }
  });

  test("a deferred client: requests made before the address is known go out with the token once retargeted", async () => {
    const c = newClient({ deferred: true, baseUrl: "", auth: { kind: "bearer", token: null }, persistence: new core.MemoryPersistence() });
    const unauthorized: unknown[] = [];
    c.sync.events.on("unauthorized", () => unauthorized.push(1));
    c.api.events.on("unauthorized", () => unauthorized.push(2));
    void c.start();
    const off = c.cache.subscribe(INBOX, () => undefined);
    const counts = c.api.counts().catch((e: unknown) => e);
    await sleep(100);
    c.retarget({ baseUrl: hubUrl, token });
    await waitFor("deferred client loaded", async () => c.cache.getState(INBOX).loaded && c.cache.getState(INBOX).ids.length > 0, 20_000, 20);
    const answered = await counts;
    assert.ok(!(answered instanceof Error), `a request parked before retarget succeeds: ${String(answered)}`);
    assert.deepEqual(unauthorized, [], "no sign-out from a request that had no token yet");
    off();
    c.stop();
  });

  test("a cursor the Hub no longer accepts: paging recovers instead of failing forever", async () => {
    // A list restored from an earlier version whose cursors this Hub can't read.
    await quiesce();
    const server = await serverList(INBOX);
    assert.ok(server.length > 350);
    const own = counting();
    const c = newClient({ transport: own.transport });
    await c.start();
    const page = await c.api.threads.list({ view: "inbox", cursor: "not-a-cursor", limit: 10 }).then(
      () => null,
      (e: unknown) => e as CoreModule.ApiError,
    );
    assert.equal(page?.status, 400, "the Hub refuses a cursor it can't read");

    c.store.transaction(() => {
      for (const t of server.slice(0, 300)) c.store.upsert("thread", t);
    });
    c.cache.importPages([{ key: core.queryKey(INBOX), query: INBOX, ids: server.slice(0, 300).map((t) => t.id), nextCursor: "1:old-format", fetchedAt: Date.now() - 60_000, lastUsed: Date.now() }]);
    const off = c.cache.subscribe(INBOX, () => undefined);
    await waitFor("refreshed", async () => !c.cache.getState(INBOX).refreshing, 20_000, 20);
    const mark = own.log.length;
    c.cache.setViewport(INBOX, 280, 299);
    try {
      await waitFor("paged on", async () => {
        const s = c.cache.getState(INBOX);
        if (!s.refreshing && !s.loadingMore) c.cache.setViewport(INBOX, s.ids.length - 20, s.ids.length - 1);
        return s.ids.length > 300 && !s.refreshing && !s.loadingMore;
      }, 20_000, 50);
    } finally {
      if (process.env.E2E_VERBOSE) console.log(JSON.stringify({ ...c.cache.getState(INBOX), ids: c.cache.getState(INBOX).ids.length }), own.log.slice(mark));
    }
    assert.equal(c.cache.getState(INBOX).loadMoreError, undefined);
    assertPrefix(c.cache.getState(INBOX).ids, await serverList(INBOX), "after recovering from a bad cursor");
    off();
    c.stop();
  });

  test("search and folder views stay equal to the Hub's after changes", async () => {
    const archiveFolder = (await admin.get("/api/v1/folders")).folders.find((f: { role: string; mailboxId: string }) => f.role === "archive" && f.mailboxId === mailboxId);
    const folderQ: ThreadListQuery = { view: `folder:${archiveFolder.id}` };
    const word = (await serverList(INBOX))[20]!.subject.split(/\s+/).find((w) => /^[A-Za-z]{5,}$/.test(w)) ?? "invoice";
    const searchQ: ThreadListQuery = { view: "search", q: word };
    cleanups.push(watchList(mc, folderQ, violations), watchList(mc, searchQ, violations));
    await waitFor("views loaded", async () => mc.cache.getState(folderQ).loaded && mc.cache.getState(searchQ).loaded, 20_000);
    await scrollTo(mc, folderQ, 150);
    const target = mc.cache.getState(INBOX).ids.slice(30, 33);
    const h = mc.commands.archive(target);
    assert.ok((await h.done).ok);
    await quiesce();
    await settle(mc, folderQ);
    await settle(mc, searchQ);
    for (const id of target) assert.ok(mc.cache.getState(folderQ).ids.includes(id), "archived thread shows in the archive folder");
    assertPrefix(mc.cache.getState(folderQ).ids, await serverList(folderQ), "archive folder");
    assertPrefix(mc.cache.getState(searchQ).ids, await serverList(searchQ), `search "${word}"`);
    assert.deepEqual(violations, []);
  });

  test("pinned rows, a split inbox, and a refresh racing load more and the viewport", async () => {
    const splitQ: ThreadListQuery = { view: "inbox", split: "people" };
    cleanups.push(watchList(mc, splitQ, violations));
    await waitFor("split loaded", async () => mc.cache.getState(splitQ).loaded, 20_000);
    const ids = mc.cache.getState(INBOX).ids;
    const pin = [ids[200]!, ids[40]!];
    const h = mc.commands.pin(pin);
    // Pinned rows go first in the inbox at once (the Hub orders by pinned, then sort key).
    assert.deepEqual(new Set(mc.cache.getState(INBOX).ids.slice(0, 2)), new Set(pin));
    assert.ok((await h.done).ok);
    // While new mail arrives: a refresh, the next page and viewport reports all at once.
    await dm.send({ from: "Race <race@example.net>", to: ["you@work.test"], subject: `Race ${Date.now().toString(36)}`, text: "Hi" });
    const n = mc.cache.getState(INBOX).ids.length;
    mc.cache.setViewport(INBOX, n - 20, n - 1);
    await Promise.all([mc.cache.revalidate(INBOX), mc.cache.loadMore(INBOX), mc.cache.revalidate(splitQ)]);
    mc.cache.setViewport(INBOX, 0, 25);
    await quiesce();
    await settle(mc, INBOX);
    await settle(mc, splitQ);
    await walk(mc, INBOX);
    assertPrefix(mc.cache.getState(INBOX).ids, await serverList(INBOX), "inbox with pinned rows");
    assertPrefix(mc.cache.getState(splitQ).ids, await serverList(splitQ), "split inbox (people)");
    assert.deepEqual(new Set(mc.cache.getState(INBOX).ids.slice(0, 2)), new Set(pin));
    await adminCommand("thread.pin", { threadIds: pin, pinned: false });
    await settle(mc, INBOX);
    assertPrefix(mc.cache.getState(INBOX).ids, await serverList(INBOX), "after unpinning on another device");
    assert.deepEqual(violations, []);
  });

  test("restart from the saved cache: lists paint without the network, then catch up", async () => {
    await mc.persistNow();
    const saved = mc.persistence;
    const c = newClient({ persistence: saved, deferred: true });
    assert.equal(await c.restore(), true, "restored");
    const restored = c.cache.getState(INBOX);
    assert.ok(restored.loaded && restored.ids.length >= 50, `restored ${restored.ids.length} rows`);
    assertPrefix(restored.ids, await serverList(INBOX), "restored rows (nothing changed since)");
    const off = c.cache.subscribe(INBOX, () => undefined);
    c.retarget({ baseUrl: hubUrl, token });
    await c.start();
    await settle(c, INBOX);
    assertPrefix(c.cache.getState(INBOX).ids, await serverList(INBOX), "after start");
    off();
    c.stop();
  });

  test("the Hub goes away: errors read as sentences, status says why, and it comes back by itself", async () => {
    await stopHub();
    const err = await mc.api.counts().then(
      () => null,
      (e: unknown) => e,
    );
    assert.ok(err instanceof core.ApiError);
    assert.equal((err as CoreModule.ApiError).code, "network");
    assert.match(core.userMessage(err), /^[A-Z][^{}<>]*\.$/);
    assert.ok(!/fetch|ECONN|\d{3}/.test((err as Error).message), `message is a sentence: ${(err as Error).message}`);
    await mc.sync.pullOk();
    await waitFor("offline", async () => mc.sync.connection.get().status === "offline", 20_000, 50);
    assert.equal(mc.sync.connection.get().offlineReason, "unreachable");
    await startHub();
    await waitFor("online again", async () => mc.sync.connection.get().live, 60_000, 100);
    await settle(mc, INBOX);
    assertPrefix(mc.cache.getState(INBOX).ids, await serverList(INBOX), "after the Hub restarted");
    assert.deepEqual(violations, []);
  });

  const cleanups: Array<() => void> = [];
  after(() => {
    while (cleanups.length) cleanups.pop()!();
  });
});

// ─────────────────────────────── helpers that need the running Hub ──

/** A transport that records every URL (to count requests). */
function counting() {
  const log: string[] = [];
  const inner = core.fetchTransport();
  return {
    log,
    transport: ((req) => {
      log.push(`${req.method} ${req.url}`);
      return inner(req);
    }) as CoreModule.Transport,
  };
}

/** Record a violation whenever a list shows a thread twice. */
function watchList(mc: MailClient, q: ThreadListQuery, out: string[]): () => void {
  return mc.cache.subscribe(q, () => {
    const d = dupes(mc.cache.getState(q).ids);
    if (d.length) out.push(`${q.view}: ${d.length} duplicate rows (${d.slice(0, 3)})`);
  });
}

async function adminCommand(type: string, fields: Record<string, unknown>): Promise<void> {
  const r = await admin.post("/api/v1/commands", { commands: [{ id: core.uuid(), type, ...fields }] });
  assert.ok(r.results[0]?.ok, `${type}: ${JSON.stringify(r.results[0])}`);
}

/** Wait until the Hub's inbox stops changing (backfill, delivery and sorting done). */
async function quiesce(): Promise<void> {
  let prev = "";
  let stable = 0;
  const start = Date.now();
  while (Date.now() - start < 180_000) {
    const ids = (await serverList({ view: "inbox" })).map((t) => `${t.id}:${t.sortKey}`).join(",");
    const { mailboxes } = await admin.get("/api/v1/mailboxes");
    const busy = mailboxes.some((m: { backfill: { done: boolean } }) => !m.backfill.done);
    stable = ids === prev && !busy ? stable + 1 : 0;
    if (stable >= 3) return;
    prev = ids;
    await sleep(700);
  }
  throw new Error("the Hub did not settle");
}

/** Wait for the client to have everything: no pending command, changes pulled, list refreshed. */
async function settle(mc: MailClient, q: ThreadListQuery): Promise<void> {
  await waitFor("outbox drained", async () => mc.outbox.pendingCount.get() === 0 && mc.outbox.unsyncedCount === 0 && mc.store.overlayThreadIds().size === 0, 30_000, 50);
  assert.equal(await mc.sync.pullOk(), true, "changes pulled");
  await waitFor("list idle", async () => !mc.cache.getState(q).refreshing && !mc.cache.getState(q).loadingMore, 30_000, 20);
  await mc.cache.revalidate(q);
  await waitFor("list idle", async () => !mc.cache.getState(q).refreshing && !mc.cache.getState(q).loadingMore, 30_000, 20);
}

/** Scroll through every loaded row (no paging), letting the cache re-read what is stale. */
async function walk(mc: MailClient, q: ThreadListQuery): Promise<void> {
  for (let first = 0; first < mc.cache.getState(q).ids.length; first += 20) {
    mc.cache.setViewport(q, first, first + 25, { autoLoadMore: false });
    await sleep(170);
    await waitFor("viewport re-read", async () => !mc.cache.getState(q).refreshing, 30_000, 10);
  }
}

function stripUndefined<T extends object>(o: T): T {
  return JSON.parse(JSON.stringify(o)) as T;
}
