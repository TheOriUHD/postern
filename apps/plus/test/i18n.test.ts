import { describe, expect, it } from "vitest";
import { catalog, initialLang, plural, setLang, t } from "../src/lib/i18n";
import { money } from "../src/lib/format";
import { dynamicCalls, extractStrings } from "./extract";

const SRC = new URL("../src", import.meta.url).pathname;

describe("German catalog", () => {
  const used = extractStrings(SRC);
  const de = catalog("de");

  it("finds the strings", () => {
    expect(used.size).toBeGreaterThan(300);
    expect(dynamicCalls(SRC)).toEqual([]);
  });

  it("has an entry for every t() and plural() string in src", () => {
    const missing = [...used.keys()].filter((k) => !de[k]);
    expect(missing).toEqual([]);
  });

  it("keeps every placeholder", () => {
    const bad = [...used.keys()].filter((k) => {
      const vars = (s: string) => (s.match(/\{\w+\}/g) ?? []).sort().join();
      return de[k] !== undefined && vars(k) !== vars(de[k]!);
    });
    expect(bad).toEqual([]);
  });

  it("has no leftovers that src no longer uses", () => {
    expect(Object.keys(de).filter((k) => !used.has(k))).toEqual([]);
  });

  it("uses du, never Sie", () => {
    expect(Object.values(de).filter((v) => /\b(Ihnen|Ihrem|Ihren|Ihrer)\b|\b[a-zäöü]+en Sie\b/.test(v))).toEqual([]);
  });

  it("translates and formats in German", () => {
    setLang("de");
    expect(t("Sign in")).not.toBe("Sign in");
    expect(money(400)).toMatch(/4\s?€/);
    expect(plural(1, "{n} day left in your free trial.", "{n} days left in your free trial.")).toMatch(/1/);
    setLang("en");
    expect(money(400)).toMatch(/€4/);
  });

  it("picks the language from ?lang=, then the browser", () => {
    expect(initialLang("?lang=de")).toBe("de");
    expect(initialLang("?lang=fr")).toBe("en");
  });
});
