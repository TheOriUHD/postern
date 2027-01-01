import { DEFAULT_SNOOZE_TIMES, isValidEmail } from "@postern/core";
import type { AccountSettings, AiConfig, AiScreening, LongSwipeAction, SnoozeTimes, SwipeAction } from "@postern/protocol";
import { Bell, Monitor, Moon, Sun } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link } from "react-router";
import { toast } from "sonner";
import { desktop, isDemo } from "../../app/client";
import { useHasCapability, useSettings, useSingleton } from "../../app/hooks";
import { useMC } from "../../app/session";
import { Keys, Segmented, Spinner, Switch } from "../../components/ui";
import { languageChoice, LANGUAGES, N_, t } from "../../lib/i18n";
import { defaultKeys, eventCombo, findConflict, FIXED_KEYS, MODIFIER_KEYS, recordStep, resolveBindings, shortcutLabel, SHORTCUT_SETS, SHORTCUTS, type ShortcutSet } from "../../lib/shortcuts";
import { AlertChannelSettings } from "./RulePages";
import { ColorPicker, errorMessage, Loaded, Page, Row, SavedInput, savedToast, Section, useLoad, useUpdateSettings } from "./common";
import { providerReady } from "../mail/MessageTools";
import { providerChoice, providerRequest, type AiProviderChoice } from "./aiProvider";
import { READING_HEADS, setReadingHead, useReadingHead, type ReadingHead } from "../mail/readingHead";

/** Accent colours are picked to work as button and selection colours in both themes. */
const ACCENTS = ["#3b6cf6", "#4b63e6", "#7a5af8", "#d9467a", "#e0623f", "#169873", "#0e7490", "#17181c"];

/** The account's language (Settings → Account): every device follows it unless a Mac or PC picks its own. */
export function LanguageSection() {
  const s = useSettings();
  const update = useUpdateSettings();
  return (
    <Section title={t("Language")} description={t("For all your devices. The Mac and Windows apps can use another language on that computer.")}>
      <Row label={t("Language")} description={t("System follows your browser or device.")}>
        <Segmented
          label={t("Language")}
          value={languageChoice(s.language)}
          onChange={(v) => void update({ account: { language: v } })}
          options={[{ value: "system", label: t("System") }, ...LANGUAGES.map((l) => ({ value: l.value, label: l.label }))]}
        />
      </Row>
    </Section>
  );
}

export function AppearanceSettings() {
  const s = useSettings();
  const head = useReadingHead();
  const update = useUpdateSettings();
  const listPower = useHasCapability("listPower");
  const listColumns = useHasCapability("listColumns");
  const compact = s.density === "compact";
  const set = (patch: Partial<AccountSettings>) => void update({ account: patch });
  return (
    <Page title={t("Appearance")} description={t("Synced to all your devices.")}>
      <Section>
        <Row label={t("Theme")}>
          <Segmented
            label={t("Theme")}
            value={s.theme}
            onChange={(v) => set({ theme: v })}
            options={[
              { value: "light", label: t("Light"), icon: <Sun /> },
              { value: "dark", label: t("Dark"), icon: <Moon /> },
              { value: "system", label: t("System"), icon: <Monitor /> },
            ]}
          />
        </Row>
        <Row label={t("Accent color")} description={t("The color of selected items and main buttons.")}>
          <ColorPicker value={s.accent} onChange={(c) => set({ accent: c })} label={t("Accent color")} swatches={ACCENTS} />
        </Row>
        <Row label={t("Density")} description={t("Compact fits more conversations on screen.")}>
          <Segmented label={t("Density")} value={s.density} onChange={(v) => set({ density: v })} options={[{ value: "comfortable", label: t("Comfortable") }, { value: "compact", label: t("Compact") }]} />
        </Row>
        {listColumns && (
          <Row label={t("Mail list")} description={t("Rows with a preview, or columns with a header like a classic mail program. Phones always show rows.")}>
            <Segmented label={t("Mail list")} value={s.listLayout ?? "rows"} onChange={(v) => set({ listLayout: v })} options={[{ value: "rows", label: t("Rows") }, { value: "columns", label: t("Columns") }]} />
          </Row>
        )}
        <Row label={t("Reading pane")} description={t("Where an open conversation appears next to the list.")}>
          <Segmented label={t("Reading pane")} value={s.readingPane} onChange={(v) => set({ readingPane: v })} options={[{ value: "right", label: t("Right") }, { value: "bottom", label: t("Bottom") }, { value: "off", label: t("Off") }]} />
        </Row>
        <Row label={t("Above the message")} description={t("What stays in view while you scroll a message. This choice is for this device.")}>
          <select className="select select-sm" aria-label={t("Above the message")} value={head} onChange={(e) => setReadingHead(e.target.value as ReadingHead)}>
            {READING_HEADS.map((h) => (
              <option key={h.value} value={h.value}>
                {t(h.label)}
              </option>
            ))}
          </select>
        </Row>
        <Row label={t("Time format")}>
          <Segmented label={t("Time format")} value={s.timeFormat} onChange={(v) => set({ timeFormat: v })} options={[{ value: "system", label: t("System") }, { value: "12h", label: t("12-hour") }, { value: "24h", label: t("24-hour") }]} />
        </Row>
        <Row
          label={t("Group messages into conversations")}
          description={
            listPower
              ? t("Turn off to list every message on its own. Opening one still shows the whole conversation.")
              : t("Turn off to open every message of a conversation in full. Listing every message on its own needs a newer Hub.")
          }
        >
          <Switch checked={s.conversationView} onChange={(v) => set({ conversationView: v })} label={t("Group messages into conversations")} />
        </Row>
      </Section>
      <Section title={t("Message list")}>
        <Row label={t("Preview lines")} description={compact ? t("Compact rows show at most one line.") : t("Lines of message text under the subject.")}>
          <Segmented
            label={t("Preview lines")}
            value={String(s.previewLines ?? 2) as "0" | "1" | "2" | "3"}
            onChange={(v) => set({ previewLines: Number(v) as AccountSettings["previewLines"] })}
            options={[
              { value: "0", label: t("None") },
              { value: "1", label: "1" },
              { value: "2", label: "2" },
              { value: "3", label: "3" },
            ]}
          />
        </Row>
        <Row label={t("Sender pictures")} description={t("A picture or initials next to each conversation. Not in compact rows.")}>
          <Switch checked={s.showAvatars !== false} onChange={(v) => set({ showAvatars: v })} label={t("Sender pictures")} />
        </Row>
        <Row label={t("Group by date")} description={t("Headings such as Today, Yesterday and Last week when the list is sorted by date.")}>
          <Switch checked={s.dateGroups !== false} onChange={(v) => set({ dateGroups: v })} label={t("Group by date")} />
        </Row>
      </Section>
    </Page>
  );
}

