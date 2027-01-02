import { describe, expect, it } from "vitest";
import { joinDraftHtml, mapImageSources, quoteForEditing, quoteInner, splitDraftHtml } from "../src/features/compose/draftHtml";
import { normalizeLink } from "../src/features/compose/links";
import { forwardSubject, localPrefill, pickIdentity, replyRecipients, replySubject } from "../src/features/compose/prefill";
import { fakeHub } from "./compose-helpers";

// What hub/internal/mail/compose/prefill.go writes for a reply and a forward.
const HUB_REPLY =
  '<p><br></p>\n<div class="mc-signature" data-mc-signature="idn_work"><b>Alice</b><br>ACME</div>\n<div class="mc-quote">\n<div class="mc-attribution">On Mon, 2 Jan 2026 at 10:00, Bob &lt;bob@example.com&gt; wrote:</div>\n<blockquote type="cite" style="margin:0 0 0 .8ex;border-left:1px solid #ccc;padding-left:1ex">\n<table><tr><td>Hello <img src="https://tracker.example/p.gif" alt="logo"></td></tr></table>\n</blockquote>\n</div>';
const HUB_FORWARD = '<p><br></p>\n<div class="mc-forward">---------- Forwarded message ---------<br>\nFrom: Bob &lt;bob@example.com&gt;<br>\n<br>\n<p>Original</p>\n</div>';

