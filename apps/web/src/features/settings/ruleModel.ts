import { ApiError, isValidEmail } from "@postern/core";
import {
  RULE_DEFAULT_REDIRECT_PREFIX,
  RULE_SENDING_STEPS,
  RULE_TERMINAL_STEPS,
  QUICK_STEP_ICONS,
  type FlagColor,
  type ID,
  type QuickStepIcon,
  type QuickStepOptions,
  type RuleTrigger,
  type InboxCategory,
  type Rule,
  type RuleActions,
  type RuleCondition,
  type RuleConditionKind,
  type RuleInput,
  type RuleMode,
  type RuleStep,
  type RuleStepType,
  type RuleTestRequest,
} from "@postern/protocol";
import { FLAG_COLOR_NAMES } from "../../lib/colorNames";
import { readable, serverSentence } from "../../lib/errors";
import { currentLanguage, getLocale, N_, plural, t } from "../../lib/i18n";

/**
 * The rule builder's model (Settings → Rules → rule editor). No React here (tested in
 * test/rules.test.ts).
 *
 * The editor shows one list under "Then": the older actions (archive, tag, move…) and the newer
 * steps (redirect, capture, webhook…) side by side. On the wire they stay apart: older actions go
 * into `actions`, steps into `steps` in the order shown. Conditions and actions carry a local key
 * so a row keeps its field values and its error while rows are added or removed around it.
 */

// ───────────────────────────── the editor's state ──

/** The older actions, one row each (a rule can tag with several tags: one row per tag). */
export type LegacyAction =
  | { type: "archive" }
  | { type: "markRead" }
  | { type: "flag" }
  | { type: "color"; color: FlagColor }
  | { type: "trash" }
  | { type: "spam" }
  | { type: "addTag"; tagId: ID }
  | { type: "move"; folderId: ID }
  | { type: "category"; category: InboxCategory }
  | { type: "notify"; notify: "always" | "never" };
export type LegacyType = LegacyAction["type"];
export type ThenAction = LegacyAction | RuleStep;
export type ThenType = ThenAction["type"];

export interface ThenItem {
  key: string;
  a: ThenAction;
}
export interface ConditionItem {
  key: string;
  c: RuleCondition;
}

export interface RuleDraft {
  name: string;
  enabled: boolean;
  query: string;
  mailboxIds: ID[];
  conditions: ConditionItem[];
  exceptions: ConditionItem[];
  match: "all" | "any";
  mode: RuleMode;
  /** The person picked Live or Test themselves: adding a sending step no longer changes it. */
  modeTouched: boolean;
  then: ThenItem[];
  stopProcessing: boolean;
  /** When the rule runs (Runs: new mail, every so often, after sending, when I run it). */
  trigger: RuleTrigger;
  /** periodic: minutes between runs. */
  intervalMinutes: number;
  /** periodic: the folders it looks in (empty = each mailbox's Inbox). */
  folderIds: ID[];
  /** manual: Quick Step options. */
  quickStep: QuickStepOptions;
}

const LEGACY_TYPES: readonly LegacyType[] = ["archive", "markRead", "flag", "color", "trash", "spam", "addTag", "move", "category", "notify"];
export const isLegacy = (a: ThenAction): a is LegacyAction => (LEGACY_TYPES as readonly string[]).includes(a.type);
export const isStep = (a: ThenAction): a is RuleStep => !isLegacy(a);

/** Older actions that take the message out of its folder. The Hub counts them together as one. */
const LEGACY_LOCATION: readonly LegacyType[] = ["archive", "trash", "spam", "move"];
export const isTerminal = (a: ThenAction): boolean => (isLegacy(a) ? LEGACY_LOCATION.includes(a.type) : RULE_TERMINAL_STEPS.includes(a.type));
export const isSending = (a: ThenAction): boolean => isStep(a) && RULE_SENDING_STEPS.includes(a.type);

let keySeq = 0;
export const newKey = (): string => `k${++keySeq}`;
const keyed = (c: RuleCondition): ConditionItem => ({ key: newKey(), c });

const NEW_TRIGGER = { trigger: "newMail" as RuleTrigger, intervalMinutes: 60, folderIds: [] as ID[], quickStep: { toolbar: true } as QuickStepOptions };

export function draftFromRule(rule: Rule | null): RuleDraft {
  if (!rule) {
    return { name: "", enabled: true, query: "", mailboxIds: [], conditions: [keyed(defaultCondition("address"))], exceptions: [], match: "all", mode: "live", modeTouched: false, then: [], stopProcessing: false, ...NEW_TRIGGER };
  }
  return {
    trigger: rule.trigger ?? "newMail",
    intervalMinutes: rule.intervalMinutes ?? 60,
    folderIds: [...(rule.folderIds ?? [])],
    quickStep: rule.quickStep ? { ...rule.quickStep } : { toolbar: false },
    name: rule.name,
    enabled: rule.enabled,
    query: rule.query,
    mailboxIds: [...rule.mailboxIds],
    conditions: (rule.conditions ?? []).map(keyed),
    exceptions: (rule.exceptions ?? []).map(keyed),
    match: rule.match ?? "all",
    mode: rule.mode ?? "live",
    modeTouched: true,
    then: [...legacyItems(rule.actions ?? {}), ...(rule.steps ?? []).map((a) => ({ key: newKey(), a }))],
    stopProcessing: rule.stopProcessing,
  };
}

