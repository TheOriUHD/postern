import {
  API_BASE,
  CLIENT_HEADER,
  TIME_ZONE_HEADER,
  type AdminStatus,
  type HubUpdateStatus,
  type AdminUser,
  type AddMailboxRequest,
  type AddSharedMailboxRequest,
  type CloudLink,
  type DiscoveredAlias,
  type Nudge,
  type PersonCard,
  type AiCheck,
  type AiConfig,
  type AiTranslation,
  type EmbeddedMessage,
  type FolderExport,
  type ImportFormat,
  type ImportJob,
  type MessageHeaders,
  type Alert,
  type AlertChannelKind,
  type AlertChannels,
  type AlertChannelsInput,
  type AlertTestResult,
  type ApiErrorBody,
  type AppCodeRequest,
  type AppCodeResponse,
  type AppTokenRequest,
  type AuthResult,
  type AttachmentKind,
  type AttachmentPage,
  type ServerSearchRequest,
  type ServerSearchResult,
  type TopResults,
  type PlusDeleteAccountRequest,
  type PlusDeleteAccountResponse,
  type PlusStatus,
  type AccountEncryption,
  type EnableEncryptionRequest,
  type EncryptionKDF,
  type EdgeHeaders,
  type Bootstrap,
  type ChangePasswordRequest,
  type ChangesPage,
  type CompanionRequest,
  type CheckMailResult,
  type ClientKind,
  type Command,
  type Subscription,
  type CommandBatchResult,
  type ComposePrefillRequest,
  type Contact,
  type Counts,
  type Device,
  type DeviceFlowStart,
  type DeviceFlowStartRequest,
  type DeviceFlowStatus,
  type DiscoverResult,
  type Draft,
  type DraftInput,
  type ErrorCode,
  type Folder,
  type FolderPref,
  type UpdateFolderRequest,
  type DeleteFolderResult,
  type GoogleAppInput,
  type HubInfo,
  type ID,
  type Identity,
  type IdentityInput,
  type LibrarySignature,
  type SignatureInput,
  type Invite,
  type InviteInfo,
  type InviteConflicts,
  type OutOfOffice,
  type OutOfOfficeInput,
  type RuleImportRequest,
  type RuleImportResult,
  type RuleRunRequest,
  type RuleRunResult,
  type ServerFilterList,
  type LoginRequest,
  type Mailbox,
  type Message,
  type Mark,
  type MarkUpdate,
  type MessageBody,
  type MicrosoftAppInput,
  type OAuthStartRequest,
  type OAuthStartResponse,
  type OutboxItem,
  type PairingClaim,
  type PairingClaimRequest,
  type PairingClaimStatus,
  type PairingCode,
  type Passkey,
  type PasskeyBeginResponse,
  type PasskeyLoginBeginRequest,
  type PasskeyLoginFinishRequest,
  type PasskeyRegisterFinishRequest,
  type ProviderApps,
  type PushRegistration,
  type RegisterRequest,
  type Role,
  type Rule,
  type RuleActivity,
  type RuleActivityOutcome,
  type RuleActivityPage,
  type RuleApplyResult,
  type RuleCustodyDetail,
  type RuleCustodyItem,
  type RuleCustodyKind,
  type RuleInput,
  type RuleOutboundItem,
  type RuleOutboundList,
  type RuleOutboundStatus,
  type RuleSettings,
  type RuleTestRequest,
  type RuleTestResult,
  type SearchSuggestion,
  type SecurityEvent,
  type Sender,
  type SenderUpdate,
  type SendRequest,
  type SessionInfo,
  type Settings,
  type SmimeCertificate,
  type AddSmimeCertificateRequest,
  type SetupRequest,
  type Space,
  type SpaceInput,
  type Split,
  type SplitInput,
  type SyncHealth,
  type Tag,
  type TagInput,
  type Template,
  type TemplateInput,
  type ThreadDetail,
  type ThreadListQuery,
  type ThreadLookup,
  type ThreadPage,
  type TotpEnableResponse,
  type TotpSetup,
  type UpdateAccountRequest,
  type UpdateCredentialsRequest,
  type UpdateDraftRequest,
  type UpdateMailboxRequest,
  type UpdateSettingsRequest,
  type SignaturePictureKind,
  type Upload,
  type User,
  type VaultMailbox,
} from "@postern/protocol";
import { fetchTransport, type Transport, type TransportResponse } from "./transport";
import { isGatewayRedirect } from "./util/edge";
import { Emitter } from "./util/emitter";
import { newId, sleep, type IdKind } from "./util/id";

/** "gateway": the access gateway in front of the Hub (Cloudflare Access) turned the request away. */
export type ClientErrorCode = ErrorCode | "network" | "timeout" | "aborted" | "gateway";

/** Typed error for every non-2xx response (and for network failures). */
export class ApiError extends Error {
  readonly status: number;
  readonly code: ClientErrorCode;
  readonly details?: unknown;
  /** The Hub wrote `message` for the person (ApiErrorBody.userText): shown as it is. */
  userText = false;
  /** The technical cause, when the Hub sent one. */
  detail?: string;

  constructor(status: number, code: ClientErrorCode, message: string, details?: unknown) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.details = details;
  }

  /** Network-level failure (offline, DNS, timeout) — the request may be retried. */
  get isNetwork(): boolean {
    return this.code === "network" || this.code === "timeout" || this.code === "gateway";
  }

  /** Worth retrying later (network, rate limit, server error). 501: the Hub doesn't have this at all, so not again. */
  get isTransient(): boolean {
    return this.code === "network" || this.code === "timeout" || this.status === 429 || (this.status >= 500 && this.status !== 501);
  }

  static is(err: unknown, code?: ClientErrorCode): err is ApiError {
    return err instanceof ApiError && (code === undefined || err.code === code);
  }
}

export type AuthMode = { kind: "cookie" } | { kind: "bearer"; token: string | null };

export interface ApiClientOptions {
  /** Origin of the Hub ("https://mail.example.com"); "" = same origin (web app served by the Hub). */
  baseUrl?: string;
  client: ClientKind;
  auth?: AuthMode;
  transport?: Transport;
  /** Default request timeout. */
  timeoutMs?: number;
  /** Retries for idempotent GETs on network errors / 5xx / 429. */
  getRetries?: number;
  /** Access-gateway headers (Cloudflare Access service token) sent on every request. */
  edgeHeaders?: EdgeHeaders | null;
  /** Start with requests parked (see `ApiClient.hold`). */
  held?: boolean;
  /** How long a parked request waits for `release()` before it fails (default 60 s). */
  holdTimeoutMs?: number;
}

export interface RequestOptions {
  query?: Record<string, string | number | boolean | undefined | null>;
  body?: unknown;
  signal?: AbortSignal;
  timeoutMs?: number;
  /** Override retry count (GET only). */
  retries?: number;
  /** false: a timed-out attempt is final (the server keeps working on it; asking again would start over). */
  retryOnTimeout?: boolean;
  /**
   * Let the request outlive the page (`fetch(..., { keepalive: true })`): for a last save while
   * the page is closing (`pagehide`). Browsers cap such bodies at about 64 KB in total; transports
   * without the feature ignore the flag.
   */
  keepalive?: boolean;
  /** Internal: the password fields were already turned into the sign-in proof (see PASSWORD_PROOF_HEADER). */
  passwordProofApplied?: boolean;
}

/**
 * Sent with a password-checked request whose password fields this client already turned into
 * the sign-in proof (zero-access): a mail engine in between must not derive them again.
 */
export const PASSWORD_PROOF_HEADER = "X-Postern-Password-Proof";

/** Options for writes that may have to finish while the page is going away. */
export interface WriteOptions {
  /** See `RequestOptions.keepalive`. */
  keepalive?: boolean;
  signal?: AbortSignal;
}

type Q = Record<string, string | number | boolean | undefined | null>;

