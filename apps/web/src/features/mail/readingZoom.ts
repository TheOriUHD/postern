import { createStore } from "../../lib/store";

/**
 * Text size for reading mail (this browser only): message bodies are scaled, the rest of the app
 * stays as it is. Steps like a browser's zoom.
 */
export const READING_ZOOM_STEPS = [0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2] as const;
const KEY = "mc-reading-zoom";

/** The step next to `current` in `dir`: 1 bigger, -1 smaller, 0 back to 100 %. */
export function nextZoom(current: number, dir: -1 | 0 | 1): number {
  if (dir === 0) return 1;
  const steps = READING_ZOOM_STEPS as readonly number[];
  if (dir > 0) return steps.find((s) => s > current + 0.001) ?? steps[steps.length - 1]!;
  return [...steps].reverse().find((s) => s < current - 0.001) ?? steps[0]!;
}

function read(): number {
  try {
    const v = Number(localStorage.getItem(KEY));
    return (READING_ZOOM_STEPS as readonly number[]).includes(v) ? v : 1;
  } catch {
    return 1;
  }
}

export const readingZoom = createStore({ zoom: typeof localStorage === "undefined" ? 1 : read() });

export function zoomReading(dir: -1 | 0 | 1): void {
  const zoom = nextZoom(readingZoom.get().zoom, dir);
  readingZoom.set({ zoom });
  try {
    if (zoom === 1) localStorage.removeItem(KEY);
    else localStorage.setItem(KEY, String(zoom));
  } catch {
    /* private mode */
  }
}
