/**
 * Postern Hub API — the contract between the Hub (Go) and every client.
 *
 * This file is the SINGLE SOURCE OF TRUTH. The Go Hub mirrors these shapes
 * exactly (JSON field names are camelCase as written here). Change it first,
 * then both sides.
 *
 * Conventions
 * - Base path: /api/v1. JSON in and out (UTF-8). Unknown fields are ignored.
 * - IDs are opaque strings with a type prefix ("thr_01j…"). Never parse them.
 * - Timestamps (ISODate) are RFC 3339 UTC with milliseconds: "2026-11-08T10:00:00.000Z".
 * - Optional fields may be absent; `null` is used only where noted.
 * - Errors: non-2xx status with body ApiErrorBody.
 * - Auth: web/desktop use the HttpOnly cookie `mc_session`; mobile sends
 *   `Authorization: Bearer <token>`.
 * - CSRF: EVERY non-GET /api request must send header `X-MC-Client: <ClientKind>`.
 *   (The Hub rejects cross-origin requests; there is no CORS.)
 * - Lists are returned wrapped in an object unless noted (forward compatible).
 */

// ───────────────────────────────────────────────────────────── Common ──

export type ID = string;
export type ISODate = string;

export interface Address {
  name?: string;
  email: string;
}

export type ErrorCode =
  | "invalid_request"
  | "unauthorized"
  | "forbidden"
  | "not_found"
  | "conflict"
  | "already_sending" // 409: the draft is in the outbox (queued, sending or recently sent); details.item = the OutboxItem
  | "gone" // sync cursor expired → re-bootstrap
  | "too_large"
  | "rate_limited"
  | "totp_required" // login needs a TOTP or recovery code
  | "setup_required" // Hub has no admin yet → POST /setup
  | "auth_failed" // a mail provider rejected credentials
  | "provider_error" // a mail provider failed / unreachable
  | "not_configured" // e.g. Google OAuth client not configured on this Hub
  | "csrf"
  | "reauth_required" // confirm with the password (details.password) or sign in again first
  | "locked" // 423: zero-access, the user's data is locked until a device unlocks it
  | "not_implemented" // the endpoint exists in the protocol but this Hub does not provide it yet (501)
  | "internal";

export interface ApiErrorBody {
  error: {
    code: ErrorCode;
    message: string;
    details?: unknown;
    /** `message` is a sentence written for the person, in their language: show it as it is. */
    userText?: boolean;
    /** The technical cause (a server's own words), for a "Details" disclosure. Never a message. */
    detail?: string;
  };
}

/** Product name — change here (and in hub/internal/version) to rebrand. */
export const PRODUCT_NAME = "Postern";
/** Deep-link scheme used by the apps (pairing QR codes, app-login redirects). */
export const APP_SCHEME = "postern";
/** Scheme from before the rename to Postern: still accepted for app-login redirects and deep links. */
export const LEGACY_APP_SCHEME = "mailclient";

/**
 * "watchos": a companion device (Apple Watch) signed in through its iPhone with
 * POST /api/v1/devices/current/companions (Hubs with the "companionDevices" capability).
 * It never signs in by itself, has a bearer token, and never gets mailbox credentials.
 */
export type ClientKind = "web" | "desktop" | "ios" | "android" | "watchos";

/** Request header every client sends on non-GET requests (CSRF protection). */
export const CLIENT_HEADER = "X-MC-Client";
/**
 * The device's IANA time zone ("Europe/Berlin"), sent on every request. The Hub writes the dates
 * of reply and forward headers in it, and keeps it (with Accept-Language) for the text it writes
 * on its own, such as notifications.
 */
export const TIME_ZONE_HEADER = "X-MC-Time-Zone";
/** Cookie used by browser sessions (HttpOnly; not readable from JS). */
export const SESSION_COOKIE = "mc_session";
export const API_BASE = "/api/v1";
export const API_VERSION = 1;

// ─────────────────────────────────────────────────────── Hub info/setup ──

export type Capability =
  | "passkeys"
  | "totp"
  | "oidc"
  | "pairing"
  | "webPush"
  | "relayPush"
  | "search"
  | "rules"
  | "splits"
  | "screener"
  | "sendLater"
  | "undoSend"
  | "snooze"
  | "followUp"
  | "templates"
  | "imageProxy"
  | "invites"
  | "ai"
  | "calendarInvites"
  | "gmailOAuth" // Google OAuth client configured
  | "microsoftOAuth" // Microsoft client configured
  /** POST /drafts/{id}/send honours `draft` (save and send in one request) and `baseUpdatedAt`.
   *  A server without it ignores both fields, so clients send `draft` only when this is listed
   *  (and never to a device engine, which passes its Hub's capabilities through). */
  | "sendWithDraft"
  /** POST /devices/current/companions: a phone app signs in its watch directly (no pairing prompt). */
  | "companionDevices"
  /** `mailbox` of GET /threads and GET /counts takes several ids joined by commas. */
  | "mailboxSets"
  /** Command "view.markAllRead": mark everything in a list read, the unified Inbox included. */
  | "viewMarkAllRead"
  /** Command "command.restore": undo that puts every message a command moved back where it was.
   *  A server without it is undone with inverse commands. */
  | "commandRestore"
  /** GET /threads takes sort, order, filter and unit (message lists); thread.flag takes color and
   *  dueAt; the commands view.empty and message.archive / moveToInbox / move / spam exist. */
  | "listPower"
  | "threadColor"
  | "scamCheck"
  | "aiScreening"
  | "listColumns"
  /** Errors, mailbox status and setup help come in the account's language (Accept-Language before sign-in). */
  | "localizedText"
  /** Search depth (batch 2H): `body:` and `has:pdf|document|spreadsheet|presentation|image`
   *  operators, attachment text in the index, GET /search/top (best matches first). */
  | "searchTop"
  /** POST /search/server: ask the mail providers themselves (mail not stored on this engine). */
  | "searchServer"
  /** Splits with placement "sidebar" (saved searches / smart folders), view "saved:<id>". */
  | "savedSearches"
  /** GET /attachments: every attachment across all mailboxes. */
  | "attachmentList"
  /** SendRequest.archive: archive the conversation once the message is sent (also send later). */
  | "sendAndArchive"
  /** DraftInput.requestReadReceipt, MessageBody.readReceipt and POST /messages/{id}/read-receipt. */
  | "readReceipts"
  /** Template.attachments and POST /templates/{id}/use. */
  | "templateAttachments"
  /** GET /nudges and POST /nudges/{threadId}/dismiss ("no reply yet"). */
  | "nudges"
  /** POST /threads/{id}/cleanup (conversation clean up). */
  | "threadCleanup"
  /** Message.reactions / Message.isReaction and POST /messages/{id}/react. */
  | "reactions"
  /** POST /cloud-links (share a large file as a OneDrive / Google Drive link). */
  | "cloudLinks"
  /** Provider address books (Mailbox.grants "contacts"), Contact.sources/phones/…, GET /contacts/lookup. */
  | "providerContacts"
  /** POST /mailboxes/{id}/shared (Microsoft shared or delegated mailboxes), Identity.delegation. */
  | "sharedMailboxes"
  /** GET /mailboxes/{id}/aliases (send-as addresses the provider knows). */
  | "aliasDiscovery"
  /** /signatures: one signature library per person, shared by their addresses. */
  | "signatureLibrary";

/** GET /api/v1/info — public. */
export interface HubInfo {
  name: string; // Hub display name ("Smith Family Mail")
  version: string;
  apiVersion: number;
  capabilities: Capability[];
  setupRequired: boolean; // true until the first admin exists
  /** Setup from this browser needs the one-time code from the Hub's log (`postern-hub setup-code`). */
  setupCodeRequired?: boolean;
  publicUrl: string | null;
  auth: {
    password: boolean;
    passkeys: boolean; // false when not served over HTTPS (WebAuthn needs a secure context)
    oidc: { name: string } | null;
    registration: "invite" | "closed";
  };
  /** VAPID public key for Web Push (base64url), null when unavailable. */
  webPushPublicKey: string | null;
  /** "hub" when served by the Hub; "engine" when served by a device's local mail engine
   *  (direct mode, see docs/dev/DIRECT-MODE.md). */
  mode?: "hub" | "engine";
  /** Engine mode only: the Hub this engine is attached to. */
  hubUrl?: string;
  /** A Postern+ (hosted) Hub: sign-in goes through the portal only. */
  hosted?: boolean;
  /** The Postern+ portal, on hosted Hubs. */
  plusPortal?: string;
  engineVersion?: string;
  /** Engine mode only (offline-first, DIRECT-MODE.md §11): whether the Hub is reachable
   *  right now, and how many local changes wait to be synced to it. */
  hubOnline?: boolean;
  pendingChanges?: number;
  /** The Hub is installing an update and restarts in a moment (Hubs from 0.9; see "hub.updating"). */
  updating?: boolean;
  /** Largest file, and the most all files of one message may add up to (POSTERN_MAX_UPLOAD_MB).
   *  Engines report their own. Missing on older Hubs: 25 MB. */
  maxUploadBytes?: number;
}

// ───────────────────────────── Postern+ (hosted) ──

export type PlusPlan = "plus" | "family";
export type PlusStatusKind = "trial" | "active" | "past_due" | "canceled" | "read_only";

/** GET /api/v1/plus (session) — Postern+ Hubs only; 404 on self-hosted Hubs. */
export interface PlusStatus {
  hosted: true;
  portalUrl: string;
  plan: PlusPlan;
  /** Nothing is sold (free beta): show no plan and no billing status. */
  free?: boolean;
  status: PlusStatusKind;
  trialEndsAt?: ISODate;
  periodEndsAt?: ISODate;
  /** owner: the Postern+ account holder; member: a family member on the owner's Hub. */
  role: "owner" | "member";
}

/** POST /api/v1/plus/delete-account (session, step-up like other sensitive changes: `password`
 *  or `code` (TOTP) unless this session proved a credential in the last 10 minutes; otherwise
 *  403 reauth_required, details.password tells whether a password can confirm). Owner: the whole
 *  Postern+ account; member: only their own user. → 202 */
export interface PlusDeleteAccountRequest {
  password?: string;
  code?: string;
}
export interface PlusDeleteAccountResponse {
  deletesAt: ISODate;
  /** The portal page that shows the deletion (and where it can be finished in the browser). */
  manageUrl: string;
}

/** POST /api/v1/setup — only while setupRequired. Creates the admin and signs in. */
export interface SetupRequest {
  hubName?: string;
  name: string;
  email: string;
  password: string; // min 10 chars
  client: ClientKind;
  deviceName?: string;
  /** Required unless the request comes straight from the Hub's own machine (HubInfo.setupCodeRequired). */
  setupCode?: string;
}

// ───────────────────────────────────────────────────────────── Auth ──

export type Role = "admin" | "member";

export interface User {
  id: ID;
  email: string;
  name: string;
  role: Role;
  totpEnabled: boolean;
  passkeyCount: number;
  createdAt: ISODate;
  /** The account has an encryption password (docs/dev/ZERO-ACCESS.md). */
  zeroAccess?: boolean;
}

export interface Device {
  id: ID;
  name: string; // "Alex's iPhone", "Firefox on Linux"
  client: ClientKind;
  platform: string; // short UA/OS summary
  createdAt: ISODate;
  lastSeenAt: ISODate;
  lastIp?: string;
  current: boolean; // the device making this request
  pushEnabled: boolean;
  /** A companion device (client "watchos"): the phone it was connected through and is signed out with. */
  parentId?: ID;
}

/** Result of every successful sign-in. `token` is only returned to ios/android/watchos clients. */
export interface AuthResult {
  user: User;
  device: Device;
  token?: string;
  /**
   * Native apps only (with `token`): headers for the access gateway in front of
   * this Hub (a Cloudflare Access service token). Send them on every request to
   * the Hub, WebSockets included. Absent when the Hub has no gateway configured.
   */
  edgeHeaders?: EdgeHeaders;
  /** Zero-access (app sign-in with `publicKey`): the account key sealed to that device key. */
  sealedAccountKey?: string;
}

/**
 * Access-gateway headers, e.g. {"CF-Access-Client-Id": "…", "CF-Access-Client-Secret": "…"}.
 * The Hub also hands them out base64url(JSON)-encoded in the `edge` query parameter of the
 * pairing QR code (postern://pair?hub=…&code=…&edge=…) and of the app sign-in redirect
 * (postern://auth?code=…&state=…&edge=…), because an app needs them to reach the Hub at all.
 */
export type EdgeHeaders = Record<string, string>;

/** Query parameter that carries base64url(JSON(EdgeHeaders)). */
export const EDGE_PARAM = "edge";

/** POST /api/v1/auth/login — public. 401 {code:"totp_required"} when a second factor is needed. */
export interface LoginRequest {
  email: string;
  password: string;
  totp?: string;
  recoveryCode?: string;
  client: ClientKind;
  deviceName?: string;
}

/** POST /api/v1/auth/logout — revokes the current session. 204. */
/** GET  /api/v1/auth/session — current {user, device}; 401 if signed out. */
export interface SessionInfo {
  user: User;
  device: Device;
  /** Zero-access: the user's data is locked until a device unlocks it (POST /account/unlock). */
  locked?: boolean;
}

/**
 * Zero-access encryption (docs/dev/ZERO-ACCESS.md).
 * POST /api/v1/auth/prelogin {email} → EncryptionKDF ("none" for a normal password)
 */
export interface EncryptionKDF {
  kdf: "argon2id" | "none";
  salt?: string; // base64, 16 bytes
  t?: number;
  m?: number; // KiB
  p?: number;
}
/** GET /api/v1/account/encryption (also returned by the calls that change it) */
export interface AccountEncryption {
  enabled: boolean;
  /** This Hub lets users turn it on (POSTERN_ZERO_ACCESS). */
  available: boolean;
  locked: boolean;
  kdf?: EncryptionKDF;
  /** base64 AES-GCM values (version byte, 12-byte nonce, ciphertext and tag) */
  wrappedK?: string;
  wrappedKRecovery?: string;
  wrappedDek?: string;
}
/** POST /api/v1/account/encryption */
export interface EnableEncryptionRequest {
  password: string;
  authKey: string;
  kdf: EncryptionKDF;
  wrappedK: string;
  wrappedKRecovery: string;
  recoveryAuth: string;
  wrappedDek: string;
  kcv: string;
}

/**
 * Passkeys (WebAuthn). `options` is the JSON form produced by the server
 * library ({publicKey: …} as PublicKeyCredential*OptionsJSON with base64url
 * fields) — pass `options.publicKey` to @simplewebauthn/browser as optionsJSON.
 */
export interface PasskeyBeginResponse {
  flowId: ID;
  options: { publicKey: Record<string, unknown> };
}
/** POST /api/v1/account/passkeys/register/begin (authed) {password?, code?} → PasskeyBeginResponse. 403 reauth_required
 *  when the session proved no credential in the last 10 minutes; ask for the password (details.password) and repeat. */
/** POST /api/v1/account/passkeys/register/finish (authed) → Passkey */
export interface PasskeyRegisterFinishRequest {
  flowId: ID;
  credential: unknown; // RegistrationResponseJSON
  name?: string;
}
/** POST /api/v1/auth/passkeys/login/begin (public) → PasskeyBeginResponse (discoverable credentials; email optional) */
export interface PasskeyLoginBeginRequest {
  email?: string;
}
/** POST /api/v1/auth/passkeys/login/finish (public) → AuthResult */
export interface PasskeyLoginFinishRequest {
  flowId: ID;
  credential: unknown; // AuthenticationResponseJSON
  client: ClientKind;
  deviceName?: string;
}
export interface Passkey {
  id: ID;
  name: string;
  createdAt: ISODate;
  lastUsedAt?: ISODate;
}

/**
 * OIDC single sign-on (when HubInfo.auth.oidc != null):
 *   GET /api/v1/auth/oidc/start?client=web&returnTo=/path → 302 to IdP
 *   GET /api/v1/auth/oidc/callback → sets cookie, 302 to returnTo
 */

/**
 * Mobile "sign in through the browser" (PKCE, like OAuth):
 * 1. App opens https://hub/app-login?redirect_uri=postern://auth&state=S&code_challenge=C&client=ios&device_name=N
 *    in the system browser (ASWebAuthenticationSession / Custom Tabs).
 * 2. The web app signs the user in (any method) and asks for consent, then calls
 *    POST /api/v1/auth/app-code (browser session only). Unless the session signed in within the
 *    last 10 minutes this needs `password` (or `code`, TOTP); otherwise 403 reauth_required.
 *    The answer is a single-use `ticket`, never the code.
 * 3. The page submits the ticket in a top-level HTML form post (field `ticket`) to `action`
 *    (/api/v1/auth/app-code/redirect); the Hub answers 303 → redirectUri?code=…&state=…, so no
 *    page script can read the code.
 * 4. The app calls POST /api/v1/auth/app-token with the code + verifier.
 * Allowed redirect URIs: `postern://…`; in dev mode (POSTERN_DEV) also `exp://…`.
 */
export interface AppCodeRequest {
  redirectUri: string;
  state: string;
  codeChallenge: string; // base64url(SHA-256(verifier))
  codeChallengeMethod: "S256";
  client: ClientKind;
  deviceName: string;
  password?: string;
  code?: string;
  /** The app's P-256 device key (base64, from the app-login URL's `device_key`). */
  publicKey?: string;
  /** Zero-access: the account key sealed to `publicKey` by this page (base64). */
  sealedAccountKey?: string;
}
export interface AppCodeResponse {
  ticket: string;
  action: string; // form-post target, "/api/v1/auth/app-code/redirect"
}
export interface AppTokenRequest {
  code: string;
  codeVerifier: string;
}
// → AuthResult (with token)

/**
 * Device pairing by QR code (approve a new device from a signed-in one):
 * 1. Signed-in device: POST /api/v1/pairing → PairingCode; show `qr` as a QR code.
 * 2. New device scans it (or opens `url`), then POST /api/v1/pairing/claim (public).
 * 3. Signed-in device receives WS `pairing.request` and calls approve/deny.
 * 4. New device polls GET /api/v1/pairing/claims/{claimId}?pollToken=… every 2 s.
 *    On approval it receives AuthResult (web clients also get the cookie).
 */
export interface PairingCode {
  code: string; // "K7QF-2M9X"
  expiresAt: ISODate; // 5 minutes
  url: string; // https://hub/pair#K7QF-2M9X (opens the web app's pairing screen)
  qr: string; // postern://pair?hub=<urlencoded base url>&code=K7QF-2M9X
}
/**
 * POST /api/v1/devices/current/companions (authed, ios app sessions only; capability
 * "companionDevices") → 201 AuthResult with `token`. Signs in a companion device (the user's
 * Apple Watch) as a child of the calling device: no pairing code, no approval prompt on other
 * devices. The companion is never trusted for mailbox credentials (vault routes answer 403)
 * and is signed out together with its parent device. Rate limited per user. A Hub without it
 * answers 404: fall back to pairing (the watch then signs in as "ios").
 */
export interface CompanionRequest {
  client: "watchos";
  deviceName?: string; // default "Apple Watch"
}

