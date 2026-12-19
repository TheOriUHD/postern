import { describe, expect, it } from "vitest";
import { ATTACHMENT_WORDS, mentionsAttachment, stripQuotes, templateAtCaret, textMentionsAttachment } from "../src/util/compose";

describe("attachment mentions", () => {
  it("finds every listed word on its own", () => {
    for (const w of ATTACHMENT_WORDS) expect(textMentionsAttachment(`Hi, ${w} you'll find it.`), w).toBe(true);
  });

  it("matches whole words only, in any case", () => {
    expect(textMentionsAttachment("See the ATTACHED report")).toBe(true);
    expect(textMentionsAttachment("Die Datei ist angehängt.")).toBe(true);
    expect(textMentionsAttachment("Voir la pièce   jointe")).toBe(true);
    expect(textMentionsAttachment("Our reattachment policy")).toBe(false);
    expect(textMentionsAttachment("Unanhangbar")).toBe(false);
    expect(textMentionsAttachment("emotional attachmentsfoo")).toBe(false);
    expect(textMentionsAttachment("Thanks for lunch")).toBe(false);
  });

  it("ignores quoted text, nested quotes included", () => {
    expect(mentionsAttachment("<p>See the attached report</p>")).toBe(true);
    expect(mentionsAttachment("<p>Thanks!</p><blockquote>attached is the file</blockquote>")).toBe(false);
    expect(mentionsAttachment("<p>Ok</p><blockquote>a<blockquote>b</blockquote>attached</blockquote><p>done</p>")).toBe(false);
    expect(stripQuotes("x<blockquote>a<blockquote>b</blockquote>c</blockquote>y")).toBe("xy");
  });
});

describe("template shortcuts", () => {
  const tpls = [{ shortcut: "thx" }, { shortcut: "a" }, { shortcut: "grüße" }, { shortcut: null }];

  it("finds the shortcut typed after ; at the start of a word", () => {
    expect(templateAtCaret("Hello ;thx", tpls)).toBe(tpls[0]);
    expect(templateAtCaret(";THX", tpls)).toBe(tpls[0]);
    expect(templateAtCaret("x\n;a", tpls)).toBe(tpls[1]);
    expect(templateAtCaret("Viele ;grüße", tpls)).toBe(tpls[2]);
  });

  it("does not fire inside a word or for unknown shortcuts", () => {
    expect(templateAtCaret("foo;thx", tpls)).toBeUndefined();
    expect(templateAtCaret("Hello ;nope", tpls)).toBeUndefined();
    expect(templateAtCaret("Hello ;", tpls)).toBeUndefined();
  });
});
