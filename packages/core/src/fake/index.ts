/**
 * FakeHub — an in-memory implementation of the Hub API behind the same
 * Transport/SocketFactory interfaces as the real network. Used by tests,
 * for UI development before the Hub exists, and as the app's demo mode.
 */
import {
  type AiCheck,
  type AiConfig,
  type RiskLevel,
  DEFAULT_ACCOUNT_SETTINGS,
  type ListOrder,
  type ListSort,
  type QuickFilter,
  DEFAULT_DEVICE_SETTINGS,
  signatureFor,
  type AccountSettings,
  type AddMailboxRequest,
  type ApiErrorBody,
  type DeleteFolderResult,
  type AuthResult,
  type AttachmentKind,
  type AttachmentListItem,
  type AttachmentPage,
  type HubUpdateStatus,
  type Bootstrap,
  type Change,
  type ClientKind,
  type Command,
  type CommandResult,
  type Contact,
  type Counts,
  type Device,
  type DeviceSettings,
  type DiscoverResult,
  type Draft,
  type DraftInput,
  type EmbeddedMessage,
  type EntityName,
  type ErrorCode,
  type Folder,
  type SmimeCertificate,
  type FolderPref,
  type FolderRole,
  type HubInfo,
  type ID,
  type ImportFormat,
  type ImportJob,
  type Identity,
  type LibrarySignature,
  type SignatureInput,
  type Invite,
  type Mailbox,
  type MessageReaction,
  type Nudge,
  type PersonCard,
  type DiscoveredAlias,
  type CloudLink,
  type MailNotification,
  type Mark,
  type MarkUpdate,
  type Message,
  type MessageBody,
  type MessageHeaders,
  type OutboxItem,
  type OutOfOffice,
  type OutOfOfficeInput,
  type RuleActivity,
  type RuleImportRequest,
  type RuleRunRequest,
  type RuleRunResult,
  type Rule,
  type RuleSettings,
  type RuleStep,
  RULE_SENDING_STEPS,
  type SearchSuggestion,
  type SecurityEvent,
  type Sender,
  type Subscription,
  type UnsubscribeResult,
  type SenderUpdate,
  type ServerSearchRequest,
  type ServerSearchResult,
  type ServerWsMessage,
  type Space,
  type Split,
  type Tag,
  type Template,
  type ThreadListQuery,
  type ThreadSummary,
  type TopResults,
  type VaultMailbox,
  type Upload,
  type User,
  type ViewId,
} from "@postern/protocol";
import type { SocketFactory, SocketLike, Transport, TransportRequest, TransportResponse } from "../transport";
import { domainOf } from "../util/address";
import { linkHost, linkMismatch } from "../util/links";
import { textQuoteLine } from "../util/quote";
import { uniqueNames, zipStore } from "./zip";
import { htmlToText } from "../util/mailto";
import { COMPOSE_FONTS, plainSignature, quotePlainLines } from "../util/composeFonts";
import { normalizeMessageIdHeader } from "../notifications";
import { SEARCH_OPERATORS, tokenizeQuery, type QueryToken } from "../util/query";
import { attachmentKind } from "../util/queryEdit";
import { compareThreads, hasRole, isSnoozed, matchesQuery, parseFilters, queryMailboxIds, threadSortKey, type PredicateContext } from "../views";
import { checkTrigger, importRules, inviteConflicts, inviteIcs, notRunOnExisting, outOfOfficeView, removeEventResult, respondResult, serverFilters, setOutOfOffice } from "./extras";
import { evaluateRule, FakeRules } from "./rules";
import { demoImageDataUri, demoImageSvg, generateDemoData, rng, type AttachmentData, type BodyRecord, type ThreadMeta } from "./data";

export { generateDemoData } from "./data";

/** A request as scripted failures see it (`FakeHub.fail`). */
export interface FakeRequest {
  method: string;
  path: string;
  query: { get(k: string): string | null; has(k: string): boolean };
}

export interface FakeHubOptions {
  /** "signedIn" (default), "signedOut" (user exists, show login), "setup" (fresh Hub, setup wizard). */
  start?: "signedIn" | "signedOut" | "setup";
  /** Simulated network latency range in ms (default 0). */
  latency?: [number, number];
  /** Deliver a new message every so often (demo mode). */
  liveMail?: boolean;
  /** Clock override for tests. */
  now?: () => number;
  seed?: number;
  /** Seed demo mail (default true). */
  seedData?: boolean;
  /**
   * Pretend to be a device's local mail engine (direct mode): /info reports mode "engine",
   * the Hub URL and the offline-first link status (DIRECT-MODE.md §11). Toggle the simulated
   * Hub with `setHubOnline()`. Used for UI development of the desktop/mobile engine mode.
   */
  engine?: boolean | { hubUrl?: string; /** delay before queued changes count as replayed after the Hub is back (ms, default 0) */ replayMs?: number };
}