function legacyItems(a: RuleActions): ThenItem[] {
  const out: LegacyAction[] = [];
  if (a.archive) out.push({ type: "archive" });
  if (a.moveToFolderId) out.push({ type: "move", folderId: a.moveToFolderId });
  if (a.trash) out.push({ type: "trash" });
  if (a.spam) out.push({ type: "spam" });
  if (a.markRead) out.push({ type: "markRead" });
  if (a.flag) out.push({ type: "flag" });
  if (a.color !== undefined && a.color !== null) out.push({ type: "color", color: a.color });
  for (const tagId of a.addTagIds ?? []) out.push({ type: "addTag", tagId });
  if (a.category) out.push({ type: "category", category: a.category });
  if (a.notify) out.push({ type: "notify", notify: a.notify });
  return out.map((x) => ({ key: newKey(), a: x }));
}

export function actionsFromDraft(d: Pick<RuleDraft, "then">): RuleActions {
  const a: RuleActions = {};
  for (const { a: x } of d.then) {
    if (!isLegacy(x)) continue;
    switch (x.type) {
      case "addTag":
        if (x.tagId) a.addTagIds = [...(a.addTagIds ?? []), x.tagId].filter((v, i, all) => all.indexOf(v) === i);
        break;
      case "move":
        if (x.folderId) a.moveToFolderId = x.folderId;
        break;
      case "color":
        a.color = x.color;
        break;
      case "category":
        a.category = x.category;
        break;
      case "notify":
        a.notify = x.notify;
        break;
      default:
        a[x.type] = true;
    }
  }
  return a;
}

export function stepsFromDraft(d: Pick<RuleDraft, "then">): RuleStep[] {
  return d.then.map((i) => i.a).filter(isStep).map(cleanStep);
}

/** Trims what was typed; leaves out optional fields that are empty. */
function cleanStep(s: RuleStep): RuleStep {
  switch (s.type) {
    case "redirect":
      return { type: "redirect", to: cleanList(s.to), ...(s.subjectPrefix !== undefined ? { subjectPrefix: s.subjectPrefix } : {}), ...(s.from === "original" ? { from: "original" as const } : {}) };
    case "forward": {
      const comment = s.comment?.trim();
      return { type: "forward", to: cleanList(s.to), ...(comment ? { comment } : {}), ...(s.asAttachment ? { asAttachment: true } : {}), ...(s.keepSentCopy === false ? { keepSentCopy: false } : {}) };
    }
    case "reply":
      return { type: "reply", text: s.text.trim(), ...(s.keepSentCopy === false ? { keepSentCopy: false } : {}) };
    case "webhook":
      return { type: "webhook", url: s.url.trim() };
    case "notifyMessage": {
      const message = s.message?.trim();
      return { type: "notifyMessage", ...(message ? { message } : {}), ...(s.alertChannels ? { alertChannels: true } : {}) };
    }
    case "delete":
      return s.permanent ? { type: "delete", permanent: true } : { type: "delete" };
    default:
      return s;
  }
}

const cleanList = (to: string[]) => to.map((x) => x.trim()).filter(Boolean);

function cleanCondition(c: RuleCondition): RuleCondition {
  switch (c.kind) {
    case "address":
    case "text":
      return { ...c, value: c.value.trim() };
    case "header":
      return c.op === "exists" || c.op === "not_exists" ? { kind: "header", name: c.name.trim(), op: c.op } : { kind: "header", name: c.name.trim(), op: c.op, value: (c.value ?? "").trim() };
    case "received_time":
      return { ...c, days: [...c.days].sort((a, b) => a - b) };
    default:
      return c;
  }
}

/** "New Quick Step…": a rule that runs only when started by hand, shown in the toolbar, with no condition. */
export function draftForQuickStep(): RuleDraft {
  return { ...draftFromRule(null), conditions: [], trigger: "manual", quickStep: { toolbar: true, icon: "bolt" } };
}

/**
 * Switch the trigger. A rule run by hand needs no condition: the empty first condition of a new
 * rule goes away. A Quick Step's options stay in the draft but are only sent for manual rules.
 */
export function withTrigger(d: RuleDraft, trigger: RuleTrigger): RuleDraft {
  const untouched = d.conditions.length === 1 && d.conditions[0]!.c.kind === "address" && !d.conditions[0]!.c.value;
  return { ...d, trigger, conditions: trigger === "manual" && untouched ? [] : d.conditions };
}

/** The trigger fields as the Hub wants them: only those of the chosen trigger. */
function triggerFields(d: RuleDraft): Pick<RuleInput, "trigger" | "intervalMinutes" | "folderIds" | "quickStep"> {
  switch (d.trigger) {
    case "periodic":
      return { trigger: "periodic", intervalMinutes: d.intervalMinutes, folderIds: d.folderIds };
    case "manual": {
      const qs: QuickStepOptions = { toolbar: d.quickStep.toolbar };
      if (d.quickStep.shortcut) qs.shortcut = d.quickStep.shortcut;
      if (d.quickStep.icon) qs.icon = d.quickStep.icon;
      return { trigger: "manual", quickStep: qs };
    }
    default:
      return { trigger: d.trigger };
  }
}

