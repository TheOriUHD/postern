import type { ID, Mailbox, OutOfOffice, OutOfOfficeInput } from "@postern/protocol";
import { N_, t } from "../../lib/i18n";

/**
 * Out of office (Settings → Out of office, the banner in the mail list). No React here (tested in
 * test/out-of-office.test.ts).
 */

/** The form's state: dates as the browser's date-time fields hold them ("2027-01-09T09:00", local time). */
export interface OooDraft {
  enabled: boolean;
  start: string;
  end: string;
  subject: string;
  message: string;
  externalMessage: string;
  contactsOnly: boolean;
}

const pad = (n: number) => String(n).padStart(2, "0");

/** An ISO instant → the value of an <input type="datetime-local"> in local time. */
export function toLocalInput(iso: string | undefined): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** The value of a datetime-local field (local time) → an ISO instant, or undefined when empty. */
export function fromLocalInput(v: string): string | undefined {
  if (!v) return undefined;
  const d = new Date(v);
  return Number.isNaN(d.getTime()) ? undefined : d.toISOString();
}

export function oooDraft(o: OutOfOffice): OooDraft {
  return {
    enabled: o.enabled,
    start: toLocalInput(o.start),
    end: toLocalInput(o.end),
    subject: o.subject ?? "",
    message: o.message ?? "",
    externalMessage: o.externalMessage ?? "",
    contactsOnly: !!o.contactsOnly,
  };
}

/** What PUT sends: only the fields this provider has. */
export function oooInput(d: OooDraft, via: OutOfOffice["via"]): OutOfOfficeInput {
  const start = fromLocalInput(d.start);
  const end = fromLocalInput(d.end);
  return {
    enabled: d.enabled,
    ...(start ? { start } : {}),
    ...(end ? { end } : {}),
    subject: via === "graph" ? "" : d.subject.trim(),
    message: d.message,
    ...(via === "graph" && d.externalMessage.trim() ? { externalMessage: d.externalMessage } : {}),
    ...((via === "gmail" || via === "graph") && d.contactsOnly ? { contactsOnly: true } : {}),
  };
}

/** Problems before asking the Hub, by field. */
export function oooProblems(d: OooDraft): Partial<Record<keyof OooDraft, string>> {
  const out: Partial<Record<keyof OooDraft, string>> = {};
  if (d.enabled && !d.message.trim()) out.message = t("Write the message people get.");
  const s = fromLocalInput(d.start);
  const e = fromLocalInput(d.end);
  if (s && e && Date.parse(e) <= Date.parse(s)) out.end = t("The end must be after the start.");
  if (d.subject.length > 300) out.subject = t("Use at most 300 characters.");
  if (d.message.length > 20_000) out.message = t("Use at most 20,000 characters.");
  return out;
}

const VIA: Record<OutOfOffice["via"], string> = {
  gmail: N_("Runs at Gmail"),
  graph: N_("Runs at Outlook"),
  jmap: N_("Runs at your mail provider"),
  sieve: N_("Runs at your mail provider (Sieve)"),
  hub: N_("Postern's Hub answers for this mailbox (it has no out-of-office of its own)"),
};
export const viaText = (via: OutOfOffice["via"]): string => t(VIA[via]);

/** "Only my contacts" (Gmail) / "Only my organisation" (Outlook); null where the provider has no such choice. */
export function contactsOnlyLabel(via: OutOfOffice["via"]): string | null {
  if (via === "gmail") return t("Only people in my contacts");
  if (via === "graph") return t("Only people in my organisation");
  return null;
}

// ───────────────────────────── what is on (for the banner) ──

type Listener = () => void;
let state = new Map<ID, OutOfOffice>();
const listeners = new Set<Listener>();
let loadedAt = 0;

export function rememberOutOfOffice(mailboxId: ID, o: OutOfOffice | null): void {
  // A new map each time, so React sees the change (useSyncExternalStore compares by reference).
  state = new Map(state);
  if (o) state.set(mailboxId, o);
  else state.delete(mailboxId);
  for (const l of listeners) l();
}

export function subscribeOutOfOffice(l: Listener): () => void {
  listeners.add(l);
  return () => listeners.delete(l);
}

export const outOfOfficeSnapshot = (): ReadonlyMap<ID, OutOfOffice> => state;

/** Loaded at most every 10 minutes (the banner asks when the mail screen opens). */
export function outOfOfficeStale(now = Date.now()): boolean {
  return now - loadedAt > 10 * 60_000;
}
export function markOutOfOfficeLoaded(now = Date.now()): void {
  loadedAt = now;
}

/** Mailboxes whose out-of-office is answering now, with when it ends. */
export function activeOutOfOffice(mailboxes: readonly Mailbox[], map: ReadonlyMap<ID, OutOfOffice>): Array<{ mailbox: Mailbox; until?: string }> {
  const out: Array<{ mailbox: Mailbox; until?: string }> = [];
  for (const mb of mailboxes) {
    const o = map.get(mb.id);
    if (o?.active) out.push({ mailbox: mb, until: o.end });
  }
  return out;
}
