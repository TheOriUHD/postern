import type { MailClient } from "@postern/core";
import { signaturePicturePath, type ID, type SignaturePictureKind, type Upload } from "@postern/protocol";
import { useEffect, useMemo, useState } from "react";
import { mapImageSources } from "./draftHtml";

/**
 * Pictures in signatures (a logo, a handwritten signature). They live on the Hub as uploads that
 * are never collected, and a signature refers to one as
 * `<img src="/api/v1/uploads/{id}" width height alt>`; the Hub turns that into a cid: part when
 * sending. The web app served by the Hub loads that address itself (session cookie); anywhere
 * else (the demo, a token) the picture is fetched and shown from an object URL, and the
 * address is put back before anything is saved.
 */

/** The picture formats the Hub takes for a signature; anything else is converted to PNG first. */
export const HUB_PICTURE_TYPES: readonly string[] = ["image/png", "image/jpeg", "image/gif"];

const PATH_RE = /\ssrc="\/api\/v1\/uploads\/([^"/?#\s]+)"/g;

export function escapeAttr(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

/** "Company logo.final.png" → "Company logo.final": the picture's description. */
export function pictureAlt(filename: string): string {
  const base = filename.split(/[\\/]/).pop() ?? "";
  const stem = base.replace(/\.[A-Za-z0-9]{1,5}$/, "").trim();
  return stem;
}

/** The HTML a signature gets for a picture: the address the Hub keeps, the size to show it at. */
export function signaturePictureHtml(up: Pick<Upload, "id" | "width" | "height">, alt: string, src: string = signaturePicturePath(up.id)): string {
  const size = up.width && up.height ? ` width="${Math.round(up.width)}" height="${Math.round(up.height)}"` : "";
  return `<p><img src="${escapeAttr(src)}"${size} alt="${escapeAttr(alt)}"></p>`;
}

/** The upload ids of the signature pictures in some HTML, each once. */
export function signaturePictureIds(html: string): ID[] {
  const out = new Set<ID>();
  for (const m of html.matchAll(PATH_RE)) out.add(m[1]!);
  return [...out];
}

/** Whether a file can go into a signature as a picture (converted first if the Hub doesn't take its format). */
export function isPictureFile(f: Pick<File, "type" | "name">): boolean {
  return f.type.startsWith("image/") || /\.(png|jpe?g|gif|webp|bmp|avif|heic|heif|tiff?)$/i.test(f.name);
}

/** The PNG name for a converted picture: "scan.webp" → "scan.png". */
export function pngName(filename: string): string {
  return `${pictureAlt(filename) || "picture"}.png`;
}

/** Thrown when the browser can't read a picture file (so it can't be converted either). */
export class PictureFormatError extends Error {
  constructor() {
    super("unreadable picture");
    this.name = "PictureFormatError";
  }
}

/**
 * A file the Hub takes: PNG, JPEG and GIF as they are, any other picture the browser can read
 * (WebP, BMP, AVIF, HEIC on Safari…) drawn into a PNG.
 */
export async function toHubPicture(file: File): Promise<File> {
  if (HUB_PICTURE_TYPES.includes(file.type)) return file;
  let bmp: ImageBitmap;
  try {
    bmp = await createImageBitmap(file);
  } catch {
    throw new PictureFormatError();
  }
  try {
    const canvas = document.createElement("canvas");
    canvas.width = bmp.width;
    canvas.height = bmp.height;
    const ctx = canvas.getContext("2d");
    if (!ctx) throw new PictureFormatError();
    ctx.drawImage(bmp, 0, 0);
    const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/png"));
    if (!blob) throw new PictureFormatError();
    return new File([blob], pngName(file.name), { type: "image/png" });
  } finally {
    bmp.close();
  }
}

/** Upload a picture for a signature (converted if needed). */
export async function uploadSignaturePicture(mc: MailClient, file: File, kind: SignaturePictureKind): Promise<Upload> {
  const ready = await toHubPicture(file);
  return mc.api.uploads.create(ready, { filename: ready.name, signature: kind });
}

// ───────────────────────────── showing them where the page can't load the address ──

/** Object URLs of signature pictures, by upload id; kept for the page's life (a few small files). */
const shown = new Map<string, Promise<string>>();

/** Whether `<img src="/api/v1/uploads/…">` loads as it is here. */
export function picturesLoadInPage(mc: MailClient): boolean {
  return mc.api.pathsLoadInPage;
}

/** An address the page can show a signature picture from (fetched once). */
export function pictureUrl(mc: MailClient, id: ID): Promise<string> {
  let p = shown.get(id);
  if (!p) {
    p = mc.api.uploads.blob(id).then((b) => URL.createObjectURL(b));
    p.catch(() => shown.delete(id));
    shown.set(id, p);
  }
  return p;
}

/** Remember a picture that was just uploaded, so it isn't fetched back. */
export function rememberPictureUrl(id: ID, url: string): void {
  shown.set(id, Promise.resolve(url));
}

/**
 * Display address → stored address for every signature picture in `html` (empty where the page
 * loads the stored address itself). Pictures that can't be fetched are left out.
 */
export async function resolveSignaturePictures(mc: MailClient, html: string): Promise<Map<string, string>> {
  const out = new Map<string, string>();
  if (picturesLoadInPage(mc)) return out;
  await Promise.all(
    signaturePictureIds(html).map(async (id) => {
      try {
        out.set(await pictureUrl(mc, id), signaturePicturePath(id));
      } catch {
        /* stays a broken picture; the address is kept */
      }
    }),
  );
  return out;
}

/** Swap the keys and values of a display ⇄ stored map. */
export function invert(map: ReadonlyMap<string, string>): Map<string, string> {
  return new Map([...map].map(([a, b]) => [b, a]));
}

/** Signature HTML ready to show on this page (for a read-only preview). */
export function useShownSignature(mc: MailClient, html: string): string {
  const [map, setMap] = useState<{ html: string; toShown: Map<string, string> } | null>(null);
  useEffect(() => {
    if (!html || picturesLoadInPage(mc) || !signaturePictureIds(html).length) return;
    let live = true;
    void resolveSignaturePictures(mc, html).then((m) => live && setMap({ html, toShown: invert(m) }));
    return () => {
      live = false;
    };
  }, [mc, html]);
  return useMemo(() => (map && map.html === html ? mapImageSources(html, map.toShown) : html), [map, html]);
}
