import { displayName, readableMessage, userMessage, type PairingRequest } from "@postern/core";
import * as Notifications from "expo-notifications";
import { useRouter } from "expo-router";
import { useCallback, useEffect, useRef } from "react";
import { Alert, AppState } from "react-native";

import { useSnackbar } from "@/components/Snackbar";
import { clientLabel, deviceNoun } from "@/lib/device";
import { sealAccountKeyFor } from "@/lib/deviceKeys";
import { useDraftOwner } from "@/lib/draftOwner";
import { syncLocalDrafts } from "@/lib/draftSession";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { ACTION_ARCHIVE, ACTION_MARK_READ, dismissStaleMailNotifications, enablePush, notificationTarget, pushPermission, registerMailCategory, registerPushToken, resolveThreadId, type MailTarget } from "@/lib/push";
import { askForContactPhotos, contactPhotosState, loadContactPhotos, setSiteIcons } from "@/lib/senderPictures";
import { connectWatch, isOwnWatchPairing, onWatchSetupRequest, publishPhoneState, WatchSetupError } from "@/lib/watch";

import { useClient, useClientRoute, useIsDemo, useSession } from "./ClientProvider";
import { useEngineStatus, useSingleton } from "./hooks";
import { isAppCovered, useAppCovered } from "./lockState";
import { getPrefs, setPrefs, usePref } from "./prefs";

// Foreground: live sync already updates the list, so remote alerts stay quiet in-app.
Notifications.setNotificationHandler({
  handleNotification: async () => ({
    shouldShowBanner: AppState.currentState !== "active",
    shouldShowList: true,
    shouldPlaySound: AppState.currentState !== "active",
    shouldSetBadge: true,
  }),
});

/** Give a freshly opened app a moment before asking about notifications. */
const ASK_DELAY_MS = 2500;

/** The notification tap that started the app has been handled (once per process). */
let launchResponseTaken = false;

/**
 * Side effects tied to a signed-in session: outbox failures, live notifications,
 * pairing approvals for new devices, the notification permission question, push
 * registration and notification taps, app badge.
 */
