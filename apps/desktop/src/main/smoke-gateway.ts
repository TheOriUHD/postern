/**
 * Smoke test, a Hub behind Cloudflare Access, emulated over https: for this
 * part only, https in the default session and in the sign-in window's session
 * is served by protocol handlers (a protected fake Hub at gw-hub.smoke.test and
 * an Access team at smoke.cloudflareaccess.com).
 *
 * - The connect check sees Access' redirect as "protected" (not an error).
 * - Direct mode: the sign-in window takes the email-code detour and comes back;
 *   the code exchange carries the redirect's gateway headers; the ones in the
 *   answer are stored (encrypted) and handed to the engine; signing out drops them.
 * - Main-process Hub requests never carry the headers to another host.
 * - "Through your Hub": the window may show Access' sign-in page (no bridge
 *   there), and saved gateway headers are injected for the Hub's host only.
 *
 * (Responses of protocol handlers can't set cookies, so the emulated Access
 * remembers per session that its sign-in was passed.)
 */
import { app, net, session } from "electron";
import { createHash } from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { SIGN_IN_PARTITION } from "./app-login";
import { edgeInjectionTarget, syncHubEdgeHeaders } from "./edge-inject";
import { currentEngine, connectToHub, stopDirectEngine, useHub } from "./hub-session";
import { checkHub } from "./hub-check";
import { hubRequest } from "./hub-net";
import { setEngineCommand } from "./engine";
import { state } from "./state";
import { clearToken, hasToken, loadEdgeHeaders, saveToken, tokenFile } from "./token-store";
import { closeHubWindows } from "./windows";

const HUB_HOST = "gw-hub.smoke.test";
const HUB = `https://${HUB_HOST}`;
const ACCESS_HOST = "smoke.cloudflareaccess.com";
const DEVICE_TOKEN = "tok_smoke_gateway_0123456789";
/** Service-token headers in the sign-in redirect, and the (newer) ones in the exchange's answer, which win. */
const EDGE_REDIRECT = { "CF-Access-Client-Id": "smoke-redirect.access", "CF-Access-Client-Secret": "smoke-redirect-secret-0123456789" };
const EDGE_AUTH = { "CF-Access-Client-Id": "smoke-auth.access", "CF-Access-Client-Secret": "smoke-auth-secret-0123456789" };

function assert(cond: unknown, msg: string): asserts cond {
  if (!cond) throw new Error(msg);
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

async function until(cond: () => boolean | Promise<boolean>, what: string, timeoutMs = 10_000): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      if (await cond()) return;
    } catch {
      // not yet
    }
    await sleep(50);
  }
  throw new Error(`timed out waiting for ${what}`);
}

function b64url(buf: Buffer): string {
  return buf.toString("base64url");
}

const html = (body: string) => new Response(`<!doctype html>${body}`, { headers: { "Content-Type": "text/html; charset=utf-8" } });
const redirect = (location: string) => new Response(null, { status: 302, headers: { Location: location } });

interface Emulation {
  steps: string[];
  /** Every request: URL and the service-token secret it carried. */
  seen: { session: "default" | "sign-in"; url: string; secret: string | null }[];
  exchangeEdge: string | null;
  browserPassed: boolean;
}

function serviceToken(req: Request): "redirect" | "auth" | null {
  const id = req.headers.get("cf-access-client-id");
  const secret = req.headers.get("cf-access-client-secret");
  for (const [name, h] of [["redirect", EDGE_REDIRECT], ["auth", EDGE_AUTH]] as const) {
    if (id === h["CF-Access-Client-Id"] && secret === h["CF-Access-Client-Secret"]) return name;
  }
  return null;
}