export interface PairingClaimRequest {
  code: string;
  client: ClientKind;
  deviceName: string;
  /** The new device's P-256 key (base64): pushes are sealed to it, and it can receive the account key. */
  publicKey?: string;
}
export interface PairingClaim {
  claimId: ID;
  pollToken: string;
  expiresAt: ISODate;
}
export interface PairingClaimStatus {
  status: "pending" | "approved" | "denied" | "expired";
  auth?: AuthResult;
  /** Zero-access: the account key the approving device sealed to this device's key (base64). */
  sealedAccountKey?: string;
}
/** POST /api/v1/pairing/claims/{claimId}/approve | /deny (authed) → 204 */

/** Invites. GET /api/v1/auth/invites/{code} (public) → InviteInfo */
export interface InviteInfo {
  valid: boolean;
  email?: string;
  hubName: string;
}
/** POST /api/v1/auth/register (public) → AuthResult */
export interface RegisterRequest {
  inviteCode: string;
  name: string;
  email: string;
  password: string;
  client: ClientKind;
  deviceName?: string;
}

// ─────────────────────────────────────────────────────────── Account ──

/** PATCH /api/v1/account → User */
export interface UpdateAccountRequest {
  name?: string;
  email?: string;
  /** Changing the email needs the current password (or `code`, TOTP, for accounts without one)
   *  unless this session signed in within the last 10 minutes; otherwise 403 reauth_required. */
  currentPassword?: string;
  code?: string;
}
/** POST /api/v1/account/password → 204 (revokes other sessions) */
export interface ChangePasswordRequest {
  currentPassword: string; // "" when setting a first password (needs `code` or a recent sign-in)
  newPassword: string;
  code?: string;
}
/** POST /api/v1/account/totp/setup {password?, code?} → TotpSetup (403 reauth_required as for a new passkey) */
export interface TotpSetup {
  secret: string; // base32
  otpauthUrl: string; // render as QR
}
/** POST /api/v1/account/totp/enable {code} → {recoveryCodes} */
export interface TotpEnableRequest {
  code: string;
}
export interface TotpEnableResponse {
  recoveryCodes: string[];
}
/** POST /api/v1/account/totp/disable {password} → 204 */
/** GET /api/v1/account/passkeys → {passkeys: Passkey[]}; DELETE /api/v1/account/passkeys/{id} → 204 */
/** GET /api/v1/account/security-events?limit=100 → {events: SecurityEvent[]} */
export interface SecurityEvent {
  id: ID;
  kind:
    | "login"
    | "login_failed"
    | "logout"
    | "device_paired"
    | "device_revoked"
    | "password_changed"
    | "totp_enabled"
    | "totp_disabled"
    | "passkey_added"
    | "passkey_removed"
    | "mailbox_added"
    | "mailbox_removed"
    | "export"
    | "vault_access" // a device fetched mailbox credentials (direct mode)
    | "encryption_enabled"
    | "encryption_disabled"
    | "password_recovered"
    | "recovery_failed";
  at: ISODate;
  deviceName?: string;
  ip?: string;
  detail?: string;
}
/** GET /api/v1/account/export → application/json download of all account configuration (no credentials). */
/** DELETE /api/v1/account {password} → 204. Deletes the user and all their data. */

// ─────────────────────────────────────────────────────────── Devices ──

/** GET /api/v1/devices → {devices: Device[]} */
/** PATCH /api/v1/devices/{id} {name} → Device */
/** DELETE /api/v1/devices/{id} → 204 (revokes; the device's cache is wiped when it next connects) */

/** POST /api/v1/devices/current/push — register this device for push → 204 */
export type PushRegistration =
  | {
      kind: "webpush";
      endpoint: string;
      keys: { p256dh: string; auth: string };
    }
  | { kind: "relay"; platform: "ios" | "macos" | "android"; token: string } // APNs / FCM device token (a Mac gets pushes only while Postern is quit)
  | { kind: "unifiedpush"; endpoint: string };
/** DELETE /api/v1/devices/current/push → 204 */

// ────────────────────────────────────────────────────────── Settings ──

export type SwipeAction = "archive" | "trash" | "read" | "flag" | "snooze" | "none";
/** A long (full) swipe: an action, or "same" = the short swipe's action. */
export type LongSwipeAction = SwipeAction | "same";

/** How lists are ordered (GET /threads sort/order). */
export type ListSort = "date" | "from" | "subject" | "size";
export type ListOrder = "desc" | "asc";

/** "rows": sender, subject and preview stacked. "columns": one line per conversation in a table
 *  with a header, like a classic mail program (capability "listColumns"). Apps show rows on phones
 *  and wherever the list is too narrow for a table. */
export type ListLayout = "rows" | "columns";
/** Columns of the table, in the order shown. The unread dot always comes first and isn't listed. */
export type ListColumn = "flag" | "attachment" | "from" | "subject" | "tags" | "date" | "mailbox" | "size";

/** What AI screening does with new mail from people you don't know: nothing, rate it, or rate it
 *  and move what it calls dangerous to Spam (capability "aiScreening"; needs an AI provider). */
export type AiScreening = "off" | "rate" | "spam";

/** Times the snooze menu offers: "Tomorrow", "Next week" and "In a month" use `morning`,
 *  "This evening" uses `evening`, "This weekend" is `weekend` at `weekendTime`. */
export interface SnoozeTimes {
  morning: string; // "08:00"
  evening: string; // "18:00"
  weekend: "sat" | "sun";
  weekendTime: string; // "09:00"
}

export interface AccountSettings {
  theme: "system" | "light" | "dark";
  accent: string; // hex color
  density: "comfortable" | "compact";
  readingPane: "right" | "bottom" | "off";
  conversationView: boolean;
  markReadOnOpen: "immediately" | "delay" | "never"; // delay = 2 s
  undoSendSeconds: 0 | 5 | 10 | 20 | 30;
  remoteImages: "block" | "known" | "allow"; // known = senders you have written to / allowed
  splitInbox: boolean;
  screener: boolean; // hold first-time senders in the Screener
  swipeLeft: SwipeAction;
  swipeRight: SwipeAction;
  /** Long (full) swipes; "same" = the short swipe's action. */
  swipeLeftLong: LongSwipeAction;
  swipeRightLong: LongSwipeAction;
  /** "default" = the Gmail-style set; "outlook" = Outlook's keys (Ctrl/Cmd+R, Delete, Insert…). */
  shortcuts: "default" | "outlook" | "off";
  customShortcuts: Record<string, string>; // actionId → key combo
  /** people = only mail the Hub classifies as from a person (not notifications or newsletters), plus VIPs. */
  notifyMode: "all" | "vip" | "people" | "none";
  quietHours: { enabled: boolean; start: string; end: string }; // "22:00"
  notifyPreviewOnMobile: boolean; // include sender/subject in mobile push (passes through Apple/Google)
  defaultReply: "reply" | "replyAll";
  sendShortcut: "mod+enter" | "enter"; // enter only for plain text quick replies
  afterArchive: "next" | "previous" | "list";
  language: string; // "system" or BCP 47
  timeFormat: "system" | "12h" | "24h";
  aiEnabled: boolean;
  aiScreening: AiScreening;
  /** Whether the Hub keeps a full copy of your mail. "auto": only while you use the web app
   *  (last 7 days); otherwise the Hub just watches your inboxes. "always": keep it. */
  hubMailCopy: "auto" | "always";
  /** IANA time zone the user is in ("" = not known yet: the Hub's). The apps set it to their
   *  device's zone when they start; quiet hours and rule times use it. */
  timeZone: string;
  /** Remove tracking parameters (utm_*, fbclid, gclid, mc_eid, _hsenc, …) from links in received mail. */
  stripLinkTracking: boolean;
  /** Compose: warn when a message goes to people outside the sending identity's organisation. */
  warnExternalRecipients: boolean;
  /** Compose: ask "Send this message?" (listing the recipients) before every send. */
  confirmBeforeSend: boolean;
  /** "Report phishing" (outside Microsoft 365, which reports to Microsoft) also forwards the
   *  message as an attachment to this address ("" = only move it to spam). */
  phishingReportAddress: string;
  /** List order. Pinned conversations stay on top of the Inbox in every order. */
  sortBy: ListSort;
  sortOrder: ListOrder;
  listLayout: ListLayout;
  listColumns: ListColumn[];
  /** "Today / Yesterday / This week…" headers in lists sorted by date. */
  dateGroups: boolean;
  /** Lines of preview text under the subject (0 = none). */
  previewLines: 0 | 1 | 2 | 3;
  /** Sender pictures (or initials) in lists. */
  showAvatars: boolean;
  snoozeTimes: SnoozeTimes;
  /** Replies and forwards show a "Send and archive" button (and the send-later menu an
   *  "and archive" choice). Older servers: absent = false. */
  sendAndArchive: boolean;
  /** How to answer a sender's read-receipt request: "ask" shows a prompt on the message,
   *  "never" ignores every request. Receipts are never sent automatically. */
  readReceipts: "ask" | "never";
  /** New messages start with "Request a read receipt" switched on. */
  requestReadReceipts: boolean;
  /** Show "No reply yet" suggestions for mail you sent (GET /nudges). */
  nudges: boolean;
}

export interface DeviceSettings {
  notifications: boolean;
  sound: boolean;
  cacheDays: number; // offline window for this device
  appLock: boolean; // biometric lock (mobile/desktop)
  /** Direct mode (native apps with their own engine): fetch remote images through the Hub's
   *  image proxy while it is reachable, so senders see the Hub's address, not this device's. */
  imagesThroughHub: boolean;
}

export const DEFAULT_ACCOUNT_SETTINGS: AccountSettings = {
  theme: "system",
  accent: "#3b6cf6",
  density: "comfortable",
  readingPane: "right",
  conversationView: true,
  markReadOnOpen: "immediately",
  undoSendSeconds: 10,
  remoteImages: "known",
  splitInbox: false,
  screener: false,
  swipeLeft: "archive",
  swipeRight: "read",
  swipeLeftLong: "same",
  swipeRightLong: "same",
  shortcuts: "default",
  customShortcuts: {},
  notifyMode: "all",
  quietHours: { enabled: false, start: "22:00", end: "07:00" },
  notifyPreviewOnMobile: true,
  defaultReply: "reply",
  sendShortcut: "mod+enter",
  afterArchive: "next",
  language: "system",
  timeFormat: "system",
  aiEnabled: false,
  aiScreening: "off",
  hubMailCopy: "auto",
  timeZone: "",
  stripLinkTracking: true,
  warnExternalRecipients: false,
  confirmBeforeSend: false,
  phishingReportAddress: "",
  sortBy: "date",
  sortOrder: "desc",
  listLayout: "rows",
  listColumns: ["flag", "attachment", "from", "subject", "tags", "date", "mailbox"],
  dateGroups: true,
  previewLines: 2,
  showAvatars: true,
  snoozeTimes: { morning: "08:00", evening: "18:00", weekend: "sat", weekendTime: "09:00" },
  sendAndArchive: false,
  readReceipts: "ask",
  requestReadReceipts: false,
  nudges: true,
};

export const DEFAULT_DEVICE_SETTINGS: DeviceSettings = {
  notifications: true,
  sound: true,
  cacheDays: 90,
  appLock: false,
  imagesThroughHub: false,
};

/** GET /api/v1/settings → Settings (defaults merged in) */
export interface Settings {
  account: AccountSettings;
  device: DeviceSettings;
}
/** PATCH /api/v1/settings → Settings. Shallow-merges the given keys. */
export interface UpdateSettingsRequest {
  account?: Partial<AccountSettings>;
  device?: Partial<DeviceSettings>;
}

// ───────────────────────────────────────────────────────── Mailboxes ──

export type ProviderKind = "imap" | "gmail" | "microsoft" | "jmap";
export type AuthMethod = "oauth" | "oauth_device" | "password" | "token";
export type MailboxStatus =
  | "connecting"
  | "backfilling" // initial history download in progress
  | "live"
  | "degraded" // temporary errors, retrying
  | "auth_error" // credentials rejected → user must re-authenticate
  | "paused";

export interface ServerConfig {
  host: string;
  port: number;
  security: "tls" | "starttls" | "none";
  insecureSkipVerify?: boolean;
}

export interface Mailbox {
  id: ID;
  email: string;
  displayName: string; // sender name used for new identities
  provider: ProviderKind;
  providerLabel: string; // "Gmail", "Outlook", "iCloud", "Yahoo", "Fastmail", "IMAP"
  color: string; // hex
  status: MailboxStatus;
  statusMessage?: string; // last error, user-facing
  lastSyncAt?: ISODate;
  checkPending?: boolean; // GET /mailboxes: a manual check is queued or still syncing
  backfill: { done: boolean; progress: number }; // progress 0..1
  notify: "default" | "all" | "vip" | "people" | "none"; // default = AccountSettings.notifyMode
  /** Notification sound for this mailbox's new mail (MAILBOX_SOUNDS). "default" = the platform's. */
  sound: MailboxSound;
  sortOrder: number;
  createdAt: ISODate;
  imap?: ServerConfig; // password mailboxes
  smtp?: ServerConfig;
  username?: string;
  /** What deleting a folder does with its mail: "trash" (moved to the trash; Outlook: the folder goes
   *  to Deleted Items) or "keep" (Gmail: only the label goes, the mail stays in All Mail). */
  folderDelete?: FolderDeleteMail;
  /** Google / Outlook mailboxes: may Postern use the provider calendar (answer invites in the calendar, free/busy)?
   *  connected: yes. available: a "Connect calendar" button can ask for it (OAuthStartRequest.grants ["calendar"]).
   *  Absent: not possible for this mailbox (IMAP, JMAP). */
  calendar?: "connected" | "available";
  /** Google / Outlook mailboxes: may Postern change the provider's mailbox settings (out-of-office, server filters)?
   *  Same values as `calendar`; grant with OAuthStartRequest.grants ["mailSettings"]. */
  mailSettings?: "connected" | "available";
  /**
   * More access than mail beyond calendar / mailSettings (capability "providerContacts",
   * "cloudLinks", "sharedMailboxes"), as grants (OAuthStartRequest.grants). `available`: what this
   * mailbox's provider offers and this Hub can ask for; `granted`: what the mailbox's sign-in
   * allows today. A Google or Microsoft mailbox gets more with POST /mailboxes/oauth/start
   * {provider, mailboxId, grants} (a new consent); IMAP/JMAP mailboxes get "contacts" when the Hub
   * finds a CardDAV / JMAP address book with the mailbox's password. The Hub never uses a feature
   * that is not granted. Absent on older Hubs = nothing.
   */
  grants?: { available: MailboxGrant[]; granted: MailboxGrant[] };
  /** Provider address book state, when "contacts" is granted. */
  contacts?: { count: number; syncedAt?: ISODate; error?: string };
  /** A Microsoft shared or delegated mailbox: the id of the mailbox whose sign-in opens it
   *  (POST /mailboxes/{id}/shared). Removing that mailbox removes this one. */
  sharedVia?: ID;
}

/**
 * "contacts": read the provider's address book (Google People incl. "other contacts",
 *   Microsoft Graph contacts, CardDAV / JMAP contacts). Read-only.
 * "cloudFiles": put large attachments in the account's OneDrive / Google Drive and send a link.
 * "sharedMailboxes": open Microsoft shared and delegated mailboxes, send as / on behalf of them.
 */
export type MailboxGrant = "contacts" | "cloudFiles" | "sharedMailboxes";

/**
 * POST /api/v1/mailboxes/{id}/shared {email, displayName?} → Mailbox (capability "sharedMailboxes").
 * Adds the Microsoft shared mailbox (or a colleague's mailbox delegated to you) `email` as its own
 * mailbox that uses the sign-in of mailbox {id}, which must have "sharedMailboxes" granted.
 * The Hub checks access first: 403 forbidden "You don't have access to {email}." / 404.
 * Its default identity sends as the shared address (Identity.delegation "sendAs").
 */
export interface AddSharedMailboxRequest {
  email: string;
  displayName?: string;
}

/**
 * GET /api/v1/mailboxes/{id}/aliases → {aliases: DiscoveredAlias[]; supported: boolean}
 * (capability "aliasDiscovery"). The send-as addresses the provider knows for the mailbox:
 * Gmail "Send mail as" (users.settings.sendAs), Microsoft proxy addresses, JMAP identities.
 * `supported` is false for IMAP mailboxes (no such list). Add one with POST /identities.
 */
export interface DiscoveredAlias {
  email: string;
  name?: string;
  /** The provider confirmed the address (Gmail: verificationStatus accepted). */
  verified: boolean;
  /** The mailbox's own primary address. */
  primary: boolean;
  /** An identity with this address already exists for the mailbox. */
  hasIdentity: boolean;
}

export type FolderDeleteMail = "trash" | "keep";

/** Notification sounds a mailbox can use. chime/bell/ping ship with every app
 *  (apps/shared/sounds/*.wav); "none" is silent. */
export const MAILBOX_SOUNDS = ["default", "chime", "bell", "ping", "none"] as const;
export type MailboxSound = (typeof MAILBOX_SOUNDS)[number];

/** POST /api/v1/mailboxes/discover → DiscoverResult */
export interface DiscoverRequest {
  email: string;
}
export interface DiscoverResult {
  email: string;
  provider: ProviderKind; // recommended adapter
  providerLabel: string;
  authMethods: AuthMethod[]; // preference order, filtered to what this Hub can do
  imap?: ServerConfig;
  smtp?: ServerConfig;
  jmapSessionUrl?: string;
  appPasswordUrl?: string;
  /** Step-by-step guide for what has to be done at the provider first. */
  guideUrl?: string;
  usernameHint?: string;
  help?: string;
}

/** POST /api/v1/mailboxes → Mailbox. The Hub verifies the connection first (422 auth_failed / provider_error). */
export type AddMailboxRequest = (
  | {
      kind: "password";
      email: string;
      displayName?: string;
      username?: string; // defaults to email
      password: string;
      imap: ServerConfig;
      smtp: ServerConfig;
      color?: string;
    }
  | {
      kind: "jmap";
      email: string;
      displayName?: string;
      sessionUrl: string;
      token: string;
      color?: string;
    }
  | {
      /** Device engines only (native bearer sessions): a Microsoft mailbox the device added
       *  with the device-code flow while the Hub was unreachable, replayed with the refresh
       *  token it obtained (DIRECT-MODE.md §11.4). */
      kind: "oauth";
      provider: "microsoft";
      email: string;
      displayName?: string;
      refreshToken: string;
      color?: string;
    }
) & {
  /** Client-generated ids (offline-first replay): the mailbox and its default identity keep
   *  the ids the device already uses. A repeated create with the same id returns the mailbox. */
  id?: ID;
  identityId?: ID;
};

/**
 * Google and Microsoft: POST /api/v1/mailboxes/oauth/start {provider} → {authUrl}.
 * Open authUrl (same tab or popup). The provider redirects to
 * GET /api/v1/oauth/callback/{google|microsoft}, which creates the mailbox and redirects to
 * `${returnTo}?mailboxAdded=<id>` (or `?mailboxError=<message>`).
 * Requires an HTTPS public URL (or localhost) registered with the Google client.
 */
export interface OAuthStartRequest {
  provider: "gmail" | "microsoft";
  loginHint?: string;
  returnTo?: string; // path within the web app, default "/settings/mailboxes"
  mailboxId?: ID; // re-authenticate an existing mailbox
  /** With mailboxId: also ask for these extra permissions (the mailbox's other grants are kept). calendar: Google
   *  Calendar (calendar.events) / Outlook calendar (Calendars.ReadWrite). mailSettings: Gmail settings
   *  (gmail.settings.basic) / Outlook mailbox settings (MailboxSettings.ReadWrite). */
  grants?: Array<"calendar" | "mailSettings" | MailboxGrant>;
}
export interface OAuthStartResponse {
  authUrl: string;
}

