import { dateLocale } from "./dates";

/** A Postern+ date (trial end, renewal, deletion) in the medium style of the UI language, or "" when invalid. */
export function formatPlusDate(iso: string | undefined): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  try {
    return new Intl.DateTimeFormat(dateLocale(), { dateStyle: "medium" }).format(d);
  } catch {
    return d.toLocaleDateString(dateLocale(), { year: "numeric", month: "short", day: "numeric" });
  }
}
