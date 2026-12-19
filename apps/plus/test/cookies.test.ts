// @vitest-environment jsdom
import { describe, expect, it } from "vitest";
import { clearHintCookie, hasHintCookie } from "../src/lib/cookies";

describe("hint cookie", () => {
  it("expires the cookie with and without the parent domain", () => {
    const writes: string[] = [];
    const doc = {
      get cookie() {
        return "";
      },
      set cookie(v: string) {
        writes.push(v);
      },
    };
    clearHintCookie(doc);
    expect(writes).toHaveLength(2);
    for (const w of writes) {
      expect(w).toMatch(/^postern_plus=;/);
      expect(w).toMatch(/Max-Age=0/);
      expect(w).toMatch(/Path=\//);
    }
    expect(writes.filter((w) => /Domain=\.posternmail\.app/.test(w))).toHaveLength(1);
  });

  it("clears a real host-only cookie", () => {
    document.cookie = "postern_plus=1; Path=/";
    expect(hasHintCookie()).toBe(true);
    clearHintCookie();
    expect(hasHintCookie()).toBe(false);
  });
});
