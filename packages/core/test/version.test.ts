import { describe, expect, it } from "vitest";
import { compareVersions, hubIsOlderThan, isVersion } from "../src/util/version";

describe("versions", () => {
  it("orders by semver precedence, as the Hub does", () => {
    const order = ["0.8.0", "0.9.0-alpha", "0.9.0-alpha.1", "0.9.0-alpha.beta", "0.9.0-beta", "0.9.0-beta.2", "0.9.0-beta.11", "0.9.0-rc.1", "0.9.0", "0.9.1", "0.10.0", "1.0.0"];
    for (let i = 0; i < order.length; i++)
      for (let j = 0; j < order.length; j++) expect(compareVersions(order[i]!, order[j]!)).toBe(Math.sign(i - j));
    expect(compareVersions("v1.2.3", "1.2.3+build")).toBe(0);
  });

  it("tells when the Hub is older than an app needs", () => {
    expect(hubIsOlderThan("0.8.0", "0.9.0")).toBe(true);
    expect(hubIsOlderThan("0.9.0", "0.9.0")).toBe(false);
    expect(hubIsOlderThan("0.9.1-beta.1", "0.9.1")).toBe(true);
    expect(hubIsOlderThan("1.0.0", "0.9.0")).toBe(false);
    // A Hub built from source can't be judged.
    expect(hubIsOlderThan("dev", "0.9.0")).toBe(false);
    expect(hubIsOlderThan(undefined, "0.9.0")).toBe(false);
    expect(isVersion("dev")).toBe(false);
    expect(isVersion("0.0.0-docker")).toBe(true);
  });
});