/**
 * Microsoft fallback: device code flow (works without HTTPS, no redirect URI needed;
 * tenants with security defaults block it, so the redirect flow above comes first).
 * POST /api/v1/mailboxes/oauth/device/start → DeviceFlowStart; show userCode and
 * open verificationUri; poll GET /api/v1/mailboxes/oauth/device/{flowId} every `interval` s.
 */
export interface DeviceFlowStartRequest {
  provider: "microsoft";
  loginHint?: string;
  mailboxId?: ID; // re-authenticate
}
export interface DeviceFlowStart {
  flowId: ID;
  userCode: string;
  verificationUri: string;
  expiresAt: ISODate;
  interval: number; // seconds
}
export interface DeviceFlowStatus {
  status: "pending" | "complete" | "expired" | "error";
  mailbox?: Mailbox;
  message?: string;
}

/** GET /api/v1/mailboxes → {mailboxes: Mailbox[]} */
/** PATCH /api/v1/mailboxes/{id} → Mailbox */
export interface UpdateMailboxRequest {
  displayName?: string;
  color?: string;
  notify?: Mailbox["notify"];
  sound?: MailboxSound;
  sortOrder?: number;
  paused?: boolean;
}
/** PUT /api/v1/mailboxes/{id}/credentials → Mailbox (re-auth password mailboxes; verifies first) */
export interface UpdateCredentialsRequest {
  password?: string;
  token?: string;
  username?: string;
  imap?: ServerConfig;
  smtp?: ServerConfig;
}
/** POST /api/v1/mailboxes/{id}/resync → 204 (full re-sync, keeps local state) */
/**
 * POST /api/v1/mailboxes/check {mailboxId?: ID} → CheckMailResult.
 * "Check for new mail now" (pull to refresh): the engine that answers asks the
 * provider at once instead of at its next poll, for one mailbox or (without
 * mailboxId, or without a body) for all of the user's. It returns right away;
 * what the check finds arrives through the change feed. Served by the Hub and
 * by the device engine (which checks the providers itself).
 */
export interface CheckMailRequest {
  mailboxId?: ID;
}
export interface CheckMailResult {
  /** The mailboxes being checked (paused ones and ones waiting for new credentials are left out). */
  mailboxIds: ID[];
}
/** DELETE /api/v1/mailboxes/{id} → 204 (removes local data; nothing is deleted at the provider) */

// ──────────────────────────────────────── Identities, spaces, folders ──

export interface Identity {
  id: ID;
  mailboxId: ID;
  email: string;
  name: string;
  /** The signature for new mail (the one signatureNewId names; "" for none). Older clients read
   *  and write only this; writing it edits the new-mail signature. */
  signatureHtml: string;
  replyTo?: string;
  isDefault: boolean; // default identity for its mailbox
  sortOrder: number;
  /** All of this address's signatures (older Hubs: missing). */
  signatures?: Signature[];
  /** The signature for new mail and the one for replies and forwards ("" = none). */
  signatureNewId?: string;
  signatureReplyId?: string;
  /** The reply/forward signature's HTML (derived from signatureReplyId). */
  signatureReplyHtml?: string;
  /** Where the signature goes in replies and forwards: above (default) or below the quoted text. */
  signaturePlacement?: SignaturePlacement;
  /** Sending for someone else (capability "sharedMailboxes"): "sendAs" — the mail comes from
   *  `email` alone; "onBehalf" — From is `email` and Sender is the signed-in mailbox's own address
   *  ("Ana on behalf of Sales"). Absent = an ordinary address of your own. */
  delegation?: "sendAs" | "onBehalf";
  /** Default compose font: a key from COMPOSE_FONTS (docs/dev/COMPOSE-HTML.md §4); "" or absent
   *  = the app's default. The Hub wraps the user's text in it at send. */
  composeFont?: string;
  /** Default compose size in px (12, 18 or 24); 0 or absent = normal. */
  composeFontSize?: number;
}
export type SignaturePlacement = "above" | "below";
/** One named signature. ids are [a-z0-9_]{1,40} (client-generated, e.g. "sig_" + random; the Hub
 *  makes one when empty). At most 20 per identity; html is sanitised like signatureHtml. */
export interface Signature {
  id: string;
  name: string;
  html: string;
}
/**
 * One entry of a person's signature library (capability "signatureLibrary"). Addresses refer to
 * it with Identity.signatureNewId / signatureReplyId, so editing it changes it everywhere.
 *
 * GET /api/v1/signatures → {signatures}; POST (SignatureInput) → LibrarySignature;
 * PATCH /{id} → LibrarySignature; DELETE /{id} → 204 (the addresses that used it have none).
 * At most 100 per person; html is sanitised like signatureHtml, pictures are signature uploads.
 * Changes arrive as entity "signature", followed by "identity" for every address it changes.
 *
 * Identity.signatures stays the entries an address uses or used (what older apps list and edit:
 * writing one edits the library entry of that id or adds one; leaving one out only unassigns it).
 * Newer apps only write signatureNewId, signatureReplyId and signaturePlacement.
 */
export interface LibrarySignature extends Signature {
  sortOrder: number;
  updatedAt: ISODate;
}
export interface SignatureInput {
  /** Client-generated id (offline-first creates): [a-z0-9_]{1,40}. */
  id?: ID;
  name: string;
  html?: string;
  sortOrder?: number;
}
/** GET /api/v1/identities → {identities}; POST → Identity; PATCH /{id} → Identity; DELETE /{id} → 204.
 *  Every mailbox always has at least one identity (created automatically).
 *  PATCH with `signatures` replaces the whole list; signatureNewId/signatureReplyId must name one
 *  of them or be "". In replies the Hub prefill uses the reply signature and the placement; a
 *  reply with no reply signature gets an empty marker (`<span data-mc-signature="none">`). */
export type IdentityInput = Omit<Identity, "id" | "sortOrder" | "signatureReplyHtml"> & { sortOrder?: number; /** client-generated id (offline-first creates) */ id?: ID };
/** The signature HTML for new mail (replyMode undefined) or for a reply/forward. */
export function signatureFor(identity: Pick<Identity, "signatureHtml" | "signatureReplyHtml" | "signatures">, replyMode?: string | null): string {
  if (!replyMode) return identity.signatureHtml;
  // An older Hub without separate signatures: the one signature is used for replies too.
  return identity.signatures === undefined ? identity.signatureHtml : (identity.signatureReplyHtml ?? "");
}

export interface Space {
  id: ID;
  name: string;
  color: string;
  icon?: string; // emoji or icon name
  mailboxIds: ID[];
  sortOrder: number;
}
/** GET/POST/PATCH/DELETE /api/v1/spaces[/{id}] */
export type SpaceInput = Omit<Space, "id" | "sortOrder"> & { sortOrder?: number; /** client-generated id (offline-first creates) */ id?: ID };

export type FolderRole =
  | "inbox"
  | "sent"
  | "drafts"
  | "archive"
  | "trash"
  | "spam"
  | "all"
  | "important"
  | "starred"
  | "custom";

export interface Folder {
  id: ID;
  mailboxId: ID;
  name: string;
  path: string; // "Clients/Acme"
  parentId?: ID;
  role: FolderRole;
  selectable: boolean;
  unreadCount: number;
  totalCount: number;
  favorite: boolean;
  hidden: boolean;
  sortOrder: number;
  /** Optional hex colour chosen by the user ("" or absent = none). */
  color?: string;
  /** New mail that lands in this folder (by a rule or a server filter) notifies like inbox mail. */
  notify?: boolean;
}
/** GET /api/v1/folders → {folders} (all mailboxes) */
/** POST /api/v1/folders {mailboxId, name, parentId?} → Folder (created at the provider; 409 when the
 *  parent already has a folder with that name). Folders go at the top, under custom folders, or (not
 *  on Gmail) under the inbox. */
/** PATCH /api/v1/folders/{id} {favorite?, hidden?, sortOrder?, color?, notify?} → Folder (prefs, synced to every device) */
/** PUT /api/v1/folders/{id} {name?, parentId?: ID | null} → Folder. Renames and/or moves a custom folder
 *  with its subfolders (null = top level). IMAP folders get a NEW id (it follows the name): switch to the
 *  returned id. Prefs and rules follow. 400 for system folders, 409 for a name clash. */
/** DELETE /api/v1/folders/{id} → {deletedIds: ID[]}. Deletes a custom folder and its subfolders; the mail
 *  goes as Mailbox.folderDelete says. */
export interface UpdateFolderRequest {
  name?: string;
  parentId?: ID | null;
}
export interface DeleteFolderResult {
  deletedIds: ID[];
}
/** POST /api/v1/folders/{id}/export → FolderExport: a signed URL (relative to the Hub origin, valid
 *  10 minutes, no session needed) streaming application/mbox with the folder's messages. */
export interface FolderExport {
  url: string;
}

/** Importing mail into a folder. Upload is chunked (request bodies are capped at 100 MB):
 *  POST /api/v1/import {folderId, format} → ImportJob (201); 400 for a format the Hub can't read.
 *  mbox / pst: PUT /api/v1/import/{id}/data?offset=<bytes received so far> body = next chunk
 *    (≤ IMPORT_CHUNK_BYTES, application/octet-stream); 409 with the current `received` when the
 *    offset is wrong, so a retried chunk is safe.
 *  eml: POST /api/v1/import/{id}/files body = one whole .eml file (≤ IMPORT_EML_MAX_BYTES).
 *  POST /api/v1/import/{id}/finish → ImportJob ("running"; processing continues in the background)
 *  GET /api/v1/import/{id} → ImportJob; DELETE /api/v1/import/{id} cancels and deletes spooled data.
 *  Messages are stored through the provider, read unless the file marks them unread. */
export type ImportFormat = "mbox" | "eml" | "pst";
export interface ImportJob {
  id: ID;
  folderId: ID;
  format: ImportFormat;
  state: "uploading" | "running" | "done" | "failed" | "cancelled";
  /** Bytes received. */
  received: number;
  imported: number;
  failed: number;
  /** Messages found, once known. */
  total?: number;
  error?: string;
}
export const IMPORT_CHUNK_BYTES = 32 * 1024 * 1024;
export const IMPORT_EML_MAX_BYTES = 50 * 1024 * 1024;

export interface Tag {
  id: ID;
  name: string;
  color: string;
  sortOrder: number;
}
/** GET/POST/PATCH/DELETE /api/v1/tags[/{id}]. Tags map to Gmail labels / IMAP keywords / Outlook categories. */
export type TagInput = Omit<Tag, "id" | "sortOrder"> & { sortOrder?: number; /** client-generated id (offline-first creates) */ id?: ID };

// ──────────────────────────────────────────────── Threads & messages ──

export type InboxCategory = "people" | "notifications" | "newsletters";

/** Flag colours, Apple Mail's order and IMAP keywords ($MailFlagBit0–2 hold the number in binary):
 *  0 red, 1 orange, 2 yellow, 3 green, 4 blue, 5 purple, 6 gray. */
export type FlagColor = 0 | 1 | 2 | 3 | 4 | 5 | 6;
export const FLAG_COLORS = ["#ff3b30", "#ff9500", "#ffcc00", "#34c759", "#007aff", "#af52de", "#8e8e93"] as const;

/** Quick filters of a list (GET /threads filter=, comma separated; all must hold). */
export type QuickFilter = "unread" | "flagged" | "attachments" | "tome" | "vip";

export interface ThreadSummary {
  id: ID;
  subject: string;
  snippet: string;
  participants: Address[]; // distinct senders, oldest first, max 5
  lastFrom: Address;
  messageCount: number;
  unreadCount: number;
  lastMessageAt: ISODate;
  mailboxIds: ID[];
  folderIds: ID[];
  tagIds: ID[];
  flagged: boolean;
  hasAttachments: boolean;
  draftCount: number;
  inInbox: boolean;
  pinned: boolean;
  muted: boolean;
  /** "Notify me about replies": new mail in this conversation notifies even when the
   *  notification mode, the mailbox or the folder would stay silent (not while muted). */
  notifyReplies?: boolean;
  snoozedUntil?: ISODate;
  followUpAt?: ISODate;
  category: InboxCategory;
  isVip: boolean;
  screened: boolean; // true while held in the Screener
  // Position in every server-ordered list: the later of lastMessageAt and the
  // time a snooze or follow-up brought the thread back. Sort on it (newest
  // first, then id) to agree with the server; absent on older engines, where
  // lastMessageAt is the fallback.
  sortKey?: ISODate;
  // The newest message the user sent in the conversation (set while it has one
  // in Sent; absent on older Hubs). The Sent view orders by sentAt, shows
  // sentSnippet and opens at sentMessageId.
  sentAt?: ISODate;
  sentMessageId?: ID;
  sentSnippet?: string;
  /** Who that message went to (To, else Cc and Bcc; max 5): what the Sent view shows as the
   *  person. Absent on older Hubs. In message lists: the recipients of a message you sent. */
  sentTo?: Address[];
  /** Row colour in the mail list, set by a rule or by hand ("threadColor"). Independent of the flag; same palette. */
  color?: FlagColor;
  /** The highest `risk` of the conversation's messages. */
  risk?: RiskLevel;
  /** Flag colour (present while flagged, on servers with "listPower"). */
  flagColor?: FlagColor;
  /** Due date of the flag, if one was set. */
  flagDueAt?: ISODate;
  /** Bytes of all messages (of this message in message lists). */
  size?: number;
  /** Message lists (unit=message, conversations off): the message this row stands for. Rows are
   *  then keyed by messageId, `id` is still the conversation; counts are of this message only. */
  messageId?: ID;
}

export interface Attachment {
  id: ID;
  filename: string;
  contentType: string;
  size: number;
  /** True when `size` is an estimate: a large IMAP part that is not downloaded yet (fetched on
   *  first open). Absent = exact. */
  sizeEstimated?: boolean;
  inline: boolean;
  contentId?: string;
  /** True for message/rfc822 parts and .eml files: GET /api/v1/attachments/{id}/message opens it
   *  as an EmbeddedMessage. Absent on older Hubs. */
  message?: boolean;
}

export interface SecurityWarning {
  kind:
    | "display_name_spoof"
    | "lookalike_domain"
    | "link_mismatch"
    | "auth_failed"
    | "first_time_sender"
    /** The sender uses the name of one of your contacts, from an address that contact never used. */
    | "impersonation"
    | "reply_to_mismatch"
    /** The sender name or address uses a well-known company's name, but the address isn't that company's. */
    | "brand_impersonation"
    /** The sender's domain looks made up (random letters and digits). */
    | "suspicious_domain"
    /** A link leads to an address that imitates a well-known company or hides where it goes. */
    | "suspicious_link"
    /** A file is a program whose name pretends to be a document. */
    | "disguised_file";
  message: string;
}

/** How likely a received message is fake, from the Hub's own checks and, when switched on, AI
 *  (capability "scamCheck"). Absent = nothing found, or you marked it safe. That is no promise
 *  that a message is genuine, so apps never show a "safe" badge for it. */
export type RiskLevel = "suspicious" | "dangerous";

/** What an AI model thinks of a message. It only ever adds to the Hub's checks: "legit" never
 *  takes a warning away, since a message can be written to talk a model round. */
export interface AiCheck {
  verdict: "legit" | "suspicious" | "dangerous";
  /** 0 (genuine) to 100 (certainly fake). */
  score: number;
  /** One sentence, in the account's language. */
  reason: string;
  checkedAt: ISODate;
}

export interface CalendarInvite {
  method: "REQUEST" | "CANCEL" | "REPLY" | "PUBLISH";
  uid: string;
  summary: string;
  start: ISODate;
  end?: ISODate;
  allDay: boolean;
  location?: string;
  organizer?: Address;
  attendees: Array<Address & { status: "needs-action" | "accepted" | "tentative" | "declined" }>;
  myStatus?: "needs-action" | "accepted" | "tentative" | "declined";
  /** The invite is about one occurrence of a repeating event (its original start). */
  recurrenceId?: ISODate;
  /** The event repeats (the invite carries an RRULE). */
  recurring?: boolean;
  /** The RRULE value as sent ("FREQ=WEEKLY;BYDAY=MO"), for "Add to Calendar" (EventKit) and a short summary. */
  rrule?: string;
  /** Plain-text DESCRIPTION, for "Add to Calendar". */
  description?: string;
  /** IANA zone the organizer used for start/end (start/end are UTC instants either way). */
  timeZone?: string;
  /** A COUNTER (someone proposed a new time): the proposed start/end are `start`/`end`. */
  counter?: boolean;
}

/** GET /api/v1/messages/{id}/invite/conflicts → InviteConflicts. Free/busy of the mailbox's own calendar around the
 *  invite (Graph calendarView, Google Calendar events.list), the invite's own event left out. */
export interface InviteConflicts {
  /** connected: read from the provider calendar. not_connected: the mailbox can grant it ("Connect calendar").
   *  unsupported: no provider calendar for this mailbox (IMAP, JMAP): apps with a local calendar (EventKit) check it. */
  calendar: "connected" | "not_connected" | "unsupported";
  /** Events overlapping the invite's time (busy or tentative; free ones are left out). */
  conflicts: Array<{ start: ISODate; end: ISODate; allDay: boolean; summary?: string; status: "busy" | "tentative" | "oof" }>;
  /** The same day's other events (for a small agenda on the card), at most 10. */
  dayEvents: Array<{ start: ISODate; end: ISODate; allDay: boolean; summary?: string }>;
  /** Set when reading the calendar failed (calendar is then "connected" and the lists empty). */
  error?: string;
}

/** data of the invite.respond / invite.propose / invite.removeEvent commands. */
export interface InviteActionResult {
  /** invite.respond: the answer now recorded. */
  status?: "accepted" | "tentative" | "declined";
  /** A reply mail (iTIP REPLY / COUNTER) was sent to the organizer — by the Hub or by the provider calendar. */
  sent: boolean;
  /** What happened in the mailbox's own calendar. updated: the provider calendar has the answer (or the event was
   *  removed, for invite.removeEvent). not_connected: calendar access isn't granted ("Connect calendar"). not_found:
   *  the event isn't in the calendar (yet). unsupported: no provider calendar (IMAP/JMAP). failed: see calendarError. */
  calendar: "updated" | "not_connected" | "not_found" | "unsupported" | "failed";
  calendarError?: string;
}

// GET /api/v1/messages/{id}/invite.ics → text/calendar: the invite's calendar object as sent ("Add to Calendar" on
// the web and Windows hands it to the system's calendar app).

