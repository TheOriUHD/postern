import { isFreemailDomain, siteDomainOf } from "@postern/core";
import * as Contacts from "expo-contacts/legacy";
import { useSyncExternalStore } from "react";

/**
 * Pictures for senders, in this order:
 *  1. the photo of a contact on this device with that email address (needs contacts access;
 *     photos and addresses never leave the device),
 *  2. the icon of the sender's domain for companies (amazon.de, github.com …), from DuckDuckGo's
 *     icon service: only the domain name is sent, the sender is never contacted,
 *  3. nothing: the avatar shows initials.
 */
export type SenderPicture = { kind: "contact" | "site"; uri: string };

let photos = new Map<string, string>();
let version = 0;
const listeners = new Set<() => void>();

function publish(next: Map<string, string>): void {
  photos = next;
  version++;
  listeners.forEach((l) => l());
}

/** Reads contact photos if access was already granted. Never prompts. */
export async function loadContactPhotos(): Promise<boolean> {
  try {
    const perm = await Contacts.getPermissionsAsync();
    if (!perm.granted) return false;
    const { data } = await Contacts.getContactsAsync({ fields: [Contacts.Fields.Emails, Contacts.Fields.Image] });
    const next = new Map<string, string>();
    for (const c of data) {
      const uri = c.imageAvailable ? c.image?.uri : undefined;
      if (!uri) continue;
      for (const e of c.emails ?? []) {
        const email = e.email?.trim().toLowerCase();
        if (email && !next.has(email)) next.set(email, uri);
      }
    }
    publish(next);
    return true;
  } catch {
    return false;
  }
}

/** Asks the system for contacts access (its one-time question), then loads the photos. */
export async function askForContactPhotos(): Promise<boolean> {
  try {
    const perm = await Contacts.requestPermissionsAsync();
    if (!perm.granted) return false;
  } catch {
    return false;
  }
  return loadContactPhotos();
}

export async function contactPhotosState(): Promise<"granted" | "denied" | "undetermined"> {
  try {
    const perm = await Contacts.getPermissionsAsync();
    return perm.granted ? "granted" : perm.canAskAgain && perm.status === "undetermined" ? "undetermined" : "denied";
  } catch {
    return "denied";
  }
}

export function forgetContactPhotos(): void {
  if (photos.size) publish(new Map());
}

let siteIcons = true;

/** Demo mode has made-up senders: looking their domains up would show a stranger's logo. */
export function setSiteIcons(on: boolean): void {
  if (siteIcons === on) return;
  siteIcons = on;
  publish(photos);
}

function siteIcon(email: string): string | null {
  if (!siteIcons) return null;
  const site = siteDomainOf(email);
  if (!site || !site.includes(".") || isFreemailDomain(site) || !/^[a-z0-9.-]+$/.test(site)) return null;
  return `https://icons.duckduckgo.com/ip3/${site}.ico`;
}

export function pictureFor(email: string | undefined): SenderPicture | null {
  const e = email?.trim().toLowerCase();
  if (!e) return null;
  const photo = photos.get(e);
  if (photo) return { kind: "contact", uri: photo };
  const icon = siteIcon(e);
  return icon ? { kind: "site", uri: icon } : null;
}

/** The picture for a sender; re-renders when contact photos were (re)loaded. */
export function useSenderPicture(email: string | undefined): SenderPicture | null {
  useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => version,
  );
  return pictureFor(email);
}
