import { describe, expect, it } from "vitest";
import { forgotAttachment } from "../src/features/compose/checks";
import { pasteTakesFiles } from "../src/features/compose/paste";

describe("forgot-an-attachment check", () => {
  const body = "<p>The report is attached.</p>";

  it("asks when the text promises a file and none is there", () => {
    expect(forgotAttachment(body, [], false, [])).toBe(true);
  });

  it("does not count pictures in the text as the file", () => {
    expect(forgotAttachment(body, [{ contentId: "img1@postern" }], false, [])).toBe(true);
    expect(forgotAttachment(body, [], false, [{ inline: true }])).toBe(true);
  });

  it("is satisfied by a real file, an upload or the original attachments", () => {
    expect(forgotAttachment(body, [{ contentId: null }], false, [])).toBe(false);
    expect(forgotAttachment(body, [], false, [{ inline: false }])).toBe(false);
    expect(forgotAttachment(body, [], true, [])).toBe(false);
    expect(forgotAttachment("<p>Thanks</p>", [], false, [])).toBe(false);
  });
});

describe("paste with files", () => {
  const png = [{ type: "image/png" }];

  it("keeps the content Office apps put next to their preview picture", () => {
    // Excel / Numbers: a table and a picture of it
    expect(pasteTakesFiles(png, "<table><tr><td>1</td><td>2</td></tr></table>", "1\t2")).toBe(false);
    // Word / OneNote: formatted text and a picture of it
    expect(pasteTakesFiles(png, "<p class=MsoNormal><b>Hello</b> world</p>", "Hello world")).toBe(false);
    // Plain text rows only
    expect(pasteTakesFiles(png, "", "a\tb\nc\td")).toBe(false);
  });

  it("takes pictures that have no content of their own", () => {
    expect(pasteTakesFiles(png, "", "")).toBe(true);
    expect(pasteTakesFiles(png, '<img src="https://example.com/a.png">', "")).toBe(true);
    expect(pasteTakesFiles(png, "", "screenshot.png")).toBe(true);
  });

  it("takes other files and ignores pastes without files", () => {
    expect(pasteTakesFiles([{ type: "application/pdf" }], "<p>x</p>", "x")).toBe(true);
    expect(pasteTakesFiles([], "<p>x</p>", "x")).toBe(false);
  });
});