export interface Message {
  id: ID;
  threadId: ID;
  mailboxId: ID;
  folderIds: ID[];
  from: Address;
  to: Address[];
  cc: Address[];
  bcc: Address[];
  replyTo: Address[];
  subject: string;
  date: ISODate;
  snippet: string;
  seen: boolean;
  flagged: boolean;
  answered: boolean;
  isDraft: boolean;
  tagIds: ID[];
  attachments: Attachment[];
  size: number;
  messageIdHeader: string;
  inReplyTo?: string;
  references: string[];
  listUnsubscribe?: { url?: string; mailto?: string; oneClick: boolean };
  warnings: SecurityWarning[];
  /** Received mail, capability "scamCheck". */
  risk?: RiskLevel;
  /** The part of the sender's address that says who owns it ("evil.top" in
   *  "dhl.paket.evil.top"): emphasise it wherever the full address is shown. */
  senderDomain?: string;
  aiCheck?: AiCheck;
  /** You said this message is safe; `risk` stays absent. */
  markedSafe?: boolean;
  invite?: CalendarInvite;
  bodyState: "available" | "fetchable" | "unavailable";
  /** The sender's brand logo (BIMI), present only when this message passed DMARC for the From
   *  domain and the domain publishes a BIMI logo. `logo` is a signed Hub URL (works without a
   *  session, like proxied images) serving image/svg+xml; `verified` = a valid Verified Mark
   *  Certificate backs it (show a check mark). */
  brand?: { logo: string; verified: boolean };
  /** Emoji reactions to this message (capability "reactions"): reaction mails in the
   *  conversation (Gmail's email-reaction format, from any client) and, on Microsoft mailboxes,
   *  Outlook reactions. */
  reactions?: MessageReaction[];
  /** This message is itself a reaction to another one in the conversation: clients show it as
   *  a reaction on that message instead of as a message of its own. */
  isReaction?: boolean;
}

export interface MessageReaction {
  emoji: string;
  /** Who reacted, when known (Outlook gives only a count for others). */
  from: Address[];
  count: number;
  /** You reacted with this emoji. */
  mine: boolean;
}
/**
 * POST /api/v1/messages/{id}/react {emoji} → OutboxItem (capability "reactions").
 * Sends a reaction mail in Gmail's email-reaction format (a text/vnd.google.email-reaction+json
 * part between plain-text and HTML fallbacks, In-Reply-To the message) to the sender and the
 * other recipients, from the identity Smart From picks. It goes through the outbox with the undo
 * window like any send. 400 for mailing-list mail, mail from yourself, more than 20 recipients,
 * or anything but exactly one emoji. Gmail shows it as a reaction; other clients show a short mail.
 * Microsoft has no public API to add Outlook reactions, so Microsoft mailboxes use the same mail.
 */
export interface ReactRequest {
  emoji: string;
}

/** GET /api/v1/messages/{id}/body?remote=load|block → MessageBody (default per settings + sender allow list) */
export interface MessageBody {
  messageId: ID;
  /** Sanitized HTML (no scripts/forms/event handlers; remote images rewritten to the
   *  Hub proxy or removed; cid: images rewritten to attachment URLs). Render it in a
   *  sandboxed iframe (sandbox="allow-popups allow-popups-to-escape-sandbox", no allow-scripts). */
  html?: string;
  text?: string;
  remoteContent: "none" | "blocked" | "loaded";
  trackersBlocked: number;
  /** Text bodies: 0-based index of the first line (text split on "\n") of the trailing quoted
   *  history ("On … wrote:" / "Am … schrieb:" header included, or the first run of ">" lines).
   *  Absent when there is none or it would be everything. HTML bodies mark the quote with the
   *  attribute `data-quote` on exactly one element instead. Links carry `data-host` (the real
   *  host, punycode kept) and `data-mismatch` (the domain the link text shows, when it differs). */
  quoteLine?: number;
  /** The message is encrypted and can't be read here: say so instead of showing an empty
   *  message (its encrypted file, if any, is still listed and can be saved). */
  encrypted?: "smime" | "pgp";
  /** PGP or S/MIME signature check; absent when the message is not signed. */
  signature?: MessageSignature;
  /** Companies behind the blocked trackers ("Mailchimp", "HubSpot"), unique, in order found.
   *  Trackers recognised only by shape (1-px images) are counted but not named. */
  trackers?: string[];
  /** Links whose tracking parameters were removed (AccountSettings.stripLinkTracking). */
  linksCleaned?: number;
  /** The sender asked for a read receipt (Disposition-Notification-To; capability "readReceipts").
   *  Absent for mail you sent, mailing lists, Spam and Trash, and when AccountSettings.readReceipts
   *  is "never". "pending": not answered yet — show "Send receipt" / "Don't send". */
  readReceipt?: { to: string; state: "pending" | "sent" | "declined" };
}
/**
 * POST /api/v1/messages/{id}/read-receipt {send: boolean} → {state: "sent" | "declined"}.
 * send=true sends an RFC 8098 receipt (multipart/report, "displayed", manual-action/MDN-sent-manually)
 * from the identity that received the message; send=false only remembers the answer. Never automatic.
 */
export interface ReadReceiptRequest {
  send: boolean;
}

/** GET /api/v1/messages/{id}/body?format=text → MessageBody with only `text` (the text/plain
 *  part, else the HTML converted), remoteContent "none", trackersBlocked 0, quoteLine when found. */

/** Result of verifying a PGP or S/MIME signature.
 *  valid: verifies and the key/cert is trusted; invalid: content altered or malformed;
 *  untrusted: verifies, but the cert is untrusted/self-signed/expired or the signer ≠ From;
 *  unknownKey: PGP signature without a known public key. */
export interface MessageSignature {
  kind: "pgp" | "smime";
  status: "valid" | "invalid" | "untrusted" | "unknownKey";
  /** "Name <email>" or the email from the certificate / key UID. */
  signer?: string;
  email?: string;
  /** PGP fingerprint (hex, upper case) or the S/MIME certificate's SHA-256 fingerprint. */
  keyId?: string;
  /** English technical detail, e.g. "certificate expired 2025-03-01". */
  detail?: string;
}

/** GET /api/v1/attachments/{id}/message?remote=load|block → EmbeddedMessage: an attached message
 *  (message/rfc822 part or .eml file), parsed and sanitised like MessageBody. */
export interface EmbeddedMessage {
  subject: string;
  from: Address;
  to: Address[];
  cc: Address[];
  /** ISO 8601, "" if unknown. */
  date: string;
  html?: string;
  text?: string;
  quoteLine?: number;
  remoteContent: "none" | "blocked" | "loaded";
  trackersBlocked: number;
  signature?: MessageSignature;
  attachments: EmbeddedAttachment[];
}
export interface EmbeddedAttachment {
  /** Works with /api/v1/attachments/{id} and, when `message`, /api/v1/attachments/{id}/message. */
  id: string;
  filename: string;
  contentType: string;
  size: number;
  inline: boolean;
  message?: boolean;
  /** Signed, relative to the Hub origin, works without a session. */
  url: string;
}

/** GET /api/v1/messages/{id}/attachments.zip → application/zip with every non-inline attachment
 *  (TNEF expanded, duplicate names get " (2)"); 404 when the message has none. */

export interface ThreadDetail {
  thread: ThreadSummary;
  messages: Message[]; // oldest first, deduplicated across folders
  /**
   * The body of the newest message (not a draft), exactly as
   * GET /messages/{id}/body would return it without parameters. Present only
   * when it is already stored on the engine and small enough not to delay
   * this response; otherwise ask for the body as usual.
   */
  newestBody?: MessageBody;
}

/**
 * GET /api/v1/threads → ThreadPage.
 * Query params: view (ViewId, required), q (search query, view=search), space, mailbox,
 * split (InboxCategory or Split id; only for view=inbox), cursor, limit (default 50, max 200),
 * and with capability "listPower": sort (ListSort, default date), order (desc), filter
 * (QuickFilter list, comma separated) and unit (thread | message).
 * Ordering: pinned first (inbox only), then sortKey desc (or the chosen sort; ties by id).
 */
export type ViewId =
  | "inbox"
  | "starred"
  | "snoozed"
  | "sent"
  | "archive"
  | "all"
  | "spam"
  | "trash"
  | "followups"
  | "screener"
  | "search"
  | `folder:${string}`
  | `tag:${string}`
  /** A saved search (Split with placement "sidebar"): every conversation matching its query,
   *  newest first, trash and spam left out unless the query names them. Capability "savedSearches". */
  | `saved:${string}`;

export interface ThreadListQuery {
  view: ViewId;
  q?: string;
  space?: ID;
  /** One mailbox id, or several joined by commas where the server lists capability "mailboxSets". */
  mailbox?: string;
  split?: string;
  cursor?: string;
  limit?: number;
  sort?: ListSort;
  order?: ListOrder;
  /** Comma-separated QuickFilter values. */
  filter?: string;
  /** "message": one row per message (conversations off). */
  unit?: "thread" | "message";
}
export interface ThreadPage {
  threads: ThreadSummary[];
  nextCursor: string | null;
}

/** GET /api/v1/threads/{id} → ThreadDetail */
/** GET /api/v1/messages/{id} → Message */
/** GET /api/v1/messages/{id}/raw → message/rfc822 download */
/** GET /api/v1/messages/{id}/headers → MessageHeaders: where it came from (the topmost
 *  Authentication-Results, which the receiving provider adds; the hop into that provider) and
 *  every header line, decoded, in order. */
export interface MessageHeaders {
  origin: MessageOrigin;
  headers: HeaderLine[];
}
export interface MessageOrigin {
  /** The sending domain (envelope sender), e.g. "bounces.example.com". */
  mailedBy?: string;
  /** The domain whose DKIM signature verified. */
  signedBy?: string;
  /** pass, fail, softfail, neutral, none, …; absent when the receiving server said nothing. */
  spf?: string;
  dkim?: string;
  dmarc?: string;
  /** Whether it reached the receiving provider over TLS; absent when the headers don't say. */
  encrypted?: boolean;
  returnPath?: string;
  listId?: string;
  /** X-Mailer or User-Agent. */
  mailer?: string;
}
export interface HeaderLine {
  name: string;
  value: string;
}
/** GET /api/v1/attachments/{id}?download=1 → file (inline for images/PDF unless download=1).
 *  Links inside MessageBody.html carry ?exp=…&sig=… and work without a session.
 *  ?thumb=<px>: a thumbnail of a PNG, JPEG or GIF, longer side rounded up to 64, 128, 256, 512
 *  or 1024 (larger → 1024); the original for other types, images that already fit, or over
 *  25 MB / 16 megapixels. Non-numeric px → 400. Older servers ignore it (the original). */
/** GET /api/v1/proxy/image?url=…&sig=… → proxied remote image (signed URLs come from MessageBody.html; no session needed) */
/** GET /api/v1/proxy/remote?url=… → a remote image fetched by the Hub for a signed-in device engine
 *  (DeviceSettings.imagesThroughHub); the engine keeps signing its own URLs. */
/** GET /api/v1/proxy/bimi?url=bimi:<domain>&u=…&exp=…&sig=… → a sender domain's BIMI logo (image/svg+xml), signed like
 *  user-bound proxy URLs (Message.brand.logo); no session needed. */
/** GET /api/v1/proxy/site-icon?site=amazon.de → the site's icon for sender pictures, fetched by the Hub (the device never
 *  contacts a third party). 400 for anything but a company's registrable domain (never a public mail service). */

/** GET /api/v1/counts?space=&mailbox= → Counts */
export interface Counts {
  views: Partial<Record<"inbox" | "starred" | "snoozed" | "followups" | "screener" | "spam" | "drafts" | "scheduled", { total: number; unread: number }>>;
  /** InboxCategory or Split id. Inbox splits count inbox conversations; saved searches
   *  (placement "sidebar") count every matching conversation, like their view. */
  splits: Record<string, { total: number; unread: number }>;
  mailboxes: Record<ID, { inboxUnread: number }>;
  tags: Record<ID, { total: number; unread: number }>;
}

/**
 * Search query language (parsed by the Hub; also used by rules and splits):
 *   free text           words match subject, body, names, addresses, attachment names and
 *                       the text inside attachments (PDF, Word/Excel/PowerPoint, OpenDocument,
 *                       plain text) of messages the engine has downloaded
 *   "exact phrase"
 *   from: to: cc: subject: filename:   (from:alice  from:@acme.com)
 *   body:word body:"phrase"   only the message text (not subject, people or attachments)
 *   has:attachment has:invite has:link
 *   has:pdf has:document has:spreadsheet has:presentation has:image   (attachment types)
 *   is:unread is:read is:starred is:pinned is:muted is:vip is:snoozed
 *   in:inbox|sent|archive|trash|spam|drafts|all   in:"Folder name"
 *   mailbox:me@example.com   space:Work   tag:Clients   category:newsletters
 *   before:2026-01-31 after:2026-01-01 older_than:7d newer_than:2w (d,w,m,y)
 *   larger:5M smaller:100K   list:news.example.com
 *   -term (negation), OR between terms, parentheses
 */
export interface SearchSuggestion {
  kind: "contact" | "folder" | "tag" | "operator";
  label: string;
  insert: string;
}
/** GET /api/v1/search/suggest?q= → {suggestions: SearchSuggestion[]} */

/**
 * GET /api/v1/search/top?q=&space=&mailbox=&limit=3 → {threads: ThreadSummary[]}
 * (capability "searchTop"). The best matches by full-text relevance (subject weighs most,
 * then people, body and attachments), at most `limit` (default 3, max 10). Empty when q has
 * no free text (operators alone have no relevance). Clients show them as "Top results" above
 * the newest-first list from GET /threads?view=search, and leave them out of that list or
 * not, as they like.
 */
export interface TopResults {
  threads: ThreadSummary[];
}

/**
 * POST /api/v1/search/server ServerSearchRequest → ServerSearchResult (capability
 * "searchServer"). Asks each mailbox's provider (IMAP SEARCH, Gmail q, Graph $search, JMAP
 * Email/query) for the free text and the from:/to:/subject:/before:/after: terms of q, like
 * Apple Mail's "Search on server", for mail whose text the engine has not downloaded (older
 * than the body window, still syncing, or not synced at all). Matches the engine did not know
 * are stored, so they open like any other conversation. Takes seconds; clients offer it as a
 * button under the results ("Search on server") rather than running it on every keystroke.
 */
export interface ServerSearchRequest {
  q: string;
  space?: ID;
  /** One id, or several joined by commas. */
  mailbox?: string;
  /** Most conversations to return (default 50, max 200). */
  limit?: number;
}
export interface ServerSearchResult {
  /** Newest first. Includes matches that were already stored. */
  threads: ThreadSummary[];
  mailboxes: Array<{
    mailboxId: ID;
    /** searched: the provider answered; unsupported: it can't search (or q has nothing it
     *  understands); failed: it answered with an error (`error` says which). */
    status: "searched" | "unsupported" | "failed";
    /** Matches the provider reported for this mailbox. */
    matches?: number;
    error?: string;
  }>;
}

/**
 * GET /api/v1/attachments?kind=&from=&q=&space=&mailbox=&cursor=&limit= → AttachmentPage
 * (capability "attachmentList"). Every file attached to the user's mail, newest message first,
 * inline pictures (signatures, logos) and trash and spam left out. Only messages whose content
 * the engine has downloaded list their files. kind: AttachmentKind (default all); from: part
 * of the sender's address or name; q: part of the file name; limit default 50, max 200.
 * Open and save with GET /attachments/{id}. To forward one, clients download it, POST it to
 * /uploads and open a new draft with that upload (subject "Fwd: <filename>").
 */
export type AttachmentKind =
  | "all"
  | "image"
  | "pdf"
  | "document"
  | "spreadsheet"
  | "presentation"
  | "archive"
  | "audio"
  | "video"
  | "other";
export interface AttachmentListItem extends Attachment {
  kind: Exclude<AttachmentKind, "all">;
  messageId: ID;
  threadId: ID;
  mailboxId: ID;
  from: Address;
  subject: string;
  date: ISODate;
}
export interface AttachmentPage {
  attachments: AttachmentListItem[];
  nextCursor: string | null;
}

// ─────────────────────────────────────────────────────────── Commands ──

/**
 * POST /api/v1/commands {commands: Command[]} → CommandBatchResult.
 * The Hub applies each command to its own state immediately (emitting change-log
 * entries), then performs the provider operation in the background. If the provider
 * permanently rejects it, the Hub reverts and emits the corrected state.
 * `id` is client-generated (UUID) and makes retries idempotent.
 * Clients implement undo of a command that moves mail with "command.restore" (capability
 * "commandRestore"), else by sending the inverse command.
 */
export type Command =
  | { id: string; type: "thread.markRead"; threadIds: ID[]; read: boolean }
  /** color / dueAt (capability "listPower"): set with flagged=true; absent = unchanged, dueAt null clears. */
  | { id: string; type: "thread.flag"; threadIds: ID[]; flagged: boolean; color?: FlagColor; dueAt?: ISODate | null }
  /** Row colour in the mail list (capability "threadColor"); null takes it off. */
  | { id: string; type: "thread.color"; threadIds: ID[]; color: FlagColor | null }
  /** "This is safe" on a message marked as risky (capability "scamCheck"): takes `risk` off the
   *  conversation's messages; safe: false brings it back (Undo). */
  | { id: string; type: "thread.markSafe"; threadIds: ID[]; safe: boolean }
  | { id: string; type: "thread.archive"; threadIds: ID[] }
  /** view: the list the command came from ("trash", "spam"). Without it, messages of a conversation
   *  that are in Trash or Spam stay there as long as something else moves. */
  | { id: string; type: "thread.moveToInbox"; threadIds: ID[]; view?: string }
  | { id: string; type: "thread.trash"; threadIds: ID[] }
  | { id: string; type: "thread.spam"; threadIds: ID[]; spam: boolean }
  | { id: string; type: "thread.delete"; threadIds: ID[] } // permanent; only what is in trash/spam
  /** Takes back the command with that id (kept 30 days): each message it moved, or marked read, is put
   *  back as it was, unless it has been moved since. data: {restored: number}. */
  | { id: string; type: "command.restore"; commandId: string }
  /** A folder of another mailbox: each message is copied there and the original goes to its trash (async). */
  | { id: string; type: "thread.move"; threadIds: ID[]; folderId: ID; view?: string }
  | { id: string; type: "thread.tag"; threadIds: ID[]; tagId: ID; add: boolean }
  | { id: string; type: "thread.snooze"; threadIds: ID[]; until: ISODate | null }
  | { id: string; type: "thread.pin"; threadIds: ID[]; pinned: boolean }
  | { id: string; type: "thread.mute"; threadIds: ID[]; muted: boolean }
  | { id: string; type: "thread.notifyReplies"; threadIds: ID[]; notifyReplies: boolean }
  /** Moves the threads to spam and reports them: Microsoft 365 / Outlook.com mailboxes through
   *  Graph reportMessage (phishing); elsewhere the newest message is also forwarded as an
   *  attachment to AccountSettings.phishingReportAddress when set. data: {reported: number, forwarded: number} */
  | { id: string; type: "thread.reportPhishing"; threadIds: ID[] }
  | { id: string; type: "thread.followUp"; threadIds: ID[]; at: ISODate | null }
  | { id: string; type: "thread.unsubscribe"; threadId: ID } // data: UnsubscribeResult
  | { id: string; type: "message.markRead"; messageIds: ID[]; read: boolean }
  | { id: string; type: "message.flag"; messageIds: ID[]; flagged: boolean }
  | { id: string; type: "message.trash"; messageIds: ID[] }
  | { id: string; type: "message.archive"; messageIds: ID[] }
  | { id: string; type: "message.moveToInbox"; messageIds: ID[] }
  | { id: string; type: "message.move"; messageIds: ID[]; folderId: ID }
  | { id: string; type: "message.spam"; messageIds: ID[]; spam: boolean }
  /** Permanently deletes everything in Trash or Spam (of one mailbox, or of all). data: {count}. */
  | { id: string; type: "view.empty"; view: "trash" | "spam"; mailbox?: ID }
  | { id: string; type: "folder.markAllRead"; folderId: ID }
  /** Every unread message of a list as GET /threads shows it (not search). Capability "viewMarkAllRead". */
  | { id: string; type: "view.markAllRead"; view: string; split?: string; space?: ID; mailbox?: string }
  | { id: string; type: "sender.vip"; email: string; vip: boolean }
  | { id: string; type: "sender.block"; email: string; blocked: boolean } // future mail → spam
  | { id: string; type: "sender.allowImages"; email: string; allow: boolean }
  | { id: string; type: "sender.screen"; email: string; decision: "allow" | "block" }
  /** data: InviteActionResult. comment: a note to the organizer. sendResponse false: record the answer (and update
   *  the calendar) without telling the organizer. */
  | { id: string; type: "invite.respond"; messageId: ID; response: "accepted" | "tentative" | "declined"; comment?: string; sendResponse?: boolean }
  /** Propose a new time (Graph proposedNewTime; otherwise an iTIP COUNTER mail). Answers "tentative" unless
   *  `response` says otherwise. data: InviteActionResult. */
  | { id: string; type: "invite.propose"; messageId: ID; start: ISODate; end: ISODate; comment?: string; response?: "tentative" | "declined" }
  /** A cancelled invite (METHOD:CANCEL): remove the event from the mailbox's provider calendar. data: InviteActionResult. */
  | { id: string; type: "invite.removeEvent"; messageId: ID };

