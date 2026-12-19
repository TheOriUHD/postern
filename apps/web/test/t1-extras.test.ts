import type { CloudLink, Contact, Mailbox, Template } from "@postern/protocol";
import { describe, expect, it, vi } from "vitest";

vi.mock("../src/features/mailboxes/extras", () => ({
  allowCloudLabel: () => "",
  hasExtra: (mb: Mailbox, x: string) => !!mb.extras?.granted.includes(x as never),
  canAsk: (mb: Mailbox, x: string) => !!mb.extras?.available.includes(x as never),
}));

import { cloudLinkHtml, cloudOffer, splitBySize } from "../src/features/compose/cloudLink";
import { CARET_MARK, fillTemplateFor, recipientForTemplate } from "../src/features/compose/templateInsert";

const file = (name: string, size: number) => ({ name, size }) as File;

describe("large files", () => {
  it("keeps what fits and sets the rest aside", () => {
    const { fit, big } = splitBySize([file("a", 10), file("b", 20), file("c", 5)], [{ id: "u", filename: "x", size: 70, contentType: "" } as never], 99);
    expect(fit.map((f) => f.name)).toEqual(["a", "c"]);
    expect(big.map((f) => f.name)).toEqual(["b"]);
  });

  it("knows no limit when the Hub gives none", () => {
    expect(splitBySize([file("a", 1e12)], [], undefined).big).toEqual([]);
  });

  it("writes an escaped link, with a note for organization-only links", () => {
    const link: CloudLink = { url: "https://x.test/?a=1&b=2", filename: "Q4 <plan>.pdf", size: 2048, service: "onedrive", scope: "organization" } as unknown as CloudLink;
    const html = cloudLinkHtml(link);
    expect(html).toContain('href="https://x.test/?a=1&amp;b=2"');
    expect(html).toContain("Q4 &lt;plan&gt;.pdf");
    expect(html).toContain("organization");
    expect(cloudLinkHtml({ ...link, scope: "anyone" } as CloudLink)).not.toContain("organization");
  });

  it("offers links only where the mailbox can give them", () => {
    const mb = (granted: string[], available: string[], provider = "microsoft") => ({ provider, extras: { granted, available } }) as unknown as Mailbox;
    expect(cloudOffer(mb(["cloudFiles"], ["cloudFiles"]), true)).toBe("granted");
    expect(cloudOffer(mb([], ["cloudFiles"]), true)).toBe("available");
    expect(cloudOffer(mb([], [], "imap"), true)).toBeNull();
    expect(cloudOffer(mb(["cloudFiles"], ["cloudFiles"]), false)).toBeNull();
  });
});

describe("templates", () => {
  it("prefers the address book's name", () => {
    const contacts = [{ id: "c", name: "Priya Raman", emails: ["PRIYA@x.test"] } as Contact];
    expect(recipientForTemplate({ email: "priya@x.test" }, contacts)).toEqual({ name: "Priya Raman", email: "priya@x.test" });
    expect(recipientForTemplate({ name: "Sam", email: "sam@x.test" }, contacts)).toEqual({ name: "Sam", email: "sam@x.test" });
    expect(recipientForTemplate(undefined, contacts)).toBeNull();
  });

  it("fills body and subject, escapes names and marks the caret", () => {
    const tpl = { id: "t", name: "Intro", html: "<p>Hi {first name},</p><p>{cursor}</p><p>{my first name}</p>", subject: "For {first name}" } as Template;
    const out = fillTemplateFor(tpl, { to: { name: "R&D Ng", email: "t@x.test" }, identity: { name: "Ana Lima", email: "a@x.test" } as never });
    expect(out.html).toContain("Hi R&amp;D,");
    expect(out.html).toContain(CARET_MARK);
    expect(out.html).toContain("Ana");
    expect(out.subject).toBe("For R&D");
  });
});
