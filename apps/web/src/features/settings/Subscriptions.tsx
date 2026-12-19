import type { CommandHandle } from "@postern/core";
import type { Subscription } from "@postern/protocol";
import { Archive, Ban, MailMinus, Search } from "lucide-react";
import { useMemo, useState } from "react";
import { toast } from "sonner";
import { useCollection, useDateFormat } from "../../app/hooks";
import { useMC } from "../../app/session";
import { Dialog, Segmented } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { formatCount, inSentence, plural, t } from "../../lib/i18n";
import { dropUndo, pushUndo } from "../../lib/undo";
import { Empty, LoadError, Page, Section, useLoad, useReloadWhenHubBack } from "./common";
import { planBulk, subscriptionName, unsubscribeOutcome, visibleSubscriptions, type BulkAction, type SubscriptionFilter } from "./subscriptionModel";

const TOAST_ID = "subscriptions";
const UNDO_MS = 6000;

/** Asking before unsubscribing: what is unsubscribed from, and whether the Inbox is cleared too. */
interface Ask {
  subs: Subscription[];
  /** Pre-select "and archive" (the row's own button, or the bulk action). */
  archive: boolean;
}

/**
 * Settings → Subscriptions: every mailing list and newsletter, how much it sent lately and when,
 * with Unsubscribe, Unsubscribe and archive, Archive all and Block, per row or for a selection.
 */
