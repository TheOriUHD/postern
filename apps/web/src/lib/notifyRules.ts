/**
 * Rules for announcing new mail, kept free of React and the DOM so they can be tested.
 */

export interface NotifyContext {
  /** Running inside the desktop app. */
  desktop: boolean;
  /** The window has keyboard focus (`document.hasFocus()`). */
  focused: boolean;
  /** The page is showing (`document.visibilityState === "visible"`). */
  visible: boolean;
  /** Notifications are turned on for this device. */
  enabled: boolean;
  /** The system will show one (always in the desktop app; browser permission "granted"). */
  permitted: boolean;
}

/**
 * How new mail is announced:
 * - "system": a system notification (with sound). In the desktop app whenever the window is
 *   not focused — on screen behind another app counts as away. In a browser only when the tab
 *   is hidden.
 * - "toast": a short notice inside the app, when the user can see it.
 * - "none": nobody is looking and notifications are off.
 */
export function notifyChannel(c: NotifyContext): "system" | "toast" | "none" {
  const away = c.desktop ? !c.focused : !c.visible;
  if (away && c.enabled && c.permitted) return "system";
  return c.visible ? "toast" : "none";
}

/**
 * One tag per message for system notifications, so a newer mail of the same conversation never
 * replaces an older one; the summary of a burst ("12 more new messages") has one fixed tag, so a
 * newer summary replaces the older. The service worker (public/sw.js) uses the same order, so a
 * push and the page's own notification replace each other.
 */
export function notificationTag(n: { id: string; messageId?: string; messageIdHeader?: string; count?: number }): string {
  if (n.count) return "summary";
  return n.messageIdHeader || n.messageId || n.id;
}

/** Notification sounds that ship with the app (public/sounds/*.wav). */
export const BUNDLED_SOUNDS = ["chime", "bell", "ping"] as const;

/**
 * What a mail notification sounds like on this device: nothing when the device's Sound is off or
 * the mailbox is set to None; a bundled sound the page plays itself; or the system's own sound.
 */
export function notificationSound(deviceSound: boolean, sound: string | undefined): "none" | "system" | (typeof BUNDLED_SOUNDS)[number] {
  if (!deviceSound || sound === "none") return "none";
  return (BUNDLED_SOUNDS as readonly string[]).includes(sound ?? "") ? (sound as (typeof BUNDLED_SOUNDS)[number]) : "system";
}

/** Window title: "(3) Sent · Postern" — unread count of the Inbox, then where the user is. */
export function windowTitle(o: { unread: number; place?: string; count?: (n: number) => string }): string {
  const n = o.unread > 0 ? `(${o.count ? o.count(o.unread) : o.unread}) ` : "";
  return o.place ? `${n}${o.place} · Postern` : `${n}Postern`;
}
