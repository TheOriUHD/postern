import { requireOptionalNativeModule, type EventSubscription } from "expo";

/**
 * The iPhone side of the Postern Apple Watch app (WatchConnectivity). Native code:
 * ios/WatchLinkHub.swift; message formats: apps/watch/PosternWatchKit/Sources/PosternWatchKit/WatchLink.swift.
 *
 * Optional at runtime: Android, Expo Go and builds without the module report `supported: false`.
 */
export interface WatchStatus {
  supported: boolean;
  activated: boolean;
  paired: boolean;
  appInstalled: boolean;
  reachable: boolean;
}

/** What the watch stores to talk to the Hub on its own. */
export interface WatchCredentials {
  hubUrl: string;
  token: string;
  edgeHeaders?: Record<string, string>;
  deviceId: string;
  setupId: string;
  userName?: string;
  userEmail?: string;
  hubName?: string;
}

export interface PhoneState {
  signedIn: boolean;
  hubName?: string;
  /** The watch device this phone handed a sign-in to (and has not signed out). */
  watchDeviceId?: string;
}

export type Delivery = "delivered" | "queued" | "unavailable";

interface NativeWatchLink {
  status(): WatchStatus;
  setRelayOrigin(origin: string): void;
  sendCredentials(json: string): Promise<Delivery>;
  sendSignOut(deviceId: string): Promise<Delivery>;
  updatePhoneState(json: string): void;
  addListener(event: "onSetupRequest", listener: (e: { watchName: string }) => void): EventSubscription;
}

const native = requireOptionalNativeModule<NativeWatchLink>("WatchLink");

const NONE: WatchStatus = { supported: false, activated: false, paired: false, appInstalled: false, reachable: false };

export function watchStatus(): WatchStatus {
  try {
    return native?.status() ?? NONE;
  } catch {
    return NONE;
  }
}

export function setRelayOrigin(origin: string | null): void {
  native?.setRelayOrigin(origin ?? "");
}

export async function sendCredentials(c: WatchCredentials): Promise<Delivery> {
  if (!native) return "unavailable";
  return native.sendCredentials(JSON.stringify(c));
}

export async function sendSignOut(deviceId: string | null): Promise<Delivery> {
  if (!native) return "unavailable";
  return native.sendSignOut(deviceId ?? "");
}

export function updatePhoneState(state: PhoneState): void {
  try {
    native?.updatePhoneState(JSON.stringify(state));
  } catch {
    /* no watch */
  }
}

/** A watch asked to be set up (its "Connect" button). Also delivers one that came before JS listened. */
export function onSetupRequest(listener: (e: { watchName: string }) => void): () => void {
  if (!native) return () => undefined;
  const sub = native.addListener("onSetupRequest", listener);
  return () => sub.remove();
}
