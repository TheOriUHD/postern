import { describe, expect, it } from "vitest";
import { ApiClient } from "../src/api";
import { FakeHub } from "../src/fake";

describe("the signature library (FakeHub, as the Hub does it)", () => {
  it("shares one entry between addresses, edits it everywhere and unassigns on delete", async () => {
    const hub = new FakeHub();
    const api = new ApiClient({ client: "web", transport: hub.transport });
    try {
      const sg = await api.signatures.create({ name: "Company", html: "<p>ACME</p>" });
      expect(sg.id).toMatch(/^sig_/);
      const ids = (await api.identities.list()).identities.map((i) => i.id);
      for (const id of ids) await api.identities.update(id, { signatureNewId: sg.id, signatureReplyId: sg.id });
      await api.signatures.update(sg.id, { html: "<p>ACME GmbH</p>" });
      const after = (await api.identities.list()).identities;
      expect(after.every((i) => i.signatureHtml === "<p>ACME GmbH</p>" && i.signatureReplyHtml === "<p>ACME GmbH</p>")).toBe(true);
      await api.signatures.remove(sg.id);
      const gone = (await api.identities.list()).identities;
      expect(gone.every((i) => i.signatureNewId === "" && i.signatureHtml === "" && !i.signatures?.some((s) => s.id === sg.id))).toBe(true);
    } finally {
      hub.dispose();
    }
  });

  it("an older client's list edits the entry and only unassigns what it leaves out", async () => {
    const hub = new FakeHub();
    const api = new ApiClient({ client: "web", transport: hub.transport });
    try {
      const [first] = (await api.identities.list()).identities;
      const before = (await api.signatures.list()).signatures.length;
      const next = await api.identities.update(first!.id, { signatures: [{ id: "sig_full", name: "Full", html: "<p>Changed</p>" }], signatureNewId: "sig_full", signatureReplyId: "" });
      expect(next.signatureHtml).toBe("<p>Changed</p>");
      const library = (await api.signatures.list()).signatures;
      expect(library).toHaveLength(before);
      expect(library.find((s) => s.id === "sig_full")?.html).toBe("<p>Changed</p>");
    } finally {
      hub.dispose();
    }
  });
});
