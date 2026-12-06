import { describe, expect, it } from "vitest";
import { firstName } from "../src/util/address";

const n = (name: string) => firstName({ name, email: "x@example.test" });

describe("firstName", () => {
  it("shortens a person's name to the first name", () => {
    expect(n("Ada Lovelace")).toBe("Ada");
    expect(n("Jean-Luc Picard")).toBe("Jean-Luc");
    expect(n("Ludwig van Beethoven")).toBe("Ludwig");
    expect(n("Lovelace, Ada")).toBe("Ada");
  });
  it("keeps a name that is not a person's whole", () => {
    expect(n("The Daily Byte")).toBe("The Daily Byte");
    expect(n("GitHub Notifications")).toBe("GitHub Notifications");
    expect(n("ACME Support")).toBe("ACME Support");
    expect(n("Weekly Insights")).toBe("Weekly Insights");
    expect(n("trophi.ai Team")).toBe("trophi.ai Team");
    expect(n("GitHub")).toBe("GitHub");
  });
  it("uses me for the user's own address", () => {
    expect(firstName({ name: "Pat Example", email: "me@example.test" }, { me: ["me@example.test"] })).toBe("me");
  });
});
