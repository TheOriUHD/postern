/**
 * FakeHub: the rules phases beyond the rule list (docs/dev/RULES-PLAN.md): the extended rule test,
 * rule validation with field paths, the activity log with undo, captured mail, the outbound queue
 * and alerts. Sample data is made up but shaped like a real Hub's, so the web UI can be built and
 * looked at without one. `notImplemented` makes a phase answer 501 `not_implemented` like a Hub
 * that does not have it yet.
 */
import {
  RULE_SENDING_STEPS,
  RULE_TERMINAL_STEPS,
  type Address,
  type Alert,
  type AlertChannelKind,
  type AlertChannels,
  type AlertChannelsInput,
  type ErrorCode,
  type Folder,
  type ID,
  type Mailbox,
  type Message,
  type Rule,
  type RuleActivity,
  type RuleActivityAction,
  type RuleActivityOutcome,
  type RuleCondition,
  type RuleCustodyDetail,
  type RuleCustodyItem,
  type RuleOutboundItem,
  type RuleStep,
  type RuleTestAction,
  type RuleTestMessage,
} from "@postern/protocol";

export type FakeRulePhase = "captured" | "queue" | "alerts";

export interface FakeRulesContext {
  now: () => number;
  rand: () => number;
  messages: () => Iterable<Message>;
  mailboxes: () => Iterable<Mailbox>;
  folders: () => Iterable<Folder>;
  rules: Map<ID, Rule>;
  /** Whether the search query matches the message's conversation. */
  queryMatches: (m: Message, query: string) => boolean;
  error: (status: number, code: ErrorCode, message: string) => Error;
}

interface Query {
  get(k: string): string | null;
}

type Resp = { status: number; body?: unknown; contentType?: string };

const iso = (ms: number) => new Date(ms).toISOString();
const MIN = 60_000;
const HOUR = 3600_000;
const DAY = 86400_000;
const EMAIL = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

// ───────────────────────────── validation (mirrors rulematch.ValidateRule) ──

/** Throws-free validation: the first problem as "field.path: message", or null. */
export function validateRuleFields(r: Partial<Rule>): string | null {
  for (const list of ["conditions", "exceptions"] as const) {
    const items = r[list] ?? [];
    if (items.length > 20) return `${list}: Use at most 20`;
    for (let i = 0; i < items.length; i++) {
      const p = conditionProblem(items[i]!);
      if (p) return `${list}.${i}.${p}`;
    }
  }
  const steps = r.steps ?? [];
  if (steps.length > 10) return "steps: Use at most 10 steps";
  const a = r.actions ?? {};
  if (a.color !== undefined && !(Number.isInteger(a.color) && a.color >= 0 && a.color <= 6)) return "actions.color: Pick a color";
  let terminals = a.archive || a.trash || a.spam || a.moveToFolderId ? 1 : 0;
  for (let i = 0; i < steps.length; i++) {
    const st = steps[i]!;
    const p = stepProblem(st);
    if (p) return `steps.${i}.${p}`;
    if (RULE_TERMINAL_STEPS.includes(st.type)) {
      terminals++;
      if (terminals > 1) return `steps.${i}: A rule can take the message out of its folder only once`;
    }
    if (st.type === "markUnread" && a.markRead) return `steps.${i}: Mark as read and mark as unread can't be used together`;
    if (st.type === "unflag" && a.flag) return `steps.${i}: Star and remove star can't be used together`;
  }
  return null;
}

function conditionProblem(c: RuleCondition): string | null {
  switch (c.kind) {
    case "address":
    case "text":
      if (!c.value.trim()) return "value: Enter something to look for";
      if (c.value.length > 500) return "value: Use at most 500 characters";
      if (c.op === "regex") return regexProblem(c.value);
      return null;
    case "header":
      if (!c.name.trim()) return "name: Enter a header name";
      if (c.op === "exists" || c.op === "not_exists") return null;
      if (!(c.value ?? "").trim()) return "value: Enter something to look for";
      if (c.op === "regex") return regexProblem(c.value ?? "");
      return null;
    case "size":
      return c.kb >= 1 && c.kb <= 1_000_000 ? null : "kb: Enter a size between 1 and 1,000,000 KB";
    case "received_time":
      if (!c.days.length) return "days: Pick at least one day";
      if (!/^\d\d:\d\d$/.test(c.from)) return "from: Enter a time like 08:00";
      if (!/^\d\d:\d\d$/.test(c.to)) return "to: Enter a time like 18:00";
      return null;
    default:
      return null;
  }
}

function regexProblem(v: string): string | null {
  try {
    new RegExp(v, "i");
    return null;
  } catch {
    return "value: This pattern isn't valid";
  }
}

