import { describe, expect, it } from "vitest";
import { brandOf, expiryInFuture, formatCardNumber, formatExpiry, isCardEmpty, luhn, parseExpiry, testCardFill, validateCard } from "../src/lib/cards";

const now = new Date(2026, 11, 19);

describe("card checks", () => {
  it("accepts the provider's test cards and rejects typos (Luhn)", () => {
    for (const n of ["4242 4242 4242 4242", "4000 0000 0000 0002", "4000000000009995", "4000-0000-0000-0341", "5555555555554444", "378282246310005"]) expect(luhn(n)).toBe(true);
    for (const n of ["4242 4242 4242 4241", "1234", "", "4000 0000 0000 0003"]) expect(luhn(n)).toBe(false);
  });

  it("formats numbers and dates as typed", () => {
    expect(formatCardNumber("4242424242424242")).toBe("4242 4242 4242 4242");
    expect(formatCardNumber("378282246310005")).toBe("3782 822463 10005");
    expect(formatExpiry("1230")).toBe("12/30");
    expect(formatExpiry("1")).toBe("1");
    expect(brandOf("5555")).toBe("mastercard");
    expect(brandOf("4")).toBe("visa");
  });

  it("parses and checks expiry dates", () => {
    expect(parseExpiry("12/30")).toEqual({ month: 12, year: 2030 });
    expect(parseExpiry("1230")).toEqual({ month: 12, year: 2030 });
    expect(parseExpiry("12 / 2030")).toEqual({ month: 12, year: 2030 });
    expect(parseExpiry("13/30")).toBeNull();
    expect(expiryInFuture({ month: 12, year: 2026 }, now)).toBe(true);
    expect(expiryInFuture({ month: 11, year: 2026 }, now)).toBe(false);
  });

  it("validates the whole form", () => {
    expect(validateCard({ name: "A", number: "4242424242424242", expiry: "12/29", cvc: "123" }, now)).toEqual({});
    expect(validateCard({ name: "", number: "4242424242424241", expiry: "01/20", cvc: "1" }, now)).toEqual({ name: "required", number: "invalid", expiry: "expired", cvc: "invalid" });
    expect(validateCard({ name: "A", number: "378282246310005", expiry: "12/29", cvc: "123" }, now).cvc).toBe("invalid");
    expect(isCardEmpty({ name: " ", number: "", expiry: "", cvc: "" })).toBe(true);
  });

  it("fills a test card with a valid future date", () => {
    const fill = testCardFill("4242424242424242", now);
    expect(fill).toEqual({ number: "4242 4242 4242 4242", expiry: "12/29", cvc: "123" });
    expect(validateCard({ name: "Test", ...fill }, now)).toEqual({});
  });
});
