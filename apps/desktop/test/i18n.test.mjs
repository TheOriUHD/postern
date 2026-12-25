// Every text the desktop app shows has a German entry (src/shared/i18n.ts), and nothing
// user-visible is written outside it: like apps/web/scripts/i18n-scan.mjs, over the syntax tree.
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import ts from "typescript";
import { DE, setLanguageSource, tr, trc } from "../src/shared/i18n.ts";

const src = path.join(path.dirname(fileURLToPath(import.meta.url)), "../src");
const files = fs
  .readdirSync(src, { recursive: true })
  .map(String)
  .filter((f) => !/(^|\/)smoke[^/]*$/.test(f) && !/shared[/\\]i18n\.ts$/.test(f));

// The same in every language: names, technical headers, keys, and texts that only reach logs or Details.
const SAME = new Set([
  "Postern", "Postern+", "Details", "OK", "Postern {}",
  // Key names (Electron accelerators, KeyboardEvent codes).
  "Control", "Alt", "Shift", "Command", "Super", "Win", "Space", "Tab", "Backspace", "Delete", "Insert", "Return", "Enter", "Escape", "Esc", "Plus",
  "Up", "Down", "Left", "Right", "Home", "End", "PageUp", "PageDown", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight", "NumpadEnter", "AltGr",
  "CmdOrCtrl",
  // Protocol and platform words.
  "Accept", "Authorization", "Bearer", "Content-Type", "Content-Length", "Content-Security-Policy", "Cache-Control", "X-Content-Type-Options",
  "Accept-Language", "User-Agent", "GET", "POST", "PUT", "Linux", "Windows", "TimeoutError", "AbortError",
  // An error's technical name, a recognised placeholder for a Hub run here (connect.ts), and log / Details lines.
  "EngineSignedOutError", "EngineStartError", "HubRequestError", "SealedBoxError", "This computer",
  "address already in use: an earlier Postern process for this Hub is still running",
  "Access rejected the service token (POSTERN_ACCESS_CLIENT_ID / POSTERN_ACCESS_CLIENT_SECRET, Access policy)",
  "The Hub sent no Access service token (POSTERN_ACCESS_CLIENT_ID / POSTERN_ACCESS_CLIENT_SECRET are not set)",
  "an earlier mail process for this Hub is still running",
  "another mail engine is running on this data folder",
  // A folder name in the temp folder, and the smoke test's Downloads folder.
  "Postern Attachments", "Downloads",
  "Error", "Hub API v{}, app API v{}", "Bearer {}", "img-src 'self' data:",
]);

