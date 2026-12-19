import { describe, expect, it } from "vitest";

import de from "@/locales/de";

import { formatCount, plural, setLanguage, t, tc } from "./i18nCore";

const slots = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();

describe("i18n", () => {
  it("returns English as is and fills placeholders", () => {
    setLanguage("en", de);
    expect(t("Moved {n} to {folder}", { n: 3, folder: "Archive" })).toBe("Moved 3 to Archive");
    expect(t("Not in the catalog")).toBe("Not in the catalog");
    expect(t("Keep {x}")).toBe("Keep {x}");
  });

  it("translates, with context and fallback", () => {
    setLanguage("de", { Archive: "Archiv", "verb\u0004Archive": "Archivieren" });
    expect(t("Archive")).toBe("Archiv");
    expect(tc("verb", "Archive")).toBe("Archivieren");
    expect(tc("noun", "Archive")).toBe("Archiv");
    expect(tc("verb", "Missing")).toBe("Missing");
  });

  it("picks plural forms and formats counts per language", () => {
    setLanguage("en", {});
    expect(plural(1, "{n} message", "{n} messages")).toBe("1 message");
    expect(plural(0, "{n} message", "{n} messages")).toBe("0 messages");
    expect(formatCount(26012)).toBe("26,012");
    setLanguage("de", { "{n} message": "{n} Nachricht", "{n} messages": "{n} Nachrichten" });
    expect(plural(1, "{n} message", "{n} messages")).toBe("1 Nachricht");
    expect(plural(2, "{n} message", "{n} messages")).toBe("2 Nachrichten");
    expect(formatCount(26012)).toBe("26.012");
  });

  it("keeps every placeholder in the German catalog", () => {
    const bad = Object.entries(de).filter(([k, v]) => slots(k.split("\u0004").pop()!).join() !== slots(v).join());
    expect(bad.map(([k]) => k)).toEqual([]);
  });

  it("uses informal address and has no empty text", () => {
    const formal = /\b(Ihr|Ihre|Ihren|Ihrem|Ihrer|Ihres|Ihnen)\b/;
    expect(Object.entries(de).filter(([, v]) => formal.test(v)).map(([k]) => k)).toEqual([]);
    expect(Object.entries(de).filter(([, v]) => v.trim() === "").map(([k]) => k)).toEqual([]);
  });
});
