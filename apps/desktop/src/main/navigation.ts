/**
 * Navigation and content policy for every web contents:
 * - Only the app origin (the Hub, or the local mail engine in direct mode) and
 *   the app's own app://desktop pages load in-app.
 * - The direct-mode sign-in window may only show the Hub's origin; it hands
 *   the postern://auth redirect to its owner instead of navigating.
 * - Everything else opens in the system browser (http, https and mailto only).
 * - mailto: links inside the Hub go to the in-app composer.
 * - Single sign-on (OIDC) may leave the Hub origin in-app, but only for a flow
 *   started at the Hub's /api/v1/auth/oidc/start, and only over https.
 * - A Hub behind Cloudflare Access sends the browser to its sign-in page
 *   (https://<team>.cloudflareaccess.com) first: allowed in-app, top level only,
 *   in the sign-in window and in the Hub's own web app ("through your Hub").
 *   The way back, {hub}/cdn-cgi/access/authorized, is on the Hub's origin.
 * - <webview> is never allowed. Context menu: spelling, links, images, text.
 */
import { BrowserWindow, Menu, clipboard, screen, shell, type MenuItemConstructorOptions, type WebContents } from "electron";
import { LOCAL_ORIGIN } from "../shared/ipc";
import { isAccessLoginUrl, isAuthRedirect } from "./direct-policy";
import { saveWithPanel } from "./downloads";
import { isAllowedExternal, sameOrigin } from "./policy";
import { cascadeBounds } from "./shell-policy";
import { languageName, spellcheckState, SPELLING_SYSTEM_MANAGED, toggleSpellLanguage } from "./spellcheck";
import { state } from "./state";
import { adoptHubWindow, hubWindowOptions } from "./windows";
import { tr } from "./i18n";

/** Chromium's built-in PDF viewer: the frame it runs in when a page previews a PDF. */
const PDF_VIEWER = "chrome-extension://mhjfbmdgcfjbbpaeojofohoefgiehjai/";

/**
 * Back / Forward inside the app (menu, mouse buttons, trackpad swipe): only
 * between pages of the app itself, never back onto the shell's own pages or a
 * one-time sign-in address.
 */
export function goHistory(contents: WebContents, delta: -1 | 1): boolean {
  if (contents.isDestroyed() || !sameOrigin(contents.getURL(), state.appOrigin)) return false;
  const history = contents.navigationHistory;
  const index = history.getActiveIndex() + delta;
  if (index < 0 || index >= history.length()) return false;
  const entry = history.getEntryAtIndex(index);
  if (!entry || !sameOrigin(entry.url, state.appOrigin)) return false;
  try {
    if (new URL(entry.url).pathname.startsWith("/api/")) return false;
  } catch {
    return false;
  }
  history.goToIndex(index);
  return true;
}

function mailtoAddress(url: string): string {
  try {
    return decodeURIComponent(url.replace(/^mailto:/i, "").split("?")[0] ?? "").trim();
  } catch {
    return "";
  }
}

export interface NavigationHooks {
  /** A mailto: link was clicked inside a Hub page. */
  onMailto: (contents: WebContents, url: string) => void;
}

const SSO_WINDOW_MS = 10 * 60 * 1000;
const ssoUntil = new WeakMap<WebContents, number>();

interface SignInContext {
  hubOrigin: string;
  onRedirect: (url: string) => void;
}
const signInContexts = new WeakMap<WebContents, SignInContext>();

/** Marks a web contents as the direct-mode sign-in window for `hubOrigin`. */
export function registerSignInContents(contents: WebContents, hubOrigin: string, onRedirect: (url: string) => void): void {
  signInContexts.set(contents, { hubOrigin, onRedirect });
}

export function signInContext(contents: WebContents): SignInContext | undefined {
  return signInContexts.get(contents);
}

/** The origin a web contents may show: the Hub for the sign-in window, else the app origin. */
function originFor(contents: WebContents): string | null {
  return signInContexts.get(contents)?.hubOrigin ?? state.appOrigin;
}

function isLocalPage(url: string): boolean {
  return url === LOCAL_ORIGIN || url.startsWith(LOCAL_ORIGIN + "/");
}

function isSsoStart(url: string, origin: string | null): boolean {
  if (!sameOrigin(url, origin)) return false;
  try {
    return new URL(url).pathname.startsWith("/api/v1/auth/oidc/start");
  } catch {
    return false;
  }
}

