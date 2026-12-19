/**
 * FakeHub: rule triggers and Quick Steps validation, "Switching to Postern" import, server filters,
 * out-of-office and calendar invites (batches 2I and 2J). Shaped like the Hub's answers, so the
 * web UI can be built and looked at in the demo (`?demo=1`) and tested without a Hub.
 */
import {
  QUICK_STEP_ICONS,
  RULE_SENDING_STEPS,
  type CalendarInvite,
  type ErrorCode,
  type Folder,
  type ID,
  type InviteActionResult,
  type InviteConflicts,
  type Mailbox,
  type Message,
  type OutOfOffice,
  type OutOfOfficeInput,
  type Rule,
  type RuleCondition,
  type RuleImportFormat,
  type RuleImportRequest,
  type RuleImportResult,
  type RuleInput,
  type RuleStep,
  type ServerFilterList,
} from "@postern/protocol";

type Err = (status: number, code: ErrorCode, message: string) => Error;

const HOUR = 3600_000;
const MIN = 60_000;
const iso = (ms: number) => new Date(ms).toISOString();

// ───────────────────────────── triggers and Quick Steps ──

/**
 * Checks the trigger fields of a rule about to be saved (mirrors the Hub's messages) and tidies
 * them: fields that don't belong to the trigger are dropped. Returns "field: message" or null.
 */
export function checkTrigger(next: Partial<Rule> & Record<string, unknown>, rules: Iterable<Rule>, selfId?: ID): string | null {
  const trigger = next.trigger ?? "newMail";
  if (!["newMail", "periodic", "manual", "send"].includes(trigger)) return "trigger: Choose when the rule runs";
  if (trigger === "periodic") {
    const iv = next.intervalMinutes ?? 60;
    if (!Number.isInteger(iv) || iv < 15 || iv > 10080) return "intervalMinutes: Choose between 15 minutes and a week (10080 minutes)";
    next.intervalMinutes = iv;
    if ((next.folderIds ?? []).length > 50) return "folderIds: Choose at most 50 folders";
  } else {
    delete next.intervalMinutes;
    if (next.folderIds?.length) return "folderIds: Only rules that run every so often look in folders";
    delete next.folderIds;
  }
  if (trigger !== "manual" || next.quickStep === null) delete next.quickStep;
  const qs = next.quickStep;
  if (qs) {
    if (qs.shortcut !== undefined && (!Number.isInteger(qs.shortcut) || qs.shortcut < 1 || qs.shortcut > 9)) return "quickStep.shortcut: Choose a number from 1 to 9";
    if (qs.icon !== undefined && !(QUICK_STEP_ICONS as readonly string[]).includes(qs.icon)) return "quickStep.icon: Unknown icon";
    if (qs.shortcut) {
      for (const r of rules) {
        if (r.id !== selfId && r.trigger === "manual" && r.quickStep?.shortcut === qs.shortcut) return `quickStep.shortcut: Shortcut ${qs.shortcut} is already used by the Quick Step “${r.name}”`;
      }
    }
  }
  if (trigger === "newMail" || trigger === "send") {
    const i = (next.conditions ?? []).findIndex((c: RuleCondition) => c.kind === "age" && c.op === "older");
    if (i >= 0) return `conditions.${i}: “Older than” never matches mail as it arrives. Use it on a rule that runs every so often or when you run it`;
  }
  for (const list of ["conditions", "exceptions"] as const) {
    const items = (next[list] ?? []) as RuleCondition[];
    for (let i = 0; i < items.length; i++) {
      const c = items[i]!;
      if (c.kind === "age" && (!Number.isInteger(c.count) || c.count < 1 || c.count > 1000)) return `${list}.${i}.count: Enter a number from 1 to 1000`;
      if (c.kind === "date_range") {
        if (!c.from && !c.to) return `${list}.${i}: Choose a first or a last day`;
        if (c.from && c.to && c.to < c.from) return `${list}.${i}.to: The last day is before the first`;
      }
    }
  }
  next.trigger = trigger;
  return null;
}

/** Step types (and "delete.permanent", "category", "notify") a run over mail that's already there leaves out. */
export function notRunOnExisting(r: Pick<Rule, "actions" | "steps">): string[] {
  const out: string[] = [];
  if (r.actions?.category) out.push("category");
  if (r.actions?.notify) out.push("notify");
  for (const s of r.steps ?? []) {
    if (s.type === "delete" && s.permanent) out.push("delete.permanent");
    else if ((RULE_SENDING_STEPS as readonly string[]).includes(s.type) || ["capture", "webhook", "notifyMessage"].includes(s.type)) out.push(s.type);
  }
  return [...new Set(out)];
}

