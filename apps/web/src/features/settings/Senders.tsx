import type { CommandInput } from "@postern/core";
import type { ID, Sender } from "@postern/protocol";
import { Ban, Crown, Image, Search } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { toast } from "sonner";
import { useCollection } from "../../app/hooks";
import { useMC } from "../../app/session";
import { cx, Segmented } from "../../components/ui";
import { formatCount, t } from "../../lib/i18n";
import { dropUndo, pushUndo } from "../../lib/undo";
import { Empty, LoadError, Page, Section, useLoad, useReloadWhenHubBack } from "./common";
import { changeMessage, clearChanges, filterCounts, inverseChange, screenDecision, sendersToTake, visibleSenders, type SenderChange, type SenderFilter } from "./senderModel";

const TOAST_ID = "sender-change";
const UNDO_MS = 6000;

function commandFor(email: string, c: SenderChange): CommandInput {
  switch (c.kind) {
    case "vip":
      return { type: "sender.vip", email, vip: c.on };
    case "blocked":
      return { type: "sender.block", email, blocked: c.on };
    case "images":
      return { type: "sender.allowImages", email, allow: c.on };
    case "screen":
      return { type: "sender.screen", email, decision: c.decision };
  }
}

/**
 * Changes a sender (one or several settings at once), says so, and offers Undo — the toast
 * button and Z / ⌘Z do the same thing, once. Commands go through the outbox like the
 * conversation view's, so they apply at once here and on the Hub when it answers.
 */
function useSenderChanges(onChanged: (id: ID) => void) {
  const mc = useMC();
  return (s: Sender, changes: SenderChange[], message: string) => {
    if (!changes.length) return;
    const before = { ...s };
    for (const c of changes) mc.outbox.enqueue(commandFor(s.email, c), { undoable: false });
    onChanged(s.id);
    const back = changes
      .map((c) => inverseChange(c, before))
      .filter((c): c is SenderChange => c !== null)
      .reverse();
    if (!back.length) {
      toast(message, { id: TOAST_ID, duration: 3000 });
      return;
    }
    const undoId = `sender:${s.id}:${Date.now()}`;
    let undone = false;
    const undo = () => {
      if (undone) return;
      undone = true;
      dropUndo(undoId);
      toast.dismiss(TOAST_ID);
      for (const c of back) mc.outbox.enqueue(commandFor(s.email, c), { undoable: false });
    };
    pushUndo({ id: undoId, label: message, undo });
    toast(message, { id: TOAST_ID, duration: UNDO_MS, action: { label: t("Undo"), onClick: undo } });
  };
}

function Toggle({ on, label, icon, onToggle, describe }: { on: boolean; label: string; icon: React.ReactNode; onToggle: () => void; describe: string }) {
  return (
    <button type="button" className={cx("btn btn-sm sender-toggle", on && "is-on")} aria-pressed={on} aria-label={describe} onClick={onToggle}>
      {icon}
      {label}
    </button>
  );
}

function SenderRow({ s, change }: { s: Sender; change: (s: Sender, changes: SenderChange[], message: string) => void }) {
  const say = (c: SenderChange) => t(changeMessage(c), { email: s.email });
  const one = (c: SenderChange) => change(s, [c], say(c));
  const decision = screenDecision(s);
  const clear = clearChanges(s);
  const states = [s.vip && t("VIP"), s.blocked && t("Blocked"), s.allowImages && t("Always show images"), decision === "allow" && t("Let in"), decision === "block" && t("Screened out")].filter(Boolean);
  return (
    <li className="set-row sender-row">
      <div className="set-row-text">
        <div className="set-row-label sender-email">{s.email}</div>
        <div className="set-row-desc">{states.length ? states.join(" · ") : t("Nothing set")}</div>
      </div>
      <div className="set-row-control sender-controls" role="group" aria-label={t("Settings for {email}", { email: s.email })}>
        <Toggle on={s.vip} label={t("VIP")} icon={<Crown aria-hidden />} describe={t("VIP: {email}", { email: s.email })} onToggle={() => one({ kind: "vip", on: !s.vip })} />
        <Toggle on={s.blocked} label={t("Blocked")} icon={<Ban aria-hidden />} describe={t("Blocked: {email}", { email: s.email })} onToggle={() => one({ kind: "blocked", on: !s.blocked })} />
        <Toggle on={s.allowImages} label={t("Always show images")} icon={<Image aria-hidden />} describe={t("Always show images from {email}", { email: s.email })} onToggle={() => one({ kind: "images", on: !s.allowImages })} />
        {decision && (
          <button type="button" className="btn btn-sm" onClick={() => one({ kind: "screen", decision: decision === "allow" ? "block" : "allow" })}>
            {decision === "allow" ? t("Screen out") : t("Let in")}
          </button>
        )}
        {clear.length > 0 && (
          <button type="button" className="btn btn-sm btn-ghost" aria-label={t("Clear VIP, Blocked and Always show images for {email}", { email: s.email })} onClick={() => change(s, clear, t("Cleared the settings for {email}", { email: s.email }))}>
            {t("Clear")}
          </button>
        )}
      </div>
    </li>
  );
}

