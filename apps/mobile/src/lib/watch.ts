import { ApiClient, ApiError, type PairingRequest } from "@postern/core";
import type { AuthResult } from "@postern/protocol";
import * as Crypto from "expo-crypto";

import { getPrefs, setPrefs } from "@/data/prefs";
import { HUB_AWAY } from "@/lib/copy";
import { t } from "@/lib/i18n";
import type { StoredSession } from "@/lib/session";

import * as WatchLink from "../../modules/watch-link";

/**
 * The Apple Watch app (apps/watch) talks to the Hub itself, with a device sign-in of its own that
 * shows as "Apple Watch" in Settings → Devices and can be signed out there like any other.
 *
 * The phone asks its Hub for that sign-in with its own session (POST /devices/current/companions):
 * the watch becomes a companion of this phone ("watchos"), never trusted with mailbox credentials,
 * and signed out by the Hub together with the phone. A Hub without that route (0.7.x answers 404)
 * gets the ordinary pairing flow instead, with the phone playing both sides: it asks for a pairing
 * code, claims it as the watch ("ios"), approves the claim and collects the watch's token.
 *
 * The token goes to the watch over WatchConnectivity (modules/watch-link) and lives in the watch's
 * keychain only; the phone keeps just the watch's device id, to sign it out again.
 */
type HubSession = Extract<StoredSession, { mode: "hub" }>;

export const WATCH_DEVICE_NAME = "Apple Watch";

export class WatchSetupError extends Error {
  constructor(
    readonly reason: "unsupported" | "noWatch" | "noApp" | "hub" | "notDelivered",
    message: string,
  ) {
    super(message);
    this.name = "WatchSetupError";
  }
}

/**
 * The pairing this phone is doing for its watch right now. The Hub tells every signed-in device
 * about a new claim (WS `pairing.request`); this phone must not ask its user to approve its own.
 */
let ownPairing: { code: string; claimId?: string; until: number } | null = null;

/** True for the `pairing.request` this phone caused itself while setting up its watch. */
export function isOwnWatchPairing(req: PairingRequest): boolean {
  const own = ownPairing;
  if (!own || Date.now() > own.until) return false;
  if (req.code) return req.code === own.code;
  if (own.claimId) return req.claimId === own.claimId;
  // Hubs before 0.6.3 send no code: a watch claim while this phone is pairing one is ours.
  return req.deviceName === WATCH_DEVICE_NAME;
}

function hubApi(session: HubSession, withToken = true): ApiClient {
  return new ApiClient({
    baseUrl: session.hubUrl,
    client: "ios",
    auth: { kind: "bearer", token: withToken ? session.token : null },
    getRetries: 0,
    edgeHeaders: session.edgeHeaders,
  });
}

/** The watch's own sign-in: a companion of this phone, or (older Hubs) a paired device. */
async function signInWatch(session: HubSession, api: ApiClient): Promise<AuthResult> {
  try {
    const auth = await api.devices.createCompanion({ client: "watchos", deviceName: WATCH_DEVICE_NAME });
    if (auth.token) return auth;
  } catch (err) {
    // 404/405: a Hub from before companion devices. Anything else is a real answer.
    if (!(err instanceof ApiError) || (err.status !== 404 && err.status !== 405)) throw err;
  }
  return pairWatch(session, api);
}

/** Hubs before companion devices: the pairing flow, with this phone on both sides. */
async function pairWatch(session: HubSession, api: ApiClient): Promise<AuthResult> {
  try {
    const { code } = await api.pairing.create();
    ownPairing = { code, until: Date.now() + 60_000 };
    const claim = await hubApi(session, false).pairing.claim({ code, client: "ios", deviceName: WATCH_DEVICE_NAME });
    ownPairing = { ...ownPairing, claimId: claim.claimId };
    await api.pairing.approve(claim.claimId);
    for (let i = 0; ; i++) {
      const s = await api.pairing.status(claim.claimId, claim.pollToken);
      if (s.status === "approved" && s.auth?.token) return s.auth;
      if (s.status !== "pending" || i >= 10) throw new WatchSetupError("hub", t("Your Hub didn't finish the sign-in for the watch. Try again."));
      await new Promise((r) => setTimeout(r, 500));
    }
  } finally {
    // The Hub's announcement of the claim may come a moment after the claim itself.
    if (ownPairing) ownPairing.until = Date.now() + 15_000;
  }
}