export function openExternal(url: string): void {
  if (!isAllowedExternal(url)) return;
  if (state.smoke) state.smokeExternal.push(url);
  else void shell.openExternal(url);
}

function inSso(contents: WebContents): boolean {
  const until = ssoUntil.get(contents);
  return until !== undefined && until > Date.now();
}

/**
 * Whether a web contents may show Cloudflare Access' sign-in page: the sign-in
 * window, and the windows showing the Hub's own web app ("through your Hub").
 * Never the local engine's windows (direct mode) or the connect screen.
 */
function mayPassAccess(contents: WebContents): boolean {
  if (signInContexts.has(contents)) return true;
  if (state.mode !== "remote") return false;
  const win = BrowserWindow.fromWebContents(contents);
  return !!win && state.hubWindows.has(win);
}

/** Decides a top-level navigation. Returns true when it may proceed in-app. */
function allowTopLevel(contents: WebContents, url: string): boolean {
  const origin = originFor(contents);
  // Hub pages must never navigate to the app's own pages (they have a more
  // privileged API); only the main process loads those.
  if (isLocalPage(url)) return !signInContexts.has(contents) && isLocalPage(contents.getURL());
  if (sameOrigin(url, origin)) {
    if (isSsoStart(url, origin)) ssoUntil.set(contents, Date.now() + SSO_WINDOW_MS);
    return true;
  }
  if (isAccessLoginUrl(url) && mayPassAccess(contents)) return true;
  if (inSso(contents) && url.startsWith("https://")) return true;
  return false;
}

