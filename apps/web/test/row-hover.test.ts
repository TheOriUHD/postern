import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

const css = readFileSync(fileURLToPath(new URL("../src/styles/app.css", import.meta.url)), "utf8");

// A selected row changes the ink and muted tokens to light-on-accent colours. The floating
// actions must use the same accent background, not the usual raised (white in light mode)
// surface. Cover both the regular list and the column layout.
describe("hover actions on the open conversation", () => {
  it("keeps the normal hover bar on the raised surface", () => {
    expect(css).toMatch(/\.row-hover\s*\{[^}]*background:\s*var\(--raised\);/);
  });

  it.each([".row.is-active:not(.col-row) .row-hover", ".col-row.is-active .row-hover"])(
    "%s uses the active row's background",
    (selector) => {
      const activeBackground = /\.row\.is-active:hover\s*\{[^}]*?\bbackground:\s*([^;]+);/.exec(css)?.[1];
      expect(activeBackground).toBeTruthy();
      const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
      const background = new RegExp(`${escaped}\\s*\\{[^}]*?\\bbackground:\\s*([^;]+);`).exec(css)?.[1];
      expect(background).toBe(activeBackground);
    },
  );
});
