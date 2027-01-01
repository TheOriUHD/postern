import { ApiError } from "@postern/core";
import { describe, expect, it } from "vitest";
import cases from "../../../packages/protocol/testdata/error-text-cases.json";
import { apiSentence, errorText, readable } from "../src/lib/errors";

describe("which words of an error reach a person", () => {
  it.each(cases.readable)("shows %s", (m) => expect(readable(m)).not.toBeNull());
  it.each(cases.technical)("never shows %s", (m) => expect(readable(m)).toBeNull());
  it.each(cases.answers)("$name", (c) => {
    const err = new ApiError(c.status, c.code as ApiError["code"], c.message);
    err.userText = c.userText;
    const stem = c.message.replace(/\.$/, "");
    expect(errorText(err, "fallback").startsWith(stem)).toBe(c.shown);
    expect(apiSentence(err) !== null).toBe(c.shown);
  });
});
