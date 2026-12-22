/**
 * The person's signing certificates (docs/dev/SMIME.md), as last heard from the server: the
 * composer and Settings read the same list. They are not part of the synced store, so the list
 * is fetched again whenever something that shows it opens.
 */
import type { MailClient } from "@postern/core";
import type { SmimeCertificate } from "@postern/protocol";
import { useCallback, useEffect, useSyncExternalStore } from "react";
import { useMC } from "../../app/session";

const NONE: SmimeCertificate[] = [];

interface Cache {
  list: SmimeCertificate[];
  listeners: Set<() => void>;
}

const caches = new WeakMap<MailClient, Cache>();

function cacheOf(mc: MailClient): Cache {
  let c = caches.get(mc);
  if (!c) caches.set(mc, (c = { list: NONE, listeners: new Set() }));
  return c;
}

/** What the server just said (also after adding, changing or removing one). */
export function rememberCertificates(mc: MailClient, list: SmimeCertificate[]): void {
  const c = cacheOf(mc);
  c.list = list;
  for (const l of [...c.listeners]) l();
}

export function useCertificates(): SmimeCertificate[] {
  const mc = useMC();
  const subscribe = useCallback(
    (l: () => void) => {
      const c = cacheOf(mc);
      c.listeners.add(l);
      return () => {
        c.listeners.delete(l);
      };
    },
    [mc],
  );
  const get = () => cacheOf(mc).list;
  useEffect(() => {
    // A server without signing, or one that can't be reached: keep what is known. Whoever
    // sends the message decides about signing anyway.
    mc.api.smime?.list().then(
      (r) => rememberCertificates(mc, r.certificates),
      () => undefined,
    );
  }, [mc]);
  return useSyncExternalStore(subscribe, get, get);
}

/** The certificate that signs mail from `email`. */
export function certificateFor(list: SmimeCertificate[], email: string | undefined): SmimeCertificate | undefined {
  const want = email?.toLowerCase();
  return want ? list.find((c) => c.emails.some((e) => e.toLowerCase() === want)) : undefined;
}