/** A sentence, a phrase or a capitalised word: what a person could read. */
const prose = (s) => /\p{L}{2,}[’']?\p{L}* \p{L}{2,}/u.test(s) || /^\p{Lu}\p{Ll}+…?$/u.test(s.trim()) || /\p{L}{3,}…$/u.test(s.trim());

// Logs, developer errors and code that runs in a page: never shown as written.
const QUIET_CALL = /^(console\.\w+|log\(\)\.write|out\.write|logStream\??\.write|.*\.(executeJavaScript|insertCSS|querySelector|querySelectorAll|startsWith|includes|indexOf|replace|test|has|get|on|once|setHeader))$/;

function quiet(node, sf) {
  for (let n = node; n.parent; n = n.parent) {
    const p = n.parent;
    if (ts.isImportDeclaration(p) || ts.isExportDeclaration(p) || ts.isLiteralTypeNode(p) || ts.isThrowStatement(p)) return true;
    if (ts.isNewExpression(p) && /Error$|^Response$/.test(p.expression.getText(sf))) return true;
    if (ts.isCallExpression(p)) {
      const callee = p.expression.getText(sf);
      if ((callee === "tr" || callee === "trc" || QUIET_CALL.test(callee)) && p.arguments.includes(n)) return true;
      if (callee === "super") return true;
    }
    if (ts.isBinaryExpression(p) && /^(===|!==)$/.test(p.operatorToken.getText(sf))) return true;
    if (ts.isCaseClause(p) && p.expression === n) return true;
    if (ts.isPropertyAssignment(p) && p.name === n) return true;
  }
  return false;
}

function scan() {
  const keys = [];
  const unwrapped = [];
  for (const rel of files.filter((f) => f.endsWith(".ts"))) {
    const sf = ts.createSourceFile(rel, fs.readFileSync(path.join(src, rel), "utf8"), ts.ScriptTarget.Latest, true);
    const at = (n) => `${rel}:${sf.getLineAndCharacterOfPosition(n.getStart(sf)).line + 1}`;
    const literals = (n, out) => {
      if (ts.isStringLiteralLike(n)) out.push(n.text);
      else if (ts.isConditionalExpression(n)) [n.whenTrue, n.whenFalse].forEach((b) => literals(b, out));
      else out.push(null);
      return out;
    };
    const visit = (n) => {
      if (ts.isCallExpression(n) && /^trc?$/.test(n.expression.getText(sf))) {
        const context = n.expression.getText(sf) === "trc" ? `${n.arguments[0].text}|` : "";
        for (const k of literals(n.arguments[context ? 1 : 0], [])) {
          if (k === null) unwrapped.push(`${at(n)}  tr() needs a literal text: ${n.getText(sf)}`);
          else keys.push({ key: k, fallback: context + k, where: at(n) });
        }
      }
      const text = ts.isStringLiteralLike(n) ? n.text : ts.isTemplateExpression(n) ? [n.head.text, ...n.templateSpans.map((s) => s.literal.text)].join("{}") : null;
      const code = text !== null && /^(<svg|<circle|<path|\(\(\) =>|\[direct\])/.test(text);
      if (text !== null && !code && prose(text.replaceAll("{}", " ").replace(/\s+/g, " ").trim()) && !SAME.has(text) && !quiet(n, sf)) unwrapped.push(`${at(n)}  ${JSON.stringify(text)}`);
      ts.forEachChild(n, visit);
    };
    visit(sf);
  }
  for (const rel of files.filter((f) => f.endsWith(".html"))) {
    const html = fs.readFileSync(path.join(src, rel), "utf8").replace(/<!--[\s\S]*?-->|<svg[\s\S]*?<\/svg>/g, "");
    const texts = [
      ...[...html.matchAll(/>([^<>]+)</g)].map((m) => m[1]),
      ...[...html.matchAll(/\s(?:title|aria-label|placeholder|alt)="([^"]*)"/g)].map((m) => m[1]),
    ];
    for (const t of texts) {
      const key = t.replace(/\s+/g, " ").trim();
      if (/\p{L}{2,}/u.test(key) && !/^https?:\/\/\S+$/.test(key)) keys.push({ key, fallback: key, where: rel });
    }
  }
  return { keys, unwrapped };
}

const scanned = scan();

test("every text of the desktop app has a German entry", () => {
  assert.ok(scanned.keys.length > 250, `the scan found only ${scanned.keys.length} texts`);
  const missing = scanned.keys.filter(({ key, fallback }) => !(fallback in DE) && !(key in DE) && !SAME.has(key)).map((k) => `${k.where}  ${JSON.stringify(k.fallback)}`);
  assert.deepEqual(missing, [], "add them to src/shared/i18n.ts");
});

test("no user-visible text is written outside tr()", () => {
  assert.deepEqual(scanned.unwrapped, []);
});

test("menus: every standard role has a label of its own (Electron's are English only)", () => {
  for (const f of ["main/menu.ts", "main/navigation.ts", "main/tray.ts"]) {
    const bare = fs.readFileSync(path.join(src, f), "utf8").split("\n").filter((l) => /\brole: "(?!window|help)\w+"(?![^}]*label)/.test(l));
    assert.deepEqual(bare, [], f);
  }
});

test("no German entry for a text that is gone", () => {
  const used = new Set(scanned.keys.flatMap((k) => [k.key, k.fallback]));
  assert.deepEqual(Object.keys(DE).filter((k) => !used.has(k)), []);
});

test("placeholders match, German is informal", () => {
  const holes = (s) => (s.match(/\{\w+\}/g) ?? []).sort().join();
  assert.deepEqual(Object.entries(DE).filter(([k, v]) => holes(k) !== holes(v)).map(([k]) => k), []);
  assert.deepEqual(Object.values(DE).filter((v) => /\b(Möchten|Können|Haben|Wollen|Sind|Müssen|Bitte|Geben|Wählen) Sie\b|\bIhr(e|en|em)? (Konto|Passwort|Postfach|Hub)\b/.test(v)), []);
});

test("tr() follows the language in use", () => {
  setLanguageSource(() => "de");
  assert.equal(tr("Cancel"), "Abbrechen");
  assert.equal(tr("{n} unread", { n: 3 }), "3 ungelesen");
  assert.equal(tr("Forward"), "Vorwärts");
  assert.equal(trc("message", "Forward"), "Weiterleiten");
  setLanguageSource(() => "en");
  assert.equal(trc("message", "Forward"), "Forward");
  assert.equal(tr("Cancel"), "Cancel");
});
