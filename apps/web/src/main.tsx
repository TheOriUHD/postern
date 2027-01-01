import "@fontsource-variable/instrument-sans/wdth.css";
import "@fontsource-variable/bricolage-grotesque";
import "@fontsource-variable/jetbrains-mono";
import "./styles/tokens.css";
import "./styles/base.css";
import "./styles/app.css";
import "./styles/compose.css";
import "./styles/pages.css";
import "./styles/extras.css";
import { Fragment, StrictMode, useSyncExternalStore } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./app/App";
import { boot, isDemo } from "./app/client";
import { ErrorBoundary } from "./components/ErrorBoundary";
import { currentLanguage, savedLanguage, setLanguage, subscribeLocale } from "./lib/i18n";
import { watchTabFocus } from "./lib/tabFocus";

// The saved theme is put on <html> by /theme-boot.js before the first paint. If that file
// didn't load (first offline start before it was cached), fall back to the system's theme.
try {
  const root = document.documentElement;
  if (!root.dataset.theme) root.dataset.theme = window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
} catch {
  /* ignore */
}

// Paper is white: print (the app's button or the browser's) in the light colours, whatever
// the theme on screen.
let beforePrint: string | undefined;
window.addEventListener("beforeprint", () => {
  beforePrint ??= document.documentElement.dataset.theme;
  document.documentElement.dataset.theme = "light";
});
window.addEventListener("afterprint", () => {
  if (beforePrint !== undefined) document.documentElement.dataset.theme = beforePrint;
  beforePrint = undefined;
});

// Focus outlines only while moving around with Tab.
watchTabFocus();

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
// Changing the language redraws everything from the top, so no old text stays on screen.
function LocaleRoot({ children }: { children: React.ReactNode }) {
  const lang = useSyncExternalStore(subscribeLocale, currentLanguage);
  return <Fragment key={lang}>{children}</Fragment>;
}

// The language chosen on this device (or the browser's) is in place before the first paint; the
// account's own setting takes over once it is loaded.
void Promise.all([boot(), setLanguage(savedLanguage()).catch(() => undefined)]).then(([b]) => {
  createRoot(document.getElementById("root")!).render(
    <StrictMode>
      <LocaleRoot>
        <ErrorBoundary variant="page">
          <App boot={b} />
        </ErrorBoundary>
      </LocaleRoot>
    </StrictMode>,
  );
});

// App-shell caching + Web Push. Not in demo/dev (the dev server serves modules, not hashed assets).
if ("serviceWorker" in navigator && import.meta.env.PROD && !isDemo) {
  window.addEventListener("load", () => {
    void navigator.serviceWorker.register("/sw.js", { scope: "/" }).catch(() => undefined);
  });
}
