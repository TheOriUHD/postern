import type { HubUpdateStatus } from "@postern/protocol";
import { describe, expect, it } from "vitest";
import { busyText, updateView } from "../src/features/settings/updateModel";

const base: HubUpdateStatus = {
  current: "0.9.0",
  channel: "stable",
  auto: true,
  method: "systemd",
  canInstall: true,
  latest: { version: "0.9.1", notes: "https://example.org/changelog#0.9.1" },
  available: true,
  state: "idle",
};
const future = (iso: string) => `at ${iso}`;
const view = (patch: Partial<HubUpdateStatus>) => updateView({ ...base, ...patch }, future);

describe("Settings › Admin › Updates", () => {
  it("offers a newer version and installs it automatically", () => {
    const v = view({});
    expect(v.text).toBe("Version 0.9.1 is available. It installs automatically when your Hub is quiet.");
    expect(v.canUpdateNow).toBe(true);
    expect(v.showAuto).toBe(true);
    expect(v.howTo).toBeUndefined();
    expect(v.poll).toBe(false);
    expect(view({ auto: false }).text).toBe("Version 0.9.1 is available. Install it with Update now.");
  });

  it("says when the Hub is up to date", () => {
    const v = view({ current: "0.9.1", available: false });
    expect(v).toMatchObject({ text: "Up to date.", tone: "ok", canUpdateNow: false });
  });

  it("follows an update while it runs", () => {
    expect(view({ state: "checking" })).toMatchObject({ text: "Checking for updates…", poll: true, canUpdateNow: false });
    expect(view({ state: "downloading" })).toMatchObject({ text: "Downloading version 0.9.1…", poll: true, canUpdateNow: false });
    const waiting = view({ state: "waiting", busy: ["send", "backup"] });
    expect(waiting.text).toBe("Version 0.9.1 is ready. It installs as soon as your Hub is quiet.");
    expect(waiting.detail).toBe("Waiting while a message is being sent and a backup is being written.");
    expect(view({ state: "installing" })).toMatchObject({ text: "Installing version 0.9.1. Your Hub restarts in a moment.", poll: true });
  });

  it("explains a failed update and when it is tried again", () => {
    const v = view({ state: "failed", failedVersion: "0.9.1", error: "Version 0.9.1 didn't start within 2m0s, so the Hub went back to 0.9.0.", retryAt: "2026-12-06T12:05:00Z" });
    expect(v.text).toBe("Updating to version 0.9.1 didn't work.");
    expect(v.tone).toBe("error");
    expect(v.detail).toBe("Version 0.9.1 didn't start within 2m0s, so the Hub went back to 0.9.0. Trying again at 2026-12-06T12:05:00Z.");
    expect(v.canUpdateNow).toBe(true); // "Update now" skips the pause
    // Automatic updates off: no "trying again".
    expect(view({ auto: false, failedVersion: "0.9.1", error: "boom", retryAt: "x" }).detail).toBe("boom");
    // A failure of an older version doesn't hide a newer one.
    expect(view({ failedVersion: "0.9.0", error: "old" }).text).toContain("is available");
  });

  it("tells how to update a Hub that can't do it itself", () => {
    const docker = view({ method: "docker-manual", canInstall: false, howTo: "In the folder with compose.yaml: docker compose pull && docker compose up -d" });
    expect(docker.canUpdateNow).toBe(false);
    expect(docker.showAuto).toBe(false);
    expect(docker.howTo).toContain("docker compose pull");
    expect(docker.text).toBe("Version 0.9.1 is available. Update your Hub as described below.");
    const pinned = view({ method: "docker", canInstall: false, problem: "the compose file pins the Hub's image to 0.8.0", howTo: "docker compose pull && docker compose up -d" });
    expect(pinned.showAuto).toBe(true);
    expect(pinned.detail).toContain("pins");
    expect(pinned.howTo).toBeDefined();
  });

  it("shows the newest release to a Hub built from source", () => {
    const v = view({ current: "dev", available: false, canInstall: false, method: "manual", howTo: "Install the new release" });
    expect(v.text).toBe("This Hub was built from source. The newest release is 0.9.1.");
    expect(v.canUpdateNow).toBe(false);
  });

  it("reports a feed it couldn't read", () => {
    expect(view({ latest: undefined, available: false, checkError: "the update feed can't be reached: timeout" })).toMatchObject({ text: "Couldn't check for updates.", tone: "warn" });
    expect(view({ latest: undefined, available: false })).toMatchObject({ text: "Not checked yet." });
    expect(view({ current: "0.9.1", available: false, checkError: "x" }).detail).toBe("The last check didn't work: x");
  });

  it("names the work an update waits for", () => {
    expect(busyText([])).toBe("");
    expect(busyText(["provider write"])).toBe("a change is being saved to a mail provider");
    expect(busyText(["send", "provider write", "backup"])).toBe("a message is being sent, a change is being saved to a mail provider and a backup is being written");
  });
});
