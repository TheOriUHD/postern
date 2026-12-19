import { addDays, DEFAULT_SNOOZE_HOUR, parseSnooze, snoozePresets } from "@postern/core";
import type { SnoozeTimes } from "@postern/protocol";
import { duePresets } from "../mail/flagMenu";
import { useMemo, useState } from "react";
import { useDateFormat, useSettings } from "../../app/hooks";
import { cx } from "../../components/ui";
import { t } from "../../lib/i18n";

function at(d: Date, h: number, m = 0) {
  const x = new Date(d);
  x.setHours(h, m, 0, 0);
  return x;
}

/** "Morning" is the same hour everywhere: snooze, send later, reminders and typed dates without a time. */
const MORNING = DEFAULT_SNOOZE_HOUR;

export type WhenPresets = "snooze" | "sendLater" | "followUp" | "due";

function presetsFor(kind: WhenPresets, now: Date, times?: SnoozeTimes): Array<{ label: string; date: Date }> {
  if (kind === "snooze") return snoozePresets(now, times).map((p) => ({ label: t(p.label), date: p.date }));
  if (kind === "due") return duePresets(now).map((p) => ({ label: t(p.label), date: p.date }));
  if (kind === "followUp")
    return [
      { label: t("Tomorrow"), date: at(addDays(now, 1), MORNING) },
      { label: t("In 3 days"), date: at(addDays(now, 3), MORNING) },
      { label: t("In a week"), date: at(addDays(now, 7), MORNING) },
      { label: t("In 2 weeks"), date: at(addDays(now, 14), MORNING) },
    ];
  const dow = now.getDay();
  const monday = at(addDays(now, ((8 - dow) % 7) || 7), MORNING);
  const out = [
    { label: t("Tomorrow morning"), date: at(addDays(now, 1), MORNING) },
    { label: t("Tomorrow afternoon"), date: at(addDays(now, 1), 13) },
    { label: t("Monday morning"), date: monday },
  ];
  if (now.getHours() < 16) out.unshift({ label: t("This evening"), date: at(now, 18) });
  return out;
}

/** Presets + natural language ("tomorrow 9am", "next friday", "in 3 days") with a live preview. */
export function WhenPicker({ title, presets = "sendLater", onPick, onClear }: { title: string; presets?: WhenPresets; onPick: (d: Date, label: string) => void; onClear?: () => void }) {
  const fmt = useDateFormat();
  const settings = useSettings();
  const [text, setText] = useState("");
  const now = useMemo(() => new Date(), []);
  const parsed = useMemo(() => parseSnooze(text, new Date()), [text]);
  const options = useMemo(() => presetsFor(presets, now, settings.snoozeTimes), [presets, now, settings.snoozeTimes]);
  const [active, setActive] = useState(0);
  const choose = (d: Date) => onPick(d, fmt.future(d));
  return (
    <div className="when" onKeyDown={(e) => e.stopPropagation()}>
      <div className="when-title">{title}</div>
      <input
        className="input input-sm"
        autoFocus
        value={text}
        placeholder={t("Try “tomorrow 9am” or “next monday”")}
        onChange={(e) => {
          setText(e.target.value);
          setActive(0);
        }}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            if (parsed) choose(parsed);
            else if (!text && options[active]) choose(options[active]!.date);
          } else if (e.key === "ArrowDown" && !text) {
            e.preventDefault();
            setActive((a) => Math.min(options.length - 1, a + 1));
          } else if (e.key === "ArrowUp" && !text) {
            e.preventDefault();
            setActive((a) => Math.max(0, a - 1));
          }
        }}
        aria-label={t("When")}
      />
      {text && (
        <button type="button" className={cx("when-opt", "is-parsed")} disabled={!parsed} onClick={() => parsed && choose(parsed)}>
          <span>{parsed ? fmt.future(parsed) : t("Couldn't understand that time")}</span>
          {parsed && <kbd className="kbd">↵</kbd>}
        </button>
      )}
      {!text && (
        <div className="when-list" role="listbox" aria-label={title}>
          {options.map((o, i) => (
            <button key={o.label} type="button" role="option" aria-selected={i === active} className={cx("when-opt", i === active && "is-active")} onMouseEnter={() => setActive(i)} onClick={() => choose(o.date)}>
              <span>{o.label}</span>
              <span className="when-date tabular">{fmt.future(o.date)}</span>
            </button>
          ))}
        </div>
      )}
      {onClear && (
        <button type="button" className="link-btn when-clear" onClick={onClear}>
          {t("Remove")}
        </button>
      )}
    </div>
  );
}
