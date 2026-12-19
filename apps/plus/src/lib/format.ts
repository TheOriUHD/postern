/** Numbers, money, dates and sizes in the portal's language (German formats when German). */
import { getLocale, t } from "./i18n";

export function money(cents: number, currency = "EUR"): string {
  const whole = cents % 100 === 0;
  return new Intl.NumberFormat(getLocale(), {
    style: "currency",
    currency,
    minimumFractionDigits: whole ? 0 : 2,
    maximumFractionDigits: 2,
  }).format(cents / 100);
}

export function date(iso: string | null | undefined): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return new Intl.DateTimeFormat(getLocale(), { dateStyle: "medium" }).format(d);
}

export function dateTime(iso: string | null | undefined): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return new Intl.DateTimeFormat(getLocale(), { dateStyle: "medium", timeStyle: "short" }).format(d);
}

export function count(n: number): string {
  return n.toLocaleString(getLocale());
}

export function bytes(n: number): string {
  const units = ["B", "KB", "MB", "GB", "TB"];
  let v = n;
  let i = 0;
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000;
    i++;
  }
  const digits = i === 0 || v >= 100 ? 0 : 1;
  return `${new Intl.NumberFormat(getLocale(), { maximumFractionDigits: digits }).format(v)} ${units[i]}`;
}

/** Whole days from now until `iso`, rounded up; 0 once it has passed. */
export function daysUntil(iso: string | null | undefined, now: number = Date.now()): number {
  if (!iso) return 0;
  const ms = new Date(iso).getTime() - now;
  return ms <= 0 ? 0 : Math.ceil(ms / 86_400_000);
}

/** "in 5 seconds", "in 2 minutes" for a retry time. */
export function inSeconds(seconds: number): string {
  if (seconds < 90) return new Intl.RelativeTimeFormat(getLocale(), { numeric: "always" }).format(Math.max(1, Math.round(seconds)), "second");
  return new Intl.RelativeTimeFormat(getLocale(), { numeric: "always" }).format(Math.ceil(seconds / 60), "minute");
}

export function periodLabel(period: "month" | "year"): string {
  return period === "month" ? t("Monthly") : t("Yearly");
}

export function perPeriod(cents: number, currency: string, period: "month" | "year"): string {
  return period === "month" ? t("{price} per month", { price: money(cents, currency) }) : t("{price} per year", { price: money(cents, currency) });
}
