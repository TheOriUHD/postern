/** What printing waits for: no message still loading, and every message frame drawn with its pictures. */
export interface PrintSnapshot {
  /** Message bodies still fetching (skeletons on screen). */
  loading: number;
  /** One entry per message frame: its document loaded, and each picture done (loaded or failed). */
  frames: { loaded: boolean; images: boolean[] }[];
}

export function printable(s: PrintSnapshot): boolean {
  return s.loading === 0 && s.frames.every((f) => f.loaded && f.images.every(Boolean));
}

export function snapshot(root: ParentNode): PrintSnapshot {
  // The frames are sandboxed (no access to their document): HtmlFrame marks one data-loaded once
  // its load event fired, which comes after the pictures it had.
  const frames = Array.from(root.querySelectorAll<HTMLIFrameElement>("iframe.mail-frame")).map((f) => ({
    loaded: f.dataset.loaded === "1",
    images: [],
  }));
  return { loading: root.querySelectorAll(".msg-loading").length, frames };
}

/** Resolves once the conversation can print, or after `maxMs` (a picture that never answers). */
export function whenPrintable(root: ParentNode, maxMs = 8000): Promise<void> {
  const start = performance.now();
  return new Promise((resolve) => {
    let calm = 0;
    const step = () => {
      // Two ready frames in a row: the expanded messages have rendered, not just been asked for.
      calm = printable(snapshot(root)) ? calm + 1 : 0;
      if (calm >= 2 || performance.now() - start > maxMs) resolve();
      else requestAnimationFrame(step);
    };
    requestAnimationFrame(step);
  });
}
