import type { Editor } from "@tiptap/react";
import { Bold, Italic, Link2, Quote, Strikethrough, Underline } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { IconButton } from "../../components/ui";
import { t } from "../../lib/i18n";
import { requestLink } from "./FormatBar";

/** The text selection the bar floats over, or null (nothing selected, a picture, not focused). */
function selectionBox(editor: Editor): { left: number; top: number; bottom: number } | null {
  const { state, view } = editor;
  const { from, to, empty } = state.selection;
  if (empty || !editor.isFocused || !state.doc.textBetween(from, to).length) return null;
  try {
    const a = view.coordsAtPos(from);
    const b = view.coordsAtPos(to);
    return { left: a.top === b.top ? (a.left + b.left) / 2 : a.left, top: a.top, bottom: b.bottom };
  } catch {
    return null; // no layout (tests)
  }
}

/**
 * The small bar over a text selection: Bold, Italic, Underline, Strikethrough, Quote and Link.
 * Gone when the selection collapses (typing included), on scroll, and when the editor is left.
 */
export function SelectionToolbar({ editor }: { editor: Editor }) {
  const [box, setBox] = useState<{ left: number; top: number; bottom: number } | null>(null);
  const [, force] = useState(0);
  const ref = useRef<HTMLDivElement>(null);
  const dragging = useRef(false);

  useEffect(() => {
    if (editor.isDestroyed) return;
    const dom = editor.view.dom;
    const update = () => {
      setBox(dragging.current ? null : selectionBox(editor));
      force((n) => n + 1);
    };
    const hide = () => setBox(null);
    const down = () => {
      dragging.current = true;
      hide();
    };
    const up = () => {
      if (!dragging.current) return;
      dragging.current = false;
      // The editor reads the new selection after the mouse is up.
      setTimeout(update, 0);
    };
    const blur = ({ event }: { event: FocusEvent }) => {
      if (!ref.current?.contains(event.relatedTarget as Node | null)) hide();
    };
    editor.on("selectionUpdate", update);
    editor.on("transaction", update);
    editor.on("blur", blur);
    dom.addEventListener("mousedown", down);
    window.addEventListener("mouseup", up);
    window.addEventListener("resize", hide);
    document.addEventListener("scroll", hide, true);
    return () => {
      editor.off("selectionUpdate", update);
      editor.off("transaction", update);
      editor.off("blur", blur);
      dom.removeEventListener("mousedown", down);
      window.removeEventListener("mouseup", up);
      window.removeEventListener("resize", hide);
      document.removeEventListener("scroll", hide, true);
    };
  }, [editor]);

  // Placed inside the editor's box (dialogs keep clicks to their own content): above the
  // selection, below it when there is no room, never past the sides.
  useLayoutEffect(() => {
    const el = ref.current;
    const host = el?.offsetParent ?? el?.parentElement;
    if (!el || !host || !box) return;
    const r = host.getBoundingClientRect();
    const left = Math.max(0, Math.min(box.left - r.left - el.offsetWidth / 2, r.width - el.offsetWidth));
    const above = box.top - el.offsetHeight - 6;
    el.style.left = `${left}px`;
    el.style.top = `${(above < 8 ? box.bottom + 6 : above) - r.top}px`;
  });

  if (!box) return null;
  const btn = (label: string, keys: string, active: boolean, run: () => void, icon: ReactNode) => (
    <IconButton size="sm" label={label} keys={keys} active={active} aria-pressed={active} onMouseDown={(e) => e.preventDefault()} onClick={run} tipSide="top">
      {icon}
    </IconButton>
  );
  return (
    <div ref={ref} className="selection-bar" role="toolbar" aria-label={t("Selection formatting")}>
      {btn(t("Bold"), "mod+b", editor.isActive("bold"), () => editor.chain().focus().toggleBold().run(), <Bold />)}
      {btn(t("Italic"), "mod+i", editor.isActive("italic"), () => editor.chain().focus().toggleItalic().run(), <Italic />)}
      {btn(t("Underline"), "mod+u", editor.isActive("underline"), () => editor.chain().focus().toggleUnderline().run(), <Underline />)}
      {btn(t("Strikethrough"), "mod+shift+s", editor.isActive("strike"), () => editor.chain().focus().toggleStrike().run(), <Strikethrough />)}
      {btn(t("Quote"), "mod+shift+b", editor.isActive("blockquote"), () => editor.chain().focus().toggleBlockquote().run(), <Quote />)}
      {btn(t("Link"), "mod+k", editor.isActive("link"), () => {
        setBox(null);
        requestLink(editor.view.dom);
      }, <Link2 />)}
    </div>
  );
}
