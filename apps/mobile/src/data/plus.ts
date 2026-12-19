import { plusStatusOrNull } from "@postern/core";
import type { PlusDeleteAccountRequest, PlusDeleteAccountResponse, PlusStatus } from "@postern/protocol";
import { useFocusEffect } from "expo-router";
import { useCallback, useMemo, useState } from "react";

import { useSession } from "./ClientProvider";
import { hubApi } from "./engine";

/** The last answer per Hub, so an offline moment doesn't hide the section that was there. */
const lastKnown = new Map<string, PlusStatus | null>();

function useHubSession() {
  const { state } = useSession();
  const session = state.status === "signedIn" && state.session.mode === "hub" ? state.session : null;
  const hubUrl = session?.hubUrl;
  const token = session?.token;
  const edgeHeaders = session?.edgeHeaders;
  // The Hub itself (not the in-app engine): Postern+ lives there.
  return useMemo(
    () => (hubUrl && token ? { hubUrl, api: hubApi({ mode: "hub", hubUrl, token, userId: "", deviceId: "", edgeHeaders }) } : null),
    [hubUrl, token, edgeHeaders],
  );
}

/**
 * Postern+ on this Hub: its status, or null on a self-hosted Hub (and in the demo). Asked again
 * whenever the screen comes into view; when the Hub can't be reached the last answer stays.
 */
export function usePlusStatus(): PlusStatus | null {
  const hub = useHubSession();
  const [status, setStatus] = useState<PlusStatus | null>(() => (hub ? (lastKnown.get(hub.hubUrl) ?? null) : null));

  useFocusEffect(
    useCallback(() => {
      if (!hub) {
        setStatus(null);
        return undefined;
      }
      setStatus(lastKnown.get(hub.hubUrl) ?? null);
      const controller = new AbortController();
      plusStatusOrNull(hub.api, controller.signal).then(
        (s) => {
          lastKnown.set(hub.hubUrl, s);
          if (!controller.signal.aborted) setStatus(s);
        },
        () => undefined, // offline or a passing error: keep what was known
      );
      return () => controller.abort();
    }, [hub]),
  );

  return status;
}

/** POST /api/v1/plus/delete-account on the Hub of this session. */
export function usePlusDeleteAccount(): (req: PlusDeleteAccountRequest) => Promise<PlusDeleteAccountResponse> {
  const hub = useHubSession();
  return useCallback(
    (req: PlusDeleteAccountRequest) => {
      if (!hub) return Promise.reject(new Error("Not signed in to a Hub."));
      return hub.api.plus.deleteAccount(req);
    },
    [hub],
  );
}
