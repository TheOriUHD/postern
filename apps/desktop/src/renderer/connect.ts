/** "Connect to your Hub" screen. */
import type { CheckError, CheckResult, ConnectMode, LocalState, RecentHub } from "../shared/ipc";
import { $, iconSvg, setDetails } from "./local-api";
import { tr } from "../shared/i18n.ts";

const api = window.mcLocal;

const form = $("connect-form") as HTMLFormElement;
const input = $("hub-url") as HTMLInputElement;
const connectBtn = $("connect") as HTMLButtonElement;
const status = $("status");
const statusIcon = $("status-icon");
const statusTitle = $("status-title");
const statusDetail = $("status-detail");
const statusRaw = $("status-raw");
const statusActions = $("status-actions");
const progressActions = $("progress-actions");
const showSignIn = $("show-sign-in") as HTMLButtonElement;
const cancelConnect = $("cancel-connect") as HTMLButtonElement;
const confirmInsecure = $("confirm-insecure") as HTMLButtonElement;
const dismiss = $("dismiss") as HTMLButtonElement;
const recentSection = $("recent");
const recentList = $("recent-list");
const embeddedBtn = $("embedded") as HTMLButtonElement;
const docsBtn = $("docs") as HTMLButtonElement;
const backBtn = $("back") as HTMLButtonElement;
const backLabel = $("back-label");
const version = $("version");
const modeOption = $("mode-option");
const throughHub = $("through-hub") as HTMLInputElement;
const throughHubHint = $("through-hub-hint");
const devHint = $("dev-hint");
const plusBtn = $("plus-sign-in") as HTMLButtonElement;

let state: LocalState | null = null;
let busy = false;
let pendingInsecure: string | null = null;

type Kind = "error" | "warn" | "ok" | "info";

function show(kind: Kind, title: string, detail = "", o: { confirm?: boolean; raw?: string | undefined } = {}): void {
  status.className = `notice ${kind}`;
  statusIcon.innerHTML = iconSvg(kind);
  statusTitle.textContent = title;
  statusDetail.textContent = detail;
  statusDetail.hidden = !detail;
  setDetails(statusRaw, o.raw);
  statusActions.hidden = !o.confirm;
  progressActions.hidden = true;
  status.hidden = false;
  input.setAttribute("aria-invalid", kind === "error" ? "true" : "false");
}

function clearStatus(): void {
  status.hidden = true;
  pendingInsecure = null;
  input.removeAttribute("aria-invalid");
}

function setBusy(on: boolean, label?: string): void {
  busy = on;
  connectBtn.setAttribute("aria-busy", on ? "true" : "false");
  connectBtn.disabled = on;
  input.readOnly = on;
  embeddedBtn.disabled = on;
  plusBtn.disabled = on;
  throughHub.disabled = on || !state?.direct.available;
  if (on && label) show("info", label);
  if (!on) progressActions.hidden = true;
}

/** After a failure the next thing the user does is fix the address: put the cursor there. */
function showError(err: CheckError): void {
  show("error", err.title, err.detail, { raw: err.raw });
  input.focus();
  input.select();
}

function chosenMode(): ConnectMode {
  return throughHub.checked || !state?.direct.available ? "remote" : "direct";
}

function foundMessage(res: Extract<CheckResult, { ok: true }>, mode: ConnectMode): [string, string] {
  const name = res.info.name || new URL(res.url).host;
  const found = tr("Found {name}", { name });
  // Behind Cloudflare Access its sign-in page comes first.
  if (res.gateway === "cloudflare-access") return [found, tr("Protected by Cloudflare Access: you'll confirm your email first.")];
  if (res.info.setupRequired) return [found, tr("This Hub is new. You'll create its first account next.")];
  if (mode === "direct") return [found, tr("Opening its sign-in page…")];
  return [found, tr("Opening it…")];
}

