/** "Desktop App Options": settings of this computer (see main/options.ts). Every change applies at once. */
import type { DesktopOptions, DesktopOptionsPatch } from "../shared/ipc";
import { checkGlobalShortcut, displayShortcut, shortcutFromKeyEvent, type ShortcutPlatform } from "../shared/shortcut-policy";
import { $ } from "./local-api";

const api = window.mcLocal;
const platform = (api.platform === "darwin" || api.platform === "win32" ? api.platform : "linux") as ShortcutPlatform;
const isMac = platform === "darwin";

const check = (id: string) => $(id) as HTMLInputElement;
const quickEnabled = check("quick-enabled");
const quickRow = $("quick-row");
const quickHint = $("quick-hint");
const quickStatus = $("quick-status");
const quickRecord = $("quick-record") as HTMLButtonElement;
const trayEnabled = check("tray-enabled");
const keepRow = $("keep-row");
const keepEnabled = check("keep-enabled");
const loginRow = $("login-row");
const loginEnabled = check("login-enabled");
const loginHint = $("login-hint");
const loginHiddenRow = $("login-hidden-row");
const loginHidden = check("login-hidden");
const spellEnabled = check("spell-enabled");
const updatesAuto = check("updates-auto");
const updatesBeta = check("updates-beta");
const spellHint = $("spell-hint");
const spellLangs = $("spell-langs");
const defaultMake = $("default-make") as HTMLButtonElement;
const defaultBadge = $("default-badge");
const defaultHint = $("default-hint");
const mailGroup = $("mail-group");
const mailList = $("mail-list");
const updatesCheck = $("updates-check") as HTMLButtonElement;

let options: DesktopOptions | null = null;
let recording = false;
let recordError: string | null = null;

