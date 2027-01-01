import { afterEach, beforeAll, describe, expect, it } from "vitest";
import { scan } from "../scripts/i18n-scan.mjs";
import { de } from "../src/locales/de";
import { SHORTCUTS, formatKeys } from "../src/lib/shortcuts";
import { formatListDate, formatFutureDate } from "@postern/core";
import { N_, germanLocaleFor, getLocale, inSentence, languageChoice, loadCatalog, plural, resolveLanguage, setLanguage, setLocale, t } from "../src/lib/i18n";

const scanned = scan();

describe("German catalog", () => {
  it("has an entry for every text the app can show", () => {
    const missing = [...scanned.keys.keys()].filter((k) => !(k in de));
    expect(missing, `Missing German entries (add them to src/locales/de.ts):\n${missing.join("\n")}`).toEqual([]);
  });

  it("has no entry for a text that is gone", () => {
    const stale = Object.keys(de).filter((k) => !scanned.keys.has(k));
    expect(stale, `Entries without a matching text in the code:\n${stale.join("\n")}`).toEqual([]);
  });

  it("keeps every {placeholder} and every | of the English text", () => {
    const ph = (s: string) => (s.match(/\{\w+\}/g) ?? []).sort().join(",");
    // "Archive|folder" names the meaning of a word; the part after the bar is not in the translation.
    const bad = Object.entries(de).filter(([k, v]) => ph(k) !== ph(v) || k.replace(/\|(folder|recipient)$/, "").split("|").length !== v.split("|").length);
    expect(bad.map(([k]) => k)).toEqual([]);
  });

  it("is written in German, not copied (short words and names may be the same)", () => {
    const same = Object.entries(de).filter(([k, v]) => k === v && k.length > 25 && /\s/.test(k));
    expect(same.map(([k]) => k)).toEqual([]);
  });

  it("never uses the formal “Sie”", () => {
    const formal = Object.values(de).filter((v) => /\b(Möchten|Können|Haben|Wollen|Sind|Müssen|Bitte|Geben|Wählen|Melden) Sie\b|\bIhr(e|en|em)? (Konto|Passwort|Postfach|Mails?|Hub)\b/.test(v));
    expect(formal).toEqual([]);
  });
});

describe("unwrapped text", () => {
  it("finds no user-visible text outside t()", () => {
    const lines = scanned.unwrapped.map((u) => `${u.where}  ${u.why}  ${JSON.stringify(u.text)}`);
    expect(lines, "Wrap these with t(\"…\") (or N_(\"…\") in a table that is translated later):\n" + lines.join("\n")).toEqual([]);
  });

  it("flags a bare JSX text and a bare aria-label (self-check)", async () => {
    const ts = (await import("typescript")).default;
    const src = `const a = <button aria-label="Close the window">Save changes</button>;`;
    const sf = ts.createSourceFile("x.tsx", src, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
    let text = 0;
    let attr = 0;
    const visit = (n: import("typescript").Node) => {
      if (ts.isJsxText(n) && /\p{L}{2,}/u.test(n.getText(sf))) text++;
      if (ts.isJsxAttribute(n) && n.name.getText(sf) === "aria-label") attr++;
      ts.forEachChild(n, visit);
    };
    visit(sf);
    expect([text, attr]).toEqual([1, 1]);
  });
});

describe("language switching", () => {
  beforeAll(async () => {
    await loadCatalog("de");
  });
  afterEach(() => setLocale("en"));

  it("resolves the setting", () => {
    expect(resolveLanguage("system", "de-AT")).toBe("de");
    expect(resolveLanguage("system", "fr-FR")).toBe("en");
    expect(resolveLanguage("de-CH", "en-US")).toBe("de");
    expect(resolveLanguage("en", "de-DE")).toBe("en");
    expect(resolveLanguage(undefined, "de")).toBe("de");
    expect(languageChoice("de-AT")).toBe("de");
    expect(languageChoice("fr")).toBe("en");
    expect(languageChoice("system")).toBe("system");
  });

  it("translates, interpolates and falls back to English", () => {
    setLocale("de");
    expect(t("Archive")).toBe("Archivieren");
    expect(t("Archive|folder")).toBe("Archiv");
    setLocale("en");
    expect(t("Archive|folder")).toBe("Archive");
    setLocale("de");
    expect(t("{n} unread", { n: 3 })).toBe("3 ungelesen");
    expect(t("A text nobody translated")).toBe("A text nobody translated");
    expect(N_("Archive")).toBe("Archive");
    setLocale("en");
    expect(t("Archive")).toBe("Archive");
  });

  it("uses German plural forms and number formats", () => {
    setLocale("de");
    expect(plural(1, "{n} message", "{n} messages")).toBe("1 Nachricht");
    expect(plural(26012, "{n} message", "{n} messages")).toBe("26.012 Nachrichten");
    setLocale("en");
    expect(plural(26012, "{n} message", "{n} messages")).toBe("26,012 messages");
  });

  it("formats dates in German only in the German interface", async () => {
    await setLanguage("de");
    expect(getLocale()).toMatch(/^de-/);
    const now = new Date(2026, 5, 10, 12, 0);
    expect(formatListDate(new Date(2026, 5, 9, 8, 0), { locale: getLocale(), now })).toBe("Gestern");
    expect(formatListDate(new Date(2026, 5, 7, 8, 0), { locale: getLocale(), now })).toMatch(/^So\.?$/);
    expect(formatFutureDate(new Date(2026, 5, 11, 8, 0), { locale: getLocale(), now, timeFormat: "24h" })).toBe("Morgen, 08:00");
    expect(inSentence("Gestern")).toBe("gestern");
    expect(inSentence("14:32")).toBe("um 14:32");
    expect(inSentence("Mo.")).toBe("am Mo.");
    await setLanguage("en");
    expect(getLocale()).toMatch(/^en-/);
    expect(formatListDate(new Date(2026, 5, 9, 8, 0), { locale: getLocale(), now })).toBe("Yesterday");
  });

  it("keeps Austrian and Swiss habits", () => {
    expect(germanLocaleFor("de-AT")).toBe("de-AT");
    expect(germanLocaleFor("de-CH")).toBe("de-CH");
    expect(germanLocaleFor("de")).toBe("de-DE");
    expect(germanLocaleFor("en-US")).toBe("de-DE");
  });

  it("translates key names on the keyboard", () => {
    setLocale("de");
    expect(formatKeys("mod+enter")[0]!.at(-1)).toBe("↵");
    expect(SHORTCUTS.length).toBeGreaterThan(10);
  });
});
