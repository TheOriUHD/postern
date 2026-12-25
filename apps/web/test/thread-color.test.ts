import { afterEach, describe, expect, it } from "vitest";
import { activitySummary, actionsFromDraft, draftFromRule } from "../src/features/settings/ruleModel";
import { errorText, serverSentence, setHubTranslates } from "../src/lib/errors";
import { loadCatalog, setLocale } from "../src/lib/i18n";

afterEach(() => setLocale("en"));

describe("conversation color in rules", () => {
  it("keeps the color action through the editor, red (0) included", () => {
    const d = draftFromRule({ id: "r", name: "n", enabled: true, query: "x", mailboxIds: [], actions: { color: 0 }, steps: [], stopProcessing: false, sortOrder: 0 } as never);
    expect(d.then.map((i) => i.a)).toEqual([{ type: "color", color: 0 }]);
    expect(actionsFromDraft(d)).toEqual({ color: 0 });
  });

  it("says the Hub's log line in the app's language", async () => {
    await loadCatalog("de");
    setLocale("de");
    expect(activitySummary("Color red")).toBe("Einfärben: Rot");
  });
});

describe("Hub errors in German", () => {
  it("don't show the Hub's English words", async () => {
    await loadCatalog("de");
    expect(serverSentence("The mailbox is busy")).toBe("The mailbox is busy.");
    setLocale("de");
    expect(serverSentence("The mailbox is busy")).toBeNull();
    expect(errorText("The mailbox is busy")).toBe("Etwas ist schiefgelaufen. Versuche es erneut.");
    // A Hub that translates is shown as it is.
    setHubTranslates(true);
    expect(errorText("Das Postfach ist beschäftigt")).toBe("Das Postfach ist beschäftigt.");
    setHubTranslates(false);
  });
});
