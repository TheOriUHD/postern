import { describe, expect, it } from "vitest";
import { setup } from "./helpers";

describe("signing certificates in the demo hub", () => {
  it("adds, replaces, changes and removes a certificate", async () => {
    const { api } = setup();
    const data = btoa("signer@example.com");
    await expect(api.smime.add({ data, password: "" })).rejects.toMatchObject({ status: 400, message: "That password doesn't open this certificate file." });
    const { certificate } = await api.smime.add({ data, password: "demo" });
    expect(certificate).toMatchObject({ emails: ["signer@example.com"], signByDefault: true, expired: false });
    await api.smime.add({ data, password: "demo" });
    const list = (await api.smime.list()).certificates;
    expect(list).toHaveLength(1);
    expect((await api.smime.update(list[0]!.id, { signByDefault: false })).certificate.signByDefault).toBe(false);
    await api.smime.remove(list[0]!.id);
    expect((await api.smime.list()).certificates).toEqual([]);
  });
});