describe("draft HTML: text, signature, quoted original", () => {
  it("splits what the Hub prefills for a reply, and leaves the quote exactly as it came", () => {
    const parts = splitDraftHtml(HUB_REPLY);
    expect(parts.body).toBe("<p></p>");
    expect(parts.signature).toBe("<b>Alice</b><br>ACME");
    expect(parts.quote.startsWith('<div class="mc-quote">')).toBe(true);
    expect(parts.quote).toContain("<table><tr><td>Hello");
    expect(parts.quote.endsWith("</div>")).toBe(true);
  });

  it("splits a forward (no signature)", () => {
    const parts = splitDraftHtml(HUB_FORWARD);
    expect(parts.body).toBe("<p></p>");
    expect(parts.signature).toBeNull();
    expect(parts.quote.startsWith('<div class="mc-forward">')).toBe(true);
  });

  it("writes the Hub's signature marker, so the Hub does not add the signature a second time", () => {
    const html = joinDraftHtml({ body: "<p>Hi</p>", signature: "<p>Alice</p>", quote: "" });
    expect(html).toContain("data-mc-signature");
    expect(html).toBe('<p>Hi</p><div class="mc-signature" data-mc-signature="1" data-signature="1"><p>Alice</p></div>');
  });

  it("round-trips: what is joined splits back into the same parts", () => {
    const first = splitDraftHtml(HUB_REPLY);
    const typed = { ...first, body: "<p>Thanks, see you <strong>then</strong>.</p>" };
    const again = splitDraftHtml(joinDraftHtml(typed));
    expect(again).toEqual(typed);
    expect(splitDraftHtml(joinDraftHtml(again))).toEqual(typed);
  });

  it("remembers that the signature was taken off, with a marker the Hub respects", () => {
    const html = joinDraftHtml({ body: "<p>Hi</p>", signature: "<p>Alice</p>", signatureRemoved: true, quote: "" });
    expect(html).toContain("data-mc-signature");
    expect(html).not.toContain("Alice");
    const parts = splitDraftHtml(html);
    expect(parts).toEqual({ body: "<p>Hi</p>", signature: null, signatureRemoved: true, quote: "" });
  });

  it("still opens drafts saved by the earlier web composer", () => {
    const parts = splitDraftHtml('<p>Hi</p><div data-signature="1"><p>Alice</p></div><div data-quote="1"><p>On … wrote:</p><blockquote>old</blockquote></div>');
    expect(parts.body).toBe("<p>Hi</p>");
    expect(parts.signature).toBe("<p>Alice</p>");
    expect(parts.quote).toBe('<div data-quote="1"><p>On … wrote:</p><blockquote>old</blockquote></div>');
  });

  it("opens the demo's format: signature followed by a bare quote, or a quote with its 'wrote:' line", () => {
    const withSig = splitDraftHtml('<p></p><div data-signature="1">Alice</div><p>On Jan 1, Bob wrote:</p><blockquote><p>Hello</p></blockquote>');
    expect(withSig.body).toBe("<p></p>");
    expect(withSig.signature).toBe("Alice");
    expect(withSig.quote).toBe('<div data-quote="1"><p>On Jan 1, Bob wrote:</p><blockquote><p>Hello</p></blockquote></div>');
    const bare = "<p>Sure.</p><p>On Jan 1, Bob wrote:</p><blockquote><p>Hello</p></blockquote>";
    const noSig = splitDraftHtml(bare, { reply: true });
    expect(noSig.body).toBe("<p>Sure.</p>");
    expect(noSig.quote).toContain("Bob wrote:");
    expect(splitDraftHtml(joinDraftHtml(noSig), { reply: true })).toEqual(noSig);
    // In a new message the very same lines are the user's own text.
    expect(splitDraftHtml(bare)).toEqual({ body: bare, signature: null, quote: "" });
  });

  it("keeps text typed below or between a quote moved into the text", () => {
    const below = "<p>On Jan 1, Bob wrote:</p><blockquote><p>Hello</p></blockquote><p>Sure, see you then.</p>";
    expect(splitDraftHtml(below, { reply: true })).toEqual({ body: below, signature: null, quote: "" });
    const between = "<p>On Jan 1, Bob wrote:</p><blockquote><p>Hello</p></blockquote><p>Yes.</p><blockquote><p>Lunch?</p></blockquote>";
    expect(splitDraftHtml(between, { reply: true })).toEqual({ body: between, signature: null, quote: "" });
  });

  it("finds the German attribution line the Hub writes for German users", () => {
    const bare = "<p>Gerne.</p><p>Am Mo., 2. Nov. 2026 um 11:04 schrieb Bob &lt;bob@b.test&gt;:</p><blockquote><p>Hallo</p></blockquote>";
    const parts = splitDraftHtml(bare, { reply: true });
    expect(parts.body).toBe("<p>Gerne.</p>");
    expect(parts.quote).toContain("schrieb Bob");
    // "schrieb" inside a sentence is the user's own text.
    const own = "<p>Er schrieb mir gestern das hier</p><blockquote><p>Zitat</p></blockquote>";
    expect(splitDraftHtml(own, { reply: true }).quote).toBe("");
  });

  it("opens drafts from the phone app", () => {
    const parts = splitDraftHtml('<div data-mc-body="1"><div>Hi</div></div><div data-mc-signature="1"><br>-- <br>Alice</div><div data-mc-tail="1"><br><blockquote>old</blockquote></div>');
    expect(parts.body).toBe('<div data-mc-body="1"><div>Hi</div></div>');
    expect(parts.signature).toBe("<br>-- <br>Alice");
    expect(parts.quote).toBe('<div data-mc-tail="1"><br><blockquote>old</blockquote></div>');
  });

  it("keeps a quote block the user typed in their own text", () => {
    const html = "<p>As the manual says:</p><blockquote><p>Do not press the red button.</p></blockquote><p>So I didn't.</p>";
    expect(splitDraftHtml(html)).toEqual({ body: html, signature: null, quote: "" });
  });

  it("is not fooled by markers inside the quoted mail", () => {
    // Replying to a mail that was itself written here: its signature and quote sit inside ours.
    const quote = '<div class="mc-quote"><blockquote type="cite"><p>Earlier</p><div class="mc-signature" data-mc-signature="x">Bob</div><div class="mc-quote"><blockquote>older</blockquote></div></blockquote></div>';
    const parts = splitDraftHtml(`<p>Reply</p>${quote}`);
    expect(parts.body).toBe("<p>Reply</p>");
    expect(parts.signature).toBeNull();
    expect(parts.quote).toBe(quote);
  });

  it("copes with attributes that contain '>' and with nested blocks in the signature", () => {
    const parts = splitDraftHtml('<p><a href="https://example.com/?a=1>2">x</a></p><div class="mc-signature" data-mc-signature="1"><div><div>Alice</div><img src="a.png"></div></div><div class="mc-quote">q</div>');
    expect(parts.body).toBe('<p><a href="https://example.com/?a=1>2">x</a></p>');
    expect(parts.signature).toBe('<div><div>Alice</div><img src="a.png"></div>');
    expect(parts.quote).toBe('<div class="mc-quote">q</div>');
  });

  it("treats nothing, and an empty paragraph, as an empty text", () => {
    expect(splitDraftHtml("")).toEqual({ body: "<p></p>", signature: null, quote: "" });
    expect(splitDraftHtml("<p><br></p>").body).toBe("<p></p>");
    expect(splitDraftHtml("<p>Just text</p>")).toEqual({ body: "<p>Just text</p>", signature: null, quote: "" });
  });

  it("shows and edits the inside of the quote, without loading the sender's pictures", () => {
    const { quote } = splitDraftHtml(HUB_REPLY);
    expect(quoteInner(quote).startsWith('<div class="mc-attribution">')).toBe(true);
    const editable = quoteForEditing(quote);
    expect(editable).not.toContain("<img");
    expect(editable).toContain("[logo]");
    expect(editable).toContain("Hello");
  });

  it("maps inline pictures between what is shown and what is sent", () => {
    const map = new Map([["blob:abc", "cid:img1"]]);
    expect(mapImageSources('<p><img src="blob:abc" alt="a"></p><p><img src="https://x/y.png"></p>', map)).toBe('<p><img src="cid:img1" alt="a"></p><p><img src="https://x/y.png"></p>');
    expect(mapImageSources("<p>none</p>", new Map())).toBe("<p>none</p>");
  });
});