function bytes(n: number): string {
  const units = ["KB", "MB", "GB", "TB"];
  let v = n / 1024;
  let i = 0;
  while (v >= 1000 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v >= 100 || i === 0 ? Math.round(v) : v.toFixed(1)} ${units[i]}`;
}

let names: Intl.DisplayNames | null = null;
function languageName(code: string): string {
  try {
    names ??= new Intl.DisplayNames(["en"], { type: "language" });
    return names.of(code) ?? code;
  } catch {
    return code;
  }
}

function render(o: DesktopOptions): void {
  options = o;
  // Quick compose
  quickEnabled.checked = o.quickCompose.enabled;
  quickRow.hidden = !o.quickCompose.enabled;
  quickHint.textContent = o.quickCompose.enabled
    ? "Works while you're in any other app. Choose a shortcut nothing else uses."
    : "Off: Postern takes no shortcut away from other apps.";
  quickRecord.textContent = recording ? "Press the shortcut…" : o.quickCompose.display || "Record Shortcut";
  quickRecord.classList.toggle("recording", recording);
  const problem = recordError ?? o.quickCompose.error;
  quickStatus.textContent = recording ? "Press Esc to keep the current one." : (problem ?? (o.quickCompose.registered ? "Click the shortcut to record another one." : ""));
  quickStatus.classList.toggle("problem", !recording && !!problem);

  // Background
  $("tray-label").textContent = isMac ? "Show Postern in the menu bar" : "Show Postern's icon near the clock";
  trayEnabled.checked = o.trayIcon.enabled;
  $("tray-hint").textContent = o.trayIcon.available ? "Unread count and New Message, one click away." : "This desktop doesn't offer a place for the icon.";
  keepRow.hidden = !o.keepRunning.applies;
  keepEnabled.checked = o.keepRunning.enabled && o.trayIcon.enabled;
  keepEnabled.disabled = !o.trayIcon.enabled;
  loginRow.classList.toggle("is-disabled", !o.openAtLogin.available);
  loginEnabled.disabled = !o.openAtLogin.available;
  loginEnabled.checked = o.openAtLogin.enabled;
  loginHint.textContent = o.openAtLogin.available ? "New mail is announced without opening Postern yourself." : "Not available in this copy of Postern. Add it to your system's startup apps instead.";
  loginHiddenRow.hidden = !o.openAtLogin.enabled || !o.openAtLogin.hiddenAvailable;
  loginHidden.checked = o.openAtLogin.hidden;

  // Spelling
  spellEnabled.checked = o.spellcheck.enabled;
  spellHint.textContent = o.spellcheck.systemManaged ? "Uses your Mac's spelling languages (System Settings → Keyboard)." : "Choose every language you write in.";
  spellLangs.hidden = o.spellcheck.systemManaged || !o.spellcheck.enabled || o.spellcheck.available.length === 0;
  if (!spellLangs.hidden) {
    const sorted = [...o.spellcheck.available].sort((a, b) => languageName(a).localeCompare(languageName(b)));
    spellLangs.replaceChildren(
      ...sorted.map((code) => {
        const label = document.createElement("label");
        label.className = "lang";
        const box = document.createElement("input");
        box.type = "checkbox";
        box.checked = o.spellcheck.languages.includes(code);
        box.addEventListener("change", () => {
          const current = new Set(options?.spellcheck.languages ?? []);
          if (box.checked) current.add(code);
          else current.delete(code);
          void save({ spellcheck: { languages: [...current] } });
        });
        const text = document.createElement("span");
        text.textContent = languageName(code);
        label.append(box, text);
        return label;
      }),
    );
  }

  // Default mail app
  defaultMake.hidden = o.defaultMailApp;
  defaultBadge.hidden = !o.defaultMailApp;
  defaultHint.textContent = o.defaultMailApp ? "Email links on this computer open in Postern." : "Open email links on this computer in Postern.";

  // Mail on this computer
  mailGroup.hidden = o.localMail.length === 0;
  mailList.replaceChildren(
    ...o.localMail.map((m) => {
      const li = document.createElement("li");
      li.className = "row";
      const text = document.createElement("div");
      text.className = "row-text";
      const label = document.createElement("span");
      label.className = "row-label";
      label.textContent = m.name;
      const hint = document.createElement("p");
      hint.className = "row-hint";
      hint.textContent = `${bytes(m.bytes)} · ${m.current ? "in use now" : "not in use"}`;
      text.append(label, hint);
      li.append(text);
      if (!m.current) {
        const remove = document.createElement("button");
        remove.type = "button";
        remove.className = "secondary";
        remove.textContent = "Remove…";
        remove.addEventListener("click", () => void api.optionsAction({ removeLocalMail: m.hubUrl }).then(render));
        li.append(remove);
      }
      return li;
    }),
  );

  // About
  $("version").textContent = `Postern ${o.version}`;
  $("updates-hint").textContent = o.updates.enabled ? (o.updates.auto ? "Updates install by themselves." : "Automatic checks are off.") : o.updates.reason;
  $("updates-auto-row").hidden = !o.updates.enabled;
  $("updates-channel-row").hidden = !o.updates.enabled;
  updatesAuto.checked = o.updates.auto;
  updatesBeta.checked = o.updates.channel === "beta";
}

async function save(patch: DesktopOptionsPatch): Promise<void> {
  render(await api.setOptions(patch));
}

quickEnabled.addEventListener("change", () => {
  recordError = null;
  void save({ quickCompose: { enabled: quickEnabled.checked } });
});
quickRecord.addEventListener("click", () => {
  recording = !recording;
  recordError = null;
  if (options) render(options);
});
window.addEventListener(
  "keydown",
  (e) => {
    if (!recording) return;
    e.preventDefault();
    e.stopPropagation();
    if (e.key === "Escape") {
      recording = false;
      if (options) render(options);
      return;
    }
    const accelerator = shortcutFromKeyEvent(e, platform);
    if (!accelerator) return; // only modifiers so far
    const verdict = checkGlobalShortcut(accelerator, platform);
    recording = false;
    if (!verdict.ok) {
      recordError = `${displayShortcut(accelerator, platform)}: ${verdict.reason}`;
      if (options) render(options);
      return;
    }
    recordError = null;
    void save({ quickCompose: { enabled: true, accelerator: verdict.accelerator } });
  },
  true,
);
trayEnabled.addEventListener("change", () => void save({ trayIcon: trayEnabled.checked }));
keepEnabled.addEventListener("change", () => void save({ keepRunning: keepEnabled.checked }));
loginEnabled.addEventListener("change", () => void save({ openAtLogin: { enabled: loginEnabled.checked } }));
loginHidden.addEventListener("change", () => void save({ openAtLogin: { hidden: loginHidden.checked } }));
spellEnabled.addEventListener("change", () => void save({ spellcheck: { enabled: spellEnabled.checked } }));
defaultMake.addEventListener("click", () => void api.optionsAction("make-default-mail-app").then(render));
updatesAuto.addEventListener("change", () => void save({ updates: { auto: updatesAuto.checked } }));
updatesBeta.addEventListener("change", () => void save({ updates: { channel: updatesBeta.checked ? "beta" : "stable" } }));
updatesCheck.addEventListener("click", () => void api.optionsAction("check-for-updates").then(render));
$("logs-open").addEventListener("click", () => void api.optionsAction("open-logs"));

api.onOptions(render);
void api.options().then(render);
