import "@fontsource-variable/instrument-sans/wdth.css";
import "@fontsource-variable/bricolage-grotesque";
import "@fontsource-variable/jetbrains-mono";
import "./styles/tokens.css";
import "./styles/base.css";
import "./styles/app.css";
import "./styles/compose.css";
import "./styles/pages.css";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./app/App";
import { boot, isDemo } from "./app/client";
import { ErrorBoundary } from "./components/ErrorBoundary";

// The saved theme is put on <html> by /theme-boot.js before the first paint. If that file
// didn't load (first offline start before it was cached), fall back to the system's theme.
try {
  const root = document.documentElement;
  if (!root.dataset.theme) root.dataset.theme = window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
} catch {
  /* ignore */
}

// Touch screens hide keyboard hints (keycaps) until a hardware keyboard is used: a key pressed
// outside a text field cannot come from the on-screen keyboard.
document.addEventListener(
  "keydown",
  function onKey(e) {
    const el = e.target as HTMLElement | null;
    if (el?.closest("input, textarea, select, [contenteditable='true']")) return;
    document.documentElement.classList.add("has-keyboard");
    document.removeEventListener("keydown", onKey, true);
  },
  true,
);

// A crash while drawing must never leave a blank window: the root boundary offers Reload.
void boot().then((b) => {
  createRoot(document.getElementById("root")!).render(
    <StrictMode>
      <ErrorBoundary variant="page">
        <App boot={b} />
      </ErrorBoundary>
    </StrictMode>,
  );
});

// App-shell caching + Web Push. Not in demo/dev (the dev server serves modules, not hashed assets).
if ("serviceWorker" in navigator && import.meta.env.PROD && !isDemo) {
  window.addEventListener("load", () => {
    void navigator.serviceWorker.register("/sw.js", { scope: "/" }).catch(() => undefined);
  });
}
