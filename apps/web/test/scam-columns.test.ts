import type { Message, ThreadSummary } from "@postern/protocol";
import { DEFAULT_ACCOUNT_SETTINGS } from "@postern/protocol";
import { createElement } from "react";
import { renderToString } from "react-dom/server";
import { afterEach, describe, expect, it, vi } from "vitest";

const env = vi.hoisted(() => ({ thread: null as unknown }));
vi.mock("../src/app/hooks", () => ({ useEntity: () => env.thread, useShortcutKeys: () => undefined }));
vi.mock("../src/app/client", () => ({ openExternal: () => undefined, desktop: undefined, isDemo: false }));

import { addressParts } from "@postern/core";
import { TooltipProvider } from "../src/components/ui";
import { clampWidth, clickSort, fitWidths, gridTemplate, moveColumn, normalizeColumns, shownColumns, toggleColumn, MIN_WIDTHS, behindSubject, dragOffsets, dropIndex } from "../src/features/mail/columns";
import { holdLink, parseFrameLink } from "../src/features/mail/linkCheck";
import { RiskBanner, RiskMark, riskReasons, SenderAddress } from "../src/features/mail/risk";
import { ThreadRow, type RowContext } from "../src/features/mail/ThreadRow";
import { providerChoice, providerRequest } from "../src/features/settings/aiProvider";
import { loadCatalog, setLocale } from "../src/lib/i18n";

afterEach(() => setLocale("en"));

const DEFAULTS = DEFAULT_ACCOUNT_SETTINGS.listColumns;
const html = (el: React.ReactElement) => renderToString(createElement(TooltipProvider, null, el)).replace(/<!-- -->/g, "");

const scam = {
  id: "m1",
  from: { name: "DHL Paket", email: "noreply@dhl.paket-status.x7kqz2.top" },
  senderDomain: "x7kqz2.top",
  warnings: [
    { kind: "first_time_sender", message: "First message from this address." },
    { kind: "brand_impersonation", message: "Not DHL." },
  ],
  aiCheck: { verdict: "dangerous", score: 96, reason: "Asks for money.", checkedAt: "2026-12-25T00:00:00Z" },
} as unknown as Message;

describe("sender address", () => {
  it("emphasises the part that says who owns it, and only that", () => {
    expect(addressParts("noreply@dhl.paket-status.x7kqz2.top", "x7kqz2.top")).toEqual({ rest: "noreply@dhl.paket-status.", domain: "x7kqz2.top" });
    expect(addressParts("a@Example.COM", "example.com")).toEqual({ rest: "a@", domain: "Example.COM" });
    // A domain that doesn't match the address (or none): nothing is made bold.
    expect(addressParts("a@evil.top", "good.com").domain).toBe("");
    expect(addressParts("a@evil.top").domain).toBe("");
    const out = html(createElement(SenderAddress, { email: scam.from.email, senderDomain: scam.senderDomain }));
    expect(out).toContain('<b class="addr-domain">x7kqz2.top</b>');
    expect(out).toContain('<span class="addr-rest">noreply@dhl.paket-status.</span>');
  });
});

describe("risk mark and banner", () => {
  it("never says it with colour alone", () => {
    const danger = html(createElement(RiskMark, { risk: "dangerous", word: true }));
    expect(danger).toContain("Possible scam");
    expect(danger).toContain('aria-label="Possible scam"');
    expect(danger).toContain('title="Possible scam"');
    const sus = html(createElement(RiskMark, { risk: "suspicious" }));
    expect(sus).toContain('aria-label="Suspicious"');
    expect(sus).not.toContain("risk-word");
  });

  it("lists the reasons, the first-time note last and never alone, then the AI's verdict", () => {
    expect(riskReasons(scam)).toEqual(["Not DHL.", "First message from this address."]);
    expect(riskReasons({ warnings: [scam.warnings[0]!] })).toEqual([]);
    const out = html(createElement(RiskBanner, { m: scam, risk: "dangerous", onSpam: () => undefined, onSafe: () => undefined }));
    expect(out).toContain("This is probably not from who it says it is");
    expect(out).toContain("Really sent from:");
    expect(out).toContain("AI check: 96 of 100 – Asks for money.");
    expect(out).toContain("btn-primary");
    expect(out).not.toMatch(/verified|is genuine/i);
  });

  it("suspicious mail has no primary button; in Spam there is nothing to move", () => {
    const out = html(createElement(RiskBanner, { m: scam, risk: "suspicious", onSafe: () => undefined }));
    expect(out).toContain("Be careful with this message");
    expect(out).not.toContain("btn-primary");
    expect(out).not.toContain("Move to Spam");
  });

  it("speaks German", async () => {
    await loadCatalog("de");
    setLocale("de");
    const out = html(createElement(RiskBanner, { m: scam, risk: "dangerous", onSpam: () => undefined, onSafe: () => undefined }));
    for (const text of ["Diese Mail ist wahrscheinlich nicht vom angegebenen Absender", "Tatsächlich gesendet von:", "In Spam verschieben", "Das ist sicher", "KI-Prüfung: 96 von 100"]) expect(out).toContain(text);
  });
});

