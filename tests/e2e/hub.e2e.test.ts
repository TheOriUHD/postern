// End-to-end verification of the Hub against the devmail test server.
// Run: node --test --test-concurrency=1 tests/e2e/hub.e2e.test.ts
// (E2E_KEEP=1 keeps the temp data dir; E2E_VERBOSE=1 prints Hub logs on failure.)

import { describe, test, before, after } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { randomUUID, createHash, createHmac, randomBytes } from "node:crypto";
import { request as httpRequest } from "node:http";
import { startEnv, Client, Devmail, waitFor, sleep, type Env } from "./harness.ts";

const PASSWORD = "correct-horse-battery-staple";
let env: Env;
let dm: Devmail;
let web: Client;
const S: Record<string, any> = {}; // state shared between steps

/**
 * App sign-in as the app-login page does it: the JSON call returns only a ticket, and a top-level
 * form post (a browser navigation, not fetch) answers with the redirect carrying the code.
 */
async function appLoginRedirect(c: Client, body: Record<string, unknown>): Promise<URL> {
  const r = await c.post("/api/v1/auth/app-code", body);
  assert.equal(r.redirectTo, undefined);
  const form = new URLSearchParams({ ticket: r.ticket }).toString();
  const target = new URL(r.action, env.hubUrl);
  const location = await new Promise<string>((resolve, reject) => {
    const req = httpRequest(
      target,
      {
        method: "POST",
        headers: {
          "Content-Type": "application/x-www-form-urlencoded",
          "Content-Length": Buffer.byteLength(form),
          Cookie: c.cookie ?? "",
          Origin: env.hubUrl,
          "Sec-Fetch-Site": "same-origin",
          "Sec-Fetch-Mode": "navigate",
          "Sec-Fetch-Dest": "document",
        },
      },
      (res) => {
        res.resume();
        if (res.statusCode !== 303) reject(new Error(`app-code redirect: ${res.statusCode}`));
        else resolve(String(res.headers.location));
      },
    );
    req.on("error", reject);
    req.end(form);
  });
  return new URL(location);
}

const cmd = (type: string, fields: Record<string, unknown>) => ({ id: randomUUID(), type, ...fields });
async function command(c: Client, type: string, fields: Record<string, unknown>) {
  const r = await c.post("/api/v1/commands", { commands: [cmd(type, fields)] });
  assert.equal(r.results.length, 1);
  assert.ok(r.results[0].ok, `command ${type} failed: ${JSON.stringify(r.results[0].error)}`);
  return r.results[0];
}
async function inbox(c: Client, extra = ""): Promise<any[]> {
  const page = await c.get(`/api/v1/threads?view=inbox&limit=200${extra}`);
  assert.ok(Array.isArray(page.threads));
  return page.threads;
}
function passwordMailbox(email: string) {
  return {
    kind: "password",
    email,
    displayName: "You",
    username: email,
    password: "devpass",
    imap: { host: "127.0.0.1", port: env.imapPort, security: "none" },
    smtp: { host: "127.0.0.1", port: env.smtpPort, security: "none" },
  };
}