const SWIPES: Array<{ value: SwipeAction; label: string }> = [
  { value: "archive", label: N_("Archive") },
  { value: "trash", label: N_("Move to Trash") },
  { value: "read", label: N_("Mark as read or unread") },
  { value: "flag", label: N_("Star") },
  { value: "snooze", label: N_("Snooze") },
  { value: "none", label: N_("Nothing") },
];

export function ReadingSettings() {
  const s = useSettings();
  const hub = useSingleton("hub");
  const has = (c: string) => !!hub?.capabilities.includes(c as never);
  const update = useUpdateSettings();
  const set = (patch: Partial<AccountSettings>) => void update({ account: patch });
  return (
    <Page title={t("Reading & sending")} description={t("Synced to all your devices.")}>
      <Section title={t("Reading")}>
        <Row label={t("Mark as read")} htmlFor="mark-read">
          <select id="mark-read" className="select select-sm" value={s.markReadOnOpen} onChange={(e) => set({ markReadOnOpen: e.target.value as AccountSettings["markReadOnOpen"] })}>
            <option value="immediately">{t("When opened")}</option>
            <option value="delay">{t("After 2 seconds")}</option>
            <option value="never">{t("Only when I say so")}</option>
          </select>
        </Row>
        <Row label={t("Pictures in messages")} description={t("A picture loaded from the internet can tell the sender that you opened the message. Blocked pictures can be loaded with one click.")} htmlFor="remote">
          <select id="remote" className="select select-sm" value={s.remoteImages} onChange={(e) => set({ remoteImages: e.target.value as AccountSettings["remoteImages"] })}>
            <option value="block">{t("Ask every time")}</option>
            <option value="known">{t("Load from people I know")}</option>
            <option value="allow">{t("Always load")}</option>
          </select>
        </Row>
        <Row label={t("After archiving or deleting")} htmlFor="after">
          <select id="after" className="select select-sm" value={s.afterArchive} onChange={(e) => set({ afterArchive: e.target.value as AccountSettings["afterArchive"] })}>
            <option value="next">{t("Open the next (older) conversation")}</option>
            <option value="previous">{t("Open the previous (newer) conversation")}</option>
            <option value="list">{t("Go back to the list")}</option>
          </select>
        </Row>
        <Row
          label={t("Split inbox")}
          description={
            <>
              {t("Shows your Inbox as tabs, such as People, Notifications and Newsletters.")} <Link to="/settings/splits">{t("Choose the tabs")}</Link>
            </>
          }
        >
          <Switch checked={s.splitInbox} onChange={(v) => set({ splitInbox: v })} label={t("Split inbox")} />
        </Row>
        <Row label={t("Screener")} description={t("Holds mail from first-time senders until you let them in.")}>
          <Switch checked={s.screener} onChange={(v) => set({ screener: v })} label={t("Screener")} />
        </Row>
        {has("readReceipts") && (
          <Row label={t("Read receipts")} description={t("When a sender asks for one. Postern never sends a receipt by itself.")} htmlFor="read-receipts">
            <select id="read-receipts" className="select select-sm" value={s.readReceipts ?? "ask"} onChange={(e) => set({ readReceipts: e.target.value as AccountSettings["readReceipts"] })}>
              <option value="ask">{t("Ask me")}</option>
              <option value="never">{t("Never send")}</option>
            </select>
          </Row>
        )}
        {has("nudges") && (
          <Row label={t("Suggest following up on mail without a reply")} description={t("Shows mail you sent a few days ago that nobody answered at the top of your Inbox.")}>
            <Switch checked={s.nudges !== false} onChange={(v) => set({ nudges: v })} label={t("Suggest following up on mail without a reply")} />
          </Row>
        )}
      </Section>
      <Section title={t("Privacy and safety")}>
        <Row label={t("Remove tracking from links")} description={t("Takes tags like utm_source and fbclid out of links in your mail, so the sender can't follow where you came from.")}>
          <Switch checked={s.stripLinkTracking !== false} onChange={(v) => set({ stripLinkTracking: v })} label={t("Remove tracking from links")} />
        </Row>
        <Row
          label={t("Report phishing to")}
          htmlFor="phish-to"
          description={t("Microsoft mailboxes report to Microsoft. Other mail is moved to Spam and, if set, forwarded to this address.")}
        >
          <SavedInput
            id="phish-to"
            type="email"
            value={s.phishingReportAddress ?? ""}
            placeholder={t("Optional")}
            onSave={async (v) => {
              if (v && !isValidEmail(v)) throw new Error(t("Enter a full email address, like name@example.com."));
              await update({ account: { phishingReportAddress: v } });
            }}
          />
        </Row>
      </Section>
      <Section title={t("Swiping")} description={t("On touch screens and in the phone app. Swiping does nothing with a mouse.")}>
        <Row label={t("Swipe left")} htmlFor="swl">
          <select id="swl" className="select select-sm" value={s.swipeLeft} onChange={(e) => set({ swipeLeft: e.target.value as SwipeAction })}>
            {SWIPES.map((o) => (
              <option key={o.value} value={o.value}>
                {t(o.label)}
              </option>
            ))}
          </select>
        </Row>
        <Row label={t("Swipe right")} htmlFor="swr">
          <select id="swr" className="select select-sm" value={s.swipeRight} onChange={(e) => set({ swipeRight: e.target.value as SwipeAction })}>
            {SWIPES.map((o) => (
              <option key={o.value} value={o.value}>
                {t(o.label)}
              </option>
            ))}
          </select>
        </Row>
        <Row label={t("Long swipe left")} description={t("Swiping most of the way across.")} htmlFor="swll">
          <select id="swll" className="select select-sm" value={s.swipeLeftLong ?? "same"} onChange={(e) => set({ swipeLeftLong: e.target.value as LongSwipeAction })}>
            <option value="same">{t("Same as a short swipe")}</option>
            {SWIPES.map((o) => (
              <option key={o.value} value={o.value}>
                {t(o.label)}
              </option>
            ))}
          </select>
        </Row>
        <Row label={t("Long swipe right")} htmlFor="swrl">
          <select id="swrl" className="select select-sm" value={s.swipeRightLong ?? "same"} onChange={(e) => set({ swipeRightLong: e.target.value as LongSwipeAction })}>
            <option value="same">{t("Same as a short swipe")}</option>
            {SWIPES.map((o) => (
              <option key={o.value} value={o.value}>
                {t(o.label)}
              </option>
            ))}
          </select>
        </Row>
      </Section>
      <SnoozeTimesSection times={s.snoozeTimes ?? DEFAULT_SNOOZE_TIMES} onChange={(snoozeTimes) => set({ snoozeTimes })} />
      <Section title={t("Sending")}>
        <Row label={t("Undo send")} description={t("How long you have to take a message back.")} htmlFor="undo">
          <select id="undo" className="select select-sm" value={s.undoSendSeconds} onChange={(e) => set({ undoSendSeconds: Number(e.target.value) as AccountSettings["undoSendSeconds"] })}>
            {[0, 5, 10, 20, 30].map((n) => (
              <option key={n} value={n}>
                {n === 0 ? t("Off") : t("{n} seconds", { n })}
              </option>
            ))}
          </select>
        </Row>
        <Row label={t("Default reply")} description={t("What the reply box under a conversation starts.")}>
          <Segmented label={t("Default reply")} value={s.defaultReply} onChange={(v) => set({ defaultReply: v })} options={[{ value: "reply", label: t("Reply") }, { value: "replyAll", label: t("Reply all") }]} />
        </Row>
        <Row label={t("Send with")} description={s.sendShortcut === "enter" ? t("Enter sends; Shift+Enter starts a new line.") : t("Enter starts a new line.")}>
          <Segmented label={t("Send with")} value={s.sendShortcut} onChange={(v) => set({ sendShortcut: v })} options={[{ value: "mod+enter", label: <Keys keys="mod+enter" /> }, { value: "enter", label: <Keys keys="enter" /> }]} />
        </Row>
        <Row label={t("Warn about recipients outside my organisation")} description={t("Marks addresses at other companies when you write from a work address.")}>
          <Switch checked={s.warnExternalRecipients === true} onChange={(v) => set({ warnExternalRecipients: v })} label={t("Warn about recipients outside my organisation")} />
        </Row>
        <Row label={t("Confirm before sending")} description={t("Shows who a message goes to and asks before it's sent.")}>
          <Switch checked={!!s.confirmBeforeSend} onChange={(v) => set({ confirmBeforeSend: v })} label={t("Confirm before sending")} />
        </Row>
        {has("sendAndArchive") && (
          <Row label={t("Send and archive")} description={t("Show a Send and archive button when you reply or forward. The conversation is archived once the message has gone out.")}>
            <Switch checked={!!s.sendAndArchive} onChange={(v) => set({ sendAndArchive: v })} label={t("Send and archive")} />
          </Row>
        )}
        {has("readReceipts") && (
          <Row label={t("Request read receipts for new messages")} description={t("You can still change it per message under More options.")}>
            <Switch checked={!!s.requestReadReceipts} onChange={(v) => set({ requestReadReceipts: v })} label={t("Request read receipts for new messages")} />
          </Row>
        )}
      </Section>
      <Section title={t("Where your mail is kept")}>
        <Row
          label={t("Keep a full copy of my mail on my Hub")}
          description={t("The apps on your devices get mail straight from your mail providers. Your Hub keeps your account, mailbox sign-ins and settings in sync and delivers instant notifications; it only fetches mail itself while you use the web app or Apple Watch. Turn this on to have it keep a complete copy as well.")}
        >
          <Switch checked={s.hubMailCopy === "always"} onChange={(v) => set({ hubMailCopy: v ? "always" : "auto" })} label={t("Keep a full copy of my mail on my Hub")} />
        </Row>
      </Section>
    </Page>
  );
}

