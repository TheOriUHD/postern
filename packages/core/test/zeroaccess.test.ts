import { describe, expect, it } from "vitest";
import { b64, deriveKeys, formatRecoveryKey, kcv, newDeviceKey, open, openSealed, parseRecoveryKey, PURPOSE_PAIRING, PURPOSE_PUSH, recoveryAuth, seal, sealTo, unb64 } from "../src/zeroaccess";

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

describe("device sealing matches the Go side", () => {
  it("opens a box Go sealed, and round-trips its own", async () => {
    // P-256 private scalar 01 02 … 20 (hub/internal/zakeys, ecdh.P256().NewPrivateKey).
    const d = Uint8Array.from({ length: 32 }, (_, i) => i + 1);
    const pub = unb64("BFFcPW6545a5BNP+yn9U/c0MwemXvzddylFa0KbDtANfRTa+OlDzGPv5pUdZAqIhUCvvDVfgjFOyzApW8X2fk1Q=");
    const url = (b: Uint8Array) => b64(b).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
    const privateKey = await crypto.subtle.importKey("jwk", { kty: "EC", crv: "P-256", d: url(d), x: url(pub.slice(1, 33)), y: url(pub.slice(33)) }, { name: "ECDH", namedCurve: "P-256" }, false, ["deriveBits"]);
    const device = { privateKey, publicKey: pub };
    const box = unb64("AQRRa2Tn/gp+MDQNsGDn19Di/5BzCwh6eeF8tO+IQCtqM5cgxwisCVXHFAHee0cSPTRHUIxdJ4ZJOm2BxGRqht2tPstVZhmWrme629SlweV5hp7Xgd/5OmmppAhTNvJSEhuYPx7wEqLabOp3P2M1nlC3THeg0A1HCSUWxbyJ");
    expect(new TextDecoder().decode(await openSealed(device, box, PURPOSE_PAIRING))).toBe("account-key-0123456789abcdefghij");
    await expect(openSealed(device, box, PURPOSE_PUSH)).rejects.toThrow();

    const mine = await newDeviceKey();
    const again = await sealTo(mine.publicKey, new TextEncoder().encode("hi"), PURPOSE_PUSH);
    expect(again.length).toBe(1 + 65 + 12 + 2 + 16);
    expect(new TextDecoder().decode(await openSealed(mine, again, PURPOSE_PUSH))).toBe("hi");
  });
});
