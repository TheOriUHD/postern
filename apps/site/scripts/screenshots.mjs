// Takes the site's screenshots from the web app's demo mode (fake data, no real mail).
//
//   1. pnpm --filter @postern/web dev            (the web app on http://localhost:5173)
//   2. PLAYWRIGHT_CORE=/path/to/node_modules/playwright-core node apps/site/scripts/screenshots.mjs [names]
//      (playwright-core is not a dependency of this repo; any install of it works. It drives your
//      installed Google Chrome.) names: inboxLight,inboxDark,thread,search,rules,queue,phone
//   3. The PNGs land in apps/site/shots-raw/ (ignored). Convert them with scripts/webp.sh.
import { mkdirSync } from "node:fs";
import { createRequire } from "node:module";
import { join } from "node:path";
const require = createRequire(import.meta.url);
const { chromium } = require(process.env.PLAYWRIGHT_CORE ?? "playwright-core");
const out = join(import.meta.dirname, "..", "shots-raw");
mkdirSync(out, { recursive: true });
process.chdir(join(out, ".."));
const only = process.argv[2];
const B = "http://localhost:5173";
const browser = await chromium.launch({ channel: "chrome" });
async function open(scheme = "light", vp = { width: 1280, height: 800 }, dpr = 2, mobile = false) {
  const ctx = await browser.newContext({ viewport: vp, deviceScaleFactor: dpr, colorScheme: scheme, isMobile: mobile, hasTouch: mobile, reducedMotion: "reduce" });
  const page = await ctx.newPage();
  await page.goto(B + "/mail/inbox?demo=1");
  await page.waitForTimeout(2000);
  return page;
}
async function clean(page) {
  await page.evaluate(() => {
    for (const el of document.querySelectorAll("*")) {
      if (el.children.length < 4 && /^Demo\s*Simulate new mail$/.test(el.textContent.trim())) { el.style.display = "none"; break; }
    }
    document.activeElement?.blur?.();
  });
  await page.mouse.move(1, 1);
  await page.waitForTimeout(400);
}
const shots = {
  async inboxLight() {
    const p = await open("light");
    await p.getByText("Q4 planning — agenda and pre-reads").first().click();
    await p.waitForTimeout(1200); await clean(p);
    await p.screenshot({ path: "shots-raw/inbox-light.png" });
  },
  async inboxDark() {
    const p = await open("dark");
    await p.getByText("Q4 planning — agenda and pre-reads").first().click();
    await p.waitForTimeout(1200); await clean(p);
    await p.screenshot({ path: "shots-raw/inbox-dark.png" });
  },
  async thread() {
    const p = await open("light");
    await p.getByText("Re: Hiring — senior engineer loop").first().click();
    await p.waitForTimeout(1000);
    const more = p.getByText(/earlier messages?/).first();
    if (await more.count()) { await more.click(); await p.waitForTimeout(600); }
    await p.getByText(/Hiroshi has confirmed/).first().click(); await p.waitForTimeout(600);
    await p.keyboard.press("Meta+Period");
    await p.waitForTimeout(800); await clean(p);
    await p.screenshot({ path: "shots-raw/thread.png" });
  },
  async search() {
    const p = await open("light");
    await p.getByText("northwind.studio", { exact: true }).first().click();
    await p.waitForTimeout(600);
    await p.getByRole("combobox").first().click();
    await p.keyboard.type("acme"); await p.keyboard.press("Enter");
    await p.waitForTimeout(1000);
    await p.getByText("Warehouse dashboard question (update)").first().click();
    await p.waitForTimeout(1200); await clean(p);
    await p.screenshot({ path: "shots-raw/search.png" });
  },
  async rules() {
    const p = await open("light", { width: 1280, height: 1000 });
    await p.goto(B + "/settings/rules"); await p.waitForTimeout(1500);
    await p.getByRole("button", { name: "Edit" }).nth(2).click();
    await p.waitForTimeout(1000);
    await p.evaluate(() => { document.activeElement?.blur?.(); window.getSelection()?.removeAllRanges(); });
    // scroll the editor so the redirect step is in view
    await p.evaluate(() => {
      const el = [...document.querySelectorAll("*")].find((e) => e.scrollHeight > e.clientHeight + 20 && getComputedStyle(e).overflowY.match(/auto|scroll/) && e.closest("[role=dialog]"));
      if (el) el.scrollTop = 150;
    }).catch(() => {});
    await p.waitForTimeout(400); await clean(p);
    await p.screenshot({ path: "shots-raw/rules.png" });
  },
  async queue() {
    const p = await open("light");
    await p.goto(B + "/settings/rule-queue"); await p.waitForTimeout(1500); await clean(p);
    await p.screenshot({ path: "shots-raw/queue.png" });
  },
  async phone() {
    const p = await open("light", { width: 390, height: 844 }, 3, true);
    await clean(p);
    await p.screenshot({ path: "shots-raw/phone.png" });
  },
};
for (const [k, f] of Object.entries(shots)) if (!only || only.split(",").includes(k)) { await f(); console.log("ok", k); }
await browser.close();
