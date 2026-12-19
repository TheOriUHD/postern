import "@fontsource-variable/instrument-sans/wdth.css";
import "@fontsource-variable/bricolage-grotesque";
import "./styles/tokens.css";
import "./styles/base.css";
import "./styles/portal.css";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./app/App";
import { initialLang, setLang } from "./lib/i18n";

// ?lang=de from the website, a saved choice, or the browser's languages.
const lang = initialLang();
setLang(lang, new URLSearchParams(location.search).has("lang"));
document.documentElement.lang = lang;

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