/** Settings → Senders (W-037): everyone marked VIP, blocked, with images always shown, or decided in the Screener. */
export function SenderSettings() {
  const mc = useMC();
  const senders = useCollection("sender");
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<SenderFilter>("all");
  // Rows changed on this visit stay until the page is left, also once nothing is set any more.
  const [keep, setKeep] = useState<ReadonlySet<ID>>(() => new Set());
  const change = useSenderChanges((id) => setKeep((k) => (k.has(id) ? k : new Set(k).add(id))));

  // The synced copy is shown at once; the Hub's list is asked for too, and newer entries taken.
  const load = useLoad(() => mc.api.senders.list(), [mc]);
  useReloadWhenHubBack(load.reload);
  const took = useRef<unknown>(null);
  useEffect(() => {
    if (!load.data || took.current === load.data) return;
    took.current = load.data;
    const fresh = sendersToTake(mc.store.all("sender"), load.data.senders ?? []);
    if (fresh.length) mc.store.transaction(() => fresh.forEach((s) => mc.store.upsert("sender", s)));
  }, [load.data, mc]);

  const counts = useMemo(() => filterCounts(senders.values()), [senders]);
  const rows = useMemo(() => visibleSenders(senders.values(), { query, filter, keep }), [senders, query, filter, keep]);
  const known = counts.all > 0 || keep.size > 0;
  const label = (text: string, n: number) => (n ? `${text} ${formatCount(n)}` : text);

  return (
    <Page title={t("Senders")} description={t("People you marked as VIP, blocked, or whose images are always shown, and your Screener decisions. Change or clear them here.")}>
      <Section>
        <div className="sender-tools">
          <label className="sender-search">
            <Search aria-hidden />
            <input type="search" className="input input-sm" placeholder={t("Search senders")} aria-label={t("Search senders")} value={query} onChange={(e) => setQuery(e.target.value)} />
          </label>
          <Segmented
            label={t("Show")}
            value={filter}
            onChange={setFilter}
            options={[
              { value: "all", label: t("All") },
              { value: "vip", label: label(t("VIP"), counts.vip) },
              { value: "blocked", label: label(t("Blocked"), counts.blocked) },
              { value: "images", label: label(t("Always show images"), counts.images) },
              { value: "screened", label: label(t("Screener"), counts.screened) },
            ]}
          />
        </div>
        {load.error != null && (
          <LoadError what={known ? t("the newest list from your Hub") : t("your senders")} error={load.error} onRetry={load.reload} />
        )}
        {!known && load.loading && !load.error ? (
          <div className="set-row" aria-busy>
            <span className="spinner" role="status" aria-label={t("Loading")} style={{ width: 14, height: 14 }} />
          </div>
        ) : !known && !load.error ? (
          <Empty>{t("Nobody here yet. Mark a sender as VIP, block one, or always show their images from the menu of a message.")}</Empty>
        ) : known && rows.length === 0 ? (
          <Empty>{query.trim() ? t("No senders match “{q}”.", { q: query.trim() }) : t("No senders in this list.")}</Empty>
        ) : rows.length > 0 ? (
          <ul className="sender-list" aria-label={t("Senders")}>
            {rows.map((s) => (
              <SenderRow key={s.id} s={s} change={change} />
            ))}
          </ul>
        ) : null}
      </Section>
    </Page>
  );
}
