import { describe, expect, it } from "vitest";
import { COPY_LEND_MS, frameFocusStep, shouldLendForCopy } from "../src/features/mail/frameFocus";
import { frameDarkCss, frameDocument, MAIL_INLINE_CSS, keepBackgroundOnDark, keepTextColorOnDark, mailCssIsSafe, mailTraits, mediaVerdict, safeHref, safeImageSrc, scopeMailCss, tidyBlockedImages, wantsFrame } from "../src/features/mail/mailHtml";

describe("message HTML", () => {
  it("WB-01: a simple message in the frame takes the dark theme's colours, and only plain colour values reach its CSS", () => {
    const css = frameDarkCss({ ink: "#ececf0", muted: "#9c9ea8", line: "rgba(236, 236, 240, 0.14)", link: "color-mix(in oklab, #3b6cf6 70%, white)" });
    expect(css).toContain("color-scheme:dark");
    expect(css).toContain("body{color:#ececf0}");
    expect(css).toContain("a{color:color-mix(in oklab, #3b6cf6 70%, white)}");
    expect(frameDarkCss({ ink: "red}body{background:url(x)", muted: "", line: "", link: "" })).not.toContain("url(");
    expect(frameDocument("<p>hi</p>", "https://hub.example", css)).toContain("body{color:#ececf0}");
  });

  it("keeps the words of a table heading whole, in the page and in the frame", () => {
    for (const css of [MAIL_INLINE_CSS, frameDocument("", "https://hub.example")]) {
      expect(css).toContain(":where(th,thead td){overflow-wrap:break-word}");
      // A heading cell used for layout, or holding a long link, must still fit the pane.
      expect(css).toContain(":where(th,thead td) :where(table,div,p,a){overflow-wrap:anywhere}");
    }
  });

  it("R-16: blocked images become a quiet box, spacers disappear", () => {
    const out = tidyBlockedImages('<p>a</p><img alt="Logo" width="120" height="40"><img width="1" height="1"><img src="/img/1">');
    expect(out).toContain('<span class="mc-img-off" role="img" aria-label="Image not loaded: Logo" style="width:120px;height:40px">Logo</span>');
    expect(out).not.toContain('width="1"');
    expect(out).toContain('<img src="/img/1">');
  });

  it("fits a message's width rules to the reading pane", () => {
    expect(mediaVerdict("screen and (max-width: 600px)")).toEqual({ kind: "container", condition: "(max-width: 600px)" });
    expect(mediaVerdict("(prefers-color-scheme: dark)")).toEqual({ kind: "never" });
    expect(mediaVerdict("print")).toEqual({ kind: "keep" });
    const css = scopeMailCss("body{margin:0} @media (max-width:600px){.x{width:100%}} @import url(x); :host{color:red}");
    expect(css).toContain(".mc-body{margin:0}");
    expect(css).toContain("@container mcmail (max-width: 600px){.mc-body .x{width:100%}}");
    expect(css).not.toContain(":host");
  });

  it("lets nothing that loads from elsewhere or runs into the page", () => {
    expect(mailCssIsSafe(".a{background:url(/api/v1/attachments/att_1)}")).toBe(true);
    expect(mailCssIsSafe(".a{background:url(/api/v1/img/1)}")).toBe(false);
    expect(mailCssIsSafe(".a{background:url(https://tracker.example/x.gif)}")).toBe(false);
    expect(mailCssIsSafe("@import 'x.css';")).toBe(false);
    expect(mailCssIsSafe(".a{behavior:url(x.htc)}")).toBe(false);
    expect(safeHref("javascript:alert(1)")).toBe(false);
    expect(safeHref("mailto:a@b.c")).toBe(true);
    expect(safeImageSrc("//evil.example/x.png", "https://hub")).toBe(false);
    expect(safeImageSrc("https://hub/api/v1/proxy/image?url=x&sig=y", "https://hub")).toBe(true);
    expect(safeImageSrc("https://hub/api/v1/x", "https://hub")).toBe(false);
    expect(safeImageSrc("data:image/svg+xml;base64,AAAA", "https://hub")).toBe(false);
  });

  it("keeps the sandboxed frame without scripts and with its own policy", () => {
    const doc = frameDocument("<p>x</p>", "https://hub");
    expect(doc).toContain("default-src 'none'");
    expect(doc).not.toContain("script-src");
    expect(wantsFrame(mailTraits("<p>x</p>"), "never")).toBe(true);
  });

  it("W-030: dark grey text goes, readable colours stay, white backgrounds go", () => {
    expect(keepTextColorOnDark("#333")).toBe(false);
    expect(keepTextColorOnDark("#000000")).toBe(false);
    expect(keepTextColorOnDark("#ff6b6b")).toBe(true);
    expect(keepBackgroundOnDark("#ffffff")).toBe(false);
    expect(keepBackgroundOnDark("#1d3557")).toBe(true);
  });
});

describe("W-010: the keyboard after a click in a sandboxed message", () => {
  it("takes the keyboard back from a mail frame unless it was lent for copying", () => {
    expect(frameFocusStep({ activeIsMailFrame: true, now: 1000, lentUntil: 0 })).toBe("return");
    expect(frameFocusStep({ activeIsMailFrame: true, now: 1000, lentUntil: 1000 + COPY_LEND_MS })).toBe("wait");
    expect(frameFocusStep({ activeIsMailFrame: false, now: 1000, lentUntil: 0 })).toBe("none");
  });

  it("lends it for ⌘C only when the app itself has no selection and nobody is typing", () => {
    const base = { key: "c", mod: true, shift: false, alt: false, frameInUse: true, appHasSelection: false, typing: false };
    expect(shouldLendForCopy(base)).toBe(true);
    expect(shouldLendForCopy({ ...base, appHasSelection: true })).toBe(false);
    expect(shouldLendForCopy({ ...base, typing: true })).toBe(false);
    expect(shouldLendForCopy({ ...base, key: "v" })).toBe(false);
    expect(shouldLendForCopy({ ...base, frameInUse: false })).toBe(false);
  });
});