/** Hub-only routes (DIRECT-MODE.md §11): a device engine answers 503 provider_error while its Hub is away. */
const HUB_ONLY = [/^\/account(\/|$)/, /^\/devices(\/|$)/, /^\/admin\//, /^\/pairing(\/|$)/, /^\/auth\/(app-code|invites|register|logout)/, /^\/mailboxes\/oauth\/start$/, /^\/mailboxes\/discover$/, /^\/vault\//, /^\/ai\//, /^\/smime(\/|$)/];
/** Control-plane writes a device engine applies locally and queues for the Hub while it's away. */
const WRITE_BEHIND = [/^\/settings$/, /^\/identities/, /^\/signatures/, /^\/spaces/, /^\/tags/, /^\/splits/, /^\/rules(\/(?!(test|activity|settings|captured|queue|import)$)[^/]+)?$/, /^\/templates/, /^\/drafts/, /^\/outbox/, /^\/uploads/, /^\/marks$/, /^\/senders$/, /^\/folders/, /^\/mailboxes(\/(?!check$)[^/]+(\/credentials)?)?$/];
/** Commands whose state the Hub owns (written through as marks / senders). */
/** The demo has no List-Id: a subscription is its sender, as on the Hub for lists without one. */
const subscriptionKey = (m: Message) => "from:" + m.from.email.toLowerCase();

/** The words the Hub writes into the activity log for a row color. */
const COLOR_WORDS = ["red", "orange", "yellow", "green", "blue", "purple", "gray"] as const;

const HUB_OWNED_COMMANDS = new Set<Command["type"]>(["thread.snooze", "thread.pin", "thread.mute", "thread.notifyReplies", "thread.followUp", "thread.color", "thread.markSafe", "sender.vip", "sender.block", "sender.allowImages", "sender.screen"]);

class HttpError extends Error {
  constructor(
    readonly status: number,
    readonly code: ErrorCode,
    message: string,
    readonly details?: unknown,
  ) {
    super(message);
  }
}

interface Resp {
  status: number;
  body?: unknown;
  contentType?: string;
}

const clone = <T>(v: T): T => (v === undefined ? v : (JSON.parse(JSON.stringify(v)) as T));

function makeResponse(r: Resp): TransportResponse {
  const contentType = r.contentType ?? (r.body === undefined ? "" : "application/json");
  const isJson = contentType.includes("json");
  const payload = isJson ? JSON.stringify(r.body) : r.body;
  return {
    status: r.status,
    headers: { get: (n: string) => (n.toLowerCase() === "content-type" ? contentType : null) },
    json: async () => (isJson ? JSON.parse(payload as string) : JSON.parse(String(payload))),
    text: async () => (typeof Blob !== "undefined" && payload instanceof Blob ? await payload.text() : String(payload ?? "")),
    blob: async () => (typeof Blob !== "undefined" && payload instanceof Blob ? payload : makeBlob(String(payload ?? ""), contentType)),
  };
}

const iso = (ms: number) => new Date(ms).toISOString();

export class FakeHub {
  // ───────── state
  hub: HubInfo;
  users = new Map<ID, { user: User; password: string }>();
  currentUserId: ID | null = null;
  device: Device;
  devices: Device[] = [];
  settings: AccountSettings = { ...DEFAULT_ACCOUNT_SETTINGS };
  deviceSettings: DeviceSettings = { ...DEFAULT_DEVICE_SETTINGS };
  mailboxes = new Map<ID, Mailbox>();
  folders = new Map<ID, Folder>();
  identities = new Map<ID, Identity>();
  signatures = new Map<ID, LibrarySignature>();
  spaces = new Map<ID, Space>();
  tags = new Map<ID, Tag>();
  rules = new Map<ID, Rule>();
  ruleSettings: RuleSettings = {
    timeZone: "",
    limits: { perRulePerDay: 100, perMailboxPerDay: 200, breakerPerMinute: 20, breakerPauseMinutes: 15 },
    custodyRetentionDays: 30,
    activityRetentionDays: 90,
  };
  splits = new Map<ID, Split>();
  templates = new Map<ID, Template>();
  /** Signing certificates (docs/dev/SMIME.md). */
  certificates = new Map<ID, SmimeCertificate>();
  drafts = new Map<ID, Draft>();
  outbox = new Map<ID, OutboxItem>();
  contacts = new Map<ID, Contact>();
  messages = new Map<ID, Message>();
  meta = new Map<ID, ThreadMeta>();
  bodies = new Map<ID, BodyRecord>();
  attachmentData = new Map<ID, AttachmentData>();
  /** Attached messages (GET /attachments/{id}/message), by attachment id. */
  embedded = new Map<ID, EmbeddedMessage>();
  /** Imports (POST /import …) and their spooled bytes. */
  importJobs = new Map<ID, { job: ImportJob; chunks: Blob[]; files: number; polls: number }>();
  /** Signed export links (POST /folders/{id}/export) → folder id. */
  exportLinks = new Map<string, ID>();
  uploads = new Map<ID, { upload: Upload; blob: Blob }>();
  invites = new Map<ID, Invite>();
  updates: HubUpdateStatus = {
    current: "0.9.0",
    channel: "stable",
    auto: true,
    method: "systemd",
    canInstall: true,
    latest: { version: "0.9.1", notes: "https://posternmail.app/changelog/#0.9.1" },
    available: true,
    state: "idle",
  };
  securityEvents: SecurityEvent[] = [];
  passkeys: Array<{ id: ID; name: string; createdAt: string; lastUsedAt?: string }> = [];
  pairingClaims = new Map<ID, { code: string; status: "pending" | "approved" | "denied" | "expired"; deviceName: string; client: ClientKind; pollToken: string; expiresAt: string }>();
  pairingCodes = new Map<string, string>();
  deviceFlows = new Map<ID, { polls: number; loginHint?: string }>();
  aiConfig: AiConfig = { provider: "anthropic", model: "claude-haiku-5-5", hasKey: false };
  /** Verdicts taken off by "This is safe", for its Undo. */
  private dismissedRisk = new Map<ID, RiskLevel>();
  /** Direct-mode control plane (keyed by id). */
  marks = new Map<ID, Mark>();
  senders = new Map<ID, Sender>();
  /** Read-receipt requests by message id (MessageBody.readReceipt). */
  readReceipts = new Map<ID, { to: string; state: "pending" | "sent" | "declined" }>();
  /** "No reply yet" suggestions dismissed: thread id → the newest message date then. */
  dismissedNudges = new Map<ID, string>();
  /** Subscription key → when the demo "unsubscribed" (GET /subscriptions). */
  unsubscribed = new Map<string, string>();
  /** Rule activity, captured mail, the outbound queue and alerts (see ./rules). */
  readonly ruleData: FakeRules;
  /** Out-of-office settings per mailbox (GET/PUT /mailboxes/{id}/out-of-office). */
  outOfOffice = new Map<ID, OutOfOffice>();

  // ───────── change log
  seq = 0;
  private changes: Change[] = [];
  minCursor = 0;
  private sockets = new Set<FakeSocket>();
  private commitScheduled = false;

  // ───────── test hooks
  offline = false;
  /** Engine mode (options.engine): whether the simulated Hub is reachable, and the queued writes. */
  readonly engineMode: boolean;
  hubOnline = true;
  pendingChanges = 0;
  lastHubSyncAt: string | undefined;
  private replayMs = 0;
  private replayTimer: ReturnType<typeof setTimeout> | null = null;
  /** Make the next N /commands requests fail with this error. */
  failCommands: { code: ErrorCode; status: number; count: number; perCommand?: boolean } | null = null;
  readonly requests: Array<{ method: string; path: string; query?: string }> = [];
  /** Scripted failures (see `fail`). */
  private failures: Array<{ match: (r: FakeRequest) => boolean; times: number; status: number; code: ErrorCode }> = [];
  /** WebSockets can't connect (a proxy that blocks them) while HTTP still works. */
  blockSockets = false;
  /**
   * Behave like a Hub from before "check for new mail", `newestBody`, `sortKey` and the
   * `/commands` cursor: the route answers 404 and the fields are absent.
   */
  older = false;
  /** How long POST /search/server takes (the providers are slow). */
  serverSearchDelayMs = 900;
  /** Mail that sits at the provider until the next check (`POST /mailboxes/check`) fetches it. */
  readonly atProvider: Array<Parameters<FakeHub["deliver"]>[0]> = [];
  /** Mailbox ids of every "check for new mail" request, in order. */
  readonly checks: ID[][] = [];

  private latency: [number, number];
  private now: () => number;
  private timers: Array<ReturnType<typeof setInterval>> = [];
  private idn = 0;
  private r: () => number;

  constructor(opts: FakeHubOptions = {}) {
    this.latency = opts.latency ?? [0, 0];
    this.now = opts.now ?? Date.now;
    this.r = rng(opts.seed ?? 11);
    const start = opts.start ?? "signedIn";
    this.hub = {
      name: start === "setup" ? "Postern" : "Ellis Family Mail",
      version: "0.1.0-demo",
      apiVersion: 1,
      capabilities: [
        "passkeys",
        "totp",
        "oidc",
        "pairing",
        "webPush",
        "search",
        "rules",
        "splits",
        "screener",
        "sendLater",
        "undoSend",
        "snooze",
        "followUp",
        "templates",
        "imageProxy",
        "invites",
        "ai",
        "calendarInvites",
        "gmailOAuth",
        "microsoftOAuth",
        "sendWithDraft",
        "mailboxSets",
        "searchTop",
        "searchServer",
        "savedSearches",
        "attachmentList",
        "viewMarkAllRead",
        "listPower",
        "threadColor",
        "scamCheck",
        "aiScreening",
        "listColumns",
        "sendAndArchive",
        "readReceipts",
        "templateAttachments",
        "nudges",
        "threadCleanup",
        "reactions",
        "cloudLinks",
        "providerContacts",
        "sharedMailboxes",
        "aliasDiscovery",
        "signatureLibrary",
      ],
      setupRequired: start === "setup",
      maxUploadBytes: 25 * 1024 * 1024,
      publicUrl: "https://mail.ellis.family",
      auth: { password: true, passkeys: true, oidc: { name: "Authentik" }, registration: "invite" },
      webPushPublicKey: null,
      mode: opts.engine ? "engine" : "hub",
      ...(opts.engine ? { hubUrl: (typeof opts.engine === "object" && opts.engine.hubUrl) || "https://mail.ellis.family", engineVersion: "0.1.0-demo" } : {}),
    };
    this.engineMode = !!opts.engine;
    if (typeof opts.engine === "object") this.replayMs = opts.engine.replayMs ?? 0;
    this.lastHubSyncAt = this.engineMode ? iso(this.now()) : undefined;
    this.device = {
      id: "dev_demo_web",
      name: "Browser on this computer",
      client: "web",
      platform: "Web",
      createdAt: iso(this.now() - 20 * 86400_000),
      lastSeenAt: iso(this.now()),
      current: true,
      pushEnabled: false,
    };
    this.ruleData = new FakeRules({
      now: () => this.now(),
      rand: () => this.r(),
      messages: () => this.messages.values(),
      mailboxes: () => this.mailboxes.values(),
      folders: () => this.folders.values(),
      rules: this.rules,
      queryMatches: (m, query) => {
        const t = this.allSummaries().find((x) => x.id === m.threadId);
        return !!t && this.matchesSearch(t, query);
      },
      error: (status, code, message) => new HttpError(status, code, message),
    });
    if (start !== "setup" && opts.seedData !== false) {
      this.seed(opts.seed ?? 7);
      this.ruleData.seed();
    }
    if (start === "signedIn" && this.users.size) this.currentUserId = [...this.users.keys()][0]!;
    this.seq = 1;
    this.minCursor = 0;
    if (opts.liveMail) this.startTimers(true);
  }

  private nid(prefix: string): ID {
    return `${prefix}_${(this.now() % 1e9).toString(36)}${(++this.idn).toString(36)}`;
  }

  private seed(seed: number): void {
    const d = generateDemoData(new Date(this.now()), seed);
    this.users.set(d.user.id, { user: d.user, password: "demo" });
    for (const m of d.mailboxes) this.mailboxes.set(m.id, m);
    for (const f of d.folders) this.folders.set(f.id, f);
    for (const i of d.identities) this.identities.set(i.id, i);
    for (const s of d.signatures) this.signatures.set(s.id, s);
    for (const s of d.spaces) this.spaces.set(s.id, s);
    for (const t of d.tags) this.tags.set(t.id, t);
    for (const c of d.contacts) this.contacts.set(c.id, c);
    for (const r of d.rules) this.rules.set(r.id, r);
    for (const s of d.splits) this.splits.set(s.id, s);
    for (const t of d.templates) this.templates.set(t.id, t);
    for (const t of d.drafts) this.drafts.set(t.id, t);
    for (const o of d.outbox) this.outbox.set(o.id, this.engineMode ? { ...o, owner: "hub" } : o);
    for (const m of d.messages) this.messages.set(m.id, m);
    for (const t of d.threads) this.meta.set(t.id, t);
    // Some colour on the starred ones: an orange flag due tomorrow, a blue one, a purple one.
    let flaggedSeen = 0;
    for (const t of d.threads) {
      if (!d.messages.some((m) => m.threadId === t.id && m.flagged)) continue;
      const pick = flaggedSeen++;
      if (pick === 0) {
        t.flagColor = 1;
        const due = new Date(this.now() + 86400_000);
        due.setHours(17, 0, 0, 0);
        t.flagDueAt = iso(due.getTime());
      } else if (pick === 1) t.flagColor = 4;
      else if (pick === 2) t.flagColor = 5;
    }
    this.bodies = d.bodies;
    this.attachmentData = d.attachments;
    this.embedded = d.embedded;
    this.settings = { ...DEFAULT_ACCOUNT_SETTINGS, splitInbox: true, screener: true };
    this.devices = [
      this.device,
      { id: "dev_demo_iphone", name: "Jordan's iPhone", client: "ios", platform: "iOS 20", createdAt: iso(this.now() - 120 * 86400_000), lastSeenAt: iso(this.now() - 3600_000), current: false, pushEnabled: true },
      { id: "dev_demo_mac", name: "MacBook Pro", client: "desktop", platform: "macOS 17", createdAt: iso(this.now() - 300 * 86400_000), lastSeenAt: iso(this.now() - 2 * 86400_000), current: false, pushEnabled: true },
    ];
    this.passkeys = [{ id: "pk_demo", name: "iCloud Keychain", createdAt: iso(this.now() - 90 * 86400_000), lastUsedAt: iso(this.now() - 86400_000) }];
    this.invites.set("inv_demo", { id: "inv_demo", code: "DEMO-INVITE", url: "https://mail.ellis.family/invite/DEMO-INVITE", role: "member", email: "jess@ellis.family", expiresAt: iso(this.now() + 6 * 86400_000), createdAt: iso(this.now() - 86400_000) });
    const kinds: SecurityEvent["kind"][] = ["login", "device_paired", "mailbox_added", "login", "passkey_added", "login_failed", "login"];
    this.securityEvents = kinds.map((kind, i) => ({
      id: `sev_${i}`,
      kind,
      at: iso(this.now() - i * 2.5 * 86400_000),
      deviceName: ["Browser on this computer", "Jordan's iPhone", "MacBook Pro"][i % 3],
      ip: `192.168.1.${20 + i}`,
    }));
    this.seedExtras();
    this.recountFolders();
  }

  /**
   * Demo data for provider extras, read receipts, reactions, template placeholders and files
   * (capabilities "providerContacts", "readReceipts", "reactions", "templateAttachments", …).
   */
  private seedExtras(): void {
    const ago = (ms: number) => iso(this.now() - ms);
    const patchMb = (id: ID, p: Partial<Mailbox>) => {
      const mb = this.mailboxes.get(id);
      if (mb) this.mailboxes.set(id, { ...mb, ...p });
    };
    patchMb("mbx_work", { grants: { available: ["contacts", "cloudFiles", "sharedMailboxes"], granted: ["contacts", "sharedMailboxes"] }, contacts: { count: 214, syncedAt: ago(2 * 3600_000) } });
    patchMb("mbx_personal", { grants: { available: ["contacts", "cloudFiles"], granted: ["contacts", "cloudFiles"] }, contacts: { count: 387, syncedAt: ago(40 * 60_000) } });
    // JMAP contacts come with the app password: nothing to ask for, on once found.
    patchMb("mbx_family", { grants: { available: ["contacts"], granted: ["contacts"] }, contacts: { count: 46, syncedAt: ago(3 * 3600_000) } });

    const byEmail = (email: string) => [...this.contacts.values()].find((c) => c.emails.includes(email));
    const patchContact = (email: string, p: Partial<Contact>) => {
      const c = byEmail(email);
      if (c) this.contacts.set(c.id, { ...c, ...p });
    };
    patchContact("priya@northwind.studio", {
      emails: ["priya@northwind.studio", "priya.raman@gmail.com"],
      sources: ["mail", "microsoft"],
      phones: [{ label: "Work", number: "+44 20 7946 0123" }, { label: "Mobile", number: "+44 7700 900 461" }],
      company: "Northwind Studio",
      jobTitle: "Head of Product",
      addresses: [{ label: "Work", text: "12 Harbour Street, London EC2A 4NE" }],
      birthday: "--04-02",
    });
    patchContact("sam.ellis@gmail.com", {
      sources: ["mail", "google"],
      phones: [{ label: "Mobile", number: "+1 415 555 0142" }],
      addresses: [{ label: "Home", text: "48 Alder Lane, Portland, OR 97214" }],
      birthday: "1988-07-14",
      webUrl: "https://contacts.google.com/person/c4471828816312",
    });
    patchContact("kwame@acme-logistics.com", { sources: ["mail", "carddav"], company: "Acme Logistics", jobTitle: "Operations Director", phones: [{ label: "Work", number: "+233 30 270 1234" }] });
    this.contacts.set("cnt_google_elena", {
      id: "cnt_google_elena",
      name: "Elena Petrova",
      emails: ["elena.petrova@gmail.com"],
      vip: false,
      blocked: false,
      allowImages: false,
      screening: "none",
      messageCount: 0,
      sentCount: 0,
      sources: ["google"],
      phones: [{ label: "Mobile", number: "+49 151 2345 6789" }],
      company: "Lumen Architects",
      webUrl: "https://contacts.google.com/person/c9912004513",
    });

    const msgs = [...this.messages.values()];
    const find = (p: (m: Message) => boolean) => msgs.find(p);
    const kwame = find((m) => m.from.email === "kwame@acme-logistics.com" && !m.listUnsubscribe);
    if (kwame) this.readReceipts.set(kwame.id, { to: kwame.from.email, state: "pending" });
    const priya = find((m) => m.subject.startsWith("Q4 planning") && m.from.email === "priya@northwind.studio");
    if (priya)
      this.messages.set(priya.id, {
        ...priya,
        reactions: [{ emoji: "👍", from: [{ name: "Tomás Herrera", email: "tomas@northwind.studio" }, { name: "Lena Fischer", email: "lena@northwind.studio" }], count: 2, mine: false }],
      });
    // A reaction mail (Gmail's email-reaction format) to one of your replies, folded into its chips.
    const mine = find((m) => m.mailboxId === "mbx_work" && m.from.email === "jordan@northwind.studio" && m.to.some((a) => a.email === "tomas@northwind.studio"));
    if (mine) {
      const tomas = { name: "Tomás Herrera", email: "tomas@northwind.studio" };
      const id = `msg_react_${mine.id}`;
      const at = new Date(Date.parse(mine.date) + 20 * 60_000).toISOString();
      this.messages.set(id, {
        ...mine,
        id,
        from: tomas,
        to: [mine.from],
        cc: [],
        subject: `Re: ${mine.subject.replace(/^re:\s*/i, "")}`,
        date: at < iso(this.now()) ? at : iso(this.now() - 60_000),
        snippet: "🎉",
        seen: true,
        flagged: false,
        attachments: [],
        messageIdHeader: `<${id}@northwind.studio>`,
        inReplyTo: mine.messageIdHeader,
        references: [...mine.references, mine.messageIdHeader],
        isReaction: true,
        reactions: undefined,
      });
      this.bodies.set(id, { html: "<p>🎉</p>", text: "🎉", remoteImages: 0, trackers: 0 });
      this.messages.set(mine.id, { ...mine, reactions: [{ emoji: "🎉", from: [tomas], count: 1, mine: false }] });
    }

    // Templates with placeholders and a file.
    const guide: Upload = { id: "upl_demo_welcome", filename: "Welcome-guide.pdf", contentType: "application/pdf", size: 48_213 };
    this.uploads.set(guide.id, { upload: guide, blob: makeBlob(minimalPdf("Welcome guide"), "application/pdf") });
    const intro = this.templates.get("tpl_intro");
    if (intro)
      this.templates.set(intro.id, {
        ...intro,
        html: "<p>Hi {first name},</p><p>Would you have 20 minutes next week for a quick call? Here are a few times that work for me:</p><ul><li>Tue 10:00</li><li>Wed 14:30</li><li>Thu 16:00</li></ul><p>{cursor}</p><p>Best,<br>{my first name}</p>",
      });
    this.templates.set("tpl_welcome", {
      id: "tpl_welcome",
      name: "Welcome pack",
      shortcut: "welcome",
      subject: "Welcome aboard, {first name}",
      html: "<p>Hi {first name},</p><p>Welcome to the team! The guide attached covers your first week. {cursor}</p><p>See you on {weekday},<br>{my name}</p>",
      sortOrder: this.templates.size,
      attachments: [guide],
    });
  }

  /**
   * Demo only: a Microsoft shared mailbox ("Sales") opened through the work mailbox's sign-in
   * (capability "sharedMailboxes").
   */
  addDemoSharedMailbox(): void {
    if (this.mailboxes.has("mbx_sales") || !this.mailboxes.has("mbx_work")) return;
    this.createSharedMailbox("mbx_work", "sales@northwind.studio", "Northwind Sales", "mbx_sales");
    this.deliver({ mailboxId: "mbx_sales", from: { name: "Ana Souza", email: "ana.souza@outlook.com" }, subject: "Bulk order for the spring collection", text: "Hello Sales team,\n\nWe'd like to order 40 units of the spring collection for our two shops. Could you send a quote with delivery to Lisbon?\n\nThanks, Ana" });
  }

  private createSharedMailbox(parentId: ID, email: string, displayName: string | undefined, id?: ID): Mailbox {
    const parent = this.mailboxes.get(parentId)!;
    const mb: Mailbox = {
      id: id ?? this.nid("mbx"),
      email,
      displayName: displayName || email,
      provider: "microsoft",
      providerLabel: parent.providerLabel,
      color: "#0ea5a4",
      status: "live",
      lastSyncAt: iso(this.now()),
      backfill: { done: true, progress: 1 },
      notify: "default",
      sortOrder: this.mailboxes.size,
      createdAt: iso(this.now()),
      sound: "default",
      sharedVia: parentId,
    };
    this.mailboxes.set(mb.id, mb);
    this.emit("mailbox", "upsert", mb.id, mb);
    for (const [name, role] of [
      ["Inbox", "inbox"],
      ["Sent Items", "sent"],
      ["Drafts", "drafts"],
      ["Archive", "archive"],
      ["Deleted Items", "trash"],
      ["Junk Email", "spam"],
    ] as Array<[string, FolderRole]>) {
      const f: Folder = { id: this.nid("fld"), mailboxId: mb.id, name, path: name, role, selectable: true, unreadCount: 0, totalCount: 0, favorite: false, hidden: false, sortOrder: this.folders.size };
      this.folders.set(f.id, f);
      this.emit("folder", "upsert", f.id, f);
    }
    const ident: Identity = { id: this.nid("idn"), mailboxId: mb.id, email, name: mb.displayName, signatureHtml: "", isDefault: true, sortOrder: this.identities.size, delegation: "sendAs" };
    this.identities.set(ident.id, ident);
    this.emit("identity", "upsert", ident.id, ident);
    return mb;
  }

  /** GET /nudges: conversations where your message is the newest, sent 3 to 14 days ago. */
  nudgeList(): Nudge[] {
    if (!this.settings.nudges) return [];
    const me = this.myEmails();
    const now = this.now();
    const out: Nudge[] = [];
    for (const s of this.allSummaries()) {
      const meta = this.meta.get(s.id);
      if (!meta || meta.muted || s.followUpAt) continue;
      const msgs = this.threadMessages(s.id).filter((m) => !m.isDraft && !m.isReaction);
      const last = msgs[msgs.length - 1];
      if (!last || !me.has(last.from.email.toLowerCase())) continue;
      if (last.folderIds.some((f) => this.roleIs(f, "trash", "spam"))) continue;
      const age = now - Date.parse(last.date);
      if (age < 3 * 86400_000 || age > 14 * 86400_000) continue;
      const to = last.to.filter((a) => !me.has(a.email.toLowerCase()) && !/^(no-?reply|notifications?)@/i.test(a.email));
      if (!to.length) continue;
      const dismissed = this.dismissedNudges.get(s.id);
      if (dismissed && dismissed >= last.date) continue;
      out.push({ thread: s, sentAt: last.date, to });
    }
    return out.sort((a, b) => b.sentAt.localeCompare(a.sentAt)).slice(0, 20);
  }

  /** POST /threads/{id}/cleanup: older, read, unstarred messages without files of their own (the demo's stand-in for "quoted later"). */
  private cleanupCandidates(tid: ID): ID[] {
    const msgs = this.threadMessages(tid).filter((m) => !m.isDraft && !m.isReaction);
    if (msgs.length < 3) return [];
    return msgs
      .slice(0, -1)
      .filter((m) => m.seen && !m.flagged && !m.reactions?.length && !m.attachments.some((a) => !a.inline))
      .map((m) => m.id);
  }

  /** POST /messages/{id}/react: a reaction mail through the outbox (undo window like any send). */
  private react(m: Message, emoji: string): OutboxItem {
    const me = this.myEmails();
    if (m.listUnsubscribe) throw new HttpError(400, "invalid_request", "You can't react to mailing-list mail");
    if (me.has(m.from.email.toLowerCase())) throw new HttpError(400, "invalid_request", "You can't react to your own message");
    const chars = [...new Intl.Segmenter(undefined, { granularity: "grapheme" }).segment(emoji.trim())];
    if (chars.length !== 1 || !/\p{Extended_Pictographic}/u.test(emoji)) throw new HttpError(400, "invalid_request", "Pick exactly one emoji");
    const identity = [...this.identities.values()].find((i) => i.mailboxId === m.mailboxId && i.isDefault) ?? [...this.identities.values()][0]!;
    const undo = this.settings.undoSendSeconds;
    const item: OutboxItem & { reaction?: { messageId: ID; emoji: string } } = {
      id: this.nid("obx"),
      draftId: this.nid("drf"),
      identityId: identity.id,
      subject: `Re: ${m.subject.replace(/^re:\s*/i, "")}`,
      to: [m.from],
      status: "scheduled",
      sendAt: iso(this.now() + undo * 1000),
      isUndoWindow: true,
      createdAt: iso(this.now()),
      reaction: { messageId: m.id, emoji: emoji.trim() },
    };
    this.outbox.set(item.id, item);
    this.emit("outbox", "upsert", item.id, item);
    if (!this.timers.length) this.startTimers(false);
    if (undo === 0) this.performSend(item);
    return this.outbox.get(item.id) ?? item;
  }

  private sendReaction(item: OutboxItem, reaction: { messageId: ID; emoji: string }): void {
    const target = this.messages.get(reaction.messageId);
    const identity = this.identities.get(item.identityId) ?? [...this.identities.values()][0]!;
    if (!target) {
      const next = { ...item, status: "failed" as const, error: "The message is gone" };
      this.outbox.set(item.id, next);
      this.emit("outbox", "upsert", item.id, next);
      return;
    }
    const sent = this.folderByRole(identity.mailboxId, "sent");
    const mid = this.nid("msg");
    this.messages.set(mid, {
      id: mid,
      threadId: target.threadId,
      mailboxId: identity.mailboxId,
      folderIds: [sent?.id].filter((x): x is ID => !!x),
      from: { name: identity.name, email: identity.email },
      to: item.to,
      cc: [],
      bcc: [],
      replyTo: [],
      subject: item.subject,
      date: iso(this.now()),
      snippet: reaction.emoji,
      seen: true,
      flagged: false,
      answered: false,
      isDraft: false,
      tagIds: [],
      attachments: [],
      size: 900,
      messageIdHeader: `<${mid}@${domainOf(identity.email)}>`,
      inReplyTo: target.messageIdHeader,
      references: [...target.references, target.messageIdHeader],
      warnings: [],
      bodyState: "available",
      isReaction: true,
    });
    this.bodies.set(mid, { html: `<p>${reaction.emoji}</p>`, text: reaction.emoji, remoteImages: 0, trackers: 0 });
    const me = { name: identity.name, email: identity.email };
    const reactions: MessageReaction[] = [...(target.reactions ?? [])];
    const i = reactions.findIndex((r) => r.emoji === reaction.emoji);
    if (i >= 0) reactions[i] = { ...reactions[i]!, count: reactions[i]!.count + (reactions[i]!.mine ? 0 : 1), mine: true, from: [...reactions[i]!.from, me] };
    else reactions.push({ emoji: reaction.emoji, from: [me], count: 1, mine: true });
    this.messages.set(target.id, { ...target, reactions });
    const next: OutboxItem = { ...item, status: "sent", sentMessageId: mid };
    this.outbox.set(item.id, next);
    this.emit("outbox", "upsert", item.id, next);
    this.recountFolders();
    this.emitThread(target.threadId);
  }

  private personCard(c: Contact): PersonCard {
    const emails = c.emails.map((e) => e.toLowerCase());
    const recentThreads = this.allSummaries()
      .filter((t) => t.participants.some((p) => emails.includes(p.email.toLowerCase())))
      .sort((a, b) => compareThreads(a, b, "all"))
      .slice(0, 10);
    const me = this.myEmails();
    const recentFiles: NonNullable<PersonCard["recentFiles"]> = [];
    const msgs = [...this.messages.values()].sort((a, b) => b.date.localeCompare(a.date));
    for (const m of msgs) {
      const fromThem = emails.includes(m.from.email.toLowerCase());
      const toThem = me.has(m.from.email.toLowerCase()) && [...m.to, ...m.cc].some((a) => emails.includes(a.email.toLowerCase()));
      if (!fromThem && !toThem) continue;
      for (const a of m.attachments) {
        if (a.inline || a.contentType === "text/calendar") continue;
        recentFiles.push({ attachment: a, messageId: m.id, threadId: m.threadId, date: m.date, fromMe: !fromThem });
        if (recentFiles.length >= 12) break;
      }
      if (recentFiles.length >= 12) break;
    }
    return { contact: c, recentThreads, recentFiles };
  }

  // ───────────────────────────── public adapters ──

  /** Transport for ApiClient. */
  transport: Transport = async (req) => {
    if (this.offline) throw new TypeError("Failed to fetch");
    const [lo, hi] = this.latency;
    if (hi > 0) await new Promise((r) => setTimeout(r, lo + Math.random() * (hi - lo)));
    if (req.signal?.aborted) throw abortError();
    try {
      return makeResponse(await this.handle(req));
    } catch (err) {
      if (err instanceof HttpError) {
        const body: ApiErrorBody = { error: { code: err.code, message: err.message, details: err.details } };
        return makeResponse({ status: err.status, body });
      }
      const body: ApiErrorBody = { error: { code: "internal", message: err instanceof Error ? err.message : String(err) } };
      return makeResponse({ status: 500, body });
    }
  };

  /** WebSocket factory for SyncEngine. */
  socketFactory: SocketFactory = () => new FakeSocket(this);

  get signedIn(): boolean {
    return this.currentUserId !== null;
  }

  get user(): User | null {
    return this.currentUserId ? (this.users.get(this.currentUserId)?.user ?? null) : null;
  }

  /** Stop background timers (tests, teardown). */
  dispose(): void {
    for (const t of this.timers) clearInterval(t);
    this.timers = [];
    if (this.replayTimer) clearTimeout(this.replayTimer);
    this.replayTimer = null;
    for (const s of [...this.sockets]) s.serverClose();
  }

  /**
   * Make the next `times` matching requests fail with an HTTP error (default 500 `internal`).
   * Test hook: `hub.fail((r) => r.path === "/threads" && r.query.has("cursor"))`.
   */
  fail(match: (r: FakeRequest) => boolean, opts: { times?: number; status?: number; code?: ErrorCode } = {}): void {
    this.failures.push({ match, times: opts.times ?? 1, status: opts.status ?? 500, code: opts.code ?? "internal" });
  }

  /**
   * Add `count` one-message conversations to a mailbox's inbox, older than everything there
   * (`newer: true`: newer than everything), the way a backfill does: nothing goes into the
   * change log unless `emit` is set; `invalidate` adds the "threads changed" hint a backfill
   * sends instead. Returns the new thread ids, newest first.
   */
  addThreads(count: number, opts: { mailboxId?: ID; emit?: boolean; invalidate?: boolean; newer?: boolean; subject?: string } = {}): ID[] {
    const mbId = opts.mailboxId ?? [...this.mailboxes.keys()][0]!;
    const mb = this.mailboxes.get(mbId)!;
    const inbox = this.folderByRole(mbId, "inbox");
    const all = this.folderByRole(mbId, "all");
    let edge = opts.newer ? -Infinity : Infinity;
    for (const m of this.messages.values()) {
      const at = Date.parse(m.date);
      edge = opts.newer ? Math.max(edge, at) : Math.min(edge, at);
    }
    if (!Number.isFinite(edge)) edge = this.now();
    const ids: ID[] = [];
    for (let i = 0; i < count; i++) {
      const n = ++this.idn;
      const tid = `thr_bulk${n.toString(36).padStart(6, "0")}`;
      const mid = `msg_bulk${n.toString(36).padStart(6, "0")}`;
      const at = opts.newer ? edge + (count - i) * 1000 : edge - (i + 1) * 60_000;
      const subject = `${opts.subject ?? "Backfilled conversation"} ${n}`;
      this.messages.set(mid, {
        id: mid,
        threadId: tid,
        mailboxId: mbId,
        folderIds: [inbox?.id, all?.id].filter((x): x is ID => !!x),
        from: { name: "Archive Bot", email: "archive@example.net" },
        to: [{ name: mb.displayName, email: mb.email }],
        cc: [],
        bcc: [],
        replyTo: [],
        subject,
        date: iso(at),
        snippet: `Older mail number ${n}`,
        seen: true,
        flagged: false,
        answered: false,
        isDraft: false,
        tagIds: [],
        attachments: [],
        size: 2000,
        messageIdHeader: `<${mid}@example.net>`,
        references: [],
        warnings: [],
        bodyState: "available",
      });
      this.bodies.set(mid, { html: `<div><p>${subject}</p></div>`, text: subject, remoteImages: 0, trackers: 0 });
      this.meta.set(tid, { id: tid, pinned: false, muted: false, category: "people", screened: false });
      ids.push(tid);
      if (opts.emit) this.emitThread(tid);
    }
    if (opts.invalidate) this.emit("invalidate", "upsert", "threads", { mailboxId: mbId });
    return ids;
  }

  /** Close every socket (simulate a network blip). */
  dropSockets(): void {
    for (const s of [...this.sockets]) s.serverClose();
  }

  // ───────────────────────────── engine mode: simulated Hub link ──

  /** /info as served right now (engine mode adds the Hub link status). */
  info(): HubInfo {
    // An older Hub does not save and send in one request.
    const hub = this.older ? { ...this.hub, capabilities: this.hub.capabilities.filter((c) => c !== "sendWithDraft") } : this.hub;
    if (!this.engineMode) return hub;
    return { ...hub, hubOnline: this.hubOnline, pendingChanges: this.pendingChanges };
  }

  /**
   * Engine mode: simulate the Hub going away / coming back. Offline, Hub-only routes answer
   * 503 provider_error and control-plane writes are applied locally and counted as pending;
   * back online, the queue is "replayed" (after `replayMs`) and device-owned scheduled sends
   * are handed to the Hub.
   */
  setHubOnline(online: boolean): void {
    if (!this.engineMode || this.hubOnline === online) return;
    this.hubOnline = online;
    if (this.replayTimer) {
      clearTimeout(this.replayTimer);
      this.replayTimer = null;
    }
    if (!online) {
      this.broadcastEngineStatus();
      return;
    }
    const replay = () => {
      this.replayTimer = null;
      if (!this.hubOnline) return;
      this.pendingChanges = 0;
      this.lastHubSyncAt = iso(this.now());
      this.handOverScheduled();
      this.broadcastEngineStatus();
    };
    if (this.pendingChanges > 0 && this.replayMs > 0) {
      this.broadcastEngineStatus(); // online, still syncing
      this.replayTimer = setTimeout(replay, this.replayMs);
    } else replay();
  }

  private broadcastEngineStatus(): void {
    if (!this.engineMode) return;
    this.broadcast({ type: "engine.status", hubOnline: this.hubOnline, pendingChanges: this.pendingChanges, ...(this.lastHubSyncAt ? { lastSyncAt: this.lastHubSyncAt } : {}) });
  }

  private queueForHub(n = 1): void {
    if (n <= 0) return;
    this.pendingChanges += n;
    this.broadcastEngineStatus();
  }

  /** Device-owned send-later items go to the Hub once it's reachable (if not due yet). */
  private handOverScheduled(): void {
    const now = this.now();
    for (const item of this.outbox.values()) {
      if (item.owner !== "device" || item.status !== "scheduled" || item.isUndoWindow || Date.parse(item.sendAt) <= now) continue;
      const next: OutboxItem = { ...item, owner: "hub" };
      this.outbox.set(item.id, next);
      this.emit("outbox", "upsert", item.id, next);
    }
  }

  /** Change-log entries older than this cursor are compacted away → 410 for older cursors. */
  expireCursorsBefore(cursor: number): void {
    this.minCursor = cursor;
  }

  connectedSockets(): number {
    return this.sockets.size;
  }

  private startTimers(liveMail: boolean): void {
    this.timers.push(setInterval(() => this.tick(), 1000));
    if (liveMail) {
      const schedule = () => {
        const t = setTimeout(
          () => {
            if (this.signedIn) this.deliverRandom();
            schedule();
          },
          50_000 + Math.random() * 70_000,
        );
        this.timers.push(t as unknown as ReturnType<typeof setInterval>);
      };
      schedule();
    }
  }

  /** Background work: due sends, snooze wake-ups, backfill progress. */
  tick(): void {
    const now = this.now();
    for (const item of this.outbox.values()) {
      if ((item.status === "scheduled" || item.status === "sending") && Date.parse(item.sendAt) <= now) this.performSend(item);
    }
    for (const m of this.meta.values()) {
      if (m.snoozedUntil && Date.parse(m.snoozedUntil) <= now) {
        delete m.snoozedUntil;
        m.bumpedAt = iso(now);
        for (const msg of this.threadMessages(m.id)) this.setFolders(msg, this.moveToInboxFolders(msg));
        this.emitThread(m.id);
        const s = this.summary(m.id);
        if (s) this.notify({ kind: "snooze", threadId: m.id, title: "Snoozed conversation is back", body: s.subject, from: s.lastFrom });
      }
    }
    for (const mb of this.mailboxes.values()) {
      if (mb.status === "backfilling") {
        const progress = Math.min(1, mb.backfill.progress + 0.12);
        const done = progress >= 1;
        const next: Mailbox = { ...mb, backfill: { done, progress }, status: done ? "live" : "backfilling", lastSyncAt: iso(now) };
        this.mailboxes.set(mb.id, next);
        this.emit("mailbox", "upsert", mb.id, next);
        this.emit("invalidate", "upsert", "threads", { mailboxId: mb.id });
      }
    }
  }

  // ───────────────────────────── change log ──

  emit(entity: EntityName, op: "upsert" | "delete", id: ID, data?: unknown): void {
    this.seq++;
    this.changes.push({ seq: this.seq, entity, op, id, data: op === "upsert" ? clone(data) : undefined });
    this.scheduleCommit();
  }

  private scheduleCommit(): void {
    if (this.commitScheduled) return;
    this.commitScheduled = true;
    queueMicrotask(() => {
      this.commitScheduled = false;
      this.broadcast({ type: "changes", cursor: this.seq });
    });
  }

  broadcast(msg: ServerWsMessage): void {
    for (const s of this.sockets) if (s.authed) s.deliver(msg);
  }

  /** Register a socket (called by FakeSocket). */
  attach(s: FakeSocket): void {
    this.sockets.add(s);
  }
  detach(s: FakeSocket): void {
    this.sockets.delete(s);
  }
  hello(): ServerWsMessage {
    return { type: "hello", cursor: this.seq, serverTime: iso(this.now()), deviceId: this.device.id };
  }

  private changesSince(cursor: number, limit: number): { changes: Change[]; cursor: number; hasMore: boolean } {
    if (cursor < this.minCursor) throw new HttpError(410, "gone", "Sync cursor expired");
    const latest = new Map<string, Change>();
    for (const c of this.changes) {
      if (c.seq <= cursor) continue;
      latest.set(`${c.entity}:${c.id}`, c);
    }
    const all = [...latest.values()].sort((a, b) => a.seq - b.seq);
    const page = all.slice(0, limit);
    const hasMore = all.length > limit;
    return { changes: page, cursor: hasMore ? page[page.length - 1]!.seq : this.seq, hasMore };
  }

  notify(n: Omit<MailNotification, "id" | "at">): void {
    this.broadcast({ type: "notification", notification: { ...n, id: this.nid("ntf"), at: iso(this.now()) } });
  }

  // ───────────────────────────── mail model ──

  private ctx(): PredicateContext {
    return { folders: this.folders, spaces: this.spaces, now: this.now() };
  }

  threadMessages(tid: ID): Message[] {
    const out: Message[] = [];
    for (const m of this.messages.values()) if (m.threadId === tid) out.push(m);
    return out.sort((a, b) => a.date.localeCompare(b.date));
  }

  private myEmails(): Set<string> {
    const s = new Set<string>();
    for (const i of this.identities.values()) s.add(i.email.toLowerCase());
    for (const m of this.mailboxes.values()) s.add(m.email.toLowerCase());
    return s;
  }

  private contactFor(email: string): Contact | undefined {
    const e = email.toLowerCase();
    for (const c of this.contacts.values()) if (c.emails.some((x) => x.toLowerCase() === e)) return c;
    return undefined;
  }

  summary(tid: ID): ThreadSummary | null {
    const all = this.threadMessages(tid);
    if (!all.length) return null;
    // Reaction mails show as chips on the message they react to, not as messages of the conversation.
    const shown = all.filter((m) => !m.isReaction);
    const msgs = shown.length ? shown : all;
    const meta = this.meta.get(tid) ?? { id: tid, pinned: false, muted: false, category: "people" as const, screened: false };
    const last = msgs[msgs.length - 1]!;
    const folderIds = [...new Set(msgs.flatMap((m) => m.folderIds))];
    const participants: ThreadSummary["participants"] = [];
    for (const m of msgs) {
      if (!participants.some((p) => p.email.toLowerCase() === m.from.email.toLowerCase())) participants.push(m.from);
    }
    const me = this.myEmails();
    const isVip = participants.some((p) => !me.has(p.email.toLowerCase()) && this.contactFor(p.email)?.vip);
    const s: ThreadSummary = {
      id: tid,
      subject: msgs[0]!.subject,
      snippet: last.snippet,
      participants: participants.slice(0, 5),
      lastFrom: last.from,
      messageCount: msgs.length,
      unreadCount: msgs.filter((m) => !m.seen).length,
      lastMessageAt: last.date,
      mailboxIds: [...new Set(msgs.map((m) => m.mailboxId))],
      folderIds,
      tagIds: [...new Set(msgs.flatMap((m) => m.tagIds))],
      flagged: msgs.some((m) => m.flagged),
      hasAttachments: msgs.some((m) => m.attachments.some((a) => !a.inline && a.contentType !== "text/calendar")),
      draftCount: [...this.drafts.values()].filter((d) => d.threadId === tid).length,
      inInbox: folderIds.some((f) => this.folders.get(f)?.role === "inbox"),
      pinned: meta.pinned,
      muted: meta.muted,
      ...(meta.notifyReplies ? { notifyReplies: true } : {}),
      category: meta.category,
      isVip,
      screened: meta.screened,
    };
    if (meta.snoozedUntil) s.snoozedUntil = meta.snoozedUntil;
    if (meta.followUpAt) s.followUpAt = meta.followUpAt;
    if (!this.older) {
      s.size = msgs.reduce((n, m) => n + (m.size ?? 0), 0);
      if (s.flagged && meta.flagColor !== undefined) s.flagColor = meta.flagColor;
      if (s.flagged && meta.flagDueAt) s.flagDueAt = meta.flagDueAt;
    }
    if (meta.color !== undefined && this.hub.capabilities.includes("threadColor")) s.color = meta.color;
    if (this.hub.capabilities.includes("scamCheck")) {
      const risk = msgs.some((m) => m.risk === "dangerous") ? "dangerous" : msgs.some((m) => m.risk) ? "suspicious" : undefined;
      if (risk) s.risk = risk;
    }
    const sent = msgs.filter((m) => !m.isDraft && m.folderIds.some((f) => this.folders.get(f)?.role === "sent"));
    const mine = sent.reduce<Message | undefined>((a, m) => (!a || m.date >= a.date ? m : a), undefined);
    if (mine && !this.older) {
      s.sentAt = mine.date;
      s.sentMessageId = mine.id;
      s.sentSnippet = mine.snippet;
      const to = [mine.to, mine.cc, mine.bcc].find((l) => l.length);
      if (to) s.sentTo = to.slice(0, 5);
    }
    // Like the Hub: the later of the newest message and the moment a snooze brought it back.
    if (!this.older) s.sortKey = meta.bumpedAt && meta.bumpedAt > last.date ? meta.bumpedAt : last.date;
    return s;
  }

  /** One message as a list row (conversations off): `id` stays the conversation, counts are its own. */
  messageRow(m: Message): ThreadSummary | null {
    const t = this.summary(m.threadId);
    if (!t) return null;
    const meta = this.meta.get(m.threadId);
    const row: ThreadSummary = {
      ...t,
      messageId: m.id,
      subject: m.subject,
      snippet: m.snippet,
      participants: [m.from],
      lastFrom: m.from,
      messageCount: 1,
      unreadCount: m.seen ? 0 : 1,
      lastMessageAt: m.date,
      sortKey: m.date,
      mailboxIds: [m.mailboxId],
      folderIds: [...m.folderIds],
      // Tags belong to the conversation: every message row shows them.
      tagIds: [...t.tagIds],
      flagged: m.flagged,
      hasAttachments: m.attachments.some((a) => !a.inline && a.contentType !== "text/calendar"),
      draftCount: 0,
      inInbox: m.folderIds.some((f) => this.folders.get(f)?.role === "inbox"),
      size: m.size ?? 0,
    };
    delete row.flagColor;
    delete row.flagDueAt;
    if (m.flagged && meta?.flagColor !== undefined) row.flagColor = meta.flagColor;
    return row;
  }

  /** Quick filters (GET /threads filter=…), like the Hub: all must hold. */
  private matchesQuickFilters(t: ThreadSummary, filters: readonly QuickFilter[]): boolean {
    const me = this.myEmails();
    for (const f of filters) {
      if (f === "unread" && !(t.unreadCount > 0)) return false;
      if (f === "flagged" && !t.flagged) return false;
      if (f === "attachments" && !t.hasAttachments) return false;
      if (f === "vip" && !t.isVip) return false;
      if (f === "tome") {
        const msgs = t.messageId ? [this.messages.get(t.messageId)].filter((m): m is Message => !!m) : this.threadMessages(t.id);
        if (!msgs.some((m) => [...m.to, ...m.cc].some((a) => me.has(a.email.toLowerCase())))) return false;
      }
    }
    return true;
  }

  /** Like the Hub's aggregation (hub/internal/mail/subscriptions.go). */
  subscriptions(days: number): Subscription[] {
    const now = this.now();
    const recentSince = new Date(now - days * 86_400_000).toISOString();
    const since = new Date(now - 365 * 86_400_000).toISOString();
    const me = this.myEmails();
    const roleOf = (m: Message) => m.folderIds.map((f) => this.folders.get(f)?.role);
    const msgs = [...this.messages.values()]
      .filter((m) => !m.isDraft && m.date >= since && !me.has(m.from.email.toLowerCase()) && m.listUnsubscribe)
      .filter((m) => !roleOf(m).some((r) => r === "trash" || r === "spam"))
      .sort((a, b) => b.date.localeCompare(a.date));
    const byKey = new Map<string, Subscription>();
    for (const m of msgs) {
      const key = subscriptionKey(m);
      let s = byKey.get(key);
      if (!s) {
        s = { id: key, name: m.from.name ?? "", email: m.from.email.toLowerCase(), mailboxIds: [], recentCount: 0, lastDate: m.date, inboxThreadIds: [], blocked: false };
        byKey.set(key, s);
      }
      if (m.date >= recentSince) s.recentCount++;
      if (!s.mailboxIds.includes(m.mailboxId)) s.mailboxIds.push(m.mailboxId);
      const lu = m.listUnsubscribe;
      if (!s.threadId && lu) {
        s.threadId = m.threadId;
        s.unsubscribe = lu.oneClick && lu.url ? "oneclick" : lu.url ? "url" : "mailto";
      }
      if (roleOf(m).includes("inbox") && !s.inboxThreadIds.includes(m.threadId)) s.inboxThreadIds.push(m.threadId);
    }
    const out = [...byKey.values()];
    for (const s of out) {
      s.blocked = !!this.contactFor(s.email)?.blocked;
      const at = this.unsubscribed.get(s.id);
      if (at) s.unsubscribedAt = at;
    }
    return out.sort((a, b) => b.recentCount - a.recentCount || b.lastDate.localeCompare(a.lastDate));
  }

  allSummaries(): ThreadSummary[] {
    const out: ThreadSummary[] = [];
    for (const tid of this.meta.keys()) {
      const s = this.summary(tid);
      if (s) out.push(s);
    }
    return out;
  }

  private emitThread(tid: ID, withMessages = true): void {
    const s = this.summary(tid);
    if (s) this.emit("thread", "upsert", tid, s);
    else this.emit("thread", "delete", tid);
    if (withMessages) for (const m of this.threadMessages(tid)) this.emit("message", "upsert", m.id, m);
  }

  private folderByRole(mailboxId: ID, role: FolderRole): Folder | undefined {
    for (const f of this.folders.values()) if (f.mailboxId === mailboxId && f.role === role) return f;
    return undefined;
  }

  private setFolders(m: Message, folderIds: ID[]): void {
    this.messages.set(m.id, { ...m, folderIds: [...new Set(folderIds)] });
  }

  private roleIs(fid: ID, ...roles: FolderRole[]): boolean {
    const r = this.folders.get(fid)?.role;
    return !!r && roles.includes(r);
  }

  private moveToInboxFolders(m: Message): ID[] {
    const inbox = this.folderByRole(m.mailboxId, "inbox");
    const kept = m.folderIds.filter((f) => !this.roleIs(f, "trash", "spam", "archive"));
    return inbox ? [...kept, inbox.id] : kept;
  }

  private recountFolders(): void {
    const counts = new Map<ID, { unread: number; total: number }>();
    for (const m of this.messages.values()) {
      for (const f of m.folderIds) {
        const c = counts.get(f) ?? { unread: 0, total: 0 };
        c.total++;
        if (!m.seen) c.unread++;
        counts.set(f, c);
      }
    }
    for (const f of this.folders.values()) {
      const c = counts.get(f.id) ?? { unread: 0, total: 0 };
      if (c.unread !== f.unreadCount || c.total !== f.totalCount) {
        const next = { ...f, unreadCount: c.unread, totalCount: c.total };
        this.folders.set(f.id, next);
        if (this.seq > 0) this.emit("folder", "upsert", f.id, next);
      }
    }
  }

  /** Deliver a new message (demo live mail). Returns the thread id. */
  deliver(opts: { mailboxId?: ID; from: { name?: string; email: string }; subject: string; text: string; category?: ThreadSummary["category"]; threadId?: ID; notify?: boolean }): ID {
    const mbId = opts.mailboxId ?? [...this.mailboxes.keys()][0]!;
    const mb = this.mailboxes.get(mbId)!;
    const tid = opts.threadId ?? this.nid("thr");
    const mid = this.nid("msg");
    const inbox = this.folderByRole(mbId, "inbox");
    const all = this.folderByRole(mbId, "all");
    const msg: Message = {
      id: mid,
      threadId: tid,
      mailboxId: mbId,
      folderIds: [inbox?.id, all?.id].filter((x): x is ID => !!x),
      from: opts.from,
      to: [{ name: mb.displayName, email: mb.email }],
      cc: [],
      bcc: [],
      replyTo: [],
      subject: opts.subject,
      date: iso(this.now()),
      snippet: opts.text.slice(0, 160),
      seen: false,
      flagged: false,
      answered: false,
      isDraft: false,
      tagIds: [],
      attachments: [],
      size: 2000 + opts.text.length,
      messageIdHeader: `<${mid}@${domainOf(opts.from.email)}>`,
      references: [],
      warnings: [],
      bodyState: "available",
    };
    this.messages.set(mid, msg);
    this.bodies.set(mid, { html: `<div><p>${opts.text.replace(/</g, "&lt;").replace(/\n\n/g, "</p><p>")}</p></div>`, text: opts.text, remoteImages: 0, trackers: 0 });
    if (!this.meta.has(tid)) this.meta.set(tid, { id: tid, pinned: false, muted: false, category: opts.category ?? "people", screened: false });
    this.recountFolders();
    this.emitThread(tid);
    const meta = this.meta.get(tid)!;
    if (opts.notify !== false && this.wantsNotification(mb, meta, opts.from.email, opts.category ?? "people")) {
      this.notify({
        kind: "mail",
        threadId: tid,
        messageId: mid,
        messageIdHeader: normalizeMessageIdHeader(`<${mid}@${domainOf(opts.from.email)}>`),
        mailboxId: mbId,
        from: opts.from,
        title: opts.from.name ?? opts.from.email,
        body: opts.subject,
        sound: mb.sound ?? "default",
      });
    }
    return tid;
  }

  /** Like the Hub: muted stays silent; "Notify me about replies" always notifies; then the mailbox's (or the account's) mode. */
  private wantsNotification(mb: Mailbox, meta: ThreadMeta, from: string, category: ThreadSummary["category"]): boolean {
    if (meta.muted) return false;
    if (meta.notifyReplies) return true;
    const mode = !mb.notify || mb.notify === "default" ? this.settings.notifyMode : mb.notify;
    const vip = !!this.contactFor(from)?.vip;
    if (mode === "all") return true;
    if (mode === "vip") return vip;
    if (mode === "people") return vip || category === "people";
    return false;
  }

  /**
   * Demo: a burst of new mail. Like the Hub, more than 10 at once get 10 notifications of their
   * own and one summary ("12 more new messages") that replaces an older summary.
   */
  deliverBurst(count = 14): void {
    const ids: ID[] = [];
    for (let i = 0; i < count; i++) ids.push(this.deliverRandom(i < 10));
    if (count > 10) {
      const n = count - 10;
      this.notify({ kind: "mail", title: n === 1 ? "1 more new message" : `${n} more new messages`, body: "Open your Inbox to see them.", count: n });
    }
    void ids;
  }

  deliverRandom(notify = true): ID {
    const pool = [
      { mb: "mbx_work", from: { name: "Priya Raman", email: "priya@northwind.studio" }, subject: "Quick sync before Thursday?", text: "Do you have ten minutes this afternoon to go over your Q4 bet? I want to make sure we frame it well." },
      { mb: "mbx_personal", from: { name: "Sam Ellis", email: "sam.ellis@gmail.com" }, subject: "Found the cabin booking link", text: "Booked it for the same weekend next year. You owe me one canoe ride." },
      { mb: "mbx_work", from: { name: "Trackline", email: "notify@trackline.app" }, subject: "NW-512: Sidebar counts flicker on reconnect moved to Done", text: "Lena Fischer moved NW-512 to Done.", category: "notifications" as const },
      { mb: "mbx_family", from: { name: "Jess Moreau", email: "jess@ellis.family" }, subject: "Groceries", text: "Can you pick up oat milk and lemons on the way home?" },
      { mb: "mbx_personal", from: { name: "Parcel Post", email: "tracking@parcelpost.delivery" }, subject: "Your parcel is out for delivery", text: "Estimated delivery today between 12:00 and 16:00.", category: "notifications" as const },
    ];
    const p = pool[Math.floor(this.r() * pool.length)]!;
    return this.deliver({ mailboxId: p.mb, from: p.from, subject: p.subject, text: p.text, category: p.category, notify });
  }

  // ───────────────────────────── search ──

  private tokenMatches(t: ThreadSummary, tok: QueryToken, msgs: Message[]): boolean {
    const v = tok.value.toLowerCase();
    const addrMatch = (a: { name?: string; email: string }) => a.email.toLowerCase().includes(v) || (a.name ?? "").toLowerCase().includes(v);
    const text = () =>
      [t.subject, t.snippet, ...msgs.flatMap((m) => [m.from.name ?? "", m.from.email, ...m.to.map((x) => `${x.name ?? ""} ${x.email}`), this.bodies.get(m.id)?.text ?? "", ...m.attachments.map((a) => a.filename)])].join(" ").toLowerCase();
    const files = () => msgs.flatMap((m) => m.attachments.filter((a) => !a.inline && !/calendar/i.test(a.contentType)));
    const days = (s: string) => {
      const m = /^(\d+)([dwmy])$/.exec(s);
      if (!m) return 0;
      return Number(m[1]) * { d: 1, w: 7, m: 30, y: 365 }[m[2] as "d" | "w" | "m" | "y"];
    };
    const size = (s: string) => {
      const m = /^(\d+(?:\.\d+)?)([kmg]?)b?$/i.exec(s);
      if (!m) return 0;
      return Number(m[1]) * ({ "": 1, k: 1024, m: 1024 ** 2, g: 1024 ** 3 }[m[2]!.toLowerCase() as "" | "k" | "m" | "g"] ?? 1);
    };
    switch (tok.op) {
      case undefined:
        return text().includes(v);
      case "from":
        return msgs.some((m) => addrMatch(m.from));
      case "to":
        return msgs.some((m) => m.to.some(addrMatch));
      case "cc":
        return msgs.some((m) => m.cc.some(addrMatch));
      case "subject":
        return t.subject.toLowerCase().includes(v);
      case "body":
        return msgs.some((m) => (this.bodies.get(m.id)?.text ?? m.snippet).toLowerCase().includes(v));
      case "has":
        if (v === "attachment" || v === "attachments") return t.hasAttachments;
        if (v === "pdf" || v === "document" || v === "spreadsheet" || v === "presentation" || v === "image") return files().some((a) => attachmentKind(a.filename, a.contentType) === v);
        if (v === "invite") return msgs.some((m) => !!m.invite);
        if (v === "link") return msgs.some((m) => (this.bodies.get(m.id)?.html ?? "").includes("<a "));
        return false;
      case "filename":
        return msgs.some((m) => m.attachments.some((a) => a.filename.toLowerCase().includes(v)));
      case "is":
        switch (v) {
          case "unread":
            return t.unreadCount > 0;
          case "read":
            return t.unreadCount === 0;
          case "starred":
          case "flagged":
            return t.flagged;
          case "pinned":
            return t.pinned;
          case "muted":
            return t.muted;
          case "vip":
            return t.isVip;
          case "snoozed":
            return isSnoozed(t, this.now());
          default:
            return false;
        }
      case "in": {
        const builtin = ["inbox", "sent", "archive", "trash", "spam", "all", "starred", "snoozed"];
        if (v === "drafts") return t.draftCount > 0;
        if (builtin.includes(v)) return matchesQuery(t, { view: v as ViewId }, this.ctx()) === true;
        return t.folderIds.some((f) => {
          const folder = this.folders.get(f);
          return folder && (folder.name.toLowerCase() === v || folder.path.toLowerCase() === v);
        });
      }
      case "mailbox":
        return t.mailboxIds.some((id) => this.mailboxes.get(id)?.email.toLowerCase().includes(v));
      case "space": {
        const sp = [...this.spaces.values()].find((s) => s.name.toLowerCase() === v);
        return !!sp && t.mailboxIds.some((m) => sp.mailboxIds.includes(m));
      }
      case "tag":
        return t.tagIds.some((id) => this.tags.get(id)?.name.toLowerCase() === v);
      case "category":
        return t.category === v;
      case "before":
        return t.lastMessageAt < new Date(v).toISOString();
      case "after":
        return t.lastMessageAt >= new Date(v).toISOString();
      case "older_than":
        return Date.parse(t.lastMessageAt) < this.now() - days(v) * 86400_000;
      case "newer_than":
        return Date.parse(t.lastMessageAt) >= this.now() - days(v) * 86400_000;
      case "larger":
        return msgs.some((m) => m.size > size(v));
      case "smaller":
        return msgs.every((m) => m.size < size(v));
      case "list":
        return msgs.some((m) => !!m.listUnsubscribe && domainOf(m.from.email).includes(v));
      default:
        return text().includes(v);
    }
  }

  /** Evaluate a query (AND of terms; OR binds adjacent terms). */
  matchesSearch(t: ThreadSummary, q: string): boolean {
    const tokens = tokenizeQuery(q);
    if (!tokens.length) return true;
    const msgs = this.threadMessages(t.id);
    const clauses: QueryToken[][] = [];
    for (let i = 0; i < tokens.length; i++) {
      const tok = tokens[i]!;
      if (tok.or) continue;
      if (tokens[i - 1]?.or && clauses.length) clauses[clauses.length - 1]!.push(tok);
      else clauses.push([tok]);
    }
    const hasInTerm = tokens.some((tok) => tok.op === "in");
    if (!hasInTerm && (hasRole(t, "trash", this.folders) || hasRole(t, "spam", this.folders))) return false;
    return clauses.every((cl) => cl.some((tok) => this.tokenMatches(t, tok, msgs) !== tok.negated));
  }

  /** The conversations of a saved search (view "saved:<id>"): all matching mail in the scope. */
  private savedMatches(s: Split, scope: { space?: ID; mailbox?: string }): ThreadSummary[] {
    const ctx = this.ctx();
    return this.allSummaries().filter((t) => matchesQuery(t, { view: "search", space: scope.space, mailbox: scope.mailbox }, ctx) !== false && this.matchesSearch(t, s.query ?? ""));
  }

  /** GET /search/top: the best matches, subject hits first, then people, then the rest. */
  private searchTop(q: string, scope: { space?: ID; mailbox?: string }, limit: number): ThreadSummary[] {
    const words = tokenizeQuery(q).filter((tok) => !tok.op && !tok.negated && !tok.or && !/^(and)$/i.test(tok.value)).map((tok) => tok.value.toLowerCase());
    if (!words.length) return [];
    const ctx = this.ctx();
    const scored: Array<{ t: ThreadSummary; score: number }> = [];
    for (const t of this.allSummaries()) {
      if (matchesQuery(t, { view: "search", space: scope.space, mailbox: scope.mailbox }, ctx) === false || !this.matchesSearch(t, q)) continue;
      const subject = t.subject.toLowerCase();
      const people = t.participants.map((p) => `${p.name ?? ""} ${p.email}`).join(" ").toLowerCase();
      let score = 0;
      for (const w of words) score += (subject.includes(w) ? 4 : 0) + (people.includes(w) ? 2 : 0) + (t.snippet.toLowerCase().includes(w) ? 1 : 0);
      scored.push({ t, score });
    }
    return scored
      .sort((a, b) => b.score - a.score || compareThreads(a.t, b.t, "all"))
      .slice(0, limit)
      .map((x) => x.t);
  }

  /**
   * POST /search/server: the providers answer slowly (`serverSearchDelayMs`). Their matches are
   * what the demo stores already. The JMAP mailbox answers with an error, so the UI's note for a
   * mailbox that couldn't be searched can be seen.
   */
  private searchServer(q: string, scope: { space?: ID; mailbox?: string }, limit: number): ServerSearchResult {
    const ctx = this.ctx();
    const ids = queryMailboxIds(scope.mailbox);
    const space = scope.space ? this.spaces.get(scope.space) : undefined;
    const boxes = [...this.mailboxes.values()].filter((mb) => (!ids.length || ids.includes(mb.id)) && (!space || space.mailboxIds.includes(mb.id)));
    const matches = this.allSummaries()
      .filter((t) => matchesQuery(t, { view: "search", space: scope.space, mailbox: scope.mailbox }, ctx) !== false && this.matchesSearch(t, q))
      .sort((a, b) => compareThreads(a, b, "all"));
    const mailboxes: ServerSearchResult["mailboxes"] = boxes.map((mb) => {
      if (mb.provider === "jmap" || mb.status === "auth_error") return { mailboxId: mb.id, status: "failed", error: mb.status === "auth_error" ? "Sign in again to search this mailbox" : "The server took too long to answer" };
      if (mb.provider === "imap" && /pop/i.test(mb.providerLabel)) return { mailboxId: mb.id, status: "unsupported" };
      return { mailboxId: mb.id, status: "searched", matches: matches.filter((t) => t.mailboxIds.includes(mb.id)).length };
    });
    const searched = new Set(mailboxes.filter((m) => m.status === "searched").map((m) => m.mailboxId));
    // Like an old mail the engine never downloaded: the provider finds it, the engine stores it.
    const words = tokenizeQuery(q).filter((tok) => !tok.op && !tok.negated && !tok.or).map((tok) => tok.value);
    const first = mailboxes.find((m) => m.status === "searched");
    let found: ThreadSummary[] = [];
    if (words.length && first) {
      const key = `${first.mailboxId}|${words.join(" ").toLowerCase()}`;
      let tid = this.serverOnly.get(key);
      if (!tid) {
        tid = this.storeOld(first.mailboxId, words.join(" "));
        this.serverOnly.set(key, tid);
      }
      const s = this.summary(tid);
      if (s) found = [s];
      first.matches = (first.matches ?? 0) + 1;
    }
    const known = matches.filter((t) => t.mailboxIds.some((m) => searched.has(m)) && !found.some((f) => f.id === t.id));
    return { threads: [...known, ...found].sort((a, b) => compareThreads(a, b, "all")).slice(0, limit), mailboxes };
  }

  /** Conversations "Search on server" brought in, by mailbox and words (asked again: the same one). */
  private serverOnly = new Map<string, ID>();

  /** Store an archived message from years ago that mentions `words` (what a provider search finds). */
  private storeOld(mailboxId: ID, words: string): ID {
    const mb = this.mailboxes.get(mailboxId)!;
    const tid = this.nid("thr");
    const mid = this.nid("msg");
    const archive = this.folderByRole(mailboxId, "archive") ?? this.folderByRole(mailboxId, "all");
    const date = new Date(this.now() - 3 * 365 * 86400_000);
    const from = { name: "Records Office", email: `records@${domainOf(mb.email)}` };
    const text = `Hi,\n\nDigging this out of the archive: everything we had on ${words} back then, for your files.\n\nBest,\nRecords Office`;
    this.messages.set(mid, {
      id: mid,
      threadId: tid,
      mailboxId,
      folderIds: archive ? [archive.id] : [],
      from,
      to: [{ name: mb.displayName, email: mb.email }],
      cc: [],
      bcc: [],
      replyTo: [],
      subject: `${words.charAt(0).toUpperCase()}${words.slice(1)}: records from ${date.getFullYear()}`,
      date: iso(date.getTime()),
      snippet: text.replace(/\s+/g, " ").slice(0, 160),
      seen: true,
      flagged: false,
      answered: false,
      isDraft: false,
      tagIds: [],
      attachments: [],
      size: 2000 + text.length,
      messageIdHeader: `<${mid}@${domainOf(from.email)}>`,
      references: [],
      warnings: [],
      bodyState: "available",
    });
    this.bodies.set(mid, { html: `<div><p>${text.replace(/</g, "&lt;").replace(/\n\n/g, "</p><p>")}</p></div>`, text, remoteImages: 0, trackers: 0 });
    this.meta.set(tid, { id: tid, pinned: false, muted: false, category: "people", screened: false });
    this.recountFolders();
    this.emitThread(tid);
    return tid;
  }

  /** GET /attachments: every real file (no inline pictures, no invites), newest message first. */
  private attachmentList(q: { get(k: string): string | null }): AttachmentPage {
    const kind = (q.get("kind") ?? "all") as AttachmentKind;
    const from = (q.get("from") ?? "").toLowerCase().trim();
    const name = (q.get("q") ?? "").toLowerCase().trim();
    const limit = Math.max(1, Math.min(200, Number(q.get("limit") ?? 50) || 50));
    const offset = Math.max(0, Number(q.get("cursor") ?? 0) || 0);
    const ids = queryMailboxIds(q.get("mailbox") ?? undefined);
    const space = q.get("space") ? this.spaces.get(q.get("space")!) : undefined;
    const out: AttachmentListItem[] = [];
    const msgs = [...this.messages.values()].filter((m) => !m.isDraft).sort((a, b) => b.date.localeCompare(a.date) || b.id.localeCompare(a.id));
    for (const m of msgs) {
      if (m.folderIds.some((f) => this.roleIs(f, "trash", "spam"))) continue;
      if (ids.length && !ids.includes(m.mailboxId)) continue;
      if (space && !space.mailboxIds.includes(m.mailboxId)) continue;
      if (from && !m.from.email.toLowerCase().includes(from) && !(m.from.name ?? "").toLowerCase().includes(from)) continue;
      for (const a of m.attachments) {
        if (a.inline || /calendar/i.test(a.contentType)) continue;
        const k = attachmentKind(a.filename, a.contentType);
        if (kind !== "all" && k !== kind) continue;
        if (name && !a.filename.toLowerCase().includes(name)) continue;
        out.push({ ...a, kind: k, messageId: m.id, threadId: m.threadId, mailboxId: m.mailboxId, from: m.from, subject: m.subject, date: m.date });
      }
    }
    const page = out.slice(offset, offset + limit);
    return { attachments: page, nextCursor: offset + limit < out.length ? String(offset + limit) : null };
  }

  // ───────────────────────────── counts ──

  counts(scope: { space?: ID; mailbox?: string }): Counts {
    const ctx = this.ctx();
    const all = this.allSummaries();
    const views: Counts["views"] = {};
    const q = (view: ViewId, split?: string): ThreadListQuery => ({ view, space: scope.space, mailbox: scope.mailbox, split });
    for (const v of ["inbox", "starred", "snoozed", "followups", "screener", "spam"] as const) {
      const list = all.filter((t) => matchesQuery(t, q(v), ctx) === true);
      views[v] = { total: list.length, unread: list.filter((t) => t.unreadCount > 0).length };
    }
    const splits: Counts["splits"] = {};
    for (const c of ["people", "notifications", "newsletters"] as const) {
      const list = all.filter((t) => matchesQuery(t, q("inbox", c), ctx) === true);
      splits[c] = { total: list.length, unread: list.filter((t) => t.unreadCount > 0).length };
    }
    for (const s of this.splits.values()) {
      if (s.builtin || !s.query) continue;
      // A saved search counts every matching conversation, like its view; an inbox split its inbox part.
      const list = s.placement === "sidebar" ? this.savedMatches(s, scope) : all.filter((t) => matchesQuery(t, q("inbox"), ctx) === true && this.matchesSearch(t, s.query!));
      splits[s.id] = { total: list.length, unread: list.filter((t) => t.unreadCount > 0).length };
    }
    const mailboxes: Counts["mailboxes"] = {};
    for (const mb of this.mailboxes.values()) {
      mailboxes[mb.id] = { inboxUnread: all.filter((t) => t.mailboxIds.includes(mb.id) && matchesQuery(t, { view: "inbox" }, ctx) && t.unreadCount > 0).length };
    }
    const tags: Counts["tags"] = {};
    for (const tag of this.tags.values()) {
      const list = all.filter((t) => t.tagIds.includes(tag.id));
      tags[tag.id] = { total: list.length, unread: list.filter((t) => t.unreadCount > 0).length };
    }
    return { views, splits, mailboxes, tags };
  }

  // ───────────────────────────── commands ──

  private applyCommand(cmd: Command): CommandResult {
    const forThreads = (ids: ID[], fn: (m: Message) => Message | null) => {
      for (const tid of ids) {
        if (!this.meta.has(tid)) continue;
        for (const m of this.threadMessages(tid)) {
          const next = fn(m);
          if (next) this.messages.set(m.id, next);
          else {
            this.messages.delete(m.id);
            this.emit("message", "delete", m.id);
          }
        }
      }
    };
    const metaPatch = (ids: ID[], patch: (m: ThreadMeta) => void) => {
      for (const tid of ids) {
        const m = this.meta.get(tid);
        if (m) patch(m);
      }
    };
    let touched: ID[] = [];
    switch (cmd.type) {
      case "thread.markRead":
        forThreads(cmd.threadIds, (m) => m);
        for (const tid of cmd.threadIds) {
          const msgs = this.threadMessages(tid);
          msgs.forEach((m, i) => this.messages.set(m.id, { ...m, seen: cmd.read ? true : i === msgs.length - 1 ? false : m.seen }));
        }
        touched = cmd.threadIds;
        break;
      case "thread.flag":
        for (const tid of cmd.threadIds) {
          const msgs = this.threadMessages(tid);
          msgs.forEach((m, i) => this.messages.set(m.id, { ...m, flagged: cmd.flagged ? i === msgs.length - 1 || m.flagged : false }));
        }
        metaPatch(cmd.threadIds, (m) => {
          if (!cmd.flagged) {
            delete m.flagColor;
            delete m.flagDueAt;
            return;
          }
          if (cmd.color !== undefined) m.flagColor = cmd.color;
          if (cmd.dueAt === null) delete m.flagDueAt;
          else if (cmd.dueAt !== undefined) m.flagDueAt = cmd.dueAt;
        });
        touched = cmd.threadIds;
        break;
      case "thread.archive":
        forThreads(cmd.threadIds, (m) => {
          if (!m.folderIds.some((f) => this.roleIs(f, "inbox"))) return m;
          const archive = this.folderByRole(m.mailboxId, "archive");
          const kept = m.folderIds.filter((f) => !this.roleIs(f, "inbox"));
          return { ...m, folderIds: [...new Set(archive ? [...kept, archive.id] : kept)] };
        });
        touched = cmd.threadIds;
        break;
      case "thread.moveToInbox":
        forThreads(cmd.threadIds, (m) => ({ ...m, folderIds: [...new Set(this.moveToInboxFolders(m))] }));
        metaPatch(cmd.threadIds, (m) => {
          m.screened = false;
          delete m.snoozedUntil;
        });
        touched = cmd.threadIds;
        break;
      case "thread.trash":
        forThreads(cmd.threadIds, (m) => {
          const trash = this.folderByRole(m.mailboxId, "trash");
          return { ...m, folderIds: trash ? [trash.id] : [] };
        });
        metaPatch(cmd.threadIds, (m) => {
          m.pinned = false;
        });
        touched = cmd.threadIds;
        break;
      case "thread.spam":
        forThreads(cmd.threadIds, (m) => {
          if (cmd.spam) {
            const spam = this.folderByRole(m.mailboxId, "spam");
            return { ...m, folderIds: spam ? [spam.id] : [] };
          }
          return { ...m, folderIds: this.moveToInboxFolders({ ...m, folderIds: m.folderIds.filter((f) => !this.roleIs(f, "spam")) }) };
        });
        touched = cmd.threadIds;
        break;
      case "thread.delete":
        for (const tid of cmd.threadIds) {
          for (const m of this.threadMessages(tid)) {
            this.messages.delete(m.id);
            this.emit("message", "delete", m.id);
          }
          this.meta.delete(tid);
          this.emit("thread", "delete", tid);
        }
        this.recountFolders();
        return { id: cmd.id, ok: true };
      case "thread.move": {
        const target = this.folders.get(cmd.folderId);
        if (!target) return { id: cmd.id, ok: false, error: { code: "not_found", message: "Folder not found" } };
        this.crossMoved.clear();
        forThreads(cmd.threadIds, (m) => {
          if (m.mailboxId !== target.mailboxId) return this.moveAcross(m, target);
          const kept = m.folderIds.filter((f) => this.roleIs(f, "all", "sent"));
          return { ...m, folderIds: [...new Set([...kept, target.id])] };
        });
        touched = [...cmd.threadIds, ...this.crossMoved];
        this.crossMoved.clear();
        break;
      }
      case "thread.tag":
        forThreads(cmd.threadIds, (m) => ({ ...m, tagIds: cmd.add ? [...new Set([...m.tagIds, cmd.tagId])] : m.tagIds.filter((t) => t !== cmd.tagId) }));
        touched = cmd.threadIds;
        break;
      case "thread.snooze":
        metaPatch(cmd.threadIds, (m) => {
          if (cmd.until) m.snoozedUntil = cmd.until;
          else delete m.snoozedUntil;
        });
        if (!cmd.until) forThreads(cmd.threadIds, (m) => ({ ...m, folderIds: this.moveToInboxFolders(m) }));
        touched = cmd.threadIds;
        break;
      case "thread.color":
        metaPatch(cmd.threadIds, (m) => {
          if (cmd.color === null) delete m.color;
          else m.color = cmd.color;
        });
        touched = cmd.threadIds;
        break;
      case "thread.markSafe":
        forThreads(cmd.threadIds, (m) => {
          if (cmd.safe) {
            if (!m.risk) return m;
            this.dismissedRisk.set(m.id, m.risk);
            const { risk: _r, ...rest } = m;
            return { ...rest, markedSafe: true };
          }
          const risk = this.dismissedRisk.get(m.id);
          if (!risk) return m;
          this.dismissedRisk.delete(m.id);
          const { markedSafe: _s, ...rest } = m;
          return { ...rest, risk };
        });
        for (const tid of cmd.threadIds) this.emitThread(tid);
        return { id: cmd.id, ok: true };
      case "thread.pin":
        metaPatch(cmd.threadIds, (m) => {
          m.pinned = cmd.pinned;
        });
        touched = cmd.threadIds;
        break;
      case "thread.mute":
        metaPatch(cmd.threadIds, (m) => {
          m.muted = cmd.muted;
        });
        touched = cmd.threadIds;
        break;
      case "thread.notifyReplies":
        metaPatch(cmd.threadIds, (m) => {
          if (cmd.notifyReplies) m.notifyReplies = true;
          else delete m.notifyReplies;
        });
        touched = cmd.threadIds;
        break;
      case "thread.reportPhishing": {
        // Like the Hub: Microsoft mailboxes report to Microsoft; elsewhere the newest message is
        // forwarded to the report address when one is set. Either way it moves to Spam.
        let reported = 0;
        let forwarded = 0;
        for (const tid of cmd.threadIds) {
          const msgs = this.threadMessages(tid);
          if (!msgs.length) continue;
          if (this.mailboxes.get(msgs.at(-1)!.mailboxId)?.provider === "microsoft") reported++;
          else if (this.settings.phishingReportAddress) forwarded++;
        }
        forThreads(cmd.threadIds, (m) => {
          const spam = this.folderByRole(m.mailboxId, "spam");
          return { ...m, folderIds: spam ? [spam.id] : [] };
        });
        metaPatch(cmd.threadIds, (m) => {
          m.pinned = false;
        });
        this.recountFolders();
        for (const tid of cmd.threadIds) this.emitThread(tid);
        return { id: cmd.id, ok: true, data: { reported, forwarded } };
      }
      case "thread.followUp":
        metaPatch(cmd.threadIds, (m) => {
          if (cmd.at) m.followUpAt = cmd.at;
          else delete m.followUpAt;
        });
        touched = cmd.threadIds;
        break;
      case "thread.unsubscribe": {
        const last = this.threadMessages(cmd.threadId).at(-1);
        if (!last?.listUnsubscribe) return { id: cmd.id, ok: false, error: { code: "invalid_request", message: "This sender doesn't support unsubscribing" } };
        const lu = last.listUnsubscribe;
        // Like the Hub: one-click, then the sender's page, then the email.
        const data: UnsubscribeResult =
          lu.oneClick && lu.url
            ? { method: "oneclick" }
            : lu.url
              ? { method: "url", url: lu.url }
              : { method: "mailto_sent", to: lu.mailto?.replace(/^mailto:/i, "").split("?")[0] };
        if (data.method !== "url") this.unsubscribed.set(subscriptionKey(last), iso(this.now()));
        return { id: cmd.id, ok: true, data };
      }
      case "message.markRead":
      case "message.flag":
      case "message.trash": {
        const tids = new Set<ID>();
        for (const id of cmd.messageIds) {
          const m = this.messages.get(id);
          if (!m) continue;
          tids.add(m.threadId);
          if (cmd.type === "message.markRead") this.messages.set(id, { ...m, seen: cmd.read });
          else if (cmd.type === "message.flag") this.messages.set(id, { ...m, flagged: cmd.flagged });
          else {
            const trash = this.folderByRole(m.mailboxId, "trash");
            this.messages.delete(id);
            this.emit("message", "delete", id);
            void trash;
          }
        }
        touched = [...tids];
        break;
      }
      case "message.archive":
      case "message.moveToInbox":
      case "message.move":
      case "message.spam": {
        const target = cmd.type === "message.move" ? this.folders.get(cmd.folderId) : undefined;
        if (cmd.type === "message.move" && !target) return { id: cmd.id, ok: false, error: { code: "not_found", message: "Folder not found" } };
        const tids = new Set<ID>();
        for (const id of cmd.messageIds) {
          const m = this.messages.get(id);
          if (!m) continue;
          tids.add(m.threadId);
          let folderIds: ID[];
          if (cmd.type === "message.archive") {
            if (!m.folderIds.some((f) => this.roleIs(f, "inbox"))) continue;
            const archive = this.folderByRole(m.mailboxId, "archive");
            const kept = m.folderIds.filter((f) => !this.roleIs(f, "inbox"));
            folderIds = archive ? [...kept, archive.id] : kept;
          } else if (cmd.type === "message.moveToInbox") folderIds = this.moveToInboxFolders(m);
          else if (cmd.type === "message.spam") {
            const spam = this.folderByRole(m.mailboxId, "spam");
            folderIds = cmd.spam ? (spam ? [spam.id] : []) : this.moveToInboxFolders({ ...m, folderIds: m.folderIds.filter((f) => !this.roleIs(f, "spam")) });
          } else {
            if (target!.mailboxId !== m.mailboxId) continue;
            folderIds = [...m.folderIds.filter((f) => this.roleIs(f, "all", "sent")), target!.id];
          }
          this.setFolders(m, folderIds);
        }
        touched = [...tids];
        break;
      }
      case "view.empty": {
        const role = cmd.view === "trash" ? "trash" : "spam";
        const only = cmd.mailbox ? cmd.mailbox.split(",") : null;
        let count = 0;
        for (const s of this.allSummaries()) {
          if (only && !s.mailboxIds.some((m) => only.includes(m))) continue;
          if (!s.folderIds.some((f) => this.roleIs(f, role))) continue;
          count++;
          for (const m of this.threadMessages(s.id)) {
            if (!m.folderIds.some((f) => this.roleIs(f, role))) continue;
            this.messages.delete(m.id);
            this.emit("message", "delete", m.id);
          }
          if (!this.threadMessages(s.id).length) {
            this.meta.delete(s.id);
            this.emit("thread", "delete", s.id);
          } else touched.push(s.id);
        }
        this.recountFolders();
        for (const tid of touched) this.emitThread(tid);
        return { id: cmd.id, ok: true, data: { count } };
      }
      case "folder.markAllRead": {
        const tids = new Set<ID>();
        const messageIds: ID[] = [];
        for (const m of this.messages.values()) {
          if (m.folderIds.includes(cmd.folderId) && !m.seen) {
            this.messages.set(m.id, { ...m, seen: true });
            tids.add(m.threadId);
            messageIds.push(m.id);
          }
        }
        touched = [...tids];
        this.recountFolders();
        for (const tid of touched) this.emitThread(tid);
        return { id: cmd.id, ok: true, data: { messageIds } };
      }
      case "view.markAllRead": {
        const q = { view: cmd.view, split: cmd.split, space: cmd.space, mailbox: cmd.mailbox } as ThreadListQuery;
        const tids = this.allSummaries().filter((t) => t.unreadCount > 0 && matchesQuery(t, q, this.ctx()) === true).map((t) => t.id);
        const inbox = cmd.view === "inbox" || cmd.view === "screener";
        const folder = cmd.view.startsWith("folder:") ? cmd.view.slice(7) : null;
        const messageIds: ID[] = [];
        for (const tid of tids) {
          for (const m of this.threadMessages(tid)) {
            if (m.seen) continue;
            if (inbox && !m.folderIds.some((f) => this.roleIs(f, "inbox"))) continue;
            if (folder && !m.folderIds.includes(folder)) continue;
            this.messages.set(m.id, { ...m, seen: true });
            messageIds.push(m.id);
          }
        }
        touched = tids;
        this.recountFolders();
        for (const tid of touched) this.emitThread(tid);
        return { id: cmd.id, ok: true, data: { messageIds } };
      }
      case "sender.vip":
      case "sender.block":
      case "sender.allowImages":
      case "sender.screen": {
        let c = this.contactFor(cmd.email);
        if (!c) {
          c = { id: this.nid("cnt"), emails: [cmd.email], vip: false, blocked: false, allowImages: false, screening: "none", messageCount: 0, sentCount: 0 };
        }
        if (cmd.type === "sender.vip") c = { ...c, vip: cmd.vip };
        else if (cmd.type === "sender.block") c = { ...c, blocked: cmd.blocked };
        else if (cmd.type === "sender.allowImages") c = { ...c, allowImages: cmd.allow };
        else c = { ...c, screening: cmd.decision === "allow" ? "allowed" : "blocked" };
        this.contacts.set(c.id, c);
        this.emit("contact", "upsert", c.id, c);
        const email = cmd.email.toLowerCase();
        for (const s of this.allSummaries()) {
          if (!s.participants.some((p) => p.email.toLowerCase() === email)) continue;
          if (cmd.type === "sender.screen" && s.screened) {
            const meta = this.meta.get(s.id)!;
            meta.screened = false;
            if (cmd.decision === "block") {
              forThreads([s.id], (m) => {
                const spam = this.folderByRole(m.mailboxId, "spam");
                return { ...m, folderIds: spam ? [spam.id] : [] };
              });
            }
          }
          touched.push(s.id);
        }
        break;
      }
      case "invite.respond": {
        const m = this.messages.get(cmd.messageId);
        if (!m?.invite) return { id: cmd.id, ok: false, error: { code: "not_found", message: "Invitation not found" } };
        this.messages.set(m.id, { ...m, invite: { ...m.invite, myStatus: cmd.response } });
        this.emitThread(m.threadId);
        return { id: cmd.id, ok: true, data: respondResult(this.mailboxes.get(m.mailboxId), m.invite, cmd.response, cmd.sendResponse !== false) };
      }
      case "invite.propose": {
        const m = this.messages.get(cmd.messageId);
        if (!m?.invite) return { id: cmd.id, ok: false, error: { code: "not_found", message: "Invitation not found" } };
        if (!(Date.parse(cmd.end) > Date.parse(cmd.start))) return { id: cmd.id, ok: false, error: { code: "invalid_request", message: "The end must be after the start" } };
        const mb = this.mailboxes.get(m.mailboxId);
        if (mb && m.invite.organizer?.email.toLowerCase() === mb.email.toLowerCase()) return { id: cmd.id, ok: false, error: { code: "invalid_request", message: "You organised this event: change it in your calendar" } };
        const status = cmd.response ?? "tentative";
        this.messages.set(m.id, { ...m, invite: { ...m.invite, myStatus: status } });
        this.emitThread(m.threadId);
        return { id: cmd.id, ok: true, data: { ...respondResult(mb, m.invite, status), sent: true } };
      }
      case "invite.removeEvent": {
        const m = this.messages.get(cmd.messageId);
        if (!m?.invite) return { id: cmd.id, ok: false, error: { code: "not_found", message: "Invitation not found" } };
        if (m.invite.method !== "CANCEL") return { id: cmd.id, ok: false, error: { code: "invalid_request", message: "Only a canceled event can be removed" } };
        return { id: cmd.id, ok: true, data: removeEventResult(this.mailboxes.get(m.mailboxId)) };
      }
    }
    this.recountFolders();
    for (const tid of new Set(touched)) this.emitThread(tid);
    return { id: cmd.id, ok: true };
  }

  // ───────────────────────────── compose ──

  private draftFromInput(input: DraftInput, existing?: Draft): Draft {
    const now = iso(this.now());
    const attachments = (input.attachmentIds ?? []).map((id) => this.uploads.get(id)?.upload ?? existing?.attachments.find((a) => a.id === id)).filter((x): x is Upload => !!x);
    const { attachmentIds: _a, ...rest } = input;
    let threadId = existing?.threadId;
    const ref = input.inReplyToMessageId ?? input.forwardOfMessageId;
    if (!threadId && input.inReplyToMessageId && ref) threadId = this.messages.get(ref)?.threadId;
    return {
      ...rest,
      id: existing?.id ?? input.id ?? this.nid("drf"),
      threadId,
      attachments,
      createdAt: existing?.createdAt ?? now,
      updatedAt: now,
      lastDeviceId: this.device.id,
    };
  }

  /** PUT /drafts/{id}: a `baseUpdatedAt` older than another device's save is a conflict. */
  private updateDraft(d: Draft, B: Record<string, unknown>): Draft {
    const base = B.baseUpdatedAt as string | undefined;
    if (base && base < d.updatedAt && d.lastDeviceId !== this.device.id) throw new HttpError(409, "conflict", "This draft was edited on another device", { draft: d });
    const { baseUpdatedAt: _b, ...input } = B;
    const next = this.draftFromInput(input as unknown as DraftInput, d);
    this.drafts.set(d.id, next);
    this.emit("draft", "upsert", d.id, next);
    return next;
  }

  private performSend(item: OutboxItem): void {
    const reaction = (item as OutboxItem & { reaction?: { messageId: ID; emoji: string } }).reaction;
    if (reaction) return this.sendReaction(item, reaction);
    const draft = this.drafts.get(item.draftId);
    if (!draft) {
      const next = { ...item, status: "failed" as const, error: "Draft is missing" };
      this.outbox.set(item.id, next);
      this.emit("outbox", "upsert", item.id, next);
      return;
    }
    const identity = this.identities.get(draft.identityId ?? "") ?? [...this.identities.values()][0]!;
    const usable = [...this.certificates.values()].some((c) => !this.certificateNow(c).expired && c.emails.some((e) => e.toLowerCase() === identity.email.toLowerCase()));
    if (draft.sign === true && !usable) {
      // Mail is never sent unsigned when signing was asked for.
      const next = { ...item, status: "failed" as const, error: `There is no certificate for ${identity.email}. Add one in Settings, or turn signing off for this message.` };
      this.outbox.set(item.id, next);
      this.emit("outbox", "upsert", item.id, next);
      return;
    }
    const sent = this.folderByRole(identity.mailboxId, "sent");
    const all = this.folderByRole(identity.mailboxId, "all");
    const replyTo = draft.inReplyToMessageId ? this.messages.get(draft.inReplyToMessageId) : undefined;
    const tid = replyTo?.threadId ?? draft.threadId ?? this.nid("thr");
    const mid = this.nid("msg");
    const text = draft.text ?? htmlToText(draft.html);
    const msg: Message = {
      id: mid,
      threadId: tid,
      mailboxId: identity.mailboxId,
      folderIds: [sent?.id, all?.id, ...(replyTo ? replyTo.folderIds.filter((f) => this.roleIs(f, "inbox", "archive", "custom")) : [])].filter((x): x is ID => !!x),
      from: { name: identity.name, email: identity.email },
      to: draft.to,
      cc: draft.cc,
      bcc: draft.bcc,
      replyTo: [],
      subject: draft.subject || "(no subject)",
      date: iso(this.now()),
      snippet: text.replace(/\s+/g, " ").slice(0, 160),
      seen: true,
      flagged: false,
      answered: false,
      isDraft: false,
      tagIds: [],
      attachments: draft.attachments.map((u) => ({ id: u.id, filename: u.filename, contentType: u.contentType, size: u.size, inline: !!u.contentId, contentId: u.contentId })),
      size: 2000 + draft.html.length,
      messageIdHeader: `<${mid}@${domainOf(identity.email)}>`,
      inReplyTo: replyTo?.messageIdHeader,
      references: replyTo ? [...replyTo.references, replyTo.messageIdHeader] : [],
      warnings: [],
      bodyState: "available",
    };
    for (const u of draft.attachments) {
      const up = this.uploads.get(u.id);
      if (up) this.attachmentData.set(u.id, { contentType: u.contentType, kind: u.contentType.startsWith("image/") ? "image" : "text", seed: 1, filename: u.filename });
    }
    this.messages.set(mid, msg);
    const sentHtml = draft.plainText ? `<pre style="white-space:pre-wrap;font:inherit">${text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;")}</pre>` : draft.html;
    this.bodies.set(mid, { html: sentHtml, text, remoteImages: 0, trackers: 0 });
    if (!this.meta.has(tid)) this.meta.set(tid, { id: tid, pinned: false, muted: false, category: "people", screened: false });
    this.drafts.delete(draft.id);
    this.emit("draft", "delete", draft.id);
    const next: OutboxItem = { ...item, status: "sent", sentMessageId: mid };
    this.outbox.set(item.id, next);
    this.emit("outbox", "upsert", item.id, next);
    this.recountFolders();
    this.emitThread(tid);
    const followUpAt = (item as OutboxItem & { followUpAt?: string }).followUpAt;
    if (followUpAt) {
      const meta = this.meta.get(tid)!;
      meta.followUpAt = followUpAt;
      this.emitThread(tid, false);
    }
    // Send and archive: the conversation it replies to or forwards leaves the inbox.
    const ref = draft.inReplyToMessageId ?? draft.forwardOfMessageId;
    const refThread = ref ? this.messages.get(ref)?.threadId : undefined;
    if (item.archive && refThread) this.applyCommand({ id: this.nid("cmd"), type: "thread.archive", threadIds: [refThread] });
  }

  private prefill(mode: "reply" | "replyAll" | "forward", messageId: ID, plainText = false): DraftInput {
    const m = this.messages.get(messageId);
    if (!m) throw new HttpError(404, "not_found", "Message not found");
    const me = this.myEmails();
    const identity =
      [...this.identities.values()].find((i) => [...m.to, ...m.cc].some((a) => a.email.toLowerCase() === i.email.toLowerCase())) ??
      [...this.identities.values()].find((i) => i.mailboxId === m.mailboxId && i.isDefault) ??
      [...this.identities.values()][0];
    const fromMe = me.has(m.from.email.toLowerCase());
    const replyTargets = m.replyTo.length ? m.replyTo : fromMe ? m.to : [m.from];
    let to = mode === "forward" ? [] : replyTargets;
    let cc: typeof m.cc = [];
    if (mode === "replyAll") {
      const all = [...m.to, ...m.cc].filter((a) => !me.has(a.email.toLowerCase()) && !to.some((t) => t.email === a.email));
      cc = all;
    }
    to = to.filter((a) => !me.has(a.email.toLowerCase()) || fromMe);
    const body = this.bodies.get(m.id);
    const date = new Date(m.date).toLocaleString("en", { dateStyle: "medium", timeStyle: "short" });
    const esc = (t: string) => t.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
    const person = (a: { name?: string; email: string }) => (a.name && a.name.toLowerCase() !== a.email.toLowerCase() ? `${a.name} <${a.email}>` : a.email);
    const people = (l: { name?: string; email: string }[]) => l.map(person).join(", ");
    const quoted = body?.html ?? "";
    // Same shapes as the Hub's prefill (hub/internal/mail/compose/prefill.go).
    const quoteBlock =
      mode === "forward"
        ? `<div class="mc-forward">---------- Forwarded message ---------<br>\nFrom: ${esc(person(m.from))}<br>\nDate: ${esc(date)}<br>\nSubject: ${esc(m.subject)}<br>\n${m.to.length ? `To: ${esc(people(m.to))}<br>\n` : ""}${m.cc.length ? `Cc: ${esc(people(m.cc))}<br>\n` : ""}<br>\n${quoted}\n</div>`
        : `<div class="mc-quote">\n<div class="mc-attribution">${esc(`On ${date}, ${person(m.from)} wrote:`)}</div>\n<blockquote type="cite" style="margin:0 0 0 .8ex;border-left:1px solid #ccc;padding-left:1ex">\n${quoted}\n</blockquote>\n</div>`;
    // The reply signature (or a "none" marker, so sending adds none), above or below the quote.
    const replySig = identity ? signatureFor(identity, mode) : "";
    const signatureBlock = !identity ? "" : replySig.trim() ? `<div class="mc-signature" data-mc-signature="${esc(identity.id)}">${replySig}</div>\n` : `<span data-mc-signature="none"></span>\n`;
    const below = identity?.signaturePlacement === "below";
    const subjectBase = m.subject.replace(/^(re|fwd?):\s*/i, "");
    // Plain text (COMPOSE-HTML.md §7), in the Hub's layout: empty line, "-- " signature, quote.
    const plainSig = plainSignature(identity?.signatureHtml);
    const original = body?.text || htmlToText(quoted);
    const plainQuote =
      mode === "forward"
        ? `---------- Forwarded message ---------\nFrom: ${person(m.from)}\nDate: ${date}\nSubject: ${m.subject}\n${m.to.length ? `To: ${people(m.to)}\n` : ""}${m.cc.length ? `Cc: ${people(m.cc)}\n` : ""}\n${original}\n`
        : `On ${date}, ${person(m.from)} wrote:\n${quotePlainLines(original)}\n`;
    return {
      identityId: identity?.id ?? null,
      to,
      cc,
      bcc: [],
      subject: mode === "forward" ? `Fwd: ${subjectBase}` : `Re: ${subjectBase}`,
      html: plainText ? "" : below ? `<p><br></p>\n${quoteBlock}\n${signatureBlock.trim()}` : `<p><br></p>\n${signatureBlock}${quoteBlock}`,
      ...(plainText ? { plainText: true, text: `\n\n${plainSig ? `${plainSig}\n\n` : ""}${plainQuote}` } : {}),
      attachmentIds: [],
      replyMode: mode,
      inReplyToMessageId: mode === "forward" ? undefined : m.id,
      forwardOfMessageId: mode === "forward" ? m.id : undefined,
      includeOriginalAttachments: mode === "forward" ? true : undefined,
    };
  }

  private renderBody(m: Message, remote: "load" | "block" | undefined): MessageBody {
    const rec = this.bodies.get(m.id) ?? { html: "", text: "", remoteImages: 0, trackers: 0 };
    const contact = this.contactFor(m.from.email);
    const allow = remote === "load" || (remote !== "block" && (this.settings.remoteImages === "allow" || (this.settings.remoteImages === "known" && !!contact?.allowImages)));
    let html = rec.html;
    let n = 0;
    if (rec.remoteImages > 0) {
      html = html.replace(/<img([^>]*?)src="https:\/\/[^"]+"([^>]*)>/g, (_all, a: string, b: string) => {
        const tracker = /data-tracker/.test(a + b);
        n++;
        if (tracker) return "";
        if (!allow) return "";
        return `<img${a}src="${demoImageDataUri(n * 97 + m.id.length, "#7a6a58")}"${b}>`;
      });
    }
    return {
      messageId: m.id,
      html: markLinks(html),
      text: rec.text,
      remoteContent: rec.remoteImages === 0 ? "none" : allow ? "loaded" : "blocked",
      trackersBlocked: rec.trackers,
      ...(rec.quoteLine !== undefined ? { quoteLine: rec.quoteLine } : {}),
      ...(rec.signature ? { signature: rec.signature } : {}),
      ...(rec.trackerNames?.length ? { trackers: rec.trackerNames } : {}),
      ...(rec.linksCleaned && this.settings.stripLinkTracking !== false ? { linksCleaned: rec.linksCleaned } : {}),
      ...(this.readReceipts.has(m.id) && this.settings.readReceipts !== "never" ? { readReceipt: { ...this.readReceipts.get(m.id)! } } : {}),
    };
  }

  /** GET /messages/{id}/body?format=text: the text part only, like the Hub. */
  private renderTextBody(m: Message): MessageBody {
    const rec = this.bodies.get(m.id);
    const text = rec?.text || htmlToText(rec?.html ?? "");
    const quoteLine = rec?.quoteLine ?? textQuoteLine(text) ?? undefined;
    return { messageId: m.id, text, remoteContent: "none", trackersBlocked: 0, ...(quoteLine !== undefined ? { quoteLine } : {}), ...(rec?.signature ? { signature: rec.signature } : {}) };
  }

  /** GET /messages/{id}/headers: plausible Authentication-Results for the demo. */
  private renderHeaders(m: Message): MessageHeaders {
    const domain = domainOf(m.from.email);
    const phish = m.warnings.some((w) => w.kind === "link_mismatch" || w.kind === "lookalike_domain" || w.kind === "auth_failed");
    const freemail = /gmail\.com|icloud\.com|outlook\.com|proton\.me|fastmail/.test(domain);
    const bulk = !!m.listUnsubscribe;
    const origin: MessageHeaders["origin"] = phish
      ? { mailedBy: domain, spf: "softfail", dkim: "none", dmarc: "fail", encrypted: false, returnPath: `bounce@${domain}` }
      : {
          mailedBy: bulk ? `bounces.${domain}` : domain,
          signedBy: domain,
          spf: "pass",
          dkim: "pass",
          dmarc: freemail || !bulk ? "pass" : "pass",
          encrypted: true,
          returnPath: bulk ? `bounce-8812@bounces.${domain}` : m.from.email,
          ...(bulk ? { listId: `<news.${domain}>` } : {}),
          mailer: freemail ? undefined : "Microsoft Outlook 16.0",
        };
    const ar = `mx.demo.example; spf=${origin.spf} smtp.mailfrom=${origin.mailedBy}; dkim=${origin.dkim}${origin.signedBy ? ` header.d=${origin.signedBy}` : ""}; dmarc=${origin.dmarc} header.from=${domain}`;
    return {
      origin,
      headers: [
        { name: "Authentication-Results", value: ar },
        { name: "Received", value: `from mail.${domain} by mx.demo.example with ESMTP${origin.encrypted ? "S (TLS1.3)" : ""}; ${new Date(m.date).toUTCString()}` },
        { name: "From", value: `${m.from.name ?? ""} <${m.from.email}>` },
        { name: "To", value: m.to.map((a) => a.email).join(", ") },
        { name: "Subject", value: m.subject },
        { name: "Date", value: new Date(m.date).toUTCString() },
        { name: "Message-ID", value: m.messageIdHeader },
      ],
    };
  }

  /** The raw message the demo hands out for "View source" and "Download .eml". */
  private rawMessage(m: Message): string {
    const b = this.bodies.get(m.id);
    return `From: ${m.from.name ?? ""} <${m.from.email}>\r\nTo: ${m.to.map((a) => a.email).join(", ")}\r\nSubject: ${m.subject}\r\nDate: ${new Date(m.date).toUTCString()}\r\nMessage-ID: ${m.messageIdHeader}\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n${b?.html ?? ""}`;
  }

  private attachmentBlob(id: ID): { blob: Blob; type: string } | null {
    const up = this.uploads.get(id);
    if (up) return { blob: up.blob, type: up.upload.contentType };
    const a = this.attachmentData.get(id);
    if (!a) return null;
    if (a.kind === "image") {
      const svg = demoImageSvg(a.seed, ["#e0623f", "#4b63e6", "#169873", "#c98a06"][a.seed % 4]!, 1200, 800);
      return { blob: makeBlob(svg, "image/svg+xml"), type: "image/svg+xml" };
    }
    if (a.kind === "pdf") return { blob: makeBlob(minimalPdf(a.filename), "application/pdf"), type: "application/pdf" };
    if (a.kind === "eml") {
      const e = this.embedded.get(id);
      const raw = e ? `From: ${e.from.name ?? ""} <${e.from.email}>\r\nTo: ${e.to.map((x) => x.email).join(", ")}\r\nSubject: ${e.subject}\r\nDate: ${e.date ? new Date(e.date).toUTCString() : ""}\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n${e.text ?? ""}` : "";
      return { blob: makeBlob(raw, "message/rfc822"), type: "message/rfc822" };
    }
    if (a.kind === "file") return { blob: makeBlob(`Demo file: ${a.filename}\n`, a.contentType), type: a.contentType };
    if (!/calendar/i.test(a.contentType)) return { blob: makeBlob(`${a.filename}\n\nA demo file.\n`, a.contentType), type: a.contentType };
    return { blob: makeBlob(`BEGIN:VCALENDAR\nVERSION:2.0\nEND:VCALENDAR\n`, a.contentType), type: a.contentType };
  }

  // ───────────────────────────── auth helpers ──

  private requireAuth(): User {
    const u = this.user;
    if (!u) throw new HttpError(401, "unauthorized", "Sign in to continue");
    return u;
  }

  private signIn(userId: ID, client: ClientKind, deviceName?: string): AuthResult {
    this.currentUserId = userId;
    const u = this.users.get(userId)!.user;
    if (deviceName) this.device = { ...this.device, name: deviceName, client };
    this.devices = [this.device, ...this.devices.filter((d) => d.id !== this.device.id)];
    this.securityEvents.unshift({ id: this.nid("sev"), kind: "login", at: iso(this.now()), deviceName: this.device.name, ip: "127.0.0.1" });
    const result: AuthResult = { user: u, device: this.device };
    if (client === "ios" || client === "android") result.token = `tok_${this.nid("s")}`;
    return result;
  }

  private bootstrap(): Bootstrap {
    const user = this.requireAuth();
    return clone({
      cursor: this.seq,
      serverTime: iso(this.now()),
      hub: this.info(),
      user,
      device: this.device,
      settings: { account: this.settings, device: this.deviceSettings },
      mailboxes: [...this.mailboxes.values()],
      folders: [...this.folders.values()],
      identities: [...this.identities.values()],
      signatures: this.library(),
      spaces: [...this.spaces.values()],
      tags: [...this.tags.values()],
      rules: [...this.rules.values()],
      splits: [...this.splits.values()],
      templates: [...this.templates.values()],
      drafts: [...this.drafts.values()],
      outbox: [...this.outbox.values()],
      // Direct-mode control plane. The demo also keeps pin/mute on threads and decisions on
      // contacts, so these only hold what was written through /marks and /senders.
      marks: [...this.marks.values()],
      senders: [...this.senders.values()],
      folderPrefs: [...this.folders.values()].map((f) => this.folderPref(f)),
    });
  }

  private discover(email: string): DiscoverResult {
    const domain = domainOf(email);
    if (!domain) throw new HttpError(400, "invalid_request", "Enter a full email address");
    if (/^(gmail|googlemail)\.com$/.test(domain))
      return {
        email,
        provider: "gmail",
        providerLabel: "Gmail",
        authMethods: ["oauth", "password"],
        imap: { host: "imap.gmail.com", port: 993, security: "tls" },
        smtp: { host: "smtp.gmail.com", port: 465, security: "tls" },
        appPasswordUrl: "https://myaccount.google.com/apppasswords",
        help: "Signing in with Google is easiest. An app password also works if you use 2-Step Verification.",
      };
    if (/^(outlook|hotmail|live|msn)\.[a-z.]+$/.test(domain) || domain === "northwind.studio")
      return { email, provider: "microsoft", providerLabel: "Outlook", authMethods: ["oauth_device"], help: "You'll confirm access on Microsoft's website with a short code." };
    if (/^(icloud|me|mac)\.com$/.test(domain))
      return {
        email,
        provider: "imap",
        providerLabel: "iCloud",
        authMethods: ["password"],
        imap: { host: "imap.mail.me.com", port: 993, security: "tls" },
        smtp: { host: "smtp.mail.me.com", port: 587, security: "starttls" },
        appPasswordUrl: "https://account.apple.com/account/manage/section/security",
        usernameHint: email,
        guideUrl: "https://docs.posternmail.app/providers/icloud/",
        help: "iCloud needs an app-specific password. Create one under Sign-In and Security → App-Specific Passwords.",
      };
    if (/^(web|gmx)\.(de|net|at|ch)$/.test(domain)) {
      const web = domain === "web.de";
      const name = web ? "WEB.DE" : "GMX";
      return {
        email,
        provider: "imap",
        providerLabel: name,
        authMethods: ["password"],
        imap: { host: web ? "imap.web.de" : "imap.gmx.net", port: 993, security: "tls" },
        smtp: { host: web ? "smtp.web.de" : "mail.gmx.net", port: 587, security: "starttls" },
        guideUrl: web ? "https://hilfe.web.de/pop-imap/einschalten.html" : "https://hilfe.gmx.net/pop-imap/einschalten.html",
        usernameHint: email,
        help: `${name} only lets other mail apps in once you allow it: sign in at ${web ? "web.de" : "gmx.net"}, open E-Mail-Einstellungen → POP3/IMAP and switch on “POP3- und IMAP-Zugriff erlauben”; it only counts once you have solved the security question there. With two-factor authentication, also create an app password (Account verwalten → Login & Sicherheit → App-Passwörter) and use it here.`,
      };
    }
    if (/^yahoo\.[a-z.]+$/.test(domain))
      return {
        email,
        provider: "imap",
        providerLabel: "Yahoo",
        authMethods: ["password"],
        imap: { host: "imap.mail.yahoo.com", port: 993, security: "tls" },
        smtp: { host: "smtp.mail.yahoo.com", port: 465, security: "tls" },
        appPasswordUrl: "https://login.yahoo.com/account/security/app-passwords",
        help: "Yahoo needs an app password. Generate one in Account Security.",
      };
    if (/^(fastmail\.(com|fm)|ellis\.family)$/.test(domain))
      return {
        email,
        provider: "jmap",
        providerLabel: "Fastmail",
        authMethods: ["token", "password"],
        jmapSessionUrl: "https://api.fastmail.com/jmap/session",
        imap: { host: "imap.fastmail.com", port: 993, security: "tls" },
        smtp: { host: "smtp.fastmail.com", port: 465, security: "tls" },
        appPasswordUrl: "https://app.fastmail.com/settings/security/tokens",
        help: "Create an API token with Mail access (or an app password for IMAP).",
      };
    return {
      email,
      provider: "imap",
      providerLabel: "IMAP",
      authMethods: ["password"],
      imap: { host: `imap.${domain}`, port: 993, security: "tls" },
      smtp: { host: `smtp.${domain}`, port: 587, security: "starttls" },
      help: "We guessed your server settings. Check them under Advanced if signing in fails.",
    };
  }

  private addMailbox(email: string, provider: Mailbox["provider"], label: string, displayName?: string, extra: Partial<Mailbox> = {}): Mailbox {
    const palette = ["#d9467a", "#8b5cf6", "#0ea5a4", "#d97706", "#2563eb"];
    const mb: Mailbox = {
      id: this.nid("mbx"),
      email,
      displayName: displayName ?? this.user?.name ?? email,
      provider,
      providerLabel: label,
      color: palette[this.mailboxes.size % palette.length]!,
      status: "backfilling",
      backfill: { done: false, progress: 0.04 },
      notify: "default",
      sound: "default",
      sortOrder: this.mailboxes.size,
      createdAt: iso(this.now()),
      folderDelete: provider === "gmail" ? "keep" : "trash",
      ...(provider === "gmail" || provider === "microsoft" ? { calendar: "available" as const, mailSettings: "available" as const } : {}),
      ...extra,
    };
    this.mailboxes.set(mb.id, mb);
    this.emit("mailbox", "upsert", mb.id, mb);
    for (const [name, role] of [
      ["Inbox", "inbox"],
      ["Sent", "sent"],
      ["Drafts", "drafts"],
      ["Archive", "archive"],
      ["Trash", "trash"],
      ["Spam", "spam"],
    ] as Array<[string, FolderRole]>) {
      const f: Folder = { id: this.nid("fld"), mailboxId: mb.id, name, path: name, role, selectable: true, unreadCount: 0, totalCount: 0, favorite: false, hidden: false, sortOrder: this.folders.size };
      this.folders.set(f.id, f);
      this.emit("folder", "upsert", f.id, f);
    }
    const ident: Identity = { id: this.nid("idn"), mailboxId: mb.id, email, name: mb.displayName, signatureHtml: "", isDefault: true, sortOrder: this.identities.size };
    this.identities.set(ident.id, ident);
    this.emit("identity", "upsert", ident.id, ident);
    this.securityEvents.unshift({ id: this.nid("sev"), kind: "mailbox_added", at: iso(this.now()), detail: email, deviceName: this.device.name });
    if (!this.timers.length) this.startTimers(false);
    setTimeout(() => {
      if (!this.mailboxes.has(mb.id)) return;
      this.deliver({ mailboxId: mb.id, from: { name: "Welcome", email: `hello@${domainOf(email) || "example.com"}` }, subject: `${label} is connected`, text: `Your ${label} mailbox is now syncing through your Hub. Older mail continues to download in the background.`, category: "notifications" });
    }, 1500);
    return mb;
  }

  // ───────────────────────────── crud helper ──

  private library(): LibrarySignature[] {
    return [...this.signatures.values()].sort((a, b) => a.sortOrder - b.sortOrder);
  }

  private saveSignature(sg: LibrarySignature): void {
    this.signatures.set(sg.id, sg);
    this.emit("signature", "upsert", sg.id, sg);
  }

  /** The addresses that hold one of `ids`, brought up to date (signature_library.go). */
  private refreshSignatures(ids: ReadonlySet<ID>, skip?: ID): void {
    for (const cur of [...this.identities.values()]) {
      if (cur.id === skip || !cur.signatures?.some((s) => ids.has(s.id))) continue;
      const next = this.withSignatures(cur, cur.signatures.map((s) => s.id), cur.signatureNewId ?? "", cur.signatureReplyId ?? "");
      this.identities.set(next.id, next);
      this.emit("identity", "upsert", next.id, next);
    }
  }

  private withSignatures(i: Identity, held: string[], newId: string, replyId: string): Identity {
    const ids = [...new Set([...held, newId, replyId])].filter((id) => this.signatures.has(id));
    const signatures = ids.map((id) => this.signatures.get(id)!).map(({ id, name, html }) => ({ id, name, html }));
    const pick = (id: string) => (ids.includes(id) ? id : "");
    const html = (id: string) => this.signatures.get(id)?.html ?? "";
    return { ...i, signatures, signatureNewId: pick(newId), signatureReplyId: pick(replyId), signatureHtml: html(pick(newId)), signatureReplyHtml: html(pick(replyId)) };
  }

  private signatureRoute(method: string, id: ID | undefined, b: Partial<SignatureInput>): Resp {
    if (method === "GET" && !id) return { status: 200, body: { signatures: this.library() } };
    const name = (v: string | undefined) => v?.trim().slice(0, 60) || "Signature";
    if (method === "POST" && !id) {
      const prev = b.id ? this.signatures.get(b.id) : undefined;
      if (prev) return { status: 200, body: prev };
      if (this.signatures.size >= 100) throw new HttpError(400, "invalid_request", "You can have at most 100 signatures");
      const sg: LibrarySignature = { id: b.id ?? this.nid("sig"), name: name(b.name), html: b.html ?? "", sortOrder: b.sortOrder ?? Math.max(-1, ...this.library().map((s) => s.sortOrder)) + 1, updatedAt: iso(this.now()) };
      this.saveSignature(sg);
      return { status: 200, body: sg };
    }
    const cur = id ? this.signatures.get(id) : undefined;
    if (method === "DELETE" && id) {
      if (cur) {
        this.signatures.delete(id);
        this.emit("signature", "delete", id);
        this.refreshSignatures(new Set([id]));
      }
      return { status: 204 };
    }
    if (method !== "PATCH" || !cur) throw new HttpError(404, "not_found", "Signature not found");
    const next: LibrarySignature = { ...cur, ...(b.name !== undefined ? { name: name(b.name) } : {}), ...(b.html !== undefined ? { html: b.html } : {}), ...(b.sortOrder !== undefined ? { sortOrder: b.sortOrder } : {}), updatedAt: iso(this.now()) };
    this.saveSignature(next);
    this.refreshSignatures(new Set([next.id]));
    return { status: 200, body: next };
  }

  /** PATCH /identities/{id} as the Hub does it (org.go identityInput.apply): signatures and which one is for what. */
  private patchIdentity(id: ID, b: Partial<Identity>): Resp {
    const cur = this.identities.get(id);
    if (!cur) throw new HttpError(404, "not_found", "Not found");
    const next: Identity = { ...cur };
    if (b.name !== undefined) next.name = b.name;
    if (b.replyTo !== undefined) next.replyTo = b.replyTo || undefined;
    if (b.isDefault !== undefined) next.isDefault = b.isDefault;
    if (b.sortOrder !== undefined) next.sortOrder = b.sortOrder;
    let held = (cur.signatures ?? []).map((s) => s.id);
    let newId = cur.signatureNewId ?? "";
    let replyId = cur.signatureReplyId ?? "";
    const changed = new Set<ID>();
    const write = (id: string, sg: { name: string; html: string }) => {
      const prev = this.signatures.get(id);
      if (prev && prev.name === sg.name && prev.html === sg.html) return;
      this.saveSignature({ id, ...sg, sortOrder: prev?.sortOrder ?? this.signatures.size, updatedAt: iso(this.now()) });
      changed.add(id);
    };
    if (b.signatures) {
      if (b.signatures.length > 20) throw new HttpError(400, "invalid_request", "An address can have at most 20 signatures");
      const seen = new Set<string>();
      held = b.signatures.map((sg, n) => {
        if (!/^[a-z0-9_]{1,40}$/.test(sg.id) || seen.has(sg.id)) throw new HttpError(400, "invalid_request", `Invalid or repeated signature id "${sg.id}"`);
        seen.add(sg.id);
        write(sg.id, { name: sg.name.trim().slice(0, 60) || `Signature ${n + 1}`, html: sg.html });
        return sg.id;
      });
    } else if (b.signatureHtml !== undefined) {
      // An older client edits the new-mail signature.
      const prev = this.signatures.get(newId);
      if (!b.signatureHtml) newId = "";
      else if (prev) write(newId, { name: prev.name, html: b.signatureHtml });
      else {
        newId = `sig_${this.nid("s").replace(/[^a-z0-9]/g, "")}`;
        write(newId, { name: "Signature", html: b.signatureHtml });
        replyId ||= newId;
        held.push(newId);
      }
    }
    newId = b.signatureNewId ?? newId;
    replyId = b.signatureReplyId ?? replyId;
    for (const ref of [newId, replyId]) {
      if (ref && !(b.signatures ? held.includes(ref) : this.signatures.has(ref))) throw new HttpError(400, "invalid_request", "That signature doesn't exist");
    }
    if (b.signaturePlacement !== undefined) {
      if (b.signaturePlacement !== "above" && b.signaturePlacement !== "below") throw new HttpError(400, "invalid_request", "signaturePlacement must be above or below");
      next.signaturePlacement = b.signaturePlacement;
    }
    const out = this.withSignatures(next, held, newId, replyId);
    this.identities.set(id, out);
    this.emit("identity", "upsert", id, out);
    this.refreshSignatures(changed, id);
    return { status: 200, body: out };
  }

  // ───────────────────────────── rules: run and import ──

  /** POST /rules/{id}/run: a Quick Step on conversations or messages, or "Run on folder". */
  private runRule(id: ID, req: RuleRunRequest): RuleRunResult {
    const rule = this.rules.get(id);
    if (!rule) throw new HttpError(404, "not_found", "Rule or folder not found");
    const picks = [req.threadIds?.length, req.messageIds?.length, req.folderId].filter(Boolean).length;
    if (picks !== 1) throw new HttpError(400, "invalid_request", "Choose conversations (threadIds), messages (messageIds) or a folder (folderId)");
    let threadIds: ID[];
    let notRun: string[] = [];
    if (req.folderId) {
      const folder = this.folders.get(req.folderId);
      if (!folder) throw new HttpError(404, "not_found", "Rule or folder not found");
      if (rule.mailboxIds.length && !rule.mailboxIds.includes(folder.mailboxId)) throw new HttpError(400, "invalid_request", "This rule doesn't run on the mailbox of that folder");
      const scope = new Set([folder.id]);
      if (req.includeSubfolders) for (const f of this.folders.values()) if (f.mailboxId === folder.mailboxId && f.path.startsWith(`${folder.path}/`)) scope.add(f.id);
      const summaries = new Map(this.allSummaries().map((t) => [t.id, t]));
      const hits = new Set<ID>();
      for (const m of this.messages.values()) {
        if (m.isDraft || !m.folderIds.some((f) => scope.has(f)) || hits.has(m.threadId)) continue;
        const t = summaries.get(m.threadId);
        if (rule.query.trim() && (!t || !this.matchesSearch(t, rule.query))) continue;
        if (evaluateRule(rule, m) === true) hits.add(m.threadId);
      }
      threadIds = [...hits];
      notRun = notRunOnExisting(rule);
    } else if (req.messageIds?.length) {
      threadIds = [...new Set(req.messageIds.map((mid) => this.messages.get(mid)?.threadId).filter((x): x is ID => !!x))];
    } else {
      threadIds = req.threadIds!.filter((tid) => this.meta.has(tid));
    }
    const simulated = rule.mode === "test";
    const cmds: Array<Record<string, unknown>> = [];
    const a = rule.actions ?? {};
    const summaries: Array<{ action: RuleActivity["action"]; summary: string }> = [];
    if (a.markRead) cmds.push({ type: "thread.markRead", read: true }), summaries.push({ action: "markRead", summary: "Mark as read" });
    if (a.flag) cmds.push({ type: "thread.flag", flagged: true }), summaries.push({ action: "flag", summary: "Flag" });
    if (a.color !== undefined) cmds.push({ type: "thread.color", color: a.color }), summaries.push({ action: "color" as RuleActivity["action"], summary: `Color ${COLOR_WORDS[a.color]}` });
    for (const tagId of a.addTagIds ?? []) cmds.push({ type: "thread.tag", tagId, add: true }), summaries.push({ action: "addTag", summary: `Add tag ${this.tags.get(tagId)?.name ?? tagId}` });
    for (const st of rule.steps ?? []) {
      if (st.type === "markUnread") cmds.push({ type: "thread.markRead", read: false }), summaries.push({ action: "markUnread", summary: "Mark as unread" });
      else if (st.type === "unflag") cmds.push({ type: "thread.flag", flagged: false }), summaries.push({ action: "unflag", summary: "Clear flag" });
      else if (st.type === "delete" && !st.permanent) cmds.push({ type: "thread.trash" }), summaries.push({ action: "delete", summary: "Move to Trash" });
    }
    if (a.moveToFolderId) cmds.push({ type: "thread.move", folderId: a.moveToFolderId }), summaries.push({ action: "move", summary: "Move to folder" });
    else if (a.archive) cmds.push({ type: "thread.archive" }), summaries.push({ action: "archive", summary: "Archive" });
    else if (a.trash) cmds.push({ type: "thread.trash" }), summaries.push({ action: "trash", summary: "Move to Trash" });
    else if (a.spam) cmds.push({ type: "thread.spam", spam: true }), summaries.push({ action: "spam", summary: "Move to Spam" });
    const now = this.now();
    const entries: RuleActivity[] = [];
    for (const tid of threadIds) {
      const msgs = this.threadMessages(tid);
      const m = msgs[msgs.length - 1];
      if (!m) continue;
      for (const x of summaries) {
        entries.push({
          id: `rac_${(4e9 + (now % 1e9)).toString(36)}${(++this.idn).toString(36)}`,
          ruleId: rule.id,
          ruleName: rule.name,
          mode: rule.mode,
          trigger: "manual",
          mailboxId: m.mailboxId,
          messageId: m.id,
          threadId: tid,
          messageIdHeader: m.messageIdHeader,
          subject: m.subject,
          from: m.from.email,
          action: x.action,
          summary: x.summary,
          outcome: simulated ? "simulated" : "done",
          undoable: !simulated,
          createdAt: iso(now),
        });
      }
    }
    this.ruleData.activity = [...entries.reverse(), ...this.ruleData.activity];
    if (!simulated && threadIds.length) {
      for (const c of cmds) this.applyCommand({ id: this.nid("cmd"), threadIds, ...c } as unknown as Command);
    }
    const next = { ...rule, matchCount: rule.matchCount + threadIds.length, ...(threadIds.length ? { lastMatchedAt: iso(now) } : {}) };
    this.rules.set(rule.id, next);
    this.emit("rule", "upsert", rule.id, next);
    return { matched: threadIds.length, ...(simulated ? { simulated: true } : {}), ...(notRun.length ? { notRun } : {}) };
  }

  /** POST /rules/import (see ./extras). */
  private importRules(req: RuleImportRequest) {
    return importRules(req, {
      mailboxes: [...this.mailboxes.values()],
      folders: [...this.folders.values()],
      error: (st, code, msg) => new HttpError(st, code, msg),
      applySignature: (email, html) => {
        const idn = [...this.identities.values()].find((i) => i.email.toLowerCase() === email.toLowerCase() && !i.signatureHtml.trim());
        if (!idn) return false;
        const next = { ...idn, signatureHtml: html };
        this.identities.set(idn.id, next);
        this.emit("identity", "upsert", idn.id, next);
        return true;
      },
      createFolder: (mailboxId, path) => {
        const name = path.split("/").pop() || path;
        const f: Folder = { id: this.nid("fld"), mailboxId, name, path, role: "custom", selectable: true, unreadCount: 0, totalCount: 0, favorite: false, hidden: false, sortOrder: this.folders.size };
        this.folders.set(f.id, f);
        this.emit("folder", "upsert", f.id, f);
        return f.id;
      },
      createRule: (input) => {
        const rule: Rule = { ...input, conditions: input.conditions ?? [], exceptions: input.exceptions ?? [], match: input.match ?? "all", mode: "test", steps: input.steps ?? [], id: this.nid("rul"), matchCount: 0, createdAt: iso(this.now()), sortOrder: this.rules.size };
        this.rules.set(rule.id, rule);
        this.emit("rule", "upsert", rule.id, rule);
        return rule;
      },
    });
  }

  private crud<T extends { id: ID; sortOrder?: number }>(
    map: Map<ID, T>,
    entity: EntityName,
    method: string,
    id: ID | undefined,
    body: unknown,
    prefix: string,
    listKey: string,
  ): Resp {
    if (method === "GET" && !id) return { status: 200, body: { [listKey]: [...map.values()] } };
    if (method === "POST" && !id) {
      const wanted = this.clientId(body, prefix);
      // Offline-first creates carry a client id; a repeated create returns the existing entity.
      const prev = wanted ? map.get(wanted) : undefined;
      if (prev) return { status: 200, body: prev };
      const item = { sortOrder: map.size, ...(body as object), id: wanted ?? this.nid(prefix) } as T;
      map.set(item.id, item);
      this.emit(entity, "upsert", item.id, item);
      return { status: 200, body: item };
    }
    const existing = id ? map.get(id) : undefined;
    if (!existing) throw new HttpError(404, "not_found", "Not found");
    if (method === "PATCH") {
      const next = { ...existing, ...(body as object), id: existing.id };
      map.set(existing.id, next);
      this.emit(entity, "upsert", existing.id, next);
      return { status: 200, body: next };
    }
    if (method === "DELETE") {
      map.delete(existing.id);
      this.emit(entity, "delete", existing.id);
      return { status: 204 };
    }
    if (method === "GET") return { status: 200, body: existing };
    throw new HttpError(405, "invalid_request", "Method not allowed");
  }

  /** A client-generated id from a create body ("tag_…"), when it has the right prefix. */
  private clientId(body: unknown, prefix: string): ID | undefined {
    const id = (body as { id?: unknown } | null)?.id;
    return typeof id === "string" && id.startsWith(`${prefix}_`) && id.length > prefix.length + 1 ? id : undefined;
  }

  // ───────────────────────────── signing certificates ──

  private certificateNow(c: SmimeCertificate): SmimeCertificate {
    return { ...c, expired: Date.parse(c.notAfter) < this.now() };
  }

  /**
   * The demo takes any file with any password (an empty one is "wrong"). The certificate is for
   * the address written in the file, if there is one, else for the default address.
   */
  private addCertificate(data: string, password: string): SmimeCertificate {
    let text = "";
    try {
      text = atob(data);
    } catch {
      /* not base64: refused below */
    }
    if (!text) throw new HttpError(400, "invalid_request", "This isn't a certificate file Postern can read. Choose the .p12 or .pfx file that contains your private key.");
    if (!password) throw new HttpError(400, "invalid_request", "That password doesn't open this certificate file.");
    const identities = [...this.identities.values()];
    const own = identities.find((i) => i.isDefault) ?? identities[0];
    const email = /[\w.+-]+@[\w-]+(\.[\w-]+)+/.exec(text)?.[0] ?? own?.email ?? "you@example.com";
    for (const c of [...this.certificates.values()]) if (c.emails.some((e) => e.toLowerCase() === email.toLowerCase())) this.certificates.delete(c.id);
    const cert: SmimeCertificate = {
      id: this.nid("smime"),
      emails: [email],
      name: identities.find((i) => i.email.toLowerCase() === email.toLowerCase())?.name || email,
      issuer: "Demo Certificate Authority",
      notBefore: iso(this.now() - 86_400_000),
      notAfter: iso(this.now() + 365 * 86_400_000),
      expired: false,
      signByDefault: true,
      fingerprint: Array.from({ length: 32 }, (_, i) => ((text.charCodeAt(i % text.length) + i) % 256).toString(16).padStart(2, "0")).join(""),
    };
    this.certificates.set(cert.id, cert);
    return cert;
  }

  // ───────────────────────────── folder management ──

  /** Like the Hub: a single name, no separators. */
  private folderName(raw: unknown): string {
    const name = typeof raw === "string" ? raw.trim() : "";
    if (!name) throw new HttpError(400, "invalid_request", "Enter a folder name");
    if (name.length > 200) throw new HttpError(400, "invalid_request", "That folder name is too long");
    if (/[\r\n\t/\\]/.test(name)) throw new HttpError(400, "invalid_request", "A folder name can't contain / or \\");
    return name;
  }

  /** Folders go at the top, under custom folders and (not on Gmail) under the inbox. */
  private folderParent(mailboxId: ID, parentId: unknown): Folder | undefined {
    if (parentId === undefined || parentId === null || parentId === "") return undefined;
    const parent = this.folders.get(String(parentId));
    if (!parent || parent.mailboxId !== mailboxId) throw new HttpError(400, "invalid_request", "That parent folder isn't in this mailbox");
    const labels = this.mailboxes.get(mailboxId)?.provider === "gmail";
    if (!(parent.role === "custom" || (parent.role === "inbox" && !labels))) throw new HttpError(400, "invalid_request", "Folders can't go inside that folder");
    return parent;
  }

  private folderClash(mailboxId: ID, parentId: ID | undefined, name: string, except?: ID): void {
    for (const f of this.folders.values()) {
      if (f.id !== except && f.mailboxId === mailboxId && (f.parentId ?? undefined) === parentId && f.name.toLowerCase() === name.toLowerCase())
        throw new HttpError(409, "conflict", "There's already a folder with that name here");
    }
  }

  /** The folder and every folder below it. */
  private folderSubtree(root: Folder): Folder[] {
    const out = [root];
    const ids = new Set([root.id]);
    for (let grew = true; grew; ) {
      grew = false;
      for (const f of this.folders.values()) {
        if (!ids.has(f.id) && f.parentId && ids.has(f.parentId)) {
          ids.add(f.id);
          out.push(f);
          grew = true;
        }
      }
    }
    return out;
  }

  private customFolder(id: ID, verb: string): Folder {
    const f = this.folders.get(id);
    if (!f) throw new HttpError(404, "not_found", "Folder not found");
    if (f.role !== "custom") throw new HttpError(400, "invalid_request", `System folders can't be ${verb}`);
    return f;
  }

  private createFolder(B: Record<string, unknown>): Folder {
    const mailboxId = String(B.mailboxId ?? "");
    if (!this.mailboxes.has(mailboxId)) throw new HttpError(404, "not_found", "Mailbox not found");
    const name = this.folderName(B.name);
    const parent = this.folderParent(mailboxId, B.parentId);
    this.folderClash(mailboxId, parent?.id, name);
    const f: Folder = {
      id: this.nid("fld"),
      mailboxId,
      name,
      path: parent ? `${parent.path}/${name}` : name,
      parentId: parent?.id,
      role: "custom",
      selectable: true,
      unreadCount: 0,
      totalCount: 0,
      favorite: false,
      hidden: false,
      sortOrder: this.folders.size,
    };
    this.folders.set(f.id, f);
    this.emit("folder", "upsert", f.id, f);
    return f;
  }

  /**
   * PUT /folders/{id}: rename and/or move with the subfolders. Gmail labels and Outlook folders
   * keep their ids; the other demo mailboxes behave like IMAP, where the id follows the path: the
   * folder and its subfolders come back with new ids (old ones deleted in the feed).
   */
  private renameFolder(id: ID, B: Record<string, unknown>): Folder {
    const f = this.customFolder(id, "renamed or moved");
    const name = "name" in B && B.name !== undefined ? this.folderName(B.name) : f.name;
    const parent = "parentId" in B ? this.folderParent(f.mailboxId, B.parentId) : f.parentId ? this.folders.get(f.parentId) : undefined;
    const subtree = this.folderSubtree(f);
    if (parent && subtree.some((x) => x.id === parent.id)) throw new HttpError(400, "invalid_request", "A folder can't go inside itself");
    this.folderClash(f.mailboxId, parent?.id, name, f.id);
    const provider = this.mailboxes.get(f.mailboxId)?.provider;
    const stable = provider === "gmail" || provider === "microsoft";
    const newId = new Map<ID, ID>(subtree.map((x) => [x.id, stable ? x.id : this.nid("fld")]));
    const newPath = new Map<ID, string>();
    newPath.set(f.id, parent ? `${parent.path}/${name}` : name);
    // Subtree order is parents before children.
    for (const x of subtree.slice(1)) newPath.set(x.id, `${newPath.get(x.parentId!)}/${x.name}`);
    const out: Folder[] = [];
    for (const x of subtree) {
      const next: Folder = { ...x, id: newId.get(x.id)!, path: newPath.get(x.id)!, ...(x.id === f.id ? { name, parentId: parent?.id } : { parentId: newId.get(x.parentId!) }) };
      if (next.parentId === undefined) delete next.parentId;
      if (!stable) {
        this.folders.delete(x.id);
        this.emit("folder", "delete", x.id);
      }
      out.push(next);
    }
    for (const next of out) {
      this.folders.set(next.id, next);
      this.emit("folder", "upsert", next.id, next);
    }
    if (!stable) {
      const touched = new Set<ID>();
      for (const m of this.messages.values()) {
        if (!m.folderIds.some((x) => newId.has(x))) continue;
        this.messages.set(m.id, { ...m, folderIds: m.folderIds.map((x) => newId.get(x) ?? x) });
        touched.add(m.threadId);
      }
      for (const tid of touched) this.emitThread(tid);
    }
    return out[0]!;
  }

  /** DELETE /folders/{id}: the folder and its subfolders; the mail goes as Mailbox.folderDelete says. */
  private deleteFolder(id: ID): DeleteFolderResult {
    const f = this.customFolder(id, "deleted");
    const subtree = this.folderSubtree(f);
    const gone = new Set(subtree.map((x) => x.id));
    const keep = this.mailboxes.get(f.mailboxId)?.folderDelete === "keep";
    const trash = this.folderByRole(f.mailboxId, "trash");
    const touched = new Set<ID>();
    for (const m of this.messages.values()) {
      if (!m.folderIds.some((x) => gone.has(x))) continue;
      const rest = m.folderIds.filter((x) => !gone.has(x));
      // Gmail: only the label goes. Elsewhere the mail of the folder moves to the trash.
      const folderIds = keep ? rest : [...rest.filter((x) => this.roleIs(x, "all")), ...(trash ? [trash.id] : [])];
      this.messages.set(m.id, { ...m, folderIds: [...new Set(folderIds)] });
      touched.add(m.threadId);
    }
    for (const x of subtree) {
      this.folders.delete(x.id);
      this.emit("folder", "delete", x.id);
    }
    this.recountFolders();
    for (const tid of touched) this.emitThread(tid);
    return { deletedIds: [...gone] };
  }

  /** thread.move to a folder of another mailbox: each message is copied there, the original goes to its trash. */
  private moveAcross(m: Message, target: Folder): Message {
    const all = this.folderByRole(target.mailboxId, "all");
    const tid = `${m.threadId}_${target.mailboxId}`;
    if (!this.meta.has(tid)) {
      const meta = this.meta.get(m.threadId);
      this.meta.set(tid, { id: tid, pinned: false, muted: false, category: meta?.category ?? "people", screened: false });
    }
    const copy: Message = { ...m, id: this.nid("msg"), threadId: tid, mailboxId: target.mailboxId, folderIds: [target.id, ...(all ? [all.id] : [])], tagIds: [] };
    this.messages.set(copy.id, copy);
    const body = this.bodies.get(m.id);
    if (body) this.bodies.set(copy.id, body);
    this.crossMoved.add(tid);
    const trash = this.folderByRole(m.mailboxId, "trash");
    return { ...m, folderIds: trash ? [trash.id] : [] };
  }

  /** Threads that received cross-mailbox copies during the current command. */
  private crossMoved = new Set<ID>();

  // ───────────────────────────── direct mode (control plane) ──

  private folderPref(f: Folder): FolderPref {
    return { id: f.id, mailboxId: f.mailboxId, favorite: f.favorite, hidden: f.hidden, sortOrder: f.sortOrder, ...(f.notify !== undefined ? { notify: f.notify } : {}) };
  }

  /** Demo ids: deterministic, prefix + 26 base32-ish chars (the Hub uses sha256). */
  private stableId(prefix: string, key: string): ID {
    let h1 = 0x811c9dc5;
    let h2 = 0x01000193;
    for (let i = 0; i < key.length; i++) {
      const c = key.charCodeAt(i);
      h1 = Math.imul(h1 ^ c, 16777619) >>> 0;
      h2 = Math.imul(h2 ^ c, 2246822519) >>> 0;
    }
    const raw = (h1.toString(32) + h2.toString(32) + (h1 ^ h2).toString(32)).padEnd(26, "0").slice(0, 26);
    return `${prefix}_${raw}`;
  }

  private applyMarks(updates: MarkUpdate[]): Mark[] {
    const out: Mark[] = [];
    const touched = new Set<ID>();
    for (const u of updates) {
      for (const raw of u.messageIdHeaders ?? []) {
        const header = normalizeMessageIdHeader(raw);
        if (!header) continue;
        const id = this.stableId("mrk", header);
        const prev = this.marks.get(id) ?? { id, messageIdHeader: header, pinned: false, muted: false, screened: false, updatedAt: iso(this.now()) };
        const next: Mark = { ...prev, updatedAt: iso(this.now()) };
        if (u.pinned !== undefined) next.pinned = u.pinned;
        if (u.muted !== undefined) next.muted = u.muted;
        if (u.notifyReplies !== undefined) {
          if (u.notifyReplies) next.notifyReplies = true;
          else delete next.notifyReplies;
        }
        if (u.screened !== undefined) next.screened = u.screened;
        if (u.snoozedUntil !== undefined) {
          if (u.snoozedUntil === null) delete next.snoozedUntil;
          else next.snoozedUntil = u.snoozedUntil;
        }
        if (u.followUpAt !== undefined) {
          if (u.followUpAt === null) {
            delete next.followUpAt;
            delete next.followUpSetAt;
          } else {
            next.followUpAt = u.followUpAt;
            next.followUpSetAt = iso(this.now());
          }
        }
        const empty = !next.pinned && !next.muted && !next.notifyReplies && !next.screened && !next.snoozedUntil && !next.followUpAt;
        if (empty) {
          if (this.marks.delete(id)) this.emit("mark", "delete", id);
        } else {
          this.marks.set(id, next);
          this.emit("mark", "upsert", id, next);
        }
        out.push(next);
        // Keep the demo's server-computed thread state in step.
        for (const m of this.messages.values()) {
          if (normalizeMessageIdHeader(m.messageIdHeader) !== header) continue;
          const meta = this.meta.get(m.threadId);
          if (!meta) continue;
          if (u.pinned !== undefined) meta.pinned = u.pinned;
          if (u.muted !== undefined) meta.muted = u.muted;
          if (u.notifyReplies !== undefined) meta.notifyReplies = u.notifyReplies || undefined;
          if (u.screened !== undefined) meta.screened = u.screened;
          if (u.snoozedUntil !== undefined) meta.snoozedUntil = u.snoozedUntil ?? undefined;
          if (u.followUpAt !== undefined) meta.followUpAt = u.followUpAt ?? undefined;
          touched.add(m.threadId);
        }
      }
    }
    for (const tid of touched) this.emitThread(tid, false);
    return out;
  }

  private applySender(u: SenderUpdate): Sender {
    const email = String(u.email ?? "").trim().toLowerCase();
    if (!email.includes("@")) throw new HttpError(400, "invalid_request", "email is required");
    const id = this.stableId("snd", email);
    const prev = this.senders.get(id) ?? { id, email, vip: false, blocked: false, allowImages: false, screening: "none" as const, updatedAt: iso(this.now()) };
    const next: Sender = {
      ...prev,
      ...(u.vip !== undefined ? { vip: u.vip } : {}),
      ...(u.blocked !== undefined ? { blocked: u.blocked } : {}),
      ...(u.allowImages !== undefined ? { allowImages: u.allowImages } : {}),
      ...(u.screening !== undefined ? { screening: u.screening } : {}),
      updatedAt: iso(this.now()),
    };
    this.senders.set(id, next);
    this.emit("sender", "upsert", id, next);
    return next;
  }

  // ───────────────────────────── router ──

  private async handle(req: TransportRequest): Promise<Resp> {
    const { pathname, query: q } = parseUrl(req.url);
    const path = pathname.replace(/^\/api\/v1/, "");
    const method = req.method;
    this.requests.push({ method, path, query: q.raw });
    for (const f of this.failures) {
      if (f.times <= 0 || !f.match({ method, path, query: q })) continue;
      f.times--;
      throw new HttpError(f.status, f.code, "Simulated failure");
    }
    if (method !== "GET" && !req.headers["X-MC-Client"]) throw new HttpError(403, "csrf", "Missing X-MC-Client header");
    let body: unknown;
    if (typeof req.body === "string") body = JSON.parse(req.body);
    else body = req.body;
    const B = body as Record<string, unknown>;
    const seg = path.split("/").filter(Boolean);
    const ok = (b?: unknown): Resp => (b === undefined ? { status: 204 } : { status: 200, body: b });

    // ── public
    if (path === "/info" && method === "GET") return ok(this.info());
    if (this.engineMode && !this.hubOnline) {
      if (HUB_ONLY.some((re) => re.test(path))) throw new HttpError(503, "provider_error", "Your Hub can't be reached right now. This works again once it's back.");
      if (method !== "GET" && WRITE_BEHIND.some((re) => re.test(path))) this.queueForHub();
      if (method === "POST" && path === "/commands") this.queueForHub(((B.commands as Command[]) ?? []).filter((c) => HUB_OWNED_COMMANDS.has(c.type)).length);
    }
    if (path === "/setup" && method === "POST") {
      if (!this.hub.setupRequired) throw new HttpError(409, "conflict", "This Hub is already set up");
      const pw = String(B.password ?? "");
      if (pw.length < 10) throw new HttpError(400, "invalid_request", "Use at least 10 characters for your password");
      const user: User = { id: "usr_admin", email: String(B.email), name: String(B.name), role: "admin", totpEnabled: false, passkeyCount: 0, createdAt: iso(this.now()) };
      this.users.set(user.id, { user, password: pw });
      if (B.hubName) this.hub = { ...this.hub, name: String(B.hubName) };
      this.hub = { ...this.hub, setupRequired: false };
      this.splits.set("people", { id: "people", name: "People", builtin: true, enabled: true, sortOrder: 0 });
      this.splits.set("notifications", { id: "notifications", name: "Notifications", builtin: true, enabled: true, sortOrder: 1 });
      this.splits.set("newsletters", { id: "newsletters", name: "Newsletters", builtin: true, enabled: true, sortOrder: 2 });
      return ok(this.signIn(user.id, (B.client as ClientKind) ?? "web", B.deviceName as string | undefined));
    }
    if (path === "/auth/login" && method === "POST") {
      if (this.hub.setupRequired) throw new HttpError(409, "setup_required", "Finish setting up this Hub first");
      const email = String(B.email ?? "").toLowerCase();
      const rec = [...this.users.values()].find((u) => u.user.email.toLowerCase() === email);
      if (!rec || (B.password !== rec.password && B.password !== "demo")) throw new HttpError(401, "unauthorized", "That email and password don't match");
      if (rec.user.totpEnabled && !B.totp && !B.recoveryCode) throw new HttpError(401, "totp_required", "Enter the code from your authenticator app");
      if (B.totp && !/^\d{6}$/.test(String(B.totp))) throw new HttpError(401, "totp_required", "That code isn't right. Try the newest one.");
      return ok(this.signIn(rec.user.id, (B.client as ClientKind) ?? "web", B.deviceName as string | undefined));
    }
    if (path === "/auth/passkeys/login/begin" && method === "POST") throw new HttpError(422, "not_configured", "Passkeys aren't available in the demo");
    if (path === "/auth/passkeys/login/finish" && method === "POST") throw new HttpError(422, "not_configured", "Passkeys aren't available in the demo");
    if (path === "/auth/app-token" && method === "POST") {
      const first = [...this.users.keys()][0];
      if (!first) throw new HttpError(401, "unauthorized", "Invalid code");
      return ok(this.signIn(first, "ios", "Phone"));
    }
    if (seg[0] === "auth" && seg[1] === "invites" && seg[2] && method === "GET") {
      const inv = [...this.invites.values()].find((i) => i.code === decodeURIComponent(seg[2]!) && !i.usedAt);
      return ok({ valid: !!inv, email: inv?.email, hubName: this.hub.name });
    }
    if (path === "/auth/register" && method === "POST") {
      const inv = [...this.invites.values()].find((i) => i.code === B.inviteCode && !i.usedAt);
      if (!inv) throw new HttpError(400, "invalid_request", "This invite has expired or was already used");
      if (String(B.password ?? "").length < 10) throw new HttpError(400, "invalid_request", "Use at least 10 characters for your password");
      const user: User = { id: this.nid("usr"), email: String(B.email), name: String(B.name), role: inv.role, totpEnabled: false, passkeyCount: 0, createdAt: iso(this.now()) };
      this.users.set(user.id, { user, password: String(B.password) });
      this.invites.set(inv.id, { ...inv, usedAt: iso(this.now()) });
      return ok(this.signIn(user.id, (B.client as ClientKind) ?? "web", B.deviceName as string | undefined));
    }
    if (path === "/pairing/claim" && method === "POST") {
      const code = String(B.code ?? "").toUpperCase();
      if (!this.pairingCodes.has(code)) throw new HttpError(404, "not_found", "That code isn't valid or has expired");
      const claimId = this.nid("pcl");
      const expiresAt = iso(this.now() + 5 * 60_000);
      const pollToken = this.nid("ptk");
      this.pairingClaims.set(claimId, { code, status: "pending", deviceName: String(B.deviceName ?? "New device"), client: (B.client as ClientKind) ?? "web", pollToken, expiresAt });
      setTimeout(() => this.broadcast({ type: "pairing.request", claimId, deviceName: String(B.deviceName ?? "New device"), client: (B.client as ClientKind) ?? "web", expiresAt }), 300);
      return ok({ claimId, pollToken, expiresAt });
    }
    if (seg[0] === "pairing" && seg[1] === "claims" && seg[2] && method === "GET") {
      const c = this.pairingClaims.get(seg[2]);
      if (!c || c.pollToken !== q.get("pollToken")) throw new HttpError(404, "not_found", "Unknown pairing request");
      if (c.status === "approved") {
        const first = [...this.users.keys()][0]!;
        return ok({ status: "approved", auth: this.signIn(first, c.client, c.deviceName) });
      }
      return ok({ status: c.status });
    }
    if (path === "/auth/oidc/start") throw new HttpError(422, "not_configured", "Single sign-on isn't available in the demo");

    // ── everything below requires a session
    const user = this.requireAuth();

    if (path === "/auth/logout" && method === "POST") {
      this.currentUserId = null;
      for (const s of [...this.sockets]) s.serverClose();
      return ok();
    }
    if (path === "/auth/session" && method === "GET") return ok({ user, device: this.device });
    if (path === "/auth/app-code" && method === "POST") {
      // The real Hub hands the code over only in the redirect answering a form post to `action`.
      return ok({ ticket: this.nid("apt"), action: "/api/v1/auth/app-code/redirect" });
    }
    if (path === "/pairing" && method === "POST") {
      const code = `${Math.random().toString(36).slice(2, 6)}-${Math.random().toString(36).slice(2, 6)}`.toUpperCase();
      this.pairingCodes.set(code, iso(this.now() + 5 * 60_000));
      const base = this.hub.publicUrl ?? "https://hub.local";
      return ok({ code, expiresAt: iso(this.now() + 5 * 60_000), url: `${base}/pair#${code}`, qr: `postern://pair?hub=${encodeURIComponent(base)}&code=${code}` });
    }
    if (seg[0] === "pairing" && seg[1] === "claims" && seg[2] && (seg[3] === "approve" || seg[3] === "deny") && method === "POST") {
      const c = this.pairingClaims.get(seg[2]);
      if (!c) throw new HttpError(404, "not_found", "Unknown pairing request");
      c.status = seg[3] === "approve" ? "approved" : "denied";
      this.broadcast({ type: "pairing.open", claimIds: [...this.pairingClaims].filter(([, x]) => x.status === "pending").map(([id]) => id) });
      if (c.status === "approved") {
        const d: Device = { id: this.nid("dev"), name: c.deviceName, client: c.client, platform: c.client, createdAt: iso(this.now()), lastSeenAt: iso(this.now()), current: false, pushEnabled: false };
        this.devices.push(d);
        this.emit("device", "upsert", d.id, d);
      }
      return ok();
    }

    // account
    if (path === "/account" && method === "PATCH") {
      const next = { ...user, ...(B as Partial<User>), id: user.id, role: user.role };
      this.users.get(user.id)!.user = next;
      this.emit("user", "upsert", user.id, next);
      return ok(next);
    }
    if (path === "/account" && method === "DELETE") {
      this.users.delete(user.id);
      this.currentUserId = null;
      return ok();
    }
    if (path === "/account/password" && method === "POST") {
      const rec = this.users.get(user.id)!;
      if (B.currentPassword !== rec.password && B.currentPassword !== "demo") throw new HttpError(400, "invalid_request", "Your current password isn't right");
      if (String(B.newPassword ?? "").length < 10) throw new HttpError(400, "invalid_request", "Use at least 10 characters");
      rec.password = String(B.newPassword);
      this.securityEvents.unshift({ id: this.nid("sev"), kind: "password_changed", at: iso(this.now()), deviceName: this.device.name });
      return ok();
    }
    if (path === "/account/totp/setup" && method === "POST") {
      const secret = "JBSWY3DPEHPK3PXP";
      return ok({ secret, otpauthUrl: `otpauth://totp/${encodeURIComponent(this.hub.name)}:${encodeURIComponent(user.email)}?secret=${secret}&issuer=${encodeURIComponent(this.hub.name)}` });
    }
    if (path === "/account/totp/enable" && method === "POST") {
      if (!/^\d{6}$/.test(String(B.code ?? ""))) throw new HttpError(400, "invalid_request", "Enter the 6-digit code from your app");
      const next = { ...user, totpEnabled: true };
      this.users.get(user.id)!.user = next;
      this.emit("user", "upsert", user.id, next);
      return ok({ recoveryCodes: Array.from({ length: 10 }, () => `${Math.random().toString(36).slice(2, 6)}-${Math.random().toString(36).slice(2, 6)}`) });
    }
    if (path === "/account/totp/disable" && method === "POST") {
      const next = { ...user, totpEnabled: false };
      this.users.get(user.id)!.user = next;
      this.emit("user", "upsert", user.id, next);
      return ok();
    }
    if (path === "/account/passkeys" && method === "GET") return ok({ passkeys: this.passkeys });
    if (path === "/account/passkeys/register/begin") throw new HttpError(422, "not_configured", "Passkeys aren't available in the demo");
    if (seg[0] === "account" && seg[1] === "passkeys" && seg[2] && method === "DELETE") {
      this.passkeys = this.passkeys.filter((p) => p.id !== seg[2]);
      const next = { ...user, passkeyCount: this.passkeys.length };
      this.users.get(user.id)!.user = next;
      this.emit("user", "upsert", user.id, next);
      return ok();
    }
    if (path === "/account/security-events" && method === "GET") return ok({ events: this.securityEvents.slice(0, Number(q.get("limit") ?? 100)) });
    if (path === "/account/export" && method === "GET") {
      const data = { user, settings: this.settings, mailboxes: [...this.mailboxes.values()], identities: [...this.identities.values()], signatures: this.library(), rules: [...this.rules.values()], templates: [...this.templates.values()] };
      return { status: 200, body: JSON.stringify(data, null, 2), contentType: "application/json" };
    }

    // devices
    if (path === "/devices" && method === "GET") return ok({ devices: this.devices });
    if (path === "/devices/current/push") {
      this.device = { ...this.device, pushEnabled: method === "POST" };
      this.devices = this.devices.map((d) => (d.id === this.device.id ? this.device : d));
      return ok();
    }
    if (seg[0] === "devices" && seg[1]) {
      const d = this.devices.find((x) => x.id === seg[1]);
      if (!d) throw new HttpError(404, "not_found", "Device not found");
      if (method === "PATCH") {
        const next = { ...d, name: String(B.name ?? d.name) };
        this.devices = this.devices.map((x) => (x.id === d.id ? next : x));
        if (d.id === this.device.id) this.device = next;
        this.emit("device", "upsert", d.id, next);
        return ok(next);
      }
      if (method === "DELETE") {
        this.devices = this.devices.filter((x) => x.id !== d.id);
        this.emit("device", "delete", d.id);
        this.securityEvents.unshift({ id: this.nid("sev"), kind: "device_revoked", at: iso(this.now()), deviceName: d.name });
        return ok();
      }
    }

    // settings & sync
    if (path === "/settings" && method === "GET") return ok({ account: this.settings, device: this.deviceSettings });
    if (path === "/settings" && method === "PATCH") {
      if (B.account) {
        this.settings = { ...this.settings, ...(B.account as Partial<AccountSettings>) };
        this.emit("settings", "upsert", "account", this.settings);
      }
      if (B.device) {
        this.deviceSettings = { ...this.deviceSettings, ...(B.device as Partial<DeviceSettings>) };
        this.emit("deviceSettings", "upsert", this.device.id, this.deviceSettings);
      }
      return ok({ account: this.settings, device: this.deviceSettings });
    }
    if (path === "/sync/bootstrap" && method === "GET") return ok(this.bootstrap());
    if (path === "/sync/changes" && method === "GET") return ok(this.changesSince(Number(q.get("cursor") ?? 0), Number(q.get("limit") ?? 1000)));

    // admin
    if (seg[0] === "admin") {
      if (user.role !== "admin") throw new HttpError(403, "forbidden", "Admins only");
      if (path === "/admin/status")
        return ok({
          version: this.hub.version,
          uptimeSeconds: 86400 * 12 + 3600 * 5,
          dataDir: "/var/lib/postern",
          dbSizeBytes: 182_000_000,
          blobSizeBytes: 2_400_000_000,
          freeDiskBytes: 61_000_000_000,
          users: this.users.size,
          publicUrl: this.hub.publicUrl,
          tls: true,
          relay: { configured: true, ok: true },
          lastBackupAt: iso(this.now() - 9 * 3600_000),
          warnings: ["Microsoft sign-in uses the shared demo app ID. Register your own app for production use."],
        });
      if (path === "/admin/settings" && method === "PATCH") {
        this.hub = { ...this.hub, name: (B.hubName as string) ?? this.hub.name, auth: { ...this.hub.auth, registration: (B.registration as "invite" | "closed") ?? this.hub.auth.registration } };
        return ok(this.hub);
      }
      if (path === "/admin/users" && method === "GET")
        return ok({
          users: [
            ...[...this.users.values()].map((u) => ({ ...u.user, disabled: false, mailboxCount: this.mailboxes.size, lastSeenAt: iso(this.now()) })),
            { id: "usr_jess", email: "jess@ellis.family", name: "Jess Moreau", role: "member", totpEnabled: true, passkeyCount: 2, createdAt: iso(this.now() - 200 * 86400_000), disabled: false, mailboxCount: 2, lastSeenAt: iso(this.now() - 5 * 3600_000) },
          ],
        });
      if (seg[1] === "users" && seg[2] && seg[3] === "reset-password") return ok({ temporaryPassword: "violet-harbor-42-lantern" });
      if (seg[1] === "users" && seg[2] && method === "PATCH") return ok({ id: seg[2], ...B });
      if (seg[1] === "users" && seg[2] && method === "DELETE") return ok();
      if (path === "/admin/invites" && method === "GET") return ok({ invites: [...this.invites.values()] });
      if (path === "/admin/invites" && method === "POST") {
        const code = Math.random().toString(36).slice(2, 10).toUpperCase();
        const inv: Invite = { id: this.nid("inv"), code, url: `${this.hub.publicUrl}/invite/${code}`, email: B.email as string | undefined, role: (B.role as Invite["role"]) ?? "member", expiresAt: iso(this.now() + 7 * 86400_000), createdAt: iso(this.now()) };
        this.invites.set(inv.id, inv);
        return ok(inv);
      }
      if (seg[1] === "invites" && seg[2] && method === "DELETE") {
        this.invites.delete(seg[2]);
        return ok();
      }
      if (path === "/admin/providers" && method === "GET")
        return ok({
          google: { clientId: "1234567890-demo.apps.googleusercontent.com", hasSecret: true, redirectUri: `${this.hub.publicUrl}/api/v1/oauth/callback/google`, source: "admin" },
          microsoft: { clientId: "", tenant: "common", source: "none" },
        });
      if (seg[1] === "providers" && method === "PUT") return this.handle({ ...req, method: "GET", url: "/api/v1/admin/providers" });
      if (path === "/admin/updates" || path.startsWith("/admin/updates/")) {
        if (method === "PATCH") this.updates = { ...this.updates, ...(B as Partial<HubUpdateStatus>) };
        if (path === "/admin/updates/check") this.updates = { ...this.updates, checkedAt: iso(this.now()) };
        if (path === "/admin/updates/install") this.updates = { ...this.updates, state: "installing" };
        return ok(this.updates);
      }
      if (path === "/admin/sync-health")
        return ok({
          mailboxes: [...this.mailboxes.values()].map((m, i) => ({ mailbox: m, ownerEmail: user.email, messageCount: [...this.messages.values()].filter((x) => x.mailboxId === m.id).length, lagSeconds: 4 + i * 7 })),
        });
    }

    // mailboxes
    if (seg[0] === "mailboxes") {
      if (path === "/mailboxes/discover" && method === "POST") return ok(this.discover(String(B.email ?? "")));
      if (path === "/mailboxes" && method === "GET") return ok({ mailboxes: [...this.mailboxes.values()] });
      if (path === "/mailboxes/check" && method === "POST") {
        if (this.older) throw new HttpError(404, "not_found", "Not found");
        const wanted = B?.mailboxId as ID | undefined;
        if (wanted && !this.mailboxes.has(wanted)) throw new HttpError(404, "not_found", "Mailbox not found");
        const ids = [...this.mailboxes.values()].filter((m) => (!wanted || m.id === wanted) && m.status !== "paused" && m.status !== "auth_error").map((m) => m.id);
        this.checks.push(ids);
        // The provider is asked in the background; what it has arrives through the change feed.
        const found = this.atProvider.filter((m) => ids.includes(m.mailboxId ?? [...this.mailboxes.keys()][0]!));
        for (const m of found) this.atProvider.splice(this.atProvider.indexOf(m), 1);
        if (found.length) setTimeout(() => found.forEach((m) => this.deliver(m)), 0);
        return ok({ mailboxIds: ids });
      }
      if (path === "/mailboxes" && method === "POST") {
        const reqB = B as unknown as AddMailboxRequest;
        if (reqB.kind === "password" && /wrong|bad/i.test(reqB.password)) throw new HttpError(422, "auth_failed", "The server rejected that password. If you use two-factor authentication, you need an app password.");
        if (reqB.kind === "password" && reqB.imap.host.includes("unreachable")) throw new HttpError(422, "provider_error", `Couldn't connect to ${reqB.imap.host}:${reqB.imap.port}. Check the server name and port.`);
        const d = this.discover(reqB.email);
        return ok(this.addMailbox(reqB.email, reqB.kind === "jmap" ? "jmap" : "imap", d.providerLabel, reqB.displayName, { color: reqB.color }));
      }
      if (path === "/mailboxes/oauth/start" && method === "POST") {
        const email = (B.loginHint as string) || "new.account@gmail.com";
        const mb = B.mailboxId ? this.mailboxes.get(String(B.mailboxId)) : this.addMailbox(email, "gmail", "Gmail");
        if (mb && B.mailboxId) {
          // The demo's consent screen allows everything asked for (and keeps what was granted).
          const grants = (B.grants as string[] | undefined) ?? [];
          const more = (mb.grants?.available ?? []).filter((x) => grants.includes(x) || mb.grants?.granted.includes(x));
          const nextGrants = mb.grants ? { available: mb.grants.available, granted: more } : mb.grants;
          const contacts = nextGrants?.granted.includes("contacts") ? (mb.contacts ?? { count: 128, syncedAt: iso(this.now()) }) : undefined;
          const next = { ...mb, status: "live" as const, statusMessage: undefined, grants: nextGrants, contacts, ...(grants.includes("calendar") ? { calendar: "connected" as const } : {}), ...(grants.includes("mailSettings") ? { mailSettings: "connected" as const } : {}) };
          this.mailboxes.set(mb.id, next);
          this.emit("mailbox", "upsert", mb.id, next);
        }
        const returnTo = (B.returnTo as string) || "/settings/mailboxes";
        return ok({ authUrl: `${returnTo}${returnTo.includes("?") ? "&" : "?"}mailboxAdded=${mb?.id}` });
      }
      if (path === "/mailboxes/oauth/device/start" && method === "POST") {
        const flowId = this.nid("dfl");
        this.deviceFlows.set(flowId, { polls: 0, loginHint: B.loginHint as string | undefined });
        return ok({ flowId, userCode: "F7KQ-9XDM", verificationUri: "https://microsoft.com/devicelogin", expiresAt: iso(this.now() + 15 * 60_000), interval: 2 });
      }
      if (seg[1] === "oauth" && seg[2] === "device" && seg[3] && method === "GET") {
        const f = this.deviceFlows.get(seg[3]);
        if (!f) throw new HttpError(404, "not_found", "Unknown sign-in");
        f.polls++;
        if (f.polls < 4) return ok({ status: "pending" });
        const mb = this.addMailbox(f.loginHint || "new.account@outlook.com", "microsoft", "Outlook");
        this.deviceFlows.delete(seg[3]);
        return ok({ status: "complete", mailbox: mb });
      }
      const mb = seg[1] ? this.mailboxes.get(seg[1]) : undefined;
      if (!mb) throw new HttpError(404, "not_found", "Mailbox not found");
      if (seg[2] === "server-filters" && method === "GET") return ok(serverFilters(mb));
      if (seg[2] === "out-of-office" && method === "GET") return ok(outOfOfficeView(mb, this.outOfOffice.get(mb.id), this.now()));
      if (seg[2] === "out-of-office" && method === "PUT") {
        const view = outOfOfficeView(mb, this.outOfOffice.get(mb.id), this.now());
        if (view.needsPermission) return ok(view);
        this.outOfOffice.set(mb.id, setOutOfOffice(mb, B as unknown as OutOfOfficeInput, (st, code, msg) => new HttpError(st, code, msg)));
        return ok(outOfOfficeView(mb, this.outOfOffice.get(mb.id), this.now()));
      }
      if (seg[2] === "shared" && method === "POST") {
        if (mb.provider !== "microsoft" || !mb.grants?.granted.includes("sharedMailboxes")) throw new HttpError(403, "forbidden", "Allow shared mailboxes for this mailbox first.");
        const email = String(B.email ?? "").trim().toLowerCase();
        if (!/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(email)) throw new HttpError(400, "invalid_request", "Enter a full email address");
        if ([...this.mailboxes.values()].some((m) => m.email.toLowerCase() === email)) throw new HttpError(409, "conflict", "That mailbox is already added.");
        if (domainOf(email) !== domainOf(mb.email)) throw new HttpError(403, "forbidden", `You don't have access to ${email}.`);
        return ok(this.createSharedMailbox(mb.id, email, (B.displayName as string | undefined)?.trim()));
      }
      if (seg[2] === "aliases" && method === "GET") {
        const known = new Set([...this.identities.values()].filter((i) => i.mailboxId === mb.id).map((i) => i.email.toLowerCase()));
        const local = mb.email.split("@")[0]!;
        const dom = domainOf(mb.email);
        let list: Array<Omit<DiscoveredAlias, "hasIdentity">> = [];
        if (mb.provider === "gmail") list = [{ email: mb.email, name: mb.displayName, verified: true, primary: true }, { email: `${local.replace(/\./g, "")}@googlemail.com`, verified: true, primary: false }, { email: "hello@jordanellis.com", name: mb.displayName, verified: false, primary: false }];
        else if (mb.provider === "microsoft") list = [{ email: mb.email, name: mb.displayName, verified: true, primary: true }, { email: `${local}.ellis@${dom}`, verified: true, primary: false }, { email: `product@${dom}`, verified: true, primary: false }];
        else if (mb.provider === "jmap") list = [{ email: mb.email, name: mb.displayName, verified: true, primary: true }, { email: `hello@${dom}`, name: "The Ellises", verified: true, primary: false }, { email: `school@${dom}`, verified: true, primary: false }];
        else return ok({ aliases: [], supported: false });
        return ok({ aliases: list.map((a) => ({ ...a, hasIdentity: known.has(a.email.toLowerCase()) })), supported: true });
      }
      if (seg[2] === "contacts" && seg[3] === "sync" && method === "POST") {
        if (!mb.grants?.granted.includes("contacts")) throw new HttpError(403, "forbidden", "Allow contacts for this mailbox first.");
        const next = { ...mb, contacts: { count: (mb.contacts?.count ?? 0) + (this.r() > 0.5 ? 1 : 0), syncedAt: iso(this.now()) } };
        this.mailboxes.set(mb.id, next);
        this.emit("mailbox", "upsert", mb.id, next);
        return ok();
      }
      if (seg[2] === "credentials" && method === "PUT") {
        if (B.password && /wrong|bad/i.test(String(B.password))) throw new HttpError(422, "auth_failed", "The server rejected that password.");
        const next = { ...mb, status: "live" as const, statusMessage: undefined };
        this.mailboxes.set(mb.id, next);
        this.emit("mailbox", "upsert", mb.id, next);
        return ok(next);
      }
      if (seg[2] === "resync" && method === "POST") {
        const next = { ...mb, status: "backfilling" as const, backfill: { done: false, progress: 0.1 } };
        this.mailboxes.set(mb.id, next);
        this.emit("mailbox", "upsert", mb.id, next);
        if (!this.timers.length) this.startTimers(false);
        return ok();
      }
      if (method === "PATCH") {
        const p = B as { paused?: boolean } & Partial<Mailbox>;
        const { paused, ...rest } = p;
        const next: Mailbox = { ...mb, ...rest, id: mb.id, status: paused === true ? "paused" : paused === false ? "live" : mb.status };
        this.mailboxes.set(mb.id, next);
        this.emit("mailbox", "upsert", mb.id, next);
        return ok(next);
      }
      if (method === "DELETE") {
        this.mailboxes.delete(mb.id);
        this.emit("mailbox", "delete", mb.id);
        for (const shared of [...this.mailboxes.values()]) if (shared.sharedVia === mb.id) void this.handle({ ...req, url: `/api/v1/mailboxes/${shared.id}`, method: "DELETE", body: undefined });
        for (const f of [...this.folders.values()]) if (f.mailboxId === mb.id) {
          this.folders.delete(f.id);
          this.emit("folder", "delete", f.id);
        }
        for (const i of [...this.identities.values()]) if (i.mailboxId === mb.id) {
          this.identities.delete(i.id);
          this.emit("identity", "delete", i.id);
        }
        const tids = new Set<ID>();
        for (const m of [...this.messages.values()]) if (m.mailboxId === mb.id) {
          this.messages.delete(m.id);
          tids.add(m.threadId);
        }
        for (const t of tids) this.emitThread(t, false);
        this.emit("invalidate", "upsert", "threads", {});
        return ok();
      }
    }

    // organization
    if (seg[0] === "identities" && (method === "POST" || method === "PATCH")) {
      const b = (B ?? {}) as { composeFont?: unknown; composeFontSize?: unknown };
      if (b.composeFont !== undefined && b.composeFont !== "" && !COMPOSE_FONTS.some((f) => f.key === b.composeFont)) throw new HttpError(400, "invalid_request", "Unknown compose font");
      if (b.composeFontSize !== undefined && ![0, 12, 18, 24].includes(Number(b.composeFontSize))) throw new HttpError(400, "invalid_request", "Unknown compose size");
    }
    if (seg[0] === "identities" && method === "PATCH" && seg[1]) return this.patchIdentity(seg[1], (B ?? {}) as Partial<Identity>);
    if (seg[0] === "identities") return this.crud(this.identities, "identity", method, seg[1], B, "idn", "identities");
    if (seg[0] === "signatures") return this.signatureRoute(method, seg[1], (B ?? {}) as Partial<SignatureInput>);
    if (seg[0] === "smime") {
      if (!seg[1] && method === "GET") return ok({ certificates: [...this.certificates.values()].map((c) => this.certificateNow(c)) });
      if (!seg[1] && method === "POST") return ok({ certificate: this.addCertificate(String(B.data ?? ""), String(B.password ?? "")) });
      const cert = this.certificates.get(seg[1] ?? "");
      if (method === "DELETE") {
        this.certificates.delete(seg[1] ?? "");
        return ok({});
      }
      if (!cert) throw new HttpError(404, "not_found", "Certificate not found");
      if (method === "PATCH") {
        if (typeof B.signByDefault === "boolean") cert.signByDefault = B.signByDefault;
        return ok({ certificate: this.certificateNow(cert) });
      }
    }
    if (seg[0] === "spaces") return this.crud(this.spaces, "space", method, seg[1], B, "spc", "spaces");
    if (seg[0] === "tags") return this.crud(this.tags, "tag", method, seg[1], B, "tag", "tags");
    if (seg[0] === "templates") {
      if (seg[2] === "use" && method === "POST") {
        const tpl = this.templates.get(seg[1]!);
        if (!tpl) throw new HttpError(404, "not_found", "Template not found");
        const attachments = (tpl.attachments ?? []).map((a) => {
          const src = this.uploads.get(a.id);
          const copy: Upload = { ...a, id: this.nid("upl") };
          this.uploads.set(copy.id, { upload: copy, blob: src?.blob ?? makeBlob("", a.contentType) });
          return copy;
        });
        return ok({ attachments });
      }
      let input: Record<string, unknown> | undefined = B;
      if (B && Array.isArray(B.attachmentIds)) {
        const { attachmentIds, ...rest } = B;
        input = { ...rest, attachments: (attachmentIds as ID[]).map((id) => this.uploads.get(id)?.upload).filter((u): u is Upload => !!u) };
      }
      return this.crud(this.templates, "template", method, seg[1], input, "tpl", "templates");
    }
    if (seg[0] === "splits") {
      if (B && "placement" in B && B.placement !== "inbox" && B.placement !== "sidebar" && B.placement !== undefined) throw new HttpError(400, "invalid_request", "placement must be inbox or sidebar");
      if (method === "PATCH" && seg[1] && this.splits.get(seg[1])?.builtin && B?.placement === "sidebar") throw new HttpError(400, "invalid_request", "Built-in splits stay in the inbox");
      return this.crud(this.splits, "split", method, seg[1], method === "POST" ? { builtin: false, enabled: true, ...B } : B, "spl", "splits");
    }
    if (seg[0] === "folders" && seg[1] && seg[2] === "export" && method === "POST") {
      if (!this.folders.get(seg[1])) throw new HttpError(404, "not_found", "Folder not found");
      const token = this.nid("exp");
      this.exportLinks.set(token, seg[1]);
      return ok({ url: `/api/v1/export/${token}?exp=600&sig=demo` });
    }
    if (seg[0] === "folders") {
      if (method === "GET" && !seg[1]) return ok({ folders: [...this.folders.values()] });
      if (method === "POST" && !seg[1]) return ok(this.createFolder(B));
      if (method === "PUT" && seg[1]) return ok(this.renameFolder(seg[1], B));
      if (method === "DELETE" && seg[1]) return ok(this.deleteFolder(seg[1]));
      const res = this.crud(this.folders, "folder", method, seg[1], B, "fld", "folders");
      if (method === "PATCH" && res.body) {
        const pref = this.folderPref(res.body as Folder);
        this.emit("folderPref", "upsert", pref.id, pref);
      }
      return res;
    }
    if (path === "/folder-prefs" && method === "GET") return ok({ folderPrefs: [...this.folders.values()].map((f) => this.folderPref(f)) });
    if (path === "/marks" && method === "GET") return ok({ marks: [...this.marks.values()] });
    if (path === "/marks" && method === "POST") return ok({ marks: this.applyMarks((B.updates as MarkUpdate[]) ?? []) });
    if (path === "/senders" && method === "GET") return ok({ senders: [...this.senders.values()] });
    if (path === "/senders" && method === "POST") return ok(this.applySender(B as unknown as SenderUpdate));
    if (path === "/vault/mailboxes" && method === "GET") {
      const client = req.headers["X-MC-Client"];
      if (client !== "desktop" && client !== "ios" && client !== "android") {
        throw new HttpError(403, "forbidden", "Mailbox credentials are only available to the desktop and mobile apps");
      }
      const mailboxes: VaultMailbox[] = [...this.mailboxes.values()].map((mb) => ({ mailboxId: mb.id, provider: mb.provider, email: mb.email, updatedAt: iso(this.now()) }));
      return ok({ mailboxes });
    }
    if (seg[0] === "alerts") {
      const res = this.ruleData.handle(method, seg, q, B ?? {});
      if (res) return res;
    }
    if (seg[0] === "rules") {
      if (seg[1] === "test" && method === "POST" && !B.conditions && !B.exceptions && !B.steps) {
        // A query-only test (as older clients send it) also counts whole conversations.
        const ids = (B.mailboxIds as ID[]) ?? [];
        const matches = this.allSummaries()
          .filter((t) => (!ids.length || t.mailboxIds.some((m) => ids.includes(m))) && this.matchesSearch(t, String(B.query ?? "")))
          .sort((a, b) => compareThreads(a, b, "all"));
        const ext = this.ruleData.handle(method, seg, q, B)!.body as Record<string, unknown>;
        return ok({ ...ext, count: matches.length, sample: matches.slice(0, 10) });
      }
      if (seg[1] === "test" || seg[1] === "activity" || seg[1] === "captured" || seg[1] === "queue") {
        const res = this.ruleData.handle(method, seg, q, B ?? {});
        if (res) return res;
      }
      if (seg[1] === "settings") {
        if (method === "GET") return ok(this.ruleSettings);
        if (method === "PUT") {
          this.ruleSettings = { ...this.ruleSettings, ...(B as Partial<RuleSettings>), limits: { ...this.ruleSettings.limits, ...((B as Partial<RuleSettings>).limits ?? {}) } };
          return ok(this.ruleSettings);
        }
      }
      if (seg[1] === "import" && method === "POST") return ok(this.importRules(B as unknown as RuleImportRequest));
      if (method === "PATCH" && seg[1] && !seg[2]) {
        const prev = this.rules.get(seg[1]);
        if (!prev) throw new HttpError(404, "not_found", "Not found");
        this.ruleData.prepareUpdate(prev, B);
        const next = { ...prev, ...(B as Partial<Rule>), id: prev.id } as Rule & Record<string, unknown>;
        if (B.trigger !== undefined && B.trigger !== (prev.trigger ?? "newMail")) delete next.quickStep;
        if (B.quickStep && next.trigger === "manual") next.quickStep = B.quickStep as Rule["quickStep"];
        const problem = checkTrigger(next, this.rules.values(), prev.id);
        if (problem) throw new HttpError(400, "invalid_request", problem);
        const saved = { ...next, updatedAt: iso(this.now()) } as Rule;
        this.rules.set(saved.id, saved);
        this.emit("rule", "upsert", saved.id, saved);
        return ok(saved);
      }
      if (seg[2] === "apply" && method === "POST") return ok({ matched: Math.floor(this.r() * 30) });
      if (seg[2] === "run" && method === "POST") return ok(this.runRule(seg[1]!, B as unknown as RuleRunRequest));
      if (method === "POST" && !seg[1]) {
        const wanted = this.clientId(B, "rul");
        const prev = wanted ? this.rules.get(wanted) : undefined;
        if (prev) return ok(prev);
        this.ruleData.prepareCreate(B);
        const problem = checkTrigger(B as Partial<Rule> & Record<string, unknown>, this.rules.values());
        if (problem) throw new HttpError(400, "invalid_request", problem);
        const steps = (B.steps as RuleStep[] | undefined) ?? [];
        const input = B as unknown as Partial<Rule>;
        const rule: Rule = {
          ...(B as unknown as Rule),
          conditions: input.conditions ?? [],
          exceptions: input.exceptions ?? [],
          match: input.match ?? "all",
          mode: input.mode ?? (input.trigger !== "manual" && steps.some((st) => RULE_SENDING_STEPS.includes(st.type)) ? "test" : "live"),
          steps,
          id: wanted ?? this.nid("rul"),
          matchCount: 0,
          createdAt: iso(this.now()),
          sortOrder: this.rules.size,
        };
        this.rules.set(rule.id, rule);
        this.emit("rule", "upsert", rule.id, rule);
        return ok(rule);
      }
      return this.crud(this.rules, "rule", method, seg[1], B, "rul", "rules");
    }

    // reading
    if (path === "/threads" && method === "GET") {
      const power = this.hub.capabilities.includes("listPower");
      const query: ThreadListQuery = {
        view: (q.get("view") ?? "inbox") as ViewId,
        q: q.get("q") ?? undefined,
        space: q.get("space") ?? undefined,
        mailbox: q.get("mailbox") ?? undefined,
        split: q.get("split") ?? undefined,
      };
      const sortParam = power ? q.get("sort") : null;
      const orderParam = power ? q.get("order") : null;
      if (sortParam && !["date", "from", "subject", "size"].includes(sortParam)) throw new HttpError(400, "invalid_request", "Unknown sort");
      if (orderParam && !["asc", "desc"].includes(orderParam)) throw new HttpError(400, "invalid_request", "Unknown order");
      const ordering = { view: query.view, sort: (sortParam ?? "date") as ListSort, order: (orderParam ?? "desc") as ListOrder };
      const filters = power ? parseFilters(q.get("filter") ?? undefined) : [];
      const messageUnit = power && q.get("unit") === "message";
      const limit = Math.min(200, Number(q.get("limit") ?? 50));
      const cursor = q.get("cursor");
      const ctx = this.ctx();
      let list: ThreadSummary[];
      if (messageUnit) {
        list = [];
        for (const m of this.messages.values()) {
          if (m.isDraft) continue;
          const row = this.messageRow(m);
          if (row) list.push(row);
        }
      } else list = this.allSummaries();
      if (query.view.startsWith("saved:")) {
        const saved = this.splits.get(query.view.slice("saved:".length));
        if (!saved || saved.placement !== "sidebar") throw new HttpError(404, "not_found", "Saved search not found");
        list = this.savedMatches(saved, query);
      } else if (query.view === "search") {
        const scoped = { ...query, view: "all" as ViewId };
        list = list.filter((t) => matchesQuery(t, { ...scoped, view: "search" }, ctx) !== false && this.matchesSearch(this.summary(t.id) ?? t, query.q ?? ""));
        if (query.mailbox) list = list.filter((t) => queryMailboxIds(query.mailbox).some((m) => t.mailboxIds.includes(m)));
      } else {
        const custom = query.split && !["people", "notifications", "newsletters"].includes(query.split) ? this.splits.get(query.split) : undefined;
        list = list.filter((t) => {
          if (custom) return matchesQuery(t, { ...query, split: undefined }, ctx) === true && this.matchesSearch(this.summary(t.id) ?? t, custom.query ?? "");
          return matchesQuery(t, query, ctx) === true;
        });
      }
      if (filters.length) list = list.filter((t) => this.matchesQuickFilters(t, filters));
      list.sort((a, b) => compareThreads(a, b, ordering));
      // Keyset paging like the Hub: the cursor names the last row of the previous page (pinned,
      // sort key, sort value, id), so rows that arrive or leave above it never shift the next page.
      let offset = 0;
      if (cursor && /^\d+$/.test(cursor)) offset = Number(cursor); // cursors saved by older versions
      else if (cursor) {
        const after = decodeListCursor(cursor);
        if (!after) throw new HttpError(400, "invalid_request", "Invalid cursor");
        offset = list.findIndex((t) => compareThreads(after, t, ordering) < 0);
        if (offset < 0) offset = list.length;
      }
      const page = list.slice(offset, offset + limit);
      const last = page[page.length - 1];
      return ok({ threads: page, nextCursor: last && offset + limit < list.length ? encodeListCursor(last) : null });
    }
    if (path === "/threads/lookup" && method === "GET") {
      const wanted = normalizeMessageIdHeader(q.get("messageIdHeader") ?? "");
      if (!wanted) throw new HttpError(400, "invalid_request", "messageIdHeader is required");
      for (const m of this.messages.values()) {
        if (normalizeMessageIdHeader(m.messageIdHeader) === wanted && this.summary(m.threadId)) return ok({ threadId: m.threadId, messageId: m.id });
      }
      throw new HttpError(404, "not_found", "That message isn't on this device yet");
    }
    if (seg[0] === "threads" && seg[1] && seg[2] === "cleanup" && method === "POST") {
      if (!this.summary(seg[1])) throw new HttpError(404, "not_found", "Conversation not found");
      const messageIds = this.cleanupCandidates(seg[1]);
      if (!B?.dryRun && messageIds.length) this.applyCommand({ id: this.nid("cmd"), type: "message.trash", messageIds });
      return ok({ messageIds });
    }
    if (path === "/nudges" && method === "GET") return ok({ nudges: this.nudgeList() });
    if (seg[0] === "nudges" && seg[1] && seg[2] === "dismiss" && method === "POST") {
      const last = this.threadMessages(seg[1]).filter((m) => !m.isDraft).pop();
      this.dismissedNudges.set(seg[1], last?.date ?? iso(this.now()));
      return ok();
    }
    if (path === "/cloud-links" && method === "POST") {
      const form = body as { get?: (k: string) => unknown } | undefined;
      const mailboxId = String(form?.get?.("mailboxId") ?? "");
      const mb = this.mailboxes.get(mailboxId);
      if (!mb) throw new HttpError(404, "not_found", "Mailbox not found");
      if (!mb.grants?.granted.includes("cloudFiles")) throw new HttpError(403, "forbidden", "Allow cloud links for this mailbox first.");
      const uploadId = form?.get?.("uploadId") as string | null | undefined;
      const up = uploadId ? this.uploads.get(uploadId)?.upload : undefined;
      const file = up ? { name: up.filename, size: up.size } : readUpload(body).file;
      if (!file) throw new HttpError(400, "invalid_request", "No file");
      const provider = mb.provider === "gmail" ? ("googledrive" as const) : ("onedrive" as const);
      const token = this.nid("lnk").replace(/^lnk_/, "");
      const link: CloudLink = {
        url: provider === "googledrive" ? `https://drive.google.com/file/d/${token}/view` : `https://northwind-my.sharepoint.com/:b:/g/personal/${token}`,
        filename: file.name || "file",
        size: file.size ?? 0,
        provider,
        scope: provider === "onedrive" ? "organization" : "anyone",
      };
      return ok(link);
    }
    if (seg[0] === "threads" && seg[1] && method === "GET") {
      const s = this.summary(seg[1]);
      if (!s) throw new HttpError(404, "not_found", "Conversation not found");
      const messages = this.threadMessages(seg[1]);
      const newest = [...messages].reverse().find((m) => !m.isDraft);
      // Like the Hub: the newest message's body rides along when it is stored already.
      const newestBody = !this.older && newest && this.bodies.has(newest.id) ? this.renderBody(newest, undefined) : undefined;
      return ok({ thread: s, messages, ...(newestBody ? { newestBody } : {}) });
    }
    if (path === "/subscriptions" && method === "GET") {
      const days = Number(q.get("days") ?? 30);
      if (!Number.isInteger(days) || days < 1 || days > 365) throw new HttpError(400, "invalid_request", "days must be between 1 and 365");
      return ok({ subscriptions: this.subscriptions(days), days });
    }
    if (path === "/counts" && method === "GET") return ok(this.counts({ space: q.get("space") ?? undefined, mailbox: q.get("mailbox") ?? undefined }));
    if (seg[0] === "messages" && seg[1]) {
      const m = this.messages.get(seg[1]);
      if (!m) throw new HttpError(404, "not_found", "Message not found");
      if (!seg[2]) return ok(m);
      if (seg[2] === "read-receipt" && method === "POST") {
        const rr = this.readReceipts.get(m.id);
        if (!rr) throw new HttpError(404, "not_found", "This message didn't ask for a read receipt");
        const state = B.send ? ("sent" as const) : ("declined" as const);
        this.readReceipts.set(m.id, { ...rr, state });
        return ok({ state });
      }
      if (seg[2] === "react" && method === "POST") return ok(this.react(m, String(B.emoji ?? "")));
      if (seg[2] === "body" && q.get("format") === "text") return ok(this.renderTextBody(m));
      if (seg[2] === "invite" && seg[3] === "conflicts" && method === "GET") {
        if (!m.invite) throw new HttpError(404, "not_found", "This message has no invitation");
        return ok(inviteConflicts(m, this.mailboxes.get(m.mailboxId)));
      }
      if (seg[2] === "invite.ics" && method === "GET") {
        if (!m.invite) throw new HttpError(404, "not_found", "This message has no invitation");
        return { status: 200, body: inviteIcs(m.invite, this.now()), contentType: "text/calendar" };
      }
      if (seg[2] === "body") return ok(this.renderBody(m, (q.get("remote") as "load" | "block" | null) ?? undefined));
      if (seg[2] === "headers") return ok(this.renderHeaders(m));
      if (seg[2] === "raw") return { status: 200, body: this.rawMessage(m), contentType: "message/rfc822" };
      if (seg[2] === "attachments.zip" && method === "GET") {
        const files = m.attachments.filter((a) => !a.inline);
        if (!files.length) throw new HttpError(404, "not_found", "This message has no attachments");
        const names = uniqueNames(files.map((a) => a.filename));
        const data = await Promise.all(files.map(async (a) => new Uint8Array(await (this.attachmentBlob(a.id)?.blob ?? makeBlob("", "text/plain")).arrayBuffer())));
        const zip = zipStore(files.map((_, i) => ({ name: names[i]!, data: data[i]! })));
        return { status: 200, body: new Blob([zip as BlobPart], { type: "application/zip" }), contentType: "application/zip" };
      }
    }
    if (seg[0] === "attachments" && seg[1] && seg[2] === "message" && method === "GET") {
      const e = this.embedded.get(seg[1]);
      if (!e) throw new HttpError(404, "not_found", "This attachment isn't a message");
      return ok({ ...e, ...(e.html ? { html: markLinks(e.html) } : {}) });
    }
    if ((seg[0] === "attachments" || seg[0] === "uploads") && seg[1] && method === "GET") {
      const a = this.attachmentBlob(seg[1]);
      if (!a) throw new HttpError(404, "not_found", "Attachment not found");
      return { status: 200, body: a.blob, contentType: a.type };
    }
    if (path === "/search/top" && method === "GET") {
      const limit = Math.max(1, Math.min(10, Number(q.get("limit") ?? 3) || 3));
      return ok({ threads: this.searchTop(q.get("q") ?? "", { space: q.get("space") ?? undefined, mailbox: q.get("mailbox") ?? undefined }, limit) } satisfies TopResults);
    }
    if (path === "/search/server" && method === "POST") {
      const req = B as unknown as ServerSearchRequest;
      if (!req.q?.trim()) throw new HttpError(400, "invalid_request", "q is required");
      // Asking every provider takes a while.
      await new Promise((r) => setTimeout(r, this.serverSearchDelayMs));
      return ok(this.searchServer(req.q, { space: req.space, mailbox: req.mailbox }, Math.max(1, Math.min(200, req.limit ?? 50))));
    }
    if (path === "/attachments" && method === "GET") return ok(this.attachmentList(q));
    if (path === "/search/suggest" && method === "GET") {
      const term = (q.get("q") ?? "").toLowerCase();
      const last = term.split(/\s+/).pop() ?? "";
      const out: SearchSuggestion[] = [];
      const bare = last.replace(/^[a-z_]+:/, "");
      if (bare.length >= 1) {
        for (const c of this.contacts.values()) {
          if ((c.name ?? "").toLowerCase().includes(bare) || c.emails.some((e) => e.includes(bare))) out.push({ kind: "contact", label: c.name ? `${c.name} <${c.emails[0]}>` : c.emails[0]!, insert: `from:${c.emails[0]}` });
          if (out.length >= 5) break;
        }
        for (const f of this.folders.values()) if (f.role === "custom" && f.name.toLowerCase().includes(bare)) out.push({ kind: "folder", label: f.path, insert: `in:"${f.path}"` });
        for (const t of this.tags.values()) if (t.name.toLowerCase().includes(bare)) out.push({ kind: "tag", label: t.name, insert: `tag:"${t.name}"` });
      }
      for (const o of SEARCH_OPERATORS) if (last && o.op.startsWith(last) && o.op !== last) out.push({ kind: "operator", label: `${o.op} — ${o.description}`, insert: o.op });
      return ok({ suggestions: out.slice(0, 10) });
    }
    if (path === "/commands" && method === "POST") {
      const f = this.failCommands;
      if (f && f.count > 0 && !f.perCommand) {
        f.count--;
        throw new HttpError(f.status, f.code, "Simulated failure");
      }
      const results = ((B.commands as Command[]) ?? []).map((c) => {
        if (f && f.count > 0 && f.perCommand) {
          f.count--;
          return { id: c.id, ok: false, error: { code: f.code, message: "The provider rejected this change" } };
        }
        return this.applyCommand(c);
      });
      return ok(this.older ? { results } : { results, cursor: this.seq });
    }

    // compose
    if (path === "/uploads" && method === "POST") {
      const { file, inline, signature } = readUpload(body);
      if (!file) throw new HttpError(400, "invalid_request", "No file");
      const upload: Upload = { id: this.nid("upl"), filename: file.name || "file", contentType: file.type || "application/octet-stream", size: file.size ?? 0 };
      if (inline || signature) upload.contentId = `${upload.id}@postern`;
      if (signature) {
        if (signature !== "picture" && signature !== "handwriting") throw new HttpError(400, "invalid_request", '"signature" must be "picture" or "handwriting"');
        if (!/^image\/(png|jpeg|gif)$/.test(upload.contentType)) throw new HttpError(400, "invalid_request", "Signature pictures must be PNG, JPEG or GIF files");
        const size = await signatureDisplaySize(file.blob, signature);
        if (size) {
          upload.width = size.width;
          upload.height = size.height;
        }
      }
      this.uploads.set(upload.id, { upload, blob: file.blob ?? makeBlob("", upload.contentType) });
      return ok(upload);
    }
    if (path === "/compose/prefill" && method === "POST") return ok(this.prefill(B.mode as "reply", String(B.messageId), !!B.plainText));
    if (path === "/compose/identity" && method === "POST") {
      const to = (B.to as Array<{ email: string }>) ?? [];
      const domains = new Set(to.map((a) => domainOf(a.email)));
      let pickId: ID | undefined;
      for (const m of [...this.messages.values()].sort((a, b) => b.date.localeCompare(a.date))) {
        if (domains.has(domainOf(m.from.email))) {
          pickId = [...this.identities.values()].find((i) => i.mailboxId === m.mailboxId && i.isDefault)?.id;
          if (pickId) break;
        }
      }
      if (!pickId && B.mailboxId) pickId = [...this.identities.values()].find((i) => i.mailboxId === B.mailboxId)?.id;
      return ok({ identityId: pickId ?? null });
    }
    if (seg[0] === "drafts") {
      if (method === "GET" && !seg[1]) return ok({ drafts: [...this.drafts.values()] });
      if (method === "POST" && !seg[1]) {
        const wanted = this.clientId(B, "drf");
        const prev = wanted ? this.drafts.get(wanted) : undefined;
        if (prev) return ok(prev);
        const d = this.draftFromInput({ ...(B as unknown as DraftInput), id: wanted });
        this.drafts.set(d.id, d);
        this.emit("draft", "upsert", d.id, d);
        if (d.threadId) this.emitThread(d.threadId, false);
        return ok(d);
      }
      let d = seg[1] ? this.drafts.get(seg[1]) : undefined;
      if (!d) throw new HttpError(404, "not_found", "Draft not found");
      if (method === "PUT") return ok(this.updateDraft(d, B));
      if (seg[2] === "send" && method === "POST" && !this.older && !this.engineMode) {
        // Like the Hub (compose/outbox.go handleSend): `draft` is saved first, exactly like a PUT;
        // without it, `baseUpdatedAt` refuses to send over a newer save. A device engine and an
        // older Hub ignore both and send what they have.
        if (B.draft && typeof B.draft === "object") d = this.updateDraft(d, B.draft as Record<string, unknown>);
        else if (typeof B.baseUpdatedAt === "string" && B.baseUpdatedAt !== d.updatedAt) throw new HttpError(409, "conflict", "The draft was changed on another device", { draft: d });
      }
      if (method === "DELETE") {
        this.drafts.delete(d.id);
        this.emit("draft", "delete", d.id);
        if (d.threadId) this.emitThread(d.threadId, false);
        return ok();
      }
      if (seg[2] === "send" && method === "POST") {
        if (!d.to.length && !d.cc.length && !d.bcc.length) throw new HttpError(400, "invalid_request", "Add at least one recipient");
        const undo = Number(B.undoSeconds ?? this.settings.undoSendSeconds);
        const sendAt = B.sendAt ? String(B.sendAt) : iso(this.now() + undo * 1000);
        const item: OutboxItem & { followUpAt?: string } = {
          id: this.nid("obx"),
          draftId: d.id,
          identityId: d.identityId ?? [...this.identities.keys()][0]!,
          subject: d.subject,
          to: d.to,
          status: "scheduled",
          sendAt,
          isUndoWindow: !B.sendAt,
          createdAt: iso(this.now()),
          followUpAt: B.followUpAt as string | undefined,
          ...(B.archive === true && (d.inReplyToMessageId || d.forwardOfMessageId) ? { archive: true } : {}),
          // Engine mode: immediate sends (and send-later while the Hub is away) go out from this device.
          ...(this.engineMode ? { owner: B.sendAt && this.hubOnline ? ("hub" as const) : ("device" as const) } : {}),
        };
        this.outbox.set(item.id, item);
        this.emit("outbox", "upsert", item.id, item);
        if (!this.timers.length) this.startTimers(false);
        if (!B.sendAt && undo === 0) this.performSend(item);
        return ok(item);
      }
    }
    if (seg[0] === "outbox") {
      if (method === "GET" && !seg[1]) return ok({ items: [...this.outbox.values()] });
      const item = seg[1] ? this.outbox.get(seg[1]) : undefined;
      if (!item) throw new HttpError(404, "not_found", "Not found");
      if (seg[2] === "cancel" && method === "POST") {
        if (item.status === "sent") throw new HttpError(409, "conflict", "Already sent");
        const next = { ...item, status: "canceled" as const };
        this.outbox.set(item.id, next);
        this.emit("outbox", "upsert", item.id, next);
        const d = this.drafts.get(item.draftId);
        return ok(d);
      }
      if (seg[2] === "send-now" && method === "POST") {
        this.performSend(item);
        return ok(this.outbox.get(item.id));
      }
    }

    // contacts
    if (seg[0] === "contacts") {
      if (!seg[1] && method === "GET") {
        const term = (q.get("q") ?? "").toLowerCase();
        const limit = Number(q.get("limit") ?? 20);
        const me = this.myEmails();
        const list = [...this.contacts.values()]
          .filter((c) => !c.emails.some((e) => me.has(e)))
          .filter((c) => !term || (c.name ?? "").toLowerCase().includes(term) || c.emails.some((e) => e.toLowerCase().includes(term)))
          .sort((a, b) => b.sentCount * 3 + b.messageCount - (a.sentCount * 3 + a.messageCount));
        return ok({ contacts: list.slice(0, limit) });
      }
      if (seg[1] === "lookup" && method === "GET") {
        const found = this.contactFor(q.get("email") ?? "");
        if (!found) throw new HttpError(404, "not_found", "Nobody has that address");
        return ok(this.personCard(found));
      }
      const c = seg[1] ? this.contacts.get(seg[1]) : undefined;
      if (!c) throw new HttpError(404, "not_found", "Contact not found");
      if (method === "GET") return ok(this.personCard(c));
      if (method === "PATCH") {
        const next = { ...c, ...B, id: c.id } as Contact;
        this.contacts.set(c.id, next);
        this.emit("contact", "upsert", c.id, next);
        return ok(next);
      }
    }

    // AI
    if (seg[0] === "ai") {
      if (path === "/ai/config" && method === "GET") return ok(this.aiConfig);
      if (path === "/ai/config" && method === "PUT") {
        const provider = (B.provider as AiConfig["provider"]) ?? "anthropic";
        const baseUrl = (B.baseUrl as string) || undefined;
        this.aiConfig = { provider, model: (B.model as string) || (provider === this.aiConfig.provider && baseUrl === this.aiConfig.baseUrl ? this.aiConfig.model : ""), hasKey: !!B.apiKey || this.aiConfig.hasKey, ...(baseUrl ? { baseUrl } : {}) };
        return ok(this.aiConfig);
      }
      if (path === "/ai/check" && method === "POST") {
        const c = this.aiConfig;
        if (!c.hasKey && !(c.provider === "openai-compatible" && c.baseUrl)) throw new HttpError(422, "not_configured", "Set up an AI provider in Settings first");
        const m = this.messages.get(String(B.messageId));
        if (!m) throw new HttpError(404, "not_found", "Message not found");
        const flagged = m.warnings.some((w) => w.kind !== "first_time_sender");
        const check: AiCheck = flagged
          ? { verdict: "dangerous", score: 91, reason: "It asks you to act quickly from an address that doesn't match the sender.", checkedAt: iso(this.now()) }
          : { verdict: "legit", score: 7, reason: "Nothing unusual about the sender or the links.", checkedAt: iso(this.now()) };
        const next: Message = { ...m, aiCheck: check, ...(check.verdict !== "legit" && !m.markedSafe ? { risk: m.risk ?? check.verdict } : {}) };
        this.messages.set(m.id, next);
        this.emitThread(m.threadId);
        return ok(check);
      }
      if (path === "/ai/summarize") {
        const msgs = this.threadMessages(String(B.threadId));
        const people = [...new Set(msgs.map((m) => m.from.name ?? m.from.email))];
        return ok({ summary: `${people.join(", ")} discussed “${msgs[0]?.subject ?? ""}”. ${msgs.at(-1)?.snippet.split(/[.!?]/)[0] ?? ""}. No action is required from you unless you want to reply.` });
      }
      if (path === "/ai/draft") return ok({ html: "<p>Thanks — this looks good to me. I'll follow up with details by Friday.</p>" });
      if (path === "/ai/translate" && method === "POST") {
        if (!this.aiConfig.hasKey) throw new HttpError(422, "not_configured", "Set up an AI provider in Settings first");
        const m = this.messages.get(String(B.messageId));
        if (!m) throw new HttpError(404, "not_found", "Message not found");
        return ok(fakeTranslation(this.renderTextBody(m), String(B.target ?? "en")));
      }
    }

    // Import and export
    if (path === "/import" && method === "POST") {
      const folder = this.folders.get(String(B.folderId));
      if (!folder) throw new HttpError(404, "not_found", "Folder not found");
      const format = B.format as ImportFormat;
      if (format !== "mbox" && format !== "eml") throw new HttpError(400, "invalid_request", "PST files can't be imported yet. Export the folder as mbox from Outlook or Thunderbird first.");
      const job: ImportJob = { id: this.nid("imp"), folderId: folder.id, format, state: "uploading", received: 0, imported: 0, failed: 0 };
      this.importJobs.set(job.id, { job, chunks: [], files: 0, polls: 0 });
      return { status: 201, body: clone(job) };
    }
    if (seg[0] === "import" && seg[1]) {
      const rec = this.importJobs.get(seg[1]);
      if (!rec) throw new HttpError(404, "not_found", "Import not found");
      const job = rec.job;
      if (!seg[2] && method === "GET") {
        if (job.state === "running") {
          rec.polls++;
          const total = job.total ?? 0;
          const failed = total > 5 ? 1 : 0;
          job.imported = Math.min(total - failed, Math.ceil(((total - failed) * rec.polls) / 3));
          if (job.imported >= total - failed) {
            job.failed = failed;
            job.state = "done";
          }
        }
        return ok(clone(job));
      }
      if (!seg[2] && method === "DELETE") {
        job.state = "cancelled";
        rec.chunks = [];
        return ok();
      }
      if (job.state !== "uploading") throw new HttpError(409, "conflict", "This import is no longer taking files");
      if (seg[2] === "data" && method === "PUT") {
        const offset = Number(q.get("offset"));
        if (offset !== job.received) throw new HttpError(409, "conflict", "Wrong offset", { received: job.received });
        const chunk = req.body as Blob;
        rec.chunks.push(chunk);
        job.received += chunk.size;
        return ok(clone(job));
      }
      if (seg[2] === "files" && method === "POST") {
        const file = req.body as Blob;
        rec.chunks.push(file);
        rec.files++;
        job.received += file.size;
        return ok(clone(job));
      }
      if (seg[2] === "finish" && method === "POST") {
        if (job.format === "eml") job.total = rec.files;
        else {
          const text = (await Promise.all(rec.chunks.map((c) => c.text()))).join("");
          job.total = (text.match(/(^|\n)From /g) ?? []).length;
        }
        rec.chunks = [];
        job.state = job.total ? "running" : "done";
        return ok(clone(job));
      }
    }
    if (seg[0] === "export" && seg[1] && method === "GET") {
      const folderId = this.exportLinks.get(seg[1]);
      if (!folderId) throw new HttpError(404, "not_found", "This link has expired");
      const list = [...this.messages.values()].filter((m) => m.folderIds.includes(folderId));
      const mbox = list.map((m) => `From ${m.from.email} ${new Date(m.date).toUTCString()}\r\n${this.rawMessage(m).replace(/\n(>*From )/g, "\n>$1")}\r\n`).join("\r\n");
      return { status: 200, body: makeBlob(mbox, "application/mbox"), contentType: "application/mbox" };
    }

    throw new HttpError(404, "not_found", `No route for ${method} ${path}`);
  }
}