async function connect(raw: string, allowInsecure = false, modeOverride?: ConnectMode): Promise<void> {
  if (busy) return;
  const value = raw.trim();
  if (!value) {
    show("error", tr("Enter your Hub's address"), tr("For example https://mail.example.com, or the Tailscale name of your server."));
    input.focus();
    return;
  }
  setBusy(true, tr("Looking for your Hub…"));
  try {
    const checked = await api.check(value);
    if (!checked.ok) {
      showError(checked);
      return;
    }
    input.value = checked.url;
    if (checked.insecure && !allowInsecure) {
      pendingInsecure = checked.url;
      show(
        "warn",
        tr("This connection isn't encrypted"),
        tr("{host} uses plain HTTP, so your password and mail travel unprotected over the network. Prefer HTTPS (a reverse proxy) or Tailscale.", { host: new URL(checked.url).host }),
        { confirm: true },
      );
      confirmInsecure.focus();
      return;
    }
    const mode = modeOverride ?? chosenMode();
    const [title, detail] = foundMessage(checked, mode);
    show("ok", title, detail);
    // The Hub was just checked: the main process connects without asking it again.
    const used = await api.use(checked.url, true, mode);
    if (!used.ok) {
      if (used.code === "cancelled") clearStatus();
      else if (used.code === "sign_in_cancelled") show("info", used.title, used.detail);
      else showError(used);
    }
    // On success the main process opens the app and closes this window.
  } catch (err) {
    console.error(err);
    show("error", tr("Something went wrong"), tr("Postern couldn't finish connecting. Try again; if this keeps happening, quit Postern and open it again."), { raw: String(err) });
    input.focus();
  } finally {
    setBusy(false);
  }
}

/**
 * "Continue with Postern+": the browser opens the Postern+ sign-in; the app waits for it to come
 * back (with "Cancel"), then opens the user's Hub the way the checkbox below says.
 */
async function connectPlus(): Promise<void> {
  if (busy) return;
  clearStatus();
  setBusy(true, tr("Waiting for you to sign in in your browser…"));
  try {
    const res = await api.plusSignIn(chosenMode());
    if (!res.ok) {
      if (res.code === "cancelled") clearStatus();
      else show(res.code === "sign_in_cancelled" ? "info" : "error", res.title, res.detail, { raw: res.raw });
    }
    // On success the main process opens the app and closes this window.
  } catch (err) {
    console.error(err);
    show("error", tr("Something went wrong"), tr("Postern couldn't finish signing in. Try again; if this keeps happening, quit Postern and open it again."), { raw: String(err) });
  } finally {
    setBusy(false);
    // Whatever the error says is about Postern+, not the address field.
    input.removeAttribute("aria-invalid");
  }
}

// Deterministic avatar colors (calm, mid-saturation).
const AVATAR = ["#3b6cf6", "#0f9d8a", "#c2410c", "#7c3aed", "#b45309", "#0369a1", "#be185d", "#4d7c0f"];
function avatarColor(s: string): string {
  let h = 0;
  for (let i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) >>> 0;
  return AVATAR[h % AVATAR.length] ?? AVATAR[0]!;
}

