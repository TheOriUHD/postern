import { app, dialog, shell } from "electron";
import path from "node:path";
import { state } from "./state";
import { tr } from "./i18n";

/** In development the protocol handler must re-launch electron with our app path. */
function handlerArgs(): [string, string[]] | [] {
  if (process.defaultApp && process.argv[1]) return [process.execPath, [path.resolve(process.argv[1])]];
  return [];
}

/**
 * Makes postern:// links open this app: the Postern+ sign-in in the browser ends with
 * postern://plus-callback (plus-sign-in.ts). It is Postern's own scheme, so unlike mailto: it is
 * claimed without asking, right before a sign-in needs it. The installed Linux packages declare
 * it too (electron-builder.yml), so it works there from the start.
 */
export function registerPosternLinks(): boolean {
  if (state.smoke) return false;
  const [exe, args] = handlerArgs();
  try {
    return exe ? app.setAsDefaultProtocolClient("postern", exe, args) : app.setAsDefaultProtocolClient("postern");
  } catch (err) {
    console.warn("[desktop] couldn't register postern:// links:", err instanceof Error ? err.message : err);
    return false;
  }
}

export function isDefaultMailApp(): boolean {
  const [exe, args] = handlerArgs();
  return exe ? app.isDefaultProtocolClient("mailto", exe, args) : app.isDefaultProtocolClient("mailto");
}

/**
 * Registers the app as the mailto: handler. Only ever called on an explicit
 * user action (menu, Desktop App Options, the web app's settings). Returns
 * whether Postern is the default now. Windows leaves the last step to the
 * user: its "Default apps" settings page is opened for that.
 */
export function makeDefaultMailApp(): boolean {
  const [exe, args] = handlerArgs();
  const registered = exe ? app.setAsDefaultProtocolClient("mailto", exe, args) : app.setAsDefaultProtocolClient("mailto");
  const isDefault = registered && isDefaultMailApp();
  if (!isDefault && process.platform === "win32" && !state.smoke) void shell.openExternal("ms-settings:defaultapps");
  return isDefault;
}

/** The same from a menu or the options window: says what happened (the web app's settings show their own message). */
export async function makeDefaultMailAppInteractive(): Promise<boolean> {
  const ok = makeDefaultMailApp();
  if (ok || state.smoke) return ok;
  if (process.platform === "win32") {
    await dialog.showMessageBox({
      type: "info",
      message: tr("Choose Postern in Windows Settings"),
      detail: tr("Windows asks you to confirm your default mail app yourself. Settings is opening: under “Email” (or the link type MAILTO), choose Postern."),
    });
  } else {
    await dialog.showMessageBox({
      type: "warning",
      message: tr("Postern couldn't be made the default mail app"),
      detail: tr("Your computer didn't accept the change. Set the default mail app in your system settings instead."),
    });
  }
  return isDefaultMailApp();
}