export function SubscriptionSettings() {
  const mc = useMC();
  const mailboxes = useCollection("mailbox");
  const fmt = useDateFormat();
  const load = useLoad(() => mc.api.subscriptions.list(30), [mc]);
  useReloadWhenHubBack(load.reload);
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<SubscriptionFilter>("all");
  const [selected, setSelected] = useState<ReadonlySet<string>>(() => new Set());
  const [ask, setAsk] = useState<Ask | null>(null);
  const [busy, setBusy] = useState(false);

  const subs = useMemo(() => load.data?.subscriptions ?? [], [load.data]);
  const rows = useMemo(() => visibleSubscriptions(subs, query, filter), [subs, query, filter]);
  const picked = useMemo(() => subs.filter((s) => selected.has(s.id)), [subs, selected]);
  const unsubscribedCount = subs.filter((s) => !!s.unsubscribedAt).length;
  const allShownPicked = rows.length > 0 && rows.every((s) => selected.has(s.id));

  /** Changes rows in place so the page answers at once; the next load brings the Hub's view. */
  const patch = (ids: Set<string>, change: (s: Subscription) => Subscription) =>
    load.setData((d) => ({ ...d, subscriptions: d.subscriptions.map((s) => (ids.has(s.id) ? change(s) : s)) }));

  const offerUndo = (message: string, handles: CommandHandle[], after: () => void) => {
    const undoable = handles.filter((h) => h.canUndo);
    if (!undoable.length) {
      toast(message, { id: TOAST_ID });
      return;
    }
    let undone = false;
    const undoId = `subscriptions:${Date.now()}`;
    const undo = async () => {
      if (undone) return;
      undone = true;
      dropUndo(undoId);
      toast.dismiss(TOAST_ID);
      for (const h of [...undoable].reverse()) await h.undo();
      after();
    };
    pushUndo({ id: undoId, label: message, undo });
    toast(message, { id: TOAST_ID, duration: UNDO_MS, action: { label: t("Undo"), onClick: () => void undo() } });
  };

  const archiveAll = (list: Subscription[]) => {
    const { archive } = planBulk(list, "archive");
    if (!archive.length) {
      toast(t("Nothing from here is in your Inbox."), { id: TOAST_ID });
      return;
    }
    const before = new Map(list.map((s) => [s.id, s.inboxThreadIds]));
    const ids = new Set(list.map((s) => s.id));
    const h = mc.commands.archive(archive);
    patch(ids, (s) => ({ ...s, inboxThreadIds: [] }));
    offerUndo(archive.length === 1 ? t("Archived") : plural(archive.length, "Archived {n} conversations", "Archived {n} conversations"), [h], () =>
      patch(ids, (s) => ({ ...s, inboxThreadIds: before.get(s.id) ?? s.inboxThreadIds })),
    );
  };

  const block = (list: Subscription[]) => {
    const { block: emails } = planBulk(list, "block");
    if (!emails.length) return;
    const ids = new Set(list.map((s) => s.id));
    const handles = emails.map((e) => mc.commands.block(e, true));
    patch(ids, (s) => ({ ...s, blocked: true }));
    const message = emails.length === 1 ? t("Blocked {email}. Their mail goes to Spam from now on.", { email: emails[0]! }) : t("Blocked {n} senders. Their mail goes to Spam from now on.", { n: formatCount(emails.length) });
    offerUndo(message, handles, () => patch(ids, (s) => ({ ...s, blocked: false })));
  };

  const unsubscribe = async (list: Subscription[], andArchive: boolean) => {
    const { unsubscribe: targets } = planBulk(list, "unsubscribe");
    setBusy(true);
    let ok = 0;
    const failed: string[] = [];
    const failedSubs: string[] = [];
    let lastText = "";
    for (const s of targets) {
      const res = await mc.commands.unsubscribe(s.threadId!).done;
      if (!res.ok) {
        failed.push(t("{name}: {reason}", { name: subscriptionName(s), reason: errorText(res.error?.message) }));
        failedSubs.push(s.id);
        continue;
      }
      ok++;
      const out = unsubscribeOutcome(res.data);
      lastText = out.text;
      if (out.openUrl) window.open(out.openUrl, "_blank", "noopener,noreferrer");
      else patch(new Set([s.id]), (x) => ({ ...x, unsubscribedAt: new Date().toISOString() }));
    }
    setBusy(false);
    setAsk(null);
    // Archive only what was unsubscribed (or handed over to the sender's page); a failure leaves its mail where it is.
    if (andArchive) {
      const failedIds = new Set(failedSubs);
      const keep = list.filter((s) => !failedIds.has(s.id));
      if (keep.length) archiveAll(keep);
    }
    if (failed.length) toast.error(t("Couldn't unsubscribe. {reason}", { reason: failed.join(" · ") }), { duration: 10_000 });
    if (!andArchive && ok) toast(targets.length === 1 ? lastText : t("Unsubscribed from {n} lists.", { n: formatCount(ok) }), { id: TOAST_ID });
    if (targets.length < list.length) toast(t("{n} of them offer no way to unsubscribe. Block them instead.", { n: formatCount(list.length - targets.length) }));
    setSelected(new Set());
  };

  const bulk = (action: BulkAction) => {
    if (!picked.length) return;
    if (action === "unsubscribe" || action === "unsubscribeArchive") setAsk({ subs: picked, archive: action === "unsubscribeArchive" });
    else {
      if (action === "archive") archiveAll(picked);
      else block(picked);
      setSelected(new Set());
    }
  };

  const toggle = (id: string, on: boolean) =>
    setSelected((cur) => {
      const next = new Set(cur);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });

  const mailboxLabel = (s: Subscription) =>
    s.mailboxIds
      .map((id) => mailboxes.get(id)?.email)
      .filter(Boolean)
      .join(", ");

  const askTitle = ask ? (ask.subs.length === 1 ? t("Unsubscribe from {name}?", { name: subscriptionName(ask.subs[0]!) }) : t("Unsubscribe from {n} lists?", { n: formatCount(ask.subs.length) })) : "";

  return (
    <Page title={t("Subscriptions")} description={t("Mailing lists and newsletters that wrote to you in the last year, the busiest first. Unsubscribe, clear them out of your Inbox, or block them.")}>
      <Section>
        <div className="sender-tools">
          <label className="sender-search">
            <Search aria-hidden />
            <input type="search" className="input input-sm" placeholder={t("Search subscriptions")} aria-label={t("Search subscriptions")} value={query} onChange={(e) => setQuery(e.target.value)} />
          </label>
          <Segmented
            label={t("Show")}
            value={filter}
            onChange={setFilter}
            options={[
              { value: "all", label: t("All") },
              { value: "active", label: t("Still subscribed") },
              { value: "unsubscribed", label: unsubscribedCount ? `${t("Unsubscribed")} ${formatCount(unsubscribedCount)}` : t("Unsubscribed") },
            ]}
          />
        </div>
        {rows.length > 0 && (
          <div className="sub-bulk" role="toolbar" aria-label={t("Selected subscriptions")}>
            <label className="sub-check">
              <input
                type="checkbox"
                className="checkbox"
                checked={allShownPicked}
                aria-label={t("Select all")}
                onChange={(e) => setSelected(e.target.checked ? new Set(rows.map((s) => s.id)) : new Set())}
              />
              <span>{picked.length ? t("{n} selected", { n: formatCount(picked.length) }) : t("Select all")}</span>
            </label>
            {picked.length > 0 && (
              <div className="sub-bulk-actions">
                <button type="button" className="btn btn-sm" disabled={busy} onClick={() => bulk("unsubscribe")}>
                  <MailMinus aria-hidden />
                  {t("Unsubscribe")}
                </button>
                <button type="button" className="btn btn-sm" disabled={busy} onClick={() => bulk("unsubscribeArchive")}>
                  {t("Unsubscribe and archive")}
                </button>
                <button type="button" className="btn btn-sm" disabled={busy} onClick={() => bulk("archive")}>
                  <Archive aria-hidden />
                  {t("Archive all")}
                </button>
                <button type="button" className="btn btn-sm" disabled={busy} onClick={() => bulk("block")}>
                  <Ban aria-hidden />
                  {t("Block")}
                </button>
              </div>
            )}
          </div>
        )}
        {load.error != null && <LoadError what={t("your subscriptions")} error={load.error} onRetry={load.reload} />}
        {!load.data && load.loading && !load.error ? (
          <div className="set-row" aria-busy>
            <span className="spinner" role="status" aria-label={t("Loading")} style={{ width: 14, height: 14 }} />
          </div>
        ) : load.data && subs.length === 0 ? (
          <Empty>{t("No mailing lists or newsletters in the last year.")}</Empty>
        ) : load.data && rows.length === 0 ? (
          <Empty>{query.trim() ? t("No subscriptions match “{q}”.", { q: query.trim() }) : t("No subscriptions in this list.")}</Empty>
        ) : rows.length > 0 ? (
          <ul className="sender-list" aria-label={t("Subscriptions")}>
            {rows.map((s) => {
              const name = subscriptionName(s);
              const recent = plural(s.recentCount, "{n} mail in 30 days", "{n} mails in 30 days");
              const states = [s.unsubscribedAt && t("Unsubscribed"), s.blocked && t("Blocked")].filter(Boolean) as string[];
              return (
                <li key={s.id} className="set-row sub-row">
                  <input type="checkbox" className="checkbox" checked={selected.has(s.id)} aria-label={t("Select {name}", { name })} onChange={(e) => toggle(s.id, e.target.checked)} />
                  <div className="set-row-text">
                    <div className="set-row-label">
                      {name}
                      {states.map((x) => (
                        <span key={x} className="chip sub-state">
                          {x}
                        </span>
                      ))}
                    </div>
                    <div className="set-row-desc sender-email">{s.name.trim() ? s.email : s.listId ?? ""}</div>
                    <div className="set-row-desc">
                      {[recent, t("last {when}", { when: inSentence(fmt.list(s.lastDate)) }), mailboxLabel(s)].filter(Boolean).join(" · ")}
                    </div>
                  </div>
                  <div className="set-row-control sender-controls" role="group" aria-label={t("Actions for {name}", { name })}>
                    <button
                      type="button"
                      className="btn btn-sm"
                      disabled={!s.threadId || busy}
                      title={s.threadId ? undefined : t("This sender offers no way to unsubscribe. Block it instead.")}
                      onClick={() => setAsk({ subs: [s], archive: true })}
                    >
                      <MailMinus aria-hidden />
                      {t("Unsubscribe")}
                    </button>
                    <button type="button" className="btn btn-sm" disabled={!s.inboxThreadIds.length} onClick={() => archiveAll([s])}>
                      <Archive aria-hidden />
                      {s.inboxThreadIds.length ? t("Archive all ({n})", { n: formatCount(s.inboxThreadIds.length) }) : t("Archive all")}
                    </button>
                    <button type="button" className="btn btn-sm" disabled={s.blocked} onClick={() => block([s])}>
                      <Ban aria-hidden />
                      {s.blocked ? t("Blocked") : t("Block")}
                    </button>
                  </div>
                </li>
              );
            })}
          </ul>
        ) : null}
      </Section>
      <Dialog
        open={!!ask}
        onOpenChange={(o) => !o && !busy && setAsk(null)}
        title={askTitle}
        description={t("The sender is asked to stop. Postern sends the request itself, by web or by email, from the mailbox the mail arrived at.")}
        footer={
          <>
            <button type="button" className="btn" disabled={busy} onClick={() => setAsk(null)}>
              {t("Cancel")}
            </button>
            <button type="button" className={ask?.archive ? "btn" : "btn btn-primary"} disabled={busy} onClick={() => ask && void unsubscribe(ask.subs, false)}>
              {t("Unsubscribe")}
            </button>
            <button type="button" className={ask?.archive ? "btn btn-primary" : "btn"} disabled={busy} onClick={() => ask && void unsubscribe(ask.subs, true)}>
              {busy ? <span className="spinner" style={{ width: 12, height: 12 }} aria-hidden /> : null}
              {t("Unsubscribe and archive")}
            </button>
          </>
        }
      />
    </Page>
  );
}
