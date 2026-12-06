import type { MailClient } from "@postern/core";

/**
 * Fallback for images the WebView could not load by itself.
 *
 * Message HTML refers to its images by signed API links, which the WebView
 * normally loads directly (see `absolutizeApiUrls`): nothing passes through
 * JavaScript and the text never waits for a picture. When that is not possible
 * — the server sits behind an access gateway that wants headers a WebView
 * cannot send — the app fetches the failed image itself, with its own
 * credentials, and hands it to the page as a `data:` URI. One image at a time
 * is put in place as it arrives; the message is on screen long before.
 */

/** Cached images are bounded by size, not by count: a few large photos must not push the app out of memory. */
const MAX_CACHE_CHARS = 16 * 1024 * 1024;
const MAX_IMAGE_BYTES = 4 * 1024 * 1024;
const MAX_PARALLEL = 3;

const cache = new Map<string, string>();
let cacheChars = 0;

function remember(key: string, value: string): void {
  const old = cache.get(key);
  if (old !== undefined) {
    cacheChars -= old.length;
    cache.delete(key);
  }
  cache.set(key, value);
  cacheChars += value.length;
  // Least recently used first (Map keeps insertion order; a hit re-inserts).
  for (const [k, v] of cache) {
    if (cacheChars <= MAX_CACHE_CHARS || k === key) break;
    cache.delete(k);
    cacheChars -= v.length;
  }
}

function recall(key: string): string | undefined {
  const hit = cache.get(key);
  if (hit === undefined) return undefined;
  cache.delete(key);
  cache.set(key, hit);
  return hit;
}

function blobToDataUri(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result));
    reader.onerror = () => reject(reader.error ?? new Error("read failed"));
    reader.readAsDataURL(blob);
  });
}

/** The API path of an image URL ("/api/v1/…"), or null when it is not one of ours. */
export function apiPathOf(url: string, apiBase: string): string | null {
  if (url.startsWith("/api/")) return url;
  const base = apiBase.replace(/\/+$/, "");
  if (url.startsWith(`${base}/api/`)) return url.slice(base.length);
  // The in-app mail service: any loopback address is this device, whatever port a saved body remembers.
  const local = /^https?:\/\/(?:127\.0\.0\.1|localhost|\[::1\]):\d+(\/api\/.*)$/i;
  if (local.test(`${base}/api/`)) return local.exec(url)?.[1] ?? null;
  return null;
}

let running = 0;
const waiting: (() => void)[] = [];

async function slot<T>(work: () => Promise<T>): Promise<T> {
  if (running >= MAX_PARALLEL) await new Promise<void>((resolve) => waiting.push(resolve));
  running++;
  try {
    return await work();
  } finally {
    running--;
    waiting.shift()?.();
  }
}

/**
 * Fetches one image of a message through the app's own connection and returns
 * it as a `data:` URI; null when it is not an API image, too large, or cannot
 * be had (the page then simply keeps its empty image).
 */
export async function fetchImageDataUri(client: MailClient, apiBase: string, url: string, signal?: AbortSignal): Promise<string | null> {
  const path = apiPathOf(url, apiBase);
  if (!path) return null;
  const cached = recall(path);
  if (cached) return cached;
  return slot(async () => {
    if (signal?.aborted) return null;
    try {
      const res = await client.api.raw("GET", path, { retries: 0, timeoutMs: 20_000, signal });
      const blob = await res.blob();
      if (blob.size > MAX_IMAGE_BYTES) return null;
      const uri = await blobToDataUri(blob);
      remember(path, uri);
      return uri;
    } catch {
      return null;
    }
  });
}

/**
 * The script that answers the page's report of a picture it could not load (see `emailScript`):
 * the picture as a `data:` URI, or, when the app could not get it either, its quiet box.
 */
export function imageReply(index: number, uri: string | null): string {
  return uri ? `window.__mcImg&&window.__mcImg(${index},${JSON.stringify(uri)});true;` : `window.__mcImgOff&&window.__mcImgOff(${index});true;`;
}