export function installNavigationGuards(contents: WebContents, hooks: NavigationHooks): void {
  contents.on("will-attach-webview", (e) => e.preventDefault());

  const onTopLevel = (e: Electron.Event, url: string) => {
    const signIn = signInContexts.get(contents);
    if (signIn && isAuthRedirect(url)) {
      e.preventDefault();
      signIn.onRedirect(url);
      return;
    }
    if (allowTopLevel(contents, url)) return;
    e.preventDefault();
    if (/^mailto:/i.test(url) && !signIn && sameOrigin(contents.getURL(), state.appOrigin)) hooks.onMailto(contents, url);
    else openExternal(url);
  };
  contents.on("will-navigate", (e) => onTopLevel(e, e.url));
  contents.on("will-redirect", (e) => {
    if (e.isMainFrame) onTopLevel(e, e.url);
  });
  contents.on("did-navigate", (_e, url) => {
    const origin = originFor(contents);
    if (sameOrigin(url, origin) && !isSsoStart(url, origin)) ssoUntil.delete(contents);
  });

  // Links clicked inside (sandboxed) sub-frames, e.g. a mail body without
  // target=_blank: never navigate the frame to the web, open the browser.
  contents.on("will-frame-navigate", (e) => {
    if (e.isMainFrame) return;
    const url = e.url;
    if (url.startsWith("about:") || url.startsWith("data:") || url.startsWith("blob:") || sameOrigin(url, originFor(contents))) return;
    // The PDF preview: Chromium's own viewer, in app windows only.
    if (url.startsWith(PDF_VIEWER) && !signInContexts.has(contents) && sameOrigin(contents.getURL(), state.appOrigin)) return;
    e.preventDefault();
    if (signInContexts.has(contents)) return; // the sign-in window never hands sub-frame links on
    if (/^mailto:/i.test(url)) hooks.onMailto(contents, url);
    else openExternal(url);
  });

  contents.setWindowOpenHandler(({ url }) => {
    if (signInContexts.has(contents)) {
      // Help links etc. from the Hub's sign-in page open in the browser; nothing opens in-app.
      if (/^https?:/i.test(url)) openExternal(url);
      return { action: "deny" };
    }
    if (sameOrigin(url, state.appOrigin) && sameOrigin(contents.getURL(), state.appOrigin)) {
      // "Open in new window": another app window with the same locked-down settings, next to the one it came from.
      const from = BrowserWindow.fromWebContents(contents);
      const fromBounds = from && !from.isDestroyed() ? from.getBounds() : null;
      const area = (fromBounds ? screen.getDisplayMatching(fromBounds) : screen.getPrimaryDisplay()).workArea;
      return { action: "allow", overrideBrowserWindowOptions: { ...hubWindowOptions(), ...cascadeBounds(fromBounds, { width: 1100, height: 780 }, area) } };
    }
    if (/^mailto:/i.test(url) && sameOrigin(contents.getURL(), state.appOrigin)) hooks.onMailto(contents, url);
    else openExternal(url);
    return { action: "deny" };
  });
  contents.on("did-create-window", (win) => {
    adoptHubWindow(win, false);
    win.once("ready-to-show", () => {
      if (!state.smoke && !win.isDestroyed()) win.show();
    });
  });

  contents.on("context-menu", (_e, params) => {
    const items: MenuItemConstructorOptions[] = [];
    const sep = () => {
      if (items.length && items[items.length - 1]?.type !== "separator") items.push({ type: "separator" });
    };
    const inApp = !signInContexts.has(contents) && sameOrigin(contents.getURL(), state.appOrigin);
    if (params.misspelledWord) {
      for (const s of params.dictionarySuggestions.slice(0, 5)) {
        items.push({ label: s, click: () => contents.replaceMisspelling(s) });
      }
      if (params.dictionarySuggestions.length === 0) items.push({ label: tr("No suggestions"), enabled: false });
      items.push({
        label: tr("Add to Dictionary"),
        click: () => contents.session.addWordToSpellCheckerDictionary(params.misspelledWord),
      });
      sep();
    }
    if (/^mailto:/i.test(params.linkURL)) {
      // An address in a mail: write to it here, not in whatever the system's mail app is.
      const to = mailtoAddress(params.linkURL);
      if (inApp) items.push({ label: to && to.length <= 60 ? tr("New Message to {to}", { to }) : tr("New Message"), click: () => hooks.onMailto(contents, params.linkURL) });
      if (to) items.push({ label: tr("Copy Email Address"), click: () => clipboard.writeText(to) });
      sep();
    } else if (params.linkURL && isAllowedExternal(params.linkURL) && !sameOrigin(params.linkURL, originFor(contents))) {
      items.push({ label: tr("Open Link in Browser"), click: () => openExternal(params.linkURL) });
      items.push({ label: tr("Copy Link Address"), click: () => clipboard.writeText(params.linkURL) });
      sep();
    }
    if (params.mediaType === "image" && params.hasImageContents) {
      items.push({ label: tr("Copy Image"), click: () => contents.copyImageAt(params.x, params.y) });
      if (inApp && params.srcURL) items.push({ label: tr("Save Image As…"), click: () => saveWithPanel(contents, params.srcURL) });
      sep();
    }
    const f = params.editFlags;
    const selection = params.selectionText.trim();
    if (params.isEditable) {
      items.push({ role: "undo", label: tr("Undo"), enabled: f.canUndo }, { role: "redo", label: tr("Redo"), enabled: f.canRedo }, { type: "separator" });
      items.push({ role: "cut", label: tr("Cut"), enabled: f.canCut }, { role: "copy", label: tr("Copy"), enabled: f.canCopy }, { role: "paste", label: tr("Paste"), enabled: f.canPaste });
      items.push({ role: "pasteAndMatchStyle", label: tr("Paste and Match Style"), enabled: f.canPaste });
      items.push({ role: "selectAll", label: tr("Select All"), enabled: f.canSelectAll });
      if (inApp && !SPELLING_SYSTEM_MANAGED) {
        // Which languages are checked (Windows, Linux; a Mac follows the system's own setting).
        const spell = spellcheckState(contents.session);
        if (spell.enabled && spell.available.length) {
          sep();
          items.push({
            label: tr("Spelling Languages"),
            submenu: [...spell.available]
              .sort((a, b) => languageName(a).localeCompare(languageName(b)))
              .map((code) => ({
                label: languageName(code),
                type: "checkbox" as const,
                checked: spell.languages.includes(code),
                click: () => toggleSpellLanguage(code, contents.session),
              })),
          });
        }
      }
    } else if (selection) {
      items.push({ role: "copy", label: tr("Copy") });
    }
    if (selection && process.platform === "darwin") {
      sep();
      const shown = selection.length > 24 ? `${selection.slice(0, 24)}…` : selection;
      items.push({ label: tr("Look Up “{text}”", { text: shown }), click: () => contents.showDefinitionForSelection() });
    }
    if (state.dev) {
      sep();
      items.push({ label: tr("Inspect Element"), click: () => contents.inspectElement(params.x, params.y) });
    }
    while (items.length && items[items.length - 1]?.type === "separator") items.pop();
    if (items.length === 0) return;
    const win = BrowserWindow.fromWebContents(contents);
    Menu.buildFromTemplate(items).popup(win ? { window: win } : {});
  });
}
