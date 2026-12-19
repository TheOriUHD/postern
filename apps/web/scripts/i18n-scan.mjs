// Static scan of apps/web/src for i18n: collects every key passed to t()/plural() and flags
// user-visible string literals that are not wrapped. Used by test/i18n.test.ts and by hand:
//   node scripts/i18n-scan.mjs [--keys|--unwrapped]
import { readdirSync, readFileSync, statSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import ts from "typescript";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const SRC = join(root, "src");

function walk(dir, out = []) {
  for (const n of readdirSync(dir)) {
    const p = join(dir, n);
    if (statSync(p).isDirectory()) walk(p, out);
    else if (/\.(ts|tsx)$/.test(n) && !/\.test\.tsx?$/.test(n)) out.push(p);
  }
  return out;
}

const TEXT_ATTRS = new Set(["aria-label", "title", "placeholder", "alt", "aria-description", "aria-placeholder", "aria-roledescription"]);
// Object properties / call arguments that carry text people read.
const TEXT_PROPS = new Set(["label", "title", "description", "hint", "placeholder", "message", "text", "tooltip", "aria", "subtitle", "heading", "body", "confirmLabel", "cancelLabel", "empty", "name"]);
const TEXT_CALLS = new Set(["toast", "confirm", "alert"]);
const TEXT_CALL_PROPS = new Set(["success", "error", "info", "warning", "message"]);

// Text that is the same in every language: brand and product names, key names, examples, formats.
const SAME_EVERYWHERE = new Set([
  "XXXX-XXXX-XXXX", "K7QF-2M9X", "XXXX-XXXX-XXXX-…", "Aa", "Tab", "imap.example.com", "TLS", "STARTTLS", "Google", "Microsoft", "Other",
  "Google (Gmail)", "Microsoft (Outlook, Microsoft 365)", "common", "Anthropic", "from:@client.com", ";thanks", "List-Id", "KB",
  "name@example.com, other@example.com", "https://example.com/hook", "from:@acme.com OR subject:invoice", "my-mail-alerts",
  "Android", "Mac", "Windows", "Linux", "iPhone", "English", "Deutsch", "Postern", "Postern+",
]);

// Core packages cannot import the web app's i18n; their texts are looked up with t() on screen.
const CORE_TEXTS = [
  { file: "../../packages/core/src/views.ts", prop: "label" },
  { file: "../../packages/core/src/util/snooze.ts", prop: "label" },
  { file: "../../packages/core/src/util/query.ts", prop: "description" },
];

const hasWords = (s) => /\p{L}{2,}/u.test(s) && /[a-z]/i.test(s);
const looksLikeCode = (s) => /^[\w.:/#@\-[\]()*+?^$|\\%{}=<>~]+$/.test(s) && !/\s/.test(s) && !/^[A-Z][a-z]+$/.test(s);

export function scan() {
  const keys = new Map(); // key -> [file:line]
  const unwrapped = [];
  const dynamic = [];
  for (const file of walk(SRC)) {
    if (file.includes("/locales/")) continue;
    const text = readFileSync(file, "utf8");
    const sf = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true, file.endsWith("x") ? ts.ScriptKind.TSX : ts.ScriptKind.TS);
    const rel = relative(root, file);
    const lineOf = (n) => sf.getLineAndCharacterOfPosition(n.getStart(sf)).line + 1;
    const add = (k, n) => {
      if (!keys.has(k)) keys.set(k, []);
      keys.get(k).push(`${rel}:${lineOf(n)}`);
    };
    const flag = (s, n, why) => !SAME_EVERYWHERE.has(s) && unwrapped.push({ where: `${rel}:${lineOf(n)}`, text: s, why });
    const isWrapped = (n) => {
      for (let p = n.parent; p; p = p.parent) {
        if (ts.isCallExpression(p) && ts.isIdentifier(p.expression) && (p.expression.text === "t" || p.expression.text === "plural" || p.expression.text === "N_") && p.arguments.some((a) => a === n || (a.pos <= n.pos && a.end >= n.end))) return true;
        if (ts.isJsxElement(p) || ts.isSourceFile(p) || ts.isFunctionLike(p)) return false;
      }
      return false;
    };
    const visit = (n) => {
      if (ts.isCallExpression(n) && ts.isIdentifier(n.expression)) {
        const name = n.expression.text;
        if (name === "N_" && n.arguments[0] && ts.isStringLiteralLike(n.arguments[0])) add(n.arguments[0].text, n.arguments[0]);
        if (name === "t" || name === "plural") {
          const nargs = name === "plural" ? 2 : 1;
          for (let i = 0; i < nargs + (name === "plural" ? 0 : 0); i++) {
            const a = n.arguments[name === "plural" ? i + 1 : i];
            if (!a) continue;
            if (ts.isStringLiteralLike(a)) add(a.text, a);
            else dynamic.push({ where: `${rel}:${lineOf(a)}`, text: a.getText(sf) });
          }
        }
      }
      if (ts.isJsxText(n)) {
        const s = n.getText(sf).replace(/\s+/g, " ").trim();
        if (s && hasWords(s) && !/^[{}&;·•—–|/\\\-+,.:…]+$/.test(s)) flag(s, n, "jsx-text");
      }
      if (ts.isJsxAttribute(n) && TEXT_ATTRS.has(n.name.getText(sf)) && n.initializer && ts.isStringLiteral(n.initializer) && hasWords(n.initializer.text)) flag(n.initializer.text, n, `attr ${n.name.getText(sf)}`);
      if (ts.isJsxExpression(n) && n.expression && n.parent && ts.isJsxAttribute(n.parent) && TEXT_ATTRS.has(n.parent.name.getText(sf))) {
        const e = n.expression;
        if ((ts.isStringLiteralLike(e) || ts.isTemplateExpression(e)) && hasWords(e.getText(sf).replace(/\$\{[^}]*\}/g, ""))) flag(e.getText(sf), n, `attr ${n.parent.name.getText(sf)}`);
      }
      // {"literal"} inside JSX
      if (ts.isJsxExpression(n) && n.expression && (ts.isJsxElement(n.parent) || ts.isJsxFragment(n.parent)) && ts.isStringLiteralLike(n.expression) && hasWords(n.expression.text)) flag(n.expression.text, n, "jsx-expr");
      // text-ish object properties and ternaries inside JSX
      if (ts.isPropertyAssignment(n) && TEXT_PROPS.has(n.name.getText(sf).replace(/["']/g, "")) && ts.isStringLiteralLike(n.initializer) && hasWords(n.initializer.text) && !looksLikeCode(n.initializer.text) && !isWrapped(n.initializer)) flag(n.initializer.text, n, `prop ${n.name.getText(sf)}`);
      if (ts.isCallExpression(n)) {
        const callee = ts.isIdentifier(n.expression) ? n.expression.text : ts.isPropertyAccessExpression(n.expression) ? n.expression.getText(sf) : "";
        const last = callee.split(".").pop();
        if (TEXT_CALLS.has(last) || /^toast\./.test(callee)) {
          for (const a of n.arguments) if (ts.isStringLiteralLike(a) && hasWords(a.text)) flag(a.text, a, `call ${callee}`);
        }
      }
      if (ts.isConditionalExpression(n) && n.parent && ts.isJsxExpression(n.parent)) {
        for (const b of [n.whenTrue, n.whenFalse]) if (ts.isStringLiteralLike(b) && hasWords(b.text) && /^[A-Z]/.test(b.text) && b.text !== "iOS") flag(b.text, b, "jsx-ternary");
      }
      ts.forEachChild(n, visit);
    };
    visit(sf);
  }
  for (const { file, prop } of CORE_TEXTS) {
    const path = join(root, file);
    const sf = ts.createSourceFile(path, readFileSync(path, "utf8"), ts.ScriptTarget.Latest, true);
    const visit = (n) => {
      if (ts.isPropertyAssignment(n) && n.name.getText(sf) === prop && ts.isStringLiteralLike(n.initializer)) {
        const k = n.initializer.text;
        if (!keys.has(k)) keys.set(k, []);
        keys.get(k).push(`${relative(root, path)}`);
      }
      ts.forEachChild(n, visit);
    };
    visit(sf);
  }
  return { keys, unwrapped, dynamic };
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const { keys, unwrapped, dynamic } = scan();
  const mode = process.argv[2];
  if (mode === "--keys") console.log(JSON.stringify([...keys.keys()], null, 1));
  else {
    for (const u of unwrapped) console.log(`${u.where}\t${u.why}\t${JSON.stringify(u.text)}`);
    if (mode !== "--unwrapped") for (const d of dynamic) console.log(`${d.where}\tDYNAMIC\t${d.text}`);
    console.error(`${keys.size} keys, ${unwrapped.length} unwrapped, ${dynamic.length} dynamic`);
  }
}