export interface ApiClientEvents {
  /** Session missing/expired (401 unauthorized on an authed call). */
  unauthorized: ApiError;
  /** Zero-access: the user's data is locked on the Hub (423); a device must unlock it. */
  locked: ApiError;
  /** The server answered a request (any status): it is reachable. */
  reachable: undefined;
  /** A request got no answer (network failure or timeout; not a canceled request). */
  unreachable: ApiError;
  /** PATCH /settings succeeded: what was asked for and what the server saved. */
  settingsSaved: { request: UpdateSettingsRequest; settings: Settings };
  [k: string]: unknown;
}

const NETWORK_MESSAGE = "Can't connect right now. Check your connection and try again.";
const TIMEOUT_MESSAGE = "That took too long. Check your connection and try again.";
const GATEWAY_MESSAGE = "Cloudflare Access in front of your Hub turned this device away. Pair it again from the Hub's web app to get a fresh access key.";

/** A sentence for an HTTP status that came without an error body. */
function statusMessage(status: number): string {
  if (status >= 500) return "Something went wrong on the server. Try again in a moment.";
  switch (status) {
    case 401:
      return "You've been signed out. Sign in again to continue.";
    case 403:
      return "That isn't allowed from here. Sign in again if it keeps happening.";
    case 404:
      return "That couldn't be found. It may have been moved or deleted.";
    case 409:
      return "That was changed somewhere else meanwhile. Reload and try again.";
    case 413:
      return "That's too large to send. Try something smaller.";
    case 429:
      return "Too many tries. Wait a minute, then try again.";
    default:
      return "The server couldn't do that. Try again in a moment.";
  }
}

/**
 * Words for a person, for any error: what happened and what to do next. Keyed on
 * `ApiError.code`, so transport internals ("Failed to fetch", "Load failed", "Request failed
 * (500)") never reach a toast. `fallback` is used when nothing better is known.
 */
export function userMessage(err: unknown, fallback = "Something went wrong. Try again."): string {
  if (err instanceof ApiError) {
    switch (err.code) {
      case "network":
        return NETWORK_MESSAGE;
      case "timeout":
        return TIMEOUT_MESSAGE;
      case "aborted":
        return "That was canceled.";
      case "gateway":
        return err.message;
      case "unauthorized":
        return "You've been signed out. Sign in again to continue.";
      case "rate_limited":
        return "Too many tries. Wait a minute, then try again.";
      case "too_large":
        return "That's too large to send. Try something smaller.";
      case "csrf":
      case "gone":
        return "This page is out of date. Reload it and try again.";
      default:
        break;
    }
    if (err.status === 429) return "Too many tries. Wait a minute, then try again.";
    // A device engine answers 503 for what only its Hub can do; elsewhere it is the mail provider.
    if (err.status === 503 && err.code === "provider_error") return "Your Hub can't be reached right now. Try again once it's back.";
    if (isMissingRoute(err)) return HUB_TOO_OLD;
    if (err.userText) return sentence(err.message);
    if (err.code === "provider_error") return "Your mail provider didn't respond. Try again in a moment.";
    if (err.status >= 500 || err.code === "internal") return "Something went wrong on the server. Try again in a moment.";
    return shownMessage(err) ?? fallback;
  }
  if (err instanceof Error) return isScriptError(err) ? fallback : (readableMessage(err.message) ?? fallback);
  return typeof err === "string" ? (readableMessage(err) ?? fallback) : fallback;
}

/**
 * The exact marks of text written by a transport, a protocol or a script, never by us. Lower case;
 * found anywhere. The same list is in SettingsErrors.swift and SettingsText.cs, and
 * packages/protocol/testdata/error-text-cases.json tests all of them.
 */
const TECHNICAL_MARKS = [
  "imap:", "smtp:", "smtp error ", "dial tcp", "dial udp", "read tcp ", "write tcp ", "x509:", "tls:",
  "i/o timeout", "no such host", "context deadline exceeded", "connection reset by peer", "econnrefused", "econnreset",
  "sql:", "json:", 'get "http', 'post "http', "failed to fetch", "load failed", "networkerror", "network request failed",
  "request failed (", "unexpected token", "is not a function", "cannot read properties", "[object ",
];
const TECHNICAL_STARTS = ["http ", "typeerror", "referenceerror", "syntaxerror", "rangeerror", "error:", "{", "<"];

/** Whether `message` is plainly not a sentence for a person. */
export function isTechnical(message: string): boolean {
  const m = message.trim().toLowerCase();
  if (TECHNICAL_STARTS.some((s) => m.startsWith(s)) || TECHNICAL_MARKS.some((s) => m.includes(s))) return true;
  return m.includes("_") && !m.includes(" "); // a bare code: "invalid_request"
}

/** `message` with a capital and a full stop. */
export function sentence(message: string): string {
  const m = message.trim();
  const s = m.charAt(0).toUpperCase() + m.slice(1);
  return /[.!?…]$/.test(s) ? s : `${s}.`;
}

/** `message` as a sentence if it is fit to show as it is, else null. */
export function readableMessage(message: string | null | undefined): string | null {
  const m = (message ?? "").trim();
  return !m || isTechnical(m) ? null : sentence(m);
}

/**
 * Codes whose message every Hub, old ones too, wrote by hand. Others (provider_error, internal)
 * could carry a server's or Go's own words before `userText` existed.
 */
const HAND_WRITTEN = new Set([
  "invalid_request", "unauthorized", "forbidden", "not_found", "conflict", "gone", "too_large", "rate_limited", "totp_required",
  "setup_required", "auth_failed", "not_configured", "reauth_required", "plan_limit", "read_only", "locked",
]);

/** A route this Hub doesn't have: it is older than the app. (The Hub's own words, en and de.) */
export function isMissingRoute(err: { code: string; message: string }): boolean {
  return err.code === "not_found" && /^(Endpoint not found|Adresse nicht gefunden)\.?$/.test(err.message);
}

export const HUB_TOO_OLD = "Your Hub can't do this yet. Update it to the latest version.";

/** The words of an error answer that may be shown, or null when the app has to use its own. */
export function shownMessage(err: { code: string; message: string; userText?: boolean }): string | null {
  if (isMissingRoute(err)) return HUB_TOO_OLD;
  if (err.userText && err.message.trim()) return sentence(err.message);
  return HAND_WRITTEN.has(err.code) ? readableMessage(err.message) : null;
}

/** A browser's or the script engine's own exception: its text is never for a person. */
export function isScriptError(err: Error): boolean {
  return err instanceof TypeError || err instanceof SyntaxError || err instanceof RangeError || err instanceof ReferenceError || (typeof DOMException !== "undefined" && err instanceof DOMException);
}

function buildQuery(q?: Q): string {
  if (!q) return "";
  const parts: string[] = [];
  for (const [k, v] of Object.entries(q)) {
    if (v === undefined || v === null || v === "") continue;
    parts.push(`${encodeURIComponent(k)}=${encodeURIComponent(String(v))}`);
  }
  return parts.length ? `?${parts.join("&")}` : "";
}

const enc = encodeURIComponent;

/**
 * Creates carry a client-generated id (offline-first, DIRECT-MODE.md §11.1): a device engine
 * can apply them while the Hub is away, and a repeated create with the same id is idempotent.
 * Callers that may retry a create (draft autosave) pass their own stable `id`.
 */
function withId<T extends { id?: ID }>(kind: IdKind, input: T): T & { id: ID } {
  return input.id ? (input as T & { id: ID }) : { ...input, id: newId(kind) };
}

/**
 * Typed client for every endpoint in the protocol's ENDPOINTS table.
 * Groups mirror the URL structure: api.auth.login(), api.threads.list(), …
 */
export class ApiClient {
  readonly events = new Emitter<ApiClientEvents>();
  readonly client: ClientKind;
  private baseUrl: string;
  private authMode: AuthMode;
  private transport: Transport;
  /** A transport was passed in (tests, the demo): not the browser's own requests. */
  private readonly ownTransport: boolean;
  private timeoutMs: number;
  private getRetries: number;
  private edgeHeaders: EdgeHeaders | null;
  private gate: { promise: Promise<void>; open: () => void } | null = null;
  private holdTimeoutMs: number;
  /** Goes up whenever the address, token or gateway headers change (see `once`). */
  private target = 0;
  /** Failures of requests that went to a target that has been replaced since. */
  private superseded = new WeakSet<ApiError>();

