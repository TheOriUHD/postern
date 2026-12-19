import type { Mailbox } from "@postern/protocol";
import { useMemo } from "react";
import { Link } from "react-router";
import { useShortcutKeys } from "../../app/hooks";
import { ui } from "../../app/ui";
import { Keys } from "../../components/ui";
import { N_, t } from "../../lib/i18n";
import type { EmptyKind } from "./listModel";

/** `{key}` in the body is replaced by the key currently bound to `shortcut`; without a key the sentence after "|" is used. */
const COPY: Record<string, { title: string; body: string; shortcut?: string }> = {
  starred: { title: N_("No starred conversations"), body: N_("Press {key} on a conversation to keep it close.|Star a conversation to keep it close."), shortcut: "thread.star" },
  snoozed: { title: N_("Nothing snoozed"), body: N_("Press {key} to hide a conversation until you need it.|Snooze a conversation to hide it until you need it."), shortcut: "thread.snooze" },
  followups: { title: N_("No follow-ups"), body: N_("Set a follow-up when you send, and you'll be reminded if nobody replies.") },
  screener: { title: N_("No new senders waiting"), body: N_("People who write to you for the first time wait here until you let them in.") },
  sent: { title: N_("Nothing sent yet"), body: N_("Messages you send from any mailbox show up here.") },
  archive: { title: N_("Archive is empty"), body: N_("Archived conversations stay here and can be searched.") },
  all: { title: N_("No mail yet"), body: N_("Mail from every mailbox you connect shows up here.") },
  spam: { title: N_("No spam"), body: N_("Nothing in your spam folders.") },
  trash: { title: N_("Trash is empty"), body: N_("Deleted conversations stay here until your mail provider clears them.") },
  search: { title: N_("No results"), body: N_("Try fewer words, or narrow it down with from:, has:attachment or older_than:30d.") },
  folder: { title: N_("This folder is empty"), body: N_("Conversations you move here show up in this list.") },
  saved: { title: N_("Nothing matches right now"), body: N_("Conversations that match this saved search show up here as they arrive.") },
  tag: { title: N_("Nothing tagged yet"), body: N_("Press {key} on a conversation to tag it.|Tag a conversation to find it here."), shortcut: "thread.tag" },
};