export type CommandType = Command["type"];

export interface CommandResult {
  id: string;
  ok: boolean;
  error?: { code: ErrorCode; message: string };
  data?: unknown;
}
export interface CommandBatch {
  commands: Command[];
}
export interface CommandBatchResult {
  results: CommandResult[];
  /**
   * The change-feed position after the batch: once a client's sync cursor has
   * reached it, every change these commands caused has been applied locally.
   * Absent on older engines.
   */
  cursor?: number;
}

// ───────────────────────────────────────────────── Compose & sending ──

export interface Upload {
  id: ID;
  filename: string;
  contentType: string;
  size: number;
  contentId?: string; // set for inline images referenced as cid: in html
  /** Signature pictures only: the size to show it at (CSS pixels; the bitmap may be up to 2×). */
  width?: number;
  height?: number;
}
/** POST /api/v1/uploads (multipart/form-data, field "file", optional field "inline=1") → Upload */
/** POST /api/v1/uploads with field "signature=picture|handwriting" → a signature picture: PNG,
 *  GIF or JPEG, re-encoded without metadata and scaled down; "handwriting" also gets a transparent
 *  background, trimmed margins and a thin white edge (readable on dark backgrounds). It is kept
 *  (never collected) and signatures refer to it as <img src="/api/v1/uploads/{id}" width height>;
 *  sending turns that into a cid: part. */
export type SignaturePictureKind = "picture" | "handwriting";
/** The path a signature refers to a signature picture by. */
export const signaturePicturePath = (uploadId: ID): string => `/api/v1/uploads/${uploadId}`;
/** GET /api/v1/uploads/{id} → the file (owner only) */

export interface DraftInput {
  /** Client-generated id for POST /drafts (offline-first; a repeated create with the same id
   *  returns the existing draft). */
  id?: ID;
  identityId: ID | null;
  to: Address[];
  cc: Address[];
  bcc: Address[];
  subject: string;
  html: string;
  text?: string; // derived from html when absent
  /** Plain-text draft (COMPOSE-HTML.md §7): `text` is the body, `html` is "", and the Hub sends
   *  text/plain only (format=flowed). */
  plainText?: boolean;
  attachmentIds: ID[]; // Upload ids
  replyMode?: "reply" | "replyAll" | "forward";
  inReplyToMessageId?: ID;
  forwardOfMessageId?: ID;
  includeOriginalAttachments?: boolean; // forward: attach the original's files
  /** Reply headers captured from the original by the engine that created the reply, so the
   *  Hub can build the reply without having the original (direct mode). */
  inReplyToHeader?: string;
  referencesHeader?: string[];
  /** Ask the recipients for a read receipt (Disposition-Notification-To: the sender; capability
   *  "readReceipts"). Older servers ignore it. */
  requestReadReceipt?: boolean;
  /** S/MIME sign this message. Omitted: the certificate of the From address decides
   *  (`signByDefault`, and not expired). `true` without a usable certificate fails the send. */
  sign?: boolean;
}

export interface Draft extends Omit<DraftInput, "attachmentIds"> {
  id: ID;
  threadId?: ID;
  attachments: Upload[];
  createdAt: ISODate;
  updatedAt: ISODate;
  lastDeviceId?: ID;
}

/** A signing certificate the person added (docs/dev/SMIME.md). The Hub keeps the key.
 *  GET /api/v1/smime → {certificates}; POST AddSmimeCertificateRequest → {certificate} (400 with a
 *  message to show as is); PATCH /smime/{id} {signByDefault} → {certificate}; DELETE → {}. */
export interface SmimeCertificate {
  id: ID;
  emails: string[];
  name: string;
  issuer: string;
  notBefore: ISODate;
  notAfter: ISODate;
  expired: boolean;
  signByDefault: boolean;
  fingerprint: string;
}

/** A .p12 / .pfx file (base64) and its password. A new certificate for an address replaces the old one. */
export interface AddSmimeCertificateRequest {
  data: string;
  password: string;
}

/** POST /api/v1/compose/prefill → DraftInput (recipients, quoted body, subject prefix and the
 *  identity chosen by Smart From). Clients create a Draft from it. */
export interface ComposePrefillRequest {
  mode: "reply" | "replyAll" | "forward";
  messageId: ID;
  /** Answer a plain-text draft: `text` holds the attribution line, the `> ` quoted original and
   *  the `-- ` signature; `html` is "". */
  plainText?: boolean;
}
/** POST /api/v1/compose/identity {to: Address[], mailboxId?} → {identityId | null} — Smart From suggestion for new mail; null without sent history (or a mailboxId) */

/** GET /api/v1/drafts → {drafts}; POST /api/v1/drafts DraftInput → Draft */
/** PUT /api/v1/drafts/{id} DraftInput & {baseUpdatedAt?} → Draft; 409 conflict with details {draft} if edited elsewhere */
export type UpdateDraftRequest = DraftInput & { baseUpdatedAt?: ISODate };
/** DELETE /api/v1/drafts/{id} → 204 */

/** POST /api/v1/drafts/{id}/send → OutboxItem. Sending happens at max(now + undo window, sendAt). */
export interface SendRequest {
  sendAt?: ISODate; // schedule ("send later")
  undoSeconds?: number; // default AccountSettings.undoSendSeconds
  followUpAt?: ISODate; // remind me if nobody replies by then
  /** Saved first, exactly like PUT /drafts/{id} (its `baseUpdatedAt` included), then sent: one
   *  request for save and send. 409 conflict with details {draft} and nothing sent when the
   *  stored draft is newer. Only where the server lists capability "sendWithDraft". */
  draft?: UpdateDraftRequest;
  /** Without `draft`: the version this client last saved. A newer stored draft answers 409
   *  conflict with details {draft}, and nothing is sent. Older servers ignore it. */
  baseUpdatedAt?: ISODate;
  /** Send and archive (capability "sendAndArchive"): once the message has gone out (after the undo
   *  window, or at the send-later time), the Hub archives the conversation it replies to or
   *  forwards. Canceling the send cancels the archive. Ignored for new mail. */
  archive?: boolean;
}

export interface OutboxItem {
  /** Who will send it: the Hub, or a device engine (offline-first, DIRECT-MODE.md §11.2). */
  owner?: "hub" | "device";
  id: ID;
  draftId: ID;
  identityId: ID;
  subject: string;
  to: Address[];
  status: "scheduled" | "sending" | "sent" | "failed" | "canceled";
  sendAt: ISODate;
  isUndoWindow: boolean; // true while still inside the undo window (not a user-scheduled send)
  error?: string;
  sentMessageId?: ID;
  createdAt: ISODate;
  /** The conversation is archived once this is sent (SendRequest.archive). */
  archive?: boolean;
  /**
   * Only with status "failed": the provider never confirmed the send, so the message may have been
   * delivered. Ask before sending it again. A "scheduled" item with `error` was tried and waits for
   * its next try at `sendAt`.
   */
  maybeSent?: boolean;
}

/**
 * POST /api/v1/cloud-links (multipart/form-data: "mailboxId", and "file" or "uploadId") → CloudLink
 * (capability "cloudLinks"). Puts the file in the mailbox account's own cloud storage (Microsoft:
 * OneDrive folder "Postern attachments"; Google: Drive, app-created files only) and makes a
 * view-only link anyone with it can open (Microsoft accounts whose admin forbids anonymous links
 * get an organization-only link: `scope` says which). Needs Mailbox.grants.granted "cloudFiles":
 * 403 forbidden otherwise. Files up to 2 GB ("file" streams through the Hub; nothing is kept).
 * The composer then removes the attachment and puts a link in the message.
 */
export interface CloudLink {
  url: string;
  filename: string;
  size: number;
  provider: "onedrive" | "googledrive";
  scope: "anyone" | "organization";
}
/** GET /api/v1/outbox → {items: OutboxItem[]} (scheduled + failed + sent in the last 24 h) */
/** POST /api/v1/outbox/{id}/cancel → Draft (back to drafts) */
/** POST /api/v1/outbox/{id}/send-now → OutboxItem */

// ────────────────────────────────────────────────────── Subscriptions ──

/**
 * Data of a successful "thread.unsubscribe". The engine tries, in this order:
 * - oneclick: it posted the RFC 8058 request.
 * - url: nothing was sent; the client opens `url` (https), the sender's page, where the user finishes.
 * - mailto_sent: it sent the unsubscribe email (to `to`) from the mailbox the list mail arrived at.
 */
export interface UnsubscribeResult {
  method: "oneclick" | "url" | "mailto_sent";
  url?: string;
  to?: string;
}

/**
 * GET /api/v1/subscriptions?days=30 → { subscriptions: Subscription[]; days: number }
 * Every mailing list and newsletter in the index (List-Id or List-Unsubscribe, mail of the last year,
 * not sent by the user, not in Trash or Spam), most mail in the last `days` first. Actions use ordinary
 * commands: thread.unsubscribe on `threadId`, thread.archive on `inboxThreadIds`, sender.block on `email`.
 */
export interface Subscription {
  /** "list:<List-Id>" or "from:<address>" for senders without a List-Id. */
  id: string;
  name: string;
  email: string;
  listId?: string;
  mailboxIds: ID[];
  /** Messages in the last `days` days. */
  recentCount: number;
  lastDate: ISODate;
  /** The newest conversation with unsubscribe information; absent when the list offers none. */
  threadId?: ID;
  /** What the list offers, in the order the engine uses: one-click, then a page, then an address. */
  unsubscribe?: "oneclick" | "url" | "mailto";
  /** Conversations from it still in the Inbox (at most 500). */
  inboxThreadIds: ID[];
  blocked: boolean;
  /** When this engine unsubscribed (one-click or email); absent otherwise. */
  unsubscribedAt?: ISODate;
}

// ─────────────────────────────────────────────────────────── Contacts ──

export interface Contact {
  id: ID;
  name?: string;
  emails: string[];
  vip: boolean;
  blocked: boolean;
  allowImages: boolean;
  screening: "allowed" | "blocked" | "pending" | "none";
  lastContactedAt?: ISODate;
  messageCount: number;
  sentCount: number; // messages you sent to them
  /** From provider address books (capability "providerContacts"; read-only here, edited at the
   *  provider). `sources` lists where the person is known: "mail" (collected from mail),
   *  "google", "microsoft", "carddav". Absent fields = not known. */
  sources?: Array<"mail" | "google" | "microsoft" | "carddav">;
  phones?: Array<{ label?: string; number: string }>;
  company?: string;
  jobTitle?: string;
  /** Postal addresses, one line each ("Hauptstr. 1, 10115 Berlin"). */
  addresses?: Array<{ label?: string; text: string }>;
  birthday?: string; // "1990-04-02" or "--04-02"
  /** The provider's page for the contact, when it has one (Google Contacts). */
  webUrl?: string;
}
/** GET /api/v1/contacts?q=&limit=20 → {contacts} (ranked for autocomplete; provider contacts
 *  rank like people you wrote to, and their names win over names seen in mail) */
/** GET /api/v1/contacts/{id} → PersonCard */
/** GET /api/v1/contacts/lookup?email= → PersonCard (404 when nobody has that address; capability
 *  "providerContacts"). Clients open the person card from an address with it. */
export interface PersonCard {
  contact: Contact;
  /** Up to 10 conversations with them, newest first. */
  recentThreads: ThreadSummary[];
  /** Up to 12 files they sent or you sent them, newest first (absent on older Hubs). */
  recentFiles?: Array<{ attachment: Attachment; messageId: ID; threadId: ID; date: ISODate; fromMe: boolean }>;
}
/** POST /api/v1/mailboxes/{id}/contacts/sync → 204: read the address book again now. */
/** PATCH /api/v1/contacts/{id} {name?, vip?, blocked?, allowImages?} → Contact */

// ───────────────────────────────────────── Rules, splits, templates ──

export interface RuleActions {
  archive?: boolean;
  markRead?: boolean;
  flag?: boolean;
  trash?: boolean;
  spam?: boolean;
  addTagIds?: ID[];
  moveToFolderId?: ID;
  category?: InboxCategory;
  notify?: "always" | "never"; // absent = default notification logic
  color?: FlagColor; // tint the conversation in the mail list ("threadColor")
}
// MailManager rules (docs/dev/RULES-PLAN.md, docs/dev/rules/PHASE-A.md). A rule matches a message when
// its `query` (if not empty) matches AND its `conditions` match (`match`: all | any; an empty list
// matches) AND none of its `exceptions` matches. Text comparisons ignore case; `regex` is RE2 syntax
// (Go), case-insensitive, validated when the rule is saved.

export type RuleAddressPart = "from" | "to" | "cc" | "reply_to" | "any_recipient"; // any_recipient = to + cc
export type RuleAddressOp = "contains" | "not_contains" | "equals" | "domain" | "regex"; // domain also matches subdomains
export type RuleTextPart = "subject" | "body" | "attachment_name"; // body / attachment_name need the message body
export type RuleTextOp = "contains" | "not_contains" | "equals" | "starts_with" | "ends_with" | "regex";
export type RuleHeaderOp = "exists" | "not_exists" | "contains" | "equals" | "regex";

/** One condition (max 20 conditions and 20 exceptions per rule; values 1–500 characters). */
export type RuleCondition =
  | { kind: "address"; part: RuleAddressPart; op: RuleAddressOp; value: string }
  | { kind: "text"; part: RuleTextPart; op: RuleTextOp; value: string }
  /** `value` is required except for exists / not_exists. Headers other than List-*, Auto-Submitted, Precedence,
   *  X-Auto-Response-Suppress, Authentication-Results and the address/subject/id headers need the message body. */
  | { kind: "header"; name: string; op: RuleHeaderOp; value?: string }
  | { kind: "has_attachments"; value: boolean }
  | { kind: "size"; op: "gt" | "lt"; kb: number } // 1 – 1 000 000
  /** Local weekday (0 = Sunday … 6 = Saturday) and time window "HH:MM"–"HH:MM" (both inclusive) in the
   *  RuleSettings time zone; `to` earlier than `from` wraps over midnight. The weekday is the message's own. */
  | { kind: "received_time"; days: number[]; from: string; to: string }
  | { kind: "is_reply"; value: boolean } // In-Reply-To or a Re:/AW:/SV:/Antw:/WG: subject
  | { kind: "is_automated"; value: boolean } // Auto-Submitted ≠ no, List-Id, List-Unsubscribe, Precedence bulk/list/junk
  /** Received more (older) or less (newer) than `count` `unit`s ago. count 1–1000. "older" never matches mail as it
   *  arrives, so it is refused on newMail and send rules: use it on periodic or manual rules. */
  | { kind: "age"; op: "older" | "newer"; count: number; unit: "hours" | "days" | "weeks" | "months" }
  /** Received on or after `from` and/or on or before `to` ("YYYY-MM-DD", inclusive, RuleSettings time zone). At
   *  least one of them. */
  | { kind: "date_range"; from?: string; to?: string };
export type RuleConditionKind = RuleCondition["kind"];

/**
 * A MailManager action (max 10 per rule), run in list order after the rule matched, with the terminal one last.
 * Terminal steps (the message leaves its folder): redirect, capture, delete. A rule has at most one terminal action,
 * counting the legacy location actions (archive / trash / spam / moveToFolderId) as one.
 * Hub-only steps (sending, removing for good, calling out) are never executed by a device engine: redirect, forward,
 * reply, capture, copy, delete {permanent}, webhook, notifyMessage. A step whose phase is not built yet is recorded as
 * skipped "Not available yet" (simulated in test mode).
 */
export type RuleStep =
  /** Resend the message unchanged, then remove it from the mailbox. 1–5 recipients. subjectPrefix default
   *  "[REDIR]" ("" = unchanged). from: "mailbox" (default: plainly a mail from the mailbox, replies come back to it) or
   *  "original" (From unchanged, the mailbox in Resent-From; providers like Gmail may still send it from the
   *  mailbox). Sending. Phase C. */
  | { type: "redirect"; to: string[]; subjectPrefix?: string; from?: "mailbox" | "original" }
  /** Forward inline (or as a message/rfc822 attachment). keepSentCopy default true. Sending. Phase C. */
  | { type: "forward"; to: string[]; comment?: string; asAttachment?: boolean; keepSentCopy?: boolean }
  /** Automatic reply (plain text, 1–10 000 characters) to the Reply-To or From address, with In-Reply-To,
   *  References and `Auto-Submitted: auto-replied`. Never to automated mail, mailing lists, no-reply addresses or
   *  mail sent by a rule of this Hub; at most once per sender per mailbox in 24 hours. keepSentCopy default true.
   *  Sending: limits, breaker and the Queue apply. */
  | { type: "reply"; text: string; keepSentCopy?: boolean }
  /** Keep an encrypted copy on the Hub ("Captured") and remove the message from the mailbox. Phase B. */
  | { type: "capture" }
  /** Copy into another folder of the same mailbox. Phase B. */
  | { type: "copy"; folderId: ID }
  /** Move to Trash (available now) or delete for good with a restorable custody copy (permanent, phase B). */
  | { type: "delete"; permanent?: boolean }
  | { type: "markUnread" }
  | { type: "unflag" }
  /** POST a RuleWebhookPayload as JSON (no message body). http(s) only; internal addresses are refused unless the
   *  Hub admin allows LAN targets (POSTERN_RULES_ALLOW_LAN). Retried 1 m, 5 m, 30 m, 2 h, 6 h; a 4xx other than
   *  408/429 fails at once. At least once: de-duplicate on `deliveryId` (also the X-Postern-Delivery header). */
  | { type: "webhook"; url: string }
  /** A notification on the user's devices with this text as its title (default: the sender), in addition to the
   *  usual new-mail notification; alertChannels also sends it to the enabled alert channels (ntfy/Discord/Gotify). */
  | { type: "notifyMessage"; message?: string; alertChannels?: boolean };
export type RuleStepType = RuleStep["type"];
/** Steps that send mail: a new rule containing one starts in test mode. */
export const RULE_SENDING_STEPS: readonly RuleStepType[] = ["redirect", "forward", "reply"];
export const RULE_TERMINAL_STEPS: readonly RuleStepType[] = ["redirect", "capture", "delete"];
export const RULE_DEFAULT_REDIRECT_PREFIX = "[REDIR]";

