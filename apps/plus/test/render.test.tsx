// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { Wordmark } from "../src/components/ui";

afterEach(cleanup);

describe("wordmark", () => {
  it("reads as one word and draws the plus separately", () => {
    const { container } = render(<Wordmark />);
    expect(screen.getByRole("img", { name: "Postern+" })).toBeTruthy();
    expect(container.querySelector(".wordmark-plus")?.textContent?.trim()).toBe("+");
    expect(container.textContent?.replace(/\s/g, "")).toBe("Postern+");
  });
});
