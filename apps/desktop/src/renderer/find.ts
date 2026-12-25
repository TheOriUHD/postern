/** The "Find on Page" bar (its own small view in the corner of an app window). */
import { $ } from "./local-api";
import { tr } from "../shared/i18n.ts";

const api = window.mcLocal;
const form = $("find-form") as HTMLFormElement;
const input = $("find-text") as HTMLInputElement;
const count = $("find-count");

function search(): void {
  api.find({ action: "find", text: input.value });
  if (!input.value) count.textContent = "";
}

input.addEventListener("input", search);
form.addEventListener("submit", (e) => {
  e.preventDefault();
  if (input.value) api.find({ action: "next" });
});
input.addEventListener("keydown", (e) => {
  if (e.key === "Escape") {
    e.preventDefault();
    api.find({ action: "close" });
  } else if (e.key === "Enter" && e.shiftKey) {
    e.preventDefault();
    if (input.value) api.find({ action: "previous" });
  }
});
$("find-prev").addEventListener("click", () => input.value && api.find({ action: "previous" }));
$("find-next").addEventListener("click", () => input.value && api.find({ action: "next" }));
$("find-close").addEventListener("click", () => api.find({ action: "close" }));

api.onFindResult((r) => {
  if (r.matches < 0) {
    // Asked for again (menu or shortcut): ready to type over the old text.
    input.focus();
    input.select();
    return;
  }
  count.textContent = !input.value ? "" : r.matches === 0 ? tr("No matches") : tr("{active} of {matches}", { active: r.active, matches: r.matches });
  count.classList.toggle("none", !!input.value && r.matches === 0);
});
input.focus();