/** Path + query parsing without the URL API (React Native's URL is incomplete). */
function parseUrl(url: string): { pathname: string; query: { get(k: string): string | null; has(k: string): boolean; raw: string } } {
  const noOrigin = url.replace(/^[a-z]+:\/\/[^/]+/i, "");
  const [pathPart = "/", qs = ""] = noOrigin.split("?");
  const map = new Map<string, string>();
  for (const pair of qs.split("&")) {
    if (!pair) continue;
    const i = pair.indexOf("=");
    const k = decodeURIComponent((i >= 0 ? pair.slice(0, i) : pair).replace(/\+/g, " "));
    const v = decodeURIComponent((i >= 0 ? pair.slice(i + 1) : "").replace(/\+/g, " "));
    if (!map.has(k)) map.set(k, v);
  }
  return { pathname: pathPart, query: { get: (k: string) => map.get(k) ?? null, has: (k: string) => map.has(k), raw: qs } };
}

/** What the Hub's sanitiser adds to links: data-host (the real host) and data-mismatch (the domain the text shows). */
function markLinks(html: string): string {
  return html.replace(/<a\b([^>]*?)\shref="([^"]+)"([^>]*)>([\s\S]*?)<\/a>/gi, (all, pre: string, href: string, post: string, inner: string) => {
    const host = linkHost(href.replace(/&amp;/g, "&"));
    if (!host || /data-host=/.test(pre + post)) return all;
    const text = inner.replace(/<[^>]+>/g, "").replace(/&amp;/g, "&");
    const shown = linkMismatch(href, text);
    return `<a${pre} href="${href}"${post} data-host="${host}"${shown ? ` data-mismatch="${shown}"` : ""}>${inner}</a>`;
  });
}