function stepProblem(st: RuleStep): string | null {
  switch (st.type) {
    case "redirect":
    case "forward":
      if (!st.to.length) return "to: Add at least one address";
      if (st.to.length > 5) return "to: Use at most 5 addresses";
      for (const a of st.to) if (!EMAIL.test(a)) return `to: “${a}” isn't an email address`;
      return null;
    case "reply":
      return st.text.trim() ? null : "text: Write the reply";
    case "copy":
      return st.folderId ? null : "folderId: Pick a folder";
    case "webhook":
      return /^https?:\/\/\S+$/i.test(st.url) ? null : "url: Enter a web address that starts with https://";
    default:
      return null;
  }
}

// ───────────────────────────── summaries (what the Hub writes into the log) ──

function stepSummary(st: RuleStep, folderName: (id: ID) => string): string {
  switch (st.type) {
    case "redirect":
      return `Redirect to ${st.to.join(", ")}`;
    case "forward":
      return `Forward to ${st.to.join(", ")}`;
    case "reply":
      return "Send an automatic reply";
    case "capture":
      return "Capture (keep a copy on the Hub, remove from the mailbox)";
    case "copy":
      return `Copy to ${folderName(st.folderId)}`;
    case "delete":
      return st.permanent ? "Delete for good (a copy is kept for a while)" : "Move to Trash";
    case "markUnread":
      return "Mark as unread";
    case "unflag":
      return "Remove star";
    case "webhook":
      return `Call ${st.url.replace(/^https?:\/\//, "").split("/")[0]}`;
    case "notifyMessage":
      return st.message ? `Notify: ${st.message}` : "Notify";
  }
}

function legacyActions(r: Pick<Rule, "actions">, folderName: (id: ID) => string): Array<{ action: RuleActivityAction; summary: string }> {
  const a = r.actions ?? {};
  const out: Array<{ action: RuleActivityAction; summary: string }> = [];
  if (a.markRead) out.push({ action: "markRead", summary: "Mark as read" });
  if (a.flag) out.push({ action: "flag", summary: "Star" });
  if (a.color !== undefined) out.push({ action: "color" as RuleActivityAction, summary: `Color ${["red", "orange", "yellow", "green", "blue", "purple", "gray"][a.color]}` });
  for (const _ of a.addTagIds ?? []) out.push({ action: "addTag", summary: "Add a tag" });
  if (a.category) out.push({ action: "category", summary: `Put in ${a.category}` });
  if (a.notify) out.push({ action: "notify", summary: a.notify === "always" ? "Always notify" : "Never notify" });
  if (a.trash) out.push({ action: "trash", summary: "Move to Trash" });
  else if (a.spam) out.push({ action: "spam", summary: "Move to Spam" });
  else if (a.moveToFolderId) out.push({ action: "move", summary: `Move to ${folderName(a.moveToFolderId)}` });
  else if (a.archive) out.push({ action: "archive", summary: "Archive" });
  return out;
}

// ───────────────────────────── matching (enough of rulematch for a demo) ──

type Tri = boolean | "unknown";

function addrList(m: Message, part: string): Address[] {
  switch (part) {
    case "from":
      return [m.from];
    case "to":
      return m.to;
    case "cc":
      return m.cc;
    case "reply_to":
      return m.replyTo;
    default:
      return [...m.to, ...m.cc];
  }
}

function textOp(op: string, hay: string, needle: string): boolean {
  const h = hay.toLowerCase();
  const n = needle.toLowerCase();
  switch (op) {
    case "contains":
      return h.includes(n);
    case "not_contains":
      return !h.includes(n);
    case "equals":
      return h === n;
    case "starts_with":
      return h.startsWith(n);
    case "ends_with":
      return h.endsWith(n);
    case "domain": {
      const d = h.split("@")[1] ?? "";
      const want = n.replace(/^@/, "");
      return d === want || d.endsWith(`.${want}`);
    }
    case "regex":
      try {
        return new RegExp(needle, "i").test(hay);
      } catch {
        return false;
      }
    default:
      return false;
  }
}

