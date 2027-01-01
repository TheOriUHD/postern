import { useRef, type KeyboardEvent, type PointerEvent } from "react";
import { t } from "../../lib/i18n";
import { clampListWidth, DIVIDER_WIDTH, SPLIT_LIST_MIN, SPLIT_MESSAGE_MIN } from "./layout";

/**
 * The line between the table and the message: drag it (or use the arrow keys) to divide the room,
 * double click for the usual division. While dragging only the CSS variable changes, so nothing
 * re-renders until it is let go.
 */
export function ListDivider({ main, room, width, onChange }: { main: HTMLElement; room: number; width: number; onChange: (w: number | null) => void }) {
  const next = useRef(width);
  const start = (e: PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    e.preventDefault();
    const el = e.currentTarget;
    const from = e.clientX;
    next.current = width;
    el.setPointerCapture(e.pointerId);
    document.documentElement.classList.add("is-resizing-column");
    const move = (ev: globalThis.PointerEvent) => {
      next.current = clampListWidth(width + ev.clientX - from, room);
      main.style.setProperty("--list-split", `${next.current}px`);
    };
    const end = () => {
      el.removeEventListener("pointermove", move);
      el.removeEventListener("pointerup", end);
      el.removeEventListener("pointercancel", end);
      document.documentElement.classList.remove("is-resizing-column");
      if (next.current !== width) onChange(next.current);
    };
    el.addEventListener("pointermove", move);
    el.addEventListener("pointerup", end);
    el.addEventListener("pointercancel", end);
  };
  const keys = (e: KeyboardEvent) => {
    if (e.key === "ArrowLeft" || e.key === "ArrowRight") onChange(clampListWidth(width + (e.key === "ArrowLeft" ? -24 : 24), room));
    else if (e.key === "Enter") onChange(null);
    else return;
    e.preventDefault();
    e.stopPropagation();
  };
  return (
    <div
      role="separator"
      tabIndex={0}
      className="list-divider"
      aria-orientation="vertical"
      aria-label={t("Width of the list")}
      aria-valuemin={SPLIT_LIST_MIN}
      aria-valuemax={room - SPLIT_MESSAGE_MIN - DIVIDER_WIDTH}
      aria-valuenow={width}
      title={t("Drag to resize, double click to reset")}
      onPointerDown={start}
      onDoubleClick={() => onChange(null)}
      onKeyDown={keys}
    />
  );
}