/** POST /ai/translate in the demo: a canned translation of Lena's German mail, a marked copy otherwise. */
function fakeTranslation(body: MessageBody, target: string): { text: string; sourceLanguage?: string } {
  const lines = (body.text ?? "").split("\n");
  const main = (body.quoteLine !== undefined ? lines.slice(0, body.quoteLine) : lines).join("\n").trim();
  const german = /\b(und|der|die|das|ich|du|nicht|für)\b/i.test(main);
  const lang = target.toLowerCase().split("-")[0]!;
  if (german && lang === "en") {
    return {
      sourceLanguage: "de",
      text: "Hello Jordan,\n\nthanks for the quick reply! I've entered the dates; the current overview is here: https://northwind.studio/plan/januar\n\nFor the sign-off we still need your OK in the client portal.\n\nBest regards,\nLena",
    };
  }
  if (!german && lang === "de") return { sourceLanguage: "en", text: `[Demo-Übersetzung]\n\n${main}` };
  return { sourceLanguage: german ? "de" : "en", text: `[Demo translation into ${target}]\n\n${main}` };
}

/** AbortError without relying on DOMException (absent in React Native). */
function abortError(): Error {
  const D = (globalThis as { DOMException?: new (msg: string, name: string) => Error }).DOMException;
  if (typeof D === "function") return new D("Aborted", "AbortError");
  const e = new Error("Aborted");
  e.name = "AbortError";
  return e;
}