  constructor(opts: ApiClientOptions) {
    this.ownTransport = !!opts.transport;
    this.baseUrl = (opts.baseUrl ?? "").replace(/\/+$/, "");
    this.client = opts.client;
    this.authMode = opts.auth ?? { kind: "cookie" };
    this.transport = opts.transport ?? fetchTransport();
    this.timeoutMs = opts.timeoutMs ?? 30_000;
    this.getRetries = opts.getRetries ?? 2;
    this.edgeHeaders = opts.edgeHeaders ?? null;
    this.holdTimeoutMs = opts.holdTimeoutMs ?? 60_000;
    if (opts.held) this.hold();
  }

  /** Point the client at another server origin (same account): later requests go there. */
  setBaseUrl(baseUrl: string): void {
    const next = baseUrl.replace(/\/+$/, "");
    if (next !== this.baseUrl) this.target++;
    this.baseUrl = next;
  }

  get baseURL(): string {
    return this.baseUrl;
  }

  /**
   * Park requests until `release()`: for an app that paints cached data before it knows where
   * its server is (the phone's in-app engine is still starting). A parked request waits at most
   * `holdTimeoutMs` (default 60 s), then fails like a network error; its own timeout starts
   * when it is released.
   */
  hold(): void {
    if (this.gate) return;
    let open!: () => void;
    const promise = new Promise<void>((resolve) => (open = resolve));
    this.gate = { promise, open };
  }

  /** Let parked requests go (after `setBaseUrl` / `setToken`). */
  release(): void {
    const g = this.gate;
    this.gate = null;
    g?.open();
  }

  /** True while requests are parked by `hold()`. */
  get held(): boolean {
    return this.gate !== null;
  }

  private async waitForRelease(signal?: AbortSignal): Promise<void> {
    while (this.gate) {
      const gate = this.gate;
      let timer: ReturnType<typeof setTimeout> | undefined;
      let onAbort: (() => void) | undefined;
      const outcome = await Promise.race([
        gate.promise.then(() => "open" as const),
        new Promise<"timeout">((resolve) => (timer = setTimeout(() => resolve("timeout"), this.holdTimeoutMs))),
        new Promise<"aborted">((resolve) => {
          if (!signal) return;
          if (signal.aborted) return resolve("aborted");
          onAbort = () => resolve("aborted");
          signal.addEventListener("abort", onAbort);
        }),
      ]);
      if (timer) clearTimeout(timer);
      if (onAbort) signal?.removeEventListener("abort", onAbort);
      if (outcome === "aborted") throw new ApiError(0, "aborted", "Request canceled");
      if (outcome === "timeout") throw new ApiError(0, "network", NETWORK_MESSAGE, { cause: "not connected yet" });
    }
  }

  /** Replaces the access-gateway headers (e.g. after pairing hands them out). */
  setEdgeHeaders(headers: EdgeHeaders | null | undefined): void {
    this.edgeHeaders = headers ?? null;
    this.target++;
  }

  setToken(token: string | null): void {
    if (this.authMode.kind !== "bearer" || this.authMode.token !== token) this.target++;
    this.authMode = { kind: "bearer", token };
  }

  get token(): string | null {
    return this.authMode.kind === "bearer" ? this.authMode.token : null;
  }

  get authKind(): AuthMode["kind"] {
    return this.authMode.kind;
  }

  /**
   * Whether the page itself can load an API path such as `/api/v1/uploads/{id}` (an `<img src>`):
   * a web app served by the Hub, signed in with its session cookie. Otherwise (a token, another
   * origin, a stand-in transport like the demo's) fetch the file with `uploads.blob`.
   */
  get pathsLoadInPage(): boolean {
    return !this.ownTransport && this.authMode.kind === "cookie" && this.baseUrl === "";
  }

  /** Absolute (or same-origin) URL for an API path, e.g. for <img src> or downloads. */
  url(path: string, query?: Q): string {
    return `${this.baseUrl}${path.startsWith("/api/") ? path : API_BASE + path}${buildQuery(query)}`;
  }

  /** WebSocket URL for /api/v1/ws. */
  wsUrl(): string {
    let base = this.baseUrl;
    if (!/^https?:\/\//.test(base)) {
      const loc = (globalThis as { location?: { origin: string } }).location;
      base = (loc?.origin ?? "http://localhost") + base;
    }
    return base.replace(/^http/, "ws") + `${API_BASE}/ws`;
  }

  /**
   * Zero-access encryption: turns the password the user typed into what is sent instead
   * (`authKey`, docs/dev/ZERO-ACCESS.md). Set by ZeroAccess; `email` is the address the
   * password belongs to (the login form's, else the signed-in user's).
   */
  passwordProof: ((password: string, email?: string) => Promise<string>) | null = null;

  /** Requests whose `password` / `currentPassword` is the user's password. */
  private static readonly PASSWORD_PATHS = [
    /^\/auth\/login$/,
    /^\/auth\/app-code$/,
    /^\/account$/,
    /^\/account\/totp\/disable$/,
    /^\/account\/encryption(\/key|\/password)?$/,
    /^\/pairing\/claims\/[^/]+\/approve$/,
    /^\/account\/totp\/setup$/,
    /^\/account\/passkeys\/register\/begin$/,
  ];

  private async withPasswordProof(path: string, body: unknown): Promise<unknown> {
    const proof = this.passwordProof;
    if (!proof || !body || typeof body !== "object" || !ApiClient.PASSWORD_PATHS.some((re) => re.test(path))) return body;
    const b = { ...(body as Record<string, unknown>) };
    const email = typeof b.email === "string" && path === "/auth/login" ? b.email : undefined;
    for (const f of ["password", "currentPassword"] as const) {
      if (typeof b[f] === "string" && b[f]) b[f] = await proof(b[f] as string, email);
    }
    return b;
  }

  async request<T>(method: "GET" | "POST" | "PUT" | "PATCH" | "DELETE", path: string, opts: RequestOptions = {}): Promise<T> {
    if (opts.body !== undefined && method !== "GET" && this.passwordProof && ApiClient.PASSWORD_PATHS.some((re) => re.test(path))) {
      opts = { ...opts, body: await this.withPasswordProof(path, opts.body), passwordProofApplied: true };
    }
    const res = await this.raw(method, path, opts);
    if (res.status === 204) return undefined as T;
    const type = res.headers.get("content-type") ?? "";
    if (type.includes("application/json")) return (await res.json()) as T;
    const text = await res.text();
    if (!text) return undefined as T;
    try {
      return JSON.parse(text) as T;
    } catch {
      return text as T;
    }
  }

  /** Performs the request and returns the raw response (2xx only; errors throw ApiError). */
  async raw(method: "GET" | "POST" | "PUT" | "PATCH" | "DELETE", path: string, opts: RequestOptions = {}): Promise<TransportResponse> {
    const retries = method === "GET" ? (opts.retries ?? this.getRetries) : 0;
    let attempt = 0;
    for (;;) {
      try {
        return await this.once(method, path, opts);
      } catch (err) {
        // Sent to an address or with a token that was replaced while it ran: ask the new one
        // (once). A GET may always be repeated; a write only when it was turned away unread.
        if (err instanceof ApiError && this.superseded.has(err) && !opts.signal?.aborted && attempt < retries + 1) {
          if (method === "GET" || err.status === 401 || err.code === "gateway") {
            attempt = retries + 1;
            continue;
          }
        }
        if (!(err instanceof ApiError) || !err.isTransient || attempt >= retries || opts.signal?.aborted) throw err;
        if (err.code === "timeout" && opts.retryOnTimeout === false) throw err;
        attempt++;
        await sleep(300 * 2 ** (attempt - 1) + Math.random() * 200, opts.signal).catch(() => undefined);
      }
    }
  }