export function watchStatus(): WatchLink.WatchStatus {
  return WatchLink.watchStatus();
}

/** Why the watch can't be connected now, in words; null when it can. */
export function watchProblem(status: WatchLink.WatchStatus = WatchLink.watchStatus()): string | null {
  if (!status.supported) return t("This iPhone can't connect to an Apple Watch.");
  if (!status.paired) return t("No Apple Watch is paired with this iPhone.");
  if (!status.appInstalled) return t("Install Postern on your Apple Watch first: open the Watch app on this iPhone, then Available Apps.");
  return null;
}

/**
 * Signs the paired watch in to this phone's Hub with a device sign-in of its own and hands it over.
 * Resolves with the watch's device id. A watch connected before is signed out first.
 */
export async function connectWatch(session: HubSession): Promise<{ deviceId: string; delivery: WatchLink.Delivery }> {
  const problem = watchProblem();
  if (problem) throw new WatchSetupError(watchStatus().supported ? (watchStatus().paired ? "noApp" : "noWatch") : "unsupported", problem);

  const api = hubApi(session);
  const previous = getPrefs().watchDeviceId;
  if (previous) await api.devices.revoke(previous).catch(() => undefined);

  let auth: AuthResult;
  try {
    auth = await signInWatch(session, api);
  } catch (err) {
    if (err instanceof WatchSetupError) throw err;
    const reason = err instanceof ApiError && err.isNetwork ? HUB_AWAY : t("Your Hub didn't allow a sign-in for the watch.");
    throw new WatchSetupError("hub", reason);
  }
  const deviceId = auth.device.id;
  const token = auth.token!;

  // The phone's state names the new watch device before the token goes out: the watch drops an
  // older sign-in when it sees another device named there, never the new one.
  setPrefs({ watchDeviceId: deviceId });
  publishPhoneState(session);
  const delivery = await WatchLink.sendCredentials({
    hubUrl: session.hubUrl,
    token,
    edgeHeaders: auth.edgeHeaders ?? session.edgeHeaders ?? undefined,
    deviceId,
    setupId: Crypto.randomUUID(),
    userName: auth.user.name,
    userEmail: auth.user.email,
    hubName: session.hubName,
  }).catch(() => "unavailable" as const);
  if (delivery === "unavailable") {
    await api.devices.revoke(deviceId).catch(() => undefined);
    setPrefs({ watchDeviceId: null });
    publishPhoneState(session);
    throw new WatchSetupError("notDelivered", t("The watch couldn't be reached. Open Postern on your Apple Watch and try again."));
  }
  return { deviceId, delivery };
}

/** Signs the watch out: its device sign-in is revoked at the Hub and the watch forgets its token. */
export async function disconnectWatch(session: HubSession | null): Promise<void> {
  const deviceId = getPrefs().watchDeviceId;
  if (session && deviceId) {
    // Bounded: signing out must not wait half a minute for a Hub that is away.
    const revoke = hubApi(session).devices.revoke(deviceId).catch(() => undefined);
    await Promise.race([revoke, new Promise((r) => setTimeout(r, 5000))]);
  }
  await WatchLink.sendSignOut(deviceId).catch(() => undefined);
  setPrefs({ watchDeviceId: null });
  if (session) publishPhoneState(session);
}

/**
 * What the watch should know about this phone while it isn't set up (application context), and the
 * Hub its relayed requests may go to. Called when the session changes.
 */
export function publishPhoneState(session: StoredSession | null): void {
  const hub = session?.mode === "hub" ? session : null;
  WatchLink.setRelayOrigin(hub ? hub.hubUrl : null);
  WatchLink.updatePhoneState({
    signedIn: Boolean(hub),
    hubName: hub?.hubName,
    watchDeviceId: hub ? (getPrefs().watchDeviceId ?? undefined) : undefined,
  });
}

export const onWatchSetupRequest = WatchLink.onSetupRequest;
