import { describe, expect, it } from "vitest";
import { menuCommands, menuTitle, toAccelerator } from "../src/lib/desktopMenu";
import { isAppLoginPath, safeReturnTo, withReturnTo } from "../src/lib/returnTo";
import { resolveBindings } from "../src/lib/shortcuts";

describe("desktop menu keys", () => {
  it("turns ⌘/Ctrl and Alt chords into accelerators", () => {
    expect(toAccelerator("mod+k")).toBe("CmdOrCtrl+K");
    expect(toAccelerator("mod+shift+a")).toBe("CmdOrCtrl+Shift+A");
    expect(toAccelerator("alt+enter")).toBe("Alt+Enter");
    expect(toAccelerator("mod+.")).toBe("CmdOrCtrl+.");
    expect(toAccelerator("mod++")).toBe("CmdOrCtrl+Plus");
  });

  it("leaves single keys and two-key sequences to the page", () => {
    expect(toAccelerator("e")).toBeUndefined();
    expect(toAccelerator("shift+i")).toBeUndefined();
    expect(toAccelerator("g i")).toBeUndefined();
    expect(toAccelerator("")).toBeUndefined();
    expect(toAccelerator(undefined)).toBeUndefined();
  });

  it("writes labels in title case on macOS only", () => {
    expect(menuTitle("Mark as read", "darwin")).toBe("Mark as Read");
    expect(menuTitle("Move to Trash", "darwin")).toBe("Move to Trash");
    expect(menuTitle("Mark as read", "win32")).toBe("Mark as read");
  });
});

describe("desktop menu items", () => {
  const all = () => true;

  it("offers conversation commands only when there is something to act on", () => {
    const off = menuCommands({ bindings: resolveBindings({}), hasTarget: false, available: all, compact: false });
    const on = menuCommands({ bindings: resolveBindings({}), hasTarget: true, available: all, compact: false });
    expect(off.find((c) => c.id === "thread.archive")?.enabled).toBe(false);
    expect(on.find((c) => c.id === "thread.archive")?.enabled).toBeUndefined();
    // Go items never depend on the selection.
    expect(off.find((c) => c.id === "go.sent")?.enabled).toBeUndefined();
  });

  it("never duplicates the desktop app's own items", () => {
    const ids = menuCommands({ bindings: resolveBindings({}), hasTarget: true, available: all, compact: false }).map((c) => c.id);
    for (const fixed of ["thread.reply", "thread.replyAll", "thread.forward", "go.inbox", "nav.next", "nav.prev", "app.palette", "app.sidebar"]) expect(ids).not.toContain(fixed);
    expect(ids.length).toBeLessThanOrEqual(40);
  });

  it("follows the user's own keys and skips commands that don't exist", () => {
    const list = menuCommands({ bindings: resolveBindings({ "thread.archive": "mod+shift+e" }), hasTarget: true, available: (id) => id !== "go.screener", compact: true });
    expect(list.find((c) => c.id === "thread.archive")?.accelerator).toBe("CmdOrCtrl+Shift+E");
    expect(list.find((c) => c.id === "thread.trash")?.accelerator).toBeUndefined();
    expect(list.some((c) => c.id === "go.screener")).toBe(false);
    expect(list.find((c) => c.id === "app.density")?.label).toBe("Density: comfortable");
  });
});

describe("where to go after signing in", () => {
  it("accepts only paths inside the app", () => {
    expect(safeReturnTo("/settings/mailboxes")).toBe("/settings/mailboxes");
    expect(safeReturnTo("//evil.example/x")).toBe("/mail/inbox");
    expect(safeReturnTo("/\\evil.example")).toBe("/mail/inbox");
    expect(safeReturnTo("https://evil.example")).toBe("/mail/inbox");
    expect(safeReturnTo(null)).toBe("/mail/inbox");
  });

  it("brings a first account made from an app's sign-in window back to that window's page", () => {
    const appLogin = "/app-login?redirect_uri=postern%3A%2F%2Fauth&state=s&code_challenge=c";
    expect(isAppLoginPath(appLogin)).toBe(true);
    expect(isAppLoginPath("/app-loginx")).toBe(false);
    expect(isAppLoginPath("/mail/inbox")).toBe(false);
    expect(withReturnTo("/setup", appLogin)).toBe(`/setup?returnTo=${encodeURIComponent(appLogin)}`);
    expect(withReturnTo("/login", "/mail/inbox")).toBe("/login");
  });
});