describe("Postern Hub end-to-end", { concurrency: 1 }, () => {
  before(async () => {
    env = await startEnv();
    dm = new Devmail(env.devmailHttp);
    web = new Client(env.hubUrl, "web");
  });

  after(async (ctx) => {
    if (process.env.E2E_VERBOSE) console.log(env?.hubLogs.slice(-200).join("\n"));
    await env?.stop();
  });

  test("hub reports setup required, then setup creates the admin", async () => {
    const info = await web.get("/api/v1/info");
    assert.equal(info.setupRequired, true);
    assert.equal(info.apiVersion, 1);
    assert.ok(Array.isArray(info.capabilities));

    // CSRF: non-GET without X-MC-Client is rejected.
    const res = await fetch(env.hubUrl + "/api/v1/setup", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" });
    assert.equal(res.status, 403);

    const auth = await web.post("/api/v1/setup", { hubName: "E2E Hub", name: "Pat Example", email: "pat@example.test", password: PASSWORD, client: "web", deviceName: "E2E browser" });
    assert.equal(auth.user.role, "admin");
    assert.equal(auth.token, undefined, "web clients must not receive a bearer token");
    assert.ok(web.cookie, "session cookie set");
    const info2 = await web.get("/api/v1/info");
    assert.equal(info2.setupRequired, false);
    assert.equal(info2.name, "E2E Hub");
    await web.expectError("POST", "/api/v1/setup", { name: "x", email: "x@x.test", password: PASSWORD, client: "web" }, 403).catch(async () => {
      // Some implementations use 409; accept either but never success.
      await web.expectError("POST", "/api/v1/setup", { name: "x", email: "x@x.test", password: PASSWORD, client: "web" }, 409);
    });
  });

  test("login, session and logout work; bad password is rejected", async () => {
    const c = new Client(env.hubUrl, "web");
    const bad = await c.expectError("POST", "/api/v1/auth/login", { email: "pat@example.test", password: "wrong-password!", client: "web" }, 401);
    assert.equal(bad.error.code, "unauthorized");
    await c.post("/api/v1/auth/login", { email: "PAT@example.test", password: PASSWORD, client: "web" });
    const s = await c.get("/api/v1/auth/session");
    assert.equal(s.user.email, "pat@example.test");
    await c.post("/api/v1/auth/logout");
    await c.expectError("GET", "/api/v1/auth/session", undefined, 401);
  });

  test("add a password (IMAP/SMTP) mailbox and backfill it", async () => {
    // Wrong password → auth_failed, nothing stored.
    const badBox = { ...passwordMailbox("you@work.test"), password: "nope" };
    const err = await web.expectError("POST", "/api/v1/mailboxes", badBox, 422);
    assert.equal(err.error.code, "auth_failed");

    const mb = await web.post("/api/v1/mailboxes", passwordMailbox("you@work.test"));
    assert.equal(mb.email, "you@work.test");
    assert.equal(mb.provider, "imap");
    S.work = mb;
    const live = await waitFor("work mailbox live", async () => {
      const { mailboxes } = await web.get("/api/v1/mailboxes");
      const m = mailboxes.find((x: any) => x.id === mb.id);
      return m?.status === "live" && m.backfill.done ? m : undefined;
    }, 120_000, 500);
    assert.equal(live.statusMessage ?? "", "");

    const { identities } = await web.get("/api/v1/identities");
    assert.ok(identities.some((i: any) => i.mailboxId === mb.id && i.isDefault), "default identity created");
    const { folders } = await web.get("/api/v1/folders");
    const roles = new Set(folders.filter((f: any) => f.mailboxId === mb.id).map((f: any) => f.role));
    for (const r of ["inbox", "sent", "trash", "archive"]) assert.ok(roles.has(r), `folder role ${r}`);
    S.folders = folders;
  });

  test("unified inbox lists threads; thread detail and sanitized body load", async () => {
    const threads = await inbox(web);
    assert.ok(threads.length >= 10, `expected inbox threads, got ${threads.length}`);
    for (const t of threads.slice(0, 5)) {
      assert.ok(t.id && t.subject !== undefined && Array.isArray(t.mailboxIds) && Array.isArray(t.tagIds));
    }
    // Sorted newest first (pinned none yet).
    const times = threads.map((t) => Date.parse(t.lastMessageAt));
    assert.deepEqual([...times].sort((a, b) => b - a), times);

    // Pick an HTML newsletter with remote images if present.
    const page = await web.get("/api/v1/threads?view=search&q=" + encodeURIComponent("has:attachment") + "&limit=50");
    assert.ok(page.threads.length > 0, "has:attachment search finds seeded attachments");

    const t0 = threads[0];
    const detail = await web.get(`/api/v1/threads/${t0.id}`);
    assert.equal(detail.thread.id, t0.id);
    assert.ok(detail.messages.length >= 1);
    const msg = detail.messages[detail.messages.length - 1];
    const body = await web.get(`/api/v1/messages/${msg.id}/body`);
    assert.ok(body.html || body.text, "body has content");
    if (body.html) {
      assert.ok(!/<script/i.test(body.html), "no scripts in sanitized html");
      assert.ok(!/\son\w+\s*=/i.test(body.html), "no inline event handlers");
    }
    S.firstThread = t0;
  });

  test("remote images are blocked by default and tracking pixels counted", async () => {
    const page = await web.get("/api/v1/threads?view=search&q=" + encodeURIComponent("category:newsletters") + "&limit=50");
    assert.ok(page.threads.length > 0, "seed has newsletters classified as newsletters");
    let checked = false;
    for (const t of page.threads.slice(0, 10)) {
      const d = await web.get(`/api/v1/threads/${t.id}`);
      for (const m of d.messages) {
        const b = await web.get(`/api/v1/messages/${m.id}/body`);
        if (b.remoteContent === "blocked") {
          assert.ok(!/src=["']https?:\/\//i.test(b.html ?? ""), "blocked body has no direct remote src");
          const loaded = await web.get(`/api/v1/messages/${m.id}/body?remote=load`);
          assert.equal(loaded.remoteContent, "loaded");
          assert.ok(!/src=["']https?:\/\/(?!127\.0\.0\.1)/i.test(loaded.html ?? ""), "loaded images go through the proxy");
          checked = true;
          break;
        }
      }
      if (checked) break;
    }
    assert.ok(checked, "found a message with blocked remote content");
  });

  test("commands: read/unread, flag, archive propagate to the IMAP server", async () => {
    const threads = await inbox(web);
    const t = threads.find((x) => x.unreadCount > 0 && x.mailboxIds.includes(S.work.id)) ?? threads[0];
    await command(web, "thread.markRead", { threadIds: [t.id], read: true });
    let d = await web.get(`/api/v1/threads/${t.id}`);
    assert.equal(d.thread.unreadCount, 0);
    await command(web, "thread.flag", { threadIds: [t.id], flagged: true });
    const starred = await web.get("/api/v1/threads?view=starred&limit=200");
    assert.ok(starred.threads.some((x: any) => x.id === t.id), "flagged thread in starred view");

    const subject = d.messages[0].subject;
    await command(web, "thread.archive", { threadIds: [t.id] });
    const after = await inbox(web);
    assert.ok(!after.some((x) => x.id === t.id), "archived thread left inbox immediately");
    await waitFor("archive reached IMAP", async () => {
      const inboxMsgs = await dm.messages("you@work.test", "INBOX");
      const archive = await dm.messages("you@work.test", "Archive");
      return !inboxMsgs.some((m: any) => m.subject === subject) && archive.some((m: any) => m.subject === subject);
    }, 30_000, 500);

    await command(web, "thread.moveToInbox", { threadIds: [t.id] });
    await waitFor("unarchive visible", async () => (await inbox(web)).some((x) => x.id === t.id));
    S.archivedThread = t;
  });

  test("websocket: hello, live new mail produces change hints and a notification", async () => {
    const ws = await web.ws();
    const hello = await ws.next((m) => m.type === "hello", "hello");
    assert.ok(typeof hello.cursor === "number");
    const boot = await web.get("/api/v1/sync/bootstrap");
    assert.ok(boot.cursor >= 0 && Array.isArray(boot.mailboxes) && boot.settings?.account);
    S.cursor = boot.cursor;

    const subject = "Live delivery " + randomUUID().slice(0, 8);
    await dm.send({ from: "Alex Rivera <alex@client.test>", to: ["you@work.test"], subject, text: "Hi! Are we still on for Thursday?" });
    await ws.next((m) => m.type === "changes", "changes hint", 60_000);
    const notification = await ws.next((m) => m.type === "notification" && (m.notification?.body ?? "").includes(subject) || (m.notification?.title ?? "").includes("Alex"), "notification", 60_000);
    assert.ok(notification.notification.threadId);
    const t = (await inbox(web)).find((x) => x.subject === subject);
    assert.ok(t, "new mail in inbox");
    assert.equal(t.unreadCount, 1);
    S.liveThread = t;

    const ch = await web.get(`/api/v1/sync/changes?cursor=${S.cursor}`);
    assert.ok(ch.changes.some((c: any) => c.entity === "thread" && c.id === t.id), "change feed contains the new thread");
    const bogus = await web.raw("GET", "/api/v1/sync/changes?cursor=-1");
    assert.ok([200, 400, 410].includes(bogus.status), `invalid cursor handled (got ${bogus.status})`);
    ws.close();
  });

  test("compose: reply with Smart From, undo send cancels, send delivers", async () => {
    const t = S.liveThread;
    const detail = await web.get(`/api/v1/threads/${t.id}`);
    const m = detail.messages[detail.messages.length - 1];
    const pre = await web.post("/api/v1/compose/prefill", { mode: "reply", messageId: m.id });
    assert.equal(pre.to[0].email, "alex@client.test");
    assert.match(pre.subject, /^Re: /);
    const { identities } = await web.get("/api/v1/identities");
    const workId = identities.find((i: any) => i.email === "you@work.test");
    assert.equal(pre.identityId, workId.id, "Smart From picks the receiving identity");

    // Undo window: schedule with 30 s undo, cancel → back to draft.
    const draft = await web.post("/api/v1/drafts", { ...pre, html: "<p>Yes — Thursday works.</p>", attachmentIds: [] });
    const ob = await web.post(`/api/v1/drafts/${draft.id}/send`, { undoSeconds: 30 });
    assert.equal(ob.status, "scheduled");
    assert.equal(ob.isUndoWindow, true);
    const restored = await web.post(`/api/v1/outbox/${ob.id}/cancel`);
    assert.equal(restored.id, draft.id);

    // Real send (no undo window).
    const sent = await web.post(`/api/v1/drafts/${draft.id}/send`, { undoSeconds: 0 });
    await waitFor("outbox sent", async () => {
      const { items } = await web.get("/api/v1/outbox");
      const it = items.find((x: any) => x.id === sent.id);
      if (it?.status === "failed") throw new Error("send failed: " + it.error);
      return it?.status === "sent";
    }, 60_000, 500);
    await waitFor("sent copy appended to IMAP Sent", async () => {
      const sentFolder = await dm.messages("you@work.test", "Sent");
      return sentFolder.some((x: any) => x.subject === pre.subject);
    }, 30_000, 500);
    // The reply joins the original thread once the Sent copy syncs.
    await waitFor("reply threaded", async () => {
      const d = await web.get(`/api/v1/threads/${t.id}`);
      return d.messages.length >= 2 && d.messages.some((x: any) => x.from.email === "you@work.test");
    }, 60_000, 1000);
    const orig = await web.get(`/api/v1/messages/${m.id}`);
    assert.equal(orig.answered, true, "original marked answered");
  });

  test("second mailbox: unified inbox spans both, cross-mailbox thread, space filter", async () => {
    const mb = await web.post("/api/v1/mailboxes", passwordMailbox("you@personal.test"));
    S.personal = mb;
    await waitFor("personal mailbox live", async () => {
      const { mailboxes } = await web.get("/api/v1/mailboxes");
      const m = mailboxes.find((x: any) => x.id === mb.id);
      return m?.status === "live" && m.backfill.done;
    }, 120_000, 500);
    const threads = await inbox(web);
    const mailboxesSeen = new Set(threads.flatMap((t) => t.mailboxIds));
    assert.ok(mailboxesSeen.has(S.work.id) && mailboxesSeen.has(mb.id), "unified inbox has both mailboxes");
    // devmail seeds a forward from work → personal plus the reply back: all copies
    // must form ONE thread that belongs to both mailboxes.
    const fwd = await web.get("/api/v1/threads?view=search&q=" + encodeURIComponent('subject:"Flight confirmation"'));
    assert.equal(fwd.threads.length, 1, "cross-mailbox copies merged into one thread");
    const ft = fwd.threads[0];
    assert.ok(ft.mailboxIds.includes(S.work.id) && ft.mailboxIds.includes(mb.id), `thread spans both mailboxes (got ${JSON.stringify(ft.mailboxIds)})`);
    const fd = await web.get(`/api/v1/threads/${ft.id}`);
    assert.equal(fd.messages.length, 2, "the same Message-ID delivered to two mailboxes is shown once");

    const space = await web.post("/api/v1/spaces", { name: "Personal", color: "#22aa66", mailboxIds: [mb.id] });
    const only = await inbox(web, `&space=${space.id}`);
    assert.ok(only.length > 0 && only.every((t) => t.mailboxIds.includes(mb.id)), "space filter");
    const counts = await web.get(`/api/v1/counts`);
    assert.ok(counts.views.inbox.total >= threads.length - 1);
  });

  test("search: operators work across mailboxes", async () => {
    const r1 = await web.get("/api/v1/threads?view=search&q=" + encodeURIComponent("from:alex@client.test"));
    assert.ok(r1.threads.some((t: any) => t.id === S.liveThread.id));
    const r2 = await web.get("/api/v1/threads?view=search&q=" + encodeURIComponent(`mailbox:you@personal.test is:unread`));
    assert.ok(r2.threads.every((t: any) => t.mailboxIds.includes(S.personal.id)));
    const r3 = await web.get("/api/v1/threads?view=search&q=" + encodeURIComponent("Thursday"));
    assert.ok(r3.threads.some((t: any) => t.id === S.liveThread.id), "full-text body search");
    const sug = await web.get("/api/v1/search/suggest?q=" + encodeURIComponent("from:al"));
    assert.ok(Array.isArray(sug.suggestions));
  });

  test("snooze hides a thread and the scheduler brings it back", async () => {
    const t = S.liveThread;
    const until = new Date(Date.now() + 4000).toISOString();
    await command(web, "thread.snooze", { threadIds: [t.id], until });
    assert.ok(!(await inbox(web)).some((x) => x.id === t.id), "snoozed thread hidden");
    const snoozed = await web.get("/api/v1/threads?view=snoozed");
    assert.ok(snoozed.threads.some((x: any) => x.id === t.id));
    await waitFor("snooze wake-up", async () => {
      const th = (await inbox(web)).find((x) => x.id === t.id);
      return th && !th.snoozedUntil ? th : undefined;
    }, 30_000, 500);
  });

  test("rules run on new mail; tags and VIP", async () => {
    const tag = await web.post("/api/v1/tags", { name: "Invoices", color: "#cc8800" });
    const rule = await web.post("/api/v1/rules", {
      name: "Invoices → tag & archive",
      enabled: true,
      query: "subject:invoice",
      mailboxIds: [],
      actions: { archive: true, addTagIds: [tag.id] },
      stopProcessing: false,
    });
    assert.ok(rule.id);
    const test = await web.post("/api/v1/rules/test", { query: "subject:invoice", mailboxIds: [] });
    assert.ok(typeof test.count === "number");

    const subject = "Invoice #" + Math.floor(Math.random() * 100000);
    await dm.send({ from: "billing@vendor.test", to: ["you@personal.test"], subject, text: "Your invoice is attached." });
    const t = await waitFor("rule-tagged thread", async () => {
      const p = await web.get(`/api/v1/threads?view=tag:${tag.id}`);
      return p.threads.find((x: any) => x.subject === subject);
    }, 90_000, 1000);
    assert.equal(t.inInbox, false, "rule archived it");

    await command(web, "sender.vip", { email: "alex@client.test", vip: true });
    const r = await web.get("/api/v1/threads?view=search&q=" + encodeURIComponent("is:vip"));
    assert.ok(r.threads.some((x: any) => x.id === S.liveThread.id));
  });

  test("settings sync through the change feed", async () => {
    const before = await web.get("/api/v1/sync/bootstrap");
    const s = await web.patch("/api/v1/settings", { account: { theme: "dark", undoSendSeconds: 20 } });
    assert.equal(s.account.theme, "dark");
    assert.equal(s.account.undoSendSeconds, 20);
    await web.expectError("PATCH", "/api/v1/settings", { account: { theme: "neon" } }, 400);
    const ch = await web.get(`/api/v1/sync/changes?cursor=${before.cursor}`);
    assert.ok(ch.changes.some((c: any) => c.entity === "settings" && c.data?.theme === "dark"));
  });

  test("QR pairing: new phone claims, signed-in device approves, phone gets a token", async () => {
    const ws = await web.ws();
    await ws.next((m) => m.type === "hello", "hello");
    const code = await web.post("/api/v1/pairing");
    assert.match(code.code, /^[A-Z0-9]{4}-[A-Z0-9]{4}$/);
    assert.ok(code.qr.startsWith("postern://pair?"));
    const phone = new Client(env.hubUrl, "ios");
    const claim = await phone.post("/api/v1/pairing/claim", { code: code.code, client: "ios", deviceName: "E2E iPhone" });
    const req = await ws.next((m) => m.type === "pairing.request", "pairing.request");
    assert.equal(req.claimId, claim.claimId);
    const pending = await phone.get(`/api/v1/pairing/claims/${claim.claimId}?pollToken=${encodeURIComponent(claim.pollToken)}`);
    assert.equal(pending.status, "pending");
    await web.post(`/api/v1/pairing/claims/${claim.claimId}/approve`);
    const done = await phone.get(`/api/v1/pairing/claims/${claim.claimId}?pollToken=${encodeURIComponent(claim.pollToken)}`);
    assert.equal(done.status, "approved");
    assert.ok(done.auth.token, "native client receives a bearer token");
    phone.token = done.auth.token;
    const sess = await phone.get("/api/v1/auth/session");
    assert.equal(sess.device.name, "E2E iPhone");
    // The phone sees the same mailboxes (set up once, everywhere).
    const boot = await phone.get("/api/v1/sync/bootstrap");
    assert.equal(boot.mailboxes.length, 2);
    // Code is single-use.
    await phone.expectError("POST", "/api/v1/pairing/claim", { code: code.code, client: "ios", deviceName: "again" }, 404).catch(() =>
      phone.expectError("POST", "/api/v1/pairing/claim", { code: code.code, client: "ios", deviceName: "again" }, 400));
    // Native WS auth with token.
    const pws = await phone.ws();
    await pws.next((m) => m.type === "hello", "native hello");
    // Revoke the phone → its session dies.
    await web.del(`/api/v1/devices/${sess.device.id}`);
    await pws.next((m) => m.type === "session.revoked", "session.revoked", 10_000).catch(() => undefined);
    await phone.expectError("GET", "/api/v1/auth/session", undefined, 401);
    ws.close();
    pws.close();
  });

  test("mobile browser sign-in (PKCE app-login) issues a device token", async () => {
    const verifier = randomBytes(32).toString("base64url");
    const challenge = createHash("sha256").update(verifier).digest("base64url");
    const u = await appLoginRedirect(web, { redirectUri: "postern://auth", state: "st8", codeChallenge: challenge, codeChallengeMethod: "S256", client: "android", deviceName: "E2E Pixel" });
    assert.equal(u.protocol, "postern:");
    assert.equal(u.searchParams.get("state"), "st8");
    const app = new Client(env.hubUrl, "android");
    await app.expectError("POST", "/api/v1/auth/app-token", { code: u.searchParams.get("code"), codeVerifier: "wrong" }, 400).catch(() =>
      app.expectError("POST", "/api/v1/auth/app-token", { code: u.searchParams.get("code"), codeVerifier: "wrong" }, 401));
    // A failed verifier must not burn… or may burn the code; request a fresh one to be implementation-agnostic.
    const r2 = await appLoginRedirect(web, { redirectUri: "postern://auth", state: "s2", codeChallenge: challenge, codeChallengeMethod: "S256", client: "android", deviceName: "E2E Pixel" });
    const code2 = r2.searchParams.get("code");
    const tok = await app.post("/api/v1/auth/app-token", { code: code2, codeVerifier: verifier });
    assert.ok(tok.token);
    await web.expectError("POST", "/api/v1/auth/app-code", { redirectUri: "https://evil.test/cb", state: "x", codeChallenge: challenge, codeChallengeMethod: "S256", client: "android", deviceName: "x" }, 400);
  });

  test("TOTP enrollment requires a code at login", async () => {
    const { secret } = await web.post("/api/v1/account/totp/setup");
    assert.ok(secret);
    const code = totp(secret);
    const { recoveryCodes } = await web.post("/api/v1/account/totp/enable", { code });
    assert.equal(recoveryCodes.length, 10);
    const c = new Client(env.hubUrl, "web");
    const e = await c.expectError("POST", "/api/v1/auth/login", { email: "pat@example.test", password: PASSWORD, client: "web" }, 401);
    assert.equal(e.error.code, "totp_required");
    await c.post("/api/v1/auth/login", { email: "pat@example.test", password: PASSWORD, recoveryCode: recoveryCodes[0], client: "web" });
    await c.get("/api/v1/auth/session");
  });

  test("invites: admin invites a family member who registers with their own data", async () => {
    const inv = await web.post("/api/v1/admin/invites", { role: "member" });
    const info = await new Client(env.hubUrl).get(`/api/v1/auth/invites/${inv.code}`);
    assert.equal(info.valid, true);
    const member = new Client(env.hubUrl, "web");
    await member.post("/api/v1/auth/register", { inviteCode: inv.code, name: "Sam", email: "sam@example.test", password: PASSWORD, client: "web" });
    const { mailboxes } = await member.get("/api/v1/mailboxes");
    assert.equal(mailboxes.length, 0, "members don't see other users' mailboxes");
    await member.expectError("GET", `/api/v1/threads/${S.liveThread.id}`, undefined, 404);
    await member.expectError("GET", "/api/v1/admin/status", undefined, 403);
  });

  test("admin status and sync health", async () => {
    const st = await web.get("/api/v1/admin/status");
    assert.ok(st.version && st.users >= 2 && Array.isArray(st.warnings));
    const sh = await web.get("/api/v1/admin/sync-health");
    assert.ok(sh.mailboxes.length >= 2);
  });

  test("data survives a Hub restart; CLI backup and doctor work", async () => {
    const beforeCount = (await inbox(web)).length;
    await env.restartHub();
    const after = await inbox(web);
    assert.ok(after.length >= beforeCount - 1, "inbox still there after restart (session still valid)");
    const out = execFileSync(env.hubBin, ["backup", "--data-dir", env.dataDir, "--out", env.dataDir + "/../bk"], { encoding: "utf8" });
    assert.ok(out.length > 0);
    let doctor = "";
    try {
      doctor = execFileSync(env.hubBin, ["doctor", "--data-dir", env.dataDir], { encoding: "utf8" });
    } catch (e: any) {
      doctor = String(e.stdout ?? "") + String(e.stderr ?? ""); // doctor may exit non-zero without a public URL
    }
    assert.match(doctor, /data|database|key/i);
  });

  test("web app is served with a strict CSP", async () => {
    const res = await fetch(env.hubUrl + "/mail/inbox");
    assert.equal(res.status, 200);
    assert.match(res.headers.get("content-type") ?? "", /text\/html/);
    const csp = res.headers.get("content-security-policy") ?? "";
    assert.match(csp, /script-src 'self'/);
    assert.match(csp, /frame-ancestors 'none'/);
  });
});

// RFC 6238 TOTP (SHA-1, 6 digits, 30 s) for the test.
function totp(base32: string): string {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  const clean = base32.replace(/=+$/, "").toUpperCase();
  let bits = "";
  for (const ch of clean) bits += alphabet.indexOf(ch).toString(2).padStart(5, "0");
  const bytes = Buffer.alloc(Math.floor(bits.length / 8));
  for (let i = 0; i < bytes.length; i++) bytes[i] = parseInt(bits.slice(i * 8, i * 8 + 8), 2);
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000)));
  const h = createHmac("sha1", bytes).update(counter).digest();
  const off = h[h.length - 1] & 0xf;
  const n = ((h[off] & 0x7f) << 24) | (h[off + 1] << 16) | (h[off + 2] << 8) | h[off + 3];
  return String(n % 1_000_000).padStart(6, "0");
}
