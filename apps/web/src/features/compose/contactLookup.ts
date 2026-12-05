import type { Address, Contact } from "@postern/protocol";

/**
 * Decides when the recipient field asks for contact suggestions.
 *
 * The field tells it what is typed (`set`), as often as it likes: on every key, on every
 * render, it makes no difference. A request goes out only when the text has changed and has
 * then stood still for `delayMs`; a request that is still running when the text changes again
 * is aborted and its answer ignored. So one pause in typing is exactly one request, and an
 * idle field asks nothing.
 */
export interface LookupOptions<T> {
  search: (query: string, signal: AbortSignal) => Promise<T[]>;
  /** Called with the answer for the text that is still current ("" and [] when the field is cleared). */
  onResults: (query: string, results: T[]) => void;
  delayMs?: number;
}

export const LOOKUP_DELAY_MS = 150;

/** The text to look up, or "" when there is nothing to ask (empty, or a list being typed or pasted). */
export function lookupQuery(text: string): string {
  const q = text.trim();
  return !q || /[,;\n]/.test(q) ? "" : q;
}

export class ContactLookup<T = Contact> {
  private current = "";
  private timer: ReturnType<typeof setTimeout> | null = null;
  private ctrl: AbortController | null = null;
  private disposed = false;

  constructor(private readonly opts: LookupOptions<T>) {}

  /** The text now in the field. Telling it the same text again does nothing. */
  set(text: string): void {
    if (this.disposed) return;
    const q = lookupQuery(text);
    if (q === this.current) return;
    this.current = q;
    this.cancel();
    if (!q) {
      this.opts.onResults("", []);
      return;
    }
    this.timer = setTimeout(() => {
      this.timer = null;
      this.run(q);
    }, this.opts.delayMs ?? LOOKUP_DELAY_MS);
  }

  /** Forget the current text and anything on its way (a suggestion was picked, the field lost focus). */
  clear(): void {
    this.current = "";
    this.cancel();
  }

  dispose(): void {
    this.disposed = true;
    this.clear();
  }

  private cancel(): void {
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
    this.ctrl?.abort();
    this.ctrl = null;
  }

  private run(q: string): void {
    const ctrl = new AbortController();
    this.ctrl = ctrl;
    this.opts.search(q, ctrl.signal).then(
      (results) => {
        if (ctrl.signal.aborted || this.disposed || this.current !== q) return;
        this.ctrl = null;
        this.opts.onResults(q, results);
      },
      () => {
        if (this.ctrl === ctrl) this.ctrl = null;
      },
    );
  }
}

/** Contacts that can still be added: not blocked, and with an address that is not already in the field. */
export function selectableContacts(contacts: readonly Contact[], taken: readonly Address[], exclude: readonly string[] = []): Contact[] {
  const used = new Set<string>(exclude.map((e) => e.toLowerCase()));
  for (const a of taken) used.add(a.email.toLowerCase());
  return contacts.filter((c) => !c.blocked && c.emails.some((e) => !used.has(e.toLowerCase())));
}

/** The address a suggestion stands for: the contact's first address that is not in the field yet. */
export function contactAddress(c: Contact, taken: readonly Address[] = []): Address {
  const used = new Set(taken.map((a) => a.email.toLowerCase()));
  const email = c.emails.find((e) => !used.has(e.toLowerCase())) ?? c.emails[0] ?? "";
  return c.name ? { name: c.name, email } : { email };
}
