import { toast } from "sonner";
import { t } from "./i18n";

/**
 * Copy text. Uses the clipboard API where the browser allows it (HTTPS, localhost, the desktop
 * app) and a selection-based fallback elsewhere (a Hub opened over plain http on the home
 * network). Resolves to whether the text really is on the clipboard.
 */
export async function copyText(text: string): Promise<boolean> {
  try {
    if (typeof navigator !== "undefined" && navigator.clipboard?.writeText && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    /* fall through to the fallback */
  }
  try {
    const area = document.createElement("textarea");
    area.value = text;
    area.setAttribute("readonly", "");
    area.setAttribute("aria-hidden", "true");
    area.style.cssText = "position:fixed;top:0;left:0;width:1px;height:1px;opacity:0;";
    // Inside an open dialog the focus trap would pull focus away from an element outside it.
    const active = document.activeElement;
    const host = (active instanceof HTMLElement ? active.closest('[role="dialog"]') : null) ?? document.body;
    host.appendChild(area);
    area.select();
    area.setSelectionRange(0, text.length);
    const ok = document.execCommand("copy");
    area.remove();
    if (active instanceof HTMLElement) active.focus();
    return ok;
  } catch {
    return false;
  }
}

/** Copy and say what happened — "Copied" only when it is true. */
export async function copyWithToast(text: string, done: string = t("Copied")): Promise<boolean> {
  const ok = await copyText(text);
  if (ok) toast(done);
  else toast.error(t("Couldn't copy. Select the text and copy it yourself."));
  return ok;
}
