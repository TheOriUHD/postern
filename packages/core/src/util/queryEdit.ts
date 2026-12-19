/**
 * Editing a search query the way filter chips do (Gmail-style chips under the search box): each
 * chip owns a group of operator tokens, shows as active while the query has one, and setting it
 * replaces the group's tokens in place (or adds them at the end); clearing it takes them out.
 * Everything else the user typed stays as it was.
 */
import type { AttachmentKind } from "@postern/protocol";
import { term, tokenizeQuery, type QueryToken } from "./query";

export type ChipKey = "from" | "to" | "date" | "attachment" | "unread" | "folder" | "mailbox";

/** The has: values the attachment chip owns. "attachment" is "any file". */
export const ATTACHMENT_CHIP_VALUES = ["attachment", "pdf", "document", "spreadsheet", "presentation", "image"] as const;
export type AttachmentChipValue = (typeof ATTACHMENT_CHIP_VALUES)[number];

const DATE_OPS = new Set(["after", "before", "newer_than", "older_than"]);
const HAS_VALUES = new Set<string>([...ATTACHMENT_CHIP_VALUES, "attachments"]);

const OWNS: Record<ChipKey, (t: QueryToken) => boolean> = {
  from: (t) => t.op === "from",
  to: (t) => t.op === "to",
  date: (t) => !!t.op && DATE_OPS.has(t.op),
  attachment: (t) => t.op === "has" && HAS_VALUES.has(t.value.toLowerCase()),
  unread: (t) => t.op === "is" && t.value.toLowerCase() === "unread",
  folder: (t) => t.op === "in",
  mailbox: (t) => t.op === "mailbox",
};

/** The tokens of `q` a chip owns. Negated terms (-from:x) are the user's own and never a chip's. */
export function chipTokens(q: string, key: ChipKey): QueryToken[] {
  return tokenizeQuery(q).filter((t) => !t.negated && !t.or && OWNS[key](t));
}

/** True when the chip shows as active. */
export function chipActive(q: string, key: ChipKey): boolean {
  return chipTokens(q, key).length > 0;
}

/** The value of the chip's first token ("anna@example.com" for from:anna@example.com). */
export function chipValue(q: string, key: ChipKey): string | undefined {
  const t = chipTokens(q, key)[0];
  return t ? (key === "attachment" && t.value.toLowerCase() === "attachments" ? "attachment" : t.value) : undefined;
}

/**
 * `q` with the chip's tokens replaced by `tokens` (complete tokens such as "from:anna" or
 * "after:2026-01-01"), at the place of the first one it had, else at the end. An empty list
 * clears the chip. An OR next to a removed token goes with it.
 */
export function setChip(q: string, key: ChipKey, tokens: readonly string[]): string {
  const all = tokenizeQuery(q);
  const drop = new Set<number>();
  all.forEach((t, i) => {
    if (t.negated || t.or || !OWNS[key](t)) return;
    drop.add(i);
    if (all[i - 1]?.or) drop.add(i - 1);
    else if (all[i + 1]?.or) drop.add(i + 1);
  });
  const insert = tokens.filter(Boolean).join(" ");
  if (!drop.size) return join(q, insert);
  const firstDropped = Math.min(...drop);
  let out = "";
  let pos = 0;
  all.forEach((t, i) => {
    if (!drop.has(i)) return;
    out += q.slice(pos, t.start);
    if (i === firstDropped && insert) out += ` ${insert} `;
    pos = t.end;
  });
  out += q.slice(pos);
  return tidy(out);
}

/** Clear a chip: `setChip(q, key, [])`. */
export function clearChip(q: string, key: ChipKey): string {
  return setChip(q, key, []);
}

/** Set a value chip (from:, to:, in:, mailbox:) to one value, quoted when it needs to be. */
export function setChipValue(q: string, key: "from" | "to" | "folder" | "mailbox", value: string | null): string {
  const op = key === "folder" ? "in" : key;
  const v = value?.trim();
  return setChip(q, key, v ? [term(op, v)] : []);
}

