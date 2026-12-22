import { describe, expect, it, vi } from "vitest";
import { certificateFor } from "../src/features/compose/certificates";
import { AUTOSAVE_MS, ComposeSession } from "../src/features/compose/session";
import { fakeHub } from "./compose-helpers";

describe("signing in the composer", () => {
  it("sends `sign` only once the person chose, and keeps it across save and reopen", async () => {
    vi.useFakeTimers();
    const hub = fakeHub();
    hub.addIdentity({ id: "idn_1", email: "me@example.com", isDefault: true });
    const s = new ComposeSession({ mc: hub.mc, local: hub.local }, { key: "a" });
    s.setBody("<p>Hi</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(hub.calls.create[0]!.sign).toBeUndefined();
    s.setSign(false);
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(hub.server.get(s.id)?.sign).toBe(false);
    const again = new ComposeSession({ mc: hub.mc, local: hub.local }, { key: "b", initial: { sign: false } });
    expect(again.view.fields.sign).toBe(false);
    vi.useRealTimers();
  });

  it("finds the sender's certificate whatever the letter case", () => {
    const cert = { id: "smime_1", emails: ["Me@Example.com"], name: "Me", issuer: "CA", notBefore: "", notAfter: "", expired: false, signByDefault: true, fingerprint: "" };
    expect(certificateFor([cert], "me@example.com")).toBe(cert);
    expect(certificateFor([cert], "other@example.com")).toBeUndefined();
  });
});
