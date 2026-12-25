import type { HubUpdateStatus } from "@postern/protocol";
import { serverSentence } from "../../lib/errors";
import { currentLanguage, t } from "../../lib/i18n";

/** What Settings › Admin › Updates shows for a HubUpdateStatus. */
export interface UpdateView {
  /** One plain sentence: where the Hub stands. */
  text: string;
  tone: "ok" | "warn" | "error" | "muted";
  /** A second line: why it failed, what it waits for. */
  detail?: string;
  /** Offer "Update now". */
  canUpdateNow: boolean;
  /** The Hub can update itself: offer "Update automatically". */
  showAuto: boolean;
  /** How to update by hand, when the Hub can't. */
  howTo?: string;
  /** Keep asking the Hub (something is under way). */
  poll: boolean;
}

const BUSY_WORDS: Record<string, () => string> = {
  send: () => t("a message is being sent"),
  "provider write": () => t("a change is being saved to a mail provider"),
  backup: () => t("a backup is being written"),
};

/** "a message is being sent and a backup is being written" */
export function busyText(kinds: string[] | undefined): string {
  const parts = (kinds ?? []).map((k) => BUSY_WORDS[k]?.() ?? k);
  if (!parts.length) return "";
  if (parts.length === 1) return parts[0]!;
  return t("{first} and {last}", { first: parts.slice(0, -1).join(", "), last: parts[parts.length - 1]! });
}

const isRelease = (v: string) => /^v?\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$/.test(v);

/** The status in words. `future` formats a time ahead ("in 5 minutes"). */
export function updateView(st: HubUpdateStatus, future: (iso: string) => string): UpdateView {
  const latest = st.latest?.version;
  const working = st.state === "checking" || st.state === "downloading" || st.state === "waiting" || st.state === "installing";
  const view: UpdateView = {
    text: "",
    tone: "muted",
    canUpdateNow: st.canInstall && st.available && !working,
    showAuto: st.canInstall || st.method === "systemd" || st.method === "docker" || st.method === "windows",
    howTo: st.canInstall ? undefined : st.howTo,
    poll: working,
  };
  if (st.problem) view.detail = st.problem;

  switch (st.state) {
    case "checking":
      return { ...view, text: t("Checking for updates…") };
    case "downloading":
      return { ...view, text: t("Downloading version {version}…", { version: latest ?? "" }) };
    case "waiting": {
      const busy = busyText(st.busy);
      return { ...view, text: t("Version {version} is ready. It installs as soon as your Hub is quiet.", { version: latest ?? "" }), detail: busy ? t("Waiting while {what}.", { what: busy }) : undefined };
    }
    case "installing":
      return { ...view, text: t("Installing version {version}. Your Hub restarts in a moment.", { version: latest ?? "" }) };
  }

  if (st.error && st.failedVersion && st.failedVersion === latest && st.available) {
    let detail = currentLanguage() === "en" ? st.error : (serverSentence(st.error) ?? "");
    if (st.retryAt && st.auto && st.canInstall) detail = `${detail} ${t("Trying again {when}.", { when: future(st.retryAt) })}`.trim();
    return { ...view, text: t("Updating to version {version} didn't work.", { version: st.failedVersion }), tone: "error", detail };
  }
  if (!latest) {
    if (st.checkError) return { ...view, text: t("Couldn't check for updates."), tone: "warn", detail: currentLanguage() === "en" ? st.checkError : (serverSentence(st.checkError) ?? undefined) };
    return { ...view, text: t("Not checked yet.") };
  }
  if (!isRelease(st.current)) {
    return { ...view, text: t("This Hub was built from source. The newest release is {version}.", { version: latest }), canUpdateNow: false };
  }
  if (st.available) {
    const how = st.canInstall ? (st.auto ? t("It installs automatically when your Hub is quiet.") : t("Install it with Update now.")) : t("Update your Hub as described below.");
    return { ...view, text: t("Version {version} is available. {how}", { version: latest, how }) };
  }
  const checkReason = currentLanguage() === "en" ? st.checkError : serverSentence(st.checkError);
  return { ...view, text: t("Up to date."), tone: "ok", detail: checkReason ? t("The last check didn't work: {reason}", { reason: checkReason }) : view.detail };
}

/** Channel choices. */
export const CHANNELS: Array<{ value: HubUpdateStatus["channel"]; label: () => string }> = [
  { value: "stable", label: () => t("Stable") },
  { value: "beta", label: () => t("Beta") },
];