  private async once(method: "GET" | "POST" | "PUT" | "PATCH" | "DELETE", path: string, opts: RequestOptions): Promise<TransportResponse> {
    // Parked first: the token, gateway headers and address are the ones `retarget` / `setToken`
    // set while it waited, not the ones of the moment it was asked for.
    if (this.gate) await this.waitForRelease(opts.signal);
    const target = this.target;
    const headers: Record<string, string> = { ...this.edgeHeaders, [CLIENT_HEADER]: this.client, Accept: "application/json" };
    const zone = deviceTimeZone();
    if (zone) headers[TIME_ZONE_HEADER] = zone;
    if (this.authMode.kind === "bearer" && this.authMode.token) headers.Authorization = `Bearer ${this.authMode.token}`;
    if (opts.passwordProofApplied) headers[PASSWORD_PROOF_HEADER] = "1";
    let body: string | FormData | Blob | undefined;
    if (opts.body !== undefined) {
      const isForm = typeof FormData !== "undefined" && opts.body instanceof FormData;
      const isBlob = typeof Blob !== "undefined" && opts.body instanceof Blob;
      if (isForm || isBlob) body = opts.body as FormData | Blob;
      else {
        headers["Content-Type"] = "application/json";
        body = JSON.stringify(opts.body);
      }
    }
    const ctrl = new AbortController();
    const timeoutMs = opts.timeoutMs ?? this.timeoutMs;
    let timedOut = false;
    const timer = setTimeout(() => {
      timedOut = true;
      ctrl.abort();
    }, timeoutMs);
    const onAbort = () => ctrl.abort();
    opts.signal?.addEventListener("abort", onAbort);
    let res: TransportResponse;
    const url = this.url(path, opts.query);
    try {
      res = await this.transport({
        method,
        url,
        headers,
        body,
        credentials: this.authMode.kind === "cookie" ? "include" : "omit",
        signal: ctrl.signal,
        ...(opts.keepalive ? { keepalive: true } : {}),
      });
    } catch (err) {
      if (opts.signal?.aborted && !timedOut) throw new ApiError(0, "aborted", "Request canceled");
      // The transport's own words ("Failed to fetch", "Load failed") are kept for logs only.
      const cause = err instanceof Error ? err.message : String(err);
      const failure = timedOut ? new ApiError(0, "timeout", TIMEOUT_MESSAGE, { cause }) : new ApiError(0, "network", NETWORK_MESSAGE, { cause });
      // The old address failing says nothing about the new one.
      if (target !== this.target) this.superseded.add(failure);
      else this.events.emit("unreachable", failure);
      throw failure;
    } finally {
      clearTimeout(timer);
      opts.signal?.removeEventListener("abort", onAbort);
    }
    // fetch follows redirects: an access gateway's sign-in page (another host)
    // must never be taken for the Hub's answer.
    if ((res.url && /^https?:\/\//i.test(url) && isGatewayRedirect(url, 302, res.url)) || (res.status >= 300 && res.status < 400 && isGatewayRedirect(url, res.status, res.headers.get("location")))) {
      const error = new ApiError(0, "gateway", GATEWAY_MESSAGE);
      if (target !== this.target) this.superseded.add(error);
      throw error;
    }
    const current = target === this.target;
    if (current) this.events.emit("reachable", undefined);
    if (res.status >= 200 && res.status < 300) return res;
    const byStatus: Record<number, ClientErrorCode> = { 401: "unauthorized", 403: "forbidden", 404: "not_found", 409: "conflict", 413: "too_large", 429: "rate_limited" };
    let code: ClientErrorCode = byStatus[res.status] ?? "internal";
    // Without an error body (a proxy, a gateway, an older server) the status is all there is:
    // say it in words; the number stays in `status` and `details.cause`.
    let message = statusMessage(res.status);
    let details: unknown = { cause: `HTTP ${res.status}` };
    let userText = false;
    let detail: string | undefined;
    try {
      const data = (await res.json()) as Partial<ApiErrorBody>;
      if (data?.error) {
        code = data.error.code;
        message = data.error.message || message;
        details = data.error.details;
        userText = data.error.userText === true && !!data.error.message;
        detail = data.error.detail;
      }
    } catch {
      /* not JSON */
    }
    if (res.status === 410 && code === "internal") code = "gone";
    const error = new ApiError(res.status, code, message, details);
    error.userText = userText;
    error.detail = detail;
    // A 401 for the token (or server) that was just replaced must not sign anyone out.
    if (!current) this.superseded.add(error);
    else if (code === "unauthorized") this.events.emit("unauthorized", error);
    else if (code === "locked") this.events.emit("locked", error);
    throw error;
  }

  private get = <T>(path: string, query?: Q, opts?: RequestOptions) => this.request<T>("GET", path, { ...opts, query });
  private post = <T>(path: string, body?: unknown, opts?: RequestOptions) => this.request<T>("POST", path, { ...opts, body });
  private put = <T>(path: string, body?: unknown, opts?: RequestOptions) => this.request<T>("PUT", path, { ...opts, body });
  private patch = <T>(path: string, body?: unknown) => this.request<T>("PATCH", path, { body });
  private del = <T = void>(path: string, body?: unknown) => this.request<T>("DELETE", path, { body });

  // ───────────────────────────── platform: hub & auth ──

  /** `opts` shortens the wait at launch (default: 30 s timeout, 2 retries). */
  info = (signal?: AbortSignal, opts?: { timeoutMs?: number; retries?: number }) => this.get<HubInfo>("/info", undefined, { ...opts, signal });
  setup = (req: SetupRequest) => this.post<AuthResult>("/setup", req);

  readonly auth = {
    login: (req: LoginRequest) => this.post<AuthResult>("/auth/login", req),
    logout: () => this.post<void>("/auth/logout"),
    session: () => this.get<SessionInfo>("/auth/session", undefined, { retries: 0 }),
    passkeyLoginBegin: (req: PasskeyLoginBeginRequest = {}) => this.post<PasskeyBeginResponse>("/auth/passkeys/login/begin", req),
    passkeyLoginFinish: (req: PasskeyLoginFinishRequest) => this.post<AuthResult>("/auth/passkeys/login/finish", req),
    /** Navigate the browser here (it 302s to the identity provider). */
    oidcStartUrl: (q: { client: ClientKind; returnTo?: string }) => this.url("/auth/oidc/start", q),
    /** Engine mode only: a page load here sets the engine's local session cookie and redirects to /. */
    localUrl: (token: string) => this.url("/auth/local", { token }),
    appCode: (req: AppCodeRequest) => this.post<AppCodeResponse>("/auth/app-code", req),
    appToken: (req: AppTokenRequest) => this.post<AuthResult>("/auth/app-token", req),
    invite: (code: string) => this.get<InviteInfo>(`/auth/invites/${enc(code)}`),
    register: (req: RegisterRequest) => this.post<AuthResult>("/auth/register", req),
    prelogin: (email: string) => this.post<EncryptionKDF>("/auth/prelogin", { email }),
    recoverBegin: (email: string, recoveryAuth: string) =>
      this.post<{ token: string; userId: string; wrappedKRecovery: string }>("/auth/recover/begin", { email, recoveryAuth }),
    recoverFinish: (req: { token: string; authKey: string; kdf: EncryptionKDF; wrappedK: string }) => this.post<void>("/auth/recover/finish", req),
  };

  /** Postern+ (hosted Hubs). `status` answers 404 on a self-hosted Hub (see plusStatusOrNull). */
  readonly plus = {
    status: (signal?: AbortSignal) => this.get<PlusStatus>("/plus", undefined, { signal, retries: 0 }),
    deleteAccount: (req: PlusDeleteAccountRequest = {}) => this.post<PlusDeleteAccountResponse>("/plus/delete-account", req),
  };

  readonly pairing = {
    create: () => this.post<PairingCode>("/pairing"),
    claim: (req: PairingClaimRequest) => this.post<PairingClaim>("/pairing/claim", req),
    status: (claimId: ID, pollToken: string) => this.get<PairingClaimStatus>(`/pairing/claims/${enc(claimId)}`, { pollToken }, { retries: 0 }),
    /** `password`: asked for when the Hub answers `reauth_required` (a browser approving an app after a while). */
    approve: (claimId: ID, password?: string, sealedAccountKey?: string) =>
      this.post<void>(`/pairing/claims/${enc(claimId)}/approve`, password || sealedAccountKey ? { ...(password ? { password } : {}), ...(sealedAccountKey ? { sealedAccountKey } : {}) } : undefined),
    deny: (claimId: ID) => this.post<void>(`/pairing/claims/${enc(claimId)}/deny`),
  };

  readonly account = {
    update: (req: UpdateAccountRequest) => this.patch<User>("/account", req),
    delete: (password: string) => this.del("/account", { password }),
    changePassword: (req: ChangePasswordRequest) => this.post<void>("/account/password", req),
    /** `password`: asked for when the Hub answers `reauth_required` (signed in a while ago); also for a new passkey. */
    totpSetup: (password?: string) => this.post<TotpSetup>("/account/totp/setup", password ? { password } : undefined),
    totpEnable: (code: string) => this.post<TotpEnableResponse>("/account/totp/enable", { code }),
    totpDisable: (password: string) => this.post<void>("/account/totp/disable", { password }),
    encryption: () => this.get<AccountEncryption>("/account/encryption"),
    /** The data key, for turning the encryption password on or off (`password`: the password as typed). */
    encryptionKey: (password: string) => this.post<{ key: string }>("/account/encryption/key", { password }),
    enableEncryption: (req: EnableEncryptionRequest) => this.post<AccountEncryption>("/account/encryption", req),
    changeEncryptionPassword: (req: { password: string; authKey: string; kdf: EncryptionKDF; wrappedK: string }) =>
      this.post<AccountEncryption>("/account/encryption/password", req),
    disableEncryption: (password: string, newPassword: string) => this.del<AccountEncryption>("/account/encryption", { password, newPassword }),
    unlock: (key: string) => this.post<void>("/account/unlock", { key }),
    passkeys: () => this.get<{ passkeys: Passkey[] }>("/account/passkeys"),
    passkeyRegisterBegin: (password?: string) => this.post<PasskeyBeginResponse>("/account/passkeys/register/begin", password ? { password } : undefined),
    passkeyRegisterFinish: (req: PasskeyRegisterFinishRequest) => this.post<Passkey>("/account/passkeys/register/finish", req),
    deletePasskey: (id: ID) => this.del(`/account/passkeys/${enc(id)}`),
    securityEvents: (limit = 100) => this.get<{ events: SecurityEvent[] }>("/account/security-events", { limit }),
    /** Downloads the account export as a Blob. */
    export: async () => (await this.raw("GET", "/account/export")).blob(),
    exportUrl: () => this.url("/account/export"),
  };

  readonly devices = {
    list: () => this.get<{ devices: Device[] }>("/devices"),
    rename: (id: ID, name: string) => this.patch<Device>(`/devices/${enc(id)}`, { name }),
    revoke: (id: ID) => this.del(`/devices/${enc(id)}`),
    registerPush: (reg: PushRegistration) => this.post<void>("/devices/current/push", reg),
    /** This device's P-256 public key (base64): pushes are sealed to it (zero-access). */
    setKey: (publicKey: string) => this.put<void>("/devices/current/key", { publicKey }),
    unregisterPush: () => this.del("/devices/current/push"),
    /** Signs in a companion (the user's Apple Watch) as a child of this device; bearer sessions only. */
    createCompanion: (req: CompanionRequest) => this.post<AuthResult>("/devices/current/companions", req),
  };

  readonly settings = {
    get: () => this.get<Settings>("/settings"),
    update: async (req: UpdateSettingsRequest) => {
      const settings = await this.patch<Settings>("/settings", req);
      this.events.emit("settingsSaved", { request: req, settings });
      return settings;
    },
  };

  readonly sync = {
    bootstrap: (signal?: AbortSignal) => this.get<Bootstrap>("/sync/bootstrap", undefined, { signal, timeoutMs: 60_000 }),
    changes: (cursor: number, limit = 1000, signal?: AbortSignal) =>
      this.get<ChangesPage>("/sync/changes", { cursor, limit }, { signal, timeoutMs: 60_000 }),
  };

  readonly admin = {
    status: () => this.get<AdminStatus>("/admin/status"),
    updateSettings: (req: { hubName?: string; registration?: HubInfo["auth"]["registration"] }) => this.patch<HubInfo>("/admin/settings", req),
    users: () => this.get<{ users: AdminUser[] }>("/admin/users"),
    updateUser: (id: ID, req: { role?: Role; disabled?: boolean }) => this.patch<AdminUser>(`/admin/users/${enc(id)}`, req),
    deleteUser: (id: ID) => this.del(`/admin/users/${enc(id)}`),
    /** startOver: for a user with an encryption password who lost it and the recovery key (ZERO-ACCESS.md). */
    resetPassword: (id: ID, opts?: { startOver?: boolean }) =>
      this.post<{ temporaryPassword: string }>(`/admin/users/${enc(id)}/reset-password`, opts?.startOver ? { startOver: true } : undefined),
    invites: () => this.get<{ invites: Invite[] }>("/admin/invites"),
    createInvite: (req: { email?: string; role: Role }) => this.post<Invite>("/admin/invites", req),
    deleteInvite: (id: ID) => this.del(`/admin/invites/${enc(id)}`),
    providers: () => this.get<ProviderApps>("/admin/providers"),
    setGoogle: (input: GoogleAppInput) => this.put<ProviderApps>("/admin/providers/google", input),
    setMicrosoft: (input: MicrosoftAppInput) => this.put<ProviderApps>("/admin/providers/microsoft", input),
    syncHealth: () => this.get<{ mailboxes: SyncHealth[] }>("/admin/sync-health"),
    /** The Hub's own updates (Settings › Admin › Updates). */
    updates: () => this.get<HubUpdateStatus>("/admin/updates"),
    setUpdates: (req: { auto?: boolean; channel?: HubUpdateStatus["channel"] }) => this.patch<HubUpdateStatus>("/admin/updates", req),
    checkUpdates: () => this.post<HubUpdateStatus>("/admin/updates/check"),
    installUpdate: () => this.post<HubUpdateStatus>("/admin/updates/install"),
  };

  // ───────────────────────────── mail: mailboxes ──

  readonly mailboxes = {
    discover: (email: string) => this.post<DiscoverResult>("/mailboxes/discover", { email }, { timeoutMs: 45_000 }),
    list: () => this.get<{ mailboxes: Mailbox[] }>("/mailboxes"),
    add: (req: AddMailboxRequest) => this.post<Mailbox>("/mailboxes", req, { timeoutMs: 90_000 }),
    update: (id: ID, req: UpdateMailboxRequest) => this.patch<Mailbox>(`/mailboxes/${enc(id)}`, req),
    remove: (id: ID) => this.del(`/mailboxes/${enc(id)}`),
    updateCredentials: (id: ID, req: UpdateCredentialsRequest) => this.put<Mailbox>(`/mailboxes/${enc(id)}/credentials`, req),
    resync: (id: ID) => this.post<void>(`/mailboxes/${enc(id)}/resync`),
    /**
     * "Check for new mail now": the engine asks the provider at once, for one mailbox or (without
     * an id) all of them, and answers right away with the mailboxes being checked. What it finds
     * arrives through the change feed. 404 on Hubs that predate the call (see MailClient.checkMail).
     */
    check: (mailboxId?: ID, signal?: AbortSignal) => this.post<CheckMailResult>("/mailboxes/check", mailboxId ? { mailboxId } : undefined, { signal, timeoutMs: 10_000 }),
    oauthStart: (req: OAuthStartRequest) => this.post<OAuthStartResponse>("/mailboxes/oauth/start", req),
    deviceStart: (req: DeviceFlowStartRequest) => this.post<DeviceFlowStart>("/mailboxes/oauth/device/start", req),
    deviceStatus: (flowId: ID) => this.get<DeviceFlowStatus>(`/mailboxes/oauth/device/${enc(flowId)}`, undefined, { retries: 0 }),
    /** The mailbox's own filters at the provider (read-only). source "none" = nothing to show. */
    serverFilters: (id: ID, signal?: AbortSignal) => this.get<ServerFilterList>(`/mailboxes/${enc(id)}/server-filters`, undefined, { signal }),
    outOfOffice: (id: ID, signal?: AbortSignal) => this.get<OutOfOffice>(`/mailboxes/${enc(id)}/out-of-office`, undefined, { signal }),
    setOutOfOffice: (id: ID, input: OutOfOfficeInput) => this.put<OutOfOffice>(`/mailboxes/${enc(id)}/out-of-office`, input),
    /** Add a Microsoft shared or delegated mailbox through the sign-in of mailbox `id` (capability "sharedMailboxes"). */
    addShared: (id: ID, req: AddSharedMailboxRequest) => this.post<Mailbox>(`/mailboxes/${enc(id)}/shared`, req, { timeoutMs: 60_000 }),
    /** Send-as addresses the provider knows for the mailbox (capability "aliasDiscovery"). */
    aliases: (id: ID) => this.get<{ aliases: DiscoveredAlias[]; supported: boolean }>(`/mailboxes/${enc(id)}/aliases`, undefined, { retries: 0 }),
    /** Read the provider address book again now (Mailbox.grants "contacts"). */
    syncContacts: (id: ID) => this.post<void>(`/mailboxes/${enc(id)}/contacts/sync`),
  };

  readonly identities = {
    list: () => this.get<{ identities: Identity[] }>("/identities"),
    create: (input: IdentityInput) => this.post<Identity>("/identities", withId("identity", input)),
    update: (id: ID, patch: Partial<IdentityInput>) => this.patch<Identity>(`/identities/${enc(id)}`, patch),
    remove: (id: ID) => this.del(`/identities/${enc(id)}`),
  };

  /** The signature library (capability "signatureLibrary"). */
  readonly signatures = {
    list: () => this.get<{ signatures: LibrarySignature[] }>("/signatures"),
    create: (input: SignatureInput) => this.post<LibrarySignature>("/signatures", withId("signature", input)),
    update: (id: ID, patch: Partial<SignatureInput>) => this.patch<LibrarySignature>(`/signatures/${enc(id)}`, patch),
    remove: (id: ID) => this.del(`/signatures/${enc(id)}`),
  };

  readonly spaces = {
    list: () => this.get<{ spaces: Space[] }>("/spaces"),
    create: (input: SpaceInput) => this.post<Space>("/spaces", withId("space", input)),
    update: (id: ID, patch: Partial<SpaceInput>) => this.patch<Space>(`/spaces/${enc(id)}`, patch),
    remove: (id: ID) => this.del(`/spaces/${enc(id)}`),
  };

  readonly folders = {
    list: () => this.get<{ folders: Folder[] }>("/folders"),
    create: (req: { mailboxId: ID; name: string; parentId?: ID }) => this.post<Folder>("/folders", req),
    update: (id: ID, patch: { favorite?: boolean; hidden?: boolean; sortOrder?: number; color?: string; notify?: boolean }) =>
      this.patch<Folder>(`/folders/${enc(id)}`, patch),
    /** Rename and/or move (parentId null = top level). IMAP folders come back with a new id. */
    rename: (id: ID, req: UpdateFolderRequest) => this.put<Folder>(`/folders/${enc(id)}`, req),
    remove: (id: ID) => this.del<DeleteFolderResult>(`/folders/${enc(id)}`),
    /** A signed address (relative to the Hub, valid 10 minutes, no session needed) streaming the folder as .mbox. */
    export: (id: ID) => this.post<FolderExport>(`/folders/${enc(id)}/export`),
  };

  /** Direct mode (control plane): folder favorite / hidden / order / notify, written by folders.update. */
  readonly folderPrefs = {
    list: () => this.get<{ folderPrefs: FolderPref[] }>("/folder-prefs"),
  };

  /** Direct mode (control plane): per-message state keyed by Message-ID header. */
  readonly marks = {
    list: () => this.get<{ marks: Mark[] }>("/marks"),
    update: (updates: MarkUpdate[]) => this.post<{ marks: Mark[] }>("/marks", { updates }),
  };

  /** Direct mode (control plane): per-sender decisions (VIP, blocked, images, screening). */
  readonly senders = {
    list: () => this.get<{ senders: Sender[] }>("/senders"),
    update: (req: SenderUpdate) => this.post<Sender>("/senders", req),
  };

  /**
   * Direct mode: mailbox credentials for this device's own mail engine.
   * Native and desktop device sessions only (browser sessions get 403); every call is audited.
   */
  readonly vault = {
    mailboxes: () => this.get<{ mailboxes: VaultMailbox[] }>("/vault/mailboxes", undefined, { retries: 0 }),
  };

  /** Signing certificates (docs/dev/SMIME.md). Opening the file can take the Hub a moment. */
  readonly smime = {
    list: () => this.get<{ certificates: SmimeCertificate[] }>("/smime"),
    add: (req: AddSmimeCertificateRequest) => this.post<{ certificate: SmimeCertificate }>("/smime", req, { timeoutMs: 60_000 }),
    update: (id: ID, patch: { signByDefault: boolean }) => this.patch<{ certificate: SmimeCertificate }>(`/smime/${enc(id)}`, patch),
    remove: (id: ID) => this.del(`/smime/${enc(id)}`),
  };

  readonly tags = {
    list: () => this.get<{ tags: Tag[] }>("/tags"),
    create: (input: TagInput) => this.post<Tag>("/tags", withId("tag", input)),
    update: (id: ID, patch: Partial<TagInput>) => this.patch<Tag>(`/tags/${enc(id)}`, patch),
    remove: (id: ID) => this.del(`/tags/${enc(id)}`),
  };

  // ───────────────────────────── mail: reading ──

  readonly threads = {
    list: (query: ThreadListQuery, signal?: AbortSignal) => this.get<ThreadPage>("/threads", { ...query }, { signal }),
    get: (id: ID, signal?: AbortSignal) => this.get<ThreadDetail>(`/threads/${enc(id)}`, undefined, { signal }),
    /** Resolve a Message-ID header to this engine's thread (404 `not_found` when it isn't synced here yet). */
    lookup: (messageIdHeader: string, signal?: AbortSignal) =>
      this.get<ThreadLookup>("/threads/lookup", { messageIdHeader }, { signal, retries: 0 }),
    /** Conversation clean up (capability "threadCleanup"): dryRun only lists what would go to Trash. */
    cleanup: (id: ID, dryRun = false) => this.post<{ messageIds: ID[] }>(`/threads/${enc(id)}/cleanup`, dryRun ? { dryRun: true } : {}),
  };

  /** "No reply yet" suggestions (capability "nudges"). */
  readonly nudges = {
    list: (signal?: AbortSignal) => this.get<{ nudges: Nudge[] }>("/nudges", undefined, { signal }),
    dismiss: (threadId: ID) => this.post<void>(`/nudges/${enc(threadId)}/dismiss`),
  };

  counts = (q: { space?: ID; mailbox?: ID } = {}) => this.get<Counts>("/counts", q);

  readonly messages = {
    get: (id: ID) => this.get<Message>(`/messages/${enc(id)}`),
    /**
     * A body the engine has not stored yet is downloaded from the mail provider while this request
     * waits, so it gets a long timeout. After a timeout it is asked for once more: the engine keeps
     * the download running and a second request joins it instead of starting over.
     */
    body: (id: ID, remote?: "load" | "block", signal?: AbortSignal) =>
      this.get<MessageBody>(`/messages/${enc(id)}/body`, { remote }, { signal, timeoutMs: 120_000, retries: 1 }),
    /** The body as plain text (`?format=text`): the text/plain part, else the HTML converted. */
    textBody: (id: ID, signal?: AbortSignal) =>
      this.get<MessageBody>(`/messages/${enc(id)}/body`, { format: "text" }, { signal, timeoutMs: 120_000, retries: 1 }),
    /** Where it came from (Authentication-Results: SPF, DKIM, DMARC, TLS) and every header line. */
    headers: (id: ID, signal?: AbortSignal) => this.get<MessageHeaders>(`/messages/${enc(id)}/headers`, undefined, { signal }),
    rawUrl: (id: ID) => this.url(`/messages/${enc(id)}/raw`),
    raw: async (id: ID) => (await this.raw("GET", `/messages/${enc(id)}/raw`)).text(),
    rawBlob: async (id: ID) => (await this.raw("GET", `/messages/${enc(id)}/raw`, { timeoutMs: 300_000 })).blob(),
    /** Every non-inline attachment in one zip (404 when there are none). */
    attachmentsZipUrl: (id: ID) => this.url(`/messages/${enc(id)}/attachments.zip`),
    attachmentsZip: async (id: ID) => (await this.raw("GET", `/messages/${enc(id)}/attachments.zip`, { timeoutMs: 300_000 })).blob(),
    /** Busy times of the mailbox's own calendar around the invite. 404 without an invite. */
    inviteConflicts: (id: ID, signal?: AbortSignal) =>
      this.get<InviteConflicts>(`/messages/${enc(id)}/invite/conflicts`, undefined, { signal, retries: 0 }),
    /** The invite as a .ics file ("Add to Calendar"). */
    inviteIcsUrl: (id: ID) => this.url(`/messages/${enc(id)}/invite.ics`),
    inviteIcs: async (id: ID) => (await this.raw("GET", `/messages/${enc(id)}/invite.ics`)).blob(),
    /** Answer a read-receipt request (capability "readReceipts"): send=false only remembers the answer. */
    readReceipt: (id: ID, send: boolean) => this.post<{ state: "sent" | "declined" }>(`/messages/${enc(id)}/read-receipt`, { send }),
    /** React with one emoji (capability "reactions"): a reaction mail that goes through the outbox. */
    react: (id: ID, emoji: string) => this.post<OutboxItem>(`/messages/${enc(id)}/react`, { emoji }),
  };

  readonly attachments = {
    url: (id: ID, download = false) => this.url(`/attachments/${enc(id)}`, { download: download ? 1 : undefined }),
    /**
     * A preview of an image attachment, `px` on its longer side (rounded up by the server to
     * 64, 128, 256, 512 or 1024; see `thumbSize`). Other types, and servers without thumbnails,
     * answer the original. Opening, saving and sharing use `url` / `blob`.
     */
    thumbUrl: (id: ID, px: number) => this.url(`/attachments/${enc(id)}`, { thumb: Math.max(1, Math.round(px)) }),
    blob: async (id: ID, opts: { thumb?: number } = {}) =>
      (await this.raw("GET", `/attachments/${enc(id)}`, { query: { thumb: opts.thumb ? Math.max(1, Math.round(opts.thumb)) : undefined } })).blob(),
    /** An attached message (message/rfc822 part or .eml file, `Attachment.message`), parsed and sanitised. */
    message: (id: ID, remote?: "load" | "block", signal?: AbortSignal) =>
      this.get<EmbeddedMessage>(`/attachments/${enc(id)}/message`, { remote }, { signal, timeoutMs: 120_000 }),
    /** Every attachment across the user's mail, newest first, paged (capability "attachmentList"). */
    list: (q: { kind?: AttachmentKind; from?: string; q?: string; space?: ID; mailbox?: string; cursor?: string | null; limit?: number } = {}, signal?: AbortSignal) =>
      this.get<AttachmentPage>(
        "/attachments",
        { kind: q.kind && q.kind !== "all" ? q.kind : undefined, from: q.from || undefined, q: q.q || undefined, space: q.space, mailbox: q.mailbox, cursor: q.cursor ?? undefined, limit: q.limit },
        { signal },
      ),
  };

  /**
   * Importing mail into a folder (see ImportJob). mbox / pst arrive in chunks at the byte offset the
   * Hub has (409 with `received` otherwise), .eml files one per request. `runImport` drives it.
   */
  readonly imports = {
    create: (folderId: ID, format: ImportFormat) => this.post<ImportJob>("/import", { folderId, format }),
    data: (id: ID, offset: number, chunk: Blob, signal?: AbortSignal) =>
      this.request<ImportJob | undefined>("PUT", `/import/${enc(id)}/data`, { query: { offset }, body: chunk, signal, timeoutMs: 600_000 }),
    file: (id: ID, file: Blob, signal?: AbortSignal) => this.request<ImportJob | undefined>("POST", `/import/${enc(id)}/files`, { body: file, signal, timeoutMs: 600_000 }),
    finish: (id: ID) => this.post<ImportJob>(`/import/${enc(id)}/finish`),
    get: (id: ID, signal?: AbortSignal) => this.get<ImportJob>(`/import/${enc(id)}`, undefined, { signal }),
    cancel: (id: ID) => this.del(`/import/${enc(id)}`),
  };

  readonly search = {
    suggest: (q: string, signal?: AbortSignal) => this.get<{ suggestions: SearchSuggestion[] }>("/search/suggest", { q }, { signal, retries: 0 }),
    /** The best matches by relevance, for "Top results" above the newest-first list (capability "searchTop"). */
    top: (q: { q: string; space?: ID; mailbox?: string; limit?: number }, signal?: AbortSignal) => this.get<TopResults>("/search/top", { ...q }, { signal, retries: 0 }),
    /** Ask the mail providers themselves; takes seconds (capability "searchServer"). */
    server: (req: ServerSearchRequest, signal?: AbortSignal) => this.post<ServerSearchResult>("/search/server", req, { signal, timeoutMs: 120_000 }),
  };

  commands = (commands: Command[]) => this.post<CommandBatchResult>("/commands", { commands });

  // ───────────────────────────── mail: compose ──

  readonly uploads = {
    /**
     * `signature`: a picture for a signature (PNG, JPEG or GIF). The Hub prepares it (see
     * `SignaturePictureKind`) and answers the size to show it at in `width` / `height`.
     */
    create: (file: Blob, opts: { filename?: string; inline?: boolean; signature?: SignaturePictureKind } = {}) => {
      const form = new FormData();
      const name = opts.filename ?? (file as File).name ?? "file";
      form.append("file", file, name);
      if (opts.inline) form.append("inline", "1");
      if (opts.signature) form.append("signature", opts.signature);
      return this.post<Upload>("/uploads", form, { timeoutMs: 300_000 });
    },
    url: (id: ID) => this.url(`/uploads/${enc(id)}`),
    blob: async (id: ID) => (await this.raw("GET", `/uploads/${enc(id)}`)).blob(),
  };

  readonly compose = {
    /** Forwarding may copy the original's attachments first: allow it more time than a normal request. */
    prefill: (req: ComposePrefillRequest, signal?: AbortSignal) => this.post<DraftInput>("/compose/prefill", req, { signal, timeoutMs: 120_000 }),
    identity: (req: { to: { name?: string; email: string }[]; mailboxId?: ID }) => this.post<{ identityId: ID | null }>("/compose/identity", req),
  };

  readonly drafts = {
    list: () => this.get<{ drafts: Draft[] }>("/drafts"),
    /** `opts.keepalive`: a last save while the page is closing (see `RequestOptions.keepalive`). */
    create: (input: DraftInput, opts?: WriteOptions) => this.post<Draft>("/drafts", withId("draft", input), opts),
    update: (id: ID, req: UpdateDraftRequest, opts?: WriteOptions) => this.put<Draft>(`/drafts/${enc(id)}`, req, opts),
    remove: (id: ID) => this.del(`/drafts/${enc(id)}`),
    /**
     * Queue a draft. `req.draft` saves it first in the same request (only where
     * `canSendWithDraft(hubInfo)`; elsewhere it would be ignored and the stored version sent);
     * `req.baseUpdatedAt` refuses to send over a newer save. Both answer 409 `conflict` with the
     * newer draft (`conflictDraft(err)`) and send nothing.
     */
    send: (id: ID, req: SendRequest = {}) => this.post<OutboxItem>(`/drafts/${enc(id)}/send`, req),
  };

  readonly outbox = {
    list: () => this.get<{ items: OutboxItem[] }>("/outbox"),
    cancel: (id: ID) => this.post<Draft>(`/outbox/${enc(id)}/cancel`),
    sendNow: (id: ID) => this.post<OutboxItem>(`/outbox/${enc(id)}/send-now`),
  };

  /**
   * Share a large file as a OneDrive / Google Drive link (capability "cloudLinks"; the mailbox
   * needs grants.granted "cloudFiles"). Pass the file itself or the id of an upload.
   */
  readonly cloudLinks = {
    create: (mailboxId: ID, source: { file: Blob; filename?: string } | { uploadId: ID }) => {
      const form = new FormData();
      form.append("mailboxId", mailboxId);
      if ("uploadId" in source) form.append("uploadId", source.uploadId);
      else form.append("file", source.file, source.filename ?? (source.file as File).name ?? "file");
      return this.post<CloudLink>("/cloud-links", form, { timeoutMs: 600_000 });
    },
  };

  // ───────────────────────────── mail: people & automation ──

  readonly subscriptions = {
    list: (days = 30) => this.get<{ subscriptions: Subscription[]; days: number }>("/subscriptions", { days }),
  };

  readonly contacts = {
    list: (q: { q?: string; limit?: number } = {}, signal?: AbortSignal) => this.get<{ contacts: Contact[] }>("/contacts", q, { signal, retries: 0 }),
    get: (id: ID) => this.get<PersonCard>(`/contacts/${enc(id)}`),
    /** The person card for an address (capability "providerContacts"; 404 when nobody has it). */
    lookup: (email: string, signal?: AbortSignal) => this.get<PersonCard>("/contacts/lookup", { email }, { signal, retries: 0 }),
    update: (id: ID, patch: { name?: string; vip?: boolean; blocked?: boolean; allowImages?: boolean }) => this.patch<Contact>(`/contacts/${enc(id)}`, patch),
  };

  readonly rules = {
    list: () => this.get<{ rules: Rule[] }>("/rules"),
    create: (input: RuleInput) => this.post<Rule>("/rules", withId("rule", input)),
    update: (id: ID, patch: Partial<RuleInput>) => this.patch<Rule>(`/rules/${enc(id)}`, patch),
    remove: (id: ID) => this.del(`/rules/${enc(id)}`),
    /** Test a (saved or unsaved) rule against existing and the newest 50 messages; changes nothing. */
    test: (req: RuleTestRequest, signal?: AbortSignal) => this.request<RuleTestResult>("POST", "/rules/test", { body: req, signal }),
    apply: (id: ID) => this.post<RuleApplyResult>(`/rules/${enc(id)}/apply`),
    /** A Quick Step on the selection (threadIds / messageIds) or "Run on folder" (folderId). */
    run: (id: ID, req: RuleRunRequest) => this.post<RuleRunResult>(`/rules/${enc(id)}/run`, req, { timeoutMs: 120_000 }),
    /** "Switching to Postern": rules (and signatures) from another mail app's export. dryRun = preview. */
    import: (req: RuleImportRequest) => this.post<RuleImportResult>("/rules/import", req, { timeoutMs: 60_000 }),
    activity: (q: { ruleId?: ID; mailboxId?: ID; messageId?: ID; outcome?: RuleActivityOutcome[]; cursor?: string; limit?: number } = {}, signal?: AbortSignal) =>
      this.get<RuleActivityPage>("/rules/activity", { ...q, outcome: q.outcome?.join(",") }, { signal }),
    undo: (activityId: ID) => this.post<RuleActivity>(`/rules/activity/${enc(activityId)}/undo`),
    settings: () => this.get<RuleSettings>("/rules/settings"),
    updateSettings: (patch: Partial<RuleSettings>) => this.put<RuleSettings>("/rules/settings", patch),
    /** Mail a rule kept on the Hub (capture, redirect sources, permanent deletes). 501 `not_implemented` on Hubs without it. */
    captured: {
      list: (q: { kind?: RuleCustodyKind; mailboxId?: ID; cursor?: string; limit?: number } = {}, signal?: AbortSignal) =>
        this.get<{ items: RuleCustodyItem[]; nextCursor?: string }>("/rules/captured", q, { signal }),
      get: (id: ID, signal?: AbortSignal) => this.get<RuleCustodyDetail>(`/rules/captured/${enc(id)}`, undefined, { signal }),
      emlUrl: (id: ID) => this.url(`/rules/captured/${enc(id)}/eml`),
      eml: async (id: ID) => (await this.raw("GET", `/rules/captured/${enc(id)}/eml`)).blob(),
      restore: (id: ID) => this.post<RuleCustodyItem>(`/rules/captured/${enc(id)}/restore`),
      remove: (id: ID) => this.del(`/rules/captured/${enc(id)}`),
    },
    /** Mail rules send (redirect, forward, reply), stage by stage. 501 `not_implemented` on Hubs without it. */
    queue: {
      list: (q: { status?: RuleOutboundStatus | RuleOutboundStatus[]; cursor?: string; limit?: number } = {}, signal?: AbortSignal) =>
        this.get<RuleOutboundList>("/rules/queue", { ...q, status: Array.isArray(q.status) ? q.status.join(",") : q.status }, { signal }),
      retry: (id: ID) => this.post<RuleOutboundItem>(`/rules/queue/${enc(id)}/retry`),
      recipients: (id: ID, to: string[]) => this.post<RuleOutboundItem>(`/rules/queue/${enc(id)}/recipients`, { to }),
      restore: (id: ID) => this.post<RuleOutboundItem>(`/rules/queue/${enc(id)}/restore`),
      emlUrl: (id: ID) => this.url(`/rules/queue/${enc(id)}/eml`),
      eml: async (id: ID) => (await this.raw("GET", `/rules/queue/${enc(id)}/eml`)).blob(),
    },
  };

  /** Alerts about rule mail (sending paused, queue needs you, …) and where else to send them. 501 on Hubs without it. */
  readonly alerts = {
    list: (signal?: AbortSignal) => this.get<{ alerts: Alert[] }>("/alerts", undefined, { signal }),
    dismiss: (id: ID) => this.post<void>(`/alerts/${enc(id)}/dismiss`),
    channels: () => this.get<AlertChannels>("/alerts/channels"),
    updateChannels: (input: AlertChannelsInput) => this.put<AlertChannels>("/alerts/channels", input),
    test: (channel: AlertChannelKind) => this.post<AlertTestResult>("/alerts/channels/test", { channel }, { timeoutMs: 30_000 }),
  };

  readonly splits = {
    list: () => this.get<{ splits: Split[] }>("/splits"),
    create: (input: SplitInput) => this.post<Split>("/splits", withId("split", input)),
    update: (id: ID, patch: Partial<SplitInput>) => this.patch<Split>(`/splits/${enc(id)}`, patch),
    remove: (id: ID) => this.del(`/splits/${enc(id)}`),
  };

  readonly templates = {
    list: () => this.get<{ templates: Template[] }>("/templates"),
    create: (input: TemplateInput) => this.post<Template>("/templates", withId("template", input)),
    update: (id: ID, patch: Partial<TemplateInput>) => this.patch<Template>(`/templates/${enc(id)}`, patch),
    remove: (id: ID) => this.del(`/templates/${enc(id)}`),
    /** Fresh copies of the template's files for a draft (capability "templateAttachments"). */
    use: (id: ID) => this.post<{ attachments: Upload[] }>(`/templates/${enc(id)}/use`),
  };

  readonly ai = {
    config: () => this.get<AiConfig>("/ai/config"),
    setConfig: (req: { provider: AiConfig["provider"]; apiKey?: string; model?: string; baseUrl?: string }) => this.put<AiConfig>("/ai/config", req),
    summarize: (threadId: ID) => this.post<{ summary: string }>("/ai/summarize", { threadId }, { timeoutMs: 120_000 }),
    draft: (threadId: ID, instructions?: string) => this.post<{ html: string }>("/ai/draft", { threadId, instructions }, { timeoutMs: 120_000 }),
    /** One message's text in `target` (BCP-47), quoted history left out. */
    translate: (messageId: ID, target: string) => this.post<AiTranslation>("/ai/translate", { messageId, target }, { timeoutMs: 120_000 }),
    /** "Check with AI" (capability "aiScreening"): the verdict is stored on the message too. */
    check: (messageId: ID) => this.post<AiCheck>("/ai/check", { messageId }, { timeoutMs: 120_000 }),
  };
}

let zoneCache: string | null | undefined;

/** The device's IANA time zone, "" when the runtime can't tell. */
function deviceTimeZone(): string {
  if (zoneCache === undefined) {
    try {
      zoneCache = Intl.DateTimeFormat().resolvedOptions().timeZone || null;
    } catch {
      zoneCache = null;
    }
  }
  return zoneCache ?? "";
}
