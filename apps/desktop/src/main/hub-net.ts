/**
 * Requests from the main process to the Hub, over Chromium's network stack
 * (system proxy settings and trust store), with redirects handled here:
 *
 * - The Hub's gateway headers (Cloudflare Access service token) are added for
 *   the Hub's own https host only (edgeHeadersFor) and are never carried along
 *   to another host.
 * - Cloudflare Access asking for a sign-in (a redirect to *.cloudflareaccess.com
 *   or to /cdn-cgi/access/ on the Hub's host) ends the request as `gateway`.
 *   With redirect "api", so does any redirect to another host (isGatewayRedirect:
 *   the Hub's API never sends one).
 *
 * net.fetch can't do this: in Electron it rejects redirect "manual" and its
 * responses carry no final URL.
 */
import { net } from "electron";
import { edgeHeadersFor, isAccessRedirect, isDowngradeRedirect, isGatewayRedirect, type EdgeHeaders } from "./direct-policy";
import { originOf } from "./policy";

export interface HubRequestInit {
  method?: "GET" | "POST";
  headers?: Record<string, string>;
  body?: string;
  /** Gateway headers for the Hub at `hubUrl` (default: the request URL's origin). */
  edgeHeaders?: EdgeHeaders | null;
  hubUrl?: string;
  timeoutMs?: number;
  /**
   * "api" (default): any redirect to another host counts as the gateway.
   * "follow": other redirects are followed (without gateway headers off the Hub's host).
   */
  redirect?: "api" | "follow";
}

export type HubResponse =
  | { kind: "response"; status: number; statusText: string; url: string; headers: Record<string, string>; body: Buffer }
  | { kind: "gateway"; url: string; location: string };

export class HubRequestError extends Error {
  constructor(message: string, name = "Error") {
    super(message);
    this.name = name;
  }
}

const MAX_REDIRECTS = 5;

/** One request to the Hub. Rejects on network errors ("net::ERR_…") and timeouts (name "TimeoutError"). */
export function hubRequest(url: string, init: HubRequestInit = {}): Promise<HubResponse> {
  const hubUrl = init.hubUrl ?? originOf(url) ?? url;
  const mode = init.redirect ?? "api";
  return new Promise<HubResponse>((resolve, reject) => {
    let settled = false;
    let current = url;
    let hops = 0;
    const req = net.request({ url, method: init.method ?? "GET", redirect: "manual", credentials: "omit", cache: "no-store" });
    const settle = (fn: () => void) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      fn();
    };
    const timer = setTimeout(() => {
      settle(() => reject(new HubRequestError(`The operation was aborted due to timeout`, "TimeoutError")));
      req.abort();
    }, init.timeoutMs ?? 20_000);

    for (const [k, v] of Object.entries(init.headers ?? {})) req.setHeader(k, v);
    const edge = edgeHeadersFor(url, hubUrl, init.edgeHeaders);
    for (const [k, v] of Object.entries(edge ?? {})) req.setHeader(k, v);

    req.on("redirect", (status, _method, redirectUrl) => {
      const location = redirectUrl;
      if (isDowngradeRedirect(current, location)) {
        // https → http: the Authorization header and the request body would go out in the clear.
        settle(() => reject(new HubRequestError("net::ERR_UNSAFE_REDIRECT")));
        req.abort();
        return;
      }
      const toGateway = isAccessRedirect(current, location) || (mode === "api" && isGatewayRedirect(current, status, location));
      const leavesHub = !edgeHeadersFor(location, hubUrl, edge) && !!edge;
      if (toGateway || leavesHub || ++hops > MAX_REDIRECTS) {
        // A gateway sign-in page, or a hop that would carry the service token to another host.
        settle(() => (toGateway || leavesHub ? resolve({ kind: "gateway", url: current, location }) : reject(new HubRequestError("net::ERR_TOO_MANY_REDIRECTS"))));
        req.abort();
        return;
      }
      current = location;
      req.followRedirect();
    });
    req.on("response", (res) => {
      const chunks: Buffer[] = [];
      res.on("data", (c: Buffer) => chunks.push(c));
      res.on("end", () => {
        const headers: Record<string, string> = {};
        for (const [k, v] of Object.entries(res.headers)) headers[k.toLowerCase()] = Array.isArray(v) ? v.join(", ") : String(v);
        settle(() => resolve({ kind: "response", status: res.statusCode, statusText: res.statusMessage, url: current, headers, body: Buffer.concat(chunks) }));
      });
      res.on("error", (err: Error) => settle(() => reject(err)));
    });
    req.on("error", (err) => settle(() => reject(err)));
    req.on("abort", () => settle(() => reject(new HubRequestError("net::ERR_ABORTED"))));
    if (init.body !== undefined) req.write(init.body);
    req.end();
  });
}

/** Parses a JSON body; undefined when it isn't JSON. */
export function jsonBody(res: Extract<HubResponse, { kind: "response" }>): unknown {
  try {
    return JSON.parse(res.body.toString("utf8"));
  } catch {
    return undefined;
  }
}