/** What is sent to the Hub when the rule is saved. */
export function ruleInputFromDraft(d: RuleDraft): RuleInput {
  return {
    ...triggerFields(d),
    name: d.name.trim(),
    enabled: d.enabled,
    query: d.query.trim(),
    mailboxIds: d.mailboxIds,
    conditions: d.conditions.map((x) => cleanCondition(x.c)),
    exceptions: d.exceptions.map((x) => cleanCondition(x.c)),
    match: d.match,
    mode: d.mode,
    actions: actionsFromDraft(d),
    steps: stepsFromDraft(d),
    stopProcessing: d.stopProcessing,
  };
}

/** What "Test against recent mail" sends. Steps that aren't filled in yet are left out, so the test still runs. */
export function testRequestFromDraft(d: RuleDraft): RuleTestRequest {
  const problems = Object.keys(draftProblems(d));
  const then = d.then.filter((i) => !problems.some((k) => k.startsWith(`then.${i.key}.`) || k === `then.${i.key}`));
  const { query, mailboxIds, conditions, exceptions, match, mode, actions, steps, stopProcessing, trigger } = ruleInputFromDraft({ ...d, then });
  return { query, mailboxIds, conditions, exceptions, match, mode, actions, steps, stopProcessing, trigger } as RuleTestRequest;
}

// ───────────────────────────── defaults ──

export const CONDITION_KINDS: readonly RuleConditionKind[] = ["address", "text", "header", "has_attachments", "size", "received_time", "age", "date_range", "is_reply", "is_automated"];

/** "Older than" never matches mail as it arrives: only rules that look at mail already there may use it. */
export const olderAllowed = (trigger: RuleTrigger): boolean => trigger === "periodic" || trigger === "manual";

const today = (): string => {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
};

export function defaultCondition(kind: RuleConditionKind, trigger: RuleTrigger = "newMail"): RuleCondition {
  switch (kind) {
    case "age":
      return olderAllowed(trigger) ? { kind, op: "older", count: 30, unit: "days" } : { kind, op: "newer", count: 7, unit: "days" };
    case "date_range":
      return { kind, from: today() };
    case "address":
      return { kind, part: "from", op: "contains", value: "" };
    case "text":
      return { kind, part: "subject", op: "contains", value: "" };
    case "header":
      return { kind, name: "", op: "contains", value: "" };
    case "has_attachments":
      return { kind, value: true };
    case "size":
      return { kind, op: "gt", kb: 1024 };
    case "received_time":
      return { kind, days: [1, 2, 3, 4, 5], from: "18:00", to: "08:00" };
    case "is_reply":
      return { kind, value: true };
    case "is_automated":
      return { kind, value: true };
  }
}

/** The "Add a step" menu, in the order shown. */
export const THEN_TYPES: readonly ThenType[] = [
  "archive",
  "move",
  "copy",
  "spam",
  "delete",
  "capture",
  "markRead",
  "markUnread",
  "flag",
  "unflag",
  "color",
  "addTag",
  "category",
  "notify",
  "notifyMessage",
  "redirect",
  "forward",
  "reply",
  "webhook",
];

export function defaultAction(type: ThenType, ctx: { tagId?: ID; folderId?: ID } = {}): ThenAction {
  switch (type) {
    case "addTag":
      return { type, tagId: ctx.tagId ?? "" };
    case "move":
      return { type, folderId: ctx.folderId ?? "" };
    case "category":
      return { type, category: "notifications" };
    case "color":
      return { type, color: 0 };
    case "notify":
      return { type, notify: "always" };
    case "redirect":
      return { type, to: [""], subjectPrefix: RULE_DEFAULT_REDIRECT_PREFIX };
    case "forward":
      return { type, to: [""] };
    case "reply":
      return { type, text: "" };
    case "copy":
      return { type, folderId: ctx.folderId ?? "" };
    case "delete":
      return { type };
    case "webhook":
      return { type, url: "" };
    case "notifyMessage":
      return { type };
    default:
      return { type } as ThenAction;
  }
}

/** Kinds that can appear only once in a rule (tags can repeat: one row per tag). */
const REPEATABLE: readonly ThenType[] = ["addTag", "copy", "forward", "webhook"];

/**
 * Steps a trigger leaves out, with the words the Hub writes in the activity log. Rules over mail
 * that's already there (every so often) don't send, call out or delete for good; rules on mail
 * you sent don't redirect, capture, reply or delete for good.
 */
export function stepSkippedBy(trigger: RuleTrigger, a: ThenAction): string | null {
  if (trigger === "periodic") {
    if (a.type === "category" || a.type === "notify") return t("Only for mail as it arrives");
    if (["redirect", "forward", "reply", "capture", "webhook", "notifyMessage"].includes(a.type) || (a.type === "delete" && a.permanent)) return t("Doesn't run on mail that's already there");
  }
  if (trigger === "send" && (["redirect", "capture", "reply"].includes(a.type) || (a.type === "delete" && a.permanent))) return t("Doesn't run on mail you sent");
  return null;
}

/**
 * Why a step can't be added right now, or null when it can. A step that is already there and
 * can't repeat is "already" (the menu leaves it out).
 */
export function cannotAdd(d: Pick<RuleDraft, "then">, type: ThenType): null | "already" | "terminal" | "conflict" {
  const types = d.then.map((i) => i.a.type);
  if (!REPEATABLE.includes(type) && types.includes(type)) return "already";
  const probe = defaultAction(type);
  if (isTerminal(probe) && d.then.some((i) => isTerminal(i.a))) return "terminal";
  if ((type === "markRead" && types.includes("markUnread")) || (type === "markUnread" && types.includes("markRead"))) return "conflict";
  if ((type === "flag" && types.includes("unflag")) || (type === "unflag" && types.includes("flag"))) return "conflict";
  return null;
}

