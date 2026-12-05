import { app, net, protocol, session, type Session } from "electron";
import path from "node:path";
import { pathToFileURL } from "node:url";
import { LOCAL_HOST, LOCAL_SCHEME } from "../shared/ipc";
import { installDownloads } from "./downloads";
import { originOf, sameOrigin } from "./policy";
import { deliverMailto } from "./routing";
import { applySpellcheck } from "./spellcheck";
import { state } from "./state";

/** Must run before the app is ready. */
export function registerLocalScheme(): void {
  protocol.registerSchemesAsPrivileged([
    { scheme: LOCAL_SCHEME, privileges: { standard: true, secure: true, supportFetchAPI: false, corsEnabled: false } },
  ]);
}

const LOCAL_CSP = [
  "default-src 'none'",
  "script-src 'self'",
  "style-src 'self'",
  "img-src 'self' data:",
  "font-src 'self'",
  "connect-src 'none'",
  "base-uri 'none'",
  "form-action 'none'",
  "frame-ancestors 'none'",
].join("; ");

const TYPES: Record<string, string> = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".woff2": "font/woff2",
};

/** Serves the bundled pages (dist/renderer) at app://desktop/… with a strict CSP. */
export function serveLocalPages(): void {
  const root = path.join(__dirname, "..", "renderer");
  protocol.handle(LOCAL_SCHEME, async (req) => {
    const u = new URL(req.url);
    if (u.host !== LOCAL_HOST) return new Response("not found", { status: 404 });
    const rel = decodeURIComponent(u.pathname).replace(/^\/+/, "") || "connect.html";
    const file = path.resolve(root, rel);
    if (!file.startsWith(root + path.sep)) return new Response("forbidden", { status: 403 });
    const type = TYPES[path.extname(file).toLowerCase()];
    if (!type) return new Response("not found", { status: 404 });
    try {
      const res = await net.fetch(pathToFileURL(file).toString());
      if (!res.ok) return new Response("not found", { status: 404 });
      return new Response(res.body, {
        status: 200,
        headers: {
          "Content-Type": type,
          "Content-Security-Policy": LOCAL_CSP,
          "X-Content-Type-Options": "nosniff",
          "Cache-Control": "no-store",
        },
      });
    } catch {
      return new Response("not found", { status: 404 });
    }
  });
}

/** Permissions the web app may use. Everything else is denied. */
const ALLOWED_PERMISSIONS = new Set(["notifications", "clipboard-sanitized-write"]);

function permitted(origin: string | null, permission: string): boolean {
  return !!origin && origin === state.appOrigin && ALLOWED_PERMISSIONS.has(permission);
}

export function hardenSession(ses: Session = session.defaultSession): void {
  ses.setPermissionRequestHandler((wc, permission, callback, details) => {
    // Navigations to non-web schemes (mailto:, tel:, custom app links) arrive
    // here instead of will-navigate. mailto: from the Hub opens the in-app
    // composer; nothing is ever handed to other apps from here.
    if (permission === "openExternal") {
      const ext = "externalURL" in details && typeof details.externalURL === "string" ? details.externalURL : "";
      if (/^mailto:/i.test(ext) && sameOrigin(wc.getURL(), state.appOrigin)) deliverMailto(wc, ext);
      callback(false);
      return;
    }
    const origin = originOf(details.requestingUrl || wc.getURL());
    callback(permitted(origin, permission));
  });
  ses.setPermissionCheckHandler((_wc, permission, requestingOrigin) => permitted(originOf(requestingOrigin), permission));
  ses.setDevicePermissionHandler(() => false);
  ses.setDisplayMediaRequestHandler((_req, callback) => callback({}));
  applySpellcheck(ses);
  installDownloads(ses);
  // The web app signs out because the user asked: remember when, so the notice that follows
  // ("Signed out") isn't worded like an alarm ("You were signed out").
  ses.webRequest.onBeforeRequest({ urls: ["*://*/api/v1/auth/logout"] }, (details, callback) => {
    if (details.method === "POST" && sameOrigin(details.url, state.appOrigin)) state.userSignOutAt = Date.now();
    callback({});
  });
  // Identify the desktop app to the Hub (device names, diagnostics).
  ses.setUserAgent(`${ses.getUserAgent()} PosternDesktop/${app.getVersion()}`);
}
