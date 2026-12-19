import type { Subscription } from "@postern/protocol";
import { describe, expect, it } from "vitest";
import { SETTINGS_SECTIONS } from "../src/features/settings/sections";
import { planBulk, subscriptionName, unsubscribeOutcome, visibleSubscriptions } from "../src/features/settings/subscriptionModel";

function sub(id: string, patch: Partial<Subscription> = {}): Subscription {
  return { id, name: "", email: `${id}@lists.example`, mailboxIds: ["mbx_1"], recentCount: 1, lastDate: "2026-12-01T08:00:00Z", inboxThreadIds: [], blocked: false, ...patch };
}

const news = sub("news", { name: "Shop News", listId: "weekly.shop.example", threadId: "thr_n", unsubscribe: "oneclick", inboxThreadIds: ["thr_n", "thr_n2"] });
const deals = sub("deals", { threadId: "thr_d", unsubscribe: "mailto", inboxThreadIds: ["thr_d"], unsubscribedAt: "2026-12-02T08:00:00Z" });
const noLink = sub("nolink", { name: "Old Blog", blocked: true, inboxThreadIds: ["thr_n"] });

describe("Settings → Subscriptions", () => {
  it("is a Mail settings section", () => {
    expect(SETTINGS_SECTIONS.find((s) => s.id === "subscriptions")?.group).toBe("Mail");
  });

  it("names a list, falling back to its address", () => {
    expect(subscriptionName(news)).toBe("Shop News");
    expect(subscriptionName(deals)).toBe("deals@lists.example");
  });

  it("searches name, address and List-Id, and filters by unsubscribed", () => {
    const all = [news, deals, noLink];
    expect(visibleSubscriptions(all, "weekly.shop", "all").map((s) => s.id)).toEqual(["news"]);
    expect(visibleSubscriptions(all, "BLOG", "all").map((s) => s.id)).toEqual(["nolink"]);
    expect(visibleSubscriptions(all, "", "unsubscribed").map((s) => s.id)).toEqual(["deals"]);
    expect(visibleSubscriptions(all, "", "active").map((s) => s.id)).toEqual(["news", "nolink"]);
  });

  it("plans bulk actions: only lists that can be unsubscribed, each conversation once, blocked senders skipped", () => {
    const all = [news, deals, noLink];
    expect(planBulk(all, "unsubscribe").unsubscribe.map((s) => s.id)).toEqual(["news", "deals"]);
    expect(planBulk(all, "unsubscribe").archive).toEqual([]);
    expect(planBulk(all, "unsubscribeArchive").archive).toEqual(["thr_n", "thr_n2", "thr_d"]);
    expect(planBulk(all, "archive").unsubscribe).toEqual([]);
    expect(planBulk(all, "block").block).toEqual(["news@lists.example", "deals@lists.example"]);
  });

  it("says honestly what an unsubscribe did", () => {
    expect(unsubscribeOutcome({ method: "oneclick" }).text).toBe("Unsubscribed. You shouldn't get more mail from this list.");
    expect(unsubscribeOutcome({ method: "mailto_sent", to: "leave@x.example" }).text).toBe("Unsubscribe email sent to leave@x.example. You shouldn't get more mail from this list.");
    const page = unsubscribeOutcome({ method: "url", url: "https://x.example/u" });
    expect(page.openUrl).toBe("https://x.example/u");
    expect(page.text).toContain("Finish there");
  });
});
