import { describe, expect, it } from "vitest";
import { clampListWidth, effectivePane, previewLinesThatFit, usualListWidth, type Room } from "../src/features/mail/layout";
import { toastOffset } from "../src/app/Toasts";

const room: Room = { width: 1200, height: 800, table: true, listMinHeight: 350 };

describe("where the message goes", () => {
  it("stays beside the table while both can be 380 wide, and takes its place below that", () => {
    expect(effectivePane("right", room)).toBe("right");
    expect(effectivePane("right", { ...room, width: 761 })).toBe("right");
    expect(effectivePane("right", { ...room, width: 760 })).toBe("off");
    // Rows keep their own rules.
    expect(effectivePane("right", { ...room, width: 700, table: false })).toBe("right");
    // Not measured yet: as set, so nothing jumps.
    expect(effectivePane("right", { ...room, width: 0 })).toBe("right");
  });

  it("stays below the list only while five conversations and the message fit", () => {
    expect(effectivePane("bottom", room)).toBe("bottom");
    expect(effectivePane("bottom", { ...room, height: 590 })).toBe("bottom");
    expect(effectivePane("bottom", { ...room, height: 589 })).toBe("off");
    expect(effectivePane("off", room)).toBe("off");
  });

  it("keeps the dragged division inside both minimums", () => {
    expect(clampListWidth(100, 1200)).toBe(380);
    expect(clampListWidth(2000, 1200)).toBe(819);
    expect(clampListWidth(500, 1200)).toBe(500);
    expect(usualListWidth(1200)).toBe(672);
    expect(usualListWidth(800)).toBe(419);
  });
});

describe("rows below the list", () => {
  const listMin = (lines: number) => 150 + 5 * (54 + 17 * lines);

  it("gives up preview lines before the list gives up its place", () => {
    expect(previewLinesThatFit(2, 1000, listMin)).toBe(2);
    expect(previewLinesThatFit(2, 800, listMin)).toBe(1);
    expect(previewLinesThatFit(2, 700, listMin)).toBe(0);
    expect(previewLinesThatFit(2, 500, listMin)).toBe(0);
    expect(previewLinesThatFit(2, 0, listMin)).toBe(2);
  });
});

describe("toasts", () => {
  const box = (left: number, top: number, w: number, h: number) => ({ left, right: left + w, top, bottom: top + h });

  it("rest at the bottom when nothing is in the way", () => {
    expect(toastOffset([], 1440, 900)).toBe(20);
    // A composer's foot far to the right of the middle.
    expect(toastOffset([box(1100, 840, 320, 50)], 1440, 900)).toBe(20);
  });

  it("start above the composer's Send and above what stacks under it", () => {
    expect(toastOffset([box(400, 830, 640, 56)], 1440, 900)).toBe(78);
    expect(toastOffset([box(0, 750, 375, 56)], 375, 812)).toBe(70);
    expect(toastOffset([box(0, 756, 375, 56), box(0, 700, 375, 56)], 375, 812)).toBe(120);
    // Something high up stays covered by nothing: it is above the toasts anyway.
    expect(toastOffset([box(400, 200, 640, 56)], 1440, 900)).toBe(20);
  });
});
