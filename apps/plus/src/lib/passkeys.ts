/** Passkeys (WebAuthn) through @simplewebauthn/browser. */
import {
  browserSupportsWebAuthn,
  startAuthentication,
  startRegistration,
  WebAuthnError,
  type AuthenticationResponseJSON,
  type PublicKeyCredentialCreationOptionsJSON,
  type PublicKeyCredentialRequestOptionsJSON,
  type RegistrationResponseJSON,
} from "@simplewebauthn/browser";
import { t } from "./i18n";

export function passkeysSupported(): boolean {
  try {
    return browserSupportsWebAuthn();
  } catch {
    return false;
  }
}

/** Some WebAuthn servers wrap the options in {publicKey: …}; take either shape. */
function unwrap<T>(options: unknown): T {
  const o = options as { publicKey?: unknown } | null;
  return (o && typeof o === "object" && "publicKey" in o && o.publicKey ? o.publicKey : options) as T;
}

export async function signInWithPasskey(options: unknown): Promise<AuthenticationResponseJSON> {
  return startAuthentication({ optionsJSON: unwrap<PublicKeyCredentialRequestOptionsJSON>(options) });
}

export async function registerPasskey(options: unknown): Promise<RegistrationResponseJSON> {
  return startRegistration({ optionsJSON: unwrap<PublicKeyCredentialCreationOptionsJSON>(options) });
}

/** The person closed the browser's passkey sheet: not an error worth showing. */
export function passkeyCancelled(e: unknown): boolean {
  if (e instanceof WebAuthnError) return e.code === "ERROR_CEREMONY_ABORTED" || (e.cause instanceof DOMException && e.cause.name === "NotAllowedError");
  return e instanceof DOMException && (e.name === "NotAllowedError" || e.name === "AbortError");
}

export function passkeyErrorText(e: unknown): string {
  if (e instanceof WebAuthnError && e.code === "ERROR_AUTHENTICATOR_PREVIOUSLY_REGISTERED") return t("This passkey is already registered.");
  return t("The passkey didn't work. Try again or use your password.");
}

/** A default name for a new passkey: the browser and system. */
export function defaultPasskeyName(ua: string = navigator.userAgent): string {
  const browser = /Edg\//.test(ua) ? "Edge" : /Firefox\//.test(ua) ? "Firefox" : /Chrome\//.test(ua) ? "Chrome" : /Safari\//.test(ua) ? "Safari" : "";
  const os = /iPhone|iPad/.test(ua) ? "iOS" : /Mac OS X/.test(ua) ? "macOS" : /Windows/.test(ua) ? "Windows" : /Android/.test(ua) ? "Android" : /Linux/.test(ua) ? "Linux" : "";
  if (browser && os) return t("{browser} on {os}", { browser, os });
  return browser || os || t("Passkey");
}
