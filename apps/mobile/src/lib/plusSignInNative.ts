import { ApiClient, isPlusCallback, PLUS_REDIRECT_URI, plusPortalUrl, type PlusClient } from "@postern/core";
import type { EdgeHeaders } from "@postern/protocol";
import * as SecureStore from "expo-secure-store";
import * as WebBrowser from "expo-web-browser";
import { useCallback, useEffect, useRef, useState } from "react";
import { Alert, Linking, Platform } from "react-native";

import { useSession } from "@/data/ClientProvider";
import { CLIENT_KIND, deviceName } from "@/lib/device";
import { devicePublicKey, toBase64Url } from "@/lib/deviceKeys";
import { haptic } from "@/lib/haptics";
import { createPkce } from "@/lib/pkce";
import { getLanguage, t } from "@/lib/i18n";
import {
  deliverPlusCallback,
  resumePlusSignIn,
  runPlusSignIn,
  type PendingPlusSignIn,
  type PlusPendingStore,
  type PlusRedeemDeps,
  type PlusSignInFailure,
  type PlusSignInOutcome,
} from "@/lib/plusSignIn";

/** The Postern+ portal: EXPO_PUBLIC_POSTERN_PLUS_URL in development builds, else the real one. */
export function plusPortal(): string {
  return plusPortalUrl(process.env.EXPO_PUBLIC_POSTERN_PLUS_URL);
}

const PENDING_KEY = "postern.plusSignIn.pending.v1";
const STORE_OPTIONS: SecureStore.SecureStoreOptions = { keychainAccessible: SecureStore.AFTER_FIRST_UNLOCK_THIS_DEVICE_ONLY };

const pendingStore: PlusPendingStore = {
  save: (p) => SecureStore.setItemAsync(PENDING_KEY, JSON.stringify(p), STORE_OPTIONS),
  async load() {
    const raw = await SecureStore.getItemAsync(PENDING_KEY, STORE_OPTIONS);
    if (!raw) return null;
    const p = JSON.parse(raw) as Partial<PendingPlusSignIn>;
    return typeof p.state === "string" && typeof p.verifier === "string" && typeof p.portal === "string" && typeof p.startedAt === "number"
      ? (p as PendingPlusSignIn)
      : null;
  },
  clear: () => SecureStore.deleteItemAsync(PENDING_KEY, STORE_OPTIONS),
};

const redeemDeps: PlusRedeemDeps = {
  redeem: (hub, code, verifier, edgeHeaders) =>
    new ApiClient({ baseUrl: hub, client: CLIENT_KIND, auth: { kind: "bearer", token: null }, getRetries: 0, edgeHeaders }).auth.appToken({
      code,
      codeVerifier: verifier,
    }),
};

async function openBrowser(url: string) {
  // Not ephemeral: a sign-in the browser already holds for Postern+ is used again.
  const result = await WebBrowser.openAuthSessionAsync(url, PLUS_REDIRECT_URI, { preferEphemeralSession: false, showInRecents: true });
  return result.type === "success" ? ({ kind: "callback", url: result.url } as const) : ({ kind: "closed" } as const);
}

/** Title and detail for a failed sign-in. */
export function plusFailureText(f: PlusSignInFailure): { title: string; detail: string } {
  switch (f.kind) {
    case "denied":
      return { title: t("Anmeldung abgebrochen"), detail: t("Du hast Postern auf diesem Gerät nicht zugelassen. Du kannst dich jederzeit erneut anmelden.") };
    case "stateMismatch":
      return { title: t("Anmeldung nicht abgeschlossen"), detail: t("Die Antwort aus dem Browser passt nicht zu dieser Anfrage. Versuch es noch einmal.") };
    case "badHub":
      return { title: t("Anmeldung nicht abgeschlossen"), detail: t("Die Anmeldung verweist auf einen unbekannten Hub. Versuch es noch einmal.") };
    case "expired":
      return { title: t("Anmeldung nicht abgeschlossen"), detail: t("Diese Anmeldung ist abgelaufen. Starte sie noch einmal in der App.") };
    case "offline":
      return { title: t("Postern+ ist nicht erreichbar"), detail: t("Prüf deine Internetverbindung und versuch es noch einmal.") };
    case "timeout":
      return { title: t("Anmeldung nicht abgeschlossen"), detail: t("Der Browser hat nicht rechtzeitig geantwortet. Versuch es noch einmal.") };
    case "other":
      return { title: t("Anmeldung nicht abgeschlossen"), detail: f.message?.trim() || t("Versuch es noch einmal.") };
  }
}

