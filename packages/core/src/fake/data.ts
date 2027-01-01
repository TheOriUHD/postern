/**
 * Deterministic demo data for FakeHub: one user with three mailboxes
 * (Gmail personal, Outlook work, Fastmail family), folders, tags, spaces,
 * contacts and ~200 realistic threads — conversations, notifications,
 * newsletters, receipts, invites, attachments, VIPs, a phishing attempt.
 */
import { siteDomainOf } from "../util/address";
import type {
  Address,
  Attachment,
  CalendarInvite,
  Contact,
  Draft,
  EmbeddedMessage,
  Folder,
  FolderRole,
  ID,
  Identity,
  LibrarySignature,
  InboxCategory,
  Mailbox,
  Message,
  MessageSignature,
  OutboxItem,
  Rule,
  RiskLevel,
  SecurityWarning,
  Space,
  Split,
  Tag,
  Template,
  User, FlagColor } from "@postern/protocol";

export function rng(seed: number): () => number {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

export interface BodyRecord {
  html: string;
  text: string;
  /** Remote image URLs referenced by the HTML (blocked unless loaded). */
  remoteImages: number;
  trackers: number;
  /** Where the quoted history starts in `text` (MessageBody.quoteLine). */
  quoteLine?: number;
  signature?: MessageSignature;
  /** Companies behind the trackers (fewer than `trackers` when some are only recognised by shape). */
  trackerNames?: string[];
  /** Links whose tracking parameters the Hub removed. */
  linksCleaned?: number;
}

export interface AttachmentData {
  contentType: string;
  /** eml: an attached message (its EmbeddedMessage is in DemoData.embedded); file: any other document. */
  kind: "image" | "pdf" | "text" | "eml" | "file";
  seed: number;
  filename: string;
}

export interface ThreadMeta {
  id: ID;
  pinned: boolean;
  muted: boolean;
  /** "Notify me about replies". */
  notifyReplies?: boolean;
  snoozedUntil?: string;
  followUpAt?: string;
  /** When a snooze brought the thread back: it sorts as if its newest mail had arrived then. */
  bumpedAt?: string;
  category: InboxCategory;
  screened: boolean;
  /** Flag colour and due date chosen in Postern (while flagged). */
  flagColor?: FlagColor;
  flagDueAt?: string;
  /** Row color in the mail list. */
  color?: FlagColor;
}

export interface DemoData {
  user: User;
  mailboxes: Mailbox[];
  folders: Folder[];
  identities: Identity[];
  signatures: LibrarySignature[];
  spaces: Space[];
  tags: Tag[];
  contacts: Contact[];
  rules: Rule[];
  splits: Split[];
  templates: Template[];
  drafts: Draft[];
  outbox: OutboxItem[];
  messages: Message[];
  threads: ThreadMeta[];
  bodies: Map<ID, BodyRecord>;
  attachments: Map<ID, AttachmentData>;
  /** Attached messages (GET /attachments/{id}/message), by attachment id. */
  embedded: Map<ID, EmbeddedMessage>;
}

const iso = (d: Date) => d.toISOString();

type MbKey = "personal" | "work" | "family";

interface Person extends Address {
  vip?: boolean;
  firstTime?: boolean;
}

const P = {
  priya: { name: "Priya Raman", email: "priya@northwind.studio", vip: true },
  tomas: { name: "Tomás Herrera", email: "tomas@northwind.studio" },
  lena: { name: "Lena Fischer", email: "lena@northwind.studio" },
  grace: { name: "Grace Liu", email: "grace.liu@northwind.studio" },
  omar: { name: "Omar Siddiqui", email: "omar@northwind.studio" },
  kwame: { name: "Kwame Mensah", email: "kwame@acme-logistics.com", vip: true },
  sofia: { name: "Sofia Marchetti", email: "sofia.marchetti@globex.io" },
  hiroshi: { name: "Hiroshi Tanaka", email: "hiroshi.tanaka@fastmail.jp" },
  amara: { name: "Amara Nwosu", email: "amara@talentbridge.co" },
  sam: { name: "Sam Ellis", email: "sam.ellis@gmail.com", vip: true },
  ruth: { name: "Ruth Ellis", email: "ruth.ellis@icloud.com", vip: true },
  noor: { name: "Noor Haddad", email: "noor.haddad@proton.me" },
  dmitri: { name: "Dmitri Volkov", email: "dmitri@volkov.dev" },
  ana: { name: "Ana Souza", email: "ana.souza@outlook.com" },
  jess: { name: "Jess Moreau", email: "jess@ellis.family" },
  school: { name: "Maple Grove Elementary", email: "office@maplegrove.school" },
  ben: { name: "Ben Carter", email: "ben@carterroofing.com" },
  vet: { name: "Riverside Vet Clinic", email: "hello@riversidevet.care" },
  gitforge: { name: "GitForge", email: "notifications@gitforge.dev" },
  trackline: { name: "Trackline", email: "notify@trackline.app" },
  ledgerly: { name: "Ledgerly", email: "receipts@ledgerly.com" },
  bank: { name: "Harbor Bank", email: "alerts@harborbank.com" },
  nordic: { name: "Nordic Air", email: "booking@nordicair.travel" },
  parcel: { name: "Parcel Post", email: "tracking@parcelpost.delivery" },
  cartwheel: { name: "Cartwheel", email: "orders@cartwheel.shop" },
  calendar: { name: "Calendar", email: "calendar-notification@northwind.studio" },
  longread: { name: "The Long Read Weekly", email: "editors@longreadweekly.com" },
  frontend: { name: "Frontend Field Notes", email: "hello@frontendfieldnotes.dev" },
  slowfood: { name: "Slow Kitchen Club", email: "recipes@slowkitchen.club" },
  city: { name: "Cityscape Events", email: "weekend@cityscape.events" },
  phish: { name: "Harbor Bank Security", email: "security@harb0r-bank-alerts.com" },
  parcelScam: { name: "DHL Paket", email: "noreply@dhl.paket-status.x7kqz2.top" },
  impostor: { name: "Priya Raman", email: "priya.raman.office@gmail.com" },
  newsender1: { name: "Leo Brandt", email: "leo@brandt-consulting.de", firstTime: true },
  newsender2: { name: "Marisol Vega", email: "marisol@vegaphoto.studio", firstTime: true },
  newsender3: { name: "Growth Partners", email: "outreach@growthpartners.biz", firstTime: true },
} satisfies Record<string, Person>;

type PKey = keyof typeof P;

/** An attached message in the demo (becomes an EmbeddedMessage; its own attachments nest). */
interface EmbeddedTpl {
  subject: string;
  from: Address;
  to: Address[];
  daysAgo: number;
  html?: string;
  text: string;
  quoteLine?: number;
  signature?: MessageSignature;
  attachments?: AttTpl[];
}

interface AttTpl {
  filename: string;
  kind: "image" | "pdf" | "text" | "eml" | "file";
  size: number;
  contentType?: string;
  embedded?: EmbeddedTpl;
}

interface MsgTpl {
  from: PKey | "me";
  to?: Array<PKey | "me">;
  cc?: Array<PKey | "me">;
  body: string;
  /** The body's HTML as the Hub sends it (data-quote and all); else made from `body`. */
  html?: string;
  quoteLine?: number;
  signature?: MessageSignature;
  /** Remote pictures in `html`. */
  remoteImages?: number;
  minutesAfter?: number;
  attachments?: AttTpl[];
}

interface ThreadTpl {
  mb: MbKey;
  subject: string;
  category: InboxCategory;
  daysAgo: number;
  hour?: number;
  loc?: "inbox" | "archive" | "sent" | "trash" | "spam";
  folder?: string;
  msgs: MsgTpl[];
  unread?: boolean;
  flagged?: boolean;
  pinned?: boolean;
  muted?: boolean;
  snoozeDays?: number;
  followUpDays?: number;
  tags?: string[];
  screened?: boolean;
  invite?: Omit<CalendarInvite, "start" | "end"> & { startDays: number; startHour: number; hours: number };
  warnings?: SecurityWarning[];
  /** "scamCheck": the verdict on the newest message, and what the AI check said. */
  risk?: RiskLevel;
  aiCheck?: { verdict: "legit" | "suspicious" | "dangerous"; score: number; reason: string };
  newsletter?: { accent: string; kicker: string; items: Array<{ title: string; blurb: string }>; images: number };
  unsubscribe?: boolean;
}

const SIGS: Record<MbKey, string> = {
  work: "Jordan Ellis<br>Product Lead · Northwind Studio",
  personal: "— Jordan",
  family: "Jordan",
};

const CONVERSATIONS: ThreadTpl[] = [
  {
    mb: "work",
    subject: "Q4 planning — agenda and pre-reads",
    category: "people",
    daysAgo: 0,
    hour: 8,
    pinned: true,
    unread: true,
    tags: ["Urgent"],
    msgs: [
      {
        from: "priya",
        to: ["me", "tomas", "lena"],
        body:
          "Morning all,\n\nAhead of Thursday's planning session I've put the agenda and the three pre-reads in the shared folder. Please skim the retention analysis before we meet — it changes how I think about the onboarding work.\n\nAgenda:\n1. Where Q3 landed (15 min)\n2. Retention deep-dive (30 min)\n3. Bets for Q4 — each of you brings one (45 min)\n\nIf you can't make the full two hours, tell me today so I can reshuffle.",
        attachments: [{ filename: "Q4-planning-agenda.pdf", kind: "pdf", size: 184_320 }],
      },
    ],
  },
  {
    mb: "work",
    subject: "Acme renewal — signed contract",
    category: "people",
    daysAgo: 0,
    hour: 10,
    unread: true,
    flagged: true,
    tags: ["Clients"],
    folder: "Clients/Acme",
    msgs: [
      { from: "me", to: ["kwame"], body: "Hi Kwame,\n\nAttached is the renewal with the revised SLA language we discussed on Tuesday. Section 4.2 now caps response times at four business hours for P1 issues.\n\nLet me know if legal has any further notes." },
      {
        from: "kwame",
        to: ["me"],
        cc: ["grace"],
        minutesAfter: 1440,
        body: "Jordan,\n\nAll signed — countersigned copy attached. Thanks for turning the SLA changes around so quickly; our ops team was very happy with 4.2.\n\nGrace, invoice details are on page 6. Looking forward to another year.\n\nBest,\nKwame",
        attachments: [{ filename: "Acme-Northwind-Renewal-2027-signed.pdf", kind: "pdf", size: 1_248_000 }],
      },
    ],
  },
  {
    mb: "personal",
    subject: "Photos from the lake 📸",
    category: "people",
    daysAgo: 0,
    hour: 7,
    unread: true,
    msgs: [
      {
        from: "sam",
        to: ["me"],
        body: "Finally got these off my camera. The one of the dock at sunrise is my favourite — I think it'd look great printed for Mom's birthday?\n\nAlso: same weekend next year? I already asked about the cabin.",
        attachments: [
          { filename: "dock-sunrise.jpg", kind: "image", size: 2_840_000 },
          { filename: "canoe.jpg", kind: "image", size: 3_120_000 },
          { filename: "campfire.jpg", kind: "image", size: 2_210_000 },
        ],
      },
    ],
  },
  {
    mb: "work",
    subject: "Invitation: Design review — onboarding v2",
    category: "people",
    daysAgo: 0,
    hour: 9,
    unread: true,
    invite: {
      method: "REQUEST",
      uid: "design-review-onboarding-v2@northwind.studio",
      summary: "Design review — onboarding v2",
      allDay: false,
      location: "Studio 3 / video link in description",
      organizer: { name: "Tomás Herrera", email: "tomas@northwind.studio" },
      attendees: [
        { name: "Tomás Herrera", email: "tomas@northwind.studio", status: "accepted" },
        { name: "Lena Fischer", email: "lena@northwind.studio", status: "tentative" },
        { name: "Jordan Ellis", email: "jordan@northwind.studio", status: "needs-action" },
      ],
      myStatus: "needs-action",
      description: "Walk through the new onboarding flow end to end, on a phone.",
      timeZone: "Europe/Berlin",
      startDays: 3,
      startHour: 14,
      hours: 1,
    },
    msgs: [
      {
        from: "tomas",
        to: ["me", "lena"],
        body: "Let's walk through the new onboarding flow end to end. I'll have the prototype running on a phone so we can feel the transitions, not just look at frames.\n\nPlease bring your notes from the usability sessions.",
      },
    ],
  },
  {
    mb: "work",
    subject: "Prototype feedback — inbox empty state",
    category: "people",
    daysAgo: 1,
    hour: 16,
    msgs: [
      { from: "tomas", to: ["me"], body: "Pushed a new build of the empty state. Tried three versions of the illustration; I'm leaning toward the quieter one. Thoughts?" },
      { from: "me", to: ["tomas"], minutesAfter: 35, body: "The quiet one, definitely. The animated version is lovely the first time and tiring the fifth. Can we keep a tiny bit of motion on first view only?" },
      { from: "tomas", to: ["me"], minutesAfter: 80, body: "Yes — first view per day, then static. Will update tonight." },
      { from: "lena", to: ["tomas", "me"], minutesAfter: 140, body: "Small note from the eng side: the static version is also 40 KB lighter. +1 from me." },
    ],
  },
  {
    mb: "work",
    subject: "Re: Hiring — senior engineer loop",
    category: "people",
    daysAgo: 1,
    hour: 11,
    folder: "Hiring",
    loc: "inbox",
    unread: true,
    msgs: [
      { from: "amara", to: ["me"], body: "Hi Jordan,\n\nHiroshi has confirmed for the onsite loop next Wednesday. I've attached his updated CV and the take-home he submitted.\n\nCould you take the product-sense interview at 11:00?", attachments: [{ filename: "Hiroshi_Tanaka_CV.pdf", kind: "pdf", size: 220_000 }] },
      { from: "me", to: ["amara"], minutesAfter: 90, body: "Happy to. Please send me the scorecard template beforehand." },
      { from: "amara", to: ["me"], minutesAfter: 400, body: "Done — it's in your calendar invite. Thanks!" },
    ],
  },
  {
    mb: "work",
    subject: "Invoice #2026-114 from Globex",
    category: "people",
    daysAgo: 2,
    hour: 9,
    folder: "Invoices",
    loc: "inbox",
    tags: ["Clients"],
    followUpDays: 2,
    msgs: [
      { from: "sofia", to: ["me"], cc: ["grace"], body: "Hello Jordan,\n\nPlease find attached our invoice for the September design sprint. Payment terms are net 30 as usual.\n\nKind regards,\nSofia", attachments: [{ filename: "Globex-Invoice-2026-114.pdf", kind: "pdf", size: 96_000 }] },
    ],
  },
  {
    mb: "personal",
    subject: "Sunday lunch?",
    category: "people",
    daysAgo: 1,
    hour: 19,
    unread: true,
    msgs: [
      { from: "ruth", to: ["me", "sam"], body: "I'm making the lemon chicken. 1pm? Bring the kids if they're free, and Sam, please bring that bread again." },
      { from: "sam", to: ["ruth", "me"], minutesAfter: 25, body: "Bread is non-negotiable. See you at 1!" },
    ],
  },
  {
    mb: "personal",
    subject: "Climbing Thursday — new route at the gym",
    category: "people",
    daysAgo: 2,
    hour: 18,
    msgs: [
      { from: "dmitri", to: ["me", "noor"], body: "They reset the overhang wall. There's a purple 6b that looks brutal. Thursday 7pm?" },
      { from: "noor", to: ["dmitri", "me"], minutesAfter: 20, body: "In. I'll bring chalk, someone else bring snacks." },
      { from: "me", to: ["dmitri", "noor"], minutesAfter: 60, body: "Count me in. Snacks are on me." },
    ],
  },
  {
    mb: "family",
    subject: "Field trip permission slip — due Friday",
    category: "people",
    daysAgo: 0,
    hour: 7,
    unread: true,
    folder: "School",
    loc: "inbox",
    msgs: [
      { from: "school", to: ["me"], body: "Dear families,\n\nYear 3 will visit the Natural History Museum on the 21st. Please sign and return the attached permission slip by Friday. Packed lunches are needed; the school will provide water.\n\nThank you,\nMaple Grove Office", attachments: [{ filename: "permission-slip-museum.pdf", kind: "pdf", size: 64_000 }] },
    ],
  },
  {
    mb: "family",
    subject: "Roof repair quote",
    category: "people",
    daysAgo: 4,
    hour: 13,
    folder: "House",
    loc: "inbox",
    snoozeDays: 2,
    msgs: [
      { from: "ben", to: ["me", "jess"], body: "Hi both,\n\nAs promised, here's the quote for the flashing and the two cracked tiles. We can schedule for the week of the 18th if the weather holds.\n\nBen", attachments: [{ filename: "Carter-Roofing-Quote-1182.pdf", kind: "pdf", size: 140_000 }] },
      { from: "jess", to: ["ben", "me"], minutesAfter: 300, body: "Thanks Ben — Jordan and I will look this weekend and get back to you." },
    ],
  },
  {
    mb: "family",
    subject: "Milo's vaccination reminder",
    category: "notifications",
    daysAgo: 3,
    hour: 10,
    msgs: [{ from: "vet", to: ["me"], body: "Milo is due for his annual booster. Reply to this email or book online to choose a time. We have openings on weekday mornings." }],
  },
  {
    mb: "work",
    subject: "Retention analysis — first cut",
    category: "people",
    daysAgo: 3,
    hour: 15,
    loc: "archive",
    msgs: [
      { from: "lena", to: ["me", "priya"], body: "Rough numbers: week-4 retention is up 6 points for people who connect a second mailbox during onboarding. Small sample, but the effect holds across cohorts.\n\nNotebook link in the doc." },
      { from: "priya", to: ["lena", "me"], minutesAfter: 45, body: "This is the headline for Thursday. Lena, can you add the confidence intervals?" },
      { from: "lena", to: ["priya", "me"], minutesAfter: 200, body: "Added. Still significant at 95%." },
    ],
  },
  {
    mb: "work",
    subject: "Offsite logistics",
    category: "people",
    daysAgo: 6,
    hour: 12,
    muted: true,
    msgs: [
      { from: "omar", to: ["me", "priya", "tomas", "lena", "grace"], body: "Booked the lodge for the 14th–16th. Train tickets coming separately. Dietary requirements to me by Monday please!" },
      { from: "grace", to: ["omar", "me", "priya", "tomas", "lena"], minutesAfter: 30, body: "Vegetarian here. Thanks Omar!" },
      { from: "tomas", to: ["omar", "me", "priya", "lena", "grace"], minutesAfter: 50, body: "No restrictions, but I will absolutely eat all the cheese." },
      { from: "lena", to: ["omar", "me", "priya", "tomas", "grace"], minutesAfter: 90, body: "Lactose-free please 🙏" },
      { from: "priya", to: ["omar", "me", "tomas", "lena", "grace"], minutesAfter: 120, body: "Nothing for me. Can we get a room with a whiteboard?" },
    ],
  },
  {
    mb: "personal",
    subject: "Your trip to Lisbon — booking confirmed",
    category: "notifications",
    daysAgo: 5,
    hour: 9,
    folder: "Travel",
    loc: "inbox",
    flagged: true,
    msgs: [{ from: "nordic", to: ["me"], body: "Booking reference: NX7Q2L\n\nOutbound: Fri 12 Dec, 07:40 → 10:15\nReturn: Mon 15 Dec, 18:05 → 22:30\n\nOnline check-in opens 24 hours before departure. Add a bag or choose your seat from Manage booking.", attachments: [{ filename: "e-ticket-NX7Q2L.pdf", kind: "pdf", size: 88_000 }] }],
  },
  {
    mb: "personal",
    subject: "Book club: November pick",
    category: "people",
    daysAgo: 8,
    hour: 20,
    loc: "archive",
    msgs: [
      { from: "ana", to: ["me", "noor"], body: "Voting closes Sunday! Current front-runner is the lighthouse novel. Strong opinions welcome." },
      { from: "noor", to: ["ana", "me"], minutesAfter: 120, body: "Lighthouse novel gets my vote. Short chapters = I will actually finish it." },
    ],
  },
  {
    mb: "work",
    subject: "Partnership opportunity",
    category: "people",
    daysAgo: 1,
    hour: 14,
    screened: true,
    aiCheck: { verdict: "legit", score: 8, reason: "An ordinary business enquiry." },
    msgs: [{ from: "newsender1", to: ["me"], body: "Hello Jordan,\n\nI run a small consultancy helping product teams in the DACH region with localisation. Would you be open to a 20-minute call next week?\n\nBest regards,\nLeo Brandt" }],
  },
  {
    mb: "personal",
    subject: "Portrait session availability",
    category: "people",
    daysAgo: 2,
    hour: 11,
    screened: true,
    msgs: [{ from: "newsender2", to: ["me"], body: "Hi! Your sister passed on your address — I have a few autumn portrait slots left in the park. Happy to send examples." }],
  },
  {
    mb: "work",
    subject: "10x your pipeline in 30 days",
    category: "people",
    daysAgo: 0,
    hour: 6,
    screened: true,
    msgs: [{ from: "newsender3", to: ["me"], body: "Hi Jordan, quick question — who handles growth at Northwind? We help studios like yours book 40+ meetings a month." }],
  },
  {
    mb: "personal",
    subject: "Unusual sign-in detected — verify your account",
    category: "notifications",
    daysAgo: 0,
    hour: 5,
    unread: true,
    warnings: [
      { kind: "lookalike_domain", message: "The sender's domain harb0r-bank-alerts.com looks like harborbank.com but isn't." },
      { kind: "link_mismatch", message: "A link says harborbank.com but goes somewhere else." },
    ],
    risk: "dangerous",
    msgs: [{ from: "phish", to: ["me"], body: "We detected an unusual sign-in to your account. To avoid suspension, verify your identity within 24 hours using the secure link below.\n\nVerify now: https://harborbank.com/verify" }],
  },
  {
    mb: "personal",
    subject: "Your parcel is waiting: pay the customs fee",
    category: "notifications",
    daysAgo: 0,
    hour: 6,
    unread: true,
    warnings: [
      { kind: "brand_impersonation", message: "The sender uses DHL's name, but x7kqz2.top is not DHL." },
      { kind: "suspicious_domain", message: "The sender's domain x7kqz2.top looks made up." },
      { kind: "suspicious_link", message: "A link leads to an address that imitates DHL." },
    ],
    risk: "dangerous",
    aiCheck: { verdict: "dangerous", score: 96, reason: "It asks for a payment under a parcel company's name from an unrelated address." },
    msgs: [
      {
        from: "parcelScam",
        to: ["me"],
        body: "Dear customer,\n\nYour parcel is held at our depot. Pay the customs fee of 1.99 EUR within 24 hours or it will be returned.\n\nTrack and pay: https://dhl.paket-status.x7kqz2.top/pay",
        html: '<div><img src="https://dhl.paket-status.x7kqz2.top/logo.png" width="120" height="32" alt="DHL"><p>Dear customer,</p><p>Your parcel is held at our depot. Pay the customs fee of 1.99 EUR within 24 hours or it will be returned.</p><p><a href="https://dhl.paket-status.x7kqz2.top/pay">Track and pay</a></p></div>',
        remoteImages: 1,
      },
    ],
  },
  {
    mb: "work",
    subject: "Draft: blog post on calm notifications",
    category: "people",
    daysAgo: 9,
    hour: 10,
    loc: "sent",
    msgs: [{ from: "me", to: ["priya"], body: "Here's the outline. The thesis: most notifications are interruptions we agreed to by accident. We should make the quiet path the default." }],
  },
  {
    mb: "work",
    subject: "Accessibility audit results",
    category: "people",
    daysAgo: 12,
    hour: 14,
    loc: "archive",
    tags: ["Read later"],
    msgs: [{ from: "lena", to: ["me", "tomas"], body: "Audit is back. Mostly good: focus order and contrast pass. Two issues: the date picker isn't reachable by keyboard, and toast messages aren't announced to screen readers.", attachments: [{ filename: "a11y-audit-oct.pdf", kind: "pdf", size: 412_000 }] }],
  },
  {
    mb: "family",
    subject: "Parents' evening sign-up",
    category: "people",
    daysAgo: 10,
    hour: 8,
    folder: "School",
    loc: "archive",
    msgs: [{ from: "school", to: ["me"], body: "Parents' evening is on the 27th. Choose a 10-minute slot using the form. Slots fill quickly." }],
  },
  {
    mb: "personal",
    subject: "Housewarming 🎉",
    category: "people",
    daysAgo: 14,
    hour: 18,
    loc: "archive",
    msgs: [
      { from: "noor", to: ["me", "dmitri", "ana"], body: "We finally unpacked the last box. Come over Saturday from 6? Bring nothing but yourselves." },
      { from: "me", to: ["noor"], minutesAfter: 60, body: "Wouldn't miss it! Do you need a hand with anything?" },
    ],
  },
  {
    mb: "work",
    subject: "Quick question about the Globex timeline",
    category: "people",
    daysAgo: 4,
    hour: 16,
    folder: "Clients/Globex",
    loc: "inbox",
    followUpDays: -1,
    msgs: [{ from: "me", to: ["sofia"], body: "Hi Sofia,\n\nCould you confirm whether the January launch date is still firm? We need to lock the QA window this week." }],
  },  {
    mb: "personal",
    subject: "Invitation: Family planning call (every Sunday)",
    category: "people",
    daysAgo: 1,
    hour: 19,
    invite: {
      method: "REQUEST",
      uid: "family-planning-sunday@ellis.family",
      summary: "Family planning call",
      allDay: false,
      location: "Video call",
      organizer: { name: "Ruth Ellis", email: "ruth.ellis@icloud.com" },
      attendees: [
        { name: "Ruth Ellis", email: "ruth.ellis@icloud.com", status: "accepted" },
        { name: "Sam Ellis", email: "sam.ellis@gmail.com", status: "accepted" },
        { name: "Jordan Ellis", email: "jordan.ellis@gmail.com", status: "needs-action" },
      ],
      myStatus: "needs-action",
      recurring: true,
      rrule: "FREQ=WEEKLY;BYDAY=SU",
      timeZone: "Europe/Berlin",
      description: "Our weekly half hour: who drives whom, birthdays, the cabin.",
      startDays: 4,
      startHour: 18,
      hours: 0.5,
    },
    msgs: [{ from: "ruth", to: ["me", "sam"], body: "Let's make this a habit, every Sunday at six. Half an hour, I promise." }],
  },
  {
    mb: "personal",
    subject: "Canceled: Roof inspection",
    category: "people",
    daysAgo: 0,
    hour: 8,
    unread: true,
    invite: {
      method: "CANCEL",
      uid: "roof-inspection@carterroofing.com",
      summary: "Roof inspection",
      allDay: false,
      location: "Home",
      organizer: { name: "Ben Carter", email: "ben@carterroofing.com" },
      attendees: [{ name: "Jordan Ellis", email: "jordan.ellis@gmail.com", status: "accepted" }],
      myStatus: "accepted",
      startDays: 2,
      startHour: 10,
      hours: 2,
    },
    msgs: [{ from: "ben", to: ["me"], body: "Sorry, the rain moved our schedule. I'll send a new date once the forecast clears." }],
  },
];

const NEWSLETTERS: Array<{ from: PKey; accent: string; titles: string[]; kicker: string; mb: MbKey }> = [
  {
    from: "longread",
    mb: "personal",
    accent: "#8a3b12",
    kicker: "This week's essays",
    titles: [
      "The quiet economics of public libraries",
      "Why every city has a forgotten river",
      "Letters from a lighthouse keeper",
      "The last typewriter repair shop",
      "On the art of the long walk",
      "A history of the humble envelope",
      "Inside the world's slowest race",
      "What bees know about democracy",
    ],
  },
  {
    from: "frontend",
    mb: "work",
    accent: "#2f5bd3",
    kicker: "Notes from the browser",
    titles: [
      "Container queries in the wild",
      "Designing for reduced motion without losing delight",
      "The new popover API, one year on",
      "Typography that survives dark mode",
      "View transitions for real apps",
      "What 'instant' actually means",
      "Virtual lists without the jank",
      "Focus rings people don't hate",
    ],
  },
  {
    from: "slowfood",
    mb: "family",
    accent: "#3d7a3a",
    kicker: "From the slow kitchen",
    titles: ["One-pot autumn stew", "Bread that waits for you", "Pickling the last of the garden", "A Sunday ragù", "Soup for cold evenings"],
  },
  {
    from: "city",
    mb: "personal",
    accent: "#b0256b",
    kicker: "Your weekend",
    titles: ["Night market returns to the docks", "Open studios weekend", "Jazz in the botanical garden", "Free museum Sunday", "Winter lights trail opens"],
  },
];

const LENA_TEXT = [
  "Hallo Jordan,",
  "",
  "danke für die schnelle Rückmeldung! Ich habe die Termine eingetragen, die aktuelle Übersicht liegt hier: https://northwind.studio/plan/januar",
  "",
  "Für die Freigabe brauchen wir noch dein OK im Kundenportal.",
  "",
  "Viele Grüße",
  "Lena",
  "",
  "Am 17.12.2026 um 16:42 schrieb Jordan Ellis <jordan@northwind.studio>:",
  "> Hi Lena,",
  ">",
  "> passt der 12. Januar für den Kick-off? Dann können wir die Woche danach testen.",
  ">",
  "> Am 17.12.2026 um 11:05 schrieb Lena Fischer <lena@northwind.studio>:",
  ">> Ich schicke dir morgen den Entwurf für den Projektplan.",
].join("\n");

const LENA_HTML = `<div><p>Hallo Jordan,</p><p>danke für die schnelle Rückmeldung! Ich habe die Termine eingetragen, die aktuelle Übersicht liegt hier: <a href="https://northwind.studio/plan/januar">northwind.studio/plan/januar</a></p><p>Für die Freigabe brauchen wir noch dein OK im Kundenportal: <a href="https://portal-login.secure-check.net/northwind">https://portal.northwind.studio/freigabe</a></p><p>Viele Grüße<br>Lena</p><div data-quote=""><div>Am 17.12.2026 um 16:42 schrieb Jordan Ellis &lt;jordan@northwind.studio&gt;:</div><blockquote><p>Hi Lena,</p><p>passt der 12. Januar für den Kick-off? Dann können wir die Woche danach testen.</p><div>Am 17.12.2026 um 11:05 schrieb Lena Fischer &lt;lena@northwind.studio&gt;:</div><blockquote><p>Ich schicke dir morgen den Entwurf für den Projektplan.</p></blockquote></blockquote></div></div>`;

const SIGNED = (status: MessageSignature["status"], kind: MessageSignature["kind"], detail: string): MessageSignature => ({
  kind,
  status,
  signer: "Dmitri Volkov <dmitri@volkov.dev>",
  email: "dmitri@volkov.dev",
  keyId: kind === "pgp" ? "4F2A 9C1B 77D0 3E58 A1C4  0B6E 92D7 5F13 C8A0 6E21".replace(/\s+/g, "") : "9B:3E:71:0C:5A:D2:44:8F:16:E0:7B:A9:33:C5:28:D1:6F:04:BE:92:7A:13:E8:55:C0:4D:29:B6:F1:8A:63:07",
  detail,
});

const READING: ThreadTpl[] = [
  {
    mb: "work",
    subject: "Re: Projektplan Januar",
    category: "people",
    daysAgo: 0,
    hour: 9,
    unread: true,
    msgs: [
      {
        from: "lena",
        to: ["me"],
        body: LENA_TEXT,
        html: LENA_HTML,
        quoteLine: 9,
        signature: { kind: "smime", status: "valid", signer: "Lena Fischer <lena@northwind.studio>", email: "lena@northwind.studio", keyId: "5C:21:9A:0E:B4:77:3D:F2:68:11:C9:4E:A0:57:2B:D8:91:6E:03:FA:4C:B2:7D:18:E5:90:36:AF:C1:58:0D:62", detail: "Certificate issued by Sectigo Public Email Protection CA, valid until 2027-11-30" },
      },
    ],
  },
  {
    mb: "personal",
    subject: "Signed release notes, take four",
    category: "people",
    daysAgo: 1,
    hour: 11,
    msgs: [
      { from: "dmitri", to: ["me"], body: "Here are the release notes for 3.2, signed with my usual key.", signature: SIGNED("valid", "pgp", "Good signature from a key you have for dmitri@volkov.dev") },
      { from: "dmitri", to: ["me"], minutesAfter: 20, body: "Resending: my mail client added a footer after signing, so this copy won't verify.", signature: SIGNED("invalid", "pgp", "The signed content was changed after signing") },
      { from: "dmitri", to: ["me"], minutesAfter: 20, body: "Trying S/MIME with my self-made certificate instead.", signature: SIGNED("untrusted", "smime", "Self-signed certificate, not issued by a trusted authority") },
      { from: "dmitri", to: ["me"], minutesAfter: 20, body: "And with my new PGP key, which you don't have yet. Fingerprint is on my website.", signature: { ...SIGNED("unknownKey", "pgp", "No public key for this signature"), keyId: "A71E04C29D3B58F6E21C907B4D6F8A35E1027C9B" } },
    ],
  },
  {
    mb: "work",
    subject: "Budget 2027 — documents",
    category: "people",
    daysAgo: 1,
    hour: 15,
    folder: "Clients/Globex",
    msgs: [
      {
        from: "sofia",
        to: ["me"],
        body: "Hi Jordan,\n\nAttached are the budget sheet, the meeting notes and our logo for the deck. Outlook packed them into winmail.dat again, sorry about that.\n\nSofia",
        attachments: [
          { filename: "Budget 2027.xlsx", kind: "file", size: 48_200, contentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" },
          { filename: "Meeting notes.docx", kind: "file", size: 22_900, contentType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document" },
          { filename: "globex-logo.png", kind: "image", size: 18_400 },
        ],
      },
    ],
  },
  {
    mb: "work",
    subject: "Fwd: Freight offer for the Rotterdam lane",
    category: "people",
    daysAgo: 2,
    hour: 10,
    msgs: [
      {
        from: "kwame",
        to: ["me"],
        body: "Jordan,\n\nForwarding the carrier's offer as an attachment so you have their original. Their rate sheet is inside it.\n\nKwame",
        attachments: [
          {
            filename: "Freight offer.eml",
            kind: "eml",
            size: 96_400,
            embedded: {
              subject: "Offer: Rotterdam – Hamburg weekly lane",
              from: { name: "Maren Kuiper", email: "maren@lowlands-freight.nl" },
              to: [{ name: "Kwame Mensah", email: "kwame@acme-logistics.com" }],
              daysAgo: 3,
              html: `<div><p>Dear Kwame,</p><p>As discussed, our offer for the weekly lane is attached. Prices hold until 31 January.</p><p>Track any shipment at <a href="https://lowlands-freight.nl/track">lowlands-freight.nl/track</a>.</p><p>Kind regards,<br>Maren Kuiper</p><div data-quote=""><div>On Mon, 14 Dec 2026, Kwame Mensah wrote:</div><blockquote><p>Could you quote a weekly slot from January?</p></blockquote></div></div>`,
              text: "Dear Kwame,\n\nAs discussed, our offer for the weekly lane is attached. Prices hold until 31 January.\n\nKind regards,\nMaren Kuiper\n\nOn Mon, 14 Dec 2026, Kwame Mensah wrote:\n> Could you quote a weekly slot from January?",
              quoteLine: 7,
              signature: { kind: "smime", status: "valid", signer: "Maren Kuiper <maren@lowlands-freight.nl>", email: "maren@lowlands-freight.nl", keyId: "0D:44:B1:7E:93:2A:C8:61:F5:0B:3C:9E:D7:12:A6:58:4F:E3:80:2D:B9:16:7C:45:A1:F0:63:8B:2E:D4:95:CA" },
              attachments: [
                { filename: "Rate sheet 2027.pdf", kind: "pdf", size: 64_000 },
                { filename: "Terminal photo.jpg", kind: "image", size: 21_000 },
                {
                  filename: "Earlier quote.eml",
                  kind: "eml",
                  size: 8_200,
                  embedded: {
                    subject: "Quote 2026-114",
                    from: { name: "Maren Kuiper", email: "maren@lowlands-freight.nl" },
                    to: [{ name: "Kwame Mensah", email: "kwame@acme-logistics.com" }],
                    daysAgo: 60,
                    text: "Hello Kwame,\n\nLast year's quote for comparison: EUR 1,180 per trailer.\n\nMaren",
                  },
                },
              ],
            },
          },
        ],
      },
    ],
  },
];

function personAddr(key: PKey | "me", me: Address): Address {
  if (key === "me") return me;
  const p = P[key];
  return { name: p.name, email: p.email };
}

function escapeHtml(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

function paragraphsHtml(body: string): string {
  return body
    .split(/\n{2,}/)
    .map((para) => {
      const lines = para.split("\n");
      if (lines.every((l) => /^\d+\.\s/.test(l))) {
        return `<ol>${lines.map((l) => `<li>${escapeHtml(l.replace(/^\d+\.\s/, ""))}</li>`).join("")}</ol>`;
      }
      return `<p>${lines.map((l) => linkify(escapeHtml(l))).join("<br>")}</p>`;
    })
    .join("\n");
}

function linkify(s: string): string {
  return s.replace(/(https?:\/\/[^\s<]+)/g, (u) => {
    // The phishing mail: displayed URL ≠ actual target (what the Hub's link_mismatch check flags).
    const href = u.includes("harborbank.com/verify") ? "https://harb0r-bank-alerts.com/login" : u;
    return `<a href="${href}">${u}</a>`;
  });
}

/** Tiny decorative SVG used as a "remote" newsletter image once loaded through the (fake) proxy. */
export function demoImageSvg(seed: number, accent: string, w = 560, h = 240): string {
  const r = rng(seed);
  const shapes: string[] = [];
  for (let i = 0; i < 7; i++) {
    const cx = Math.round(r() * w);
    const cy = Math.round(r() * h);
    const rad = Math.round(30 + r() * (Math.min(w, h) / 2));
    shapes.push(`<circle cx="${cx}" cy="${cy}" r="${rad}" fill="${accent}" fill-opacity="${(0.1 + r() * 0.3).toFixed(2)}"/>`);
  }
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}"><rect width="100%" height="100%" fill="#efe9e1"/>${shapes.join("")}</svg>`;
}

/** Tiny decorative SVG used as a "remote" newsletter image once loaded through the (fake) proxy. */
export function demoImageDataUri(seed: number, accent: string, w = 560, h = 240): string {
  return `data:image/svg+xml;base64,${toBase64(demoImageSvg(seed, accent, w, h))}`;
}

function toBase64(s: string): string {
  const g = globalThis as { btoa?: (s: string) => string; Buffer?: { from(s: string, enc: string): { toString(enc: string): string } } };
  if (g.Buffer) return g.Buffer.from(s, "utf8").toString("base64");
  const bytes = typeof TextEncoder !== "undefined" ? new TextEncoder().encode(s) : Uint8Array.from(unescape(encodeURIComponent(s)), (c) => c.charCodeAt(0));
  let bin = "";
  for (const b of bytes) bin += String.fromCharCode(b);
  return g.btoa!(bin);
}

function newsletterHtml(name: string, accent: string, kicker: string, items: Array<{ title: string; blurb: string }>, images: number): string {
  const img = (i: number) => `<img src="https://images.example-cdn.net/nl/${i}.jpg" data-remote="1" alt="" width="560" style="width:100%;height:auto;border-radius:6px;display:block;margin:0 0 14px">`;
  return `<div style="max-width:600px;margin:0 auto;font-family:Georgia,serif;color:#222">
  <div style="border-bottom:3px solid ${accent};padding:8px 0 14px;margin-bottom:18px">
    <div style="font:600 12px/1.2 Helvetica,Arial,sans-serif;letter-spacing:.12em;text-transform:uppercase;color:${accent}">${escapeHtml(kicker)}</div>
    <div style="font-size:26px;font-weight:700;margin-top:6px">${escapeHtml(name)}</div>
  </div>
  ${images > 0 ? img(0) : ""}
  ${items
    .map(
      (it, i) => `<div style="margin:0 0 22px">
    ${i > 0 && i < images ? img(i) : ""}
    <h2 style="font-size:19px;margin:0 0 6px"><a href="https://example.com/read/${i}" style="color:#111;text-decoration:none">${escapeHtml(it.title)}</a></h2>
    <p style="font-size:15px;line-height:1.55;margin:0;color:#444">${escapeHtml(it.blurb)}</p>
  </div>`,
    )
    .join("\n")}
  <img src="https://track.example-mail.net/open.gif?u=8812" width="1" height="1" alt="" data-remote="1" data-tracker="1">
  <p style="font:12px/1.5 Helvetica,Arial,sans-serif;color:#888;border-top:1px solid #ddd;padding-top:12px">You're receiving this because you subscribed. <a href="https://example.com/unsubscribe">Unsubscribe</a></p>
</div>`;
}

const TRACKER_COMPANIES = ["Mailchimp", "HubSpot", "Litmus", "Google"];

/** Demo brand logos (BIMI): a square SVG mark, as a data URL (the Hub serves its proxied copy). */
function brandLogo(bg: string, letter: string): string {
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" fill="${bg}"/><text x="32" y="43" font-family="Helvetica, Arial, sans-serif" font-size="30" font-weight="700" fill="#fff" text-anchor="middle">${letter}</text></svg>`;
  return `data:image/svg+xml;base64,${toBase64(svg)}`;
}
const BRANDS: Record<string, { logo: string; verified: boolean }> = {
  "alerts@harborbank.com": { logo: brandLogo("#0b4f6c", "H"), verified: true },
  "booking@nordicair.travel": { logo: brandLogo("#c8102e", "N"), verified: false },
};

const BLURBS = [
  "A thoughtful look at something you probably walk past every day, and why it matters more than it seems.",
  "We spent a month with the people who keep it running. Here's what they taught us.",
  "Five practical lessons, two cautionary tales, and one surprisingly good recipe.",
  "The story behind the story, with notes from readers who wrote in last week.",
  "A short, generous read for a slow morning.",
];

export function generateDemoData(now: Date = new Date(), seed = 7): DemoData {
  const r = rng(seed);
  const pick = <T>(xs: readonly T[]): T => xs[Math.floor(r() * xs.length)]!;
  let idn = 0;
  const id = (prefix: string) => `${prefix}_demo${(++idn).toString(36).padStart(4, "0")}`;
  const created = new Date(now.getTime() - 400 * 86400_000);

  const user: User = {
    id: "usr_demo",
    email: "jordan@ellis.family",
    name: "Jordan Ellis",
    role: "admin",
    totpEnabled: false,
    passkeyCount: 1,
    createdAt: iso(created),
  };

  const mbDefs: Record<MbKey, { email: string; provider: Mailbox["provider"]; label: string; color: string; name: string }> = {
    personal: { email: "jordan.ellis@gmail.com", provider: "gmail", label: "Gmail", color: "#e0623f", name: "Jordan Ellis" },
    work: { email: "jordan@northwind.studio", provider: "microsoft", label: "Outlook", color: "#4b63e6", name: "Jordan Ellis" },
    family: { email: "jordan@ellis.family", provider: "jmap", label: "Fastmail", color: "#169873", name: "Jordan" },
  };
  const mbId: Record<MbKey, ID> = { personal: "mbx_personal", work: "mbx_work", family: "mbx_family" };
  const order: MbKey[] = ["work", "personal", "family"];
  const mailboxes: Mailbox[] = order.map((k, i) => ({
    id: mbId[k],
    email: mbDefs[k].email,
    displayName: mbDefs[k].name,
    provider: mbDefs[k].provider,
    providerLabel: mbDefs[k].label,
    color: mbDefs[k].color,
    status: "live",
    lastSyncAt: iso(new Date(now.getTime() - 40_000)),
    backfill: { done: true, progress: 1 },
    notify: "default",
    sound: "default",
    sortOrder: i,
    createdAt: iso(new Date(created.getTime() + i * 86400_000)),
    // Gmail deletes only the label; the other providers move a deleted folder's mail to the trash.
    folderDelete: mbDefs[k].provider === "gmail" ? "keep" : "trash",
    // Outlook has calendar and settings access granted; Gmail can still ask for them ("Connect calendar").
    ...(k === "work" ? { calendar: "connected" as const, mailSettings: "connected" as const } : k === "personal" ? { calendar: "available" as const, mailSettings: "available" as const } : {}),
  }));

  const folders: Folder[] = [];
  const folderIdx = new Map<string, ID>(); // `${mb}:${path}` or `${mb}:@role`
  const addFolder = (mb: MbKey, name: string, role: FolderRole, path = name, opts: Partial<Folder> = {}) => {
    const fid = id("fld");
    const parentPath = path.includes("/") ? path.slice(0, path.lastIndexOf("/")) : undefined;
    folders.push({
      id: fid,
      mailboxId: mbId[mb],
      name,
      path,
      parentId: parentPath ? folderIdx.get(`${mb}:${parentPath}`) : undefined,
      role,
      selectable: true,
      unreadCount: 0,
      totalCount: 0,
      favorite: false,
      hidden: false,
      sortOrder: folders.length,
      ...opts,
    });
    folderIdx.set(`${mb}:${path}`, fid);
    if (role !== "custom") folderIdx.set(`${mb}:@${role}`, fid);
    return fid;
  };
  // Work (Outlook)
  addFolder("work", "Inbox", "inbox");
  addFolder("work", "Sent Items", "sent");
  addFolder("work", "Drafts", "drafts");
  addFolder("work", "Archive", "archive");
  addFolder("work", "Deleted Items", "trash");
  addFolder("work", "Junk Email", "spam");
  addFolder("work", "Clients", "custom");
  addFolder("work", "Acme", "custom", "Clients/Acme", { favorite: true });
  addFolder("work", "Globex", "custom", "Clients/Globex");
  addFolder("work", "Invoices", "custom");
  addFolder("work", "Hiring", "custom");
  // Personal (Gmail)
  addFolder("personal", "Inbox", "inbox");
  addFolder("personal", "Sent Mail", "sent");
  addFolder("personal", "Drafts", "drafts");
  addFolder("personal", "All Mail", "all");
  addFolder("personal", "Trash", "trash");
  addFolder("personal", "Spam", "spam");
  addFolder("personal", "Starred", "starred", "Starred", { hidden: true });
  addFolder("personal", "Travel", "custom", "Travel", { favorite: true });
  addFolder("personal", "Receipts", "custom");
  addFolder("personal", "Finance", "custom");
  // Family (Fastmail)
  addFolder("family", "Inbox", "inbox");
  addFolder("family", "Sent", "sent");
  addFolder("family", "Drafts", "drafts");
  addFolder("family", "Archive", "archive");
  addFolder("family", "Trash", "trash");
  addFolder("family", "Spam", "spam");
  addFolder("family", "School", "custom");
  addFolder("family", "House", "custom");
  addFolder("family", "Recipes", "custom");

  const identities: Identity[] = [
    {
      id: "idn_work",
      mailboxId: mbId.work,
      email: mbDefs.work.email,
      name: "Jordan Ellis",
      signatureHtml: `<p>${SIGS.work}</p>`,
      isDefault: true,
      sortOrder: 0,
      // Two signatures: the full one for new mail, a short one for replies and forwards.
      signatures: [
        { id: "sig_full", name: "Full", html: `<p>${SIGS.work}</p>` },
        { id: "sig_short", name: "Short", html: "<p>Jordan</p>" },
      ],
      signatureNewId: "sig_full",
      signatureReplyId: "sig_short",
      signatureReplyHtml: "<p>Jordan</p>",
      signaturePlacement: "above",
    },
    {
      id: "idn_personal",
      mailboxId: mbId.personal,
      email: mbDefs.personal.email,
      name: "Jordan Ellis",
      signatureHtml: `<p>${SIGS.personal}</p>`,
      isDefault: true,
      sortOrder: 1,
      signatures: [
        { id: "sig_personal", name: "Personal", html: `<p>${SIGS.personal}</p>` },
        { id: "sig_jo", name: "Just Jo", html: "<p>Jo</p>" },
      ],
      signatureNewId: "sig_personal",
      signatureReplyId: "sig_personal",
      signatureReplyHtml: `<p>${SIGS.personal}</p>`,
      // Bottom-posting, to try it: in replies the signature goes under the quoted text.
      signaturePlacement: "below",
    },
    { id: "idn_family", mailboxId: mbId.family, email: mbDefs.family.email, name: "Jordan", signatureHtml: "", isDefault: true, sortOrder: 2 },
    {
      id: "idn_hello",
      mailboxId: mbId.family,
      email: "hello@ellis.family",
      name: "The Ellises",
      signatureHtml: "<p>Jordan &amp; Jess</p>",
      isDefault: false,
      sortOrder: 3,
      signatures: [{ id: "sig_home", name: "Household", html: "<p>Jordan &amp; Jess</p>" }],
      signatureNewId: "sig_home",
      signatureReplyId: "sig_home",
      signatureReplyHtml: "<p>Jordan &amp; Jess</p>",
      signaturePlacement: "above",
    },
  ];
  // The library is what the addresses hold, each entry once.
  const signatures: LibrarySignature[] = identities.flatMap((i) => i.signatures ?? []).map((s, n) => ({ ...s, sortOrder: n, updatedAt: now.toISOString() }));

  const spaces: Space[] = [
    { id: "spc_work", name: "Work", color: "#4b63e6", icon: "briefcase", mailboxIds: [mbId.work], sortOrder: 0 },
    { id: "spc_life", name: "Life", color: "#e0623f", icon: "home", mailboxIds: [mbId.personal, mbId.family], sortOrder: 1 },
  ];

  const tags: Tag[] = [
    { id: "tag_clients", name: "Clients", color: "#7a5af8", sortOrder: 0 },
    { id: "tag_urgent", name: "Urgent", color: "#e5484d", sortOrder: 1 },
    { id: "tag_receipts", name: "Receipts", color: "#c98a06", sortOrder: 2 },
    { id: "tag_later", name: "Read later", color: "#1f9d8f", sortOrder: 3 },
  ];
  const tagByName = new Map(tags.map((t) => [t.name, t.id]));

  const contacts: Contact[] = Object.values(P).map((p, i) => ({
    id: `cnt_${i}`,
    name: p.name,
    emails: [p.email],
    vip: !!(p as Person).vip,
    blocked: false,
    allowImages: false,
    screening: (p as Person).firstTime ? "pending" : "allowed",
    lastContactedAt: iso(new Date(now.getTime() - Math.round(r() * 30) * 86400_000)),
    messageCount: 3 + Math.round(r() * 60),
    sentCount: Math.round(r() * 20),
  }));
  contacts.push({ id: "cnt_me_jess", name: "Jess Moreau", emails: ["jess.moreau@gmail.com"], vip: false, blocked: false, allowImages: true, screening: "allowed", messageCount: 12, sentCount: 9 });

  const messages: Message[] = [];
  const threads: ThreadMeta[] = [];
  const bodies = new Map<ID, BodyRecord>();
  const attachments = new Map<ID, AttachmentData>();

  const at = (daysAgo: number, hour: number, minute = 0) => {
    const d = new Date(now);
    d.setDate(d.getDate() - daysAgo);
    d.setHours(hour, minute, 0, 0);
    if (daysAgo >= 0 && d.getTime() > now.getTime()) d.setTime(now.getTime() - (daysAgo === 0 ? Math.round(r() * 50 + 5) * 60_000 : 3600_000));
    return d;
  };

  const meFor = (mb: MbKey): Address => ({ name: mbDefs[mb].name, email: mbDefs[mb].email });

  const locFolders = (mb: MbKey, loc: ThreadTpl["loc"], folder: string | undefined, fromMe: boolean): ID[] => {
    const f = (k: string) => folderIdx.get(`${mb}:${k}`)!;
    const out: ID[] = [];
    if (fromMe) out.push(f("@sent"));
    switch (loc ?? "inbox") {
      case "inbox":
        if (!fromMe) out.push(f("@inbox"));
        break;
      case "archive":
        if (!fromMe && mb !== "personal") out.push(f("@archive"));
        break;
      case "trash":
        return [f("@trash")];
      case "spam":
        return [f("@spam")];
      case "sent":
        break;
    }
    if (folder) out.push(f(folder));
    if (mb === "personal") out.push(f("@all"));
    return [...new Set(out)];
  };

  const embedded = new Map<ID, EmbeddedMessage>();
  /** An attachment of a message (or of an attached message), registered with its demo content. */
  const addAttachment = (a: AttTpl): Attachment => {
    const aid = id("att");
    const contentType = a.contentType ?? (a.kind === "image" ? "image/svg+xml" : a.kind === "pdf" ? "application/pdf" : a.kind === "eml" ? "message/rfc822" : a.kind === "file" ? "application/octet-stream" : "text/plain");
    attachments.set(aid, { contentType, kind: a.kind, seed: Math.floor(r() * 1e6), filename: a.filename });
    if (a.embedded) {
      const e = a.embedded;
      const d = new Date(now.getTime() - e.daysAgo * 86400_000);
      const inner = (e.attachments ?? []).map(addAttachment);
      embedded.set(aid, {
        subject: e.subject,
        from: e.from,
        to: e.to,
        cc: [],
        date: iso(d),
        html: e.html,
        text: e.text,
        quoteLine: e.quoteLine,
        remoteContent: "none",
        trackersBlocked: 0,
        signature: e.signature,
        attachments: inner.map((x) => ({ ...x, url: `/api/v1/attachments/${x.id}` })),
      });
    }
    return { id: aid, filename: a.filename, contentType: a.kind === "image" && !a.contentType ? "image/jpeg" : contentType, size: a.size, inline: false, ...(a.kind === "eml" ? { message: true } : {}) };
  };

  const buildThread = (tpl: ThreadTpl, extra: { listUnsubscribe?: boolean; newsletter?: ThreadTpl["newsletter"]; fromKey?: PKey } = {}) => {
    const tid = id("thr");
    const me = meFor(tpl.mb);
    let t = at(tpl.daysAgo, tpl.hour ?? 8 + Math.floor(r() * 10), Math.floor(r() * 60));
    const msgIds: ID[] = [];
    let prevMsgId: string | undefined;
    const refs: string[] = [];
    tpl.msgs.forEach((m, i) => {
      if (i > 0) t = new Date(t.getTime() + (m.minutesAfter ?? 30 + Math.round(r() * 200)) * 60_000);
      if (t.getTime() > now.getTime()) t = new Date(now.getTime() - (tpl.msgs.length - i) * 60_000 * 7);
      const mid = id("msg");
      const from = personAddr(m.from, me);
      const fromMe = m.from === "me";
      const isLast = i === tpl.msgs.length - 1;
      const atts: Attachment[] = (m.attachments ?? []).map(addAttachment);
      const messageIdHeader = `<${mid}@${from.email.split("@")[1]}>`;
      let html: string;
      let remoteImages = 0;
      let trackers = 0;
      let trackerNames: string[] | undefined;
      let linksCleaned: number | undefined;
      if (extra.newsletter) {
        html = newsletterHtml(from.name ?? "", extra.newsletter.accent, extra.newsletter.kicker, extra.newsletter.items, extra.newsletter.images);
        remoteImages = extra.newsletter.images + 1;
        trackers = 1 + Math.floor(r() * 3);
        // Named like the Hub names them; a 1-px image of nobody known stays unnamed.
        const n = trackers - (idn % 3 === 0 ? 1 : 0);
        trackerNames = TRACKER_COMPANIES.slice(idn % TRACKER_COMPANIES.length).concat(TRACKER_COMPANIES).slice(0, n);
        linksCleaned = 1 + (idn % 4);
      } else if (m.html) {
        html = m.html;
        remoteImages = m.remoteImages ?? 0;
      } else {
        const sig = fromMe ? `<p style="color:#666">${SIGS[tpl.mb]}</p>` : "";
        html = `<div>${paragraphsHtml(m.body)}${sig}</div>`;
      }
      const text = m.body;
      bodies.set(mid, { html, text, remoteImages, trackers, quoteLine: m.quoteLine, signature: m.signature, ...(trackerNames ? { trackerNames } : {}), ...(linksCleaned ? { linksCleaned } : {}) });
      const to = (m.to ?? (fromMe ? [] : ["me"])).map((k) => personAddr(k, me));
      const cc = (m.cc ?? []).map((k) => personAddr(k, me));
      const msg: Message = {
        id: mid,
        threadId: tid,
        mailboxId: mbId[tpl.mb],
        folderIds: locFolders(tpl.mb, tpl.loc, tpl.folder, fromMe),
        from,
        to,
        cc,
        bcc: [],
        replyTo: [],
        subject: i === 0 ? tpl.subject : tpl.subject.startsWith("Re:") ? tpl.subject : `Re: ${tpl.subject}`,
        date: iso(t),
        snippet: text.replace(/\s+/g, " ").slice(0, 160),
        seen: fromMe || !(tpl.unread && isLast),
        flagged: !!tpl.flagged && isLast,
        answered: !isLast && tpl.msgs[i + 1]?.from === "me",
        isDraft: false,
        tagIds: (tpl.tags ?? []).map((n) => tagByName.get(n)!).filter(Boolean),
        attachments: atts,
        size: 4000 + text.length * 2 + atts.reduce((s, a) => s + a.size, 0),
        messageIdHeader,
        inReplyTo: prevMsgId,
        references: [...refs],
        // Most lists offer one-click; some (an odd-length domain) only an address to write to.
        listUnsubscribe: !extra.listUnsubscribe
          ? undefined
          : from.email.split("@")[1]!.length % 2
            ? { mailto: `mailto:leave@${from.email.split("@")[1]}?subject=unsubscribe`, oneClick: false }
            : { url: `https://${from.email.split("@")[1]}/unsubscribe?u=8812`, oneClick: true },
        warnings: isLast ? (tpl.warnings ?? []) : [],
        bodyState: "available",
        ...(BRANDS[from.email] ? { brand: BRANDS[from.email] } : {}),
      };
      if (!fromMe) msg.senderDomain = siteDomainOf(from.email) || from.email.split("@")[1];
      if (isLast && tpl.risk) msg.risk = tpl.risk;
      if (isLast && tpl.aiCheck) msg.aiCheck = { ...tpl.aiCheck, checkedAt: iso(t) };
      if (m.from === "impostor") msg.replyTo = [{ email: "payments@quick-settle.biz" }];
      if (P[m.from as PKey] && (P[m.from as PKey] as Person).firstTime) {
        msg.warnings = [...msg.warnings, { kind: "first_time_sender", message: `First message from ${from.email}.` }];
      }
      if (tpl.invite && i === 0) {
        const start = at(-tpl.invite.startDays, tpl.invite.startHour);
        const end = new Date(start.getTime() + tpl.invite.hours * 3600_000);
        const { startDays: _s, startHour: _h, hours: _x, ...inv } = tpl.invite;
        msg.invite = { ...inv, start: iso(start), end: iso(end) };
        msg.attachments.push({ id: id("att"), filename: "invite.ics", contentType: "text/calendar", size: 2100, inline: false });
      }
      prevMsgId = messageIdHeader;
      refs.push(messageIdHeader);
      messages.push(msg);
      msgIds.push(mid);
    });
    threads.push({
      id: tid,
      pinned: !!tpl.pinned,
      muted: !!tpl.muted,
      snoozedUntil: tpl.snoozeDays ? iso(at(-tpl.snoozeDays, 8)) : undefined,
      followUpAt: tpl.followUpDays !== undefined ? iso(at(-tpl.followUpDays, 9)) : undefined,
      category: tpl.category,
      screened: !!tpl.screened,
    });
    return tid;
  };

  for (const tpl of CONVERSATIONS) buildThread(tpl);

  // Snoozed conversations
  for (const [i, subj] of ["Contract renewal terms — final review", "Dinner reservation for the 20th", "Tax documents checklist", "Lisbon apartment options"].entries()) {
    buildThread({
      mb: i % 2 === 0 ? "work" : "personal",
      subject: subj,
      category: "people",
      daysAgo: 2 + i,
      snoozeDays: 1 + i,
      msgs: [{ from: i % 2 === 0 ? "grace" : "noor", body: "Following up on this — no rush, but it would be good to settle before the end of the month." }],
    });
  }

  // Newsletters (weekly)
  for (const nl of NEWSLETTERS) {
    nl.titles.forEach((title, i) => {
      const items = [title, pick(nl.titles), pick(nl.titles)].map((t2, k) => ({ title: k === 0 ? t2 : `${t2} (cont.)`, blurb: pick(BLURBS) }));
      buildThread(
        {
          mb: nl.mb,
          subject: `${nl.kicker}: ${title}`,
          category: "newsletters",
          daysAgo: i * 7 + Math.floor(r() * 3),
          hour: 6 + Math.floor(r() * 3),
          unread: i < 2,
          loc: i > 3 ? "archive" : "inbox",
          tags: i === 1 ? ["Read later"] : undefined,
          msgs: [{ from: nl.from, body: `${nl.kicker}. ${title}. ${pick(BLURBS)}` }],
        },
        { listUnsubscribe: true, newsletter: { accent: nl.accent, kicker: nl.kicker, items, images: 1 + Math.floor(r() * 2) } },
      );
    });
  }

  // Notifications: code review, issue tracker, bank, parcels, receipts
  const repos = ["northwind/web", "northwind/hub", "northwind/design-system"];
  for (let i = 0; i < 34; i++) {
    const repo = pick(repos);
    const pr = 1200 + Math.floor(r() * 400);
    const kinds = [
      { s: `[${repo}] Review requested: Improve focus handling in dialogs (#${pr})`, b: `Lena Fischer requested your review on #${pr}.\n\n4 files changed, 86 additions, 21 deletions.` },
      { s: `[${repo}] CI passed on main`, b: `All checks have passed for commit ${Math.floor(r() * 0xffffff).toString(16)}.` },
      { s: `[${repo}] Merged: Virtualize thread list (#${pr})`, b: `Tomás Herrera merged #${pr} into main.` },
      { s: `[${repo}] Comment on #${pr}`, b: `Omar Siddiqui commented: "Nice — can we add a test for the empty state?"` },
    ];
    const k = pick(kinds);
    buildThread({ mb: "work", subject: k.s, category: "notifications", daysAgo: Math.floor(i * 1.6), unread: i < 4, loc: i > 8 ? "archive" : "inbox", msgs: [{ from: "gitforge", body: k.b }] });
  }
  for (let i = 0; i < 16; i++) {
    const issue = `NW-${400 + i * 7}`;
    buildThread({
      mb: "work",
      subject: `${issue}: ${pick(["Composer loses focus after attaching a file", "Snooze picker should accept natural language", "Sidebar counts flicker on reconnect", "Dark mode contrast in reading pane", "Keyboard shortcut help overlay", "Search suggestions for folders"])}`,
      category: "notifications",
      daysAgo: Math.floor(i * 2.3),
      unread: i < 2,
      loc: i > 5 ? "archive" : "inbox",
      msgs: [{ from: "trackline", body: `${pick(["Lena Fischer", "Tomás Herrera", "Omar Siddiqui"])} moved ${issue} to ${pick(["In progress", "In review", "Done"])}.` }],
    });
  }
  for (let i = 0; i < 18; i++) {
    const amount = (8 + r() * 180).toFixed(2);
    const merchant = pick(["Cartwheel", "Corner Bakery", "City Transit", "Bookshop on Main", "Fresh Market", "Streamline Music"]);
    buildThread({
      mb: "personal",
      subject: pick([`Receipt from ${merchant} — €${amount}`, `Card payment of €${amount} at ${merchant}`]),
      category: "notifications",
      daysAgo: Math.floor(i * 3.1),
      folder: "Receipts",
      loc: i > 3 ? "archive" : "inbox",
      tags: ["Receipts"],
      msgs: [{ from: i % 2 ? "ledgerly" : "bank", body: `Amount: €${amount}\nMerchant: ${merchant}\nCard ending 4417\n\nIf you don't recognise this payment, contact us from the app.` }],
    });
  }
  for (let i = 0; i < 9; i++) {
    const code = `PP${Math.floor(100000 + r() * 899999)}`;
    buildThread({
      mb: i % 3 === 0 ? "family" : "personal",
      subject: pick([`Your parcel ${code} is out for delivery`, `Delivered: parcel ${code}`, `Your Cartwheel order has shipped`]),
      category: "notifications",
      daysAgo: Math.floor(i * 4.2),
      unread: i === 0,
      loc: i > 2 ? "archive" : "inbox",
      msgs: [{ from: i % 2 ? "parcel" : "cartwheel", body: `Tracking number ${code}. Estimated delivery today between 10:00 and 14:00.` }],
    });
  }
  for (let i = 0; i < 6; i++) {
    buildThread({
      mb: "work",
      subject: `${pick(["Updated invitation", "Accepted", "Reminder"])}: ${pick(["Weekly product sync", "1:1 Priya / Jordan", "Design crit", "All hands"])}`,
      category: "notifications",
      daysAgo: Math.floor(i * 3.5) + 1,
      loc: "archive",
      msgs: [{ from: "calendar", body: "This event has been updated. View it in your calendar for details." }],
    });
  }

  // Older archived conversations for depth
  const older: Array<[MbKey, PKey, string, string]> = [
    ["work", "priya", "Feedback on your review", "Thanks for the thoughtful self-review. Let's talk about the growth plan at our next 1:1."],
    ["work", "omar", "Expense report approved", "Your September expenses have been approved and will be paid with the next payroll."],
    ["work", "grace", "Budget for Q1 tools", "Can you send me the list of tools your team needs next quarter, with rough costs?"],
    ["work", "tomas", "Icon set v3", "New icon set is in the library. Stroke width now matches the type weight at 14px."],
    ["work", "kwame", "Warehouse dashboard question", "Is it possible to export the delay heatmap as CSV? Our analysts would love that."],
    ["work", "sofia", "Kickoff notes", "Thanks for a productive kickoff. Notes and next steps attached."],
    ["work", "lena", "On-call handover", "Quiet week. One flaky test in the sync suite, ticket filed."],
    ["personal", "sam", "Mom's birthday gift", "What do you think about the print idea? I can handle framing if you pick the photo."],
    ["personal", "noor", "Recipe you asked for", "Here it is! The secret is more garlic than seems reasonable."],
    ["personal", "dmitri", "Bouldering trip in spring", "Thinking Fontainebleau in April. Interested?"],
    ["personal", "ana", "Moving boxes", "I have about 20 boxes if you still need them."],
    ["family", "jess", "Weekend plan", "Market in the morning, then the park? Kids want the big slide."],
    ["family", "school", "Term dates", "Term dates for the next academic year are now available on the website."],
    ["family", "ben", "Gutter cleaning", "We have a slot next month for gutter cleaning if you'd like to add it on."],
  ];
  for (let i = 0; i < 56; i++) {
    const [mb, from, subject, body] = older[i % older.length]!;
    const round = Math.floor(i / older.length);
    buildThread({
      mb,
      subject: round ? `${subject} (${["follow-up", "update", "round two"][round - 1] ?? "again"})` : subject,
      category: "people",
      daysAgo: 15 + i * 2 + Math.floor(r() * 3),
      loc: i % 9 === 0 ? "trash" : "archive",
      msgs: r() > 0.5 ? [{ from, body }, { from: "me", to: [from], body: "Thanks — sounds good to me." }] : [{ from, body }],
    });
  }
  // Someone using a colleague's name from an address she never used, replies going elsewhere.
  buildThread({
    mb: "work",
    subject: "Urgent: wire transfer before 5pm",
    category: "people",
    daysAgo: 0,
    hour: 7,
    unread: true,
    warnings: [
      { kind: "impersonation", message: "Priya Raman is in your contacts, but never wrote from priya.raman.office@gmail.com." },
      { kind: "reply_to_mismatch", message: "Replies go to payments@quick-settle.biz, not to the sender." },
    ],
    risk: "suspicious",
    msgs: [{ from: "impostor", to: ["me"], body: "Jordan, I need you to send a payment to a new supplier today. I'm in meetings all afternoon, so reply here and I'll send the details." }],
  });
  // Spam
  for (const [i, s] of ["You have (1) unclaimed reward", "Last chance: 90% off designer watches", "Invoice overdue — action required"].entries()) {
    buildThread({ mb: i === 1 ? "work" : "personal", subject: s, category: "notifications", daysAgo: i * 2, loc: "spam", msgs: [{ from: "newsender3", body: "Click here to claim now." }] });
  }

  const splits: Split[] = [
    { id: "people", name: "People", builtin: true, enabled: true, sortOrder: 0 },
    { id: "notifications", name: "Notifications", builtin: true, enabled: true, sortOrder: 1 },
    { id: "newsletters", name: "Newsletters", builtin: true, enabled: true, sortOrder: 2 },
    { id: "spl_clients", name: "Clients", builtin: false, query: "tag:Clients OR from:@acme-logistics.com", enabled: false, sortOrder: 3 },
    // Saved searches (smart folders) in the sidebar.
    { id: "spl_saved_files", name: "Files from people", builtin: false, query: "has:attachment category:people", enabled: true, sortOrder: 4, placement: "sidebar" },
    { id: "spl_saved_receipts", name: "Receipts", builtin: false, query: "subject:receipt OR from:ledgerly.com", enabled: true, sortOrder: 5, placement: "sidebar" },
  ];

  const rules: Rule[] = [
    {
      id: "rul_receipts",
      name: "Receipts → tag and skip inbox",
      enabled: true,
      query: "from:receipts@ledgerly.com OR subject:receipt",
      mailboxIds: [],
      conditions: [],
      exceptions: [],
      match: "all",
      mode: "live",
      actions: { addTagIds: ["tag_receipts"], archive: true, notify: "never" },
      steps: [],
      stopProcessing: false,
      sortOrder: 0,
      matchCount: 128,
      lastMatchedAt: iso(new Date(now.getTime() - 3 * 86400_000)),
      createdAt: iso(created),
    },
    {
      id: "rul_clients",
      name: "Clients are always notified",
      enabled: true,
      query: "from:@acme-logistics.com OR from:@globex.io",
      mailboxIds: [mbId.work],
      conditions: [],
      exceptions: [],
      match: "all",
      mode: "live",
      actions: { addTagIds: ["tag_clients"], notify: "always" },
      steps: [],
      stopProcessing: false,
      sortOrder: 1,
      matchCount: 46,
      lastMatchedAt: iso(new Date(now.getTime() - 86400_000)),
      createdAt: iso(created),
    },
  ];

  // Reading depth (built last, so the ids of everything above stay as they were): quoted
  // history in German, a link whose text shows another domain, signatures of every kind, a
  // winmail.dat the Hub unpacked, an attached message.
  for (const tpl of READING) buildThread(tpl);

  const templates: Template[] = [
    { id: "tpl_thanks", name: "Thanks, will review", shortcut: "thx", html: "<p>Thanks for sending this over — I'll review it and get back to you by end of week.</p>", sortOrder: 0 },
    { id: "tpl_intro", name: "Intro call", shortcut: "call", subject: "Quick intro call?", html: "<p>Would you have 20 minutes next week for a quick call? Here are a few times that work for me:</p><ul><li>Tue 10:00</li><li>Wed 14:30</li><li>Thu 16:00</li></ul>", sortOrder: 1 },
    { id: "tpl_ooo", name: "Out of office", shortcut: "ooo", html: "<p>I'm away until Monday with limited access to email. For anything urgent, please contact Priya Raman.</p>", sortOrder: 2 },
  ];

  const draftTime = new Date(now.getTime() - 3 * 3600_000);
  const drafts: Draft[] = [
    {
      id: "drf_demo1",
      identityId: "idn_work",
      to: [{ name: P.priya.name, email: P.priya.email }],
      cc: [],
      bcc: [],
      subject: "My Q4 bet: second-mailbox onboarding",
      html: "<p>Priya,</p><p>For Thursday, my bet is making the second mailbox part of onboarding instead of an afterthought. Lena's numbers suggest</p>",
      attachments: [],
      createdAt: iso(draftTime),
      updatedAt: iso(draftTime),
    },
  ];
  const sched = new Date(now);
  sched.setDate(sched.getDate() + 1);
  sched.setHours(8, 30, 0, 0);
  const outbox: OutboxItem[] = [
    {
      id: "obx_demo1",
      draftId: "drf_demo_sched",
      identityId: "idn_personal",
      subject: "Happy birthday, Mom!",
      to: [{ name: P.ruth.name, email: P.ruth.email }],
      status: "scheduled",
      sendAt: iso(sched),
      isUndoWindow: false,
      createdAt: iso(new Date(now.getTime() - 86400_000)),
    },
  ];

  // Office files and an archive next to the PDFs, for the attachment kinds (has:spreadsheet, the
  // Attachments view's filters). Fixed ids, added last: nothing generated above moves.
  const extraFiles: Array<{ next: string; filename: string; contentType: string; size: number }> = [
    { next: "Q4-planning-agenda.pdf", filename: "Q4-budget-draft.xlsx", contentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", size: 58_200 },
    { next: "Acme-Northwind-Renewal-2027-signed.pdf", filename: "Renewal-terms-redline.docx", contentType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", size: 41_700 },
    { next: "a11y-audit-oct.pdf", filename: "a11y-findings-readout.pptx", contentType: "application/vnd.openxmlformats-officedocument.presentationml.presentation", size: 2_310_000 },
    { next: "Hiroshi_Tanaka_CV.pdf", filename: "take-home-submission.zip", contentType: "application/zip", size: 812_000 },
  ];
  extraFiles.forEach((x, i) => {
    const msg = messages.find((m) => m.attachments.some((a) => a.filename === x.next));
    if (!msg) return;
    const aid = `att_demo_x${i + 1}`;
    attachments.set(aid, { contentType: x.contentType, kind: "text", seed: i, filename: x.filename });
    msg.attachments.push({ id: aid, filename: x.filename, contentType: x.contentType, size: x.size, inline: false });
    msg.size += x.size;
  });

  return { user, mailboxes, folders, identities, signatures, spaces, tags, contacts, rules, splits, templates, drafts, outbox, messages, threads, bodies, attachments, embedded };
}

export const DEMO_PEOPLE = P;
