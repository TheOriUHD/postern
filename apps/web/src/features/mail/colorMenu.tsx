/**
 * Conversation colors (capability "threadColor"): the row tint set by a rule or by hand.
 * Same palette and names as the flag colors, but independent of the flag.
 */
import { FLAG_COLORS, type FlagColor, type ID } from "@postern/protocol";
import { Ban, Check, Palette } from "lucide-react";
import { useId, type CSSProperties } from "react";
import { useHasCapability } from "../../app/hooks";
import { useMC } from "../../app/session";
import { cx, MenuItem, MenuSep, MenuSub, MenuSubContent, MenuSubTrigger } from "../../components/ui";
import { FLAG_COLOR_NAMES } from "../../lib/colorNames";
import { t } from "../../lib/i18n";
import type { ThreadActions } from "./actions";
import { rowSummary } from "./rows";

export function ColorDot({ color }: { color: FlagColor }) {
  return <span className="color-dot" style={{ "--row-color": FLAG_COLORS[color] } as CSSProperties} aria-hidden />;
}

/** The "Color" submenu of a thread menu: the seven colors and "No color". */
export function ColorSubmenu({ ids, actions }: { ids: ID[]; actions: ThreadActions }) {
  const mc = useMC();
  const supported = useHasCapability("threadColor");
  if (!supported || !ids.length) return null;
  const colors = new Set(ids.map((id) => rowSummary(mc.store, id)?.color));
  const current = colors.size === 1 ? [...colors][0] : undefined;
  const any = [...colors].some((c) => c !== undefined);
  return (
    <MenuSub>
      <MenuSubTrigger icon={<Palette />}>{t("Color the mail")}</MenuSubTrigger>
      <MenuSubContent>
        {FLAG_COLORS.map((_, i) => (
          <MenuItem key={i} icon={<ColorDot color={i as FlagColor} />} right={current === i ? <Check size={14} /> : undefined} onSelect={() => actions.colorWith(ids, i as FlagColor)}>
            {t(FLAG_COLOR_NAMES[i]!)}
          </MenuItem>
        ))}
        <MenuSep />
        <MenuItem icon={<Ban />} disabled={!any} onSelect={() => actions.colorWith(ids, null)}>
          {t("No color")}
        </MenuItem>
      </MenuSubContent>
    </MenuSub>
  );
}

/** A color choice with swatches and names (the rule editor). */
export function ColorChoice({ value, onChange, label }: { value: FlagColor; onChange: (c: FlagColor) => void; label: string }) {
  const name = useId();
  return (
    <div className="color-choice" role="radiogroup" aria-label={label}>
      {FLAG_COLORS.map((_, i) => (
        <label key={i} className={cx("color-option", value === i && "is-on")}>
          <input type="radio" className="sr-only" name={name} checked={value === i} onChange={() => onChange(i as FlagColor)} />
          <ColorDot color={i as FlagColor} />
          {t(FLAG_COLOR_NAMES[i]!)}
        </label>
      ))}
    </div>
  );
}
