// @vitest-environment node
import { createCipheriv, hkdfSync } from "node:crypto";
import { aadAccountKey, aadAccountKeyRecovery, aadDataKey, b64, kcv, open, parseRecoveryKey, recoveryAuth, unb64, newDeviceKey, openSealed } from "@postern/core";
import { describe, expect, it } from "vitest";
import { accountKey, accountKeyFromRecovery, dataKey, decryptExport, exportFileName, exportKey, PURPOSE_HOSTED_UNLOCK, rewrap, setupEncryption, unlockBox } from "../src/lib/crypto";
import type { Encryption } from "../src/lib/types";

// Fast Argon2 for tests; the format is the same as the default.
const kdf = { kdf: "argon2id" as const, salt: b64(new Uint8Array(16).fill(7)), t: 1, m: 256, p: 1 };

describe("encryption setup", () => {
  it("wraps K, the recovery key and the data key so each opens again", async () => {
    const r = await setupEncryption("correct horse battery", "usr_1", kdf);
    const enc: Encryption = { set: true, locked: true, hubUserId: "usr_1", kdf, wrappedK: r.body.wrappedK, wrappedKRecovery: r.body.wrappedKRecovery, wrappedDek: r.body.wrappedDek };
    const { k, authKey } = await accountKey(enc, "correct horse battery");
    expect(authKey).toBe(r.body.authKey);
    const dek = await dataKey(enc, k);
    expect(b64(dek)).toBe(b64(r.dek));
    expect(r.body.kcv).toBe(b64(await kcv(dek)));
    // The recovery key, as the person types it back in.
    const rec = parseRecoveryKey(r.recoveryKey.toLowerCase());
    expect(r.body.recoveryAuth).toBe(await recoveryAuth(rec));
    const k2 = await accountKeyFromRecovery(rec, "usr_1", r.body.wrappedKRecovery);
    expect(b64(k2)).toBe(b64(k));
    // Bound to this user: another user id doesn't open it.
    await expect(open(k, unb64(r.body.wrappedDek), aadDataKey("usr_2"))).rejects.toThrow();
    expect(aadAccountKey("u") + aadAccountKeyRecovery("u")).toContain("account-key-recovery:u");
  });

  it("rejects a wrong encryption password", async () => {
    const r = await setupEncryption("right password!", "usr_1", kdf);
    const enc: Encryption = { set: true, locked: false, hubUserId: "usr_1", kdf, wrappedK: r.body.wrappedK, wrappedDek: r.body.wrappedDek };
    await expect(accountKey(enc, "wrong password!")).rejects.toThrow();
  });

  it("re-wraps K for a new password", async () => {
    const r = await setupEncryption("old password 1", "usr_1", kdf);
    const enc: Encryption = { set: true, locked: false, hubUserId: "usr_1", kdf, wrappedK: r.body.wrappedK, wrappedDek: r.body.wrappedDek };
    const { k } = await accountKey(enc, "old password 1");
    const next = await rewrap(k, "usr_1", "new password 2", { ...kdf, salt: b64(new Uint8Array(16).fill(9)) });
    const k2 = await accountKey({ ...enc, kdf: next.kdf, wrappedK: next.wrappedK }, "new password 2");
    expect(b64(k2.k)).toBe(b64(k));
    expect(k2.authKey).toBe(next.authKey);
  });

  it("seals the data key so only the Hub's key opens it", async () => {
    const hub = await newDeviceKey();
    const dek = new Uint8Array(32).fill(3);
    const box = await unlockBox(b64(hub.publicKey), dek);
    expect(b64(await openSealed(hub, unb64(box), PURPOSE_HOSTED_UNLOCK))).toBe(b64(dek));
  });
});

describe("export decryption", () => {
  it("matches an export sealed independently with node:crypto (Go's format)", async () => {
    const dek = Uint8Array.from({ length: 32 }, (_, i) => i);
    const hubUserId = "usr_abc";
    // HKDF-SHA256(dek, salt empty, info "postern-export-v1") → AES-256-GCM, version byte 1 | nonce | ct | tag.
    const key = new Uint8Array(hkdfSync("sha256", dek, new Uint8Array(0), "postern-export-v1", 32));
    expect(b64(await exportKey(dek))).toBe(b64(key));
    const nonce = Uint8Array.from({ length: 12 }, (_, i) => 100 + i);
    const plain = JSON.stringify({ account: { email: "a@example.com" }, rules: [] });
    const c = createCipheriv("aes-256-gcm", key, nonce);
    c.setAAD(Buffer.from(`export:${hubUserId}`));
    const ct = Buffer.concat([c.update(plain, "utf8"), c.final(), c.getAuthTag()]);
    const sealed = new Uint8Array(1 + 12 + ct.length);
    sealed[0] = 1;
    sealed.set(nonce, 1);
    sealed.set(ct, 13);
    expect(await decryptExport(dek, hubUserId, sealed)).toBe(plain);
    await expect(decryptExport(dek, "usr_other", sealed)).rejects.toThrow();
  });

  it("names the file after the local date", () => {
    expect(exportFileName(new Date(2026, 11, 9))).toBe("postern-export-2026-12-09.json");
  });
});