/** Blob construction that degrades on runtimes with partial Blob support. */
function makeBlob(content: string, type: string): Blob {
  try {
    return new Blob([content], { type });
  } catch {
    return { size: content.length, type, text: async () => content } as unknown as Blob;
  }
}

/**
 * Read the "file" and "inline" fields of an upload body. Browsers/Node have
 * FormData.get; React Native's FormData only exposes getParts().
 */
function readUpload(body: unknown): { file: { name?: string; type?: string; size?: number; blob?: Blob } | null; inline: boolean; signature?: string } {
  const form = body as { get?: (k: string) => unknown; getParts?: () => Array<{ fieldName: string; string?: string; name?: string; type?: string; uri?: string }> };
  if (form && typeof form.get === "function") {
    const f = form.get("file") as (Blob & { name?: string }) | null;
    const sig = form.get("signature");
    return { file: f ? { name: f.name, type: f.type, size: f.size, blob: f } : null, inline: form.get("inline") === "1", signature: typeof sig === "string" ? sig : undefined };
  }
  if (form && typeof form.getParts === "function") {
    const parts = form.getParts();
    const f = parts.find((p) => p.fieldName === "file");
    const inline = parts.find((p) => p.fieldName === "inline")?.string === "1";
    const signature = parts.find((p) => p.fieldName === "signature")?.string;
    return { file: f ? { name: f.name, type: f.type, size: 0 } : null, inline, signature };
  }
  return { file: null, inline: false };
}

