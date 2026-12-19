// The docs' script: theme switch, copy buttons, the install method selector, search, the
// mobile menu and the highlighted entry in "On this page". Every part is an enhancement:
// without it the pages show all methods, the full sidebar, and code can be selected by hand.
import "./styles.css";
import "./docs.css";

const root = document.documentElement;
const T =
  root.lang === "de"
    ? {
        dark: "Dunkles Design verwenden",
        light: "Helles Design verwenden",
        copy: "Kopieren",
        copied: "Kopiert",
        manual: "Markieren und kopieren",
        loading: "Suchindex wird geladen …",
        nothing: (q) => `Nichts gefunden für „${q}“.`,
        results: "Suchergebnisse",
      }
    : {
        dark: "Use dark theme",
        light: "Use light theme",
        copy: "Copy",
        copied: "Copied",
        manual: "Select and copy",
        loading: "Loading the search index…",
        nothing: (q) => `Nothing found for "${q}".`,
        results: "Search results",
      };

/* ---------- Theme (same behaviour and key as the rest of the site) ---------- */

const THEME_KEY = "postern-site-theme";
const toggle = document.querySelector("[data-theme-toggle]");
function setTheme(theme, remember) {
  root.dataset.theme = theme;
  if (remember) {
    try {
      localStorage.setItem(THEME_KEY, theme);
    } catch {
      /* private mode: this page only */
    }
  }
  toggle?.setAttribute("aria-label", theme === "dark" ? T.light : T.dark);
}
if (toggle) {
  toggle.hidden = false;
  setTheme(root.dataset.theme === "dark" ? "dark" : "light", false);
  toggle.addEventListener("click", () => setTheme(root.dataset.theme === "dark" ? "light" : "dark", true));
}

/* ---------- Copy buttons ---------- */

for (const button of document.querySelectorAll("[data-copy]")) {
  const code = button.parentElement?.querySelector("code");
  if (!code || !navigator.clipboard) continue;
  button.hidden = false;
  const label = button.querySelector("span");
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

/* ---------- Postern+ in the header (see src/main.js) ---------- */

if (/(?:^|;\s*)postern_plus=1(?:;|$)/.test(document.cookie)) {
  for (const entry of document.querySelectorAll("[data-plus-entry]")) {
    entry.href = entry.dataset.portal;
    entry.setAttribute("aria-label", entry.dataset.labelIn);
    const action = entry.querySelector("[data-plus-action]");
    if (action) action.textContent = action.dataset.textIn;
  }
}

/* ---------- Install method selector ---------- */

const OS_KEY = "postern-docs-os";
const picker = document.querySelector("[data-os-picker]");
if (picker) {
  const methods = picker.dataset.methods.split(" ");
  const buttons = [...picker.querySelectorAll("[data-os-choice]")];
  const show = (id, remember) => {
    if (!methods.includes(id)) id = methods[0];
    root.dataset.os = id;
    for (const b of buttons) {
      const on = b.dataset.osChoice === id;
      b.setAttribute("aria-checked", String(on));
      b.tabIndex = on ? 0 : -1;
    }
    if (remember) {
      try {
        localStorage.setItem(OS_KEY, id);
      } catch {
        /* private mode: this page only */
      }
    }
  };
  picker.hidden = false;
  show(root.dataset.os, false);
  picker.addEventListener("click", (e) => {
    const b = e.target.closest("[data-os-choice]");
    if (!b) return;
    // Keep the text the reader was looking at in place while the variants change height.
    const anchor = picker.getBoundingClientRect().top;
    show(b.dataset.osChoice, true);
    const moved = picker.getBoundingClientRect().top - anchor;
    if (moved) window.scrollBy(0, moved);
  });
  // Arrow keys move between options, as in any radio group.
  picker.addEventListener("keydown", (e) => {
    if (!["ArrowRight", "ArrowLeft", "ArrowDown", "ArrowUp"].includes(e.key)) return;
    const i = buttons.findIndex((b) => b.dataset.osChoice === root.dataset.os);
    const next = buttons[(i + (e.key === "ArrowRight" || e.key === "ArrowDown" ? 1 : buttons.length - 1)) % buttons.length];
    show(next.dataset.osChoice, true);
    next.focus();
    e.preventDefault();
  });
  // Another tab changed the method: follow it.
  window.addEventListener("storage", (e) => {
    if (e.key === OS_KEY && e.newValue) show(e.newValue, false);
  });
}

/* ---------- Mobile menu ---------- */

const menuButton = document.querySelector("[data-docs-menu]");
const sidebar = document.getElementById("docs-sidebar");
if (menuButton && sidebar) {
  menuButton.hidden = false;
  const setOpen = (open) => {
    document.body.classList.toggle("docs-nav-open", open);
    menuButton.setAttribute("aria-expanded", String(open));
  };
  menuButton.addEventListener("click", () => setOpen(!document.body.classList.contains("docs-nav-open")));
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && document.body.classList.contains("docs-nav-open")) {
      setOpen(false);
      menuButton.focus();
    }
  });
  document.addEventListener("click", (e) => {
    if (!document.body.classList.contains("docs-nav-open")) return;
    if (e.target.closest("#docs-sidebar a")) setOpen(false);
    else if (!e.target.closest("#docs-sidebar") && !e.target.closest("[data-docs-menu]")) setOpen(false);
  });
  // Show the current page in the list when it opens.
  sidebar.querySelector('[aria-current="page"]')?.scrollIntoView({ block: "center" });
}

