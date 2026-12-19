// The site's script: the theme switch, the copy buttons and the Postern+ entry in the header.
// Without it the page stays light, the commands can still be selected and copied by hand, and
// the Postern+ entry goes to the sign-in page (which sends signed-in people on to the portal).

const root = document.documentElement;
const KEY = "postern-site-theme";
const de = root.lang === "de";
const T = de
  ? { dark: "Dunkles Design verwenden", light: "Helles Design verwenden", copy: "Kopieren", copied: "Kopiert", manual: "Markieren und kopieren" }
  : { dark: "Use dark theme", light: "Use light theme", copy: "Copy", copied: "Copied", manual: "Select and copy" };

function setTheme(theme, remember) {
  root.dataset.theme = theme;
  if (remember) {
    try {
      localStorage.setItem(KEY, theme);
    } catch {
      /* private mode: the choice lasts for this page only */
    }
  }
  const toggle = document.querySelector("[data-theme-toggle]");
  if (toggle) {
    toggle.setAttribute("aria-label", theme === "dark" ? T.light : T.dark);
  }
}

const toggle = document.querySelector("[data-theme-toggle]");
if (toggle) {
  toggle.hidden = false;
  setTheme(root.dataset.theme === "dark" ? "dark" : "light", false);
  toggle.addEventListener("click", () => setTheme(root.dataset.theme === "dark" ? "light" : "dark", true));
}

for (const button of document.querySelectorAll("[data-copy]")) {
  const code = button.parentElement?.querySelector("code");
  if (!code || !navigator.clipboard) continue;
  button.hidden = false;
  const label = button.querySelector("span");
  if (label) label.textContent = T.copy;
  button.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(code.textContent ?? "");
      if (label) label.textContent = T.copied;
    } catch {
      if (label) label.textContent = T.manual;
    }
    setTimeout(() => {
      if (label) label.textContent = T.copy;
    }, 1800);
  });
}

// Postern+: the portal (plus.posternmail.app) sets the cookie postern_plus=1 on
// .posternmail.app while someone is signed in there. It says nothing but "signed in", and
// this site only reads it, to send the header entry to the account instead of sign-in.
if (/(?:^|;\s*)postern_plus=1(?:;|$)/.test(document.cookie)) {
  for (const entry of document.querySelectorAll("[data-plus-entry]")) {
    entry.href = entry.dataset.portal;
    entry.setAttribute("aria-label", entry.dataset.labelIn);
    const action = entry.querySelector("[data-plus-action]");
    if (action) action.textContent = action.dataset.textIn;
  }
}