/**
 * The size the Hub shows a signature picture at (sigimage.Prepare): it keeps at most twice the
 * display box (400 × 300 CSS pixels, a handwritten one 300 × 150) and shows that bitmap as large
 * as it is, at most the box. Exported for tests.
 */
export function signatureDisplaySizeFor(width: number, height: number, kind: string): { width: number; height: number } {
  const [maxW, maxH] = kind === "handwriting" ? [300, 150] : [400, 300];
  // What the Hub keeps: scaled down to fit 2× the display box.
  const keep = Math.min(1, (2 * maxW) / width, (2 * maxH) / height);
  const w = Math.max(1, Math.round(width * keep));
  const h = Math.max(1, Math.round(height * keep));
  const scale = Math.min(1, maxW / w, maxH / h);
  return { width: Math.max(1, Math.round(w * scale)), height: Math.max(1, Math.round(h * scale)) };
}

/** Where the runtime can decode pictures (a browser), the size to show a signature picture at. */
async function signatureDisplaySize(blob: Blob | undefined, kind: string): Promise<{ width: number; height: number } | null> {
  const decode = (globalThis as { createImageBitmap?: (b: Blob) => Promise<{ width: number; height: number; close?: () => void }> }).createImageBitmap;
  if (!blob || typeof decode !== "function") return null;
  try {
    const bmp = await decode(blob);
    const size = signatureDisplaySizeFor(bmp.width, bmp.height, kind);
    bmp.close?.();
    return size;
  } catch {
    throw new HttpError(400, "invalid_request", "Signature pictures must be PNG, JPEG or GIF files");
  }
}

