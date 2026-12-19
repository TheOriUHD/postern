/** Saving files from the page: blobs, file names, and dragging a message out as a file. */

/** A file name made from a subject: no characters file systems refuse, not too long. */
export function safeFileName(subject: string, ext: string, fallback = "message"): string {
  // eslint-disable-next-line no-control-regex -- control characters are exactly what this removes
  const base = subject.replace(/[\\/:*?"<>|\u0000-\u001f]+/g, " ").replace(/\s+/g, " ").trim().replace(/^\.+/, "").slice(0, 80).trim() || fallback;
  return `${base}.${ext}`;
}

/** Hands a blob to the browser as a download. */
export function downloadBlob(blob: Blob, name: string): void {
  const url = URL.createObjectURL(blob);
  downloadHref(url, name);
  setTimeout(() => URL.revokeObjectURL(url), 30_000);
}

/** Starts a download of an address (same origin, or a blob:). */
export function downloadHref(href: string, name: string): void {
  const a = document.createElement("a");
  a.href = href;
  a.download = name;
  a.rel = "noopener";
  document.body.append(a);
  a.click();
  a.remove();
}

/**
 * The value for Chrome's `DownloadURL` drag data ("type:name:url"), which turns a drag out of the
 * window into a file in the place it is dropped. Colons in the name would end it early.
 */
export function downloadUrlData(contentType: string, name: string, absoluteUrl: string): string {
  return `${contentType}:${name.replace(/:/g, " ")}:${absoluteUrl}`;
}
