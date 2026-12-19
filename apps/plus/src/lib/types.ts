/** Shapes of the Postern+ service API (docs/dev/plus/API.md). */
import type { EncryptionKDF } from "@postern/protocol";

export type Lang = "en" | "de";
export type PlanId = "plus" | "family";
export type Period = "month" | "year";

export interface Plan {
  id: PlanId;
  name: string;
  people: number;
  mailboxes: number;
  storageGb: number;
  prices: Record<Period, number>;
  currency: string;
}

export interface Config {
  env: "development" | "staging" | "production";
  beta: boolean;
  /** false: Postern+ is free and invite-only; no plans, prices or billing anywhere. */
  billing?: boolean;
  turnstileSiteKey?: string;
  passkeys: boolean;
  plans: Plan[];
  trialDays: number;
  webAppHint?: string;
  downloads: Partial<Record<"ios" | "mac" | "windows" | "android" | "linux", string>>;
  siteUrl: string;
  legal?: Partial<Record<"imprint" | "privacy" | "imprintDe" | "privacyDe", string>>;
  fakeBilling?: boolean;
  /** One web address for every customer (webmail.posternmail.app); absent: the Hub's own address. */
  webmailUrl?: string;
}

export interface Account {
  id: string;
  email: string;
  name: string;
  lang: Lang;
  createdAt: string;
  operator: boolean;
  totpEnabled: boolean;
  passkeyCount: number;
  recoveryCodesLeft: number;
  pendingEmail: string | null;
}

export type HubStatus = "provisioning" | "running" | "stopped" | "deleting" | "failed";

export interface HubInfo {
  id: string;
  url: string;
  status: HubStatus;
  role: "owner" | "member";
  encryptionSet: boolean;
  hubUserId: string;
}

export type SubStatus = "trial" | "active" | "past_due" | "canceled" | "read_only" | "deleted";

export interface PaymentMethod {
  brand: string;
  last4: string;
  expMonth: number;
  expYear: number;
}

export interface Subscription {
  id: string;
  plan: PlanId;
  period: Period;
  status: SubStatus;
  trialEndsAt: string | null;
  periodEndsAt: string | null;
  cancelAtPeriodEnd: boolean;
  graceEndsAt: string | null;
  readOnlyEndsAt: string | null;
  paymentMethod: PaymentMethod | null;
  coupon: { code: string; percentOff: number } | null;
  nextCharge: { at: string; amount: number; currency: string } | null;
  members: number;
  seats: number;
  usage: { mailboxes: number; storageBytes: number };
}

export type Need = "encryption" | "plan" | "hub";

export interface Session {
  account: Account;
  hub: HubInfo | null;
  subscription: Subscription | null;
  needs: Need[];
  recommend2fa: boolean;
}

export interface MfaChallenge {
  mfa: { token: string; methods: ("totp" | "recovery" | "passkey")[] };
}

export interface AuditEntry {
  at: string;
  action: string;
  detail?: string;
  ip?: string;
  actor?: string;
  accountEmail?: string;
}

export interface Passkey {
  id: string;
  name: string;
  createdAt: string;
  lastUsedAt: string | null;
}

export interface PortalSession {
  id: string;
  current: boolean;
  device: string;
  ip: string;
  createdAt: string;
  lastSeenAt: string;
}

export interface Encryption {
  set: boolean;
  locked: boolean;
  hubUserId: string;
  kdf?: EncryptionKDF;
  wrappedK?: string;
  wrappedKRecovery?: string;
  wrappedDek?: string;
}

export interface Invoice {
  id: string;
  number: string;
  issuedAt: string;
  periodStart: string;
  periodEnd: string;
  description: string;
  subtotal: number;
  discount: number;
  total: number;
  tax: number;
  currency: string;
  status: "paid" | "open" | "failed" | "refunded";
  htmlUrl: string;
  pdfUrl: string;
}

export interface Checkout {
  id: string;
  mode: "subscribe" | "update";
  email: string;
  plan: PlanId;
  period: Period;
  planName: string;
  subtotal: number;
  discount: number;
  total: number;
  currency: string;
  couponCode: string | null;
  status: "open" | "complete" | "expired";
  returnUrl: string;
  testCards?: { number: string; label: string }[];
}

export interface FamilyMember {
  accountId: string;
  name: string;
  email: string;
  role: "owner" | "member";
  joinedAt: string;
}

export interface FamilyInvite {
  id: string;
  email: string;
  createdAt: string;
  expiresAt: string;
}

export interface Family {
  seats: number;
  members: FamilyMember[];
  invites: FamilyInvite[];
}

export interface InviteInfo {
  ownerName: string;
  email: string;
  valid: boolean;
  accountExists: boolean;
}

export interface DataExport {
  id: string;
  status: "building" | "ready" | "failed" | "expired";
  createdAt: string;
  expiresAt: string;
  size: number;
}

export interface OpsOverview {
  customers: number;
  hubs: { running: number; stopped: number; failed: number };
  trials: number;
  active: number;
  pastDue: number;
  readOnly: number;
  betaCodes: number;
  version: string;
}

export interface OpsCustomer {
  accountId: string;
  email: string;
  name: string;
  createdAt: string;
  plan: PlanId | null;
  period: Period | null;
  status: SubStatus | null;
  hubId: string | null;
  hubStatus: HubStatus | null;
  /** The subscription the development clock acts on. */
  subscriptionId?: string | null;
  members: number;
  mailboxes: number;
  storageBytes: number;
  lastSeenAt: string | null;
  suspended: boolean;
}

/** API.md: OpsCustomer plus audit, invoices and the members (a list here, a count in the list). */
export interface OpsCustomerDetail extends Omit<OpsCustomer, "members"> {
  audit: AuditEntry[];
  invoices: Invoice[];
  members: FamilyMember[] | number;
}

export interface OpsHub {
  id: string;
  ownerEmail: string;
  status: HubStatus;
  health: {
    ok: boolean;
    version: string;
    users: number;
    mailboxes: number;
    storageBytes: number;
    indexLocked: boolean;
    checkedAt: string;
    error?: string;
  } | null;
}

export interface BetaCode {
  code: string;
  note: string;
  maxUses: number;
  uses: number;
  createdAt: string;
  expiresAt: string | null;
}

export interface Page<T> {
  items: T[];
  next: string | null;
}
