/**
 * Flags with a colour and a due date (Hubs with "listPower"): the Flag menu, the due-date
 * presets and the "Due Tue" label rows show.
 */
import { addDays, startOfDay } from "@postern/core";
import { FLAG_COLORS, type FlagColor, type ID } from "@postern/protocol";
import { CalendarClock, CalendarX, Flag, FlagOff } from "lucide-react";
import { useHasCapability } from "../../app/hooks";
import { useMC } from "../../app/session";
import { ui } from "../../app/ui";
import { MenuItem, MenuSep, MenuSub, MenuSubContent, MenuSubTrigger } from "../../components/ui";
import { getLocale, N_, t } from "../../lib/i18n";
import type { ThreadActions } from "./actions";
import { rowSummary } from "./rows";

/** Flag colour names in FlagColor order (Apple Mail's). */
export const FLAG_COLOR_NAMES = [N_("Red"), N_("Orange"), N_("Yellow"), N_("Green"), N_("Blue"), N_("Purple"), N_("Gray")] as const;

/** Due-date presets at 17:00: today (while it's still before then), tomorrow, Friday of this week, Friday of next week. */
export function duePresets(now: Date = new Date()): Array<{ id: "today" | "tomorrow" | "thisWeek" | "nextWeek"; label: string; date: Date }> {
  const at17 = (d: Date) => {
    const x = new Date(d);
    x.setHours(17, 0, 0, 0);
    return x;
  };
  const out: Array<{ id: "today" | "tomorrow" | "thisWeek" | "nextWeek"; label: string; date: Date }> = [];
  const today = at17(now);
  if (today.getTime() > now.getTime()) out.push({ id: "today", label: N_("Today"), date: today });
  const tomorrow = at17(addDays(now, 1));
  out.push({ id: "tomorrow", label: N_("Tomorrow"), date: tomorrow });
  // Weeks run Monday to Sunday here: this week's Friday may already be behind us on a weekend.
  const isoDay = now.getDay() || 7;
  const friday = at17(addDays(now, 5 - isoDay));
  // "This week" only while this week's Friday is still ahead and isn't tomorrow already.
  if (friday.getTime() > tomorrow.getTime()) out.push({ id: "thisWeek", label: N_("This week"), date: friday });
  out.push({ id: "nextWeek", label: N_("Next week"), date: at17(addDays(friday, 7)) });
  return out;
}

/** "Due today", "Due tomorrow", "Due Tue", "Due 12 Dec"; overdue once the date has passed. */
export function dueLabel(iso: string, now: Date = new Date(), locale: string = getLocale()): { text: string; overdue: boolean } {
  const d = new Date(iso);
  const overdue = d.getTime() < now.getTime();
  const days = Math.round((startOfDay(d).getTime() - startOfDay(now).getTime()) / 86400_000);
  let when: string;
  if (days === 0) return { text: t("Due today"), overdue };
  if (days === 1) return { text: t("Due tomorrow"), overdue };
  if (days === -1) return { text: t("Due yesterday"), overdue };
  if (days > 1 && days < 7) when = new Intl.DateTimeFormat(locale, { weekday: "short" }).format(d);
  else when = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short", ...(d.getFullYear() !== now.getFullYear() ? { year: "numeric" } : {}) }).format(d);
  return { text: t("Due {when}", { when }), overdue };
}

/** A small coloured flag for menus. */
export function FlagSwatch({ color }: { color: FlagColor }) {
  return <Flag className="menu-flag" style={{ color: FLAG_COLORS[color], fill: FLAG_COLORS[color] }} aria-hidden />;
}

/**
 * The Flag submenu for a menu: Flag (keeps its colour), the seven colours, Due date ▸ presets /
 * Custom… / No due date, and Unflag. Only on Hubs that keep colours and due dates; elsewhere the
 * plain star stays.
 */
export function FlagSubmenu({ ids, actions }: { ids: ID[]; actions: ThreadActions }) {
  const mc = useMC();
  const power = useHasCapability("listPower");
  if (!power || !ids.length) return null;
  const flagged = ids.every((id) => rowSummary(mc.store, id)?.flagged);
  const anyDue = ids.some((id) => !!rowSummary(mc.store, id)?.flagDueAt);
  return (
    <MenuSub>
      <MenuSubTrigger icon={<Flag />}>{t("Flag color and due date")}</MenuSubTrigger>
      <MenuSubContent>
        {!flagged && (
          <MenuItem icon={<Flag />} onSelect={() => actions.star(ids, true)}>
            {t("Flag it")}
          </MenuItem>
        )}
        {FLAG_COLORS.map((_, i) => (
          <MenuItem key={i} icon={<FlagSwatch color={i as FlagColor} />} onSelect={() => actions.flagWith(ids, { color: i as FlagColor }, t("Flagged {color}", { color: t(FLAG_COLOR_NAMES[i]!) }))}>
            {t(FLAG_COLOR_NAMES[i]!)}
          </MenuItem>
        ))}
        <MenuSep />
        <MenuSub>
          <MenuSubTrigger icon={<CalendarClock />}>{t("Due date")}</MenuSubTrigger>
          <MenuSubContent>
            {duePresets().map((p) => (
              <MenuItem key={p.id} onSelect={() => actions.flagWith(ids, { dueAt: p.date.toISOString() }, t("Due {when}", { when: t(p.label).toLowerCase() }))}>
                {t(p.label)}
              </MenuItem>
            ))}
            <MenuItem onSelect={() => ui.set({ picker: { kind: "flagDue", threadIds: ids } })}>{t("Custom…")}</MenuItem>
            {anyDue && (
              <>
                <MenuSep />
                <MenuItem icon={<CalendarX />} onSelect={() => actions.flagWith(ids, { dueAt: null }, t("Due date removed"))}>
                  {t("No due date")}
                </MenuItem>
              </>
            )}
          </MenuSubContent>
        </MenuSub>
        {flagged && (
          <>
            <MenuSep />
            <MenuItem icon={<FlagOff />} onSelect={() => actions.star(ids, false)}>
              {t("Unflag")}
            </MenuItem>
          </>
        )}
      </MenuSubContent>
    </MenuSub>
  );
}