/** The step that takes the message out of its folder, if there is one. */
export function terminalItem(d: Pick<RuleDraft, "then">): ThenItem | undefined {
  return d.then.find((i) => isTerminal(i.a));
}

/**
 * Add a step. The first step that sends mail switches a rule to Test, unless Live or Test was
 * picked by hand: the Hub does the same, and the editor says why.
 */
export function addAction(d: RuleDraft, a: ThenAction): RuleDraft {
  const then = [...d.then, { key: newKey(), a }];
  const firstSend = isSending(a) && !d.then.some((i) => isSending(i.a));
  return { ...d, then, mode: firstSend && !d.modeTouched ? "test" : d.mode };
}

export const hasSendingStep = (d: Pick<RuleDraft, "then">): boolean => d.then.some((i) => isSending(i.a));

/** Hub-only steps: devices never run them while the Hub is away. */
export const HUB_ONLY: readonly ThenType[] = ["redirect", "forward", "reply", "capture", "webhook", "notifyMessage"];

// ───────────────────────────── problems, by field ──

/**
 * Field keys used on screen: "name", "query", "match", "then",
 * "conditions.<key>.value", "exceptions.<key>", "then.<key>.to", … (`<key>` is the row's local key).
 */
export type FieldErrors = Record<string, string>;

const REGEX_OK = (v: string) => {
  try {
    new RegExp(v, "i");
    return true;
  } catch {
    return false;
  }
};

function conditionProblems(list: "conditions" | "exceptions", item: ConditionItem, out: FieldErrors): void {
  const p = `${list}.${item.key}`;
  const c = item.c;
  switch (c.kind) {
    case "address":
    case "text":
      if (!c.value.trim()) out[`${p}.value`] = t("Enter something to look for.");
      else if (c.value.length > 500) out[`${p}.value`] = t("Use at most 500 characters.");
      else if (c.op === "regex" && !REGEX_OK(c.value)) out[`${p}.value`] = t("This pattern isn't valid.");
      break;
    case "header":
      if (!c.name.trim()) out[`${p}.name`] = t("Enter a header name.");
      if (c.op !== "exists" && c.op !== "not_exists") {
        if (!(c.value ?? "").trim()) out[`${p}.value`] = t("Enter something to look for.");
        else if (c.op === "regex" && !REGEX_OK(c.value ?? "")) out[`${p}.value`] = t("This pattern isn't valid.");
      }
      break;
    case "size":
      if (!(c.kb >= 1 && c.kb <= 1_000_000)) out[`${p}.kb`] = t("Enter a size between 1 and 1,000,000 KB.");
      break;
    case "received_time":
      if (!c.days.length) out[`${p}.days`] = t("Pick at least one day.");
      if (!/^\d\d:\d\d$/.test(c.from)) out[`${p}.from`] = t("Enter a time.");
      if (!/^\d\d:\d\d$/.test(c.to)) out[`${p}.to`] = t("Enter a time.");
      break;
    case "age":
      if (!(Number.isInteger(c.count) && c.count >= 1 && c.count <= 1000)) out[`${p}.count`] = t("Enter a number from 1 to 1000.");
      break;
    case "date_range":
      if (!c.from && !c.to) out[`${p}.from`] = t("Choose a first or a last day.");
      else if (c.from && c.to && c.to < c.from) out[`${p}.to`] = t("The last day is before the first.");
      break;
    default:
      break;
  }
}

function actionProblems(item: ThenItem, out: FieldErrors): void {
  const p = `then.${item.key}`;
  const a = item.a;
  switch (a.type) {
    case "redirect":
    case "forward": {
      const to = cleanList(a.to);
      if (!to.length) out[`${p}.to`] = t("Add at least one address.");
      else if (to.length > 5) out[`${p}.to`] = t("Use at most 5 addresses.");
      else {
        const bad = to.find((x) => !isValidEmail(x));
        if (bad) out[`${p}.to`] = t("“{email}” isn't an email address.", { email: bad });
      }
      break;
    }
    case "reply":
      if (!a.text.trim()) out[`${p}.text`] = t("Write the reply.");
      else if (a.text.length > 10_000) out[`${p}.text`] = t("Use at most 10,000 characters.");
      break;
    case "webhook":
      if (!/^https?:\/\/\S+$/i.test(a.url.trim())) out[`${p}.url`] = t("Enter a web address that starts with https://");
      break;
    case "copy":
      if (!a.folderId) out[`${p}.folderId`] = t("Pick a folder.");
      break;
    case "move":
      if (!a.folderId) out[`${p}.folderId`] = t("Pick a folder.");
      break;
    case "addTag":
      if (!a.tagId) out[`${p}.tagId`] = t("Pick a tag.");
      break;
    default:
      break;
  }
}

