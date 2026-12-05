/* Runs before the first paint (a plain script in <head>, so it also works under a strict
 * script policy): puts the saved theme, accent and density on <html>, so the app does not
 * open in the system's look and then switch. Written by src/lib/theme.ts (saveAppearance). */
(function () {
  try {
    var root = document.documentElement;
    var saved = null;
    try {
      saved = JSON.parse(localStorage.getItem("mc-appearance") || "null");
    } catch (e) {
      saved = null;
    }
    var systemDark = !!(window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches);
    var theme = saved && (saved.theme === "light" || saved.theme === "dark") ? saved.theme : systemDark ? "dark" : "light";
    root.dataset.theme = theme;
    // Until the stylesheet arrives the page would be the browser's white (or black).
    root.style.backgroundColor = theme === "dark" ? "#0e0f12" : "#eaebee";
    root.style.colorScheme = theme;
    if (saved) {
      if (saved.density === "compact" || saved.density === "comfortable") root.dataset.density = saved.density;
      if (typeof saved.accent === "string" && /^#[0-9a-f]{6}$/i.test(saved.accent)) {
        root.style.setProperty("--accent", saved.accent);
        if (typeof saved.accentInk === "string" && /^#[0-9a-f]{3,8}$/i.test(saved.accentInk)) root.style.setProperty("--accent-ink", saved.accentInk);
      }
    }
    var meta = document.querySelector('meta[name="theme-color"]');
    if (meta) meta.setAttribute("content", theme === "dark" ? "#0e0f12" : "#eaebee");
  } catch (e) {
    /* the app sets the theme itself a moment later */
  }
})();