function minimalPdf(title: string): string {
  const text = title.replace(/[()\\]/g, "");
  const stream = `BT /F1 20 Tf 72 720 Td (${text}) Tj ET BT /F1 12 Tf 72 690 Td (Demo document generated by FakeHub.) Tj ET`;
  const objs = [
    "<< /Type /Catalog /Pages 2 0 R >>",
    "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
    "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
    `<< /Length ${stream.length} >>\nstream\n${stream}\nendstream`,
    "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
  ];
  let out = "%PDF-1.4\n";
  const offsets: number[] = [];
  objs.forEach((o, i) => {
    offsets.push(out.length);
    out += `${i + 1} 0 obj\n${o}\nendobj\n`;
  });
  const xref = out.length;
  out += `xref\n0 ${objs.length + 1}\n0000000000 65535 f \n${offsets.map((o) => `${String(o).padStart(10, "0")} 00000 n \n`).join("")}`;
  out += `trailer\n<< /Size ${objs.length + 1} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF`;
  return out;
}

function encodeListCursor(t: ThreadSummary): string {
  return JSON.stringify({ p: t.pinned ? 1 : 0, k: threadSortKey(t), i: t.id, m: t.messageId, f: t.lastFrom, s: t.subject, z: t.size });
}

/** The sort position a cursor stands for, as a thread summary `compareThreads` can take. */
function decodeListCursor(cursor: string): ThreadSummary | null {
  try {
    const c = JSON.parse(cursor) as { p?: number; k?: string; i?: string; m?: string; f?: ThreadSummary["lastFrom"]; s?: string; z?: number };
    if (typeof c.k !== "string" || typeof c.i !== "string") return null;
    return { id: c.i, lastMessageAt: c.k, pinned: !!c.p, messageId: c.m, lastFrom: c.f, subject: c.s ?? "", size: c.z } as ThreadSummary;
  } catch {
    return null;
  }
}