/** Everything that keeps the rule from being saved, before asking the Hub. */
export function draftProblems(d: RuleDraft): FieldErrors {
  const out: FieldErrors = {};
  if (!d.name.trim()) out.name = t("Give the rule a name.");
  if (d.trigger !== "manual" && !d.query.trim() && !d.conditions.length) out.conditions = t("Add a condition, or a search under Advanced.");
  if (d.trigger === "periodic" && !(Number.isInteger(d.intervalMinutes) && d.intervalMinutes >= 15 && d.intervalMinutes <= 10080)) out.intervalMinutes = t("Choose between 15 minutes and a week.");
  if (d.trigger === "periodic" && d.folderIds.length > 50) out.folderIds = t("Choose at most 50 folders.");
  if (!olderAllowed(d.trigger)) {
    for (const c of d.conditions) if (c.c.kind === "age" && c.c.op === "older") out[`conditions.${c.key}.op`] = t("“Older than” never matches mail as it arrives. Use it on a rule that runs every so often or when you run it.");
  }
  if (d.conditions.length > 20) out.conditions = t("Use at most 20 conditions.");
  if (d.exceptions.length > 20) out.exceptions = t("Use at most 20 exceptions.");
  for (const c of d.conditions) conditionProblems("conditions", c, out);
  for (const c of d.exceptions) conditionProblems("exceptions", c, out);
  if (!d.then.length) out.then = t("Add at least one step.");
  else if (stepsFromDraft(d).length > 10) out.then = t("Use at most 10 of the newer steps.");
  for (const i of d.then) actionProblems(i, out);
  const terminals = d.then.filter((i) => isTerminal(i.a));
  // The older location actions count as one together (the Hub picks one of them).
  const counted = terminals.filter((i) => isStep(i.a)).length + (terminals.some((i) => isLegacy(i.a)) ? 1 : 0);
  if (counted > 1) out.then = t("Only one step can take the message out of its folder. Keep one of: {list}.", { list: terminals.map((i) => thenLabel(i.a.type)).join(", ") });
  const types = d.then.map((i) => i.a.type);
  if (types.includes("markRead") && types.includes("markUnread")) out.then = t("“Mark as read” and “Mark as unread” can't be used together.");
  if (types.includes("flag") && types.includes("unflag")) out.then = t("“Star” and “Remove star” can't be used together.");
  return out;
}

/** Only the condition rows: enough to try the rule on recent mail before it is complete. */
export function testable(d: RuleDraft): boolean {
  if (!d.query.trim() && !d.conditions.length) return false;
  const p = draftProblems(d);
  return !Object.keys(p).some((k) => k.startsWith("conditions.") || k.startsWith("exceptions."));
}

// ───────────────────────────── errors from the Hub ──

/** A Hub validation error: "conditions.0.value: must not be empty" → its path and its message. */
export function parseFieldError(e: unknown): { path: string; message: string } | null {
  if (!(e instanceof ApiError) || e.status !== 400) return null;
  const m = /^([a-zA-Z]+(?:\.[a-zA-Z0-9_]+)*):\s*(.+)$/s.exec(e.message.trim());
  if (!m) return null;
  return { path: m[1]!, message: serverSentence(m[2]) ?? t("Check this field.") };
}

/**
 * The on-screen field for a Hub path. Steps are numbered among steps only (older actions are not
 * counted); unknown or out-of-range paths fall back to the section ("conditions", "then", …).
 */
export function fieldKeyForPath(d: RuleDraft, path: string): string {
  const [head, idx, ...rest] = path.split(".");
  const tail = rest.length ? `.${rest.join(".")}` : "";
  if (head === "conditions" || head === "exceptions") {
    const item = idx !== undefined ? d[head][Number(idx)] : undefined;
    return item ? `${head}.${item.key}${tail}` : head;
  }
  if (head === "steps") {
    const steps = d.then.filter((i) => isStep(i.a));
    const item = idx !== undefined && /^\d+$/.test(idx) ? steps[Number(idx)] : undefined;
    return item ? `then.${item.key}${tail}` : "then";
  }
  if (head === "actions") return "then";
  if (head === "name" || head === "query" || head === "mailboxIds" || head === "match" || head === "mode" || head === "intervalMinutes" || head === "folderIds" || head === "trigger") return head;
  if (head === "quickStep") return idx === "shortcut" ? "quickStep.shortcut" : "quickStep";
  return "form";
}

/** First error for a row or field: exact key, then anything under it. */
export function errorAt(errors: FieldErrors, key: string): string | undefined {
  if (errors[key]) return errors[key];
  const k = Object.keys(errors).find((x) => x.startsWith(`${key}.`));
  return k ? errors[k] : undefined;
}

// ───────────────────────────── words ──

export const CONDITION_LABEL: Record<RuleConditionKind, string> = {
  address: N_("Address"),
  text: N_("Text"),
  header: N_("Header"),
  has_attachments: N_("Attachments"),
  size: N_("Size"),
  received_time: N_("Time received"),
  age: N_("Age"),
  date_range: N_("Date received"),
  is_reply: N_("Is a reply"),
  is_automated: N_("Sent automatically"),
};

export const AGE_UNITS = ["hours", "days", "weeks", "months"] as const;
export type AgeUnit = (typeof AGE_UNITS)[number];
const AGE_UNIT_WORDS: Record<AgeUnit, [string, string]> = {
  hours: [N_("{n} hour"), N_("{n} hours")],
  days: [N_("{n} day"), N_("{n} days")],
  weeks: [N_("{n} week"), N_("{n} weeks")],
  months: [N_("{n} month"), N_("{n} months")],
};
/** "3 weeks", "1 day" in the app's language. */
export const ageText = (count: number, unit: AgeUnit): string => plural(count, AGE_UNIT_WORDS[unit][0], AGE_UNIT_WORDS[unit][1]);
/** Unit names for a picker (the plural form, as in "older than 30 [days]"). */
export const AGE_UNIT_LABEL: Record<AgeUnit, string> = { hours: N_("hours"), days: N_("days"), weeks: N_("weeks"), months: N_("months") };

