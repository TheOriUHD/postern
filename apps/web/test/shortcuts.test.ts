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
    expect(FIXED_KEYS.map((f) => f.keys)).toEqual(["enter", "esc", "1"]);
    // 1–9 toggle tags: every digit is taken, except while shortcuts are off.
    expect(findConflict("thread.star", "7")).toBe("fixed.tags");
    expect(findConflict("thread.star", "7", {}, "off")).toBeNull();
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

describe("Outlook keys", () => {
  const map = (mac: boolean) => new Map(resolveAllBindings({}, "outlook", mac).map(([id, k]) => [k, id]));

  it("binds Outlook's keys (Windows / Linux)", () => {
    const b = resolveBindings({}, "outlook", false);
    expect(b.get("compose.new")).toBe("mod+n");
    expect(b.get("thread.reply")).toBe("mod+r");
    expect(b.get("thread.replyAll")).toBe("mod+shift+r");
    expect(b.get("thread.forward")).toBe("mod+f");
    expect(b.get("thread.read")).toBe("mod+q");
    expect(b.get("thread.unread")).toBe("mod+u");
    expect(b.get("thread.star")).toBe("insert");
    expect(b.get("thread.move")).toBe("mod+shift+v");
    expect(b.get("go.inbox")).toBe("mod+shift+i");
    expect(b.get("app.undo")).toBe("mod+z");
    expect(b.get("thread.deleteForever")).toBe("shift+delete");
    const all = map(false);
    expect(all.get("e")).toBe("thread.archive");
    expect(all.get("backspace")).toBe("thread.archive");
    expect(all.get("delete")).toBe("thread.trash");
    expect(all.get("f3")).toBe("nav.search");
    expect(all.get("mod+e")).toBe("nav.search");
    expect(all.get("arrowdown")).toBe("nav.next");
    expect(all.get("arrowup")).toBe("nav.prev");
  });

  it("uses the Mac's own keys where they differ", () => {
    const b = resolveBindings({}, "outlook", true);
    expect(b.get("thread.forward")).toBe("mod+shift+f");
    expect(b.get("thread.star")).toBe("mod+shift+l");
    const all = map(true);
    expect(all.get("backspace")).toBe("thread.trash");
    expect(all.get("shift+backspace")).toBe("thread.deleteForever");
  });

  it("has no single letter but E, and no action without a key is bound", () => {
    for (const mac of [false, true]) {
      const singles = resolveAllBindings({}, "outlook", mac).filter(([, k]) => /^[a-z]$/.test(k));
      expect(singles).toEqual([["thread.archive", "e"]]);
    }
    expect(resolveBindings({}, "outlook", false).get("thread.snooze")).toBe("");
    expect(resolveBindings({}, "outlook", false).get("go.starred")).toBe("");
  });

  it("keeps the user's own keys on top of either set", () => {
    const own = { "thread.snooze": "mod+shift+h", "thread.reply": "" };
    expect(resolveBindings(own, "outlook", false).get("thread.snooze")).toBe("mod+shift+h");
    expect(resolveAllBindings(own, "outlook", false).some(([id]) => id === "thread.reply")).toBe(false);
    expect(resolveBindings(own, "default").get("thread.snooze")).toBe("mod+shift+h");
  });

  it("leaves Shift+Delete out of the Gmail set", () => {
    expect(resolveBindings({}, "default").has("thread.deleteForever")).toBe(false);
    expect(resolveAllBindings({}, "default").some(([id]) => id === "thread.deleteForever")).toBe(false);
  });

  it("has no clashes inside the Outlook set", () => {
    for (const mac of [false, true]) {
      const seen = new Map<string, string>();
      for (const [id, k] of resolveAllBindings({}, "outlook", mac)) {
        expect(seen.get(k), `${k}: ${id} and ${seen.get(k)}`).toBeUndefined();
        seen.set(k, id);
      }
    }
  });
});