export function SessionBridges() {
  const client = useClient();
  const demo = useIsDemo();
  const router = useRouter();
  const snack = useSnackbar();
  const counts = useSingleton("counts");
  const deviceSettings = useSingleton("deviceSettings");
  const direct = useClientRoute()?.mode === "direct";
  const hubOnline = useEngineStatus()?.hubOnline !== false;
  const covered = useAppCovered();
  const [spaceId] = usePref("spaceId");
  const route = useClientRoute();
  const { owner } = useDraftOwner();
  const ready = route === null || route.baseUrl !== "";

  useEffect(() => {
    setSiteIcons(!demo);
  }, [demo]);

  // Text left on this phone by a killed app reaches the server at launch (once the mail
  // connection has an address) and each time the app comes back to the front.
  useEffect(() => {
    if (!ready) return;
    void syncLocalDrafts(client, owner);
    let timer: ReturnType<typeof setTimeout> | undefined;
    const sub = AppState.addEventListener("change", (state) => {
      if (state !== "active") return;
      // One tick later: the provider's own foreground check (a stopped mail service is restarted
      // and requests are held for it) runs in the same event and must come first.
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => void syncLocalDrafts(client, owner), 0);
    });
    return () => {
      if (timer) clearTimeout(timer);
      sub.remove();
    };
  }, [client, owner, ready]);

  // Notifications carry the Hub's thread id and the Message-ID header; thread ids
  // are per engine, so resolve locally (GET /threads/lookup) before opening. Mail that
  // arrived a second ago may take a moment to be on this device: say what is happening,
  // and offer another try instead of giving up silently.
  const openTarget = useCallback(
    (target: MailTarget) => {
      if (!target.messageIdHeader && !target.threadId) return;
      // The thread screen finds the conversation itself ("Opening message…", "Try again"), so open
      // it at once whenever there is a Message-ID to look for.
      if (target.messageIdHeader) {
        router.push({ pathname: "/thread/[id]", params: { id: "lookup", messageIdHeader: target.messageIdHeader, ...(target.threadId ? { threadId: target.threadId } : {}) } });
        return;
      }
      const attempt = async () => {
        const waiting = setTimeout(() => snack.show({ id: "open-mail", message: t("Opening message…"), duration: 15_000, persistent: false }), 350);
        const id = await resolveThreadId(client, target, { direct });
        clearTimeout(waiting);
        if (id) {
          snack.hide("open-mail");
          router.push({ pathname: "/thread/[id]", params: { id } });
          return;
        }
        snack.show({
          id: "open-mail",
          message: t("That message isn't on this {device} yet.", { device: deviceNoun() }),
          actionLabel: t("Try again"),
          onAction: () => void attempt(),
          duration: 8000,
          persistent: false,
        });
      };
      void attempt();
    },
    [client, direct, router, snack],
  );

  // Commands the Hub rejected were rolled back by core; say so.
  useEffect(
    () =>
      client.outbox.events.on("failed", ({ error }) => {
        haptic.error();
        const reason = readableMessage(error.message);
        snack.show({ message: reason ? t("That change was undone. {reason}", { reason }) : t("That change couldn't be saved, so it was undone."), tone: "error" });
      }),
    [client, snack],
  );

  // New mail while the app is open (WebSocket notification).
  useEffect(
    () =>
      client.sync.events.on("notification", (n) => {
        if (AppState.currentState !== "active" || isAppCovered()) return;
        if (n.kind === "sendFailed") {
          snack.show({ message: readableMessage(n.title) ?? t("A message couldn't be sent."), tone: "error", actionLabel: t("View"), onAction: () => router.push("/scheduled") });
          return;
        }
        if (n.kind !== "mail" && n.kind !== "followup" && n.kind !== "snooze") return;
        const who = n.from ? displayName(n.from) : n.title;
        const target: MailTarget = { threadId: n.threadId, messageIdHeader: n.messageIdHeader };
        const openable = Boolean(n.messageIdHeader || (!direct && n.threadId));
        snack.show({
          id: "new-mail",
          message: n.kind === "mail" ? t("New mail from {who}", { who }) : n.title,
          actionLabel: openable ? t("Open") : undefined,
          onAction: openable ? () => openTarget(target) : undefined,
          persistent: false,
        });
      }),
    [client, snack, router, direct, openTarget],
  );

  const askToApprove = useCallback(
    (req: PairingRequest) => {
      haptic.warning();
      Alert.alert(
        t("Connect a new device?"),
        t("“{name}” ({kind}) wants to connect to your account. Approve it only if you are setting up that device right now.", { name: req.deviceName, kind: clientLabel(req.client) }),
        [
          { text: t("Don't allow"), style: "destructive", onPress: () => void client.api.pairing.deny(req.claimId).catch(() => undefined) },
          {
            text: t("Approve"),
            style: "default",
            onPress: () =>
              // Zero-access: the new device gets the account key sealed to its own key.
              void sealAccountKeyFor(req.publicKey)
                .then((sealed) => client.api.pairing.approve(req.claimId, undefined, sealed))
                .then(() => snack.show({ message: t("{name} is connected", { name: req.deviceName }) }))
                .catch((err: unknown) => snack.show({ message: userMessage(err, t("That didn't work. Start again on the new device.")), tone: "error" })),
          },
        ],
      );
    },
    [client, snack],
  );

  // Another device asks to connect; this one can approve it. Never on top of App Lock: an alert
  // is presented above the lock, and approving a device must not work without unlocking. A
  // request that comes while the app is locked waits until it is unlocked.
  const waitingRequest = useRef<PairingRequest | null>(null);
  useEffect(
    () =>
      client.sync.events.on("pairingRequest", (req) => {
        // This phone is signing in its own Apple Watch (lib/watch.ts) and approves that itself.
        if (isOwnWatchPairing(req)) return;
        if (isAppCovered()) waitingRequest.current = req;
        else askToApprove(req);
      }),
    [client, askToApprove],
  );
  useEffect(() => {
    const req = waitingRequest.current;
    if (covered || !req) return;
    waitingRequest.current = null;
    const expires = Date.parse(req.expiresAt);
    if (Number.isNaN(expires) || expires > Date.now()) askToApprove(req);
  }, [covered, askToApprove]);

  // The Apple Watch app: it learns whether this phone is signed in (and to which Hub its requests
  // may be passed on), and its "Connect" button asks here. Never on top of App Lock, like above.
  const { state: sessionState } = useSession();
  const hubSession = sessionState.status === "signedIn" && sessionState.session.mode === "hub" ? sessionState.session : null;
  const waitingWatch = useRef(false);
  const askToConnectWatch = useCallback(() => {
    if (!hubSession) return;
    Alert.alert(t("Connect your Apple Watch?"), t("Postern on your Apple Watch gets its own sign-in to your Hub. You can remove it any time in Settings → Devices."), [
      { text: t("Not now"), style: "cancel" },
      {
        text: t("Connect"),
        onPress: () =>
          void connectWatch(hubSession).then(
            () => {
              haptic.success();
              snack.show({ message: t("Your Apple Watch is connected") });
            },
            (err: unknown) => snack.show({ message: err instanceof WatchSetupError ? err.message : t("The watch couldn't be connected."), tone: "error" }),
          ),
      },
    ]);
  }, [hubSession, snack]);
  useEffect(() => {
    if (demo) return;
    publishPhoneState(hubSession);
  }, [demo, hubSession]);
  useEffect(
    () =>
      onWatchSetupRequest(() => {
        if (isAppCovered() || AppState.currentState !== "active") waitingWatch.current = true;
        else askToConnectWatch();
      }),
    [askToConnectWatch],
  );
  // A request that came while the app was in the background or locked: asked once it is in front.
  useEffect(() => {
    const ask = () => {
      if (!waitingWatch.current || covered || isAppCovered() || AppState.currentState !== "active") return;
      waitingWatch.current = false;
      askToConnectWatch();
    };
    ask();
    const sub = AppState.addEventListener("change", ask);
    return () => sub.remove();
  }, [covered, askToConnectWatch]);

  // Notifications are asked for once per sign-in, at a calm moment: mail has synced, there is
  // a mailbox, the app is in front and not locked. A short question of our own comes first,
  // so the system's one-time question is only spent on a "yes".
  const wantsPush = deviceSettings.notifications;
  useEffect(() => {
    if (demo || !wantsPush || covered || getPrefs().pushAsked) return;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | null = null;
    const ask = async () => {
      timer = null;
      if (cancelled || getPrefs().pushAsked || AppState.currentState !== "active" || isAppCovered()) return;
      if ((await pushPermission()) !== "undetermined" || cancelled) return;
      setPrefs({ pushAsked: true });
      Alert.alert(
        t("Get notified about new mail?"),
        t("Postern can tell you when new mail arrives. You choose which mail in Settings → Notifications."),
        [
          { text: t("Not now"), style: "cancel" },
          {
            text: t("Turn on"),
            onPress: () =>
              void enablePush(client, { prompt: true }).then((res) => {
                // "No" to the system's question is an answer, not an error; Settings shows how to change it.
                if (!res.ok && res.reason !== "denied") snack.show({ message: res.message, tone: res.reason === "error" ? "error" : "default", duration: 6000 });
              }),
          },
        ],
      );
    };
    const consider = () => {
      if (cancelled || timer) return;
      if (client.sync.connection.get().lastSyncAt == null || client.store.size("mailbox") === 0) return;
      timer = setTimeout(() => void ask(), ASK_DELAY_MS);
    };
    consider();
    const offConnection = client.sync.connection.subscribe(consider);
    const offMailboxes = client.store.subscribe("mailbox", consider);
    const appState = AppState.addEventListener("change", (state) => {
      if (state === "active") consider();
    });
    return () => {
      cancelled = true;
      if (timer) clearTimeout(timer);
      offConnection();
      offMailboxes();
      appState.remove();
    };
  }, [client, demo, wantsPush, covered, snack]);

  // Sender photos from this device's contacts: loaded at once when access was given before; asked
  // for once per sign-in, after the notifications question has had its turn (never two system
  // questions on top of each other).
  useEffect(() => {
    if (demo) return;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | null = null;
    void loadContactPhotos();
    const consider = () => {
      if (cancelled || timer || getPrefs().contactsAsked || !getPrefs().pushAsked) return;
      if (client.sync.connection.get().lastSyncAt == null || client.store.size("mailbox") === 0) return;
      timer = setTimeout(() => {
        timer = null;
        if (cancelled || getPrefs().contactsAsked || AppState.currentState !== "active" || isAppCovered()) return;
        void contactPhotosState().then((state) => {
          if (cancelled || state !== "undetermined") return;
          setPrefs({ contactsAsked: true });
          void askForContactPhotos();
        });
      }, 8000);
    };
    consider();
    const offConnection = client.sync.connection.subscribe(consider);
    const appState = AppState.addEventListener("change", (state) => {
      if (state !== "active") return;
      void loadContactPhotos(); // a photo changed in Contacts meanwhile
      consider();
    });
    return () => {
      cancelled = true;
      if (timer) clearTimeout(timer);
      offConnection();
      appState.remove();
    };
  }, [client, demo]);

  // Keep the registration fresh (tokens rotate) when notifications are on and already
  // permitted; again when the Hub is reachable again, because registering needs it.
  useEffect(() => {
    if (demo || !wantsPush || !hubOnline) return;
    void enablePush(client, { prompt: false });
    // A rotated token arrives here with its value: register that one (never ask for the token
    // again from inside the listener, which would announce it again and loop).
    const sub = Notifications.addPushTokenListener((t) => void registerPushToken(client, String(t.data)).catch(() => undefined));
    return () => sub.remove();
  }, [client, demo, wantsPush, hubOnline]);

  // Archive / Mark as read on a notification: done in the background, then the notification goes.
  const actOn = useCallback(
    async (action: string, n: Notifications.Notification) => {
      const id = await resolveThreadId(client, notificationTarget(n), { direct });
      if (id) {
        if (action === ACTION_ARCHIVE) client.commands.archive([id]);
        else client.commands.markRead([id], true);
      }
      await Notifications.dismissNotificationAsync(n.request.identifier).catch(() => undefined);
    },
    [client, direct],
  );

  useEffect(() => {
    if (!demo) void registerMailCategory();
  }, [demo]);

  // Notification taps → open the thread (also for the tap that launched the app).
  // The system keeps the *last* response for the whole process, not just the one that launched
  // the app: it is taken once per process and then cleared, or every sign-in (this component
  // mounts again) would reopen a message tapped long ago — possibly another account's.
  useEffect(() => {
    const respond = (r: Notifications.NotificationResponse) => {
      if (r.actionIdentifier === ACTION_ARCHIVE || r.actionIdentifier === ACTION_MARK_READ) void actOn(r.actionIdentifier, r.notification);
      else if (r.actionIdentifier === Notifications.DEFAULT_ACTION_IDENTIFIER) openTarget(notificationTarget(r.notification));
    };
    if (!launchResponseTaken) {
      launchResponseTaken = true;
      const last = Notifications.getLastNotificationResponse();
      try {
        Notifications.clearLastNotificationResponse();
      } catch {
        /* not available on this platform */
      }
      if (last) respond(last);
    }
    const sub = Notifications.addNotificationResponseReceivedListener(respond);
    return () => sub.remove();
  }, [openTarget, actOn]);

  // Mail read here or on another device: its notifications leave Notification Center. Checked when
  // the Inbox's unread count changes and when the app comes to the front.
  const unreadForCleanup = spaceId ? undefined : counts?.views.inbox?.unread;
  useEffect(() => {
    if (demo) return;
    const run = () => void dismissStaleMailNotifications(client, { direct, inboxUnread: unreadForCleanup });
    const timer = setTimeout(run, 600);
    const sub = AppState.addEventListener("change", (state) => {
      if (state === "active") run();
    });
    return () => {
      clearTimeout(timer);
      sub.remove();
    };
  }, [client, demo, direct, unreadForCleanup]);

  // App icon badge = unread in the unified inbox, for all mail. A selected Space narrows the
  // counts on screen (and in the store); the badge must not follow it.
  const inboxUnread = counts?.views.inbox?.unread;
  useEffect(() => {
    if (inboxUnread === undefined || demo) return;
    if (!spaceId) {
      void Notifications.setBadgeCountAsync(inboxUnread).catch(() => undefined);
      return;
    }
    let cancelled = false;
    const timer = setTimeout(() => {
      client.api.counts({}).then(
        (all) => {
          if (!cancelled) void Notifications.setBadgeCountAsync(all.views.inbox?.unread ?? 0).catch(() => undefined);
        },
        () => undefined,
      );
    }, 500);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [client, demo, spaceId, inboxUnread]);

  return null;
}
