import { describe, expect, it } from "vitest";
import { spectrumNames } from "../src/features/mail/ThreadList";

const mb = (id: string, email: string, providerLabel = "Gmail") => ({ id, email, providerLabel });

describe("spectrumNames", () => {
  it("uses the domain when it is unique", () => {
    const n = spectrumNames([mb("a", "me@gmail.com"), mb("b", "alex@example.org", "Outlook")]);
    expect([n.get("a"), n.get("b")]).toEqual(["gmail.com", "example.org"]);
  });
  it("uses the part before the @ when domains repeat", () => {
    const n = spectrumNames([mb("a", "sam@gmail.com"), mb("b", "samgames@gmail.com"), mb("c", "alex@example.org", "Outlook")]);
    expect([n.get("a"), n.get("b"), n.get("c")]).toEqual(["sam", "samgames", "example.org"]);
  });
  it("adds the provider when the same address is connected twice", () => {
    const n = spectrumNames([mb("a", "sam@gmail.com"), mb("b", "sam@gmail.com", "Outlook"), mb("c", "x@gmail.com")]);
    expect([n.get("a"), n.get("b"), n.get("c")]).toEqual(["sam · Gmail", "sam · Outlook", "x"]);
  });
});
