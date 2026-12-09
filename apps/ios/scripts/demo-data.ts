// Writes apps/ios/Resources/demo.json, the mail behind "Try the demo": a snapshot of the same
// made-up mail the web and React Native demos show (packages/core/src/fake).
//
//   apps/ios/scripts/demo-data.sh
import { writeFileSync } from "node:fs";

import { FakeHub } from "../../../packages/core/src/fake/index";

// DemoHub moves every date so that the snapshot looks as if it was taken at launch.
const capturedAt = "2026-12-09T09:41:00Z";
const hub = new FakeHub({ now: () => Date.parse(capturedAt) });

async function get(path: string): Promise<any> {
  const res = await hub.transport({ method: "GET", url: "/api/v1" + path, headers: {} });
  if (res.status !== 200) throw new Error(`${res.status} ${path}`);
  return res.json();
}

const bootstrap = await get("/sync/bootstrap");
const summaries = new Map<string, any>();
for (const [view, limit] of [["inbox", 40], ["sent", 8], ["archive", 8], ["spam", 3], ["trash", 3], ["starred", 6], ["snoozed", 3], ["all", 12]] as const) {
  for (const t of (await get(`/threads?view=${view}&limit=${limit}`)).threads) summaries.set(t.id, t);
}

const threads: any[] = [];
const messages: Record<string, any[]> = {};
const bodies: Record<string, any> = {};
for (const id of summaries.keys()) {
  const detail = await get(`/threads/${id}`);
  const sent = detail.messages.filter((m: any) => !m.isDraft);
  if (!sent.length) continue;
  threads.push({ ...detail.thread, draftCount: 0 });
  messages[id] = sent;
  for (const m of sent) bodies[m.id] = await get(`/messages/${m.id}/body`);
}

// Only what the demo can do.
bootstrap.drafts = [];
bootstrap.outbox = [];
bootstrap.serverTime = capturedAt;
bootstrap.hub = {
  name: "Demo", version: "demo", apiVersion: 1, setupRequired: false,
  capabilities: ["calendarInvites", "followUp", "mailboxSets", "screener", "search", "sendLater", "snooze", "splits", "templates", "undoSend"],
  auth: { password: true, passkeys: false, registration: "invite" },
};
bootstrap.device = { id: "dev_demo", name: "This device", client: "ios", platform: "ios", createdAt: capturedAt, lastSeenAt: capturedAt, current: true, pushEnabled: false };
Object.assign(bootstrap.user, { totpEnabled: false, passkeyCount: 0 });
for (const m of bootstrap.mailboxes) {
  m.status = "ok";
  delete m.statusMessage;
  delete m.backfillProgress;
}

const out = { capturedAt, bootstrap, settings: await get("/settings"), threads, messages, bodies, contacts: await get("/contacts?limit=60") };
writeFileSync(process.argv[2]!, JSON.stringify(out));
console.log(`${threads.length} conversations, ${Object.keys(bodies).length} messages`);
hub.dispose();
