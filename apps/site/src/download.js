// The download page. Without this script every panel shows and every button links to
// /download/<target> on the update server, which redirects to the newest file. With it:
// tabs for macOS, Windows and Linux with the visitor's system chosen, the build for their
// processor first, and the version and file sizes from the update feed's manifest
// (docs/dev/UPDATES.md). When the manifest can't be read, the page stays as it is.

const FEED = "https://updates.posternmail.app";

// Development only (removed from the build): ?feed=http://localhost:8787 reads the manifest
// from a local folder instead, to try the page with a sample latest.json.
let feed = FEED;
if (import.meta.env.DEV) {
  const local = new URLSearchParams(location.search).get("feed");
  if (local) feed = local.replace(/\/$/, "");
}

const $ = (selector, scope = document) => scope.querySelector(selector);
const $$ = (selector, scope = document) => [...scope.querySelectorAll(selector)];

const SYSTEMS = ["macos", "windows", "linux"];
const tabs = $$('[role="tab"][data-os]');
const panels = $$(".os-panel");

// What this computer is. Only Chromium browsers tell the processor (and Linux browsers often
// say aarch64 in navigator.platform); everyone else gets x64 and can pick from the list.
const agent = navigator.userAgentData;
const platform = agent?.platform || navigator.platform || navigator.userAgent || "";
const mobile = /iPhone|iPad|Android/i.test(navigator.userAgent || "");
const detected = mobile ? null : /mac/i.test(platform) ? "macos" : /win/i.test(platform) ? "windows" : /linux|x11|cros/i.test(platform) ? "linux" : null;
let arch = /aarch64|arm/i.test(navigator.platform || "") ? "arm64" : "x64";

let release = null;

// The processor for a system's builds: this computer's for its own system, x64 for the others
// (an Apple silicon Mac says nothing about the PC someone downloads the Windows app for).
const archFor = (os) => (os === detected ? arch : "x64");
// Which build each system leads with, by processor.
const LEAD = {
  macos: () => "macos-universal-dmg",
  windows: (a) => `windows-${a}-setup`,
  linux: (a) => `linux-${a}-deb`,
};
const de = document.documentElement.lang === "de";
const LABEL = de
  ? {
      macos: () => "Für Mac laden",
      windows: (a) => `Für Windows laden (${a === "arm64" ? "ARM64" : "x64"})`,
      linux: (a) => `${a === "arm64" ? "ARM64" : "x86-64"}-.deb laden`,
    }
  : {
      macos: () => "Download for Mac",
      windows: (a) => `Download for Windows (${a === "arm64" ? "ARM64" : "x64"})`,
      linux: (a) => `Download the ${a === "arm64" ? "ARM64" : "x86-64"} .deb`,
    };
const WORDS = de ? { version: "Version", released: "veröffentlicht am", locale: "de-DE" } : { version: "Version", released: "released", locale: "en-GB" };

const size = (bytes) =>
  bytes >= 1e9 ? `${(bytes / 1e9).toLocaleString(WORDS.locale, { maximumFractionDigits: 1, minimumFractionDigits: 1 })} GB` : `${Math.max(1, Math.round(bytes / 1e6))} MB`;
const entry = (target) => release?.files?.[target];
const fileName = (target) => entry(target)?.file?.split("/").pop();

function fill() {
  for (const panel of panels) {
    const os = panel.dataset.os;
    const a = archFor(os);
    const lead = LEAD[os](a);
    const rows = $$("[data-build]", panel);
    // A single build is the big button already; the list would only repeat it.
    $(".builds", panel).hidden = rows.length === 1;
    for (const row of rows) {
      const found = entry(row.dataset.build);
      $("[data-size]", row).textContent = found?.size ? size(found.size) : "";
      row.classList.toggle("is-lead", row.dataset.build === lead);
    }
    const primary = $("[data-primary]", panel);
    primary.href = `${FEED}/download/${lead}`;
    $("[data-primary-label]", panel).textContent = LABEL[os](a);
    const meta = $("[data-primary-meta]", panel);
    const found = entry(lead);
    const facts = [];
    if (release && found) facts.push(`${WORDS.version} ${release.version}`);
    if (found?.size) facts.push(size(found.size));
    facts.push(meta.dataset.requires);
    meta.textContent = facts.join(" · ");
  }
  // The file names in the Linux commands, for this processor.
  for (const el of $$("[data-file]")) {
    const name = fileName(`linux-${archFor("linux")}-${el.dataset.file}`);
    if (name) el.textContent = name;
  }
  const line = $("[data-version-line]");
  if (line && release?.version) {
    const date = release.date ? new Date(release.date) : null;
    const when = date && !Number.isNaN(date.getTime()) ? `, ${WORDS.released} ${date.toLocaleDateString(WORDS.locale, { day: "numeric", month: "long", year: "numeric" })}` : "";
    line.textContent = `${WORDS.version} ${release.version}${when}.`;
  }
}

function select(os, focus, keepHash) {
  for (const tab of tabs) {
    const on = tab.dataset.os === os;
    tab.setAttribute("aria-selected", on ? "true" : "false");
    tab.tabIndex = on ? 0 : -1;
    if (on && focus) tab.focus();
  }
  for (const panel of panels) panel.hidden = panel.dataset.os !== os;
  if (!keepHash) history.replaceState(null, "", `#${os}`);
}

if (tabs.length && panels.length) {
  $('[role="tablist"]').hidden = false;
  tabs.forEach((tab, index) => {
    tab.addEventListener("click", () => select(tab.dataset.os, false, false));
    tab.addEventListener("keydown", (event) => {
      const to = { ArrowRight: index + 1, ArrowLeft: index - 1, Home: 0, End: tabs.length - 1 }[event.key];
      if (to === undefined) return;
      event.preventDefault();
      select(tabs[(to + tabs.length) % tabs.length].dataset.os, true, false);
    });
  });

  // A link can ask for a system (/download/#windows); otherwise the detected one, otherwise macOS.
  const asked = location.hash.slice(1);
  select(SYSTEMS.includes(asked) ? asked : detected || "macos", false, true);
  if (SYSTEMS.includes(asked)) $("#desktop")?.scrollIntoView();
  fill();

  agent
    ?.getHighEntropyValues?.(["architecture"])
    .then((hints) => {
      if (!hints.architecture) return;
      arch = /arm/i.test(hints.architecture) ? "arm64" : "x64";
      fill();
    })
    .catch(() => {
      /* the common answer stands */
    });

  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 8000);
  fetch(`${feed}/stable/latest.json`, { credentials: "omit", cache: "no-cache", signal: controller.signal })
    .then((response) => (response.ok ? response.json() : null))
    .then((data) => {
      if (data && typeof data.version === "string" && data.files && typeof data.files === "object") {
        release = data;
        fill();
      }
    })
    .catch(() => {
      /* the links to /download/<target> stand */
    })
    .finally(() => clearTimeout(timer));
}
