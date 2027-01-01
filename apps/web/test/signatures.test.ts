import { signatureFor, type Identity } from "@postern/protocol";
import { describe, expect, it } from "vitest";
import { joinDraftHtml, splitDraftHtml } from "../src/features/compose/draftHtml";
import { autoSignature } from "../src/features/compose/session";
import { assignmentPatch, freeSignatureName, identitySignatures, newSignatureId, signatureChoices, signaturePatch, signatureSettings, usedBy } from "../src/features/compose/signatures";

const QUOTE = '<div class="mc-quote">\n<div class="mc-attribution">On Mon, Bob wrote:</div>\n<blockquote type="cite">Hello<div class="mc-signature" data-mc-signature="x">Bob\'s own</div></blockquote>\n</div>';

describe("draft HTML: a signature below the quoted text", () => {
  it("splits what the Hub writes for bottom-posting", () => {
    const parts = splitDraftHtml(`<p><br></p>\n${QUOTE}\n<div class="mc-signature" data-mc-signature="idn_1"><p>Ada</p></div>`, { reply: true });
    expect(parts).toMatchObject({ body: "<p></p>", signature: "<p>Ada</p>", signatureBelow: true, quote: QUOTE });
  });

  it("puts it back below on saving, and reads it the same way again", () => {
    const parts = { body: "<p>Hi</p>", signature: "<p>Ada</p>", signatureBelow: true, quote: QUOTE };
    const html = joinDraftHtml(parts);
    expect(html.indexOf("mc-quote")).toBeLessThan(html.lastIndexOf("data-mc-signature"));
    expect(splitDraftHtml(html, { reply: true })).toMatchObject(parts);
  });

  it("does not take the quoted mail's own signature for the sender's", () => {
    const parts = splitDraftHtml(`<p>Hi</p>${QUOTE}`, { reply: true });
    expect(parts.signature).toBeNull();
    expect(parts.quote).toBe(QUOTE);
  });

  it("reads a 'none' marker below the quote as no signature", () => {
    const parts = splitDraftHtml(`<p>Hi</p>${QUOTE}\n<span data-mc-signature="none"></span>`, { reply: true });
    expect(parts).toMatchObject({ signature: null, signatureRemoved: true, quote: QUOTE });
    expect(joinDraftHtml(parts)).toBe(`<p>Hi</p><span data-mc-signature="none"></span>${QUOTE}`);
  });

  it("keeps the usual order above the quote, and without a quote", () => {
    expect(joinDraftHtml({ body: "<p>Hi</p>", signature: "<p>Ada</p>", quote: QUOTE })).toMatch(/data-mc-signature[\s\S]*mc-quote/);
    expect(joinDraftHtml({ body: "<p>Hi</p>", signature: "<p>Ada</p>", signatureBelow: true, quote: "" })).toContain("<p>Hi</p><div class=\"mc-signature\"");
  });
});

const ident = (over: Partial<Identity> = {}): Identity => ({ id: "idn_1", mailboxId: "mbx_1", email: "a@x", name: "A", signatureHtml: "<p>New</p>", isDefault: true, sortOrder: 0, ...over });

describe("which signature a message gets", () => {
  it("new mail the new-mail one, replies the reply one; an older Hub the one for both", () => {
    const i = ident({ signatures: [{ id: "a", name: "A", html: "<p>New</p>" }], signatureReplyHtml: "" });
    expect(signatureFor(i)).toBe("<p>New</p>");
    expect(signatureFor(i, "reply")).toBe("");
    expect(signatureFor(ident(), "forward")).toBe("<p>New</p>");
  });

  it("marks a reply without a signature so the Hub adds none, and places it as set up", () => {
    expect(autoSignature(ident({ signatures: [], signatureHtml: "", signatureReplyHtml: "" }), "reply")).toEqual({ signature: null, signatureRemoved: true, signatureBelow: false });
    expect(autoSignature(ident({ signatures: [], signatureReplyHtml: "<p>R</p>", signaturePlacement: "below" }), "reply")).toEqual({ signature: "<p>R</p>", signatureRemoved: false, signatureBelow: true });
    // New mail is never "below" and an empty one needs no marker.
    expect(autoSignature(ident({ signatureHtml: "", signaturePlacement: "below" }), null)).toEqual({ signature: null, signatureRemoved: false, signatureBelow: false });
  });
});

describe("signature settings", () => {
  it("reads an older Hub's one signature as a list of one used for both", () => {
    expect(signatureSettings(ident())).toMatchObject({ signatures: [{ id: "sig_main", html: "<p>New</p>" }], newId: "sig_main", replyId: "sig_main", placement: "above" });
    expect(identitySignatures(ident({ signatureHtml: "" }))).toEqual([]);
  });

  it("drops choices that name no listed signature", () => {
    const s = signatureSettings(ident({ signatures: [{ id: "a", name: "A", html: "" }], signatureNewId: "gone", signatureReplyId: "a", signaturePlacement: "below" }));
    expect(s).toMatchObject({ newId: "", replyId: "a", placement: "below" });
  });

  it("saves the whole list with the choices, or only the new-mail signature to an older Hub", () => {
    const s = { signatures: [{ id: "a", name: " Work ", html: "<p>W</p>" }, { id: "b", name: "", html: "<p></p>" }], newId: "a", replyId: "gone", placement: "below" as const };
    expect(signaturePatch(s, true)).toEqual({
      signatures: [
        { id: "a", name: "Work", html: "<p>W</p>" },
        { id: "b", name: "Signature", html: "" },
      ],
      signatureNewId: "a",
      signatureReplyId: "",
      signaturePlacement: "below",
    });
    expect(signaturePatch(s, false)).toEqual({ signatureHtml: "<p>W</p>" });
  });

  it("makes ids the Hub takes", () => {
    for (let i = 0; i < 20; i++) expect(newSignatureId()).toMatch(/^[a-z0-9_]{1,40}$/);
  });
});

describe("the signature library", () => {
  const lib = [
    { id: "a", name: "Signature", html: "<p>A</p>", sortOrder: 0, updatedAt: "" },
    { id: "b", name: "Company", html: "<p>B</p>", sortOrder: 1, updatedAt: "" },
  ];
  const me = ident({ signatureNewId: "b", signatureReplyId: "" });

  it("lists the whole library for the composer, the assigned one first", () => {
    expect(signatureChoices(lib, me, "new").map((s) => s.id)).toEqual(["b", "a"]);
    expect(signatureChoices(lib, me, "reply").map((s) => s.id)).toEqual(["a", "b"]);
  });

  it("says who uses one and changes only what differs", () => {
    expect(usedBy([me], "b")).toEqual([{ identity: me, new: true, reply: false }]);
    expect(assignmentPatch(me, "b", { new: true, reply: false })).toBeNull();
    expect(assignmentPatch(me, "b", { new: false, reply: true })).toEqual({ signatureNewId: "", signatureReplyId: "b" });
    // Unticking "new" on an address that uses another one leaves that one.
    expect(assignmentPatch(me, "a", { new: false, reply: false })).toBeNull();
  });

  it("finds a free name", () => {
    expect(freeSignatureName(lib, "Signature")).toBe("Signature 2");
    expect(freeSignatureName(lib, "Handwritten")).toBe("Handwritten");
  });
});
