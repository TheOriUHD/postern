import { N_, t } from "../../lib/i18n";

// Menu names of the compose fonts and sizes (COMPOSE-HTML.md §4) that are translated; the other
// fonts are shown by their own names.
const FONT_NAMES: Record<string, string> = { sans: N_("Sans Serif"), serif: N_("Serif"), mono: N_("Fixed Width") };
const SIZE_NAMES: Record<number, string> = { 12: N_("Small"), 0: N_("Normal"), 18: N_("Large"), 24: N_("Huge") };

export const fontLabel = (key: string, name: string): string => (FONT_NAMES[key] ? t(FONT_NAMES[key]) : name);
export const sizeLabel = (px: number): string => (SIZE_NAMES[px] ? t(SIZE_NAMES[px]) : t("Other"));