function urlB64ToUint8Array(base64: string): Uint8Array<ArrayBuffer> {
  const padding = "=".repeat((4 - (base64.length % 4)) % 4);
  const raw = atob((base64 + padding).replace(/-/g, "+").replace(/_/g, "/"));
  const out = new Uint8Array(new ArrayBuffer(raw.length));
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
  return out;
}

/** Desktop app: open email links (mailto:) in Postern. */
function DefaultMailApp() {
  const [isDefault, setIsDefault] = useState<boolean | null>(null);
  const [busy, setBusy] = useState(false);
  // Windows: the choice is made on the system's own settings page; look again when the user is back.
  const [askedSystem, setAskedSystem] = useState(false);
  useEffect(() => {
    let off = false;
    void desktop
      ?.isDefaultMailApp()
      .then((v) => !off && setIsDefault(v))
      .catch(() => !off && setIsDefault(false));
    return () => {
      off = true;
    };
  }, []);
  useEffect(() => {
    if (!askedSystem || !desktop) return;
    const recheck = () => {
      void desktop!
        .isDefaultMailApp()
        .then((v) => {
          setIsDefault(v);
          if (v) {
            setAskedSystem(false);
            toast(t("Email links now open in Postern."));
          }
        })
        .catch(() => undefined);
    };
    if (typeof desktop.onFocusChange === "function") return desktop.onFocusChange((focused) => focused && recheck());
    window.addEventListener("focus", recheck);
    return () => window.removeEventListener("focus", recheck);
  }, [askedSystem]);
  if (!desktop) return null;
  const windows = desktop.platform === "win32";
  const make = async () => {
    setBusy(true);
    try {
      const ok = await desktop!.setDefaultMailApp();
      setIsDefault(ok);
      if (ok) toast(t("Email links now open in Postern."));
      else if (windows) {
        // Windows doesn't let apps make themselves the default: it opens its Default apps page instead.
        setAskedSystem(true);
        toast(t("Windows opened its Default apps settings. Choose Postern for email there."), { duration: 8000 });
      } else toast.error(t("Your computer didn't accept the change. Set the default mail app in your system settings."));
    } catch {
      toast.error(t("Your computer didn't accept the change. Set the default mail app in your system settings."));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Row
      label={t("Default mail app")}
      description={
        isDefault
          ? t("Email links on this computer open in Postern.")
          : askedSystem
            ? t("Choose Postern for email in the Windows settings page, then come back here.")
            : t("Open email links on this computer in Postern.")
      }
    >
      {isDefault === null ? (
        <Spinner size={14} />
      ) : isDefault ? (
        <span className="chip chip-ok">{t("Postern is the default")}</span>
      ) : (
        <button type="button" className="btn btn-sm" onClick={() => void make()} disabled={busy}>
          {busy ? <Spinner size={12} /> : null} {windows && askedSystem ? t("Open Windows settings again") : t("Make default")}
        </button>
      )}
    </Row>
  );
}

/** Desktop app: its own options (tray icon, opening at login, the quick-compose key, spelling) live in a window of the desktop app. */
function DesktopAppOptions() {
  if (typeof desktop?.openDesktopOptions !== "function") return null;
  return (
    <Row label={t("Desktop app options")} description={t("Menu bar or tray icon, opening at login, the quick-compose shortcut and spelling.")}>
      <button type="button" className="btn btn-sm" onClick={() => desktop!.openDesktopOptions!()}>
        {t("Desktop app options…")}
      </button>
    </Row>
  );
}

export function NotificationSettings() {
  const s = useSettings();
  const d = useSingleton("deviceSettings");
  const hub = useSingleton("hub");
  const device = useSingleton("device");
  const mc = useMC();
  const update = useUpdateSettings();
  const set = (patch: Partial<AccountSettings>) => void update({ account: patch });
  const [perm, setPerm] = useState(() => ("Notification" in window ? Notification.permission : "denied"));
  const [busy, setBusy] = useState(false);

  const enablePush = async () => {
    setBusy(true);
    try {
      if (!("Notification" in window)) {
        toast.error(t("This browser can't show notifications."));
        return;
      }
      const p = await Notification.requestPermission();
      setPerm(p);
      if (p !== "granted") {
        toast.error(t("Notifications are blocked for this site. Allow them in your browser's site settings, then try again."));
        return;
      }
      if (hub?.webPushPublicKey && "serviceWorker" in navigator && "PushManager" in window) {
        const reg = await navigator.serviceWorker.ready;
        const sub = (await reg.pushManager.getSubscription()) ?? (await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: urlB64ToUint8Array(hub.webPushPublicKey) }));
        const json = sub.toJSON() as { endpoint: string; keys: { p256dh: string; auth: string } };
        await mc.api.devices.registerPush({ kind: "webpush", endpoint: json.endpoint, keys: json.keys });
        toast(t("Notifications are on for this browser, even when Postern is closed."));
      } else toast(t("Notifications are on while Postern is open."));
      void update({ device: { notifications: true } });
    } catch (e) {
      toast.error(t("Notifications couldn't be turned on. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(false);
    }
  };

  const disablePush = async () => {
    setBusy(true);
    try {
      const reg = await navigator.serviceWorker?.getRegistration();
      const sub = await reg?.pushManager.getSubscription();
      await sub?.unsubscribe();
      await mc.api.devices.unregisterPush().catch(() => undefined);
      await update({ device: { notifications: false } });
      toast(t("Notifications are off for this browser."));
    } catch (e) {
      toast.error(t("Notifications couldn't be turned off. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Page title={t("Notifications")} description={t("Your Hub delivers notifications to all your devices, so they all follow the same rules.")}>
      <Section title={t("What to notify")}>
        <Row label={t("Notify me about")} description={s.notifyMode === "people" ? t("Not newsletters or automated mail.") : undefined}>
          <Segmented
            label={t("Notify me about")}
            value={s.notifyMode}
            onChange={(v) => set({ notifyMode: v })}
            options={[
              { value: "all", label: t("All new mail") },
              { value: "people", label: t("People only") },
              { value: "vip", label: t("VIPs only") },
              { value: "none", label: t("Nothing") },
            ]}
          />
        </Row>
        <Row label={t("Quiet hours")} description={s.quietHours.enabled ? t("No notifications between {a} and {b}.", { a: s.quietHours.start, b: s.quietHours.end }) : t("Pause notifications at night.")}>
          <div className="inline-controls">
            {s.quietHours.enabled && (
              <>
                <input type="time" className="input input-sm" value={s.quietHours.start} onChange={(e) => set({ quietHours: { ...s.quietHours, start: e.target.value } })} aria-label={t("Quiet hours start")} />
                <span className="muted">–</span>
                <input type="time" className="input input-sm" value={s.quietHours.end} onChange={(e) => set({ quietHours: { ...s.quietHours, end: e.target.value } })} aria-label={t("Quiet hours end")} />
              </>
            )}
            <Switch checked={s.quietHours.enabled} onChange={(v) => set({ quietHours: { ...s.quietHours, enabled: v } })} label={t("Quiet hours")} />
          </div>
        </Row>
        <Row label={t("Show sender and subject on phones")} description={t("Notifications for phones travel through Apple or Google. Off sends only “New mail”.")}>
          <Switch checked={s.notifyPreviewOnMobile} onChange={(v) => set({ notifyPreviewOnMobile: v })} label={t("Show sender and subject on phones")} />
        </Row>
      </Section>
      <Section title={t("This device")} description={device?.name}>
        <Row
          label={desktop ? t("Notifications on this computer") : t("Notifications in this browser")}
          description={
            desktop
              ? t("Shown by your computer whenever Postern is not the window you're working in.")
              : perm === "denied"
                ? t("Blocked for this site. Allow notifications in your browser's site settings, then turn them on here.")
                : hub?.webPushPublicKey
                  ? t("Arrive even when Postern is closed.")
                  : isDemo
                    ? t("In the demo, notifications show while this tab is open.")
                    : t("Shown while Postern is open in a tab. Your Hub isn't set up to deliver them when it is closed.")
          }
        >
          {desktop ? (
            <Switch checked={d.notifications} onChange={(v) => void update({ device: { notifications: v } })} label={t("Notifications on this computer")} />
          ) : d.notifications && perm === "granted" ? (
            <button type="button" className="btn btn-sm" onClick={() => void disablePush()} disabled={busy}>
              {busy ? <Spinner size={12} /> : null} {t("Turn off")}
            </button>
          ) : (
            <button type="button" className="btn btn-sm btn-primary" onClick={() => void enablePush()} disabled={busy || perm === "denied"}>
              {busy ? <Spinner size={12} /> : <Bell />} {t("Turn on")}
            </button>
          )}
        </Row>
        <Row label={t("Sound")} description={t("Play a sound with each notification.")}>
          <Switch checked={d.sound} onChange={(v) => void update({ device: { sound: v } })} label={t("Sound")} />
        </Row>
        <DefaultMailApp />
        <DesktopAppOptions />
      </Section>
      <AlertChannelSettings />
    </Page>
  );
}

/**
 * Records a shortcut. Any key can start a two-key sequence; keys already used by another action
 * are refused with the reason, and recording goes on until free keys are pressed or Esc cancels.
 */
function Recorder({ id, custom, set, onDone, onCancel }: { id: string; custom: Record<string, string>; set: ShortcutSet; onDone: (keys: string) => void; onCancel: () => void }) {
  const [first, setFirst] = useState<string | null>(null);
  const [clash, setClash] = useState<{ keys: string; other: string } | null>(null);
  const live = useRef({ first, custom, set, onDone, onCancel });
  live.current = { first, custom, set, onDone, onCancel };

  useEffect(() => {
    const finish = (keys: string) => {
      const other = findConflict(id, keys, live.current.custom, live.current.set);
      setFirst(null);
      if (other) setClash({ keys, other });
      else live.current.onDone(keys);
    };
    let timer: ReturnType<typeof setTimeout> | null = null;
    const onKey = (e: KeyboardEvent) => {
      e.preventDefault();
      e.stopPropagation();
      if (MODIFIER_KEYS.includes(e.key) || e.isComposing) return;
      if (timer) clearTimeout(timer);
      const step = recordStep(live.current.first, eventCombo(e));
      if (step.kind === "cancel") live.current.onCancel();
      else if (step.kind === "done") finish(step.keys);
      else {
        setClash(null);
        setFirst(step.first);
        // No second key: the first one alone is the shortcut.
        timer = setTimeout(() => finish(step.first), 900);
      }
    };
    // Clicking anywhere else stops recording.
    const onDown = () => live.current.onCancel();
    window.addEventListener("keydown", onKey, true);
    window.addEventListener("mousedown", onDown);
    return () => {
      window.removeEventListener("keydown", onKey, true);
      window.removeEventListener("mousedown", onDown);
      if (timer) clearTimeout(timer);
    };
  }, [id]);

  if (clash)
    return (
      <span className="recording is-clash" role="alert">
        <Keys keys={clash.keys} /> {t("is used by “{action}”. Press other keys, or Esc to cancel.", { action: t(shortcutLabel(clash.other)) })}
      </span>
    );
  return (
    <span className="recording" role="status">
      {first ? (
        <>
          <Keys keys={first} /> {t("then… (a second key, or wait)")}
        </>
      ) : (
        t("Press the keys… Esc cancels")
      )}
    </span>
  );
}

/** When snoozed mail comes back: Tomorrow / Next week (morning), This evening, This weekend. */
function SnoozeTimesSection({ times, onChange }: { times: SnoozeTimes; onChange: (t: SnoozeTimes) => void }) {
  const time = (key: "morning" | "evening" | "weekendTime", label: string, description?: string) => (
    <Row label={label} description={description} htmlFor={`snooze-${key}`}>
      <input
        id={`snooze-${key}`}
        type="time"
        className="input input-sm"
        value={times[key]}
        onChange={(e) => {
          if (/^\d{2}:\d{2}$/.test(e.target.value)) onChange({ ...times, [key]: e.target.value });
        }}
      />
    </Row>
  );
  return (
    <Section title={t("Snooze times")} description={t("When snoozed mail comes back.")}>
      {time("morning", t("Morning"), t("Tomorrow, Next week and Next month."))}
      {time("evening", t("Evening"), t("This evening."))}
      <Row label={t("Weekend starts on")}>
        <Segmented label={t("Weekend starts on")} value={times.weekend} onChange={(v) => onChange({ ...times, weekend: v })} options={[{ value: "sat", label: t("Saturday") }, { value: "sun", label: t("Sunday") }]} />
      </Row>
      {time("weekendTime", t("Weekend time"), t("This weekend."))}
    </Section>
  );
}

export function ShortcutSettings() {
  const s = useSettings();
  const update = useUpdateSettings();
  const set: ShortcutSet = s.shortcuts;
  const bindings = resolveBindings(s.customShortcuts, set);
  const [recording, setRecording] = useState<string | null>(null);
  const groups = [...new Set(SHORTCUTS.map((x) => x.group))];
  const setKeys = (id: string, keys: string | undefined) => {
    const next = { ...s.customShortcuts };
    if (keys === undefined) delete next[id];
    else next[id] = keys;
    void update({ account: { customShortcuts: next } });
  };
  return (
    <Page title={t("Keyboard shortcuts")} description={set === "outlook" ? t("Press F1 on any screen to see them all. ⌘K or Ctrl+K opens the command palette.") : t("Press ? on any screen to see them all. ⌘K or Ctrl+K opens the command palette.")}>
      <Section>
        <Row
          label={t("Keys")}
          description={
            set === "outlook"
              ? t("Outlook's keys: Ctrl or ⌘ with a letter, Delete, Insert, F3. E is the only single letter.")
              : set === "off"
                ? t("Only shortcuts with ⌘ or Ctrl. For screen readers and keyboard tools that use the same keys.")
                : t("Gmail's single keys: E archives, J and K move, R replies.")
          }
        >
          <Segmented label={t("Keys")} value={set} onChange={(v) => void update({ account: { shortcuts: v } })} options={SHORTCUT_SETS.map((o) => ({ value: o.value, label: t(o.label) }))} />
        </Row>
      </Section>
      {groups.map((g) => (
        <Section key={g} title={t(g)}>
          {SHORTCUTS.filter((x) => x.group === g && bindings.has(x.id)).map((x) => {
            if (x.rebindable === false)
              return (
                <Row
                  key={x.id}
                  label={t(x.label)}
                  description={
                    <>
                      {t("Follows “Send with”.")} <Link to="/settings/reading">{t("Change it in Reading & sending")}</Link>
                    </>
                  }
                >
                  <span className="help-keys">
                    <Keys keys={s.sendShortcut} />
                  </span>
                </Row>
              );
            const keys = bindings.get(x.id) ?? "";
            const custom = s.customShortcuts[x.id] !== undefined;
            const extra = custom ? [] : defaultKeys(x, set).slice(1, 2);
            // Bindings saved before conflicts were refused can still overlap.
            const clash = recording === x.id ? null : findConflict(x.id, keys, s.customShortcuts, set);
            // "Off": single keys don't work, so they show as inactive.
            const inactive = set === "off" && keys !== "" && !keys.startsWith("mod+");
            return (
              <Row key={x.id} label={t(x.label)} description={clash ? <span className="error-text">{t("Also used by “{action}”: only one of them works. Change one.", { action: t(shortcutLabel(clash)) })}</span> : undefined}>
                <div className="inline-controls">
                  {recording === x.id ? (
                    <Recorder
                      id={x.id}
                      custom={s.customShortcuts}
                      set={set}
                      onCancel={() => setRecording(null)}
                      onDone={(combo) => {
                        setRecording(null);
                        setKeys(x.id, combo);
                        savedToast(t("Shortcut changed"));
                      }}
                    />
                  ) : (
                    <span className={inactive ? "help-keys is-inactive" : "help-keys"} title={inactive ? t("Turned off") : undefined}>
                      <Keys keys={keys} />
                      {extra.map((k) => (
                        <span key={k} className="help-keys">
                          <span className="keys-then">{t("or")}</span>
                          <Keys keys={k} />
                        </span>
                      ))}
                    </span>
                  )}
                  {/* mousedown would cancel a recording that is starting on the same click */}
                  <button type="button" className="btn btn-sm btn-ghost" onMouseDown={(e) => e.stopPropagation()} onClick={() => setRecording(recording === x.id ? null : x.id)}>
                    {recording === x.id ? t("Cancel") : t("Change")}
                  </button>
                  {keys !== "" && recording !== x.id && (
                    <button type="button" className="btn btn-sm btn-ghost" onClick={() => setKeys(x.id, "")}>
                      {t("Remove")}
                    </button>
                  )}
                  {custom && recording !== x.id && (
                    <button type="button" className="btn btn-sm btn-ghost" onClick={() => setKeys(x.id, undefined)}>
                      {t("Reset")}
                    </button>
                  )}
                </div>
              </Row>
            );
          })}
          {FIXED_KEYS.filter((x) => x.group === g && (x.id !== "fixed.tags" || set !== "off")).map((x) => (
            <Row key={x.id} label={t(x.label)} description={x.id === "fixed.tags" ? t("Tags in the order of the sidebar.") : t("Always this key.")}>
              <span className="help-keys">
                <Keys keys={x.keys} />
                {x.id === "fixed.tags" && (
                  <>
                    <span className="keys-then">{t("to")}</span>
                    <Keys keys="9" />
                  </>
                )}
              </span>
            </Row>
          ))}
        </Section>
      ))}
    </Page>
  );
}

export function AiSettings() {
  const mc = useMC();
  const s = useSettings();
  const hub = useSingleton("hub");
  const update = useUpdateSettings();
  const [provider, setProvider] = useState<AiProviderChoice>("anthropic");
  const [model, setModel] = useState("");
  const [baseUrl, setBaseUrl] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [busy, setBusy] = useState(false);
  const available = !!hub?.capabilities.includes("ai");
  const config = useLoad<AiConfig | null>(() => (available ? mc.api.ai.config() : Promise.resolve(null)), [mc, available]);
  const cfg = config.data;
  const screening = !!hub?.capabilities.includes("aiScreening");
  useEffect(() => {
    if (!cfg) return;
    setProvider(providerChoice(cfg));
    setModel(cfg.model);
    setBaseUrl(providerChoice(cfg) === "openai" ? "" : (cfg.baseUrl ?? ""));
  }, [cfg]);
  const save = async () => {
    if (busy) return;
    setBusy(true);
    try {
      const c = await mc.api.ai.setConfig({ ...providerRequest(provider, baseUrl), model: model || undefined, apiKey: apiKey || undefined });
      config.setData(() => c);
      setApiKey("");
      savedToast(t("AI settings saved"));
    } catch (e) {
      toast.error(t("The AI settings weren't saved. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Page title={t("AI assist")} description={screening ? t("Optional. You bring your own key. Your Hub talks to the AI service, and nothing is sent unless you press Summarize, Translate, Draft with AI or Check with AI, or switch on the scam check.") : t("Optional. You bring your own key. Your Hub talks to the AI service, and nothing is sent unless you press Summarize, Translate or Draft with AI.")}>
      {!available ? (
        <Section>
          <Row label={t("Your Hub doesn't offer AI assist yet")} description={t("Update the Hub to the latest version to use it.")} />
        </Section>
      ) : (
        <>
          <Section>
            <Row label={t("Show AI buttons")} description={t("Adds Summarize to conversations, Translate to messages and Draft with AI to replies.")}>
              <Switch checked={s.aiEnabled} onChange={(v) => void update({ account: { aiEnabled: v } })} label={t("Show AI buttons")} />
            </Row>
          </Section>
          <Section title={t("AI service")}>
            <Loaded load={config} what={t("the AI settings")}>
              {() => (
                <form
                  onSubmit={(e) => {
                    e.preventDefault();
                    void save();
                  }}
                >
                  <Row label={t("Provider")}>
                    <Segmented
                      label={t("Provider")}
                      value={provider}
                      // A model and an address belong to one service: switching doesn't carry them over.
                      onChange={(v) => {
                        const saved = !!cfg && providerChoice(cfg) === v;
                        setProvider(v);
                        setModel(saved ? cfg.model : "");
                        setBaseUrl(saved && v === "openai-compatible" ? (cfg.baseUrl ?? "") : "");
                      }} options={[{ value: "anthropic", label: "Anthropic" }, { value: "openai", label: "OpenAI" }, { value: "openai-compatible", label: t("Other (OpenAI-compatible)") }]} />
                  </Row>
                  <Row label={t("Model")} htmlFor="ai-model" description={provider === "anthropic" ? t("Leave it empty to use Haiku for summaries and Sonnet for drafting. A model you enter is used for both.") : t("The model name your service expects. It's used for summaries and drafting.")}>
                    <input id="ai-model" className="input input-sm" value={model} placeholder={provider === "anthropic" ? t("Automatic") : provider === "openai" ? "" : "llama3.1"} onChange={(e) => setModel(e.target.value)} spellCheck={false} />
                  </Row>
                  {provider === "openai-compatible" && (
                    <Row label={t("Web address")} htmlFor="ai-url" description={t("For example http://ollama.local:11434/v1")}>
                      <input id="ai-url" className="input input-sm" type="url" value={baseUrl} onChange={(e) => setBaseUrl(e.target.value)} spellCheck={false} />
                    </Row>
                  )}
                  <Row label={t("API key")} htmlFor="ai-key" description={cfg?.hasKey ? t("A key is saved on your Hub. Enter a new one to replace it.") : t("Saved on your Hub, encrypted.")}>
                    <input id="ai-key" className="input input-sm input-mono" type="password" value={apiKey} onChange={(e) => setApiKey(e.target.value)} placeholder={cfg?.hasKey ? "••••••••" : ""} autoComplete="off" />
                  </Row>
                  <div className="set-row set-row-end">
                    <button type="submit" className="btn btn-primary btn-sm" disabled={busy}>
                      {busy ? <Spinner size={12} /> : null} {t("Save")}
                    </button>
                  </div>
                </form>
              )}
            </Loaded>
          </Section>
          {screening && (
            <Section title={t("Scam check")} description={t("Only mail from people you don't know is checked. Its sender, subject, links and text are sent to your AI provider. Postern's own checks always run, also without AI.")}>
              <Row label={t("Check new mail for scams")} htmlFor="ai-screening" description={cfg && !providerReady(cfg) ? t("Set up and save an AI service above first.") : undefined}>
                <select id="ai-screening" className="select select-sm" disabled={!providerReady(cfg)} value={s.aiScreening ?? "off"} onChange={(e) => void update({ account: { aiScreening: e.target.value as AiScreening } })}>
                  <option value="off">{t("Off")}</option>
                  <option value="rate">{t("Show a rating")}</option>
                  <option value="spam">{t("Show a rating and move scams to Spam")}</option>
                </select>
              </Row>
            </Section>
          )}
        </>
      )}
    </Page>
  );
}

export { ColorPicker };
