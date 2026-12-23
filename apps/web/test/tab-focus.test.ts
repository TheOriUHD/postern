import { describe, expect, it } from "vitest";
import { watchTabFocus } from "../src/lib/tabFocus";

function setup() {
  const attrs = new Set<string>();
  const doc = Object.assign(new EventTarget(), {
    documentElement: { setAttribute: (n: string) => attrs.add(n), removeAttribute: (n: string) => attrs.delete(n) },
  });
  watchTabFocus(doc as unknown as Document);
  const key = (k: string, mods: object = {}) => doc.dispatchEvent(Object.assign(new Event("keydown"), { key: k, ...mods }));
  return { key, click: () => doc.dispatchEvent(new Event("pointerdown")), on: () => attrs.has("data-tab-focus") };
}

describe("focus outlines", () => {
  it("start with Tab only", () => {
    const { key, on } = setup();
    for (const k of ["j", "ArrowDown", "Enter", "Escape"]) key(k);
    key("Tab", { ctrlKey: true });
    expect(on()).toBe(false);
    key("Tab");
    expect(on()).toBe(true);
  });

  it("stay for arrows, Enter and Space, and go with any other key or a click", () => {
    const { key, click, on } = setup();
    key("Tab");
    for (const k of ["ArrowDown", "Enter", " ", "Shift"]) key(k);
    expect(on()).toBe(true);
    key("k");
    expect(on()).toBe(false);
    key("Tab");
    click();
    expect(on()).toBe(false);
  });
});
