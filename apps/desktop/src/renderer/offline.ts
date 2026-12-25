/**
 * Shown inside an app window when the app can't be reached. Three kinds:
 * - "hub": the Hub doesn't answer (retries on its own, with a countdown);
 * - "restarting": Postern (or the Hub on this computer) is coming back by itself;
 * - "stopped": it stopped for good until the user tries again.
 * "Try again" only ever reports success when the app really is back.
 */
import { $, setDetails } from "./local-api";
import { tr } from "../shared/i18n.ts";

const api = window.mcLocal;
const params = new URLSearchParams(location.search);
const target = params.get("url") ?? "";
const kind = params.get("kind") === "restarting" ? "restarting" : params.get("kind") === "stopped" ? "stopped" : "hub";

const title = $("title");
const detail = $("detail");
const host = $("host");
const glyph = $("glyph");
const spinner = $("spinner");
const retryBtn = $("retry") as HTMLButtonElement;
const logsBtn = $("logs") as HTMLButtonElement;
const changeBtn = $("change") as HTMLButtonElement;
const countdown = $("countdown");
const raw = $("raw");

function setText(t: string, d: string, technical?: string | null): void {
  title.textContent = t;
  detail.textContent = d;
  document.title = t; // the window's title says the same as the page
  setDetails(raw, technical);
}

setText(
  params.get("title") || (kind === "hub" ? tr("Can't reach your Hub") : tr("Postern is restarting…")),
  params.get("detail") || (kind === "hub" ? tr("Postern couldn't connect to your Hub.") : ""),
  params.get("raw"),
);

if (kind === "hub") {
  // Which server this is about; never the app's own address on this computer.
  try {
    host.textContent = new URL(target).host;
    host.hidden = false;
  } catch {
    host.hidden = true;
  }
} else {
  changeBtn.hidden = kind === "restarting";
  logsBtn.hidden = kind !== "stopped";
}
if (kind === "restarting") {
  glyph.hidden = true;
  spinner.hidden = false;
  retryBtn.hidden = true;
}

const DELAYS = kind === "restarting" ? [2, 3, 5] : [5, 10, 20, 30];
let attempt = 0;
let timer: number | undefined;
let busy = false;

function schedule(): void {
  window.clearInterval(timer);
  if (kind === "stopped") {
    countdown.textContent = "";
    return;
  }
  let left = DELAYS[Math.min(attempt, DELAYS.length - 1)] ?? 30;
  const tick = () => {
    countdown.textContent = kind === "restarting" ? "" : tr("Trying again in {seconds} s", { seconds: left });
    if (left-- <= 0) void retry();
  };
  tick();
  timer = window.setInterval(tick, 1000);
}

async function retry(): Promise<void> {
  if (busy) return;
  busy = true;
  window.clearInterval(timer);
  retryBtn.setAttribute("aria-busy", "true");
  retryBtn.disabled = true;
  countdown.textContent = kind === "hub" ? tr("Connecting…") : kind === "stopped" ? tr("Starting…") : "";
  try {
    // While it restarts by itself the page only asks whether it is back; "Try again" really tries.
    const res = await api.retry(target, kind === "restarting");
    if (res.ok) {
      countdown.textContent = tr("Opening…");
      return; // the main process loads the app into this window
    }
    // Still restarting: keep the calm wording and keep trying; anything else is news.
    if (kind !== "restarting" || res.code !== "engine_failed") setText(res.title, res.detail, res.raw);
  } catch (err) {
    console.error(err);
    setDetails(raw, String(err));
  } finally {
    busy = false;
    retryBtn.removeAttribute("aria-busy");
    retryBtn.disabled = false;
  }
  attempt++;
  schedule();
}

retryBtn.addEventListener("click", () => void retry());
logsBtn.addEventListener("click", () => api.openLogs());
changeBtn.addEventListener("click", () => api.change());
window.addEventListener("online", () => {
  if (kind === "hub") void retry();
});
schedule();