/** A "YYYY-MM-DD" day as the app's language writes it ("9 Jan 2027"). */
export function dayText(day: string): string {
  const [y, m, dd] = day.split("-").map(Number);
  if (!y || !m || !dd) return day;
  return new Date(y, m - 1, dd).toLocaleDateString(getLocale(), { day: "numeric", month: "short", year: "numeric" });
}

// ───────────────────────────── triggers ──

export const TRIGGERS: readonly RuleTrigger[] = ["newMail", "periodic", "send", "manual"];
const TRIGGER_LABEL: Record<RuleTrigger, string> = {
  newMail: N_("When new mail arrives"),
  periodic: N_("Every so often"),
  send: N_("When I send mail"),
  manual: N_("When I run it"),
};
export const triggerLabel = (tr: RuleTrigger): string => t(TRIGGER_LABEL[tr]);

/** The intervals the editor offers, in minutes. */
export const INTERVALS: readonly number[] = [15, 30, 60, 120, 360, 720, 1440, 10080];

/** "15 minutes", "2 hours", "1 day", "1 week"; other values in minutes, hours or days. */
export function intervalText(min: number): string {
  if (min % 10080 === 0) return plural(min / 10080, "{n} week", "{n} weeks");
  if (min % 1440 === 0) return plural(min / 1440, "{n} day", "{n} days");
  if (min % 60 === 0) return plural(min / 60, "{n} hour", "{n} hours");
  return plural(min, "{n} minute", "{n} minutes");
}

/** The small label in the rule list: "Every 6 hours", "Quick Step", "When I send mail"; nothing for new mail. */
export function triggerChip(r: Pick<Rule, "trigger" | "intervalMinutes" | "quickStep">): string | null {
  switch (r.trigger) {
    case "periodic":
      return t("Every {interval}", { interval: intervalText(r.intervalMinutes ?? 60) });
    case "manual":
      return r.quickStep ? t("Quick Step") : triggerLabel("manual");
    case "send":
      return triggerLabel("send");
    default:
      return null;
  }
}

/** Activity log: what started a rule, in words (nothing for new mail, the usual case). */
const ACTIVITY_TRIGGER_LABEL: Record<string, string> = {
  existingMail: N_("Mail I already had"),
  aged: N_("Grew old enough"),
  periodic: N_("Every so often"),
  manual: N_("When I ran it"),
  send: N_("When I sent mail"),
};
export function activityTriggerLabel(trigger: string | undefined): string | null {
  const l = trigger ? ACTIVITY_TRIGGER_LABEL[trigger] : undefined;
  return l ? t(l) : null;
}

// ───────────────────────────── Quick Steps ──

export { QUICK_STEP_ICONS };
export type { QuickStepIcon };

/** Manual rules that are on, in rule order: the Quick Steps menu and the command palette. */
export function quickSteps(rules: readonly Rule[]): Rule[] {
  return rules.filter((r) => r.trigger === "manual" && r.enabled).sort((a, b) => a.sortOrder - b.sortOrder);
}

/** The Quick Step another rule already gives this shortcut, if any. */
export function shortcutOwner(rules: readonly Rule[], shortcut: number, selfId?: ID): Rule | undefined {
  return rules.find((r) => r.id !== selfId && r.trigger === "manual" && r.quickStep?.shortcut === shortcut);
}

/**
 * The Quick Step number a key press asks for: ⌃⌘1–9 on a Mac, Ctrl+Shift+1–9 elsewhere. The
 * digit is read from the key's position (`code`), since Shift turns "1" into "!" on most layouts.
 */
export function quickStepKey(e: Pick<KeyboardEvent, "code" | "key" | "ctrlKey" | "metaKey" | "shiftKey" | "altKey">, mac: boolean): number | null {
  if (e.altKey) return null;
  if (mac ? !(e.ctrlKey && e.metaKey && !e.shiftKey) : !(e.ctrlKey && e.shiftKey && !e.metaKey)) return null;
  const m = /^(?:Digit|Numpad)([1-9])$/.exec(e.code ?? "") ?? /^([1-9])$/.exec(e.key ?? "");
  return m ? Number(m[1]) : null;
}

/** The shortcut as a key combo for the keycap display (`Keys`): ⌃⌘3 on a Mac, Ctrl Shift 3 elsewhere. */
export const quickStepCombo = (n: number, mac: boolean): string => (mac ? `ctrl+mod+${n}` : `mod+shift+${n}`);

/** How the shortcut is written on this computer: "⌃⌘3" or "Ctrl+Shift+3". */
export const quickStepKeyLabel = (n: number, mac: boolean): string => (mac ? `⌃⌘${n}` : `Ctrl+Shift+${n}`);

/** What a run did, in one sentence ("Done: ran on 3 conversations."). */
export function runResultText(name: string, res: { matched: number; simulated?: boolean; notRun?: string[] }): string {
  let s = res.simulated
    ? plural(res.matched, "{name} is in Test: it would have run on {n} conversation. Nothing was changed.", "{name} is in Test: it would have run on {n} conversations. Nothing was changed.").replace("{name}", name)
    : plural(res.matched, "{name}: ran on {n} conversation.", "{name}: ran on {n} conversations.").replace("{name}", name);
  if (res.notRun?.length) s += " " + t("Didn't run: {steps}.", { steps: res.notRun.map(notRunLabel).join(", ") });
  return s;
}