/** Cloudflare Access in front of the fake Hub, and the fake Hub behind it, for one session. */
function handler(em: Emulation, which: "default" | "sign-in", codes: Map<string, { challenge: string; state: string }>) {
  return async (req: Request): Promise<Response> => {
    const u = new URL(req.url);
    em.seen.push({ session: which, url: req.url, secret: req.headers.get("cf-access-client-secret") });
    if (u.host === ACCESS_HOST) {
      if (req.method === "GET" && u.pathname.startsWith("/cdn-cgi/access/login/")) {
        em.steps.push(`${which}:access-login`);
        const action = `https://${ACCESS_HOST}/cdn-cgi/access/verify-code/${HUB_HOST}?redirect_url=${encodeURIComponent(u.searchParams.get("redirect_url") ?? "/")}`;
        // The sign-in window "types the email code" itself; the Hub window just shows the page.
        const auto = which === "sign-in" ? `<script>setTimeout(() => document.forms[0].submit(), 50)</script>` : "";
        return html(`<title>Sign in ・ Cloudflare Access</title><h1 id="access">Get a login code emailed to you</h1><form method="post" action="${action}"><input name="code" value="123456"></form>${auto}`);
      }
      if (req.method === "POST" && u.pathname.startsWith("/cdn-cgi/access/verify-code/")) {
        em.steps.push(`${which}:verify-code`);
        return redirect(`${HUB}/cdn-cgi/access/authorized?token=smoke&redirect_url=${encodeURIComponent(u.searchParams.get("redirect_url") ?? "/")}`);
      }
      return new Response("not here", { status: 404 });
    }
    if (u.host !== HUB_HOST) return new Response("not found", { status: 404 });
    if (u.pathname === "/cdn-cgi/access/authorized") {
      em.steps.push(`${which}:authorized`);
      if (which === "sign-in") em.browserPassed = true;
      return redirect(u.searchParams.get("redirect_url") ?? "/");
    }
    if (u.pathname === "/moved") return redirect("https://elsewhere.smoke.test/api/v1/info");
    // Access: the browser after its sign-in, or a valid service token; everyone else to the sign-in page.
    const token = serviceToken(req);
    if (!(which === "sign-in" && em.browserPassed) && !token) {
      return redirect(`https://${ACCESS_HOST}/cdn-cgi/access/login/${HUB_HOST}?kid=smoke&redirect_url=${encodeURIComponent(u.pathname + u.search)}`);
    }
    if (u.pathname === "/api/v1/info") {
      return Response.json({
        name: "Gateway Smoke Hub",
        version: "0.0.0-smoke",
        apiVersion: 1,
        capabilities: [],
        setupRequired: false,
        publicUrl: HUB,
        auth: { password: true, passkeys: true, oidc: null, registration: "invite" },
        webPushPublicKey: null,
      });
    }
    if (u.pathname === "/app-login") {
      em.steps.push(`${which}:app-login`);
      const q = u.searchParams;
      const code = `code_${Math.random().toString(36).slice(2)}`;
      codes.set(code, { challenge: q.get("code_challenge") ?? "", state: q.get("state") ?? "" });
      const edge = b64url(Buffer.from(JSON.stringify(EDGE_REDIRECT)));
      const target = `postern://auth?code=${encodeURIComponent(code)}&state=${encodeURIComponent(q.get("state") ?? "")}&edge=${edge}`;
      return html(`<title>Sign in</title><h1>Gateway Hub sign-in</h1><script>setTimeout(() => { location.href = ${JSON.stringify(target)}; }, 50);</script>`);
    }
    if (u.pathname === "/api/v1/auth/app-token" && req.method === "POST") {
      em.exchangeEdge = token;
      const { code, codeVerifier } = (await req.json()) as { code: string; codeVerifier: string };
      const flow = codes.get(code);
      codes.delete(code);
      if (!flow || b64url(createHash("sha256").update(codeVerifier).digest()) !== flow.challenge) {
        return Response.json({ error: { code: "invalid_request", message: "This sign-in code is invalid or has expired." } }, { status: 400 });
      }
      const now = new Date().toISOString();
      return Response.json({
        user: { id: "usr_gw", email: "ada@example.com", name: "Ada", role: "admin", totpEnabled: false, passkeyCount: 0, createdAt: now },
        device: { id: "dev_gw", name: "Postern", client: "desktop", platform: "macOS", createdAt: now, lastSeenAt: now, current: true, pushEnabled: false },
        token: DEVICE_TOKEN,
        edgeHeaders: EDGE_AUTH,
      });
    }
    if (u.pathname === "/api/v1/auth/logout") return new Response(null, { status: 204 });
    return html(`<title>Gateway Hub</title><h1>Gateway Hub</h1>`);
  };
}

