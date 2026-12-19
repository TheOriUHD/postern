/**
 * The drawing behind "Draw signature": strokes in CSS pixels, each point with its line width,
 * drawn as quadratic curves through the midpoints of the points (smooth at any speed), and
 * exported cropped to the ink on a transparent background.
 */

export interface PadPoint {
  x: number;
  y: number;
  /** Line width here, CSS pixels. */
  w: number;
}

export type Stroke = PadPoint[];

/** Dark ink, readable on the white paper; the Hub adds a thin white edge for dark backgrounds. */
export const INK = "#151a24";

/** The line width of a mouse or finger, and the middle of a pen's range. */
export const BASE_WIDTH = 2.6;

/**
 * The line width for a pointer: a pen follows its pressure (light touch thin, pressed down
 * bold), a mouse or finger draws evenly.
 */
export function lineWidth(pointerType: string, pressure: number, base = BASE_WIDTH): number {
  if (pointerType !== "pen") return base;
  // Some pens report 0 for a moment while they land: draw that like a light touch.
  const p = Math.min(1, Math.max(0, pressure || 0.2));
  return base * (0.4 + 1.2 * p);
}

/**
 * Add a point to a stroke. Points closer than `minDist` to the last one are skipped (they only
 * add jitter), and the width changes gradually so a pen's pressure doesn't make it lumpy.
 * Returns whether the point was added.
 */
export function addPoint(stroke: Stroke, p: PadPoint, minDist = 0.8): boolean {
  const last = stroke[stroke.length - 1];
  if (last) {
    if (Math.hypot(p.x - last.x, p.y - last.y) < minDist) return false;
    stroke.push({ x: p.x, y: p.y, w: last.w * 0.6 + p.w * 0.4 });
    return true;
  }
  stroke.push({ ...p });
  return true;
}

export interface Segment {
  from: { x: number; y: number };
  ctrl: { x: number; y: number };
  to: { x: number; y: number };
  width: number;
}

const mid = (a: PadPoint, b: PadPoint) => ({ x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 });

/**
 * The pieces a stroke is drawn with: from the midpoint before each point to the midpoint after
 * it, bent towards the point itself. The first piece starts at the first point and the last
 * ends at the last point, so nothing of the line is cut off. One point is a dot (a segment of
 * length 0, drawn as a filled circle).
 */
export function strokeSegments(stroke: Stroke): Segment[] {
  const n = stroke.length;
  if (n === 0) return [];
  const first = stroke[0]!;
  if (n === 1) return [{ from: { x: first.x, y: first.y }, ctrl: { x: first.x, y: first.y }, to: { x: first.x, y: first.y }, width: first.w }];
  if (n === 2) {
    const b = stroke[1]!;
    return [{ from: { x: first.x, y: first.y }, ctrl: mid(first, b), to: { x: b.x, y: b.y }, width: (first.w + b.w) / 2 }];
  }
  const out: Segment[] = [];
  let from = { x: first.x, y: first.y };
  for (let i = 1; i < n - 1; i++) {
    const p = stroke[i]!;
    const to = mid(p, stroke[i + 1]!);
    out.push({ from, ctrl: { x: p.x, y: p.y }, to, width: p.w });
    from = to;
  }
  const last = stroke[n - 1]!;
  out.push({ from, ctrl: mid(from as PadPoint, last), to: { x: last.x, y: last.y }, width: last.w });
  return out;
}

export interface Bounds {
  x: number;
  y: number;
  width: number;
  height: number;
}

/** The box around all ink, line widths included; null when nothing is drawn. */
export function strokeBounds(strokes: readonly Stroke[]): Bounds | null {
  let minX = Infinity;
  let minY = Infinity;
  let maxX = -Infinity;
  let maxY = -Infinity;
  for (const s of strokes)
    for (const p of s) {
      const r = p.w / 2;
      minX = Math.min(minX, p.x - r);
      minY = Math.min(minY, p.y - r);
      maxX = Math.max(maxX, p.x + r);
      maxY = Math.max(maxY, p.y + r);
    }
  if (minX === Infinity) return null;
  return { x: minX, y: minY, width: maxX - minX, height: maxY - minY };
}

/** The bits of CanvasRenderingContext2D the drawing uses (a stand-in in tests). */
export interface InkContext {
  strokeStyle: string | CanvasGradient | CanvasPattern;
  fillStyle: string | CanvasGradient | CanvasPattern;
  lineWidth: number;
  lineCap: CanvasLineCap;
  lineJoin: CanvasLineJoin;
  beginPath(): void;
  moveTo(x: number, y: number): void;
  quadraticCurveTo(cpx: number, cpy: number, x: number, y: number): void;
  arc(x: number, y: number, r: number, start: number, end: number): void;
  stroke(): void;
  fill(): void;
}

/** Draw strokes: `scale` and the offset map stroke coordinates to the context's. */
export function drawStrokes(ctx: InkContext, strokes: readonly Stroke[], scale = 1, dx = 0, dy = 0, color = INK): void {
  ctx.strokeStyle = color;
  ctx.fillStyle = color;
  ctx.lineCap = "round";
  ctx.lineJoin = "round";
  const X = (x: number) => (x + dx) * scale;
  const Y = (y: number) => (y + dy) * scale;
  for (const s of strokes) {
    if (s.length === 1) {
      const p = s[0]!;
      ctx.beginPath();
      ctx.arc(X(p.x), Y(p.y), (p.w / 2) * scale, 0, Math.PI * 2);
      ctx.fill();
      continue;
    }
    for (const seg of strokeSegments(s)) {
      ctx.beginPath();
      ctx.lineWidth = seg.width * scale;
      ctx.moveTo(X(seg.from.x), Y(seg.from.y));
      ctx.quadraticCurveTo(X(seg.ctrl.x), Y(seg.ctrl.y), X(seg.to.x), Y(seg.to.y));
      ctx.stroke();
    }
  }
}

export interface ExportPlan {
  /** Canvas size in pixels. */
  width: number;
  height: number;
  scale: number;
  /** Added to stroke coordinates before scaling. */
  dx: number;
  dy: number;
}

/**
 * The picture a drawing is exported to: cropped to the ink with a small margin, at `scale`
 * (2× or more, sharp on high-density screens), smaller only where it would exceed `maxSide` pixels.
 */
export function exportPlan(strokes: readonly Stroke[], scale = 2, margin = 6, maxSide = 4096): ExportPlan | null {
  const b = strokeBounds(strokes);
  if (!b) return null;
  const w = b.width + 2 * margin;
  const h = b.height + 2 * margin;
  const s = Math.min(scale, maxSide / w, maxSide / h);
  return { width: Math.max(1, Math.ceil(w * s)), height: Math.max(1, Math.ceil(h * s)), scale: s, dx: margin - b.x, dy: margin - b.y };
}

/** The drawing as a transparent PNG; null when nothing is drawn. */
export async function exportPng(strokes: readonly Stroke[], scale = 2): Promise<Blob | null> {
  const plan = exportPlan(strokes, scale);
  if (!plan) return null;
  const canvas = document.createElement("canvas");
  canvas.width = plan.width;
  canvas.height = plan.height;
  const ctx = canvas.getContext("2d");
  if (!ctx) return null;
  drawStrokes(ctx, strokes, plan.scale, plan.dx, plan.dy);
  return new Promise((resolve) => canvas.toBlob(resolve, "image/png"));
}