function renderRecent(list: RecentHub[]): void {
  recentList.replaceChildren();
  recentSection.hidden = list.length === 0;
  for (const hub of list) {
    const host = (() => {
      try {
        return new URL(hub.url).host;
      } catch {
        return hub.url;
      }
    })();
    const li = document.createElement("li");
    li.className = "recent-row";

    const item = document.createElement("button");
    item.type = "button";
    item.className = "recent-item";
    item.title = hub.url;
    const avatar = document.createElement("span");
    avatar.className = "avatar";
    avatar.textContent = (hub.name || host).trim().charAt(0).toUpperCase() || "H";
    avatar.style.background = avatarColor(hub.url);
    const text = document.createElement("span");
    text.className = "recent-text";
    const name = document.createElement("span");
    name.className = "recent-name";
    // "This computer" is what a Hub run here is called when it has no name of its own.
    const own = hub.name && hub.name !== "This computer" && hub.name !== tr("This computer") ? hub.name : "";
    name.textContent = hub.embedded ? (own ? tr("{name} (this computer)", { name: own }) : tr("This computer (this computer)")) : hub.name || host;
    const hostEl = document.createElement("span");
    hostEl.className = "recent-host";
    // The same words as the checkbox above.
    const address = hub.url.replace(/^https:\/\//, "");
    hostEl.textContent = hub.mode === "remote" && state?.direct.available ? tr("{address} · mail not kept on this computer", { address }) : address;
    text.append(name, hostEl);
    item.append(avatar, text);
    item.addEventListener("click", () => {
      if (hub.embedded || hub.mode === "embedded") void startEmbedded();
      else {
        input.value = hub.url;
        // Entries from before this choice existed follow the checkbox.
        const mode: ConnectMode = hub.mode === "direct" || hub.mode === "remote" ? hub.mode : chosenMode();
        throughHub.checked = mode === "remote";
        void connect(hub.url, false, mode);
      }
    });

    const remove = document.createElement("button");
    remove.type = "button";
    remove.className = "remove";
    remove.setAttribute("aria-label", tr("Remove {name} from this computer", { name: hub.name || host }));
    remove.title = tr("Remove from this computer");
    remove.innerHTML =
      '<svg viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="m4 4 8 8M12 4l-8 8" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/></svg>';
    remove.addEventListener("click", async (e) => {
      e.stopPropagation();
      // The main process asks first when this also signs the computer out or deletes mail kept here.
      renderRecent(await api.removeRecent(hub.url));
      input.focus();
    });

    li.append(item, remove);
    recentList.append(li);
  }
}

async function startEmbedded(): Promise<void> {
  if (busy) return;
  setBusy(true, tr("Starting your Hub on this computer…"));
  try {
    const res = await api.startEmbedded();
    if (!res.ok) showError(res);
    else show("ok", tr("Your Hub is running"), tr("Opening it now…"));
  } catch (err) {
    console.error(err);
    show("error", tr("Something went wrong"), tr("Postern couldn't start a Hub on this computer. Try again."), { raw: String(err) });
  } finally {
    setBusy(false);
  }
}

form.addEventListener("submit", (e) => {
  e.preventDefault();
  void connect(input.value);
});
input.addEventListener("input", () => {
  if (!busy && !status.hidden && !status.classList.contains("info")) clearStatus();
});
confirmInsecure.addEventListener("click", () => {
  const url = pendingInsecure;
  pendingInsecure = null;
  if (url) void connect(url, true);
});
dismiss.addEventListener("click", () => {
  clearStatus();
  input.focus();
  input.select();
});
embeddedBtn.addEventListener("click", () => void startEmbedded());
plusBtn.addEventListener("click", () => void connectPlus());
docsBtn.addEventListener("click", () => {
  if (state) api.openLink(state.docsUrl);
});
backBtn.addEventListener("click", () => api.cancel());
showSignIn.addEventListener("click", () => api.showSignIn());
cancelConnect.addEventListener("click", () => {
  cancelConnect.disabled = true;
  api.cancelConnect();
});
for (const chip of document.querySelectorAll<HTMLButtonElement>("[data-fill]")) {
  chip.addEventListener("click", () => {
    input.value = chip.dataset.fill ?? "";
    clearStatus();
    input.focus();
  });
}
document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape") return;
  if (busy && !progressActions.hidden) api.cancelConnect();
  else if (state?.currentHub && !busy) api.cancel();
});

// Signing in and starting can take a while: say what is happening, with a way out.
api.onProgress((p) => {
  if (!busy) return;
  show("info", p.title, p.detail);
  progressActions.hidden = false;
  cancelConnect.disabled = false;
  showSignIn.hidden = !p.signInWindow;
});

async function init(): Promise<void> {
  state = await api.state();
  version.textContent = `v${state.version}`;
  embeddedBtn.hidden = !state.embedded.available;
  devHint.hidden = !state.dev; // a shortcut for people working on Postern itself
  renderRecent(state.recent);
  if (state.currentHub) {
    backBtn.hidden = false;
    backLabel.textContent = tr("Back to {name}", { name: state.currentHub.name });
  }
  if (!state.direct.available) {
    // This copy can't keep mail on this computer: only the Hub's web app.
    throughHub.checked = true;
    throughHub.disabled = true;
    modeOption.classList.add("is-disabled");
    throughHubHint.textContent = tr("This copy of Postern can't keep mail on this computer, so it shows your Hub's web app.");
  } else {
    throughHub.checked = state.currentHub?.mode === "remote";
    if (!state.direct.persistentSignIn) {
      throughHubHint.textContent += ` ${tr("This computer has no secure key storage, so you'll sign in again after restarting Postern.")}`;
    }
  }
  if (state.prefill) input.value = state.prefill;
  if (state.notice) show(state.notice.kind, state.notice.title, state.notice.detail, { raw: state.notice.raw });
  // A known Hub that only needs a sign-in (signed out, first launch after a restore): go straight to it.
  if (state.autoConnect && state.prefill) void connect(state.prefill);
}

void init();
