import { MailClient, MemoryPersistence } from "@postern/core";
import { FakeHub } from "@postern/core/fake";

import { CLIENT_KIND } from "@/lib/device";

import { rnLifecycle } from "./rnLifecycle";

let current: FakeHub | null = null;

/**
 * Demo mode: core's in-memory FakeHub behind the same transport/socket
 * interfaces as a real Hub. Nothing touches the network and nothing persists
 * (MemoryPersistence), so the real cache is never mixed with sample data.
 */
export function createDemoClient(): MailClient {
  disposeDemo();
  current = new FakeHub({ latency: [60, 180], liveMail: true });
  return new MailClient({
    baseUrl: "https://demo.postern.invalid",
    client: CLIENT_KIND,
    auth: { kind: "bearer", token: "demo" },
    transport: current.transport,
    socketFactory: current.socketFactory,
    persistence: new MemoryPersistence(),
    lifecycle: rnLifecycle(),
  });
}

export function disposeDemo(): void {
  current?.dispose();
  current = null;
}
