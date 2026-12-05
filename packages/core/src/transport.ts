/**
 * The transport is the only thing that touches the network. The real
 * implementation wraps `fetch` and `WebSocket`; FakeHub implements the same
 * interfaces in memory, so the API client, sync engine and UI don't know the difference.
 */

export interface TransportRequest {
  method: "GET" | "POST" | "PUT" | "PATCH" | "DELETE";
  /** Absolute URL or a path starting with "/" (resolved against the base URL by fetchTransport). */
  url: string;
  headers: Record<string, string>;
  body?: string | FormData | Blob | null;
  credentials?: "include" | "omit" | "same-origin";
  signal?: AbortSignal;
  /** Let the request finish after the page is gone (fetch keepalive). Transports may ignore it. */
  keepalive?: boolean;
}

export interface TransportResponse {
  status: number;
  /** Final URL after redirects (fetch Response.url), when known. */
  url?: string;
  headers: { get(name: string): string | null };
  json(): Promise<unknown>;
  text(): Promise<string>;
  blob(): Promise<Blob>;
}

export type Transport = (req: TransportRequest) => Promise<TransportResponse>;

export function fetchTransport(fetchImpl: typeof fetch = globalThis.fetch.bind(globalThis)): Transport {
  return async (req) => {
    const res = await fetchImpl(req.url, {
      method: req.method,
      headers: req.headers,
      body: req.body ?? undefined,
      credentials: req.credentials,
      signal: req.signal,
      ...(req.keepalive ? { keepalive: true } : {}),
    });
    return res;
  };
}

/** Minimal WebSocket surface used by the sync engine (browser WebSocket and RN WebSocket both fit). */
export interface SocketLike {
  readonly readyState: number;
  send(data: string): void;
  close(code?: number, reason?: string): void;
  onopen: ((ev: unknown) => void) | null;
  onmessage: ((ev: { data: unknown }) => void) | null;
  onclose: ((ev: { code?: number; reason?: string }) => void) | null;
  onerror: ((ev: unknown) => void) | null;
}

export type SocketFactory = (url: string) => SocketLike;

export const browserSocketFactory: SocketFactory = (url) => {
  const WS = (globalThis as { WebSocket?: new (url: string) => SocketLike }).WebSocket;
  if (!WS) throw new Error("WebSocket is not available in this environment");
  return new WS(url);
};

export const SOCKET_OPEN = 1;
