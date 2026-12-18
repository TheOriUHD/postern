import type { SocketFactory, SocketLike } from "@postern/core";
import type { EdgeHeaders } from "@postern/protocol";

import { noteEngineLockMessage } from "./accountLock";

/** Close codes the Hub uses for ended sessions (4001 revoked, 4401 unauthorized). */
export const AUTH_CLOSE_CODES = new Set([4001, 4401]);

/**
 * WebSocket factory that reports auth-related close codes to the app before
 * core's SyncEngine sees the close, so the app can sign out instead of letting
 * the engine reconnect in a loop with a dead token.
 */
export function authAwareSocketFactory(onAuthClose: (code: number) => void, edgeHeaders?: EdgeHeaders): SocketFactory {
  return (url) => {
    // React Native's WebSocket takes request headers as a third argument (Cloudflare Access).
    const WS = (globalThis as { WebSocket?: new (url: string, protocols?: string | string[], options?: { headers: Record<string, string> }) => WebSocket })
      .WebSocket;
    if (!WS) throw new Error("WebSocket is not available");
    const ws = edgeHeaders && Object.keys(edgeHeaders).length ? new WS(url, undefined, { headers: { ...edgeHeaders } }) : new WS(url);
    const proxy: SocketLike = {
      get readyState() {
        return ws.readyState;
      },
      send: (data) => ws.send(data),
      close: (code, reason) => ws.close(code, reason),
      onopen: null,
      onmessage: null,
      onclose: null,
      onerror: null,
    };
    ws.onopen = (ev) => proxy.onopen?.(ev);
    ws.onmessage = (ev) => {
      // Zero-access: the in-app engine says whether it could unlock the Hub. Core doesn't know
      // these messages (it ignores them); the app's unlock screen does.
      if (typeof ev.data === "string" && ev.data.includes('"account.')) {
        if (/"type"\s*:\s*"account\.locked"/.test(ev.data)) noteEngineLockMessage(true);
        else if (/"type"\s*:\s*"account\.unlocked"/.test(ev.data)) noteEngineLockMessage(false);
      }
      proxy.onmessage?.({ data: ev.data });
    };
    ws.onerror = (ev) => proxy.onerror?.(ev);
    ws.onclose = (ev) => {
      if (AUTH_CLOSE_CODES.has(ev.code)) {
        onAuthClose(ev.code);
        return; // don't hand the close to the engine: no reconnect attempt
      }
      proxy.onclose?.({ code: ev.code, reason: ev.reason });
    };
    return proxy;
  };
}