/** What "Run on folder…" leaves out, said before it starts (the same list the Hub answers in notRun). */
export function notRunOnFolder(r: Pick<Rule, "actions" | "steps">): string[] {
  const out: string[] = [];
  if (r.actions?.category) out.push("category");
  if (r.actions?.notify) out.push("notify");
  for (const st of r.steps ?? []) {
    if (st.type === "delete" && st.permanent) out.push("delete.permanent");
    else if (["redirect", "forward", "reply", "capture", "webhook", "notifyMessage"].includes(st.type)) out.push(st.type);
  }
  return [...new Set(out)];
}

/** A step name from RuleRunResult.notRun ("forward", "delete.permanent", "category") in words. */
export function notRunLabel(x: string): string {
  if (x === "delete.permanent") return t("Delete for good");
  if (x === "category") return t("Inbox tab");
  if (x === "notify") return t("Notify me");
  return x in THEN_LABEL ? thenLabel(x as ThenType) : x;
}

export const ADDRESS_PART_LABEL = { from: N_("From"), to: N_("To"), cc: N_("Cc"), reply_to: N_("Reply-To"), any_recipient: N_("To or Cc") } as const;
export const ADDRESS_OP_LABEL = { contains: N_("contains"), not_contains: N_("doesn't contain"), equals: N_("is"), domain: N_("is at domain"), regex: N_("matches pattern") } as const;
export const TEXT_PART_LABEL = { subject: N_("Subject"), body: N_("Message text"), attachment_name: N_("Attachment name") } as const;
export const TEXT_OP_LABEL = { contains: N_("contains"), not_contains: N_("doesn't contain"), equals: N_("is"), starts_with: N_("starts with"), ends_with: N_("ends with"), regex: N_("matches pattern") } as const;
export const HEADER_OP_LABEL = { exists: N_("is present"), not_exists: N_("is missing"), contains: N_("contains"), equals: N_("is"), regex: N_("matches pattern") } as const;
export const WEEKDAYS = [N_("Sun"), N_("Mon"), N_("Tue"), N_("Wed"), N_("Thu"), N_("Fri"), N_("Sat")] as const;

const THEN_LABEL: Record<ThenType, string> = {
  archive: N_("Archive"),
  move: N_("Move to folder"),
  copy: N_("Copy to folder"),
  trash: N_("Move to Trash"),
  spam: N_("Move to Spam"),
  delete: N_("Delete"),
  capture: N_("Capture"),
  markRead: N_("Mark as read"),
  markUnread: N_("Mark as unread"),
  flag: N_("Star"),
  unflag: N_("Remove star"),
  color: N_("Color the mail"),
  addTag: N_("Tag"),
  category: N_("Inbox tab"),
  notify: N_("Notify me"),
  notifyMessage: N_("Send a notification"),
  redirect: N_("Redirect"),
  forward: N_("Forward"),
  reply: N_("Reply automatically"),
  webhook: N_("Call a web address"),
};
export const thenLabel = (type: ThenType): string => t(THEN_LABEL[type]);

const THEN_HINT: Partial<Record<ThenType, string>> = {
  archive: N_("Skip the Inbox."),
  capture: N_("Keep a copy on your Hub and take it out of the mailbox."),
  delete: N_("Move to Trash, or delete for good."),
  redirect: N_("Send it on unchanged, then take it out of the mailbox."),
  forward: N_("Send a copy to someone else."),
  reply: N_("Answer the sender with a fixed text."),
  webhook: N_("Tell another service that mail arrived."),
  notifyMessage: N_("A notification with your own text."),
  notify: N_("Always or never notify for this mail."),
  category: N_("Put it in an Inbox tab."),
  color: N_("Color its row in the mail list."),
};
export const thenHint = (type: ThenType): string | undefined => (THEN_HINT[type] ? t(THEN_HINT[type]) : undefined);

const q = (v: string) => (currentLanguage() === "de" ? `„${v}“` : `“${v}”`);
const yesNo = (v: boolean, yes: string, no: string) => t(v ? yes : no);

/** One condition as a short phrase: "From is at domain “acme.com”". */
export function conditionText(c: RuleCondition): string {
  switch (c.kind) {
    case "address":
      return `${t(ADDRESS_PART_LABEL[c.part])} ${t(ADDRESS_OP_LABEL[c.op])} ${q(c.value)}`;
    case "text":
      return `${t(TEXT_PART_LABEL[c.part])} ${t(TEXT_OP_LABEL[c.op])} ${q(c.value)}`;
    case "header":
      return c.op === "exists" || c.op === "not_exists" ? `${c.name} ${t(HEADER_OP_LABEL[c.op])}` : `${c.name} ${t(HEADER_OP_LABEL[c.op])} ${q(c.value ?? "")}`;
    case "has_attachments":
      return yesNo(c.value, N_("Has attachments"), N_("Has no attachments"));
    case "size":
      return c.op === "gt" ? t("Larger than {kb} KB", { kb: c.kb }) : t("Smaller than {kb} KB", { kb: c.kb });
    case "received_time": {
      const days = c.days.length === 7 ? t("any day") : c.days.map((d) => t(WEEKDAYS[d] ?? "")).join(", ");
      return t("Received {days}, {from} to {to}", { days, from: c.from, to: c.to });
    }
    case "is_reply":
      return yesNo(c.value, N_("Is a reply"), N_("Is not a reply"));
    case "is_automated":
      return yesNo(c.value, N_("Sent automatically"), N_("Not sent automatically"));
    case "age":
      return c.op === "older" ? t("Older than {age}", { age: ageText(c.count, c.unit) }) : t("Newer than {age}", { age: ageText(c.count, c.unit) });
    case "date_range":
      if (c.from && c.to) return t("Received from {from} to {to}", { from: dayText(c.from), to: dayText(c.to) });
      if (c.from) return t("Received on or after {from}", { from: dayText(c.from) });
      return t("Received on or before {to}", { to: dayText(c.to ?? "") });
  }
}