/** What a webhook step POSTs (Content-Type application/json; headers X-Postern-Event: rule.matched and
 *  X-Postern-Delivery: deliveryId). */
export interface RuleWebhookPayload {
  event: "rule.matched";
  deliveryId: string; // stable per rule, message and step: the same value on a retry
  ruleId: ID;
  rule: string; // rule name
  mailboxId: ID;
  mailbox: string; // mailbox address
  sender: string;
  senderName?: string;
  subject: string;
  messageIdHeader?: string;
  receivedAt?: ISODate;
}

/** live: actions are carried out. test: every action is only recorded in the activity log as "simulated". */
export type RuleMode = "live" | "test";

/** When a rule runs. newMail (default): on each message as it arrives. periodic: every `intervalMinutes` over the
 *  mail already there (`folderIds`, default each mailbox's Inbox) — like "apply to mail I already have", so steps
 *  that send, call out or remove for good don't run. manual: only when the user runs it — a Quick Step (`quickStep`)
 *  or "Run on folder". send: on the user's own mail after sending (its copy in Sent; From is the user). */
export type RuleTrigger = "newMail" | "periodic" | "manual" | "send";
/** Icons a Quick Step can show; each app maps them to its own symbol set. */
export const QUICK_STEP_ICONS = [
  "bolt", "archive", "folder", "tag", "flag", "read", "unread", "trash", "forward", "reply", "check", "star", "person", "clock",
] as const;
export type QuickStepIcon = (typeof QUICK_STEP_ICONS)[number];
/** A manual rule shown as a Quick Step: in every app's reading toolbar (`toolbar`), Quick Steps menu and command
 *  palette. `shortcut` n (1–9, unique per user): Ctrl+Shift+n on Windows and the web outside a Mac, ⌃⌘n on Mac,
 *  iPad keyboards and the web on a Mac. */
export interface QuickStepOptions {
  toolbar: boolean;
  shortcut?: number;
  icon?: QuickStepIcon;
}

export interface Rule {
  id: ID;
  name: string;
  enabled: boolean;
  query: string; // search query language; "" when the rule uses conditions only
  mailboxIds: ID[]; // empty = every mailbox
  conditions: RuleCondition[];
  exceptions: RuleCondition[];
  match: "all" | "any";
  /** New rules default to "live", or "test" when they contain a sending step; a PATCH that adds the first
   *  sending step (without `mode`) switches the rule to "test". */
  mode: RuleMode;
  actions: RuleActions; // legacy actions (merged across matching rules, one location change: trash > spam > move > archive)
  steps: RuleStep[];
  stopProcessing: boolean; // honoured by live rules only (a test-mode rule never stops later rules)
  /** Absent on older Hubs = "newMail". */
  trigger?: RuleTrigger;
  /** periodic: minutes between runs, 15–10080 (default 60). */
  intervalMinutes?: number;
  /** periodic: the folders it looks in (empty = each mailbox's Inbox). */
  folderIds?: ID[];
  /** periodic: when it last ran. */
  lastRunAt?: ISODate;
  /** manual: show it as a Quick Step. Manual rules need no query or condition. New manual rules start "live" even
   *  with a sending step (the user starts them by hand). */
  quickStep?: QuickStepOptions;
  sortOrder: number;
  matchCount: number;
  lastMatchedAt?: ISODate;
  createdAt: ISODate;
  updatedAt?: ISODate;
}
/** GET/POST/PATCH/DELETE /api/v1/rules[/{id}] — rules run on the Hub for every new message.
 *  A rule needs a name, a query or at least one condition, and at least one action or step.
 *  Validation errors are 400 invalid_request with a message prefixed by the field path ("conditions.0.value: …"). */
export type RuleInput = Omit<Rule, "id" | "matchCount" | "lastMatchedAt" | "createdAt" | "updatedAt" | "sortOrder" | "conditions" | "exceptions" | "match" | "mode" | "steps"> &
  Partial<Pick<Rule, "conditions" | "exceptions" | "match" | "mode" | "steps">> & { sortOrder?: number; id?: ID };

/** POST /api/v1/rules/test RuleTestRequest → RuleTestResult. Nothing is changed or logged. */
export type RuleTestRequest = Pick<RuleInput, "query" | "mailboxIds"> &
  Partial<Pick<RuleInput, "conditions" | "exceptions" | "match" | "mode" | "actions" | "steps" | "stopProcessing">>;
export interface RuleTestResult {
  /** Query-only rules: the number of matching conversations (and a sample). With conditions: matches among `messages`. */
  count: number;
  sample: ThreadSummary[];
  /** The newest 50 received messages in scope (newest first), each evaluated with the full rule. */
  messages: RuleTestMessage[];
  scanned: number;
}
export interface RuleTestMessage {
  messageId: ID;
  threadId: ID;
  mailboxId: ID;
  subject: string;
  from: Address;
  date: ISODate;
  matched: boolean;
  /** The rule needs the message body, which could not be loaded in time. */
  undecided?: boolean;
  /** What would run (matched messages only). */
  actions: RuleTestAction[];
}
export interface RuleTestAction {
  action: RuleActivityAction;
  summary: string;
  outcome: "simulated" | "skipped"; // skipped: e.g. "Not available yet"
  detail?: string;
}
/** POST /api/v1/rules/{id}/apply → {matched, simulated?} (legacy actions on existing mail; steps are not applied to
 *  old mail; a rule in test mode only counts and returns simulated: true) */

/** POST /api/v1/rules/{id}/run RuleRunRequest → RuleRunResult. Exactly one of:
 *  - threadIds / messageIds: a Quick Step on the selection. The query and conditions are not checked; legacy actions
 *    run on the conversations, every step runs (sending ones too, once per conversation on its newest message not
 *    from the user), with activity and undo as usual. Any trigger may be run this way.
 *  - folderId: "Run on folder" (includeSubfolders: also its subfolders): the rule is matched against the mail in the
 *    folder (newest 10 000) like "apply to mail I already have", steps included except those that send, call out or
 *    remove for good (listed in notRun).
 *  A rule in test mode only simulates (simulated: true). */
export interface RuleRunRequest {
  threadIds?: ID[];
  messageIds?: ID[];
  folderId?: ID;
  includeSubfolders?: boolean;
}
export interface RuleRunResult {
  /** Conversations the rule ran on. */
  matched: number;
  simulated?: boolean;
  /** Actions and step types that did not run (folder runs), in rule order. */
  notRun?: string[];
}

// ── import from other mail apps ("Switching to Postern") ──

export type RuleImportFormat = "gmail" | "sieve" | "thunderbird" | "thunderbird-prefs";
/** POST /api/v1/rules/import RuleImportRequest → RuleImportResult. One file per call; `format` is detected when
 *  absent (Gmail mailFilters.xml, a Sieve script, Thunderbird msgFilterRules.dat or prefs.js — the last one carries
 *  signatures only). dryRun: nothing is saved (the preview). Imported rules start enabled in "test" mode, so the
 *  user sees in Rule activity what they would do before switching them to live. Folder and label names are
 *  matched to the mailbox's folders (case-insensitive, "/" or "." as separator); a missing one is created on import
 *  (not on dryRun). */
export interface RuleImportRequest {
  format?: RuleImportFormat;
  content: string; // the file's text (UTF-8), at most 2 MB
  filename?: string; // helps detection
  /** The mailbox the rules (and folders) belong to; required for Sieve/Thunderbird with folder actions. */
  mailboxId?: ID;
  dryRun?: boolean;
  /** Also set found signatures on the matching identities (by address; only identities without a signature). */
  signatures?: boolean;
}
export interface RuleImportResult {
  format: RuleImportFormat;
  /** dryRun: the rules that would be created (as RuleInput); otherwise the created Rules. */
  rules: RuleInput[];
  created: number;
  /** Filters that could not be expressed (with the reason, user-facing). */
  skipped: Array<{ name: string; reason: string }>;
  /** Parts of filters that were left out (rule still imported). */
  warnings: Array<{ name: string; message: string }>;
  /** Signatures found (Thunderbird prefs.js), and whether they were applied. */
  signatures: Array<{ email: string; name?: string; html: string; applied: boolean }>;
}

// ── provider-side filters and out-of-office ──

/** GET /api/v1/mailboxes/{id}/server-filters → ServerFilterList (read-only: the mailbox's own server rules, which
 *  run before Postern sees the mail). */
export interface ServerFilterList {
  /** gmail: Gmail filters. graph: Outlook inbox rules. jmap / sieve: Sieve scripts (Fastmail, ManageSieve).
   *  none: this mailbox has no readable server filters. */
  source: "gmail" | "graph" | "jmap" | "sieve" | "none";
  filters: Array<{ id: string; name: string; summary: string; enabled: boolean }>;
  /** Where to change them (provider web settings). */
  manageUrl?: string;
  /** The provider wants an extra permission ("mailSettings" grant). */
  needsPermission?: boolean;
  error?: string;
}

/** GET /api/v1/mailboxes/{id}/out-of-office → OutOfOffice; PUT OutOfOfficeInput → OutOfOffice.
 *  Runs at the provider where it can (Gmail vacation responder, Outlook automatic replies, JMAP VacationResponse,
 *  Sieve vacation over ManageSieve) and on the Hub otherwise (plain IMAP: the Hub answers new Inbox mail in the date
 *  range, at most once per sender every 4 days, never to automated mail or lists). */
export interface OutOfOffice {
  enabled: boolean;
  /** Optional range; outside it nothing is sent. Absent start = from now; absent end = until turned off. */
  start?: ISODate;
  end?: ISODate;
  subject: string;
  /** Plain text. */
  message: string;
  /** Outlook: a different text for senders outside the organisation (absent = the same). */
  externalMessage?: string;
  /** Gmail: only answer people in the user's contacts. Outlook: only inside the organisation. */
  contactsOnly?: boolean;
  /** Where it runs. */
  via: "gmail" | "graph" | "jmap" | "sieve" | "hub";
  /** Answering right now (enabled and inside the range). */
  active: boolean;
  /** The provider refused for a missing permission: offer the "mailSettings" grant. Nothing was changed. */
  needsPermission?: boolean;
  /** The provider settings were changed outside Postern since; this is what the provider has now. */
  error?: string;
}
export type OutOfOfficeInput = Pick<OutOfOffice, "enabled" | "start" | "end" | "subject" | "message" | "externalMessage" | "contactsOnly">;

// ── activity log (RULES-PLAN §3.2) ──

/** Legacy action names and step types. "match": the rule could not be evaluated (detail says why). */
export type RuleActivityAction =
  | "archive" | "markRead" | "flag" | "trash" | "spam" | "addTag" | "move" | "category" | "notify" | "color" | "match"
  | RuleStepType;
export type RuleActivityOutcome = "done" | "simulated" | "skipped" | "failed";
/** POST /api/v1/rules/{id}/apply: the rule's mailbox actions and local steps ran on existing matching mail. */
export interface RuleApplyResult {
  /** Conversations the rule matched. */
  matched: number;
  /** The rule is in Test: nothing was changed. */
  simulated?: boolean;
  /** Actions and step types that run only on new mail (sending, web addresses, notifications, delete for good,
   *  capture, inbox tab), in rule order. */
  notRun?: string[];
  /** Nothing of the rule runs on existing mail: nothing was matched or changed. */
  nothingToApply?: boolean;
}
/** One action of a matched rule on one message. */
export interface RuleActivity {
  id: ID; // "rac_…", sortable by time
  ruleId?: ID;
  ruleName: string;
  mode: RuleMode;
  /** newMail: the rule ran as the mail arrived; existingMail: "Save and apply to mail I already have";
   *  aged: the mail grew old enough for an age in the rule's query (older_than:30d); periodic / manual (Quick Step,
   *  Run on folder) / send: the rule's trigger. */
  trigger: "newMail" | "existingMail" | "aged" | "periodic" | "manual" | "send";
  mailboxId: ID;
  messageId?: ID;
  threadId?: ID;
  messageIdHeader?: string;
  subject: string;
  from: string; // sender address
  action: RuleActivityAction;
  summary: string; // "Move to Trash", "Redirect to a@b.de", …
  outcome: RuleActivityOutcome;
  detail?: string; // reason (skipped), error (failed), ids
  /** POST …/undo will reverse it (done, reversible, not undone yet): move, archive, trash, spam, read/unread,
   *  flag/unflag, tags, delete to Trash; later capture and delete with a custody copy. */
  undoable: boolean;
  undoneAt?: ISODate;
  createdAt: ISODate;
}
/** GET /api/v1/rules/activity?ruleId=&mailboxId=&messageId=&outcome=done,failed&cursor=&limit=50 (max 200)
 *  → RuleActivityPage, newest first. Kept for RuleSettings.activityRetentionDays. */
export interface RuleActivityPage {
  items: RuleActivity[];
  nextCursor?: string; // pass as cursor for the next (older) page
}
/** POST /api/v1/rules/activity/{id}/undo → RuleActivity (idempotent; 409 conflict when not reversible or the
 *  message is gone; 502 provider_error when the provider refused) */

// ── settings (RULES-PLAN §3.1, §3.5) ──

export interface RuleLimits {
  perRulePerDay: number; // sends per rule per day (default 100)
  perMailboxPerDay: number; // sends per mailbox per day (default 200)
  breakerPerMinute: number; // more sends than this in a minute pause the mailbox's rule sending (default 20)
  breakerPauseMinutes: number; // for this long (default 15)
}
/** GET /api/v1/rules/settings → RuleSettings; PUT (partial) → RuleSettings. Limits are enforced from phase C. */
export interface RuleSettings {
  timeZone: string; // IANA zone for received_time; "" = the Hub's (device engines use their own zone)
  limits: RuleLimits;
  custodyRetentionDays: number; // redirect sources and permanent deletes (default 30); captures are kept until deleted
  activityRetentionDays: number; // default 90
}

// ── custody: captured mail (RULES-PLAN §3.3, phase B; endpoints return 501 not_implemented until then) ──

export type RuleCustodyKind = "redirect_source" | "capture" | "deleted" | "outgoing";
export interface RuleCustodyItem {
  id: ID; // "cus_…"
  kind: RuleCustodyKind;
  mailboxId: ID;
  ruleId?: ID;
  ruleName?: string;
  messageIdHeader?: string;
  subject: string;
  from: Address;
  receivedAt?: ISODate;
  size: number;
  originalFolderId?: ID;
  createdAt: ISODate;
  expiresAt?: ISODate; // absent = kept until deleted (captures)
  restoredAt?: ISODate;
}
export interface RuleCustodyDetail extends RuleCustodyItem {
  to: Address[];
  cc: Address[];
  text: string; // plain text body
  html?: string; // sanitized, remote content blocked
  attachments: { filename: string; contentType: string; size: number }[];
}
/** GET /api/v1/rules/captured?kind=&mailboxId=&cursor=&limit= → {items: RuleCustodyItem[], nextCursor?}
 *  GET /api/v1/rules/captured/{id} → RuleCustodyDetail
 *  GET /api/v1/rules/captured/{id}/eml → the original message (message/rfc822 download)
 *  POST /api/v1/rules/captured/{id}/restore → RuleCustodyItem (appended to its folder with original flags and date)
 *  DELETE /api/v1/rules/captured/{id} → 204 */

// ── outbound queue for rule mail (RULES-PLAN §3.4; redirect and forward since phase B, reply since phase C) ──

/** custody_saved → source_removed → queued → sent → done; every stage persisted and resumed after a restart. */
export type RuleOutboundStage = "pending" | "custody_saved" | "source_removed" | "queued" | "sent" | "done";
/** waiting: retries left (next attempt at nextAttemptAt); paused: a limit or the breaker holds it;
 *  needs_attention: out of retries or the mailbox needs sign-in — Retry / Change recipient / Restore / Download. */
export type RuleOutboundStatus = "waiting" | "sending" | "paused" | "needs_attention" | "sent" | "restored";
export interface RuleOutboundItem {
  id: ID; // "rob_…"
  /** Sending jobs are always listed; capture, delete (permanent delete) and
   *  copy jobs only while they wait for the user (needs_attention). */
  kind: "redirect" | "forward" | "reply" | "capture" | "delete" | "copy";
  mailboxId: ID;
  ruleId?: ID;
  ruleName?: string;
  stage: RuleOutboundStage;
  status: RuleOutboundStatus;
  to: string[];
  subject: string;
  attempts: number;
  nextAttemptAt?: ISODate;
  /** unconfirmed: a send was interrupted and the provider's Sent folder
   *  could not show whether it went out; Retry sends it again. */
  errorClass?: "temporary" | "auth" | "rejected" | "limit" | "breaker" | "unconfirmed";
  error?: string;
  custodyId?: ID;
  bounce?: { at: ISODate; reason: string };
  createdAt: ISODate;
  updatedAt: ISODate;
}
/** GET /api/v1/rules/queue?status=&cursor=&limit= → RuleOutboundList
 *  POST /api/v1/rules/queue/{id}/retry → RuleOutboundItem
 *  POST /api/v1/rules/queue/{id}/recipients {to: string[]} → RuleOutboundItem (redirect, forward)
 *  POST /api/v1/rules/queue/{id}/restore → RuleOutboundItem (cancels the job; puts the message back into the mailbox)
 *  GET /api/v1/rules/queue/{id}/eml → the message as it would be sent (download) */
export interface RuleOutboundList {
  items: RuleOutboundItem[];
  nextCursor?: string;
  /** Items waiting for the user (needs_attention): the sidebar count. */
  attention: number;
}

// ── alerts (RULES-PLAN §3.7, phase C) ──

export type AlertChannelKind = "ntfy" | "discord" | "gotify";
/** Secrets (tokens, webhook URLs) are write-only: GET returns `configured: true` instead. */
export interface AlertChannels {
  ntfy: { enabled: boolean; server: string; topic: string; tokenConfigured: boolean };
  discord: { enabled: boolean; webhookConfigured: boolean };
  gotify: { enabled: boolean; server: string; tokenConfigured: boolean };
}
/** PUT /api/v1/alerts/channels AlertChannelsInput → AlertChannels (absent secrets keep their value, "" clears) */
export interface AlertChannelsInput {
  ntfy?: { enabled?: boolean; server?: string; topic?: string; token?: string };
  discord?: { enabled?: boolean; webhookUrl?: string };
  gotify?: { enabled?: boolean; server?: string; token?: string };
}
/** POST /api/v1/alerts/channels/test {channel: AlertChannelKind} → AlertTestResult */
export interface AlertTestResult {
  ok: boolean;
  error?: string;
}
/** rule_failed: a rule action failed for good (e.g. a webhook out of retries). */
export type AlertKind = "sending_paused" | "queue_needs_attention" | "mailbox_needs_signin" | "rule_failed";
/** GET /api/v1/alerts → {alerts: Alert[]} (open first, then dismissed; newest first; at most 200);
 *  POST /api/v1/alerts/{id}/dismiss → 204. One open alert per condition: raising it again while it is open adds
 *  " (N times)" to its message instead of a new alert. A new alert also goes to the enabled channels and, once, to
 *  the user's devices. Dismissed alerts are kept for 30 days. */
export interface Alert {
  id: ID;
  kind: AlertKind;
  message: string;
  mailboxId?: ID;
  ruleId?: ID;
  outboundId?: ID;
  createdAt: ISODate;
  dismissedAt?: ISODate;
}

