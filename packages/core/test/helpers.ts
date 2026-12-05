import type { ThreadListQuery } from "@postern/protocol";
import { ApiClient } from "../src/api";
import { MailClient, type MailClientOptions } from "../src/client";
import { FakeHub, type FakeHubOptions } from "../src/fake";
import { EntityStore } from "../src/store";

export function setup(opts: FakeHubOptions = {}, clientOpts: Partial<MailClientOptions> = {}) {
  const hub = new FakeHub({ start: "signedIn", ...opts });
  const client = new MailClient({ client: "web", transport: hub.transport, socketFactory: hub.socketFactory, lifecycle: null, ...clientOpts });
  return { hub, client, api: client.api, store: client.store };
}

export function apiFor(hub: FakeHub) {
  return new ApiClient({ client: "web", transport: hub.transport });
}

export function newStore() {
  return new EntityStore();
}

/** Wait until `cond` is true (polling microtasks + timers). */
export async function until(cond: () => boolean, timeoutMs = 2000): Promise<void> {
  const start = Date.now();
  while (!cond()) {
    if (Date.now() - start > timeoutMs) throw new Error("until: timed out");
    await new Promise((r) => setTimeout(r, 5));
  }
}

export const flush = () => new Promise((r) => setTimeout(r, 0));

export const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

/** Failed GETs answer at once instead of after two retries with backoff. */
export function noRetries(client: MailClient): void {
  (client.api as unknown as { getRetries: number }).getRetries = 0;
}

/** GET /threads requests seen by the hub, optionally only those with / without a cursor. */
export function listRequests(hub: FakeHub, kind?: "head" | "page"): number {
  return hub.requests.filter((r) => r.path === "/threads" && (kind === undefined || (kind === "page") === /(^|&)cursor=/.test(r.query ?? ""))).length;
}

/** Subscribe, wait for the first page, then load more until `rows` are loaded (or the list ends). */
export async function loadRows(client: MailClient, query: ThreadListQuery, rows: number): Promise<() => void> {
  const unsub = client.cache.subscribe(query, () => undefined);
  await until(() => client.cache.getState(query).loaded);
  while (client.cache.getState(query).ids.length < rows && client.cache.getState(query).nextCursor) {
    await client.cache.loadMore(query);
  }
  return unsub;
}