export type PlusSignInPhase = "idle" | "waiting" | "settingUp";

/**
 * The "Continue with Postern+" button's state: start / cancel the browser sign-in, and finish one
 * whose callback reached the app through a link (`handleCallback`). Ends signed in and unlocked
 * through the same path as a Hub's own app-login (useSession().signIn).
 */
export function usePlusSignIn() {
  const { signIn } = useSession();
  const [phase, setPhase] = useState<PlusSignInPhase>("idle");
  const abort = useRef<AbortController | null>(null);
  const mounted = useRef(true);

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  const finish = useCallback(
    async (outcome: PlusSignInOutcome) => {
      if (outcome.kind === "cancelled") {
        if (mounted.current) setPhase("idle");
        return;
      }
      if (outcome.kind === "failed") {
        if (mounted.current) setPhase("idle");
        haptic.error();
        const { title, detail } = plusFailureText(outcome.failure);
        Alert.alert(title, detail);
        return;
      }
      haptic.success();
      if (mounted.current) setPhase("settingUp");
      const edgeHeaders: EdgeHeaders | undefined = outcome.auth.edgeHeaders ?? outcome.edgeHeaders ?? undefined;
      try {
        await signIn(outcome.hub, { ...outcome.auth, edgeHeaders });
      } catch (err) {
        if (mounted.current) setPhase("idle");
        haptic.error();
        const { title, detail } = plusFailureText({ kind: "other", message: err instanceof Error ? err.message : undefined });
        Alert.alert(title, detail);
      }
    },
    [signIn],
  );

  const start = useCallback(async () => {
    if (abort.current) return;
    const controller = new AbortController();
    abort.current = controller;
    setPhase("waiting");
    // Android hands the callback to the app as a link once the browser has let go of it.
    const sub = Linking.addEventListener("url", ({ url }) => {
      if (isPlusCallback(url)) deliverPlusCallback(url);
    });
    let outcome: PlusSignInOutcome;
    try {
      outcome = await runPlusSignIn(
        {
          ...redeemDeps,
          portal: plusPortal(),
          client: CLIENT_KIND as PlusClient,
          deviceName: deviceName(),
          lang: getLanguage(),
          createPkce,
          devicePublicKey: async () => {
            const key = await devicePublicKey();
            return key ? toBase64Url(key) : undefined;
          },
          openBrowser,
          closedBrowserCancels: Platform.OS === "ios",
          pending: pendingStore,
        },
        controller.signal,
      );
    } finally {
      sub.remove();
      abort.current = null;
    }
    await finish(outcome);
  }, [finish]);

  const cancel = useCallback(() => {
    abort.current?.abort();
    // iOS closes its sheet; on Android the browser is a separate task the user leaves themselves.
    try {
      WebBrowser.dismissAuthSession();
    } catch {
      /* nothing open */
    }
  }, []);

  /** A `postern://plus-callback…` link that opened the app (through the router). */
  const handleCallback = useCallback(
    async (url: string) => {
      if (!isPlusCallback(url) || deliverPlusCallback(url)) return;
      const outcome = await resumePlusSignIn(url, { ...redeemDeps, pending: pendingStore });
      if (outcome) await finish(outcome);
    },
    [finish],
  );

  return { phase, start, cancel, handleCallback };
}
