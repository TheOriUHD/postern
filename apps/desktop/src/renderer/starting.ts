/**
 * The main window from launch until the app is loaded: logo and spinner in
 * the app's own colours, a line of text once it takes more than a moment, and
 * a plain explanation with ways forward when starting failed.
 */
import type { StartupState } from "../shared/ipc";
import { $, setDetails } from "./local-api";

const api = window.mcLocal;
const progress = $("progress");
const failed = $("failed");
const note = $("note");
const title = $("title");
const detail = $("detail");
const raw = $("raw");
const retryBtn = $("retry") as HTMLButtonElement;
const logsBtn = $("logs") as HTMLButtonElement;
const changeBtn = $("change") as HTMLButtonElement;

/** A start that takes this long gets a line of text; a quick one never flashes any. */
const NOTE_AFTER_MS = 1200;
const SLOW_AFTER_MS = 12_000;
let timers: number[] = [];

function render(s: StartupState): void {
  for (const t of timers) window.clearTimeout(t);
  timers = [];
  retryBtn.removeAttribute("aria-busy");
  retryBtn.disabled = false;
  if (s.phase === "failed") {
    progress.hidden = true;
    failed.hidden = false;
    title.textContent = s.title;
    detail.textContent = s.detail;
    setDetails(raw, s.raw);
    document.title = s.title;
    retryBtn.focus();
    return;
  }
  failed.hidden = true;
  progress.hidden = false;
  document.title = s.hubName || "Postern";
  note.textContent = "";
  timers.push(window.setTimeout(() => (note.textContent = s.note), NOTE_AFTER_MS));
  if (s.slowNote) timers.push(window.setTimeout(() => (note.textContent = s.slowNote), SLOW_AFTER_MS));
}

retryBtn.addEventListener("click", () => {
  retryBtn.setAttribute("aria-busy", "true");
  retryBtn.disabled = true;
  // The page hears about progress and the outcome through onStartup.
  void api.retryStart().catch((err) => console.error(err));
});
logsBtn.addEventListener("click", () => api.openLogs());
changeBtn.addEventListener("click", () => api.change());

api.onStartup(render);
void api.startup().then(render);