function dayKey() {
  const d = new Date();
  return `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;
}

function InboxZero({ mailboxes }: { mailboxes: readonly Mailbox[] }) {
  const colors = useMemo(() => {
    const list = mailboxes.map((m) => m.color);
    // Fewer than three mailboxes: the app's own three colours fill the stack.
    const brand = ["var(--logo-1, #e0623f)", "var(--logo-2, #4b63e6)", "var(--logo-3, #169873)"];
    while (list.length < 3) list.push(brand[list.length]!);
    return list.slice(0, 3);
  }, [mailboxes]);
  // Animate the settle once per day; afterwards it's still.
  const animate = useMemo(() => {
    try {
      const k = dayKey();
      if (localStorage.getItem("mc-zero-day") === k) return false;
      localStorage.setItem("mc-zero-day", k);
      return true;
    } catch {
      return false;
    }
  }, []);
  return (
    <div className="empty empty-zero">
      <svg className={animate ? "zero-art is-animated" : "zero-art"} viewBox="0 0 220 150" role="img" aria-label={t("Neatly stacked letters")}>
        {colors.map((c, i) => (
          <g key={i} className={`zero-card zero-card-${i}`}>
            <rect x="40" y={36 + i * 4} width="140" height="86" rx="12" fill="var(--raised)" stroke="var(--line-strong)" />
            <path d={`M52 ${50 + i * 4} 110 ${88 + i * 4} 168 ${50 + i * 4}`} fill="none" stroke={c} strokeWidth="3.5" strokeLinecap="round" strokeLinejoin="round" />
          </g>
        ))}
        <circle className="zero-check" cx="170" cy="118" r="17" fill="var(--ink)" />
        <path className="zero-check" d="m162.5 118.5 5.2 5 9.8-10.5" fill="none" stroke="var(--surface)" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
      <h2 className="empty-title display">{t("Nothing left to sort")}</h2>
      <p className="empty-body">{mailboxes.length > 1 ? t("Every inbox is clear, all {n} of them.", { n: mailboxes.length }) : t("Your inbox is clear.")}</p>
    </div>
  );
}

function Plain({ title, body, shortcut, children }: { title: string; body: string; shortcut?: string; children?: React.ReactNode }) {
  const keys = useShortcutKeys(shortcut ?? "");
  const [withKey, without] = body.split("|");
  const text = keys || !without ? withKey! : without;
  const [before, after] = text.split("{key}");
  return (
    <div className="empty">
      <h2 className="empty-title display">{title}</h2>
      <p className="empty-body">
        {before}
        {after !== undefined && keys && <Keys keys={keys} className="keys-inline" />}
        {after}
      </p>
      {children}
    </div>
  );
}

export interface EmptyViewProps {
  kind: EmptyKind;
  view: string;
  q?: string;
  /** Mailboxes that feed the list. */
  mailboxes: readonly Mailbox[];
  /** The mailbox the list is narrowed to, if any. */
  filterMailbox?: Mailbox;
  onClearFilter: () => void;
}

/** What an empty list says. The kind is decided in listModel.emptyKind. */
export function EmptyView({ kind, view, q, mailboxes, filterMailbox, onClearFilter }: EmptyViewProps) {
  if (kind === "loading") return null;
  if (kind === "noMailboxes") {
    return (
      <Plain title={t("Add a mailbox to get started")} body={t("Connect Gmail, Outlook, iCloud or any other mail account. Your mail shows up here.")}>
        <button type="button" className="btn btn-primary" onClick={() => ui.set({ addMailboxOpen: true })}>
          {t("Add a mailbox")}
        </button>
      </Plain>
    );
  }
  if (kind === "syncing") {
    const busy = mailboxes.filter((m) => m.status === "connecting" || m.status === "backfilling");
    const pct = busy.length ? Math.round((busy.reduce((s, m) => s + (m.backfill?.progress ?? 0), 0) / busy.length) * 100) : 0;
    return (
      <div className="empty">
        <div className="empty-progress" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct} aria-label={t("Downloading mail")}>
          <span style={{ width: `${Math.max(4, pct)}%` }} />
        </div>
        <h2 className="empty-title display">{t("Downloading your mail")}</h2>
        <p className="empty-body">{busy.length === 1 ? t("{email} is {pct}% done. Conversations show up here as they arrive.", { email: busy[0]!.email, pct }) : t("{pct}% done. Conversations show up here as they arrive.", { pct })}</p>
      </div>
    );
  }
  if (kind === "reconnect") {
    const mb = mailboxes[0];
    return (
      <Plain title={t("This mailbox needs you to sign in again")} body={mb ? t("{email} can't get new mail until you reconnect it.", { email: mb.email }) : t("Reconnect the mailbox to get new mail.")}>
        <Link className="btn btn-primary" to={mb ? `/settings/mailboxes?reconnect=${encodeURIComponent(mb.id)}` : "/settings/mailboxes"}>
          {t("Reconnect")}
        </Link>
      </Plain>
    );
  }
  if (kind === "filtered") {
    return (
      <Plain title={t("Nothing here")} body={filterMailbox ? t("No conversations from {email} in this list.", { email: filterMailbox.email }) : t("No conversations in this list.")}>
        <button type="button" className="btn" onClick={onClearFilter}>
          {t("Show all mailboxes")}
        </button>
      </Plain>
    );
  }
  if (kind === "split") return <Plain title={t("All caught up here")} body={t("Nothing new in this section.")} />;
  if (kind === "zero") return <InboxZero mailboxes={mailboxes} />;
  const key = view.startsWith("folder:") ? "folder" : view.startsWith("tag:") ? "tag" : view.startsWith("saved:") ? "saved" : view;
  const copy = COPY[key] ?? COPY.folder!;
  const body = view === "search" && q ? `${t("Nothing matches {q}.", { q: `“${q}”` })} ${t(copy.body)}` : t(copy.body);
  return (
    <Plain title={t(copy.title)} body={body} shortcut={copy.shortcut}>
      {filterMailbox && (
        <button type="button" className="btn" onClick={onClearFilter}>
          {t("Show all mailboxes")}
        </button>
      )}
    </Plain>
  );
}
