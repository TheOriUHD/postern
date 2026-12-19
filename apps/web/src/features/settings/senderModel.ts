import type { ID, Sender } from "@postern/protocol";
import { N_ } from "../../lib/i18n";

/**
 * Settings → Senders (W-037): which senders have something set, how the list is searched and
 * filtered, and what a change says. No React here (tested in test/senders.test.ts).
 *
 * One name per thing, as in the conversation view: "VIP", "Blocked", "Always show images", and
 * for the Screener "Let in" / "Screened out".
 */

export type SenderFilter = "all" | "vip" | "blocked" | "images" | "screened";

/** The Screener's decision for a sender, or null when there is none (never asked, or still waiting). */
export function screenDecision(s: Pick<Sender, "screening">): "allow" | "block" | null {
  return s.screening === "allowed" ? "allow" : s.screening === "blocked" ? "block" : null;
}

/** True when anything is set for this sender: it belongs on the Senders page. */
export function hasSetting(s: Sender): boolean {
  return s.vip || s.blocked || s.allowImages || screenDecision(s) !== null;
}

export function matchesFilter(s: Sender, filter: SenderFilter): boolean {
  switch (filter) {
    case "vip":
      return s.vip;
    case "blocked":
      return s.blocked;
    case "images":
      return s.allowImages;
    case "screened":
      return screenDecision(s) !== null;
    default:
      return true;
  }
}

/** Every word of the query must appear in the address (case does not matter). */
export function matchesQuery(s: Pick<Sender, "email">, query: string): boolean {
  const email = s.email.toLowerCase();
  return query
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean)
    .every((w) => email.includes(w));
}

/**
 * The rows to show, by address. `keep`: senders changed on this visit stay on the list after
 * their last setting is cleared, so the row (and its focus, and a way to set it back) does not
 * vanish under the pointer.
 */
export function visibleSenders(all: Iterable<Sender>, opts: { query?: string; filter?: SenderFilter; keep?: ReadonlySet<ID> } = {}): Sender[] {
  const { query = "", filter = "all", keep } = opts;
  const out: Sender[] = [];
  for (const s of all) {
    if (!hasSetting(s) && !keep?.has(s.id)) continue;
    if (!matchesFilter(s, filter) || !matchesQuery(s, query)) continue;
    out.push(s);
  }
  return out.sort((a, b) => a.email.localeCompare(b.email, "en", { sensitivity: "base" }) || a.id.localeCompare(b.id));
}

/** How many senders have something set, per filter (for the filter labels). */
export function filterCounts(all: Iterable<Sender>): Record<SenderFilter, number> {
  const n: Record<SenderFilter, number> = { all: 0, vip: 0, blocked: 0, images: 0, screened: 0 };
  for (const s of all) {
    if (!hasSetting(s)) continue;
    n.all++;
    if (s.vip) n.vip++;
    if (s.blocked) n.blocked++;
    if (s.allowImages) n.images++;
    if (screenDecision(s)) n.screened++;
  }
  return n;
}

/**
 * Senders fetched from the Hub that the local copy should take: new ones, and newer ones.
 * A sender changed here a moment ago (its change still on the way) is newer locally and kept.
 */
export function sendersToTake(local: ReadonlyMap<ID, Sender>, fetched: readonly Sender[]): Sender[] {
  return fetched.filter((s) => {
    const mine = local.get(s.id);
    return !mine || Date.parse(s.updatedAt) > Date.parse(mine.updatedAt);
  });
}

/** A change on the Senders page. */
export type SenderChange =
  | { kind: "vip"; on: boolean }
  | { kind: "blocked"; on: boolean }
  | { kind: "images"; on: boolean }
  | { kind: "screen"; decision: "allow" | "block" };

/** What the toast says after a change (an English template with {email}; translated by the caller). */
export function changeMessage(change: SenderChange): string {
  switch (change.kind) {
    case "vip":
      return change.on ? N_("{email} is now a VIP") : N_("{email} is no longer a VIP");
    case "blocked":
      return change.on ? N_("Blocked {email}. Their mail goes to Spam from now on.") : N_("Unblocked {email}. Their mail comes to your Inbox again.");
    case "images":
      return change.on ? N_("Images from {email} are always shown") : N_("Images from {email} are no longer shown by themselves");
    case "screen":
      return change.decision === "allow" ? N_("{email} can reach your Inbox") : N_("{email} is screened out");
  }
}

/** The change that takes `change` back, for a sender as it was before it. */
export function inverseChange(change: SenderChange, before: Sender): SenderChange | null {
  switch (change.kind) {
    case "vip":
      return { kind: "vip", on: before.vip };
    case "blocked":
      return { kind: "blocked", on: before.blocked };
    case "images":
      return { kind: "images", on: before.allowImages };
    case "screen": {
      // The Screener can't forget a decision, only take the other one.
      const was = screenDecision(before);
      return was && was !== change.decision ? { kind: "screen", decision: was } : change.decision === "block" ? { kind: "screen", decision: "allow" } : null;
    }
  }
}

/** "Clear" on a row: everything that can be switched off (a Screener decision can only be changed). */
export function clearChanges(s: Sender): SenderChange[] {
  const out: SenderChange[] = [];
  if (s.vip) out.push({ kind: "vip", on: false });
  if (s.blocked) out.push({ kind: "blocked", on: false });
  if (s.allowImages) out.push({ kind: "images", on: false });
  return out;
}
