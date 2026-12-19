import type { DateFormat } from "@/data/dateFormat";
import { t } from "@/lib/i18n";

/**
 * "Updated 5 minutes ago". The date locale always follows the app's language (see lib/dates.ts),
 * so the relative phrase comes out in the same language as the words around it.
 */
export function updatedText(at: Date, fmt: DateFormat): string {
  return t("Updated {when}", { when: fmt.relative(at) });
}
