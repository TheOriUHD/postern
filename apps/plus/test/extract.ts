/** Finds every string the portal translates: t("…") and plural(n, "…", "…") literals in src. */
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";

function files(dir: string): string[] {
  return readdirSync(dir).flatMap((f) => {
    const p = join(dir, f);
    if (statSync(p).isDirectory()) return files(p);
    return /\.(ts|tsx)$/.test(f) && !/[/\\](de|i18n)\.ts$/.test(p) ? [p] : [];
  });
}

const STR = String.raw`"((?:[^"\\]|\\.)*)"`;
const T = new RegExp(String.raw`\bt\(\s*${STR}`, "g");
const PLURAL = new RegExp(String.raw`\bplural\(\s*[^,]+,\s*${STR}\s*,\s*${STR}`, "g");

export function extractStrings(srcDir: string): Map<string, string[]> {
  const found = new Map<string, string[]>();
  const add = (s: string, file: string) => {
    const key = JSON.parse(`"${s}"`) as string;
    found.set(key, [...(found.get(key) ?? []), file]);
  };
  for (const f of files(srcDir)) {
    const text = readFileSync(f, "utf8");
    for (const m of text.matchAll(T)) add(m[1]!, f);
    for (const m of text.matchAll(PLURAL)) {
      add(m[1]!, f);
      add(m[2]!, f);
    }
  }
  return found;
}

/** Any t( call whose first argument isn't a plain string literal can't be checked. */
export function dynamicCalls(srcDir: string): string[] {
  const out: string[] = [];
  for (const f of files(srcDir)) {
    const text = readFileSync(f, "utf8");
    for (const m of text.matchAll(/\bt\(\s*([^"\s)])/g)) out.push(`${f}: t(${m[1]}…`);
  }
  return out;
}
