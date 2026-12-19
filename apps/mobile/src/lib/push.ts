import { ApiError, isHubUnreachableError, userMessage, type MailClient } from "@postern/core";
import type { ThreadLookup } from "@postern/protocol";
import Constants, { ExecutionEnvironment } from "expo-constants";
import * as Notifications from "expo-notifications";
import { AndroidImportance, AndroidNotificationVisibility, IosAuthorizationStatus } from "expo-notifications";
import { useCallback, useEffect, useState } from "react";
import { AppState, Platform } from "react-native";

import { withSystemPrompt } from "@/data/lockState";
import { t } from "@/lib/i18n";
import { DEFAULT_ACCENT } from "@/theme/colors";

export const MAIL_CHANNEL = "mail";

export async function ensureAndroidChannel(): Promise<void> {
  if (Platform.OS !== "android") return;
  await Notifications.setNotificationChannelAsync(MAIL_CHANNEL, {
    name: t("New mail"),
    importance: AndroidImportance.HIGH,
    vibrationPattern: [0, 200, 120, 200],
    lightColor: DEFAULT_ACCENT,
    lockscreenVisibility: AndroidNotificationVisibility.PRIVATE,
    showBadge: true,
  });
}

export const isExpoGo = Constants.executionEnvironment === ExecutionEnvironment.StoreClient;

/**
 * What the system says about notifications for this app:
 * - "undetermined": never asked — asking shows the system's question;
 * - "denied": the user said no — only the Settings app can change it;
 * - "granted": allowed (including iOS "deliver quietly").
 */
export type PushPermission = "granted" | "denied" | "undetermined";

function permissionOf(perm: Notifications.NotificationPermissionsStatus): PushPermission {
  const ios = perm.ios?.status;
  if (perm.granted || ios === IosAuthorizationStatus.PROVISIONAL || ios === IosAuthorizationStatus.EPHEMERAL) return "granted";
  return perm.canAskAgain ? "undetermined" : "denied";
}

export async function pushPermission(): Promise<PushPermission> {
  try {
    return permissionOf(await Notifications.getPermissionsAsync());
  } catch {
    return "undetermined";
  }
}

/**
 * The system's notification permission, kept current: read on mount and again
 * whenever the app returns to the foreground (the user may have changed it in
 * the Settings app). null until the first read.
 */
export function usePushPermission(): [PushPermission | null, () => Promise<PushPermission>] {
  const [permission, setPermission] = useState<PushPermission | null>(null);
  const refresh = useCallback(async () => {
    const next = await pushPermission();
    setPermission(next);
    return next;
  }, []);
  useEffect(() => {
    let cancelled = false;
    void pushPermission().then((next) => {
      if (!cancelled) setPermission(next);
    });
    const sub = AppState.addEventListener("change", (state) => {
      if (state === "active") void refresh();
    });
    return () => {
      cancelled = true;
      sub.remove();
    };
  }, [refresh]);
  return [permission, refresh];
}

export type PushResult = { ok: true } | { ok: false; reason: "denied" | "unsupported" | "offline" | "error"; message: string };

/**
 * Makes sure this device gets notifications: asks the system for permission
 * (only with `prompt: true`, and only if it was never asked), gets the device's
 * push token and registers it with the Hub. Notification content only passes
 * through Apple or Google when previews are turned on.
 */
/** The token each signed-in client last registered with its Hub: the same token is not sent again. */
const registered = new WeakMap<MailClient, string>();

/**
 * Registers a device push token with the Hub, once per token. The system hands out the token
 * again on every `getDevicePushTokenAsync` call and announces it to token listeners, so without
 * this check "register on a new token" turns into an endless loop of requests.
 */
export async function registerPushToken(client: MailClient, token: string): Promise<void> {
  if (!token || registered.get(client) === token) return;
  registered.set(client, token);
  try {
    await client.api.devices.registerPush({ kind: "relay", platform: Platform.OS === "android" ? "android" : "ios", token });
  } catch (err) {
    if (registered.get(client) === token) registered.delete(client); // try again next time
    throw err;
  }
}

export async function enablePush(client: MailClient, opts: { prompt: boolean }): Promise<PushResult> {
  try {
    await ensureAndroidChannel();
    let perm = await Notifications.getPermissionsAsync();
    if (permissionOf(perm) === "undetermined" && opts.prompt) {
      perm = await withSystemPrompt(() =>
        Notifications.requestPermissionsAsync({
          ios: { allowAlert: true, allowBadge: true, allowSound: true },
        }),
      );
    }
    if (permissionOf(perm) !== "granted") {
      return { ok: false, reason: "denied", message: t("Notifications are turned off for Postern in the Settings app.") };
    }
    if (Platform.OS === "android" && isExpoGo) {
      return { ok: false, reason: "unsupported", message: t("Notifications need the installed Postern app; they don't work in Expo Go on Android.") };
    }
    const token = await Notifications.getDevicePushTokenAsync();
    await registerPushToken(client, String(token.data));
    return { ok: true };
  } catch (err) {
    if (err instanceof ApiError && err.code === "not_configured") {
      return { ok: false, reason: "unsupported", message: t("Your Hub isn't set up to send notifications yet. Whoever runs it can turn that on in the Hub's settings.") };
    }
    if (isHubUnreachableError(err) || (err instanceof ApiError && err.isNetwork)) {
      return { ok: false, reason: "offline", message: t("Notifications will be turned on as soon as your Hub can be reached.") };
    }
    return { ok: false, reason: "error", message: userMessage(err, t("Notifications couldn't be turned on. Try again.")) };
  }
}

