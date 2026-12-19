import type { MailboxSound } from "@postern/protocol";
import { BUNDLED_SOUNDS } from "./notifyRules";

const cache = new Map<string, HTMLAudioElement>();

/**
 * Plays one of the bundled notification sounds (public/sounds). Browsers may refuse sound
 * before the first click on the page; that is ignored. "default" and "none" play nothing here
 * (the system plays its own sound with the notification).
 */
export function playSound(sound: MailboxSound | string | undefined): void {
  if (!sound || !(BUNDLED_SOUNDS as readonly string[]).includes(sound) || typeof Audio === "undefined") return;
  let a = cache.get(sound);
  if (!a) {
    a = new Audio(`/sounds/${sound}.wav`);
    a.preload = "auto";
    cache.set(sound, a);
  }
  try {
    a.currentTime = 0;
    void a.play()?.catch(() => undefined);
  } catch {
    // No audio on this device.
  }
}
