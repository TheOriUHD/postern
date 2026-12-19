import { describe, expect, it } from "vitest";
import vectors from "../../protocol/testdata/template-placeholders.json";
import { fillTemplate, hasPlaceholders, placeholderFor, splitPersonName } from "../src/util/templateFill";

interface Case {
  in: string;
  to: { name: string; email: string } | null;
  identity?: { name: string; email: string };
  lang: "en" | "de";
  html: boolean;
  out: string;
}

describe("template placeholders (shared vectors)", () => {
  const now = new Date(vectors.now);
  for (const [i, c] of (vectors.cases as Case[]).entries()) {
    it(`case ${i + 1}: ${c.in}`, () => {
      expect(fillTemplate(c.in, { to: c.to, identity: c.identity ?? null, lang: c.lang, html: c.html, now }).text).toBe(c.out);
    });
  }
});

describe("template placeholders", () => {
  it("reports where {cursor} was and can leave a marker", () => {
    const r = fillTemplate("Hi {first name}, {cursor}!", { to: { name: "Bo Lee", email: "bo@example.com" } });
    expect(r).toEqual({ text: "Hi Bo, !", cursor: 7 });
    expect(fillTemplate("<p>{cursor}</p>", { html: true, cursorMarker: "<span id=c></span>" }).text).toBe("<p><span id=c></span></p>");
    expect(fillTemplate("no caret").cursor).toBeNull();
  });

  it("knows the placeholder names in both languages", () => {
    expect(placeholderFor("Vorname")).toBe("firstName");
    expect(placeholderFor("my_first-name")).toBe("myFirstName");
    expect(placeholderFor("whatever")).toBeNull();
    expect(hasPlaceholders("Hallo {Vorname}")).toBe(true);
    expect(hasPlaceholders("Hallo {unknown}")).toBe(false);
  });

  it("splits names", () => {
    expect(splitPersonName("Schmidt, Anna")).toEqual({ first: "Anna", last: "Schmidt", name: "Anna Schmidt" });
    expect(splitPersonName("", "maria.lopez@example.com")).toEqual({ first: "Maria", last: "Lopez", name: "Maria Lopez" });
    expect(splitPersonName("", "maria.lopez@example.com", false)).toEqual({});
  });
});