// ───────────────────────────── import ──

const MAX_IMPORT = 2 * 1024 * 1024;

function detect(content: string, filename = ""): RuleImportFormat | null {
  const name = filename.toLowerCase();
  if (name.endsWith("prefs.js") || /user_pref\(\s*"mail\.identity\./.test(content)) return "thunderbird-prefs";
  if (name.endsWith(".dat") || /^version="\d+"/m.test(content) && /^name="/m.test(content)) return "thunderbird";
  if (/<feed[\s>]/.test(content) && /apps:property/.test(content)) return "gmail";
  if (/\b(require|if|fileinto)\b/.test(content) && /[;{}]/.test(content)) return "sieve";
  return null;
}

interface Parsed {
  rules: RuleInput[];
  skipped: Array<{ name: string; reason: string }>;
  warnings: Array<{ name: string; message: string }>;
  signatures: Array<{ email: string; name?: string; html: string; applied: boolean }>;
  /** Folder paths the rules move into, by rule index (resolved later). */
  folders: Array<string | undefined>;
}

const emptyRule = (name: string): RuleInput => ({
  name,
  enabled: true,
  query: "",
  mailboxIds: [],
  conditions: [],
  exceptions: [],
  match: "all",
  mode: "test",
  actions: {},
  steps: [],
  stopProcessing: false,
  trigger: "newMail",
});

function parseGmail(content: string): Parsed {
  const out: Parsed = { rules: [], skipped: [], warnings: [], signatures: [], folders: [] };
  const entries = content.split(/<entry[\s>]/).slice(1);
  entries.forEach((e, i) => {
    const prop: Record<string, string> = {};
    for (const m of e.matchAll(/<apps:property\s+name=['"]([^'"]+)['"]\s+value=['"]([^'"]*)['"]/g)) prop[m[1]!] = m[2]!.replace(/&quot;/g, '"').replace(/&amp;/g, "&");
    const r = emptyRule(prop.label ? `Gmail: ${prop.label}` : `Gmail filter ${i + 1}`);
    if (prop.from) r.conditions!.push({ kind: "address", part: "from", op: "contains", value: prop.from });
    if (prop.to) r.conditions!.push({ kind: "address", part: "to", op: "contains", value: prop.to });
    if (prop.subject) r.conditions!.push({ kind: "text", part: "subject", op: "contains", value: prop.subject });
    if (prop.hasTheWord) r.query = prop.hasTheWord;
    if (prop.doesNotHaveTheWord) r.query = `${r.query} -${prop.doesNotHaveTheWord}`.trim();
    if (prop.hasAttachment === "true") r.conditions!.push({ kind: "has_attachments", value: true });
    let folder: string | undefined;
    if (prop.label) {
      folder = prop.label;
      if (prop.shouldArchive === "true") r.actions.moveToFolderId = "";
      else r.steps!.push({ type: "copy", folderId: "" });
    } else if (prop.shouldArchive === "true") r.actions.archive = true;
    if (prop.shouldMarkAsRead === "true") r.actions.markRead = true;
    if (prop.shouldStar === "true") r.actions.flag = true;
    if (prop.shouldTrash === "true") r.steps!.push({ type: "delete" });
    if (prop.forwardTo) r.steps!.push({ type: "forward", to: [prop.forwardTo] });
    if (prop.shouldNeverSpam === "true") out.warnings.push({ name: r.name, message: "“Never send it to Spam” has no counterpart and was left out" });
    if (prop.shouldAlwaysMarkAsImportant === "true") out.warnings.push({ name: r.name, message: "“Always mark as important” has no counterpart and was left out" });
    if (!r.conditions!.length && !r.query) {
      out.skipped.push({ name: r.name, reason: "It applies to all mail" });
      return;
    }
    if (!Object.keys(r.actions).length && !r.steps!.length) {
      out.skipped.push({ name: r.name, reason: "Nothing in it that Postern can do" });
      return;
    }
    out.rules.push(r);
    out.folders.push(folder);
  });
  return out;
}

function parseSieve(content: string): Parsed {
  const out: Parsed = { rules: [], skipped: [], warnings: [], signatures: [], folders: [] };
  let name = "";
  let n = 0;
  for (const line of content.split(/\r?\n/)) {
    const named = /^#\s*rule:\[(.+)\]/.exec(line.trim());
    if (named) {
      name = named[1]!;
      continue;
    }
    if (/^\s*vacation\b/.test(line)) {
      out.warnings.push({ name: name || "vacation", message: "Out-of-office replies are left out: set them under Settings → Out of office" });
      continue;
    }
    const m = /^\s*(?:els)?if\s+(header|address)\s+:(contains|is|matches)\s+"([^"]+)"\s+"([^"]+)"\s*\{?\s*(fileinto\s+"([^"]+)"|discard|redirect\s+"([^"]+)")?/.exec(line);
    if (!m) continue;
    n++;
    const r = emptyRule(name || `Sieve rule ${n}`);
    name = "";
    const field = m[3]!.toLowerCase();
    const value = m[4]!;
    if (field === "subject") r.conditions!.push({ kind: "text", part: "subject", op: m[2] === "is" ? "equals" : "contains", value });
    else if (field === "from" || field === "to" || field === "cc") r.conditions!.push({ kind: "address", part: field, op: m[2] === "is" ? "equals" : "contains", value });
    else r.conditions!.push({ kind: "header", name: m[3]!, op: m[2] === "is" ? "equals" : "contains", value });
    let folder: string | undefined;
    if (m[6]) {
      folder = m[6].replace(/^INBOX[./]/i, "");
      r.actions.moveToFolderId = "";
    } else if (m[5] === "discard") r.steps!.push({ type: "delete" });
    else if (m[7]) r.steps!.push({ type: "redirect", to: [m[7]] });
    else {
      out.skipped.push({ name: r.name, reason: "Nothing in it that Postern can do" });
      continue;
    }
    out.rules.push(r);
    out.folders.push(folder);
  }
  return out;
}

function parseThunderbird(content: string): Parsed {
  const out: Parsed = { rules: [], skipped: [], warnings: [], signatures: [], folders: [] };
  const blocks = content.split(/^name=/m).slice(1);
  for (const b of blocks) {
    const get = (k: string) => [...b.matchAll(new RegExp(`^${k}="([^"]*)"`, "gm"))].map((x) => x[1]!);
    const name = /^"([^"]*)"/.exec(b)?.[1] ?? "Thunderbird filter";
    const r = emptyRule(name);
    r.enabled = get("enabled")[0] !== "no";
    const type = Number(get("type")[0] ?? 17);
    if (type & 64) r.trigger = "send";
    else if (!(type & 1) && type & 16) r.trigger = "manual";
    const cond = get("condition")[0] ?? "";
    if (/^ALL$/.test(cond)) {
      out.skipped.push({ name, reason: "It applies to all mail" });
      continue;
    }
    if (/^OR /.test(cond)) r.match = "any";
    for (const m of cond.matchAll(/\((from|to|subject|cc),(contains|is|begins with|ends with),([^)]*)\)/g)) {
      const op = m[2] === "is" ? "equals" : m[2] === "begins with" ? "starts_with" : m[2] === "ends with" ? "ends_with" : "contains";
      if (m[1] === "subject") r.conditions!.push({ kind: "text", part: "subject", op, value: m[3]! });
      else r.conditions!.push({ kind: "address", part: m[1] as "from", op: op === "starts_with" || op === "ends_with" ? "contains" : op, value: m[3]! });
    }
    const age = /\(age in days,is greater than,(\d+)\)/.exec(cond);
    if (age) {
      r.conditions!.push({ kind: "age", op: "older", count: Number(age[1]), unit: "days" });
      if (r.trigger === "newMail") r.trigger = "periodic";
    }
    const actions = get("action");
    const values = get("actionValue");
    let folder: string | undefined;
    let vi = 0;
    for (const a of actions) {
      if (a === "Move to folder") {
        folder = decodeURIComponent((values[vi++] ?? "").replace(/^[a-z]+:\/\/[^/]+\//i, ""));
        r.actions.moveToFolderId = "";
      } else if (a === "Mark read") r.actions.markRead = true;
      else if (a === "Mark flagged") r.actions.flag = true;
      else if (a === "Delete") r.steps!.push({ type: "delete" });
      else if (a === "Forward") r.steps!.push({ type: "forward", to: [values[vi++] ?? ""] });
      else if (a === "AddTag" || a === "Change priority" || a === "Reply") {
        vi++;
        out.warnings.push({ name, message: `“${a}” is left out` });
      }
    }
    if (!r.conditions!.length) {
      out.skipped.push({ name, reason: "Nothing Postern can match on" });
      continue;
    }
    if (!Object.keys(r.actions).length && !r.steps!.length) {
      out.skipped.push({ name, reason: "Nothing in it that Postern can do" });
      continue;
    }
    out.rules.push(r);
    out.folders.push(folder);
  }
  return out;
}

function parsePrefs(content: string): Parsed {
  const out: Parsed = { rules: [], skipped: [], warnings: [], signatures: [], folders: [] };
  const pref = new Map<string, string>();
  for (const m of content.matchAll(/user_pref\(\s*"([^"]+)"\s*,\s*"((?:[^"\\]|\\.)*)"\s*\)/g)) pref.set(m[1]!, m[2]!.replace(/\\n/g, "\n").replace(/\\"/g, '"').replace(/\\\\/g, "\\"));
  for (const [k, email] of pref) {
    const id = /^mail\.identity\.(\w+)\.useremail$/.exec(k)?.[1];
    if (!id) continue;
    const text = pref.get(`mail.identity.${id}.htmlSigText`);
    if (!text) continue;
    const html = pref.get(`mail.identity.${id}.htmlSigFormat`) === "true" ? text : text.split("\n").map((l) => l.replace(/[&<>]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;" })[c]!)).join("<br>");
    out.signatures.push({ email, name: pref.get(`mail.identity.${id}.fullName`), html, applied: false });
  }
  return out;
}

export interface ImportContext {
  mailboxes: Mailbox[];
  folders: Folder[];
  /** Identities without a signature, by address (lower case) → set it; returns whether it was set. */
  applySignature: (email: string, html: string) => boolean;
  createFolder: (mailboxId: ID, path: string) => ID;
  createRule: (input: RuleInput) => Rule;
  error: Err;
}

/** POST /rules/import. */
export function importRules(req: RuleImportRequest, ctx: ImportContext): RuleImportResult {
  const content = req.content ?? "";
  if (content.length > MAX_IMPORT) throw ctx.error(413, "invalid_request", "The file is too big: 2 MB at most");
  if (!content.trim()) throw ctx.error(400, "invalid_request", "The file is empty");
  const format = req.format ?? detect(content, req.filename);
  if (!format) throw ctx.error(400, "invalid_request", "This doesn't look like a Gmail filter export, a Sieve script or a Thunderbird filter file");
  const parsed = format === "gmail" ? parseGmail(content) : format === "sieve" ? parseSieve(content) : format === "thunderbird" ? parseThunderbird(content) : parsePrefs(content);
  const needsMailbox = parsed.folders.some(Boolean);
  const mailbox = req.mailboxId ? ctx.mailboxes.find((m) => m.id === req.mailboxId) : ctx.mailboxes.length === 1 ? ctx.mailboxes[0] : undefined;
  if (req.mailboxId && !mailbox) throw ctx.error(404, "not_found", "Mailbox not found");
  if (needsMailbox && !mailbox) throw ctx.error(400, "invalid_request", "Choose the mailbox these rules are for: they move mail into folders");
  const created = new Map<string, ID>();
  const resolve = (path: string, ruleName: string): ID => {
    const found = ctx.folders.find((f) => f.mailboxId === mailbox!.id && (f.path.toLowerCase() === path.toLowerCase() || f.name.toLowerCase() === path.toLowerCase()));
    if (found) return found.id;
    if (req.dryRun) {
      if (!created.has(path)) parsed.warnings.push({ name: ruleName, message: `The folder “${path}” will be created` });
      created.set(path, "");
      return "";
    }
    const id = created.get(path) ?? ctx.createFolder(mailbox!.id, path);
    created.set(path, id);
    return id;
  };
  const rules: RuleInput[] = parsed.rules.map((r, i) => {
    const folder = parsed.folders[i];
    const next: RuleInput = { ...r, mailboxIds: mailbox ? [mailbox.id] : [] };
    if (folder) {
      const id = resolve(folder, r.name);
      if (r.actions.moveToFolderId !== undefined) next.actions = { ...r.actions, moveToFolderId: id };
      next.steps = (r.steps ?? []).map((s): RuleStep => (s.type === "copy" ? { ...s, folderId: id } : s));
    }
    return next;
  });
  const signatures = parsed.signatures.map((s) => ({ ...s, applied: !req.dryRun && !!req.signatures && ctx.applySignature(s.email, s.html) }));
  if (req.dryRun) return { format, rules, created: 0, skipped: parsed.skipped, warnings: parsed.warnings, signatures };
  const saved = rules.map((r) => ctx.createRule(r));
  return { format, rules: saved as unknown as RuleInput[], created: saved.length, skipped: parsed.skipped, warnings: parsed.warnings, signatures };
}

// ───────────────────────────── server filters ──

export function serverFilters(mb: Mailbox): ServerFilterList {
  switch (mb.provider) {
    case "gmail":
      if (mb.mailSettings !== "connected") return { source: "gmail", filters: [], needsPermission: true, manageUrl: "https://mail.google.com/mail/u/0/#settings/filters" };
      return {
        source: "gmail",
        manageUrl: "https://mail.google.com/mail/u/0/#settings/filters",
        filters: [
          { id: "gf_1", name: "from:(noreply@trackline.app)", summary: "From noreply@trackline.app → label Deliveries, skip Inbox", enabled: true },
          { id: "gf_2", name: "subject:(receipt)", summary: "Subject contains receipt → label Receipts", enabled: true },
          { id: "gf_3", name: "from:(@maplegrove.school)", summary: "From @maplegrove.school → star, never send to Spam", enabled: true },
        ],
      };
    case "microsoft":
      if (mb.mailSettings !== "connected") return { source: "graph", filters: [], needsPermission: true, manageUrl: "https://outlook.office.com/mail/options/mail/rules" };
      return {
        source: "graph",
        manageUrl: "https://outlook.office.com/mail/options/mail/rules",
        filters: [
          { id: "or_1", name: "GitForge notifications", summary: "From notifications@gitforge.dev → move to Dev, stop processing more rules", enabled: true },
          { id: "or_2", name: "Old newsletter", summary: "Subject contains Weekly digest → delete", enabled: false },
        ],
      };
    case "jmap":
      return { source: "jmap", manageUrl: "https://app.fastmail.com/settings/filters", filters: [{ id: "sv_1", name: "Rules", summary: "4 rules; files into Lists, Receipts", enabled: true }] };
    default:
      return { source: "none", filters: [] };
  }
}

// ───────────────────────────── out of office ──

export function oooVia(mb: Mailbox): OutOfOffice["via"] {
  return mb.provider === "gmail" ? "gmail" : mb.provider === "microsoft" ? "graph" : mb.provider === "jmap" ? "jmap" : "hub";
}

export function emptyOutOfOffice(mb: Mailbox): OutOfOffice {
  return { enabled: false, subject: "", message: "", via: oooVia(mb), active: false };
}

/** The answer of GET /mailboxes/{id}/out-of-office for what is stored. */
export function outOfOfficeView(mb: Mailbox, stored: OutOfOffice | undefined, now: number): OutOfOffice {
  const o = stored ?? emptyOutOfOffice(mb);
  const active = o.enabled && (!o.start || Date.parse(o.start) <= now) && (!o.end || Date.parse(o.end) > now);
  const needs = (mb.provider === "gmail" || mb.provider === "microsoft") && mb.mailSettings !== "connected";
  return { ...o, via: oooVia(mb), active, ...(needs ? { needsPermission: true } : {}) };
}

/** PUT: validated like the Hub. Throws a 400 with the message the apps show. */
export function setOutOfOffice(mb: Mailbox, input: OutOfOfficeInput, err: Err): OutOfOffice {
  const bad = (m: string) => err(400, "invalid_request", m);
  for (const k of ["start", "end"] as const) if (input[k] && Number.isNaN(Date.parse(input[k]!))) throw bad(`${k}: This date can't be read`);
  if (input.start && input.end && Date.parse(input.end) <= Date.parse(input.start)) throw bad("end: The end must be after the start");
  if (input.enabled && !(input.message ?? "").trim()) throw bad("message: Write the message people get");
  if ((input.subject ?? "").length > 300) throw bad("subject: Use at most 300 characters");
  if ((input.message ?? "").length > 20_000) throw bad("message: Use at most 20,000 characters");
  return {
    enabled: !!input.enabled,
    ...(input.start ? { start: input.start } : {}),
    ...(input.end ? { end: input.end } : {}),
    subject: mb.provider === "microsoft" ? "" : (input.subject ?? "").trim(),
    message: input.message ?? "",
    ...(mb.provider === "microsoft" && input.externalMessage ? { externalMessage: input.externalMessage } : {}),
    ...(input.contactsOnly && (mb.provider === "gmail" || mb.provider === "microsoft") ? { contactsOnly: true } : {}),
    via: oooVia(mb),
    active: false,
  };
}

// ───────────────────────────── calendar invites ──

function calendarState(mb: Mailbox | undefined): InviteActionResult["calendar"] {
  if (!mb?.calendar) return "unsupported";
  return mb.calendar === "connected" ? "updated" : "not_connected";
}

export function inviteConflicts(m: Message, mb: Mailbox | undefined): InviteConflicts {
  if (!m.invite) throw new Error("no invite");
  if (!mb?.calendar) return { calendar: "unsupported", conflicts: [], dayEvents: [] };
  if (mb.calendar !== "connected") return { calendar: "not_connected", conflicts: [], dayEvents: [] };
  const start = Date.parse(m.invite.start);
  const dayStart = new Date(start);
  dayStart.setHours(0, 0, 0, 0);
  const d0 = dayStart.getTime();
  const dayEvents = [
    { start: iso(d0 + 9 * HOUR), end: iso(d0 + 9 * HOUR + 30 * MIN), allDay: false, summary: "Stand-up" },
    { start: iso(start - 30 * MIN), end: iso(start + 30 * MIN), allDay: false, summary: "Hiring sync with Amara" },
    { start: iso(d0 + 17 * HOUR), end: iso(d0 + 18 * HOUR), allDay: false, summary: "Gym" },
  ];
  // The design review overlaps a meeting; other invites are free.
  const busy = /design review/i.test(m.invite.summary);
  return {
    calendar: "connected",
    conflicts: busy ? [{ start: dayEvents[1]!.start, end: dayEvents[1]!.end, allDay: false, summary: "Hiring sync with Amara", status: "busy" }] : [],
    dayEvents: busy ? dayEvents : dayEvents.filter((_, i) => i !== 1),
  };
}

export function respondResult(mb: Mailbox | undefined, invite: CalendarInvite, status: "accepted" | "tentative" | "declined", sendResponse = true): InviteActionResult {
  const mine = !!mb && invite.organizer?.email.toLowerCase() === mb.email.toLowerCase();
  return { status, sent: sendResponse && !mine, calendar: calendarState(mb) };
}

export function removeEventResult(mb: Mailbox | undefined): InviteActionResult {
  return { sent: false, calendar: calendarState(mb) };
}

const icsDate = (s: string) => s.replace(/[-:]/g, "").replace(/\.\d{3}/, "");
const icsText = (s: string) => s.replace(/\\/g, "\\\\").replace(/;/g, "\\;").replace(/,/g, "\\,").replace(/\r?\n/g, "\\n");

/** GET /messages/{id}/invite.ics */
export function inviteIcs(invite: CalendarInvite, now: number): string {
  const lines = [
    "BEGIN:VCALENDAR",
    "VERSION:2.0",
    "PRODID:-//Postern//Demo//EN",
    `METHOD:${invite.method}`,
    "BEGIN:VEVENT",
    `UID:${invite.uid}`,
    `DTSTAMP:${icsDate(iso(now))}`,
    invite.allDay ? `DTSTART;VALUE=DATE:${invite.start.slice(0, 10).replace(/-/g, "")}` : `DTSTART:${icsDate(invite.start)}`,
    ...(invite.end ? [invite.allDay ? `DTEND;VALUE=DATE:${invite.end.slice(0, 10).replace(/-/g, "")}` : `DTEND:${icsDate(invite.end)}`] : []),
    `SUMMARY:${icsText(invite.summary)}`,
    ...(invite.location ? [`LOCATION:${icsText(invite.location)}`] : []),
    ...(invite.description ? [`DESCRIPTION:${icsText(invite.description)}`] : []),
    ...(invite.rrule ? [`RRULE:${invite.rrule}`] : []),
    ...(invite.recurrenceId ? [`RECURRENCE-ID:${icsDate(invite.recurrenceId)}`] : []),
    ...(invite.organizer ? [`ORGANIZER;CN=${icsText(invite.organizer.name ?? invite.organizer.email)}:mailto:${invite.organizer.email}`] : []),
    ...invite.attendees.map((a) => `ATTENDEE;CN=${icsText(a.name ?? a.email)};PARTSTAT=${a.status.toUpperCase()}:mailto:${a.email}`),
    ...(invite.method === "CANCEL" ? ["STATUS:CANCELLED"] : []),
    "END:VEVENT",
    "END:VCALENDAR",
    "",
  ];
  return lines.join("\r\n");
}
