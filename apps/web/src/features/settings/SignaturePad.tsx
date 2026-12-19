import { Eraser, ImageUp, Undo2 } from "lucide-react";
import { useCallback, useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";
import { Dialog, Spinner } from "../../components/ui";
import { t } from "../../lib/i18n";
import { addPoint, drawStrokes, exportPng, lineWidth, type Stroke } from "./signatureInk";

/**
 * "Draw signature": a sheet of white paper to sign on with a pen, a finger or the mouse.
 * `onPicture` uploads the result (a transparent PNG of the ink, or a photo or scan of a
 * signature on paper) as a handwritten signature and puts it in; it rejects with a message.
 */
export function SignaturePadDialog({ onClose, onPicture }: { onClose: () => void; onPicture: (file: File) => Promise<void> }) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const fileRef = useRef<HTMLInputElement>(null);
  const strokes = useRef<Stroke[]>([]);
  const active = useRef<{ id: number; stroke: Stroke } | null>(null);
  const frame = useRef(0);
  const [count, setCount] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const redraw = useCallback(() => {
    frame.current = 0;
    const canvas = canvasRef.current;
    const ctx = canvas?.getContext("2d");
    if (!canvas || !ctx) return;
    const dpr = window.devicePixelRatio || 1;
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.clearRect(0, 0, canvas.width, canvas.height);
    drawStrokes(ctx, strokes.current, dpr);
  }, []);

  const schedule = useCallback(() => {
    if (!frame.current) frame.current = requestAnimationFrame(redraw);
  }, [redraw]);

  // The canvas has as many pixels as the screen shows (sharp on high-density screens), also
  // after the window or the zoom changes.
  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const fit = () => {
      const dpr = window.devicePixelRatio || 1;
      const r = canvas.getBoundingClientRect();
      const w = Math.max(1, Math.round(r.width * dpr));
      const h = Math.max(1, Math.round(r.height * dpr));
      if (canvas.width !== w || canvas.height !== h) {
        canvas.width = w;
        canvas.height = h;
      }
      redraw();
    };
    fit();
    const ro = typeof ResizeObserver === "function" ? new ResizeObserver(fit) : null;
    ro?.observe(canvas);
    return () => {
      ro?.disconnect();
      if (frame.current) cancelAnimationFrame(frame.current);
    };
  }, [redraw]);

  const pointAt = (e: PointerEvent | ReactPointerEvent) => {
    const r = canvasRef.current!.getBoundingClientRect();
    return { x: e.clientX - r.left, y: e.clientY - r.top, w: lineWidth(e.pointerType, e.pressure) };
  };

  const onDown = (e: ReactPointerEvent<HTMLCanvasElement>) => {
    if (busy || active.current || (e.pointerType === "mouse" && e.button !== 0)) return;
    e.preventDefault();
    e.currentTarget.setPointerCapture(e.pointerId);
    e.currentTarget.focus({ preventScroll: true });
    const stroke: Stroke = [];
    addPoint(stroke, pointAt(e));
    active.current = { id: e.pointerId, stroke };
    strokes.current = [...strokes.current, stroke];
    setError(null);
    schedule();
  };

  const onMove = (e: ReactPointerEvent<HTMLCanvasElement>) => {
    const a = active.current;
    if (!a || a.id !== e.pointerId) return;
    // Every point the pointer passed since the last event, not only the latest (smoother lines).
    const events = typeof e.nativeEvent.getCoalescedEvents === "function" ? e.nativeEvent.getCoalescedEvents() : [];
    for (const ev of events.length ? events : [e.nativeEvent]) addPoint(a.stroke, pointAt(ev));
    schedule();
  };

  const onUp = (e: ReactPointerEvent<HTMLCanvasElement>) => {
    const a = active.current;
    if (!a || a.id !== e.pointerId) return;
    active.current = null;
    setCount(strokes.current.length);
    schedule();
  };

  const undo = () => {
    strokes.current = strokes.current.slice(0, -1);
    setCount(strokes.current.length);
    schedule();
  };

  const clear = () => {
    strokes.current = [];
    setCount(0);
    schedule();
  };

  const submit = async (file: () => Promise<File | null>) => {
    if (busy) return;
    setBusy(true);
    setError(null);
    try {
      const f = await file();
      if (!f) return;
      await onPicture(f);
      onClose();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const insert = () =>
    void submit(async () => {
      const png = await exportPng(strokes.current);
      return png ? new File([png], "signature.png", { type: "image/png" }) : null;
    });

  return (
    <Dialog
      open
      onOpenChange={(o) => !o && !busy && onClose()}
      outsideClose={false}
      wide
      title={t("Draw signature")}
      description={t("Sign with your mouse, a finger or a pen. Only the ink goes into your signature, so it looks right on light and dark backgrounds.")}
      footer={
        <>
          <button type="button" className="btn sig-pad-upload" onClick={() => fileRef.current?.click()} disabled={busy}>
            <ImageUp aria-hidden /> {t("Upload an image instead")}
          </button>
          <span className="sig-pad-spacer" />
          <button type="button" className="btn" onClick={onClose} disabled={busy}>
            {t("Cancel")}
          </button>
          <button type="button" className="btn btn-primary" onClick={insert} disabled={busy || count === 0}>
            {busy ? <Spinner size={12} /> : null} {t("Insert")}
          </button>
        </>
      }
    >
      <div className="sig-pad">
        <canvas
          ref={canvasRef}
          className="sig-pad-paper"
          tabIndex={0}
          role="img"
          aria-label={count ? t("Your signature, {n} strokes", { n: count }) : t("Signing area, empty")}
          onPointerDown={onDown}
          onPointerMove={onMove}
          onPointerUp={onUp}
          onPointerCancel={onUp}
          onKeyDown={(e) => {
            if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "z" && count) {
              e.preventDefault();
              undo();
            }
          }}
        />
        <span className="sig-pad-line" aria-hidden />
        <div className="sig-pad-tools" role="toolbar" aria-label={t("Drawing")}>
          <button type="button" className="btn btn-sm" onClick={undo} disabled={busy || count === 0}>
            <Undo2 aria-hidden /> {t("Undo last stroke")}
          </button>
          <button type="button" className="btn btn-sm" onClick={clear} disabled={busy || count === 0}>
            <Eraser aria-hidden /> {t("Clear")}
          </button>
        </div>
        {error && (
          <p className="sig-pad-error" role="alert">
            {error}
          </p>
        )}
      </div>
      <input
        ref={fileRef}
        type="file"
        accept="image/*"
        hidden
        onChange={(e) => {
          const f = e.target.files?.[0];
          e.target.value = "";
          if (f) void submit(async () => f);
        }}
      />
    </Dialog>
  );
}
