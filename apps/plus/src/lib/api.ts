/**
 * The portal's API client. Same origin as the service; the session is an HttpOnly cookie.
 * Every request that changes something carries `X-Postern-Plus: 1` (the service's CSRF check).
 */
import { getLang } from "./i18n";

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly details: Record<string, unknown> | undefined;
  /** Seconds until a rate-limited request may be tried again. */
  readonly retryAfter: number | undefined;

  constructor(status: number, code: string, message: string, details?: Record<string, unknown>, retryAfter?: number) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.details = details;
    this.retryAfter = retryAfter;
  }

  static is(e: unknown, code?: string): e is ApiError {
    return e instanceof ApiError && (code === undefined || e.code === code);
  }
}

/** The request never reached the service (offline, DNS, the service is down). */
export class NetworkError extends Error {
  constructor() {
    super("network");
    this.name = "NetworkError";
  }
}

export interface RequestOptions {
  /** A 401 is expected here (the session check, signing in): don't treat it as "signed out". */
  quiet401?: boolean;
  signal?: AbortSignal;
}

type Fetch = typeof fetch;

let fetcher: Fetch = (...args) => fetch(...args);
const unauthorizedListeners = new Set<() => void>();

/** For tests: replace fetch. */
export function setFetch(f: Fetch): void {
  fetcher = f;
}

/** Called when a request answers 401 although the portal thought it was signed in. */
export function onUnauthorized(fn: () => void): () => void {
  unauthorizedListeners.add(fn);
  return () => unauthorizedListeners.delete(fn);
}

function retryAfterOf(res: Response, details: Record<string, unknown> | undefined): number | undefined {
  const d = details?.retryAfter;
  if (typeof d === "number" && d >= 0) return d;
  const h = res.headers.get("Retry-After");
  if (h) {
    const n = Number(h);
    if (Number.isFinite(n) && n >= 0) return n;
    const at = Date.parse(h);
    if (!Number.isNaN(at)) return Math.max(0, Math.round((at - Date.now()) / 1000));
  }
  return undefined;
}

/** Turns a failed response into an ApiError, whatever its body looks like. */
export async function errorFrom(res: Response): Promise<ApiError> {
  let code = "internal";
  let message = res.statusText || `HTTP ${res.status}`;
  let details: Record<string, unknown> | undefined;
  try {
    const body = (await res.json()) as { error?: { code?: string; message?: string; details?: unknown } };
    if (body?.error) {
      if (typeof body.error.code === "string") code = body.error.code;
      if (typeof body.error.message === "string") message = body.error.message;
      if (body.error.details && typeof body.error.details === "object") details = body.error.details as Record<string, unknown>;
    }
  } catch {
    if (res.status === 401) code = "unauthorized";
    else if (res.status === 403) code = "forbidden";
    else if (res.status === 404) code = "not_found";
    else if (res.status === 429) code = "rate_limited";
  }
  if (res.status === 429 && code === "internal") code = "rate_limited";
  return new ApiError(res.status, code, message, details, res.status === 429 ? retryAfterOf(res, details) : undefined);
}

export async function request<T>(method: string, path: string, body?: unknown, opts: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json", "Accept-Language": getLang() };
  if (method !== "GET" && method !== "HEAD") headers["X-Postern-Plus"] = "1";
  if (body !== undefined) headers["Content-Type"] = "application/json";
  let res: Response;
  try {
    res = await fetcher(path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      credentials: "same-origin",
      signal: opts.signal,
    });
  } catch (e) {
    if ((e as Error)?.name === "AbortError") throw e;
    throw new NetworkError();
  }
  if (!res.ok) {
    const err = await errorFrom(res);
    if (res.status === 401 && !opts.quiet401) for (const l of unauthorizedListeners) l();
    throw err;
  }
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  return (text ? JSON.parse(text) : undefined) as T;
}

/** Raw bytes (an encrypted export). */
export async function requestBytes(path: string): Promise<Uint8Array> {
  let res: Response;
  try {
    res = await fetcher(path, { method: "GET", credentials: "same-origin", headers: { "Accept-Language": getLang() } });
  } catch {
    throw new NetworkError();
  }
  if (!res.ok) {
    const err = await errorFrom(res);
    if (res.status === 401) for (const l of unauthorizedListeners) l();
    throw err;
  }
  return new Uint8Array(await res.arrayBuffer());
}

export const api = {
  get: <T>(path: string, opts?: RequestOptions) => request<T>("GET", path, undefined, opts),
  post: <T>(path: string, body: unknown = {}, opts?: RequestOptions) => request<T>("POST", path, body, opts),
  patch: <T>(path: string, body: unknown, opts?: RequestOptions) => request<T>("PATCH", path, body, opts),
  del: <T = void>(path: string, body?: unknown, opts?: RequestOptions) => request<T>("DELETE", path, body, opts),
};
