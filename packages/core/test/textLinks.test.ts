import { describe, expect, it } from "vitest";
import { textLinks } from "../src/util/textLinks";

const links = (s: string) => textLinks(s).flatMap((p) => (p.href ? [p.href] : []));

describe("links in plain text", () => {
  it("keeps brackets that belong to the address and drops the sentence's punctuation", () => {
    expect(links("See https://en.wikipedia.org/wiki/Foo_(bar).")).toEqual(["https://en.wikipedia.org/wiki/Foo_(bar)"]);
    expect(links("(https://example.com/paren) <https://example.com/angle> http://example.com/end.")).toEqual([
      "https://example.com/paren",
      "https://example.com/angle",
      "http://example.com/end",
    ]);
    expect(links("https://example.com/ümlaut?q=a&b=2;\n中文 https://example.com/x。好")).toEqual(["https://example.com/ümlaut?q=a&b=2", "https://example.com/x"]);
  });
  it("links www. and e-mail addresses", () => {
    expect(links("www.example.com, or bob@example.com.")).toEqual(["https://www.example.com", "mailto:bob@example.com"]);
    expect(links("awww.no and @handle and a@b")).toEqual([]);
  });
  it("loses no text", () => {
    const s = "a www.example.com (b) bob@example.com. c";
    expect(textLinks(s).map((p) => p.text).join("")).toBe(s);
  });
});