describe("links in dangerous mail", () => {
  const link = (attrs: Record<string, string>) => ({ getAttribute: (n: string) => attrs[n] ?? null, setAttribute: (n: string, v: string) => void (attrs[n] = v), attrs });

  it("lead to the page that asks first, keeping the real address", () => {
    const a = link({ href: "https://dhl.paket-status.x7kqz2.top/pay" });
    expect(holdLink(a as unknown as Element, "https://hub.example")).toBe(true);
    expect(a.attrs["data-held"]).toBe("https://dhl.paket-status.x7kqz2.top/pay");
    expect(a.attrs["data-host"]).toBe("dhl.paket-status.x7kqz2.top");
    expect(a.attrs.href!.startsWith("https://hub.example/link-check#")).toBe(true);
    expect(parseFrameLink(new URL(a.attrs.href!).hash)).toMatchObject({ href: "https://dhl.paket-status.x7kqz2.top/pay", host: "dhl.paket-status.x7kqz2.top", risk: true });
  });

  it("leaves mail addresses and anchors alone", () => {
    for (const href of ["mailto:a@example.com", "#top"]) expect(holdLink(link({ href }) as unknown as Element, "https://hub.example")).toBe(false);
  });
});

describe("AI provider choice", () => {
  it("OpenAI is the compatible provider at OpenAI's address, and is recognised again", () => {
    const req = providerRequest("openai", "http://ignored");
    expect(req).toEqual({ provider: "openai-compatible", baseUrl: "https://api.openai.com" });
    expect(providerChoice(req)).toBe("openai");
    expect(providerChoice({ provider: "openai-compatible", baseUrl: "https://api.openai.com/v1/" })).toBe("openai");
    expect(providerChoice({ provider: "openai-compatible", baseUrl: "http://ollama.local:11434/v1" })).toBe("openai-compatible");
    expect(providerChoice({ provider: "openai-compatible", baseUrl: "https://api.openai.com.evil.top" })).toBe("openai-compatible");
    expect(providerChoice(providerRequest("anthropic", ""))).toBe("anthropic");
  });
});

describe("columns", () => {
  it("keeps the subject and drops names it doesn't know", () => {
    expect(normalizeColumns(undefined)).toEqual(DEFAULTS);
    expect(normalizeColumns(["from", "date", "from", "nope" as never])).toEqual(["from", "subject", "date"]);
  });

  it("switches columns on and off, the subject excepted", () => {
    expect(toggleColumn(DEFAULTS, "subject")).toEqual(DEFAULTS);
    const off = toggleColumn(DEFAULTS, "tags");
    expect(off).not.toContain("tags");
    expect(toggleColumn(off, "tags")).toEqual(DEFAULTS);
    expect(toggleColumn(DEFAULTS, "size").at(-1)).toBe("size");
  });

  it("moves by one step among the shown columns, or to where it was dropped", () => {
    expect(moveColumn(DEFAULTS, "date", -1).indexOf("date")).toBe(DEFAULTS.indexOf("tags"));
    expect(moveColumn(DEFAULTS, "mailbox", "from")[2]).toBe("mailbox");
    expect(moveColumn(DEFAULTS, "flag", -1)).toEqual(DEFAULTS);
    // Narrow: tags and mailbox are out of view, so "right" of date is nothing.
    expect(moveColumn(DEFAULTS, "date", 1, shownColumns(DEFAULTS, 500))).toEqual(DEFAULTS);
  });

  it("turns the sort around on the same header", () => {
    expect(clickSort("from", "date", "desc")).toEqual({ sortBy: "from", sortOrder: "asc" });
    expect(clickSort("from", "from", "asc")).toEqual({ sortBy: "from", sortOrder: "desc" });
    expect(clickSort("size", "from", "asc")).toEqual({ sortBy: "size", sortOrder: "desc" });
  });

  it("loses columns one by one as it gets narrower, down to the smallest table of 380", () => {
    expect(shownColumns([...DEFAULTS, "size"], 759)).toEqual(["flag", "attachment", "from", "subject", "tags", "date", "size"]);
    expect(shownColumns([...DEFAULTS, "size"], 699)).toEqual(["flag", "attachment", "from", "subject", "tags", "date"]);
    expect(shownColumns([...DEFAULTS, "size"], 639)).toEqual(["flag", "attachment", "from", "subject", "date"]);
    expect(shownColumns(DEFAULTS, 479)).toEqual(["flag", "from", "subject", "date"]);
    expect(shownColumns(DEFAULTS, 439)).toEqual(["from", "subject", "date"]);
    expect(shownColumns(DEFAULTS, 900)).toEqual(DEFAULTS);
    // Flag and paperclip then stand behind the subject, unless they are switched off.
    expect(behindSubject(DEFAULTS, 380)).toEqual(["flag", "attachment"]);
    expect(behindSubject(DEFAULTS, 500)).toEqual([]);
    expect(behindSubject(["from", "subject"], 380)).toEqual([]);
  });

  it("fits its smallest table without cutting a column below its minimum", () => {
    const shown = shownColumns(DEFAULTS, 380);
    const used = Object.values(fitWidths(shown, {}, 380)).reduce((a, b) => a + b, 0);
    expect(380 - 48 - used).toBeGreaterThanOrEqual(MIN_WIDTHS.subject - 1);
  });

  it("works out where a dragged column goes and how the others make room", () => {
    const widths = [24, 100, 200, 80];
    // The second one, its middle moved past the third's middle.
    expect(dropIndex(widths, 1, 74, 0)).toBe(1);
    expect(dropIndex(widths, 1, 130, 0)).toBe(2);
    expect(dropIndex(widths, 1, 500, 0)).toBe(3);
    expect(dropIndex(widths, 3, 0, 0)).toBe(0);
    expect(dragOffsets(widths, 1, 1)).toEqual([0, 0, 0, 0]);
    expect(dragOffsets(widths, 1, 3)).toEqual([0, 280, -100, -100]);
    expect(dragOffsets(widths, 3, 0)).toEqual([80, 80, 80, -324]);
  });

  it("leaves the subject its room and doesn't move widths that already fit", () => {
    const shown = shownColumns(DEFAULTS, 600);
    const w = fitWidths(shown, { from: 500 }, 600);
    const fixed = Object.values(w).reduce((a, b) => a + b, 0);
    expect(600 - 48 - fixed).toBeGreaterThanOrEqual(MIN_WIDTHS.subject - 1);
    expect(fitWidths(shown, w, 600)).toEqual(w);
    expect(gridTemplate(["from", "subject"], { from: 100 })).toBe("24px 100px minmax(0, 1fr) 24px");
    expect(clampWidth("date", 1)).toBe(MIN_WIDTHS.date);
  });
});

