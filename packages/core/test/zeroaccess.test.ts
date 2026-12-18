import { describe, expect, it } from "vitest";
import { b64, deriveKeys, formatRecoveryKey, kcv, open, parseRecoveryKey, recoveryAuth, seal, unb64 } from "../src/zeroaccess";

// Vectors from hub/internal/zakeys (Go): both sides must agree byte for byte, or a device
// can't open what another one (or the Hub) wrapped.
const salt = b64(Uint8Array.from({ length: 16 }, (_, i) => i));
const rk = Uint8Array.from({ length: 32 }, (_, i) => (i * 7) & 255);
const key = new Uint8Array(32).fill(0x11);

describe("zero-access keys match the Go side", () => {
  it("derives the same auth and password keys", async () => {
    const k = await deriveKeys("correct horse battery", { kdf: "argon2id", salt, t: 2, m: 32768, p: 1 });
    expect(k.authKey).toBe("zRtkup4eV3V4++WfalELwdaKoC4tJ2qsoxWa+tu3PTI=");
    expect(b64(k.pwKey)).toBe("4GwUaq9eLxgx8EWWW3Ff1dlRsNejIXbwzpCulBkE3+4=");
  });
  it("derives the same recovery proof and check value", async () => {
    expect(await recoveryAuth(rk)).toBe("WCK0j04OrPXfjfFMX8TE1dL6rbeY7UxkMtnfiAhzi6Y=");
    expect(b64(await kcv(key))).toBe("5IM9P5hy9Q0PeMXrJqgfb4O1q0PTbIBQbnYmGoojH7w=");
  });
  it("formats and parses recovery keys the same way", () => {
    const s = formatRecoveryKey(rk);
    expect(s).toBe("AADQ-4FI4-EMVD-COB7-IZGV-IW3C-NFYH-O7UF-RSJZ-VINI-V63L-3RGL-2LMQ");
    expect(b64(parseRecoveryKey(s.toLowerCase().replace(/-/g, " ")))).toBe(b64(rk));
    expect(() => parseRecoveryKey("AADQ-4FI4")).toThrow();
  });
  it("opens what Go sealed, and Go's format round-trips", async () => {
    const pt = await open(key, unb64("AQeB28XLJ24pJd/k6gzcF9p2dUBUu71+wGA4bxw132yHFg=="), "dek:usr_1");
    expect(new TextDecoder().decode(pt)).toBe("hello");
    await expect(open(key, unb64("AQeB28XLJ24pJd/k6gzcF9p2dUBUu71+wGA4bxw132yHFg=="), "dek:usr_2")).rejects.toThrow();
    const again = await seal(key, pt, "x");
    expect(again[0]).toBe(1);
    expect(new TextDecoder().decode(await open(key, again, "x"))).toBe("hello");
  });
});