async function engineState(): Promise<Record<string, unknown>> {
  assert(state.appOrigin, "no engine origin");
  return (await (await net.fetch(`${state.appOrigin}/__state`, { cache: "no-store" })).json()) as Record<string, unknown>;
}

export async function runGatewaySmoke(report: Record<string, unknown>, smokeExternal: string[]): Promise<void> {
  const out: Record<string, unknown> = {};
  report.gateway = out;
  const em: Emulation = { steps: [], seen: [], exchangeEdge: null, browserPassed: false };
  const codes = new Map<string, { challenge: string; state: string }>();
  const ses = session.defaultSession;
  const signInSes = session.fromPartition(SIGN_IN_PARTITION);
  ses.protocol.handle("https", handler(em, "default", codes));
  signInSes.protocol.handle("https", handler(em, "sign-in", codes));
  setEngineCommand({
    cmd: process.execPath,
    args: [path.join(app.getAppPath(), "scripts", "fake-engine.mjs")],
    env: { ELECTRON_RUN_AS_NODE: "1", FAKE_ENGINE_EXPECT_TOKEN: DEVICE_TOKEN },
  });
  try {
    // 1. Access' redirect means "protected", named after the host (and its sign-in page isn't fetched).
    const gated = await checkHub(HUB);
    assert(gated.ok && gated.gateway === "cloudflare-access" && gated.info.name === HUB_HOST && gated.url === HUB, `protected check ${JSON.stringify(gated)}`);
    assert(!em.seen.some((s) => s.url.includes(ACCESS_HOST)), "the check must not load Access' sign-in page");

    // 2. Direct mode: Access detour in the sign-in window, then the Hub's sign-in, exchange, engine.
    const externalBefore = smokeExternal.length;
    const connected = await connectToHub(HUB, true, "direct");
    assert(connected.ok, `connect through Access: ${JSON.stringify(connected)} (steps ${em.steps.join(", ")})`);
    const steps = em.steps.join(" → ");
    assert(steps === "sign-in:access-login → sign-in:verify-code → sign-in:authorized → sign-in:app-login", `Access detour: ${steps}`);
    assert(smokeExternal.length === externalBefore, `Access pages went to the browser: ${smokeExternal.slice(externalBefore).join(", ")}`);
    assert(em.exchangeEdge === "redirect", `the code exchange must carry the redirect's gateway headers (got ${em.exchangeEdge})`);
    assert(!connected.gateway && connected.info.name === "Gateway Smoke Hub", `real Hub information after sign-in: ${JSON.stringify(connected)}`);
    assert(state.hubName === "Gateway Smoke Hub", `Hub name ${state.hubName}`);
    const engine = currentEngine();
    assert(engine?.running && engine.hasEdgeHeaders, "engine without gateway headers");
    const eng = await engineState();
    assert(JSON.stringify(eng.edgeHeaders) === JSON.stringify(EDGE_AUTH), `engine POSTERN_HUB_EDGE_HEADERS ${JSON.stringify(eng.edgeHeaders)}`);
    assert(eng.hubToken === DEVICE_TOKEN, "engine token");
    assert(!(eng.argv as string[]).some((a) => a.includes("secret") || a.includes(DEVICE_TOKEN)), "secrets on the engine's argv");
    assert(JSON.stringify(loadEdgeHeaders(HUB)) === JSON.stringify(EDGE_AUTH), "stored gateway headers (the exchange's answer wins)");
    const stored = fs.readFileSync(tokenFile(), "utf8");
    assert(stored.includes(HUB) && !stored.includes(EDGE_AUTH["CF-Access-Client-Secret"]) && !stored.includes(EDGE_REDIRECT["CF-Access-Client-Secret"]), "gateway headers must be stored, encrypted");
    // A known Hub is checked with its saved headers: no "protected" detour any more.
    const known = await checkHub(HUB);
    assert(known.ok && !known.gateway && known.info.name === "Gateway Smoke Hub", `known Hub check ${JSON.stringify(known)}`);
    out.direct = { steps, exchange: em.exchangeEdge, engineEdge: Object.keys(eng.edgeHeaders as object), name: state.hubName };

    // 3. Signed out by the Hub: the gateway headers go with the token.
    await net.fetch(`${state.appOrigin}/__signout`, { method: "POST", cache: "no-store" }).catch(() => undefined);
    await until(() => !hasToken(HUB) && !currentEngine(), "signed out behind Access");
    assert(loadEdgeHeaders(HUB) === null, "gateway headers not cleared on sign-out");

    // 4. The headers never follow a redirect to another host; Access' redirect ends API calls.
    em.seen.length = 0;
    const moved = await hubRequest(`${HUB}/moved`, { edgeHeaders: EDGE_AUTH, redirect: "follow" });
    assert(moved.kind === "gateway", `redirect off the Hub with gateway headers: ${moved.kind}`);
    assert(!em.seen.some((s) => s.url.includes("elsewhere.smoke.test")), "followed a redirect to another host with the service token");
    const movedPlain = await hubRequest(`${HUB}/moved`, { edgeHeaders: null, redirect: "follow" });
    assert(movedPlain.kind === "response" && movedPlain.url === "https://elsewhere.smoke.test/api/v1/info", `plain redirect ${JSON.stringify(movedPlain.kind)}`);
    const api = await hubRequest(`${HUB}/api/v1/auth/app-token`, { method: "POST", body: "{}", headers: { "Content-Type": "application/json" } });
    assert(api.kind === "gateway" && api.location.startsWith(`https://${ACCESS_HOST}/`), `API redirect ${JSON.stringify(api)}`);
    assert(em.seen.every((s) => s.secret === null || new URL(s.url).host === HUB_HOST), "service token sent to another host");
    out.requests = { redirectOffHub: moved.kind, accessOnApi: api.kind };

    // 5. "Through your Hub" without saved headers: Access' sign-in page shows in the window, without the bridge.
    const externalBefore2 = smokeExternal.length;
    await useHub(HUB, HUB_HOST, "remote");
    const win = state.primary;
    assert(win, "no window for the protected Hub");
    await until(() => !win.webContents.isLoading() && win.webContents.getURL().startsWith(`https://${ACCESS_HOST}/`), "Access sign-in page in the Hub window");
    const page = (await win.webContents.executeJavaScript(`({ access: !!document.querySelector('#access'), bridge: typeof window.mailclientDesktop })`)) as {
      access: boolean;
      bridge: string;
    };
    assert(page.access && page.bridge === "undefined", `Access page in the Hub window ${JSON.stringify(page)}`);
    assert(smokeExternal.length === externalBefore2, `Access page went to the browser: ${smokeExternal.slice(externalBefore2).join(", ")}`);
    assert(edgeInjectionTarget() === null, "no saved gateway headers: nothing to inject");
    // 6. With saved headers (signed in before): injected for the Hub's https host, until signed out.
    saveToken(HUB, "tok_gw_remote", EDGE_AUTH);
    syncHubEdgeHeaders();
    assert(edgeInjectionTarget() === HUB, `injection target ${edgeInjectionTarget()}`);
    clearToken(HUB);
    syncHubEdgeHeaders();
    assert(edgeInjectionTarget() === null, "injection must stop with the token");
    out.remote = { accessPage: true, bridge: page.bridge, injection: "on with saved headers, off after sign-out" };
  } finally {
    await stopDirectEngine();
    setEngineCommand(null);
    clearToken(HUB);
    closeHubWindows();
    ses.protocol.unhandle("https");
    signInSes.protocol.unhandle("https");
  }
}