export function setUnreadChip(q: string, on: boolean): string {
  return setChip(q, "unread", on ? ["is:unread"] : []);
}

export function setAttachmentChip(q: string, value: AttachmentChipValue | null): string {
  return setChip(q, "attachment", value ? [`has:${value}`] : []);
}

// ───────────────────────────── date ──

/** The preset periods of the date chip, as newer_than: values (a saved search stays relative). */
export const DATE_PRESETS = ["7d", "1m", "1y"] as const;
export type DatePreset = (typeof DATE_PRESETS)[number];

export type DateChipState = { kind: "any" } | { kind: "preset"; value: DatePreset } | { kind: "custom"; after?: string; before?: string };

export function dateChip(q: string): DateChipState {
  const toks = chipTokens(q, "date");
  if (!toks.length) return { kind: "any" };
  if (toks.length === 1 && toks[0]!.op === "newer_than" && (DATE_PRESETS as readonly string[]).includes(toks[0]!.value.toLowerCase())) {
    return { kind: "preset", value: toks[0]!.value.toLowerCase() as DatePreset };
  }
  const after = toks.find((t) => t.op === "after")?.value;
  const before = toks.find((t) => t.op === "before")?.value;
  return { kind: "custom", after, before };
}

/** Set the date chip: null clears it, a preset writes newer_than:, a range after: and/or before:. */
export function setDateChip(q: string, value: DatePreset | { after?: string; before?: string } | null): string {
  if (!value) return clearChip(q, "date");
  if (typeof value === "string") return setChip(q, "date", [`newer_than:${value}`]);
  const out: string[] = [];
  if (value.after) out.push(`after:${value.after}`);
  if (value.before) out.push(`before:${value.before}`);
  return setChip(q, "date", out);
}

// ───────────────────────────── helpers ──

function join(q: string, insert: string): string {
  return tidy(insert ? `${q} ${insert}` : q);
}

function tidy(s: string): string {
  return s.replace(/\s+/g, " ").replace(/\(\s+/g, "(").replace(/\s+\)/g, ")").trim();
}

// ───────────────────────────── attachment kinds ──

const EXT: Record<string, Exclude<AttachmentKind, "all">> = {
  pdf: "pdf",
  doc: "document",
  docx: "document",
  odt: "document",
  rtf: "document",
  pages: "document",
  txt: "document",
  md: "document",
  xls: "spreadsheet",
  xlsx: "spreadsheet",
  ods: "spreadsheet",
  csv: "spreadsheet",
  numbers: "spreadsheet",
  ppt: "presentation",
  pptx: "presentation",
  odp: "presentation",
  key: "presentation",
  zip: "archive",
  rar: "archive",
  "7z": "archive",
  tar: "archive",
  gz: "archive",
  tgz: "archive",
  jpg: "image",
  jpeg: "image",
  png: "image",
  gif: "image",
  webp: "image",
  heic: "image",
  svg: "image",
  mp3: "audio",
  m4a: "audio",
  wav: "audio",
  mp4: "video",
  mov: "video",
  webm: "video",
};

/** What kind of file an attachment is, from its name and type (the Hub's groups for kind= and has:). */
export function attachmentKind(filename: string, contentType: string): Exclude<AttachmentKind, "all"> {
  const ct = contentType.toLowerCase();
  if (ct.startsWith("image/")) return "image";
  if (ct === "application/pdf") return "pdf";
  if (ct.startsWith("audio/")) return "audio";
  if (ct.startsWith("video/")) return "video";
  if (/spreadsheet|excel|csv/.test(ct)) return "spreadsheet";
  if (/presentation|powerpoint/.test(ct)) return "presentation";
  if (/wordprocessing|msword|opendocument\.text|rtf/.test(ct)) return "document";
  if (/zip|compressed|x-tar|gzip|x-7z|rar/.test(ct)) return "archive";
  const ext = /\.([a-z0-9]+)$/i.exec(filename)?.[1]?.toLowerCase();
  return (ext && EXT[ext]) || (ct.startsWith("text/") && !/calendar/.test(ct) ? "document" : "other");
}
