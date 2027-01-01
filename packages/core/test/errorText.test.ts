import { describe, expect, it } from "vitest";
import cases from "../../protocol/testdata/error-text-cases.json";
import { ApiError, readableMessage, shownMessage, userMessage } from "../src/api";

describe("which words of an error reach a person", () => {
  it.each(cases.readable)("shows %s", (m) => expect(readableMessage(m)).not.toBeNull());
  it.each(cases.technical)("never shows %s", (m) => expect(readableMessage(m)).toBeNull());
  it.each(cases.answers)("$name", (c) => {
    expect(shownMessage(c) !== null).toBe(c.shown);
    const err = new ApiError(c.status, c.code as ApiError["code"], c.message);
    err.userText = c.userText;
    expect(userMessage(err, "fallback").startsWith(c.message.replace(/\.$/, ""))).toBe(c.shown);
  });
});

describe("an older Hub", () => {
  it.each(["Endpoint not found", "Adresse nicht gefunden"])("a missing route (%s) says to update the Hub", (m) => {
    expect(userMessage(new ApiError(404, "not_found", m))).toBe("Your Hub can't do this yet. Update it to the latest version.");
  });
});