/** In-memory WebSocket connected to a FakeHub. */
export class FakeSocket implements SocketLike {
  readyState = 0;
  authed = false;
  onopen: ((ev: unknown) => void) | null = null;
  onmessage: ((ev: { data: unknown }) => void) | null = null;
  onclose: ((ev: { code?: number; reason?: string }) => void) | null = null;
  onerror: ((ev: unknown) => void) | null = null;

  constructor(private hub: FakeHub) {
    setTimeout(() => {
      if (this.readyState !== 0) return;
      if (hub.offline || hub.blockSockets) {
        this.readyState = 3;
        this.onerror?.({});
        this.onclose?.({ code: 1006 });
        return;
      }
      this.readyState = 1;
      hub.attach(this);
      this.onopen?.({});
      if (hub.signedIn) {
        this.authed = true;
        this.deliver(hub.hello());
      } else {
        this.deliver({ type: "error", code: "unauthorized", message: "Sign in to continue" });
        this.serverClose();
      }
    }, 0);
  }

  send(data: string): void {
    if (this.readyState !== 1) throw new Error("socket not open");
    let msg: { type: string; token?: string };
    try {
      msg = JSON.parse(data) as { type: string; token?: string };
    } catch {
      return;
    }
    if (msg.type === "ping") this.deliver({ type: "pong" });
    if (msg.type === "auth" && !this.authed && this.hub.signedIn) {
      this.authed = true;
      this.deliver(this.hub.hello());
    }
  }

  deliver(msg: ServerWsMessage): void {
    if (this.readyState !== 1) return;
    const data = JSON.stringify(msg);
    setTimeout(() => this.onmessage?.({ data }), 0);
  }

  close(code = 1000): void {
    if (this.readyState >= 2) return;
    this.readyState = 3;
    this.hub.detach(this);
    setTimeout(() => this.onclose?.({ code }), 0);
  }

  /** Server-initiated close. */
  serverClose(): void {
    this.close(1006);
  }
}
