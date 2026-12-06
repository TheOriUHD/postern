import type { Device } from "@postern/protocol";
import { describe, expect, it } from "vitest";
import { withCompanionsBelow } from "../src/lib/devices";

const dev = (id: string, over: Partial<Device> = {}): Device =>
  ({ id, name: id, client: "ios", platform: "", createdAt: "", lastSeenAt: "", current: false, pushEnabled: false, ...over }) as Device;

describe("withCompanionsBelow", () => {
  it("puts a watch right below its phone and keeps the rest in order", () => {
    const list = [dev("watch", { client: "watchos", parentId: "phone" }), dev("mac", { client: "desktop" }), dev("phone"), dev("web", { client: "web" })];
    expect(withCompanionsBelow(list).map((d) => d.id)).toEqual(["mac", "phone", "watch", "web"]);
  });

  it("keeps a watch whose phone isn't listed", () => {
    const list = [dev("web", { client: "web" }), dev("watch", { client: "watchos", parentId: "gone" })];
    expect(withCompanionsBelow(list).map((d) => d.id)).toEqual(["web", "watch"]);
  });
});