/* ---------- Search ---------- */

const search = document.querySelector("[data-search]");
if (search) {
  const input = search.querySelector("[data-search-input]");
  const results = search.querySelector("[data-search-results]");
  search.hidden = false;
  let index = null;
  let loading = null;
  let active = -1;

  const load = () => {
    loading ??= fetch(document.body.dataset.searchIndex || "/docs/search-index.json")
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error(String(r.status)))))
      .then((data) => {
        index = data.map((e) => ({ ...e, lt: e.t.toLowerCase(), lh: e.h.toLowerCase(), lx: e.x.toLowerCase() }));
      })
      .catch(() => {
        loading = null;
      });
    return loading;
  };

  const terms = (q) =>
    q
      .toLowerCase()
      .split(/\s+/)
      .map((t) => t.replace(/^[^\p{L}\p{N}_$-]+|[^\p{L}\p{N}_]+$/gu, ""))
      .filter(Boolean);

  const find = (q) => {
    const words = terms(q);
    if (!words.length || !index) return [];
    const phrase = q.toLowerCase().trim();
    const hits = [];
    for (const e of index) {
      let score = 0;
      let ok = true;
      for (const w of words) {
        const inTitle = e.lt.includes(w);
        const inHead = e.lh.includes(w);
        const inText = e.lx.includes(w);
        if (!inTitle && !inHead && !inText) {
          ok = false;
          break;
        }
        score += (inTitle ? 6 : 0) + (inHead ? 10 : 0) + (inText ? 1 : 0);
      }
      if (!ok) continue;
      if (e.lh.includes(phrase) || e.lt.includes(phrase)) score += 20;
      else if (e.lx.includes(phrase)) score += 4;
      if (!e.h) score += 2;
      hits.push({ e, score });
    }
    return hits.sort((a, b) => b.score - a.score).slice(0, 12);
  };

  // Text with the matching words wrapped in <mark>, built from DOM nodes (no HTML strings).
  const highlight = (el, text, words) => {
    const re = new RegExp(`(${words.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|")})`, "gi");
    for (const part of text.split(re)) {
      if (!part) continue;
      if (words.some((w) => part.toLowerCase() === w)) {
        const m = document.createElement("mark");
        m.textContent = part;
        el.append(m);
      } else el.append(part);
    }
  };
  const snippet = (text, words) => {
    const lower = text.toLowerCase();
    let at = -1;
    for (const w of words) {
      const i = lower.indexOf(w);
      if (i >= 0 && (at < 0 || i < at)) at = i;
    }
    const start = Math.max(0, at - 60);
    let s = text.slice(start, start + 170);
    if (start > 0) s = "…" + s.replace(/^\S*\s/, "");
    if (start + 170 < text.length) s = s.replace(/\s\S*$/, "") + "…";
    return s;
  };

  const render = () => {
    const q = input.value.trim();
    results.replaceChildren();
    active = -1;
    if (!q) {
      results.hidden = true;
      return;
    }
    results.hidden = false;
    if (!index) {
      const p = document.createElement("p");
      p.className = "search-empty";
      p.textContent = T.loading;
      results.append(p);
      load().then(() => input.value.trim() === q && render());
      return;
    }
    const words = terms(q);
    const hits = find(q);
    if (!hits.length) {
      const p = document.createElement("p");
      p.className = "search-empty";
      p.textContent = T.nothing(q);
      results.append(p);
      return;
    }
    const list = document.createElement("ol");
    list.setAttribute("role", "listbox");
    list.setAttribute("aria-label", T.results);
    for (const { e } of hits) {
      const li = document.createElement("li");
      const a = document.createElement("a");
      a.href = e.u;
      a.setAttribute("role", "option");
      const where = document.createElement("span");
      where.className = "result-where";
      where.textContent = e.h ? `${e.s} › ${e.t}` : e.s;
      const title = document.createElement("span");
      title.className = "result-title";
      highlight(title, e.h || e.t, words);
      const text = document.createElement("span");
      text.className = "result-text";
      highlight(text, snippet(e.x, words), words);
      a.append(where, title, text);
      li.append(a);
      list.append(li);
    }
    results.append(list);
  };

  const select = (i) => {
    const links = [...results.querySelectorAll("a")];
    if (!links.length) return;
    active = (i + links.length) % links.length;
    links.forEach((a, n) => a.setAttribute("aria-selected", String(n === active)));
    links[active].scrollIntoView({ block: "nearest" });
  };

  input.addEventListener("focus", load, { once: true });
  input.addEventListener("input", render);
  input.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown") {
      select(active + 1);
      e.preventDefault();
    } else if (e.key === "ArrowUp") {
      select(active - 1);
      e.preventDefault();
    } else if (e.key === "Enter") {
      const links = results.querySelectorAll("a");
      const target = links[active >= 0 ? active : 0];
      if (target) location.href = target.href;
    } else if (e.key === "Escape") {
      input.value = "";
      render();
    }
  });
  // "/" or Ctrl/Cmd+K focuses the search box from anywhere on the page.
  document.addEventListener("keydown", (e) => {
    const typing = e.target.closest?.("input, textarea, select, [contenteditable]");
    if ((e.key === "/" && !typing) || ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k")) {
      e.preventDefault();
      if (menuButton && getComputedStyle(menuButton).display !== "none" && !document.body.classList.contains("docs-nav-open")) menuButton.click();
      input.focus();
      input.select();
    }
  });
}

/* ---------- "On this page": highlight the section being read ---------- */

const tocLinks = [...document.querySelectorAll(".docs-toc a")];
if (tocLinks.length && "IntersectionObserver" in window) {
  const byId = new Map(tocLinks.map((a) => [decodeURIComponent(a.hash.slice(1)), a]));
  const headings = [...byId.keys()].map((id) => document.getElementById(id)).filter(Boolean);
  const visible = new Set();
  const update = () => {
    let current = null;
    for (const h of headings) {
      if (h.getBoundingClientRect().top < 140) current = h;
      else break;
    }
    current ??= headings[0];
    for (const a of tocLinks) a.classList.toggle("is-active", a === byId.get(current?.id));
  };
  const io = new IntersectionObserver((entries) => {
    for (const e of entries) (e.isIntersecting ? visible.add : visible.delete).call(visible, e.target);
    update();
  });
  headings.forEach((h) => io.observe(h));
  window.addEventListener("scroll", update, { passive: true });
  update();
}
