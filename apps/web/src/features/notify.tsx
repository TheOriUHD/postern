import { ApiError, parseMailto, type PairingRequest } from "@postern/core";
import type { MailNotification, OutboxItem } from "@postern/protocol";
import { Laptop, Smartphone } from "lucide-react";
import { useContext, useEffect, useMemo, useRef, useState } from "react";
import { toast } from "sonner";
import { desktop, windowFocused } from "../app/client";
import { useCollection, useSingleton } from "../app/hooks";
import { useMC } from "../app/session";
import { isLocalView, ShellHosted, toggleSidebar, ui, useMailRoute } from "../app/ui";
import { Dialog } from "../components/ui";
import { errorText, serverSentence } from "../lib/errors";
import { formatCount, N_, t } from "../lib/i18n";
import { notificationSound, notificationTag, notifyChannel, windowTitle } from "../lib/notifyRules";
import { playSound } from "../lib/sounds";
import { bodyFromText, sentByMe } from "./compose/shared";
import { openCompose } from "./compose/store";
import { settingsSections } from "./settings/sections";

const VERB: Record<string, string> = {
  "thread.archive": N_("archive that"),
  "thread.moveToInbox": N_("move that to the Inbox"),
  "thread.trash": N_("move that to Trash"),
  "thread.markRead": N_("change the read status"),
  "thread.flag": N_("star that"),
  "thread.color": N_("color that"),
  "thread.move": N_("move that"),
  "thread.snooze": N_("snooze that"),
  "thread.followUp": N_("set the follow-up"),
  "thread.spam": N_("report that as spam"),
  "thread.tag": N_("change the tag"),
  "thread.pin": N_("pin that"),
  "thread.mute": N_("mute that"),
  "thread.delete": N_("delete that"),
  "invite.respond": N_("answer the invitation"),
  "invite.propose": N_("propose a new time"),
  "invite.removeEvent": N_("remove the event from your calendar"),
};

const VIEW_TITLE: Record<string, string> = {
  inbox: N_("Inbox"),
  starred: N_("Starred"),
  snoozed: N_("Snoozed"),
  followups: N_("Follow-ups"),
  screener: N_("Screener"),
  drafts: N_("Drafts"),
  scheduled: N_("Scheduled"),
  sent: N_("Sent"),
  all: N_("All mail"),
  archive: N_("Archive"),
  spam: N_("Spam"),
  trash: N_("Trash"),
  search: N_("Search"),
  attachments: N_("Attachments"),
};

/**
 * Desktop notifications only hand a `threadId` back on click. Notifications that carry a
 * Message-ID header (thread ids differ per device when apps fetch mail themselves) are sent
 * with a key into this map instead and resolved on click, when this computer has most likely
 * synced the message.
 */
const pendingClicks = new Map<string, Pick<MailNotification, "threadId" | "messageIdHeader">>();
const NOTIFICATION_KEY = "ntf:";

function clickKey(n: MailNotification): string | undefined {
  if (!n.messageIdHeader) return n.threadId;
  const key = NOTIFICATION_KEY + n.id;
  pendingClicks.set(key, { threadId: n.threadId, messageIdHeader: n.messageIdHeader });
  while (pendingClicks.size > 50) pendingClicks.delete(pendingClicks.keys().next().value!);
  return key;
}

/**
 * "Reply" on a web push: opens the conversation and a reply to the message (the newest one when
 * the push didn't say). Browsers have no text box on notifications, so it is written here.
 */
async function replyFromNotification(mc: ReturnType<typeof useMC>, navigate: (path: string) => void, threadId: string, messageId?: string) {
  if (!location.pathname.endsWith(`/${encodeURIComponent(threadId)}`)) navigate(`/mail/inbox/${encodeURIComponent(threadId)}`);
  let id = messageId;
  if (!id || !mc.store.get("message", id)) {
    await mc.loadThread(threadId).catch(() => undefined);
    if (!id || !mc.store.get("message", id)) id = mc.store.threadMessages(threadId)?.at(-1)?.id;
  }
  if (id) openCompose({ prefill: { mode: "reply", messageId: id }, threadId });
}