export async function disablePush(client: MailClient): Promise<void> {
  registered.delete(client);
  await client.api.devices.unregisterPush();
}

/** A key from a tapped notification (relay payload keys may sit in data or the raw APNs/FCM payload). */
function notificationField(n: Notifications.Notification, key: string): string | undefined {
  const data = (n.request.content.data ?? {}) as Record<string, unknown>;
  const trigger = n.request.trigger as { payload?: Record<string, unknown>; remoteMessage?: { data?: Record<string, unknown> } } | null;
  const candidates = [
    data[key],
    (data.body as Record<string, unknown> | undefined)?.[key],
    trigger?.payload?.[key],
    trigger?.remoteMessage?.data?.[key],
  ];
  const hit = candidates.find((c) => typeof c === "string" && c.length > 0);
  return hit as string | undefined;
}

/** Where a tapped notification points: the Hub's thread id and/or the Message-ID header. */
export function notificationTarget(n: Notifications.Notification): MailTarget {
  return { threadId: notificationField(n, "threadId"), messageIdHeader: notificationField(n, "messageIdHeader") };
}

export interface MailTarget {
  /** Thread id as the Hub knows it (only valid when talking to the Hub). */
  threadId?: string;
  /** Message-ID header; resolves to a local thread on any engine (DIRECT-MODE.md §4). */
  messageIdHeader?: string;
}

/**
 * Turns a notification target into a thread id valid for this client. Thread IDs
 * are local to each engine, so in direct mode the Hub's threadId is meaningless:
 * resolve the Message-ID header with GET /threads/lookup. A brand-new message may
 * reach the in-app engine a moment after the Hub's doorbell, so a 404 is retried
 * briefly before giving up.
 */
export async function resolveThreadId(client: MailClient, target: MailTarget, opts: { direct: boolean }): Promise<string | undefined> {
  if (target.messageIdHeader) {
    const delays = opts.direct ? [0, 800, 1500, 2500, 4000] : [0];
    for (const delay of delays) {
      if (delay) await new Promise((r) => setTimeout(r, delay));
      try {
        const hit = await client.api.request<ThreadLookup>("GET", "/threads/lookup", {
          query: { messageIdHeader: target.messageIdHeader },
          retries: 0,
        });
        if (hit?.threadId) return hit.threadId;
      } catch (err) {
        if (!(err instanceof ApiError && err.status === 404)) break;
      }
    }
  }
  return opts.direct ? undefined : target.threadId;
}

// ─────────────────────────────────────────── actions and clean-up ──

/**
 * The notification category for new mail: Archive and Mark as read right on the notification,
 * without opening the app. A notification gets these buttons when its payload names the
 * category (APNs `aps.category: "mail"`; on Android `categoryId: "mail"` in the data) — see
 * docs/apps.md for what the push relay sends.
 */
export const MAIL_CATEGORY = "mail";
export const ACTION_ARCHIVE = "archive";
export const ACTION_MARK_READ = "markRead";

export async function registerMailCategory(): Promise<void> {
  try {
    await Notifications.setNotificationCategoryAsync(MAIL_CATEGORY, [
      { identifier: ACTION_ARCHIVE, buttonTitle: t("Archive"), options: { opensAppToForeground: false } },
      { identifier: ACTION_MARK_READ, buttonTitle: t("Mark as Read"), options: { opensAppToForeground: false } },
    ]);
  } catch {
    // Not supported here (web, Expo Go): the notifications just have no buttons.
  }
}

/**
 * Removes delivered mail notifications that are no longer news: those whose conversation is
 * read or out of the Inbox (only where thread ids are the Hub's, i.e. mail comes through the
 * Hub), or all of them once nothing in the Inbox is unread. Only notifications that arrived
 * before the last completed sync are judged: what is on this device must already know about
 * the mail they announce (a list restored from the cache at launch does not).
 */
export async function dismissStaleMailNotifications(client: MailClient, opts: { direct: boolean; inboxUnread: number | undefined }): Promise<void> {
  let presented: Notifications.Notification[];
  try {
    presented = await Notifications.getPresentedNotificationsAsync();
  } catch {
    return;
  }
  const synced = client.sync.connection.get().lastSyncAt;
  const syncedAt = synced ? new Date(synced).getTime() : NaN;
  if (Number.isNaN(syncedAt)) return;
  for (const n of presented) {
    // Milliseconds; some platforms report seconds.
    const at = n.date > 0 && n.date < 1e12 ? n.date * 1000 : n.date;
    if (!(at > 0) || at > syncedAt) continue;
    const target = notificationTarget(n);
    if (!target.threadId && !target.messageIdHeader) continue;
    let stale = opts.inboxUnread === 0;
    if (!stale && !opts.direct && target.threadId) {
      const thread = client.store.get("thread", target.threadId);
      stale = !!thread && (thread.unreadCount === 0 || !thread.inInbox);
    }
    if (stale) await Notifications.dismissNotificationAsync(n.request.identifier).catch(() => undefined);
  }
}
