import { describe, expect, it } from "vitest";
import { hubStatusText, outboxOwnerNote } from "../src/lib/hubStatus";

describe("hub status (engine mode)", () => {
  it("says nothing when served by the Hub or connected with nothing queued", () => {
    expect(hubStatusText(null)).toBeNull();
    expect(hubStatusText({ hubOnline: true, pendingChanges: 0 })).toBeNull();
  });

  it("describes an offline Hub and the waiting changes", () => {
    expect(hubStatusText({ hubOnline: false, pendingChanges: 0 })).toMatchObject({ tone: "offline", label: "Hub offline" });
    expect(hubStatusText({ hubOnline: false, pendingChanges: 1 })?.label).toBe("Hub offline · 1 change waiting");
    const s = hubStatusText({ hubOnline: false, pendingChanges: 3 })!;
    expect(s.label).toBe("Hub offline · 3 changes waiting");
    expect(s.tip).toMatch(/Mail keeps working/);
    expect(s.tip).toMatch(/sync automatically/);
  });

  it("shows syncing while queued changes replay", () => {
    expect(hubStatusText({ hubOnline: true, pendingChanges: 2 })).toMatchObject({ tone: "syncing", label: "Syncing…", detail: "2 changes" });
    expect(hubStatusText({ hubOnline: false, pendingChanges: 3 })).toMatchObject({ title: "Hub offline", detail: "3 changes waiting" });
  });

  it("explains device-owned outbox items", () => {
    const scheduled = { owner: "device" as const, status: "scheduled" as const, isUndoWindow: false };
    expect(outboxOwnerNote({ ...scheduled, owner: "hub" }, true)).toBeNull();
    expect(outboxOwnerNote({ ...scheduled, owner: undefined }, true)).toBeNull();
    expect(outboxOwnerNote(scheduled, false)).toBe("Sends from this device");
    expect(outboxOwnerNote(scheduled, true)).toBe("Sends from this device · Will be handed to your Hub when it's reachable");
    expect(outboxOwnerNote({ ...scheduled, isUndoWindow: true }, true)).toBe("Sends from this device");
  });
});
