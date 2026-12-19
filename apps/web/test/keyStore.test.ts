import "fake-indexeddb/auto";
import { describe, expect, it } from "vitest";
import { forgetAccountKeys, recallAccountKey, rememberAccountKey } from "../src/features/auth/keyStore";

describe("the account key this browser remembers", () => {
  it("comes back for the same user only, and is gone after sign-out", async () => {
    const k = crypto.getRandomValues(new Uint8Array(32));
    await rememberAccountKey("usr_a", k);
    expect(await recallAccountKey("usr_a")).toEqual(k);
    expect(await recallAccountKey("usr_b")).toBeNull();
    // A new key replaces the old one.
    const k2 = crypto.getRandomValues(new Uint8Array(32));
    await rememberAccountKey("usr_a", k2);
    expect(await recallAccountKey("usr_a")).toEqual(k2);
    await forgetAccountKeys();
    expect(await recallAccountKey("usr_a")).toBeNull();
  });

  it("stores the key sealed, under a key that can't be exported", async () => {
    const k = crypto.getRandomValues(new Uint8Array(32));
    await rememberAccountKey("usr_c", k);
    const rec = await new Promise<{ wrap: CryptoKey; sealed: ArrayBuffer }>((resolve) => {
      const req = indexedDB.open("postern-keys");
      req.onsuccess = () => {
        const g = req.result.transaction("account").objectStore("account").get("usr_c");
        g.onsuccess = () => resolve(g.result);
      };
    });
    expect(rec.wrap.extractable).toBe(false);
    await expect(crypto.subtle.exportKey("raw", rec.wrap)).rejects.toThrow();
    expect(new Uint8Array(rec.sealed)).not.toEqual(k);
    await forgetAccountKeys();
  });
});
