import { afterEach, describe, expect, it } from "vitest";
import { captureUndo, clearUndo, dropUndo, peekUndo, pushUndo, setUndoClock, undoLabel, undoLast, UNDO_WINDOW_MS } from "../src/lib/undo";

const tick = () => new Promise((r) => setTimeout(r, 0));

afterEach(() => {
  clearUndo();
  setUndoClock(null);
});

describe("undo last action (Z / ⌘Z)", () => {
  it("undoes the most recent action first and reports what it was", async () => {
    const done: string[] = [];
    pushUndo({ id: "a", label: "Archived", undo: () => void done.push("a") });
    await tick();
    pushUndo({ id: "b", label: "Moved to Trash", undo: () => void done.push("b") });
    await tick();
    expect(peekUndo()).toEqual({ label: "Moved to Trash" });
    expect(await undoLast()).toEqual({ label: "Moved to Trash" });
    expect(await undoLast()).toEqual({ label: "Archived" });
    expect(done).toEqual(["b", "a"]);
    expect(await undoLast()).toBeNull();
  });

  it("undoes things done in the same instant together (mute = mute + archive)", async () => {
    const done: string[] = [];
    pushUndo({ id: "mute", label: "Muted", undo: () => void done.push("mute") });
    pushUndo({ id: "archive", label: "Archived", undo: () => void done.push("archive") });
    await tick();
    expect(await undoLast()).toEqual({ label: "Muted" });
    expect(done).toEqual(["archive", "mute"]);
    expect(await undoLast()).toBeNull();
  });

  it("forgets an action after a minute", async () => {
    let now = 1_000;
    setUndoClock(() => now);
    pushUndo({ id: "a", label: "Archived", undo: () => undefined });
    await tick();
    now += UNDO_WINDOW_MS + 1;
    expect(peekUndo()).toBeNull();
    expect(await undoLast()).toBeNull();
  });

  it("drops an action that was undone another way", async () => {
    pushUndo({ id: "a", label: "Archived", undo: () => undefined });
    await tick();
    dropUndo("a");
    expect(await undoLast()).toBeNull();
  });

  it("replaces an entry pushed again with the same id (to add a better label)", async () => {
    pushUndo({ id: "a", undo: () => undefined });
    await tick();
    pushUndo({ id: "a", label: "Archived 3 conversations", undo: () => undefined });
    expect(await undoLast()).toEqual({ label: "Archived 3 conversations" });
    expect(await undoLast()).toBeNull();
  });
});

describe("which mail commands Z undoes", () => {
  it("covers the actions that show an Undo toast", () => {
    expect(undoLabel({ type: "thread.archive", threadIds: ["t1"] })).toBe("Archived");
    expect(undoLabel({ type: "thread.trash", threadIds: ["t1"] })).toBe("Moved to Trash");
    expect(undoLabel({ type: "thread.snooze", threadIds: ["t1"], until: "2026-12-01T08:00:00Z" })).toBe("Snoozed");
    expect(undoLabel({ type: "thread.markRead", threadIds: ["t1", "t2"], read: true })).toBe("Marked as read");
  });

  it("leaves out reading and starring, so Z after an archive never undoes the wrong thing", () => {
    // Opening the next conversation marks it read: that must not sit on top of the archive.
    expect(undoLabel({ type: "thread.markRead", threadIds: ["t2"], read: true })).toBeNull();
    expect(undoLabel({ type: "thread.flag", threadIds: ["t1"], flagged: true })).toBeNull();
    expect(undoLabel({ type: "message.markRead", messageIds: ["m1"], read: true })).toBeNull();
  });
});

describe("capturing commands where they are queued", () => {
  function fakeOutbox() {
    const undone: string[] = [];
    let n = 0;
    return {
      undone,
      enqueue(input: { type: string; threadIds?: string[] }, opts: { undoable?: boolean } = {}) {
        const id = `c${++n}`;
        return {
          id,
          done: Promise.resolve({ id, ok: true }),
          canUndo: opts.undoable !== false && input.type !== "thread.delete",
          undo: async () => {
            undone.push(id);
          },
        };
      },
    };
  }

  it("records undoable commands and skips the rest", async () => {
    const outbox = fakeOutbox();
    captureUndo(outbox);
    captureUndo(outbox); // installing twice must not record twice
    outbox.enqueue({ type: "thread.archive", threadIds: ["t1"] });
    await tick();
    outbox.enqueue({ type: "thread.markRead", threadIds: ["t2"] }); // auto mark-as-read
    outbox.enqueue({ type: "thread.delete", threadIds: ["t3"] }); // can't be undone
    outbox.enqueue({ type: "thread.moveToInbox", threadIds: ["t1"] }, { undoable: false }); // an inverse being sent
    await tick();
    expect(await undoLast()).toEqual({ label: "Archived" });
    expect(outbox.undone).toEqual(["c1"]);
    expect(await undoLast()).toBeNull();
  });

  it("listens to the Outbox's enqueued event when core has it", async () => {
    const undone: string[] = [];
    const listeners: Array<(e: { command: { type: string; threadIds?: string[] }; handle: { id: string; canUndo: boolean; undo(): Promise<void> }; undoable: boolean }) => void> = [];
    let n = 0;
    const outbox = {
      events: { on: (_name: "enqueued", cb: (typeof listeners)[number]) => (listeners.push(cb), () => undefined) },
      enqueue(input: { type: string; threadIds?: string[] }, opts: { undoable?: boolean } = {}) {
        const id = `c${++n}`;
        const handle = { id, canUndo: opts.undoable !== false, undo: async () => void undone.push(id) };
        for (const l of listeners) l({ command: input, handle, undoable: opts.undoable !== false });
        return handle;
      },
    };
    captureUndo(outbox);
    captureUndo(outbox);
    expect(listeners).toHaveLength(1);
    const first = outbox.enqueue({ type: "thread.archive", threadIds: ["t1"] });
    await tick();
    outbox.enqueue({ type: "thread.moveToInbox", threadIds: ["t1"] }, { undoable: false });
    outbox.enqueue({ type: "thread.trash", threadIds: ["t2"] });
    await tick();
    expect(await undoLast()).toEqual({ label: "Moved to Trash" });
    // The toast's Undo on the first action takes it off the stack too.
    await first.undo();
    expect(await undoLast()).toBeNull();
    expect(undone).toEqual(["c3", "c1"]);
  });

  it("takes the action off the stack when its Undo button is used", async () => {
    const outbox = fakeOutbox();
    captureUndo(outbox);
    const handle = outbox.enqueue({ type: "thread.trash", threadIds: ["t1"] });
    await tick();
    await handle.undo();
    expect(outbox.undone).toEqual(["c1"]);
    expect(await undoLast()).toBeNull();
    expect(outbox.undone).toEqual(["c1"]);
  });
});