export interface Split {
  id: ID; // built-ins use their category name: "people" | "notifications" | "newsletters"
  name: string;
  builtin: boolean;
  query?: string; // custom splits only
  enabled: boolean;
  sortOrder: number;
  /** "sidebar": a saved search (smart folder) shown in the sidebar's Saved searches section,
   *  never as an inbox tab; its view is "saved:<id>" and Counts.splits[id] counts all matching
   *  mail. Absent or "inbox": an inbox split. Capability "savedSearches"; built-ins are always
   *  inbox splits. Can be changed with PATCH (promote a split to the sidebar and back). */
  placement?: "inbox" | "sidebar";
}
/** GET /api/v1/splits → {splits}; POST/PATCH/DELETE for custom splits; PATCH works on built-ins (enabled, name, sortOrder) */
export type SplitInput = {
  name: string;
  query: string;
  enabled?: boolean;
  sortOrder?: number;
  id?: ID;
  placement?: "inbox" | "sidebar";
};

export interface Template {
  id: ID;
  name: string;
  shortcut?: string; // typed as ";shortcut" in the composer
  subject?: string;
  /** May contain placeholders, filled in by the client on insert (see TEMPLATE_PLACEHOLDERS). */
  html: string;
  sortOrder: number;
  /** Files that come with the template (capability "templateAttachments"). */
  attachments?: Upload[];
}
/** GET/POST/PATCH/DELETE /api/v1/templates[/{id}] */
export type TemplateInput = Omit<Template, "id" | "sortOrder" | "attachments"> & {
  sortOrder?: number;
  /** client-generated id (offline-first creates) */ id?: ID;
  /** Upload ids (POST /uploads) of the template's files; absent on PATCH = unchanged. */
  attachmentIds?: ID[];
};
/** POST /api/v1/templates/{id}/use → {attachments: Upload[]}: fresh copies of the template's
 *  files for a draft (add their ids to the draft's attachmentIds). */

/**
 * Template placeholders, filled in on the device when a template is inserted (also in its
 * subject). Written in braces; case, spaces, "_" and "-" don't matter ({First name} =
 * {first_name} = {firstname}); German names work too. A placeholder whose value is unknown (no
 * recipient yet) stays as written, so the person sees what to fill in. {cursor} is removed and
 * the caret goes there. Values come from the first To recipient (name from the address book when
 * known, else the display name, else the address's local part when it looks like
 * "first.last"), the sending identity, and the device's clock and language.
 * Shared test vectors: packages/protocol/testdata/template-placeholders.json.
 */
export const TEMPLATE_PLACEHOLDERS = {
  firstName: ["first name", "vorname"],
  lastName: ["last name", "nachname"],
  name: ["name", "full name", "vollständiger name"],
  email: ["email", "e-mail", "e-mail-adresse"],
  myName: ["my name", "mein name"],
  myFirstName: ["my first name", "mein vorname"],
  myEmail: ["my email", "meine e-mail", "meine email"],
  date: ["date", "datum"], // en "December 19, 2026", de "19. Dezember 2026"
  weekday: ["weekday", "day", "wochentag", "tag"], // "Saturday" / "Samstag"
  time: ["time", "uhrzeit", "zeit"], // en "2:05 PM", de "14:05"
  cursor: ["cursor"],
} as const;

/**
 * GET /api/v1/nudges → {nudges: Nudge[]} (capability "nudges"; empty when AccountSettings.nudges
 * is off). Conversations where your message is the newest one, sent 3 to 14 days ago to people
 * (not lists, no-reply addresses or yourself), with no follow-up reminder set, not muted, archived
 * nowhere special (not in Trash/Spam), and not dismissed. Newest first, at most 20.
 * POST /api/v1/nudges/{threadId}/dismiss → 204 (hidden until someone writes again).
 */
export interface Nudge {
  thread: ThreadSummary;
  sentAt: ISODate;
  to: Address[];
}

/**
 * POST /api/v1/threads/{id}/cleanup {dryRun?: boolean} → {messageIds: ID[]} (capability
 * "threadCleanup"). Conversation clean up: moves to Trash every message whose whole text is
 * quoted in a later message of the conversation (read, not starred, not a draft, and each of its
 * files is also attached to that later message). The newest message always stays. dryRun only
 * lists them. Clients confirm with the count first ("Move 3 messages to Trash?").
 */
export interface ThreadCleanupRequest {
  dryRun?: boolean;
}

// ──────────────────────────────────────────────────────────────── AI ──

/** Optional, bring-your-own-key AI assist (capability "ai").
 *  PUT /api/v1/ai/config {provider, apiKey?, model?, baseUrl?} → AiConfig (key stored encrypted)
 *  GET /api/v1/ai/config → AiConfig
 *  POST /api/v1/ai/summarize {threadId, content?} → {summary: string}
 *  POST /api/v1/ai/draft {threadId, instructions?, content?} → {html: string}
 *  POST /api/v1/ai/check {messageId, content?} → AiCheck ("Check with AI", capability
 *  "aiScreening"): also stored on the message for all devices
 *  `content` (thread text) is sent by device engines in direct mode; the Hub then doesn't
 *  need the thread itself. */
/** POST /api/v1/ai/translate → AiTranslation: the translated plain text of one message, quoted
 *  history left out. Same error as the other AI routes when no provider is configured. */
export interface AiTranslateRequest {
  messageId: ID;
  /** BCP-47, e.g. "de", "en". */
  target: string;
}
export interface AiTranslation {
  text: string;
  sourceLanguage?: string;
}

export interface AiConfig {
  provider: "anthropic" | "openai-compatible";
  model: string;
  baseUrl?: string;
  hasKey: boolean;
}

// ───────────────────────────────────────────────────────────── Admin ──

/** GET /api/v1/admin/status → AdminStatus */
export interface AdminStatus {
  version: string;
  uptimeSeconds: number;
  dataDir: string;
  dbSizeBytes: number;
  blobSizeBytes: number;
  freeDiskBytes: number;
  users: number;
  publicUrl: string | null;
  tls: boolean;
  relay: { configured: boolean; ok: boolean };
  lastBackupAt?: ISODate;
  warnings: string[]; // e.g. "No public HTTPS URL: passkeys and Google sign-in are unavailable"
}
/** GET /api/v1/admin/users → {users: AdminUser[]}; PATCH /api/v1/admin/users/{id} {role?, disabled?}; DELETE → 204 */
export interface AdminUser extends User {
  disabled: boolean;
  mailboxCount: number;
  lastSeenAt?: ISODate;
}
/** POST /api/v1/admin/users/{id}/reset-password {startOver?} → {temporaryPassword}; 409 start_over_needed for a user with an encryption password */
/** GET /api/v1/admin/invites → {invites}; POST {email?, role} → Invite; DELETE /{id} → 204 */
export interface Invite {
  id: ID;
  code: string;
  url: string; // https://hub/invite/CODE
  email?: string;
  role: Role;
  expiresAt: ISODate;
  createdAt: ISODate;
  usedAt?: ISODate;
}
/** PATCH /api/v1/admin/settings {hubName?, registration?} → HubInfo */

/** How this Hub was installed, which decides how it is updated (docs/dev/UPDATES.md). */
export type HubUpdateMethod =
  | "systemd" // deploy/install.sh with the self-update units: the Hub updates itself
  | "docker" // Docker Compose with the updater service: the Hub updates itself
  | "windows" // deploy/install.ps1, the Windows service: the Hub updates itself
  | "docker-manual" // Docker without the updater
  | "package" // .deb / .rpm
  | "desktop" // the Hub inside the desktop app
  | "manual"; // built from source, an install from before the rename, anything else

/**
 * GET /api/v1/admin/updates → HubUpdateStatus
 * PATCH /api/v1/admin/updates {auto?, channel?} → HubUpdateStatus
 * POST /api/v1/admin/updates/check → HubUpdateStatus (asks the feed now)
 * POST /api/v1/admin/updates/install → 202 HubUpdateStatus ("Update now"; 409 when it can't)
 */
export interface HubUpdateStatus {
  /** The running version. */
  current: string;
  channel: "stable" | "beta";
  /** "Update automatically" (on by default). */
  auto: boolean;
  method: HubUpdateMethod;
  /** The Hub can install updates itself ("Update now" is offered). */
  canInstall: boolean;
  /** How to update by hand, when the Hub can't (or for Docker, as a fallback). */
  howTo?: string;
  /** The newest version on the channel, once the feed was read. */
  latest?: { version: string; date?: string; notes?: string };
  /** latest is newer than current (and allowed on the channel). */
  available: boolean;
  checkedAt?: ISODate;
  checkError?: string;
  state: "idle" | "checking" | "downloading" | "waiting" | "installing" | "failed";
  /** While waiting: what the Hub waits for ("send", "provider write", "backup"). */
  busy?: string[];
  /** Why the last update failed. */
  error?: string;
  failedVersion?: string;
  /** When an automatic update of failedVersion is tried again. */
  retryAt?: ISODate;
  /** Why a Hub that could update itself can't right now (the Docker updater is missing, a pinned image tag). */
  problem?: string;
}

/** GET /api/v1/admin/providers → ProviderApps; PUT /api/v1/admin/providers/google|microsoft */
export interface ProviderApps {
  google: { clientId: string; hasSecret: boolean; redirectUri: string; source: "env" | "admin" | "none" };
  microsoft: { clientId: string; tenant: string; source: "env" | "admin" | "none" };
}
export interface GoogleAppInput {
  clientId: string;
  clientSecret: string;
}
export interface MicrosoftAppInput {
  clientId: string;
  tenant?: string;
}
/** GET /api/v1/admin/sync-health → {mailboxes: SyncHealth[]} */
export interface SyncHealth {
  mailbox: Mailbox;
  ownerEmail: string;
  messageCount: number;
  lastError?: string;
  lastErrorAt?: ISODate;
  lagSeconds?: number;
}

// ─────────────────────────────────────────── Direct mode (control plane) ──
// See docs/dev/DIRECT-MODE.md. Apps run their own mail engine and talk to providers
// directly; these Hub-owned entities keep them in agreement.

/** Per-message state keyed by the normalized Message-ID header (lowercase, no <>). A thread is
 *  pinned/muted/screened if ANY message is; snoozedUntil/followUpAt are the max over messages. */
export interface Mark {
  id: ID; // "mrk_" + base32(sha256(messageIdHeader))[:26]
  messageIdHeader: string;
  pinned: boolean;
  muted: boolean;
  screened: boolean;
  notifyReplies?: boolean;
  snoozedUntil?: ISODate;
  followUpAt?: ISODate;
  followUpSetAt?: ISODate;
  /** Flag colour chosen in Postern (providers without keywords keep it only here). */
  flagColor?: FlagColor;
  flagDueAt?: ISODate;
  /** Message.aiCheck and Message.markedSafe, shared between the Hub and devices. */
  aiCheck?: AiCheck;
  markedSafe?: boolean;
  /** ThreadSummary.color. */
  color?: FlagColor;
  /** Answer to the message's read-receipt request; syncs it across devices. */
  receiptState?: "sent" | "declined";
  /** The "no reply yet" suggestion for the conversation this message ends was dismissed. */
  nudgeDismissed?: boolean;
  updatedAt: ISODate;
}
/** POST /api/v1/marks {updates} → {marks}; GET /api/v1/marks → {marks}.
 *  Absent field = unchanged; null clears snoozedUntil / followUpAt. */
export interface MarkUpdate {
  messageIdHeaders: string[];
  pinned?: boolean;
  muted?: boolean;
  screened?: boolean;
  notifyReplies?: boolean;
  snoozedUntil?: ISODate | null;
  followUpAt?: ISODate | null;
  flagColor?: FlagColor | null;
  color?: FlagColor | null;
  flagDueAt?: ISODate | null;
  /** "" takes an answer back. The Hub sets it when a receipt request is answered. */
  receiptState?: "" | "sent" | "declined";
  nudgeDismissed?: boolean;
  /** null takes the AI check away. Set by the Hub. */
  aiCheck?: AiCheck | null;
  markedSafe?: boolean;
}

/** Per-sender decisions (contact statistics stay local to each engine). */
export interface Sender {
  id: ID; // "snd_" + base32(sha256(lowercase email))[:26]
  email: string;
  vip: boolean;
  blocked: boolean;
  allowImages: boolean;
  screening: "allowed" | "blocked" | "pending" | "none";
  /** You took mail of this address out of Spam: later mail from it is taken out too, when it
   *  verifiably comes from there. "Report spam" or blocking takes it back. */
  notSpam?: boolean;
  updatedAt: ISODate;
}
/** POST /api/v1/senders → Sender; GET /api/v1/senders → {senders} */
export interface SenderUpdate {
  email: string;
  vip?: boolean;
  blocked?: boolean;
  allowImages?: boolean;
  screening?: Sender["screening"];
  notSpam?: boolean;
}

/** Written by PATCH /api/v1/folders/{id}; GET /api/v1/folder-prefs → {folderPrefs}.
 *  Folder ids are deterministic across engines (see DIRECT-MODE.md §4). */
export interface FolderPref {
  id: ID;
  mailboxId: ID;
  favorite: boolean;
  hidden: boolean;
  sortOrder: number;
  color?: string;
  /** New mail that lands in this folder (by a rule or a server filter) notifies like inbox mail. */
  notify?: boolean;
}

/** GET /api/v1/vault/mailboxes (native/desktop device sessions only) → {mailboxes}.
 *  Every call is recorded as a "vault_access" security event. */
export interface VaultMailbox {
  mailboxId: ID;
  provider: ProviderKind;
  email: string;
  imap?: ServerConfig;
  smtp?: ServerConfig;
  username?: string;
  password?: string;
  jmapSessionUrl?: string;
  token?: string;
  oauth?: {
    tokenUrl: string;
    clientId: string;
    clientSecret?: string;
    refreshToken: string;
    scopes: string[];
    imapScopes?: string[];
  };
  /** Microsoft shared or delegated mailbox: the Graph user path to open (`/users/{graphUser}`)
   *  with the parent mailbox's sign-in above. Absent = `/me`. */
  graphUser?: string;
  updatedAt: ISODate;
}

/** PUT /api/v1/vault/mailboxes/{id} — a device uploads newer credentials (re-auth or a rotated
 *  OAuth refresh token). The Hub keeps the newest by obtainedAt and every device re-fetches. → 204 */
export interface VaultCredentialsUpdate {
  password?: string;
  token?: string;
  username?: string;
  imap?: ServerConfig;
  smtp?: ServerConfig;
  oauth?: { refreshToken: string };
  obtainedAt: ISODate;
}

/** POST /api/v1/outbox/adopt — a device hands a scheduled send to the Hub. Idempotent on
 *  messageIdHeader. → OutboxItem (owner "hub"). */
export interface OutboxAdoptRequest {
  draft: DraftInput & { id: ID };
  messageIdHeader: string;
  sendAt: ISODate;
  followUpAt?: ISODate;
  /** SendRequest.archive of the original send (capability "sendAndArchive"). */
  archive?: boolean;
}

/** GET /api/v1/threads/lookup?messageIdHeader=… → ThreadLookup (404 if not synced on this engine). */
export interface ThreadLookup {
  threadId: ID;
  messageId: ID;
}

// ────────────────────────────────────────────────────────────── Sync ──

/**
 * GET /api/v1/sync/bootstrap → Bootstrap. Read the cursor first, then call
 * /sync/changes with it. Thread lists are NOT included — query /threads.
 */
export interface Bootstrap {
  cursor: number;
  serverTime: ISODate;
  hub: HubInfo;
  user: User;
  device: Device;
  settings: Settings;
  mailboxes: Mailbox[];
  folders: Folder[];
  identities: Identity[];
  /** The signature library (older Hubs: missing). */
  signatures?: LibrarySignature[];
  spaces: Space[];
  tags: Tag[];
  rules: Rule[];
  splits: Split[];
  templates: Template[];
  drafts: Draft[];
  outbox: OutboxItem[];
  marks: Mark[];
  senders: Sender[];
  folderPrefs: FolderPref[];
}

/**
 * GET /api/v1/sync/changes?cursor=N&limit=1000 → ChangesPage.
 * 410 {code:"gone"} → cursor expired, re-bootstrap.
 * Changes are coalesced (one per entity+id, latest wins) and ordered by seq.
 */
export interface ChangesPage {
  cursor: number;
  changes: Change[];
  hasMore: boolean;
}

export type EntityName =
  | "user"
  | "device"
  | "settings" // id "account"; data AccountSettings
  | "deviceSettings" // id = device id; data DeviceSettings — apply only if id is yours
  | "mailbox"
  | "folder"
  | "identity"
  | "signature"
  | "space"
  | "tag"
  | "thread" // data ThreadSummary
  | "message" // data Message (live changes only, not historical backfill)
  | "rule"
  | "split"
  | "template"
  | "draft"
  | "outbox"
  | "contact"
  | "mark" // per-message state keyed by Message-ID (snooze, pin, mute, follow-up, screener)
  | "sender" // per-sender decisions (VIP, blocked, images, screening)
  | "folderPref" // favorite / hidden / order of a folder
  | "invalidate"; // id "threads" | "counts"; data {mailboxId?} — refetch thread lists / counts

export interface Change<E extends EntityName = EntityName> {
  seq: number;
  entity: E;
  op: "upsert" | "delete";
  id: ID;
  data?: unknown;
}

/** Map of entity name → payload type, for typed change handling. */
export interface EntityPayloads {
  user: User;
  device: Device;
  settings: AccountSettings;
  deviceSettings: DeviceSettings;
  mailbox: Mailbox;
  folder: Folder;
  identity: Identity;
  signature: LibrarySignature;
  space: Space;
  tag: Tag;
  thread: ThreadSummary;
  message: Message;
  rule: Rule;
  split: Split;
  template: Template;
  draft: Draft;
  outbox: OutboxItem;
  contact: Contact;
  mark: Mark;
  sender: Sender;
  folderPref: FolderPref;
  invalidate: { mailboxId?: ID };
}

// ───────────────────────────────────────────────────────── WebSocket ──

/**
 * GET /api/v1/ws — WebSocket. Browsers authenticate with the cookie. Native
 * clients send {type:"auth", token} as the first message.
 * The server sends "hello" once authenticated, then "changes" hints whenever the
 * change log advances (fetch /sync/changes), plus notifications and pairing requests.
 * Clients send "ping" every 30 s; the server answers "pong".
 */
export type ServerWsMessage =
  /** locked: zero-access, the user's data is locked on the Hub until a device unlocks it. */
  | { type: "hello"; cursor: number; serverTime: ISODate; deviceId: ID; locked?: boolean }
  | { type: "changes"; cursor: number }
  | { type: "notification"; notification: MailNotification }
  /** publicKey: the new device's key; an approving device that holds the account key seals it to this. */
  | { type: "pairing.request"; claimId: ID; deviceName: string; client: ClientKind; expiresAt: ISODate; code?: string; publicKey?: string }
  /** The sign-in requests still waiting for an answer: sent when one is answered on any device and
   *  after each "hello" (a device that slept missed that). Close the question for any other claim. */
  | { type: "pairing.open"; claimIds: ID[] }
  /** Device engine only (zero-access): it can't unlock the Hub by itself (no account key), or it just did. */
  | { type: "account.locked" }
  | { type: "account.unlocked" }
  | { type: "session.revoked" }
  | { type: "pong" }
  | { type: "engine.status"; hubOnline: boolean; pendingChanges: number; lastSyncAt?: ISODate } // engine mode only
  /** The Hub is about to restart into `version` (updating: true), or won't after all (false). */
  | { type: "hub.updating"; version: string; updating: boolean }
  | { type: "error"; code: ErrorCode; message: string };

