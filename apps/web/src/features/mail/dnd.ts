/**
 * Drag and drop inside the mail screen: conversations from the list onto sidebar folders, views
 * and tags; a folder onto another folder (or its mailbox) to nest it. The payload lives here
 * while a drag is on, since a page can't read dataTransfer until the drop; the dataTransfer
 * carries it too ("postern:threads:a,b" like the Mac app) so other windows see plain text.
 */
import type { ID } from "@postern/protocol";
import { useRef, useState, type DragEvent } from "react";
import { createStore } from "../../lib/store";
import { plural, t } from "../../lib/i18n";

export type DragPayload = { kind: "threads"; ids: ID[] } | { kind: "folder"; folderId: ID };

const MIME = "application/x-postern";

export const drag = createStore({ payload: null as DragPayload | null });

/** Mouse and trackpad only: on touch screens a long press selects a row instead. */
export const canDrag = typeof window !== "undefined" && typeof window.matchMedia === "function" && window.matchMedia("(pointer: fine)").matches;

function encode(p: DragPayload): string {
  return p.kind === "threads" ? `postern:threads:${p.ids.join(",")}` : `postern:folder:${p.folderId}`;
}

/** "3 conversations" next to the pointer instead of a ghost of the whole row. */
function dragImage(e: DragEvent, text: string): void {
  if (typeof document === "undefined" || !e.dataTransfer.setDragImage) return;
  const el = document.createElement("div");
  el.className = "drag-chip";
  el.textContent = text;
  document.body.appendChild(el);
  e.dataTransfer.setDragImage(el, -12, -6);
  setTimeout(() => el.remove(), 0);
}

export function startDrag(e: DragEvent, payload: DragPayload, label?: string): void {
  e.dataTransfer.effectAllowed = "move";
  e.dataTransfer.setData(MIME, JSON.stringify(payload));
  e.dataTransfer.setData("text/plain", encode(payload));
  const text = label ?? (payload.kind === "threads" ? (payload.ids.length === 1 ? t("1 conversation") : plural(payload.ids.length, "{n} conversation", "{n} conversations")) : "");
  if (text) dragImage(e, text);
  drag.set({ payload });
}

export function endDrag(): void {
  drag.set({ payload: null });
}

/**
 * A place things can be dropped on. `accept` says whether this drag fits (checked while
 * hovering, so only valid targets light up); `onDrop` does it. Returns the handlers to spread
 * on the element and whether a fitting drag is over it.
 */
export function useDropTarget(accept: ((p: DragPayload) => boolean) | null, onDrop: (p: DragPayload) => void) {
  const [over, setOver] = useState(false);
  const depth = useRef(0);
  const fits = (): DragPayload | null => {
    const p = drag.get().payload;
    return p && accept?.(p) ? p : null;
  };
  if (!accept) return { over: false, handlers: {} };
  return {
    over,
    handlers: {
      onDragEnter: (e: DragEvent) => {
        if (!fits()) return;
        e.preventDefault();
        depth.current++;
        setOver(true);
      },
      onDragOver: (e: DragEvent) => {
        if (!fits()) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = "move";
      },
      onDragLeave: () => {
        depth.current = Math.max(0, depth.current - 1);
        if (!depth.current) setOver(false);
      },
      onDrop: (e: DragEvent) => {
        depth.current = 0;
        setOver(false);
        const p = fits();
        if (!p) return;
        e.preventDefault();
        endDrag();
        onDrop(p);
      },
    },
  };
}
