import type { Address, ComposePrefillRequest, DraftInput, ID, Upload } from "@postern/protocol";

/**
 * The copy of an unsaved message that this browser keeps until the server has confirmed the
 * save. It is written while typing and when the page is hidden or closed, so a reload, a crash
 * or a failed save never costs the text: the composer reopens with it next time.
 *
 * localStorage on purpose: the write has to finish inside `pagehide`, which rules out anything
 * asynchronous.
 */
export interface DraftFields {
  identityId: ID | null;
  to: Address[];
  cc: Address[];
  bcc: Address[];
  subject: string;
  attachments: Upload[];
  replyMode?: DraftInput["replyMode"];
  inReplyToMessageId?: ID;
  forwardOfMessageId?: ID;
  includeOriginalAttachments?: boolean;
  inReplyToHeader?: string;
  referencesHeader?: string[];
  /** Ask the recipients for a read receipt (capability "readReceipts"). */
  requestReadReceipt?: boolean;
  /** Signing, only once the person chose it (docs/dev/SMIME.md). */
  sign?: boolean;
}

export interface LocalDraftCopy {
  v: 1;
  /** The text a send handed over, its outcome not yet known (see ComposeSession). */
  handed?: string;
  /** The draft's id: the one it has on the server, or the one reserved for its first save. */
  id: ID;
  /** Whose text this is. A copy is only ever offered back to the same person. */
  userId: string;
  /** When it was written (ms). */
  at: number;
  /** True once the draft exists on the server (the copy then holds newer text than the server). */
  onServer: boolean;
  /** `updatedAt` of the server version this text was based on. */
  base?: string;
  threadId?: ID;
  prefill?: ComposePrefillRequest;
  fields: DraftFields;
  /** Editor HTML; inline pictures as cid: references. For a plain-text message: its text. */
  body: string;
  /** A plain-text message (`quote` is plain text too). */
  plainText?: boolean;
  signature: string | null;
  signatureRemoved: boolean;
  /** The signature goes below the quoted text. */
  signatureBelow?: boolean;
  quote: string;
  /** The quoted original was too big to keep here and has to be fetched again. */
  quoteDropped?: boolean;
  showCc: boolean;
  touched: string[];
  followUp: { at: string; label: string } | null;
}

export interface KeyValueStorage {
  readonly length: number;
  key(index: number): string | null;
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
  removeItem(key: string): void;
}

export const LOCAL_DRAFT_PREFIX = "mc-compose-draft:";
/** Copies older than this are thrown away unseen. */
export const LOCAL_DRAFT_MAX_AGE_MS = 30 * 24 * 3600_000;

function browserStorage(): KeyValueStorage | null {
  try {
    return typeof localStorage === "undefined" ? null : localStorage;
  } catch {
    return null;
  }
}

export class LocalDrafts {
  constructor(
    private readonly storage: KeyValueStorage | null = browserStorage(),
    private readonly now: () => number = () => Date.now(),
  ) {}

  /** True when the copy is safely stored. Too big: tries again without the quoted original. */
  write(copy: LocalDraftCopy): boolean {
    if (!this.storage) return false;
    const stamped: LocalDraftCopy = { ...copy, at: this.now() };
    try {
      this.storage.setItem(LOCAL_DRAFT_PREFIX + copy.id, JSON.stringify(stamped));
      return true;
    } catch {
      /* over the browser's limit, or storage is off */
    }
    if (!stamped.quote) return false;
    try {
      this.storage.setItem(LOCAL_DRAFT_PREFIX + copy.id, JSON.stringify({ ...stamped, quote: "", quoteDropped: true }));
      return true;
    } catch {
      return false;
    }
  }

  remove(id: ID): void {
    try {
      this.storage?.removeItem(LOCAL_DRAFT_PREFIX + id);
    } catch {
      /* nothing to do */
    }
  }

  get(id: ID, userId: string): LocalDraftCopy | null {
    const copy = this.read(LOCAL_DRAFT_PREFIX + id);
    return copy && copy.userId === userId ? copy : null;
  }

  /** This person's copies, oldest first. Copies that are too old, or unreadable, are removed. */
  list(userId: string): LocalDraftCopy[] {
    const out: LocalDraftCopy[] = [];
    for (const key of this.keys()) {
      const copy = this.read(key);
      if (!copy) {
        this.drop(key);
        continue;
      }
      if (this.now() - copy.at > LOCAL_DRAFT_MAX_AGE_MS) {
        this.drop(key);
        continue;
      }
      if (copy.userId === userId) out.push(copy);
    }
    return out.sort((a, b) => a.at - b.at);
  }

  /** Remove every copy, or every copy that is not this person's. */
  clear(keepUserId?: string): void {
    for (const key of this.keys()) {
      if (keepUserId !== undefined && this.read(key)?.userId === keepUserId) continue;
      this.drop(key);
    }
  }

  private keys(): string[] {
    const out: string[] = [];
    if (!this.storage) return out;
    try {
      for (let i = 0; i < this.storage.length; i++) {
        const k = this.storage.key(i);
        if (k && k.startsWith(LOCAL_DRAFT_PREFIX)) out.push(k);
      }
    } catch {
      /* storage is off */
    }
    return out;
  }

  private read(key: string): LocalDraftCopy | null {
    try {
      const raw = this.storage?.getItem(key);
      if (!raw) return null;
      const copy = JSON.parse(raw) as Partial<LocalDraftCopy>;
      if (copy.v !== 1 || typeof copy.id !== "string" || typeof copy.userId !== "string" || typeof copy.body !== "string" || !copy.fields) return null;
      return copy as LocalDraftCopy;
    } catch {
      return null;
    }
  }

  private drop(key: string): void {
    try {
      this.storage?.removeItem(key);
    } catch {
      /* nothing to do */
    }
  }
}

/** In-memory storage: tests, and a stand-in when the browser offers none. */
export class MemoryStorage implements KeyValueStorage {
  private data = new Map<string, string>();
  /** Tests: make writes larger than this fail, like a full browser store. */
  limit = Infinity;
  get length(): number {
    return this.data.size;
  }
  key(index: number): string | null {
    return [...this.data.keys()][index] ?? null;
  }
  getItem(key: string): string | null {
    return this.data.get(key) ?? null;
  }
  setItem(key: string, value: string): void {
    if (value.length > this.limit) throw new Error("QuotaExceededError");
    this.data.set(key, value);
  }
  removeItem(key: string): void {
    this.data.delete(key);
  }
}