describe("list rows", () => {
  const thread = {
    id: "t1",
    subject: "Pay the fee",
    snippet: "Dear customer",
    participants: [{ name: "DHL Paket", email: scam.from.email }],
    lastFrom: { name: "DHL Paket", email: scam.from.email },
    messageCount: 1,
    unreadCount: 1,
    lastMessageAt: "2026-12-25T06:10:00Z",
    mailboxIds: ["a"],
    folderIds: [],
    tagIds: [],
    flagged: false,
    hasAttachments: false,
    draftCount: 0,
    risk: "dangerous",
  } as unknown as ThreadSummary;
  const ctx = {
    mailboxColors: new Map([["a", "#000"]]),
    mailboxNames: new Map([["a", "work"]]),
    tags: new Map(),
    me: [],
    view: "inbox",
    compact: false,
    terms: [],
    swipeLeft: "archive",
    swipeRight: "read",
    swipeLeftLong: "same",
    swipeRightLong: "same",
    rows: "thread",
    previewLines: 2,
    showAvatars: false,
    columns: null,
    behind: [],
    bySize: false,
    inTrashOrSpam: false,
    dueLabel: () => ({ text: "", overdue: false }),
    flagNames: [],
    listDate: () => "06:10",
    futureDate: () => "",
    prefetch: () => undefined,
  } as unknown as RowContext;
  const draw = (context: RowContext) => {
    env.thread = thread;
    return html(createElement(ThreadRow, { id: "t1", active: false, rowindex: context.columns ? 2 : undefined, posinset: 1, setsize: 1, ctx: context, onOpen: () => undefined, onToggleSelect: () => undefined, actions: {} as never, onSnooze: () => undefined }));
  };

  it("carry the mark, with its word in rows and as a sign in the table", () => {
    const rows = draw(ctx);
    expect(rows).toContain("risk-mark is-dangerous");
    expect(rows).toContain("risk-word");
    expect(rows).toContain('role="option"');
    const table = draw({ ...ctx, columns: ["from", "subject", "date", "mailbox"] });
    expect(table).toContain('role="row"');
    expect(table).toContain('aria-rowindex="2"');
    expect(table.match(/role="gridcell"/g)).toHaveLength(5);
    expect(table).toContain("risk-mark is-dangerous");
    expect(table).not.toContain("risk-word");
    expect(table).toMatch(/aria-label="Unread, Possible scam, DHL Paket/);
    expect(table).not.toContain("Dear customer");
  });
});
