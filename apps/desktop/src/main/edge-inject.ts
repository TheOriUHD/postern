/**
 * "Through your Hub" (remote mode) behind Cloudflare Access: when this computer
 * has the Hub's Access service-token headers (saved with its device token from
 * a direct-mode sign-in), every request the app windows make to the Hub, the
 * web app's WebSocket included, carries them, so Access lets them through
 * without its email-code page. Only for the Hub's own host and only over TLS
 * (edgeHeadersFor); pages can't read the headers.
 */
import { session } from "electron";
import { edgeHeadersFor, type EdgeHeaders } from "./direct-policy";
import { state } from "./state";
import { loadEdgeHeaders } from "./token-store";

let active: { hubUrl: string; host: string; headers: EdgeHeaders } | null = null;

/** Re-reads the current Hub and its saved gateway headers (after connecting, switching or signing out). */
export function syncHubEdgeHeaders(): void {
  const hubUrl = state.mode === "remote" ? state.hubUrl : null;
  const headers = hubUrl ? loadEdgeHeaders(hubUrl) : null;
  let next: typeof active = null;
  if (hubUrl && headers && edgeHeadersFor(hubUrl, hubUrl, headers)) {
    next = { hubUrl, host: new URL(hubUrl).host, headers };
  }
  if (JSON.stringify(next) === JSON.stringify(active)) return;
  active = next;
  const wr = session.defaultSession.webRequest;
  if (!next) {
    wr.onBeforeSendHeaders(null);
    return;
  }
  const { hubUrl: url, host, headers: h } = next;
  wr.onBeforeSendHeaders({ urls: [`https://${host}/*`, `wss://${host}/*`] }, (details, callback) => {
    const add = edgeHeadersFor(details.url, url, h);
    callback({ requestHeaders: add ? { ...details.requestHeaders, ...add } : details.requestHeaders });
  });
}

/** Diagnostics and smoke test: the Hub whose requests get gateway headers, if any. */
export function edgeInjectionTarget(): string | null {
  return active?.hubUrl ?? null;
}
