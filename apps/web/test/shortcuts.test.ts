import { describe, expect, it } from "vitest";
import { eventCombo, findConflict, FIXED_KEYS, formatKeys, keysCollide, recordStep, resolveAllBindings, resolveBindings, SequenceMatcher, SHORTCUTS } from "../src/lib/shortcuts";

const key = (k: string, mods: Partial<{ metaKey: boolean; ctrlKey: boolean; altKey: boolean; shiftKey: boolean; altGraph: boolean }> = {}) => ({
  key: k,
  metaKey: !!mods.metaKey,
  ctrlKey: !!mods.ctrlKey,
  altKey: !!mods.altKey,
  shiftKey: !!mods.shiftKey,
  getModifierState: (name: string) => name === "AltGraph" && !!mods.altGraph,
});

describe("shortcuts", () => {
  it("matches single keys and two-step sequences", () => {
    const m = new SequenceMatcher();
    const b = resolveBindings();
    const all = () => true;
    expect(m.match("e", b, all)).toBe("thread.archive");
    expect(m.match("g", b, all)).toBe("pending");
    expect(m.match("i", b, all)).toBe("go.inbox");
    expect(m.match("#", b, all)).toBe("thread.trash");
    expect(m.match("shift+i", b, all)).toBe("thread.read");
  });

  it("applies custom bindings", () => {
    const b = resolveBindings({ "thread.archive": "y" });
    const m = new SequenceMatcher();
    expect(m.match("y", b, () => true)).toBe("thread.archive");
    expect(m.match("e", b, () => true)).toBeNull();
  });

  it("formats keys for display", () => {
    expect(formatKeys("g i")).toEqual([["G"], ["I"]]);
    expect(formatKeys("shift+u")[0]).toHaveLength(2);
    expect(formatKeys("")).toEqual([]);
    expect(formatKeys("mod++")[0]).toHaveLength(2);
  });

  it("has Undo on Z and on ⌘Z / Ctrl+Z", () => {
    const m = new SequenceMatcher();
    const all = resolveAllBindings();
    expect(m.match("z", all, () => true)).toBe("app.undo");
    expect(m.match("mod+z", all, () => true)).toBe("app.undo");
    expect(SHORTCUTS.find((s) => s.id === "app.undo")).toMatchObject({ keys: "z", alt: ["mod+z"] });
  });

  it("keeps ⌘Z working when single-key shortcuts are off", () => {
    const m = new SequenceMatcher();
    const all = resolveAllBindings();
    const modOnly = (_id: string, keys: string) => keys.startsWith("mod+");
    expect(m.match("z", all, modOnly)).toBeNull();
    expect(m.match("mod+z", all, modOnly)).toBe("app.undo");
  });

  it("toggles the sidebar with a key every layout has, and still with ⌘\\", () => {
    const m = new SequenceMatcher();
    const all = resolveAllBindings();
    expect(m.match("mod+.", all, () => true)).toBe("app.sidebar");
    expect(m.match("mod+\\", all, () => true)).toBe("app.sidebar");
  });

  it("drops the extra default keys once the user sets their own, and nothing matches a removed shortcut", () => {
    const m = new SequenceMatcher();
    const own = resolveAllBindings({ "app.undo": "u u", "thread.archive": "" });
    expect(own.filter(([id]) => id === "app.undo")).toEqual([["app.undo", "u u"]]);
    expect(m.match("mod+z", own, () => true)).toBeNull();
    expect(m.match("e", own, () => true)).toBeNull();
  });
});

describe("reading key presses", () => {
  it("records shift for letters only", () => {
    expect(eventCombo(key("I", { shiftKey: true }), false)).toBe("shift+i");
    expect(eventCombo(key("#", { shiftKey: true }), false)).toBe("#");
    expect(eventCombo(key("?", { shiftKey: true }), true)).toBe("?");
  });

  it("uses ⌘ on a Mac and Ctrl elsewhere", () => {
    expect(eventCombo(key("k", { metaKey: true }), true)).toBe("mod+k");
    expect(eventCombo(key("k", { ctrlKey: true }), false)).toBe("mod+k");
    expect(eventCombo(key("k", { ctrlKey: true }), true)).toBe("k");
  });

  it("treats a character typed with Option or AltGr as that character", () => {
    // German Mac keyboard: \ is ⌥⇧7, so ⌘\ arrives with Option and Shift held.
    expect(eventCombo(key("\\", { metaKey: true, altKey: true, shiftKey: true }), true)).toBe("mod+\\");
    // German Windows keyboard: \ is AltGr+ß, reported as Ctrl+Alt.
    expect(eventCombo(key("\\", { ctrlKey: true, altKey: true, altGraph: true }), false)).toBe("\\");
    // Alt with a letter stays a modifier.
    expect(eventCombo(key("s", { altKey: true }), false)).toBe("alt+s");
    expect(eventCombo(key("Enter", { altKey: true }), true)).toBe("alt+enter");
  });

  it("names Escape and Space", () => {
    expect(eventCombo(key("Escape"), false)).toBe("esc");
    expect(eventCombo(key(" "), false)).toBe("space");
  });
});

describe("recording a shortcut", () => {
  it("lets any key start a two-key sequence", () => {
    expect(recordStep(null, "t")).toEqual({ kind: "wait", first: "t" });
    expect(recordStep("t", "r")).toEqual({ kind: "done", keys: "t r" });
  });

  it("finishes at once for ⌘ / Ctrl / Alt combos and cancels on Esc", () => {
    expect(recordStep(null, "mod+shift+s")).toEqual({ kind: "done", keys: "mod+shift+s" });
    expect(recordStep(null, "alt+s")).toEqual({ kind: "done", keys: "alt+s" });
    expect(recordStep(null, "esc")).toEqual({ kind: "cancel" });
    expect(recordStep("g", "esc")).toEqual({ kind: "cancel" });
  });
});

describe("shortcut conflicts", () => {
  it("knows when two bindings can't both work", () => {
    expect(keysCollide("e", "e")).toBe(true);
    expect(keysCollide("g", "g i")).toBe(true); // "g" alone would never fire
    expect(keysCollide("g i", "g s")).toBe(false);
    expect(keysCollide("e", "")).toBe(false);
  });

  it("refuses keys another action uses, including extra default keys and fixed keys", () => {
    expect(findConflict("thread.star", "e")).toBe("thread.archive");
    expect(findConflict("thread.star", "g")).toMatch(/^go\./);
    expect(findConflict("thread.star", "mod+z")).toBe("app.undo");
    expect(findConflict("thread.star", "mod+enter")).toBe("compose.send");
    expect(findConflict("thread.star", "enter")).toBe("fixed.enter");
    expect(FIXED_KEYS.map((f) => f.keys)).toEqual(["enter", "esc"]);
  });

  it("accepts free keys and an action's own keys", () => {
    expect(findConflict("thread.star", "y")).toBeNull();
    expect(findConflict("thread.archive", "e")).toBeNull();
    // Once Archive moved to "y", "e" is free again.
    expect(findConflict("thread.star", "e", { "thread.archive": "y" })).toBeNull();
  });

  it("ships without conflicts among the defaults", () => {
    for (const s of SHORTCUTS) expect(findConflict(s.id, s.keys), `${s.id} (${s.keys})`).toBeNull();
  });
});