function matchCondition(c: RuleCondition, m: Message): Tri {
  switch (c.kind) {
    case "address": {
      const list = addrList(m, c.part);
      if (c.op === "not_contains") return list.every((a) => textOp("not_contains", a.email, c.value) && textOp("not_contains", a.name ?? "", c.value));
      return list.some((a) => textOp(c.op, a.email, c.value) || (c.op === "contains" && textOp("contains", a.name ?? "", c.value)));
    }
    case "text":
      if (c.part === "subject") return textOp(c.op, m.subject, c.value);
      if (c.part === "attachment_name") return m.attachments.length ? m.attachments.some((a) => textOp(c.op, a.filename, c.value)) : c.op === "not_contains";
      // The body: the demo has the snippet at hand; long messages stay undecided, like a body that didn't load in time.
      return m.snippet.length >= 180 ? "unknown" : textOp(c.op, m.snippet, c.value);
    case "header": {
      const n = c.name.toLowerCase();
      if (n.startsWith("list-")) {
        const has = !!m.listUnsubscribe;
        if (c.op === "exists") return has;
        if (c.op === "not_exists") return !has;
        return has && textOp(c.op, m.listUnsubscribe?.url ?? m.listUnsubscribe?.mailto ?? "", c.value ?? "");
      }
      if (n === "message-id") return c.op === "exists" ? true : c.op === "not_exists" ? false : textOp(c.op, m.messageIdHeader, c.value ?? "");
      return "unknown";
    }
    case "has_attachments":
      return m.attachments.length > 0 === c.value;
    case "size":
      return c.op === "gt" ? m.size > c.kb * 1024 : m.size < c.kb * 1024;
    case "received_time": {
      const d = new Date(m.date);
      if (!c.days.includes(d.getDay())) return false;
      const hm = `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
      return c.from <= c.to ? hm >= c.from && hm <= c.to : hm >= c.from || hm <= c.to;
    }
    case "is_reply":
      return (!!m.inReplyTo || /^(re|aw|sv|antw|wg):/i.test(m.subject)) === c.value;
    case "is_automated":
      return (!!m.listUnsubscribe || /no-?reply|notifications?@|newsletter/i.test(m.from.email)) === c.value;
    case "age": {
      const unit = { hours: HOUR, days: DAY, weeks: 7 * DAY, months: 30 * DAY }[c.unit];
      const age = Date.now() - new Date(m.date).getTime();
      return c.op === "older" ? age > c.count * unit : age < c.count * unit;
    }
    case "date_range": {
      const d = new Date(m.date);
      const day = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
      return (!c.from || day >= c.from) && (!c.to || day <= c.to);
    }
  }
}

function combine(values: Tri[], mode: "all" | "any"): Tri {
  if (!values.length) return true;
  if (mode === "all") {
    if (values.includes(false)) return false;
    return values.includes("unknown") ? "unknown" : true;
  }
  if (values.includes(true)) return true;
  return values.includes("unknown") ? "unknown" : false;
}

export function evaluateRule(r: Pick<Rule, "conditions" | "exceptions" | "match">, m: Message): Tri {
  const main = combine(r.conditions.map((c) => matchCondition(c, m)), r.match);
  if (main === false) return false;
  const ex = combine(r.exceptions.map((c) => matchCondition(c, m)), "any");
  const exHit: Tri = r.exceptions.length ? ex : false;
  if (exHit === true) return false;
  if (main === "unknown" || exHit === "unknown") return "unknown";
  return true;
}

// ───────────────────────────── state ──

export class FakeRules {
  activity: RuleActivity[] = [];
  custody = new Map<ID, RuleCustodyDetail & { eml: string }>();
  outbound = new Map<ID, RuleOutboundItem & { eml: string }>();
  alerts: Alert[] = [];
  channels: AlertChannels = {
    ntfy: { enabled: true, server: "https://ntfy.sh", topic: "ellis-mail-alerts", tokenConfigured: false },
    discord: { enabled: false, webhookConfigured: false },
    gotify: { enabled: false, server: "", tokenConfigured: false },
  };
  /** Phases that answer 501 not_implemented, like a Hub that does not have them yet. */
  readonly notImplemented = new Set<FakeRulePhase>();

  constructor(private ctx: FakeRulesContext) {}


  private folderName = (id: ID): string => {
    for (const f of this.ctx.folders()) if (f.id === id) return f.path || f.name;
    return "a folder";
  };

  private recent(mailboxIds: ID[] = []): Message[] {
    const out: Message[] = [];
    const skip = new Set<ID>();
    for (const f of this.ctx.folders()) if (f.role === "sent" || f.role === "drafts" || f.role === "trash" || f.role === "spam") skip.add(f.id);
    for (const m of this.ctx.messages()) {
      if (m.isDraft || m.folderIds.some((f) => skip.has(f))) continue;
      if (mailboxIds.length && !mailboxIds.includes(m.mailboxId)) continue;
      out.push(m);
    }
    return out.sort((a, b) => (a.date < b.date ? 1 : -1)).slice(0, 50);
  }

  // ── seeding

  /** Quick Steps (manual rules) and a rule that runs every so often, with a little history each. */
  private seedTriggers(work: Mailbox, home: Mailbox): void {
    const now = this.ctx.now();
    let order = this.ctx.rules.size;
    const globex = [...this.ctx.folders()].find((f) => f.mailboxId === work.id && /globex/i.test(f.path));
    const base = { enabled: true, query: "", conditions: [], exceptions: [], match: "all" as const, mode: "live" as const, steps: [] as RuleStep[], stopProcessing: false, matchCount: 0, createdAt: iso(now - 6 * DAY) };
    const add = (r: Omit<Rule, keyof typeof base | "sortOrder"> & Partial<Rule>) => {
      const rule = { ...base, ...r, sortOrder: order++ } as Rule;
      this.ctx.rules.set(rule.id, rule);
      return rule;
    };
    const quick: Rule[] = [
      add({ id: "rul_qs_later", name: "Read later", mailboxIds: [], trigger: "manual", actions: { addTagIds: ["tag_later"], archive: true }, quickStep: { toolbar: true, shortcut: 1, icon: "clock" }, matchCount: 14, lastMatchedAt: iso(now - 2 * HOUR) }),
      add({ id: "rul_qs_done", name: "Done", mailboxIds: [], trigger: "manual", actions: { markRead: true, archive: true }, quickStep: { toolbar: true, shortcut: 2, icon: "check" }, matchCount: 52, lastMatchedAt: iso(now - 40 * MIN) }),
      ...(globex
        ? [add({ id: "rul_qs_globex", name: "File to Globex", mailboxIds: [work.id], trigger: "manual", actions: { moveToFolderId: globex.id, addTagIds: ["tag_clients"] }, quickStep: { toolbar: false, shortcut: 3, icon: "folder" }, matchCount: 6 })]
        : []),
      add({ id: "rul_qs_books", name: "Send to bookkeeping", mailboxIds: [work.id], trigger: "manual", actions: {}, steps: [{ type: "forward", to: ["books@ellis-accounting.de"] }], quickStep: { toolbar: false, icon: "forward" } }),
    ];
    add({
      id: "rul_periodic_newsletters",
      name: "Archive old newsletters",
      mailboxIds: [home.id],
      trigger: "periodic",
      intervalMinutes: 360,
      folderIds: [],
      conditions: [
        { kind: "is_automated", value: true },
        { kind: "age", op: "older", count: 2, unit: "weeks" },
      ],
      actions: { archive: true },
      matchCount: 37,
      lastRunAt: iso(now - 75 * MIN),
      lastMatchedAt: iso(now - 75 * MIN),
    });
    // A few Quick Step runs in the activity log.
    const msgs = [...this.ctx.messages()].filter((m) => !m.isDraft).sort((a, b) => (a.date < b.date ? 1 : -1));
    const extra: RuleActivity[] = [];
    quick.slice(0, 2).forEach((r, i) => {
      const m = msgs[i * 5 + 2];
      if (!m) return;
      extra.push({
        id: `rac_${(2e9 + i).toString(36)}`,
        ruleId: r.id,
        ruleName: r.name,
        mode: "live",
        trigger: "manual",
        mailboxId: m.mailboxId,
        messageId: m.id,
        threadId: m.threadId,
        messageIdHeader: m.messageIdHeader,
        subject: m.subject,
        from: m.from.email,
        action: "archive",
        summary: "Archive",
        outcome: "done",
        undoable: true,
        createdAt: iso(now - (i + 1) * 30 * MIN),
      });
    });
    this.activity = [...extra.reverse(), ...this.activity].sort((a, b) => (a.createdAt < b.createdAt ? 1 : -1));
  }

  /** Demo data: two rules that use the new parts, and a history for each page. */
  seed(): void {
    const now = this.ctx.now();
    const mbs = [...this.ctx.mailboxes()];
    const work = mbs.find((m) => /work|acme|studio/i.test(m.email)) ?? mbs[0];
    const home = mbs.find((m) => m !== work) ?? mbs[0];
    if (!work || !home) return;
    const order = this.ctx.rules.size;
    const invoices: Rule = {
      id: "rul_invoices",
      name: "Invoices to bookkeeping",
      enabled: true,
      query: "",
      mailboxIds: [work.id],
      conditions: [
        { kind: "text", part: "subject", op: "contains", value: "invoice" },
        { kind: "has_attachments", value: true },
      ],
      exceptions: [{ kind: "address", part: "from", op: "domain", value: "ledgerly.com" }],
      match: "all",
      mode: "test",
      actions: { addTagIds: ["tag_receipts"] },
      steps: [{ type: "redirect", to: ["books@ellis-accounting.de"], subjectPrefix: "[REDIR]" }],
      stopProcessing: false,
      sortOrder: order,
      matchCount: 9,
      lastMatchedAt: iso(now - 5 * HOUR),
      createdAt: iso(now - 12 * DAY),
    };
    const newsletters: Rule = {
      id: "rul_newsletters",
      name: "Night newsletters out of the way",
      enabled: true,
      query: "",
      mailboxIds: [],
      conditions: [
        { kind: "is_automated", value: true },
        { kind: "received_time", days: [0, 1, 2, 3, 4, 5, 6], from: "22:00", to: "06:00" },
      ],
      exceptions: [],
      match: "all",
      mode: "live",
      actions: { markRead: true },
      steps: [{ type: "capture" }],
      stopProcessing: true,
      sortOrder: order + 1,
      matchCount: 31,
      lastMatchedAt: iso(now - 9 * HOUR),
      createdAt: iso(now - 30 * DAY),
    };
    this.ctx.rules.set(invoices.id, invoices);
    this.ctx.rules.set(newsletters.id, newsletters);

    const msgs = [...this.ctx.messages()].filter((m) => !m.isDraft).sort((a, b) => (a.date < b.date ? 1 : -1));
    const pick = (i: number) => msgs[i % Math.max(1, msgs.length)];
    const rules = [...this.ctx.rules.values()];
    const entries: RuleActivity[] = [];
    let t = now - 20 * MIN;
    for (let i = 0; i < 64; i++) {
      const r = rules[i % rules.length]!;
      const m = pick(i * 3 + 1);
      if (!m) break;
      const legacy = legacyActions(r, this.folderName);
      const steps = r.steps.map((st) => ({ action: st.type as RuleActivityAction, summary: stepSummary(st, this.folderName) }));
      for (const [k, a] of [...legacy, ...steps].entries()) {
        let outcome: RuleActivityOutcome = r.mode === "test" ? "simulated" : "done";
        let detail: string | undefined;
        if (r.mode === "live" && a.action === "capture" && i % 9 === 4) {
          outcome = "failed";
          detail = "The mailbox didn't answer in time. The message is still in the inbox.";
        } else if (r.mode === "live" && a.action === "notify" && i % 7 === 3) {
          outcome = "skipped";
          detail = "Arrived during quiet hours";
        }
        const reversible = outcome === "done" && ["archive", "markRead", "flag", "color", "addTag", "move", "trash", "capture"].includes(a.action as string);
        entries.push({
          id: `rac_${(1e9 - i * 10 - k).toString(36)}`,
          ruleId: r.id,
          ruleName: r.name,
          mode: r.mode,
          trigger: "newMail",
          mailboxId: m.mailboxId,
          messageId: m.id,
          threadId: m.threadId,
          messageIdHeader: m.messageIdHeader,
          subject: m.subject,
          from: m.from.email,
          action: a.action,
          summary: a.summary,
          outcome,
          detail,
          undoable: reversible && i % 11 !== 5,
          // Older entries were already undone once in a while.
          ...(reversible && i % 13 === 8 ? { undoable: false, undoneAt: iso(t + 2 * MIN) } : {}),
          createdAt: iso(t),
        });
      }
      t -= (1 + this.ctx.rand() * 5) * HOUR;
    }
    this.activity = entries;
    this.seedTriggers(work, home);

    // Captured mail.
    const cap = (i: number, kind: RuleCustodyItem["kind"], r: Rule | undefined, ageH: number, extra: Partial<RuleCustodyItem> = {}) => {
      const m = pick(i);
      if (!m) return;
      const id = `cus_demo${i}`;
      const body = `${m.snippet}\n\nThis is the demo's copy of the message. On a real Hub you see the text of the original here.`;
      this.custody.set(id, {
        id,
        kind,
        mailboxId: m.mailboxId,
        ruleId: r?.id,
        ruleName: r?.name,
        messageIdHeader: m.messageIdHeader,
        subject: m.subject,
        from: m.from,
        receivedAt: m.date,
        size: m.size,
        originalFolderId: m.folderIds[0],
        createdAt: iso(now - ageH * HOUR),
        expiresAt: kind === "capture" ? undefined : iso(now - ageH * HOUR + 30 * DAY),
        to: m.to,
        cc: m.cc,
        text: body,
        attachments: m.attachments.map((a) => ({ filename: a.filename, contentType: a.contentType, size: a.size })),
        eml: emlFor(m, body),
        ...extra,
      });
    };
    for (let i = 0; i < 7; i++) cap(i * 5 + 2, "capture", newsletters, 6 + i * 19);
    cap(41, "redirect_source", invoices, 30);
    cap(44, "deleted", undefined, 52);
    cap(47, "capture", newsletters, 200, { restoredAt: iso(now - 150 * HOUR) });

    // The outbound queue.
    const ob = (i: number, patch: Partial<RuleOutboundItem>) => {
      const m = pick(i);
      if (!m) return;
      const id = `rob_demo${i}`;
      const item: RuleOutboundItem & { eml: string } = {
        id,
        kind: "redirect",
        mailboxId: work.id,
        ruleId: invoices.id,
        ruleName: invoices.name,
        stage: "queued",
        status: "waiting",
        to: ["books@ellis-accounting.de"],
        subject: `[REDIR] ${m.subject}`,
        attempts: 0,
        createdAt: iso(now - 3 * HOUR),
        updatedAt: iso(now - 10 * MIN),
        eml: emlFor({ ...m, subject: `[REDIR] ${m.subject}` }, m.snippet),
        ...patch,
      };
      this.outbound.set(id, item);
    };
    ob(3, {
      status: "needs_attention",
      stage: "source_removed",
      attempts: 6,
      errorClass: "rejected",
      error: "The receiving server refused the address: mailbox unavailable.",
      to: ["books@ellis-acounting.de"],
      createdAt: iso(now - 2 * DAY),
      updatedAt: iso(now - 4 * HOUR),
    });
    ob(8, {
      status: "needs_attention",
      stage: "queued",
      attempts: 2,
      errorClass: "auth",
      error: "The mailbox needs you to sign in again.",
      createdAt: iso(now - 7 * HOUR),
      updatedAt: iso(now - 6 * HOUR),
    });
    ob(15, { status: "needs_attention", stage: "queued", attempts: 1, errorClass: "unconfirmed", error: "We could not confirm whether this was sent." });
    ob(19, { status: "needs_attention", stage: "pending", kind: "copy", to: [], attempts: 6, errorClass: "temporary", error: "The target folder could not be reached." });
    ob(13, { status: "waiting", stage: "queued", attempts: 2, errorClass: "temporary", error: "The mail server was busy.", nextAttemptAt: iso(now + 25 * MIN) });
    ob(17, { status: "paused", stage: "queued", attempts: 0, errorClass: "limit", error: "This rule reached its limit of 100 messages today.", nextAttemptAt: iso(now + 9 * HOUR) });
    ob(21, { status: "sent", stage: "done", attempts: 1, kind: "forward", createdAt: iso(now - 26 * HOUR), updatedAt: iso(now - 26 * HOUR) });
    ob(26, {
      status: "sent",
      stage: "done",
      attempts: 1,
      bounce: { at: iso(now - 20 * HOUR), reason: "The address doesn't exist." },
      createdAt: iso(now - 30 * HOUR),
      updatedAt: iso(now - 20 * HOUR),
    });

    this.alerts = [
      { id: "alr_demo1", kind: "queue_needs_attention", message: "2 messages from “Invoices to bookkeeping” couldn't be sent.", ruleId: invoices.id, createdAt: iso(now - 4 * HOUR) },
    ];
    void home;
  }

  // ── router

  handle(method: string, seg: string[], q: Query, B: Record<string, unknown>): Resp | undefined {
    const ok = (b?: unknown): Resp => (b === undefined ? { status: 204 } : { status: 200, body: b });
    const fail = this.ctx.error;
    const unbuilt = (p: FakeRulePhase) => {
      if (this.notImplemented.has(p)) throw fail(501, "not_implemented", "Not available on this Hub yet");
    };

    if (seg[0] === "alerts") {
      unbuilt("alerts");
      if (seg[1] === "channels") {
        if (!seg[2] && method === "GET") return ok(this.channels);
        if (!seg[2] && method === "PUT") return ok(this.updateChannels(B as AlertChannelsInput));
        if (seg[2] === "test" && method === "POST") return ok(this.testChannel(B.channel as AlertChannelKind));
      }
      if (!seg[1] && method === "GET") return ok({ alerts: [...this.alerts].sort((a, b) => Number(!!a.dismissedAt) - Number(!!b.dismissedAt) || (a.createdAt < b.createdAt ? 1 : -1)) });
      if (seg[2] === "dismiss" && method === "POST") {
        const a = this.alerts.find((x) => x.id === seg[1]);
        if (!a) throw fail(404, "not_found", "Alert not found");
        a.dismissedAt ??= iso(this.ctx.now());
        return ok();
      }
      return undefined;
    }
    if (seg[0] !== "rules") return undefined;

    if (seg[1] === "test" && method === "POST") return ok(this.test(B));
    if (seg[1] === "activity") {
      if (method === "GET" && !seg[2]) return ok(this.activityPage(q));
      if (method === "POST" && seg[3] === "undo") return ok(this.undo(seg[2]!));
      return undefined;
    }
    if (seg[1] === "captured") {
      unbuilt("captured");
      if (!seg[2] && method === "GET") {
        const kind = q.get("kind");
        const mb = q.get("mailboxId");
        const items = [...this.custody.values()]
          .filter((c) => (!kind || c.kind === kind) && (!mb || c.mailboxId === mb))
          .sort((a, b) => (a.createdAt < b.createdAt ? 1 : -1))
          .map(({ eml: _e, to: _t, cc: _c, text: _x, html: _h, attachments: _a, ...item }) => item);
        return ok(page(items, q));
      }
      const c = this.custody.get(seg[2] ?? "");
      if (!c) throw fail(404, "not_found", "This message isn't kept any more");
      if (!seg[3] && method === "GET") {
        const { eml: _e, ...detail } = c;
        return ok(detail);
      }
      if (seg[3] === "eml" && method === "GET") return { status: 200, body: c.eml, contentType: "message/rfc822" };
      if (seg[3] === "restore" && method === "POST") {
        if (c.restoredAt) throw fail(409, "conflict", "This message was already put back");
        c.restoredAt = iso(this.ctx.now());
        const { eml: _e, to: _t, cc: _c, text: _x, html: _h, attachments: _a, ...item } = c;
        return ok(item);
      }
      if (!seg[3] && method === "DELETE") {
        this.custody.delete(c.id);
        return ok();
      }
      return undefined;
    }
    if (seg[1] === "queue") {
      unbuilt("queue");
      if (!seg[2] && method === "GET") {
        const st = (q.get("status") ?? "").split(",").filter(Boolean);
        const items = [...this.outbound.values()]
          .filter((o) => !st.length || st.includes(o.status))
          .sort((a, b) => (a.createdAt < b.createdAt ? 1 : -1))
          .map(({ eml: _e, ...item }) => item);
        return ok({ ...page(items, q), attention: this.attention() });
      }
      const o = this.outbound.get(seg[2] ?? "");
      if (!o) throw fail(404, "not_found", "This item isn't in the queue any more");
      const done = (): Resp => {
        o.updatedAt = iso(this.ctx.now());
        const { eml: _e, ...item } = o;
        return ok(item);
      };
      if (seg[3] === "eml" && method === "GET") return { status: 200, body: o.eml, contentType: "message/rfc822" };
      if (o.status === "sent" || o.status === "restored") throw fail(409, "conflict", o.status === "sent" ? "This message was already sent" : "This message was already put back");
      if (seg[3] === "retry" && method === "POST") {
        if (o.errorClass === "auth") throw fail(409, "conflict", "Sign in to the mailbox again first, then retry");
        o.status = "waiting";
        o.errorClass = undefined;
        o.error = undefined;
        o.nextAttemptAt = iso(this.ctx.now() + MIN);
        return done();
      }
      if (seg[3] === "recipients" && method === "POST") {
        if (o.kind !== "redirect" && o.kind !== "forward") throw fail(409, "conflict", "Only a redirect or a forward has recipients to change");
        const to = ((B.to as string[]) ?? []).map((x) => x.trim()).filter(Boolean);
        if (!to.length) throw fail(400, "invalid_request", "to: Add at least one address");
        const bad = to.find((x) => !EMAIL.test(x));
        if (bad) throw fail(400, "invalid_request", `to: “${bad}” isn't an email address`);
        o.to = to;
        o.status = "waiting";
        o.errorClass = undefined;
        o.error = undefined;
        o.nextAttemptAt = iso(this.ctx.now() + MIN);
        return done();
      }
      if (seg[3] === "restore" && method === "POST") {
        o.status = "restored";
        o.nextAttemptAt = undefined;
        return done();
      }
      return undefined;
    }
    return undefined;
  }

  attention(): number {
    let n = 0;
    for (const o of this.outbound.values()) if (o.status === "needs_attention") n++;
    return n;
  }

  // ── POST /rules/test

  private test(B: Record<string, unknown>) {
    const rule = {
      query: String(B.query ?? ""),
      mailboxIds: (B.mailboxIds as ID[]) ?? [],
      conditions: (B.conditions as RuleCondition[]) ?? [],
      exceptions: (B.exceptions as RuleCondition[]) ?? [],
      match: (B.match as "all" | "any") ?? "all",
      actions: (B.actions as Rule["actions"]) ?? {},
      steps: (B.steps as RuleStep[]) ?? [],
    };
    const problem = validateRuleFields(rule);
    if (problem) throw this.ctx.error(400, "invalid_request", problem);
    const recent = this.recent(rule.mailboxIds);
    const actions: RuleTestAction[] = [...legacyActions(rule, this.folderName), ...rule.steps.map((st) => ({ action: st.type as RuleActivityAction, summary: stepSummary(st, this.folderName) }))].map((a) => ({
      ...a,
      outcome: "simulated",
    }));
    const messages: RuleTestMessage[] = recent.map((m) => {
      let v = evaluateRule(rule, m);
      if (v !== false && rule.query.trim() && !this.ctx.queryMatches(m, rule.query)) v = false;
      return {
        messageId: m.id,
        threadId: m.threadId,
        mailboxId: m.mailboxId,
        subject: m.subject,
        from: m.from,
        date: m.date,
        matched: v === true,
        ...(v === "unknown" ? { undecided: true } : {}),
        actions: v === true ? actions : [],
      };
    });
    return { messages, scanned: messages.length, count: messages.filter((m) => m.matched).length, sample: [] };
  }

  // ── activity

  private activityPage(q: Query) {
    const rule = q.get("ruleId");
    const mb = q.get("mailboxId");
    const msg = q.get("messageId");
    const outcomes = (q.get("outcome") ?? "").split(",").filter(Boolean);
    const list = this.activity.filter((a) => (!rule || a.ruleId === rule) && (!mb || a.mailboxId === mb) && (!msg || a.messageId === msg) && (!outcomes.length || outcomes.includes(a.outcome)));
    return page(list, q);
  }

  private undo(id: ID): RuleActivity {
    const a = this.activity.find((x) => x.id === id);
    if (!a) throw this.ctx.error(404, "not_found", "Activity not found");
    if (a.undoneAt) return a;
    if (!a.undoable) throw this.ctx.error(409, "conflict", "This can't be undone. The message was moved or deleted since.");
    // Every fifth undo in the demo is refused by the "provider", to show that case.
    if (a.subject.length % 5 === 0) throw this.ctx.error(502, "provider_error", "The mail provider refused the change.");
    a.undoneAt = iso(this.ctx.now());
    a.undoable = false;
    return a;
  }

  // ── alerts

  private updateChannels(input: AlertChannelsInput): AlertChannels {
    const c = this.channels;
    if (input.ntfy) {
      const { token, ...rest } = input.ntfy;
      if (rest.server !== undefined && rest.server && !/^https?:\/\//i.test(rest.server)) throw this.ctx.error(400, "invalid_request", "ntfy.server: Enter a web address that starts with https://");
      c.ntfy = { ...c.ntfy, ...rest, tokenConfigured: token === undefined ? c.ntfy.tokenConfigured : !!token };
    }
    if (input.discord) {
      const { webhookUrl, ...rest } = input.discord;
      if (webhookUrl && !/^https:\/\/(discord(app)?\.com)\/api\/webhooks\//i.test(webhookUrl)) throw this.ctx.error(400, "invalid_request", "discord.webhookUrl: Paste the webhook address from Discord");
      c.discord = { ...c.discord, ...rest, webhookConfigured: webhookUrl === undefined ? c.discord.webhookConfigured : !!webhookUrl };
    }
    if (input.gotify) {
      const { token, ...rest } = input.gotify;
      if (rest.server !== undefined && rest.server && !/^https?:\/\//i.test(rest.server)) throw this.ctx.error(400, "invalid_request", "gotify.server: Enter a web address that starts with https://");
      c.gotify = { ...c.gotify, ...rest, tokenConfigured: token === undefined ? c.gotify.tokenConfigured : !!token };
    }
    return c;
  }

  private testChannel(ch: AlertChannelKind) {
    if (ch === "ntfy") return this.channels.ntfy.topic ? { ok: true } : { ok: false, error: "Add a topic first." };
    if (ch === "discord") return this.channels.discord.webhookConfigured ? { ok: true } : { ok: false, error: "Add the webhook address first." };
    if (ch === "gotify") return this.channels.gotify.server && this.channels.gotify.tokenConfigured ? { ok: true } : { ok: false, error: "Add the server and an app token first." };
    throw this.ctx.error(400, "invalid_request", "channel: Unknown channel");
  }

  /** PATCH /rules/{id}: validate, and switch to test when the first sending step is added without a mode. */
  prepareUpdate(prev: Rule, patch: Record<string, unknown>): void {
    const next = { ...prev, ...(patch as Partial<Rule>) };
    const problem = validateRuleFields(next);
    if (problem) throw this.ctx.error(400, "invalid_request", problem);
    const sends = (steps: RuleStep[] = []) => steps.some((s) => RULE_SENDING_STEPS.includes(s.type));
    if (patch.steps && patch.mode === undefined && !sends(prev.steps) && sends(patch.steps as RuleStep[])) patch.mode = "test";
  }

  prepareCreate(input: Record<string, unknown>): void {
    const problem = validateRuleFields(input as Partial<Rule>);
    if (problem) throw this.ctx.error(400, "invalid_request", problem);
  }
}

function page<T extends { id: ID }>(list: T[], q: Query): { items: T[]; nextCursor?: string } {
  const limit = Math.min(200, Math.max(1, Number(q.get("limit") ?? 50) || 50));
  const cursor = q.get("cursor");
  const start = cursor ? list.findIndex((x) => x.id === cursor) + 1 : 0;
  const items = list.slice(start, start + limit);
  const more = start + limit < list.length;
  return more ? { items, nextCursor: items[items.length - 1]!.id } : { items };
}

function emlFor(m: Pick<Message, "from" | "to" | "subject" | "date" | "messageIdHeader">, text: string): string {
  const addr = (a: Address) => (a.name ? `"${a.name}" <${a.email}>` : a.email);
  return [
    `From: ${addr(m.from)}`,
    `To: ${m.to.map(addr).join(", ")}`,
    `Subject: ${m.subject}`,
    `Date: ${new Date(m.date).toUTCString()}`,
    `Message-ID: ${m.messageIdHeader}`,
    "MIME-Version: 1.0",
    "Content-Type: text/plain; charset=utf-8",
    "",
    text,
    "",
  ].join("\r\n");
}
