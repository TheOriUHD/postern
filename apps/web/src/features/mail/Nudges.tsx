import { displayName, formatRelative } from "@postern/core";
import type { ID, Nudge } from "@postern/protocol";
import { BellRing, ChevronDown, ChevronRight, X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { toast } from "sonner";
import { useCollection, useHasCapability, useMyEmails, useSettings } from "../../app/hooks";
import { useMC } from "../../app/session";
import { ui, useMailRoute } from "../../app/ui";
import { IconButton } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { formatCount, getLocale, t } from "../../lib/i18n";

/**
 * "No reply yet" (capability "nudges"): mail you sent a few days ago that nobody answered,
 * at the top of the unfiltered Inbox. Fetched with the list, dismissed one by one.
 */

const COLLAPSED_KEY = "mc-nudges-collapsed";
const SHOWN = 3;

function readCollapsed(): boolean {
  try {
    return localStorage.getItem(COLLAPSED_KEY) !== "0"; // one slim row until opened
  } catch {
    return true;
  }
}

/** "Sent 4 days ago" / "Vor 4 Tagen gesendet". */
export function sentAgo(at: string, now = new Date()): string {
  const s = t("Sent {when}", { when: formatRelative(at, { now, locale: getLocale() }) });
  return s.charAt(0).toUpperCase() + s.slice(1);
}

export function NudgesSection({ refreshKey }: { refreshKey: string }) {
  const mc = useMC();
  const route = useMailRoute();
  const me = useMyEmails();
  const settings = useSettings();
  const capable = useHasCapability("nudges");
  const spaces = useCollection("space");
  const [nudges, setNudges] = useState<Nudge[]>([]);
  const [collapsed, setCollapsed] = useState(readCollapsed);
  const [all, setAll] = useState(false);
  const enabled = capable && settings.nudges !== false;

  // Refreshed with the inbox list (a moment after it changes).
  useEffect(() => {
    if (!enabled) {
      setNudges([]);
      return;
    }
    const ctrl = new AbortController();
    const timer = setTimeout(() => {
      mc.api.nudges.list(ctrl.signal).then(
        (r) => setNudges(r.nudges),
        () => undefined,
      );
    }, 400);
    return () => {
      clearTimeout(timer);
      ctrl.abort();
    };
  }, [mc, enabled, refreshKey]);

  const space = route.spaceId ? spaces.get(route.spaceId) : undefined;
  const list = useMemo(() => (space ? nudges.filter((n) => n.thread.mailboxIds.some((m) => space.mailboxIds.includes(m))) : nudges), [nudges, space]);
  if (!enabled || !list.length) return null;

  const toggle = () => {
    const next = !collapsed;
    setCollapsed(next);
    try {
      localStorage.setItem(COLLAPSED_KEY, next ? "1" : "0");
    } catch {
      /* private mode */
    }
  };
  const dismiss = async (id: ID) => {
    const before = nudges;
    setNudges((l) => l.filter((n) => n.thread.id !== id));
    try {
      await mc.api.nudges.dismiss(id);
    } catch (e) {
      setNudges(before);
      toast.error(t("That wasn't saved. {reason}", { reason: errorText(e) }));
    }
  };
  const shown = all ? list : list.slice(0, SHOWN);
  const opts = { me, meLabel: t("me") };
  return (
    <section className="nudges" aria-label={t("No reply yet")}>
      <button type="button" className="nudges-head" aria-expanded={!collapsed} onClick={toggle}>
        {t("No reply yet")} <span className="nudges-count tabular">{formatCount(list.length)}</span>
        <span className="grow" />
        {collapsed ? <ChevronRight aria-hidden /> : <ChevronDown aria-hidden />}
      </button>
      {!collapsed && (
        <>
          {shown.map((n) => (
            <div key={n.thread.id} className="nudge">
              <button
                type="button"
                className="nudge-open"
                onClick={() => {
                  ui.set({ focusedId: n.thread.id });
                  route.openThread(n.thread.id);
                }}
              >
                <span className="nudge-to">{n.to.map((a) => displayName(a, opts)).join(", ")}</span>
                <span className="nudge-subject">{n.thread.subject || t("(no subject)")}</span>
                <span className="nudge-when">{sentAgo(n.sentAt)}</span>
              </button>
              <IconButton size="sm" label={t("Remind me…")} onClick={() => ui.set({ picker: { kind: "followUp", threadIds: [n.thread.id] } })}>
                <BellRing />
              </IconButton>
              <IconButton size="sm" label={t("Dismiss suggestion")} onClick={() => void dismiss(n.thread.id)}>
                <X />
              </IconButton>
            </div>
          ))}
          {list.length > SHOWN && (
            <button type="button" className="nudges-more" onClick={() => setAll(!all)}>
              {all ? t("Show fewer") : t("Show all {n}", { n: formatCount(list.length) })}
            </button>
          )}
        </>
      )}
    </section>
  );
}
