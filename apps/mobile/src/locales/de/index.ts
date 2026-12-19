import type { Catalog } from "@/lib/i18nCore";

import components from "./components";
import data from "./data";
import main from "./main";
import plus from "./plus";
import settings from "./settings";

/** German text, keyed by the English source text. Informal "du"; terms follow docs/dev/private/GLOSSARY-DE.md. */
const de: Catalog = { ...components, ...data, ...main, ...plus, ...settings };
export default de;
