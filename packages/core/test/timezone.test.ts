import { afterEach, describe, expect, it } from "vitest";
import { setup, until } from "./helpers";

describe("the user's time zone", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });

  it("is reported to the Hub after the bootstrap, once", async () => {
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    const ctx = setup();
    cleanups.push(() => {
      ctx.client.stop();
      ctx.hub.dispose();
    });
    const saved: string[] = [];
    ctx.api.events.on("settingsSaved", ({ request }) => {
      if (request.account?.timeZone !== undefined) saved.push(request.account.timeZone);
    });
    await ctx.client.start();
    await until(() => ctx.client.store.getSingleton("settings").timeZone === zone);
    expect(saved).toEqual([zone]);
  });
});