describe("link field", () => {
  it("accepts what people type and refuses what a mail must not carry", () => {
    expect(normalizeLink("example.com")).toBe("https://example.com");
    expect(normalizeLink(" https://example.com/a?b=1 ")).toBe("https://example.com/a?b=1");
    expect(normalizeLink("ada@example.com")).toBe("mailto:ada@example.com");
    expect(normalizeLink("mailto:ada@example.com")).toBe("mailto:ada@example.com");
    expect(normalizeLink("tel:+4930123456")).toBe("tel:+4930123456");
    expect(normalizeLink("javascript:alert(1)")).toBeNull();
    expect(normalizeLink("data:text/html,x")).toBeNull();
    expect(normalizeLink("file:///etc/passwd")).toBeNull();
    expect(normalizeLink("two words")).toBeNull();
    expect(normalizeLink("hello")).toBeNull();
    expect(normalizeLink("")).toBeNull();
  });
});

describe("reply and forward, worked out on this device", () => {
  it("builds subjects like the Hub does", () => {
    expect(replySubject("Plans")).toBe("Re: Plans");
    expect(replySubject("RE[2]: AW: Re: Plans")).toBe("Re: Plans");
    expect(replySubject("")).toBe("Re:");
    expect(forwardSubject("Fwd: WG: Re: Plans")).toBe("Fwd: Re: Plans");
  });

  it("answers the sender; reply all adds the others but never yourself", () => {
    const own = (e: string) => e.toLowerCase() === "me@example.com";
    const msg = { from: { email: "ada@example.com", name: "Ada" }, to: [{ email: "me@example.com" }, { email: "bob@example.com" }], cc: [{ email: "cy@example.com" }, { email: "ADA@example.com" }], replyTo: [] };
    expect(replyRecipients(msg, false, own)).toEqual({ to: [{ email: "ada@example.com", name: "Ada" }], cc: [] });
    expect(replyRecipients(msg, true, own)).toEqual({ to: [{ email: "ada@example.com", name: "Ada" }, { email: "bob@example.com" }], cc: [{ email: "cy@example.com" }] });
  });

  it("uses Reply-To, and continues your own message with its recipients", () => {
    const own = (e: string) => e === "me@example.com";
    expect(replyRecipients({ from: { email: "list@example.com" }, to: [{ email: "me@example.com" }], cc: [], replyTo: [{ email: "ada@example.com" }] }, false, own).to).toEqual([{ email: "ada@example.com" }]);
    expect(replyRecipients({ from: { email: "me@example.com" }, to: [{ email: "bob@example.com" }], cc: [{ email: "cy@example.com" }], replyTo: [] }, false, own)).toEqual({ to: [{ email: "bob@example.com" }], cc: [] });
    // A note to self keeps its recipient.
    expect(replyRecipients({ from: { email: "me@example.com" }, to: [{ email: "me@example.com" }], cc: [], replyTo: [] }, true, own).to).toEqual([{ email: "me@example.com" }]);
  });

  it("answers from the address the mail was sent to, and carries the reply headers", () => {
    const hub = fakeHub();
    const personal = hub.addIdentity({ id: "idn_p", email: "me@example.com", isDefault: true });
    const work = hub.addIdentity({ id: "idn_w", email: "me@work.example", mailboxId: "mbx_2" });
    const msg = hub.addMessage({ id: "msg_1", to: [{ email: "me@work.example" }], references: ["a@x"], messageIdHeader: "<m1@example.com>" });
    expect(pickIdentity(msg, [personal, work])?.id).toBe("idn_w");
    const pre = localPrefill("reply", msg, [personal, work], []);
    expect(pre).toMatchObject({ identityId: "idn_w", subject: "Re: Plans", inReplyToMessageId: "msg_1", inReplyToHeader: "m1@example.com", referencesHeader: ["a@x", "m1@example.com"] });
    expect(pre.to).toEqual([{ email: "ada@example.com", name: "Ada" }]);
    const fwd = localPrefill("forward", { ...msg, attachments: [{ id: "a1", filename: "a.pdf", contentType: "application/pdf", size: 1, inline: false }] }, [personal, work], []);
    expect(fwd).toMatchObject({ to: [], subject: "Fwd: Plans", forwardOfMessageId: "msg_1", includeOriginalAttachments: true });
  });
});