export type ClientWsMessage = { type: "auth"; token: string } | { type: "ping" };

export interface MailNotification {
  id: ID;
  kind: "mail" | "followup" | "snooze" | "sendFailed" | "system";
  threadId?: ID;
  messageId?: ID;
  /** Message-ID header; resolve locally with GET /threads/lookup (IDs differ per engine). */
  messageIdHeader?: string;
  mailboxId?: ID;
  from?: Address;
  title: string;
  body: string;
  at: ISODate;
  /** The mailbox's sound (Mailbox.sound); absent = "default". Play nothing for "none". */
  sound?: MailboxSound;
  /** A summary of new mail that did not get its own notification (more than 10 at once):
   *  how many. threadId is then absent; open the inbox. */
  count?: number;
}

/** Web Push payload (encrypted to the browser) = {type:"notification", notification: MailNotification}.
 *  Relay push payload (APNs/FCM) = RelayPushPayload. */
export interface RelayPushPayload {
  /** "badge": only the app icon's number (iOS); nothing is shown. */
  type: "mail" | "wake" | "badge";
  title?: string; // only when notifyPreviewOnMobile is on
  body?: string;
  threadId?: ID;
  /** Message-ID header of the new mail so direct-mode apps can resolve it locally
   *  (GET /threads/lookup). Not sensitive on its own; included even without previews. */
  messageIdHeader?: string;
  badge?: number;
  /** Mailbox the mail arrived in (opaque id): Focus filters (iOS/macOS filterCriteria) and
   *  per-mailbox sounds. */
  mailboxId?: ID;
  /** Sound for the alert: a bundled file ("chime.wav"), "default", or "none" (silent: the device's
   *  Sound is off or the mailbox is silent). Absent (older Hubs) = default. */
  sound?: string;
  /** A summary push for mail that got no notification of its own: how many. */
  count?: number;
  /** The id of the message (this engine's); notification actions (archive, read, reply) use it. */
  messageId?: ID;
  /** Devices with a key: the preview (SealedPushPreview JSON) sealed to it; the readable fields then say only "New mail". */
  sealed?: string;
  /** "wake" pushes: "unlock" asks the app to unlock its user's data (zero-access). */
  reason?: "unlock";
}
/** Inside RelayPushPayload.sealed (opened with the device key, purpose "postern-push-v1"). */
export interface SealedPushPreview {
  title?: string;
  subtitle?: string;
  body?: string;
  senderEmail?: string;
  messageIdHeader?: string;
}

// ─────────────────────────────────────────────────── Desktop bridge ──

/** Exposed by the Electron preload as window.mailclientDesktop (absent in browsers). */
export interface DesktopBridge {
  version: string;
  platform: "darwin" | "win32" | "linux";
  /** `subtitle`: second line on macOS (for example the mailbox the mail arrived in); older builds ignore it. */
  notify(n: { id: string; title: string; body: string; threadId?: ID; silent?: boolean; subtitle?: string }): void;
  onNotificationClick(cb: (threadId: ID | undefined) => void): () => void;
  setBadge(count: number): void;
  onMailto(cb: (mailtoUrl: string) => void): () => void;
  /** Menu, tray and shortcut commands, and the ids of items sent with `setMenuCommands`. */
  onCommand(cb: (command: DesktopCommand | string) => void): () => void;
  openExternal(url: string): void;
  isDefaultMailApp(): Promise<boolean>;
  /** Resolves to "is Postern the default now". On Windows it resolves false and opens the system's Default apps page. */
  setDefaultMailApp(): Promise<boolean>;
  changeHub(): void; // return to the "connect to a Hub" screen
  getHubUrl(): Promise<string>;
  // ── Optional: newer desktop builds only. Feature-detect each one (`typeof bridge.x === "function"`). ──
  /** True while this window is the focused window of the whole system. Synchronous. */
  isFocused?(): boolean;
  /** Called with true/false whenever that changes. */
  onFocusChange?(cb: (focused: boolean) => void): () => void;
  /** "restarting" while Postern restarts behind the window after a problem. Synchronous. */
  getAppStatus?(): DesktopAppStatus;
  /** Subscribing also tells the shell that the page shows "restarting…" itself. */
  onAppStatus?(cb: (status: DesktopAppStatus) => void): () => void;
  /** The computer woke up or was unlocked: a good moment to reconnect. */
  onResume?(cb: () => void): () => void;
  /** The app's appearance, so the window frame and the shell's own screens match; remembered for the next launch. */
  setTheme?(theme: DesktopThemeChoice): void;
  /** Downloads a same-origin (or blob:) URL to a temporary folder and opens it; risky file types are shown in their folder instead. */
  openAttachment?(url: string, filename?: string): Promise<{ ok: boolean; error?: string }>;
  /** Opens the native "Desktop app options" window. */
  openDesktopOptions?(): void;
  /** Replaces the Message / Go / View items the web app contributes to the native menu (at most 40). */
  setMenuCommands?(commands: DesktopMenuCommand[]): void;
  /**
   * Zero-access, desktop app with a device engine: unlock with the encryption password. The
   * main process asks the engine, which unlocks the Hub, and keeps the account key.
   */
  unlockAccount?(password: string): Promise<{ ok: true } | { ok: false; code: string; message: string; status?: number }>;
  /** Zero-access: the account key sealed to another device's key (pairing approval); null without one. */
  sealAccountKeyFor?(publicKey: string): Promise<string | null>;
}
export type DesktopCommand =
  | "compose"
  | "search"
  | "settings"
  | "goInbox"
  | "toggleSidebar"
  | "commandPalette"
  | "nextThread"
  | "previousThread"
  | "reply"
  | "replyAll"
  | "forward";

/** Whether Postern (what serves the window) is working, restarting after a problem, or stopped. */
export type DesktopAppStatus = "ok" | "restarting" | "stopped";

export type DesktopThemeChoice = "system" | "light" | "dark";

/** A command of the web app offered in the desktop app's native menu (see DesktopBridge.setMenuCommands). */
export interface DesktopMenuCommand {
  /** Sent back through onCommand when the item is chosen. */
  id: string;
  label: string;
  /** Which menu it goes in. */
  menu: "message" | "go" | "view";
  /** Electron accelerator ("CmdOrCtrl+Shift+A"); invalid or taken ones are ignored. */
  accelerator?: string;
  enabled?: boolean;
  /** Draws a separator above the item. */
  separatorBefore?: boolean;
}

declare global {
  interface Window {
    mailclientDesktop?: DesktopBridge;
  }
}

// ──────────────────────────────────────────────────── Endpoint table ──

export type Owner = "platform" | "mail";
export interface EndpointSpec {
  method: "GET" | "POST" | "PUT" | "PATCH" | "DELETE";
  path: string;
  access: "public" | "authed" | "admin";
  owner: Owner;
}

/** Every route of the API (paths relative to the origin). Used by docs and contract tests. */
export const ENDPOINTS: readonly EndpointSpec[] = [
  // platform — hub, auth, account
  { method: "GET", path: "/api/v1/info", access: "public", owner: "platform" },
  { method: "POST", path: "/api/v1/setup", access: "public", owner: "platform" },
  { method: "POST", path: "/api/v1/auth/login", access: "public", owner: "platform" },
  { method: "POST", path: "/api/v1/auth/logout", access: "authed", owner: "platform" },
  { method: "GET", path: "/api/v1/auth/session", access: "authed", owner: "platform" },
  { method: "POST", path: "/api/v1/auth/passkeys/login/begin", access: "public", owner: "platform" },
  { method: "POST", path: "/api/v1/auth/passkeys/login/finish", access: "public", owner: "platform" },
  { method: "GET", path: "/api/v1/auth/oidc/start", access: "public", owner: "platform" },
  { method: "GET", path: "/api/v1/auth/oidc/callback", access: "public", owner: "platform" },
  { method: "POST", path: "/api/v1/auth/app-code", access: "authed", owner: "platform" },
  { method: "POST", path: "/api/v1/auth/app-code/redirect", access: "authed", owner: "platform" },
  { method: "POST", path: "/api/v1/auth/app-token", access: "public", owner: "platform" },
  { method: "GET", path: "/api/v1/auth/invites/{code}", access: "public", owner: "platform" },
  { method: "POST", path: "/api/v1/auth/register", access: "public", owner: "platform" },
  { method: "POST", path: "/api/v1/pairing", access: "authed", owner: "platform" },
  { method: "POST", path: "/api/v1/pairing/claim", access: "public", owner: "platform" },
  { method: "GET", path: "/api/v1/pairing/claims/{claimId}", access: "public", owner: "platform" },
  { method: "POST", path: "/api/v1/pairing/claims/{claimId}/approve", access: "authed", owner: "platform" },
  { method: "POST", path: "/api/v1/pairing/claims/{claimId}/deny", access: "authed", owner: "platform" },
  { method: "PATCH", path: "/api/v1/account", access: "authed", owner: "platform" },
  { method: "DELETE", path: "/api/v1/account", access: "authed", owner: "platform" },
  { method: "POST", path: "/api/v1/account/password", access: "authed", owner: "platform" },
  { method: "POST", path: "/api/v1/account/totp/setup", access: "authed", owner: "platform" },
  { method: "POST", path: "/api/v1/account/totp/enable", access: "authed", owner: "platform" },
  { method: "POST", path: "/api/v1/account/totp/disable", access: "authed", owner: "platform" },
  { method: "GET", path: "/api/v1/account/passkeys", access: "authed", owner: "platform" },
  { method: "POST", path: "/api/v1/account/passkeys/register/begin", access: "authed", owner: "platform" },
  { method: "POST", path: "/api/v1/account/passkeys/register/finish", access: "authed", owner: "platform" },
  { method: "DELETE", path: "/api/v1/account/passkeys/{id}", access: "authed", owner: "platform" },
  { method: "GET", path: "/api/v1/account/security-events", access: "authed", owner: "platform" },
  { method: "GET", path: "/api/v1/account/export", access: "authed", owner: "platform" },
  { method: "GET", path: "/api/v1/devices", access: "authed", owner: "platform" },
  { method: "PATCH", path: "/api/v1/devices/{id}", access: "authed", owner: "platform" },
  { method: "DELETE", path: "/api/v1/devices/{id}", access: "authed", owner: "platform" },
  { method: "POST", path: "/api/v1/devices/current/push", access: "authed", owner: "platform" },
  { method: "DELETE", path: "/api/v1/devices/current/push", access: "authed", owner: "platform" },
  { method: "GET", path: "/api/v1/settings", access: "authed", owner: "platform" },
  { method: "PATCH", path: "/api/v1/settings", access: "authed", owner: "platform" },
  { method: "GET", path: "/api/v1/sync/bootstrap", access: "authed", owner: "platform" },
  { method: "GET", path: "/api/v1/sync/changes", access: "authed", owner: "platform" },
  { method: "GET", path: "/api/v1/ws", access: "public", owner: "platform" },
  { method: "GET", path: "/api/v1/admin/status", access: "admin", owner: "platform" },
  { method: "PATCH", path: "/api/v1/admin/settings", access: "admin", owner: "platform" },
  { method: "GET", path: "/api/v1/admin/users", access: "admin", owner: "platform" },
  { method: "PATCH", path: "/api/v1/admin/users/{id}", access: "admin", owner: "platform" },
  { method: "DELETE", path: "/api/v1/admin/users/{id}", access: "admin", owner: "platform" },
  { method: "POST", path: "/api/v1/admin/users/{id}/reset-password", access: "admin", owner: "platform" },
  { method: "GET", path: "/api/v1/admin/invites", access: "admin", owner: "platform" },
  { method: "POST", path: "/api/v1/admin/invites", access: "admin", owner: "platform" },
  { method: "DELETE", path: "/api/v1/admin/invites/{id}", access: "admin", owner: "platform" },
  { method: "GET", path: "/api/v1/auth/local", access: "public", owner: "platform" }, // engine mode only

  // mail — mailboxes & providers
  { method: "POST", path: "/api/v1/mailboxes/discover", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/mailboxes", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/mailboxes", access: "authed", owner: "mail" },
  { method: "PATCH", path: "/api/v1/mailboxes/{id}", access: "authed", owner: "mail" },
  { method: "DELETE", path: "/api/v1/mailboxes/{id}", access: "authed", owner: "mail" },
  { method: "PUT", path: "/api/v1/mailboxes/{id}/credentials", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/mailboxes/{id}/resync", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/mailboxes/{id}/shared", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/mailboxes/{id}/aliases", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/mailboxes/{id}/contacts/sync", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/mailboxes/check", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/mailboxes/oauth/start", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/oauth/callback/google", access: "public", owner: "mail" },
  { method: "POST", path: "/api/v1/mailboxes/oauth/device/start", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/mailboxes/oauth/device/{flowId}", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/admin/providers", access: "admin", owner: "mail" },
  { method: "PUT", path: "/api/v1/admin/providers/google", access: "admin", owner: "mail" },
  { method: "PUT", path: "/api/v1/admin/providers/microsoft", access: "admin", owner: "mail" },
  { method: "GET", path: "/api/v1/admin/sync-health", access: "admin", owner: "mail" },
  // mail — direct mode (control plane)
  { method: "GET", path: "/api/v1/vault/mailboxes", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/marks", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/marks", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/senders", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/senders", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/folder-prefs", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/threads/lookup", access: "authed", owner: "mail" },
  // mail — offline-first devices (DIRECT-MODE.md §11)
  { method: "PUT", path: "/api/v1/vault/mailboxes/{id}", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/outbox/adopt", access: "authed", owner: "mail" },
  // mail — organization
  { method: "GET", path: "/api/v1/identities", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/identities", access: "authed", owner: "mail" },
  { method: "PATCH", path: "/api/v1/identities/{id}", access: "authed", owner: "mail" },
  { method: "DELETE", path: "/api/v1/identities/{id}", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/spaces", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/spaces", access: "authed", owner: "mail" },
  { method: "PATCH", path: "/api/v1/spaces/{id}", access: "authed", owner: "mail" },
  { method: "DELETE", path: "/api/v1/spaces/{id}", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/folders", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/folders", access: "authed", owner: "mail" },
  { method: "PATCH", path: "/api/v1/folders/{id}", access: "authed", owner: "mail" },
  { method: "PUT", path: "/api/v1/folders/{id}", access: "authed", owner: "mail" },
  { method: "DELETE", path: "/api/v1/folders/{id}", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/folders/{id}/export", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/exports/{id}", access: "public", owner: "mail" },
  { method: "POST", path: "/api/v1/import", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/import/{id}", access: "authed", owner: "mail" },
  { method: "DELETE", path: "/api/v1/import/{id}", access: "authed", owner: "mail" },
  { method: "PUT", path: "/api/v1/import/{id}/data", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/import/{id}/files", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/import/{id}/finish", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/tags", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/tags", access: "authed", owner: "mail" },
  { method: "PATCH", path: "/api/v1/tags/{id}", access: "authed", owner: "mail" },
  { method: "DELETE", path: "/api/v1/tags/{id}", access: "authed", owner: "mail" },
  // mail — reading
  { method: "GET", path: "/api/v1/threads", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/threads/{id}", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/counts", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/messages/{id}", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/messages/{id}/body", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/messages/{id}/raw", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/messages/{id}/headers", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/messages/{id}/read-receipt", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/messages/{id}/react", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/threads/{id}/cleanup", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/nudges", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/nudges/{threadId}/dismiss", access: "authed", owner: "mail" },
  // Public routes guarded by signed, expiring, user-bound URLs (emitted inside sanitized HTML so
  // sandboxed iframes and native WebViews can load them without cookies); unsigned requests need a session.
  { method: "GET", path: "/api/v1/attachments/{id}", access: "public", owner: "mail" },
  { method: "GET", path: "/api/v1/attachments/{id}/message", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/messages/{id}/attachments.zip", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/proxy/image", access: "public", owner: "mail" },
  { method: "GET", path: "/api/v1/proxy/site-icon", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/proxy/remote", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/proxy/bimi", access: "public", owner: "mail" },
  { method: "GET", path: "/api/v1/search/suggest", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/commands", access: "authed", owner: "mail" },
  // mail — compose
  { method: "POST", path: "/api/v1/uploads", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/uploads/{id}", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/compose/prefill", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/compose/identity", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/drafts", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/drafts", access: "authed", owner: "mail" },
  { method: "PUT", path: "/api/v1/drafts/{id}", access: "authed", owner: "mail" },
  { method: "DELETE", path: "/api/v1/drafts/{id}", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/drafts/{id}/send", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/outbox", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/outbox/{id}/cancel", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/outbox/{id}/send-now", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/cloud-links", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/templates/{id}/use", access: "authed", owner: "mail" },
  // mail — people & automation
  { method: "GET", path: "/api/v1/contacts", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/contacts/lookup", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/contacts/{id}", access: "authed", owner: "mail" },
  { method: "PATCH", path: "/api/v1/contacts/{id}", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/rules", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/rules", access: "authed", owner: "mail" },
  { method: "PATCH", path: "/api/v1/rules/{id}", access: "authed", owner: "mail" },
  { method: "DELETE", path: "/api/v1/rules/{id}", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/rules/test", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/rules/{id}/apply", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/rules/activity", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/rules/activity/{id}/undo", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/rules/settings", access: "authed", owner: "mail" },
  { method: "PUT", path: "/api/v1/rules/settings", access: "authed", owner: "mail" },
  // Rules — later phases (the Hub answers 501 not_implemented until each is built)
  { method: "GET", path: "/api/v1/rules/captured", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/rules/captured/{id}", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/rules/captured/{id}/eml", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/rules/captured/{id}/restore", access: "authed", owner: "mail" },
  { method: "DELETE", path: "/api/v1/rules/captured/{id}", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/rules/queue", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/rules/queue/{id}/eml", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/rules/queue/{id}/retry", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/rules/queue/{id}/recipients", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/rules/queue/{id}/restore", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/alerts", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/alerts/{id}/dismiss", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/alerts/channels", access: "authed", owner: "mail" },
  { method: "PUT", path: "/api/v1/alerts/channels", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/alerts/channels/test", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/splits", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/splits", access: "authed", owner: "mail" },
  { method: "PATCH", path: "/api/v1/splits/{id}", access: "authed", owner: "mail" },
  { method: "DELETE", path: "/api/v1/splits/{id}", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/signatures", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/signatures", access: "authed", owner: "mail" },
  { method: "PATCH", path: "/api/v1/signatures/{id}", access: "authed", owner: "mail" },
  { method: "DELETE", path: "/api/v1/signatures/{id}", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/templates", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/templates", access: "authed", owner: "mail" },
  { method: "PATCH", path: "/api/v1/templates/{id}", access: "authed", owner: "mail" },
  { method: "DELETE", path: "/api/v1/templates/{id}", access: "authed", owner: "mail" },
  { method: "GET", path: "/api/v1/ai/config", access: "authed", owner: "mail" },
  { method: "PUT", path: "/api/v1/ai/config", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/ai/summarize", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/ai/draft", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/ai/translate", access: "authed", owner: "mail" },
  { method: "POST", path: "/api/v1/ai/check", access: "authed", owner: "mail" },
] as const;

/**
 * Web app routes served by the Hub (SPA, all handled by the platform's web handler
 * with index.html fallback): /, /setup, /login, /app-login, /pair, /invite/{code},
 * /mail/..., /settings/... The web app owns everything that is not /api/.
 */
