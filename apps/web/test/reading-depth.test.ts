import { describe, expect, it, vi } from "vitest";

// The app's client reads the page address and the tab's storage when it loads (Node 24 has neither).
vi.hoisted(() => {
  (globalThis as { location?: unknown }).location ??= new URL("https://hub.test/");
  (globalThis as { sessionStorage?: unknown }).sessionStorage ??= { getItem: () => null, setItem() {}, removeItem() {} };
});
import { downloadUrlData, safeFileName } from "../src/lib/download";
import { nextZoom, READING_ZOOM_STEPS } from "../src/features/mail/readingZoom";
import { frameLinkHref, parseFrameLink } from "../src/features/mail/linkCheck";
import { galleryStep } from "../src/features/mail/Attachments";
import { authVerdict, groupFingerprint, signatureLabel } from "../src/features/mail/MessageTools";
import { folderLabel, importSummary } from "../src/features/settings/ImportExport";
import { mailElementProblem, type ParsedElement } from "../src/features/mail/mailHtml";

const XHTML = "http://www.w3.org/1999/xhtml";
const el = (localName: string, attrs: Record<string, string>): ParsedElement => ({
  localName,
  namespaceURI: XHTML,
  attributes: Object.entries(attrs).map(([name, value]) => ({ name, value })),
});

describe("file names", () => {
  it("drops characters file systems refuse", () => {
    expect(safeFileName('Re: Q4 "plan" <draft>/v2?', "eml")).toBe("Re Q4 plan draft v2.eml");
  });
  it("falls back when nothing is left", () => {
    expect(safeFileName(" :: ", "eml")).toBe("message.eml");
    expect(safeFileName("...hidden", "pdf")).toBe("hidden.pdf");
  });
  it("keeps names short", () => {
    expect(safeFileName("x".repeat(300), "eml").length).toBe(84);
  });
  it("builds DownloadURL drag data without stray colons in the name", () => {
    expect(downloadUrlData("message/rfc822", "Re: hi.eml", "https://hub.test/api/v1/messages/m1/raw")).toBe(
      "message/rfc822:Re  hi.eml:https://hub.test/api/v1/messages/m1/raw",
    );
  });
});

describe("text size", () => {
  it("steps through the sizes and stops at the ends", () => {
    expect(nextZoom(1, 1)).toBe(1.1);
    expect(nextZoom(1, -1)).toBe(0.9);
    expect(nextZoom(READING_ZOOM_STEPS[READING_ZOOM_STEPS.length - 1]!, 1)).toBe(2);
    expect(nextZoom(0.8, -1)).toBe(0.8);
    expect(nextZoom(1.5, 0)).toBe(1);
  });
  it("snaps a value between steps", () => {
    expect(nextZoom(1.2, 1)).toBe(1.25);
    expect(nextZoom(1.2, -1)).toBe(1.1);
  });
});

describe("link check from a framed message", () => {
  it("round-trips the link through the check page address", () => {
    const link = { href: "https://portal-login.secure-check.net/x?a=1&b=2", host: "portal-login.secure-check.net", shown: "portal.northwind.studio" };
    const href = frameLinkHref("https://hub.test", link);
    expect(href.startsWith("https://hub.test/link-check#")).toBe(true);
    expect(parseFrameLink(new URL(href).hash)).toEqual(link);
  });
  it("shows the host of the link itself, not one written into the address", () => {
    expect(parseFrameLink("#u=https%3A%2F%2Fevil.test%2F&h=bank.test&s=bank.test")?.host).toBe("evil.test");
  });
  it("refuses anything but web links", () => {
    expect(parseFrameLink("#u=javascript%3Aalert(1)&h=x&s=y")).toBeNull();
    expect(parseFrameLink("#h=x")).toBeNull();
  });
});

describe("attachment gallery", () => {
  const list = [{ id: "a" }, { id: "b" }, { id: "c" }];
  it("wraps around in both directions", () => {
    expect(galleryStep(list, "c", 1)).toBe("a");
    expect(galleryStep(list, "a", -1)).toBe("c");
    expect(galleryStep(list, "b", 1)).toBe("c");
  });
  it("leaves an unknown or closed preview alone", () => {
    expect(galleryStep(list, null, 1)).toBeNull();
    expect(galleryStep(list, "z", 1)).toBe("z");
  });
});

describe("signatures and sender checks", () => {
  it("names every signature state", () => {
    expect(signatureLabel("valid")).toEqual({ label: "Signed", tone: "good" });
    expect(signatureLabel("invalid").tone).toBe("bad");
    expect(signatureLabel("untrusted").tone).toBe("warn");
    expect(signatureLabel("unknownKey").tone).toBe("neutral");
  });
  it("groups a fingerprint in fours", () => {
    expect(groupFingerprint("5c219ae0b477")).toBe("5C21 9AE0 B477");
  });
  it("reads SPF, DKIM and DMARC results", () => {
    expect(authVerdict("pass").tone).toBe("good");
    expect(authVerdict("FAIL").tone).toBe("bad");
    expect(authVerdict("softfail").text).toBe("Failed (soft)");
    expect(authVerdict(undefined).text).toBe("Not checked");
    expect(authVerdict("neutral")).toEqual({ text: "neutral", tone: "neutral" });
  });
});

describe("import and export", () => {
  it("summarises an import", () => {
    expect(importSummary({ imported: 1, failed: 0 })).toBe("Imported 1 message");
    expect(importSummary({ imported: 1234, failed: 2 })).toBe("Imported 1,234 messages (2 failed)");
  });
  it("names standard folders, other folders by path", () => {
    expect(folderLabel({ role: "inbox", path: "INBOX", name: "INBOX" })).toBe("Inbox");
    expect(folderLabel({ role: null, path: "Clients/Acme", name: "Acme" } as never)).toBe("Clients/Acme");
  });
});

describe("marks the Hub adds to mail", () => {
  it("allows the quote and link host marks", () => {
    expect(mailElementProblem(el("div", { "data-quote": "" }), "https://hub.test")).toBeNull();
    expect(mailElementProblem(el("a", { href: "https://evil.test/", "data-host": "evil.test", "data-mismatch": "bank.test" }), "https://hub.test")).toBeNull();
  });
  it("still refuses other data attributes", () => {
    expect(mailElementProblem(el("a", { "data-x": "1" }), "https://hub.test")).not.toBeNull();
  });
});