/** Where the user is, for the window title: the view, folder, tag or settings section. */
function usePlaceTitle(): string {
  const route = useMailRoute();
  const folders = useCollection("folder");
  const tags = useCollection("tag");
  const splits = useCollection("split");
  const path = route.location.pathname;
  const hubCapabilities = useSingleton("hub")?.capabilities;
  return useMemo(() => {
    if (route.inMail) {
      const v = route.view;
      if (v.startsWith("folder:")) return folders.get(v.slice(7))?.name ?? t("Folder");
      if (v.startsWith("tag:")) return tags.get(v.slice(4))?.name ?? t("Tag");
      if (v.startsWith("saved:")) return splits.get(v.slice(6))?.name ?? t("Saved search");
      return t(VIEW_TITLE[v] ?? N_("Inbox"));
    }
    if (path.startsWith("/settings")) {
      const section = settingsSections(hubCapabilities).find((s) => path === `/settings/${s.id}`);
      return section ? `${t("Settings")}: ${t(section.label)}` : t("Settings");
    }
    return "";
  }, [route.inMail, route.view, path, folders, tags, splits, hubCapabilities]);
}

/**
 * In-app toasts, browser/desktop notifications, badge, mailto: and desktop menu commands.
 * The app shell runs this once for every signed-in screen (Settings included). Screens below the
 * shell that still call it get a no-op, so nothing is announced or handled twice.
 */
export function useNotifications(byId: Map<string, () => void>) {
  const hosted = useContext(ShellHosted);
  useAppNotifications(byId, !hosted);
}

