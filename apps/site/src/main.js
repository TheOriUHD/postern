// The only script on the site: the theme switch and the copy buttons. Without it the page
// follows the system theme and the commands can still be selected and copied by hand.

const root = document.documentElement;
const KEY = "postern-site-theme";
const media = window.matchMedia("(prefers-color-scheme: dark)");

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
    toggle.setAttribute("aria-label", theme === "dark" ? "Use light theme" : "Use dark theme");
  }
}

const toggle = document.querySelector("[data-theme-toggle]");
if (toggle) {
  toggle.hidden = false;
  setTheme(root.dataset.theme === "dark" ? "dark" : "light", false);
  toggle.addEventListener("click", () => setTheme(root.dataset.theme === "dark" ? "light" : "dark", true));
}

// Follow the system while the visitor has not picked a theme here.
media.addEventListener("change", (e) => {
  let saved = null;
  try {
    saved = localStorage.getItem(KEY);
  } catch {
    saved = null;
  }
  if (!saved) setTheme(e.matches ? "dark" : "light", false);
});

for (const button of document.querySelectorAll("[data-copy]")) {
  const code = button.parentElement?.querySelector("code");
  if (!code || !navigator.clipboard) continue;
  button.hidden = false;
  const label = button.querySelector("span");
  button.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(code.textContent ?? "");
      if (label) label.textContent = "Copied";
    } catch {
      if (label) label.textContent = "Select and copy";
    }
    setTimeout(() => {
      if (label) label.textContent = "Copy";
    }, 1800);
  });
}