/** A condition after the first in a sentence: "and has no attachments" (header names keep their case). */
const inPhrase = (c: RuleCondition): string => {
  const s = conditionText(c);
  return c.kind === "header" ? s : s.charAt(0).toLowerCase() + s.slice(1);
};

/** The line under a rule in the list: what it matches. */
export function ruleMatchText(r: Pick<Rule, "query" | "conditions" | "exceptions" | "match">): string {
  const parts: string[] = [];
  const conds = r.conditions ?? [];
  if (conds.length) parts.push(conds.map((c, i) => (i ? inPhrase(c) : conditionText(c))).join(r.match === "any" ? t(" or ") : t(" and ")));
  if (r.query.trim()) parts.push(conds.length ? t("search {q}", { q: r.query.trim() }) : r.query.trim());
  let s = parts.join(t(" and "));
  const ex = r.exceptions ?? [];
  if (ex.length) s += `${t(", except ")}${ex.map(inPhrase).join(t(" or "))}`;
  return s;
}

export const STEP_TYPES_ALL: readonly RuleStepType[] = ["redirect", "forward", "reply", "capture", "copy", "delete", "markUnread", "unflag", "webhook", "notifyMessage"];

// ───────────────────────────── pages beyond the editor ──

/** The Hub has the endpoint in its protocol but not built yet (501 not_implemented). */
export function isNotImplemented(e: unknown): boolean {
  return e instanceof ApiError && (e.code === "not_implemented" || e.status === 501);
}

/**
 * Why an undo didn't work, in words. `final`: it never will (409: not reversible, or the message
 * is gone), so the Undo button goes away. A refusal by the mail provider (502) can be tried again.
 */
export function undoFailure(e: unknown): { text: string; final: boolean } {
  if (e instanceof ApiError && e.status === 409) {
    return { text: t("This can't be undone any more. The message was probably moved or deleted since."), final: true };
  }
  if (e instanceof ApiError && e.status === 502) {
    return { text: t("Your mail provider refused the change, so nothing was undone. Try again in a few minutes."), final: false };
  }
  if (e instanceof ApiError && e.status === 404) return { text: t("This entry isn't in the activity log any more."), final: true };
  if (isNotImplemented(e)) return { text: t("Your Hub can't undo this yet."), final: true };
  return { text: readable(e instanceof Error ? e.message : null) && e instanceof ApiError && e.status < 500 ? readable(e.message)! : t("That wasn't undone. Try again."), final: false };
}

export const OUTCOME_LABEL = { done: N_("Done"), simulated: N_("Simulated"), skipped: N_("Skipped"), failed: N_("Failed") } as const;

/** What the Hub wrote about one step in the activity log or a test (English), in the app's language. */
export function activitySummary(summary: string): string {
  const withTail: Array<[string, (v: string) => string]> = [
    ["Redirect to ", (to) => t("Redirect to {to}", { to })],
    ["Forward as attachment to ", (to) => t("Forward as attachment to {to}", { to })],
    ["Forward to ", (to) => t("Forward to {to}", { to })],
    ["Call webhook ", (host) => t("Call webhook {host}", { host })],
    ["Add tag ", (tag) => t("Add tag {tag}", { tag })],
    ["Set category ", (category) => t("Set category {category}", { category })],
  ];
  const color = /^Color (\w+)$/.exec(summary);
  if (color) {
    const name = FLAG_COLOR_NAMES.find((n) => n.toLowerCase() === color[1]);
    if (name) return t("Color the mail: {color}", { color: t(name) });
  }
  for (const [prefix, say] of withTail) if (summary.startsWith(prefix)) return say(summary.slice(prefix.length));
  return t(FIXED_SUMMARIES[summary as keyof typeof FIXED_SUMMARIES] ?? summary);
}

const FIXED_SUMMARIES = {
  Archive: N_("Archive"),
  "Mark as read": N_("Mark as read"),
  Flag: N_("Flag"),
  "Move to Trash": N_("Move to Trash"),
  "Move to Spam": N_("Move to Spam"),
  "Move to folder": N_("Move to folder"),
  "Don't notify": N_("Don't notify"),
  "Always notify": N_("Always notify"),
  "Send automatic reply": N_("Send automatic reply"),
  "Capture (keep on the Hub)": N_("Capture (keep on the Hub)"),
  "Copy to folder": N_("Copy to folder"),
  "Delete permanently": N_("Delete permanently"),
  "Mark as unread": N_("Mark as unread"),
  "Clear flag": N_("Clear flag"),
  "Send notification": N_("Send notification"),
  "Check the rule's conditions": N_("Check the rule's conditions"),
} as const;