/** The real thing. `enabled` false keeps the hook mounted but silent (signed out, or hosted by the shell). */
export function useAppNotifications(byId: Map<string, () => void>, enabled = true) {
  const mc = useMC();
  const route = useMailRoute();
  const counts = useSingleton("counts");
  const deviceSettings = useSingleton("deviceSettings");
  const place = usePlaceTitle();
  // Read at event time, so the listeners below subscribe once and never miss or replay anything.
  const routeRef = useRef(route);
  routeRef.current = route;
  const byIdRef = useRef(byId);
  byIdRef.current = byId;
  const deviceRef = useRef(deviceSettings);
  deviceRef.current = deviceSettings;

  // Opens the conversation a notification is about: the Message-ID lookup finds this device's own
  // thread; the notification's threadId is the fallback.
  const openRef = useRef(async (n: Pick<MailNotification, "threadId" | "messageIdHeader">) => {
    const threadId = await mc.resolveNotificationThread(n, { waitMs: 4000 });
    if (threadId) routeRef.current.navigate(`/mail/inbox/${encodeURIComponent(threadId)}`);
    else toast(t("That message isn't on this device yet. Try again in a moment."));
  });

  // The service worker shows pushes while no tab is open: it follows this device's Sound setting.
  useEffect(() => {
    if (!enabled || typeof navigator === "undefined" || !navigator.serviceWorker) return;
    const sound = deviceSettings.sound;
    void navigator.serviceWorker.ready.then((reg) => reg.active?.postMessage({ type: "prefs", sound })).catch(() => undefined);
  }, [enabled, deviceSettings.sound]);

  // Mail notifications from the WebSocket.
  useEffect(() => {
    if (!enabled) return;
    return mc.sync.events.on("notification", (n) => {
      // A summary of a burst of new mail ("12 more new messages") opens the Inbox.
      const summary = !!n.count && !n.threadId;
      const open = summary ? () => routeRef.current.goView("inbox") : () => void openRef.current(n);
      const canOpen = summary || !!(n.threadId || n.messageIdHeader);
      const device = deviceRef.current;
      // The mailbox's sound: a bundled one this page plays itself, the system's, or none.
      const sound = n.kind === "mail" ? notificationSound(device.sound, n.sound) : device.sound ? "system" : "none";
      const channel = notifyChannel({
        desktop: !!desktop,
        focused: windowFocused(),
        visible: document.visibilityState === "visible",
        enabled: device.notifications,
        permitted: !!desktop || ("Notification" in window && Notification.permission === "granted"),
      });
      if (channel === "system") {
        if (desktop) {
          // Second line on macOS: which mailbox it arrived in (older desktop builds ignore it).
          const mailbox = n.mailboxId ? mc.store.get("mailbox", n.mailboxId)?.email : undefined;
          desktop.notify({ id: summary ? `summary:${n.id}` : n.id, title: n.title, body: n.body, threadId: summary ? undefined : clickKey(n), silent: sound !== "system", ...(mailbox ? { subtitle: mailbox } : {}) });
        }
        else {
          const note = new Notification(n.title, { body: n.body, tag: notificationTag(n), icon: "/icons/icon-192.png", silent: sound !== "system" });
          note.onclick = () => {
            window.focus();
            open();
          };
        }
        if (sound !== "none" && sound !== "system") playSound(sound);
      } else if (channel === "toast") {
        if (n.kind === "sendFailed") toast.error(n.title, { description: n.body, id: `ntf-${n.id}` });
        else {
          // A newer summary replaces the older one.
          toast(n.title, { description: n.body, action: canOpen ? { label: t("Open"), onClick: open } : undefined, duration: 5000, id: summary ? "ntf-summary" : `ntf-${n.id}` });
          if (sound !== "none" && sound !== "system") playSound(sound);
        }
      }
    });
  }, [mc, enabled]);

  // Rejected commands roll back; say so.
  useEffect(() => {
    if (!enabled) return;
    return mc.outbox.events.on("failed", ({ command, error }) => {
      const reason = serverSentence(error.message) ?? t("Try again in a moment.");
      toast.error(t("Couldn't {verb}, so it was put back. {reason}", { verb: t(VERB[command.type] ?? N_("save that change")), reason }));
    });
  }, [mc, enabled]);

  // Sent / failed notices for messages sent from this tab.
  useEffect(() => {
    if (!enabled) return;
    const prev = new Map<string, OutboxItem["status"]>();
    for (const o of mc.store.all("outbox").values()) prev.set(o.id, o.status);
    return mc.store.subscribe("outbox", () => {
      for (const o of mc.store.all("outbox").values()) {
        const before = prev.get(o.id);
        prev.set(o.id, o.status);
        if (before === o.status || !sentByMe.has(o.id)) continue;
        if (o.status === "sent") {
          sentByMe.delete(o.id);
          toast(t("Sent"), { description: o.subject || undefined, duration: 2500, id: `sent-${o.id}` });
        } else if (o.status === "failed") {
          toast.error(o.subject ? t("Couldn't send “{subject}”", { subject: o.subject }) : t("Couldn't send your message"), {
            description: serverSentence(o.error) ?? t("It's still in your drafts. Open it to check the addresses and send again."),
            action: {
              label: t("Edit"),
              onClick: () => {
                // Opens in place: composers float above Settings too (the mail screen is always mounted).
                openCompose({ draftId: o.draftId });
              },
            },
            id: `sent-${o.id}`,
          });
        }
      }
    });
  }, [mc, enabled]);

  // Badge with inbox unread (desktop app / installed PWA) and the window title.
  const unread = counts?.views.inbox?.unread ?? 0;
  useEffect(() => {
    if (!enabled) return;
    if (desktop) desktop.setBadge(unread);
    const nav = navigator as Navigator & { setAppBadge?: (n: number) => Promise<void>; clearAppBadge?: () => Promise<void> };
    if (nav.setAppBadge) void (unread ? nav.setAppBadge(unread) : nav.clearAppBadge?.())?.catch(() => undefined);
  }, [unread, enabled]);
  useEffect(() => {
    if (!enabled) return;
    document.title = windowTitle({ unread, place, count: formatCount });
  }, [unread, place, enabled]);
  useEffect(() => {
    if (!enabled) return;
    return () => {
      document.title = "Postern";
    };
  }, [enabled]);

  // Desktop bridge: mailto:, menu commands, notification clicks. Subscribed once for the whole
  // signed-in app, so they work on every screen.
  useEffect(() => {
    if (!desktop || !enabled) return;
    const by = (id: string) => () => byIdRef.current.get(id)?.();
    const answer = (id: string, hint: string) => () => {
      const r = routeRef.current;
      if (r.inMail && r.threadId && !isLocalView(r.view)) byIdRef.current.get(id)?.();
      else toast(t(hint), { id: "desktop-reply-hint", duration: 2500 });
    };
    const commands: Record<string, () => void> = {
      compose: by("compose.new"),
      search: by("nav.search"),
      settings: () => {
        if (!routeRef.current.location.pathname.startsWith("/settings")) routeRef.current.navigate("/settings");
      },
      goInbox: () => routeRef.current.goView("inbox"),
      toggleSidebar,
      commandPalette: () => ui.set({ paletteOpen: !ui.get().paletteOpen }),
      nextThread: by("nav.next"),
      previousThread: by("nav.prev"),
      // The same thing R / A / F do on the open conversation. With none open, say what's needed.
      reply: answer("thread.reply", N_("Open a conversation to reply to it.")),
      replyAll: answer("thread.replyAll", N_("Open a conversation to reply to it.")),
      forward: answer("thread.forward", N_("Open a conversation to forward it.")),
    };
    // The desktop shell drops menu commands sent while no page listens (three ⌘N presses on the
    // start screen never become three composers later); a mailto: link or notification click
    // that opened the app is handed over as soon as we subscribe.
    const offs = [
      desktop.onMailto((url) => {
        const p = parseMailto(url);
        if (!p) return;
        // A mailto: link opens its composer where the user is, Settings included.
        openCompose({ initial: { to: p.to, cc: p.cc, bcc: p.bcc, subject: p.subject, html: bodyFromText(p.body) } });
      }),
      desktop.onNotificationClick((key) => {
        if (!key) return;
        const pending = pendingClicks.get(key);
        if (pending) {
          pendingClicks.delete(key);
          void openRef.current(pending);
        } else if (!key.startsWith(NOTIFICATION_KEY)) routeRef.current.navigate(`/mail/inbox/${encodeURIComponent(key)}`);
      }),
      desktop.onCommand((cmd) => {
        const id = String(cmd);
        // The fixed menu commands, then the items this app added to the menu (registry ids).
        const run = Object.prototype.hasOwnProperty.call(commands, id) ? commands[id] : byIdRef.current.get(id);
        run?.();
      }),
    ];
    return () => offs.forEach((off) => off());
  }, [enabled]);

  // "Reply" on a push that opened a new window: /mail/inbox/<thread>?reply=<message>.
  useEffect(() => {
    if (!enabled) return;
    const params = new URLSearchParams(location.search);
    const reply = params.get("reply");
    if (reply === null) return;
    params.delete("reply");
    const qs = params.toString();
    history.replaceState(history.state, "", location.pathname + (qs ? `?${qs}` : "") + location.hash);
    const m = /^\/mail\/[^/]+\/([^/?#]+)/.exec(location.pathname);
    if (m) void replyFromNotification(mc, routeRef.current.navigate, decodeURIComponent(m[1]!), reply || undefined);
  }, [enabled, mc]);

  // Service worker notification clicks (web push) post a message to the page.
  useEffect(() => {
    if (!enabled) return;
    const onMsg = (e: MessageEvent) => {
      const data = e.data as { type?: string; threadId?: string; messageIdHeader?: string; messageId?: string } | undefined;
      if (data?.type === "open-thread" && (data.threadId || data.messageIdHeader)) void openRef.current({ threadId: data.threadId, messageIdHeader: data.messageIdHeader });
      else if (data?.type === "open-inbox") routeRef.current.goView("inbox");
      else if (data?.type === "reply" && data.threadId) void replyFromNotification(mc, routeRef.current.navigate, data.threadId, data.messageId);
    };
    navigator.serviceWorker?.addEventListener("message", onMsg);
    return () => navigator.serviceWorker?.removeEventListener("message", onMsg);
  }, [enabled, mc]);
}

/** "Sign in on a new device?" — shown on every signed-in device when someone uses a code from "Connect a device". */
export function PairingApprovals() {
  const mc = useMC();
  const [queue, setQueue] = useState<PairingRequest[]>([]);
  const [busy, setBusy] = useState(false);
  // The Hub wants proof it's really you before a browser lets an app in (it will hold your mailbox sign-ins).
  const [needPw, setNeedPw] = useState(false);
  const [pw, setPw] = useState("");
  const [pwError, setPwError] = useState<string | null>(null);
  useEffect(
    () =>
      mc.sync.events.on("pairingRequest", (r) => {
        // The "Connect a device" dialog has done its job once its code was used: this prompt
        // replaces it (never two dialogs on top of each other) and carries the code along.
        ui.set({ pairOpen: false });
        setQueue((q) => [...q.filter((x) => x.claimId !== r.claimId), r]);
      }),
    [mc],
  );
  const req = queue[0];
  // Answered on another device (or here): the question goes away.
  useEffect(
    () =>
      mc.sync.events.on("pairingOpen", (open) => {
        setQueue((q) => (q.every((x) => open.includes(x.claimId)) ? q : q.filter((x) => open.includes(x.claimId))));
      }),
    [mc],
  );
  useEffect(() => {
    if (!req) return;
    setNeedPw(false);
    setPw("");
    setPwError(null);
    const left = Date.parse(req.expiresAt) - Date.now();
    if (Number.isNaN(left)) return;
    const timer = setTimeout(() => setQueue((q) => q.filter((x) => x.claimId !== req.claimId)), Math.max(0, left));
    return () => clearTimeout(timer);
  }, [req?.claimId]); // eslint-disable-line react-hooks/exhaustive-deps
  const done = (claimId: string) => {
    setQueue((q) => q.filter((x) => x.claimId !== claimId));
    setNeedPw(false);
    setPw("");
    setPwError(null);
  };
  const decide = async (approve: boolean) => {
    if (!req || busy) return;
    setBusy(true);
    try {
      if (approve) {
        // The desktop app keeps the account key in its main process; the page may not have it.
        const fromApp = req.publicKey && desktop?.sealAccountKeyFor ? await desktop.sealAccountKeyFor(req.publicKey) : null;
        await mc.api.pairing.approve(req.claimId, pw || undefined, fromApp ?? (await mc.zeroAccess.accountKeyForDevice(req.publicKey, pw || undefined)));
      }
      else await mc.api.pairing.deny(req.claimId);
      toast(approve ? t("{name} is signed in", { name: req.deviceName }) : t("Sign-in denied"));
    } catch (e) {
      if (approve && e instanceof ApiError && e.code === "reauth_required") {
        // Stay on the dialog and ask for the password (or say it was wrong).
        setPwError(needPw && pw ? t("That password isn't right.") : null);
        setNeedPw(true);
        setBusy(false);
        return;
      }
      if (e instanceof ApiError && e.code === "conflict") {
        toast(t("Already answered on another device"));
        done(req.claimId);
        return;
      }
      toast.error(approve ? t("Couldn't approve the sign-in. {reason}", { reason: errorText(e) }) : t("Couldn't deny the sign-in. {reason}", { reason: errorText(e) }));
      // Keep the question open so it can be answered again; its expiry still removes it.
      return;
    } finally {
      setBusy(false);
    }
    done(req.claimId);
  };
  const client = req?.client === "ios" ? "iOS" : req?.client === "android" ? "Android" : req?.client === "desktop" ? t("Desktop app") : t("Web browser");
  return (
    <Dialog
      open={!!req}
      onOpenChange={(o) => !o && void decide(false)}
      outsideClose={false}
      title={t("Sign in on {name}?", { name: req?.deviceName ?? "" })}
      description={
        req?.code
          ? t("A device used your code to sign in. Approve only if it's the device you're holding and it shows the same code.")
          : t("Someone is using a code from “Connect a device” to sign in to your account. Approve only if that's you, on a device you're holding.")
      }
      footer={
        // Deny comes first and takes the focus: a key press meant for something else must never approve a new device.
        <>
          <button type="button" className="btn" onClick={() => void decide(false)} disabled={busy}>
            {t("Deny")}
          </button>
          <button type="button" className="btn btn-primary" onClick={() => void decide(true)} disabled={busy || (needPw && !pw)}>
            {t("Approve")}
          </button>
        </>
      }
    >
      {req && (
        <div className="pair-req">
          {req.client === "ios" || req.client === "android" ? <Smartphone /> : <Laptop />}
          <div>
            <div className="pair-req-name">{req.deviceName}</div>
            <div className="hint">{client}</div>
          </div>
          {req.code && (
            <div className="pair-req-code">
              <div className="pair-code mono" aria-label={t("Code")}>
                {req.code}
              </div>
              <div className="hint">{t("Same code on the device?")}</div>
            </div>
          )}
        </div>
      )}
      {req && needPw && (
        <form
          className="stack"
          onSubmit={(e) => {
            e.preventDefault();
            void decide(true);
          }}
        >
          <label className="label" htmlFor="pair-pw">
            {t("Your Hub password, to confirm it's you")}
          </label>
          <input id="pair-pw" className="input" type="password" autoComplete="current-password" value={pw} onChange={(e) => setPw(e.target.value)} autoFocus />
          {pwError && <span className="error-text">{pwError}</span>}
        </form>
      )}
    </Dialog>
  );
}
