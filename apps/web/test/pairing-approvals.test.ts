// @vitest-environment jsdom
import { ApiError, type PairingRequest } from "@postern/core";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

type Handler = (v: unknown) => void;
const env = vi.hoisted(() => ({
  handlers: new Map<string, (v: unknown) => void>(),
  approve: vi.fn(),
  deny: vi.fn(),
  toast: Object.assign(vi.fn(), { error: vi.fn() }),
}));

vi.mock("sonner", () => ({ toast: env.toast }));
vi.mock("../src/app/client", () => ({ desktop: null, windowFocused: () => true }));
vi.mock("../src/app/session", () => ({
  useMC: () => mc,
}));
vi.mock("../src/components/ui", () => ({
  Dialog: ({ open, children, footer }: { open: boolean; children?: ReactNode; footer?: ReactNode }) =>
    open ? createElement("div", { role: "dialog" }, children, footer) : null,
}));

const mc = {
  sync: { events: { on: (name: string, h: Handler) => (env.handlers.set(name, h), () => env.handlers.delete(name)) } },
  api: { pairing: { approve: env.approve, deny: env.deny } },
  zeroAccess: { accountKeyForDevice: async () => undefined },
};

import { PairingApprovals } from "../src/features/notify";

const req: PairingRequest = {
  claimId: "c1",
  deviceName: "Phone",
  client: "ios",
  expiresAt: new Date(Date.now() + 60_000).toISOString(),
} as PairingRequest;

const show = () => {
  render(createElement(PairingApprovals));
  act(() => env.handlers.get("pairingRequest")!(req));
  expect(screen.queryByRole("dialog")).not.toBeNull();
};

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("PairingApprovals", () => {
  it("keeps the request open for a retry when approving fails", async () => {
    env.approve.mockRejectedValueOnce(new ApiError(502, "gateway", "Hub unavailable"));
    show();
    await act(async () => fireEvent.click(screen.getByText("Approve")));
    expect(env.toast.error).toHaveBeenCalled();
    expect(screen.queryByRole("dialog")).not.toBeNull();
    env.approve.mockResolvedValueOnce(undefined);
    await act(async () => fireEvent.click(screen.getByText("Approve")));
    expect(env.approve).toHaveBeenCalledTimes(2);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("keeps the request open when denying fails on the network", async () => {
    env.deny.mockRejectedValueOnce(new ApiError(0, "network", "Failed to fetch"));
    show();
    await act(async () => fireEvent.click(screen.getByText("Deny")));
    expect(env.toast.error).toHaveBeenCalled();
    expect(screen.queryByRole("dialog")).not.toBeNull();
  });

  it("closes once answered elsewhere", async () => {
    env.approve.mockRejectedValueOnce(new ApiError(409, "conflict", "Already answered"));
    show();
    await act(async () => fireEvent.click(screen.getByText("Approve")));
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});
