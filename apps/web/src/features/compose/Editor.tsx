import { EditorContent, useEditor, type Editor, type UseEditorOptions } from "@tiptap/react";
import { composeFontByKey, templateAtCaret } from "@postern/core";
import type { Template } from "@postern/protocol";
import { forwardRef, useEffect, useImperativeHandle, useMemo, useRef, useState } from "react";
import { t } from "../../lib/i18n";
import { composeExtensions } from "./composeExtensions";
import { normalizeComposeHtml, toComposeHtml } from "./composeHtml";
import { requestLink } from "./FormatBar";
import { pasteTakesFiles } from "./paste";
import { placeCaretAtMark } from "./templateInsert";

export { FormatBar } from "./FormatBar";

export interface EditorSelection {
  from: number;
  to: number;
}

export interface EditorHandle {
  /** Focus the text where the caret already is. */
  focus: () => void;
  focusEnd: () => void;
  hasFocus: () => boolean;
  getHTML: () => string;
  setHTML: (html: string) => void;
  insertHTML: (html: string) => void;
  /** Add to the end of the text without moving the caret into it. */
  appendHTML: (html: string) => void;
  insertImage: (src: string, alt?: string) => void;
  /** Point pictures at another address (a saved picture finished loading); not an edit, not undoable. */
  replaceImageSrc: (from: string, to: string) => void;
  isEmpty: () => boolean;
  editor: Editor | null;
}

interface Props {
  initialHTML: string;
  placeholder?: string;
  onChange: (html: string) => void;
  /** `shift`: ⌘⇧↩ / Ctrl+Shift+Enter (send and archive, where the composer offers it). */
  onSend: (opts?: { shift?: boolean }) => void;
  /**
   * Pasted or dropped files. Leave it out for editors that take no attachments (signatures,
   * templates): files are then left to the browser instead of being swallowed.
   */
  onFiles?: (files: File[], inline: boolean) => void;
  templates: Template[];
  onTemplate: (t: Template) => void;
  /** The HTML a template inserts (placeholders filled, {cursor} as CARET_MARK); default its own. */
  fillTemplate?: (t: Template) => string;
  sendOnEnter?: boolean;
  /** true / "start": caret at the top; "end": after the existing text. */
  autoFocus?: boolean | "start" | "end";
  /** Where the caret was before the editor was last taken off screen. */
  initialSelection?: EditorSelection | null;
  onSelection?: (sel: EditorSelection) => void;
  /** The editor is ready (again: React may set it up twice); `getHTML` works from here on. */
  onReady?: () => void;
  /** The sender's default compose font (a COMPOSE_FONTS key) and size in px: shown, never written. */
  composeFont?: string;
  composeFontSize?: number;
  /** The sender's default compose font (a COMPOSE_FONTS key) and size in px: shown, never written. */
  composeFont?: string;
}

/** Rich text editor (TipTap) with markdown shortcuts, pasted images, and ;shortcut templates. */
export const MailEditor = forwardRef<EditorHandle, Props>(function MailEditor({ initialHTML, placeholder, onChange, onSend, onFiles, templates, onTemplate, fillTemplate, sendOnEnter, autoFocus, initialSelection, onSelection, onReady, composeFont, composeFontSize }, ref) {
  const [templateHit, setTemplateHit] = useState<Template | null>(null);
  const hitRef = useRef<Template | null>(null);
  hitRef.current = templateHit;
  const handlers = useRef({ onSend, onFiles, onChange, onTemplate, fillTemplate, templates, sendOnEnter, onSelection, onReady });
  handlers.current = { onSend, onFiles, onChange, onTemplate, fillTemplate, templates, sendOnEnter, onSelection, onReady };
  const applyRef = useRef<(tpl: Template) => void>(() => undefined);

  const extensions = useMemo(() => composeExtensions({ placeholder: placeholder ?? t("Write your message…") }), [placeholder]);

  // Built once: the handlers only read refs, and a stable object spares the editor a
  // re-configuration every time the composer around it draws again.
  const editorProps = useMemo<NonNullable<UseEditorOptions["editorProps"]>>(
    () => ({
      attributes: { class: "editor-content", "aria-label": t("Message body"), role: "textbox", "aria-multiline": "true" },
      handleKeyDown: (_view, event) => {
        // Returning true makes the editor call preventDefault: the composer around it sees that
        // and does not send a second time.
        if ((event.metaKey || event.ctrlKey) && event.key === "Enter") {
          handlers.current.onSend({ shift: event.shiftKey });
          return true;
        }
        if ((event.metaKey || event.ctrlKey) && !event.shiftKey && !event.altKey && event.key.toLowerCase() === "k") {
          requestLink(_view.dom);
          return true;
        }
        if (handlers.current.sendOnEnter && event.key === "Enter" && !event.shiftKey && !event.isComposing) {
          handlers.current.onSend();
          return true;
        }
        const hit = hitRef.current;
        if (hit && (event.key === "Tab" || event.key === "Enter")) {
          applyRef.current(hit);
          return true;
        }
        return false;
      },
      // Pasted HTML is read with the same rules as a draft (font tags, Gmail indents, Word colours…).
      transformPastedHTML: (html) => normalizeComposeHtml(html),
      handlePaste: (_view, event) => {
        const take = handlers.current.onFiles;
        const data = event.clipboardData;
        const files = [...(data?.files ?? [])];
        if (!take || !pasteTakesFiles(files, data?.getData("text/html") ?? "", data?.getData("text/plain") ?? "")) return false;
        event.preventDefault();
        take(files, files.every((f) => f.type.startsWith("image/")));
        return true;
      },
      handleDrop: (_view, event) => {
        const take = handlers.current.onFiles;
        const files = [...((event as DragEvent).dataTransfer?.files ?? [])];
        if (!take || !files.length) return false;
        event.preventDefault();
        take(files, false);
        return true;
      },
    }),
    [],
  );

  const editor = useEditor({
    extensions,
    content: normalizeComposeHtml(initialHTML),
    autofocus: false,
    immediatelyRender: true,
    shouldRerenderOnTransaction: false,
    editorProps,
    onUpdate: ({ editor: ed }) => {
      handlers.current.onChange(toComposeHtml(ed.getJSON()));
      const { from, to } = ed.state.selection;
      handlers.current.onSelection?.({ from, to });
      // ;shortcut detection right before the caret
      const before = ed.state.doc.textBetween(Math.max(0, from - 40), from, "\n", "\n");
      setTemplateHit(templateAtCaret(before, handlers.current.templates) ?? null);
    },
    onSelectionUpdate: ({ editor: ed }) => {
      setTemplateHit(null);
      const { from, to } = ed.state.selection;
      handlers.current.onSelection?.({ from, to });
    },
  });

  applyRef.current = (tpl: Template) => {
    if (!editor) return;
    const { from } = editor.state.selection;
    const len = (tpl.shortcut?.length ?? 0) + 1;
    editor.chain().focus().deleteRange({ from: from - len, to: from }).insertContent(handlers.current.fillTemplate?.(tpl) ?? normalizeComposeHtml(tpl.html)).run();
    placeCaretAtMark(editor);
    setTemplateHit(null);
    handlers.current.onTemplate(tpl);
  };

  // Caret and focus when the editor appears (first time, or again after it was moved on screen).
  const startRef = useRef({ autoFocus, initialSelection });
  useEffect(() => {
    if (!editor || editor.isDestroyed) return;
    const start = startRef.current;
    const size = editor.state.doc.content.size;
    if (start.initialSelection) {
      const from = Math.max(0, Math.min(start.initialSelection.from, size));
      const to = Math.max(from, Math.min(start.initialSelection.to, size));
      editor.commands.setTextSelection({ from, to });
      if (start.autoFocus) editor.commands.focus();
    } else if (start.autoFocus) editor.commands.focus(start.autoFocus === "end" ? "end" : "start");
    handlers.current.onReady?.();
  }, [editor]);

  useImperativeHandle(
    ref,
    () => ({
      focus: () => editor?.commands.focus(),
      focusEnd: () => editor?.commands.focus("end"),
      hasFocus: () => !!editor && !editor.isDestroyed && editor.isFocused,
      getHTML: () => (editor ? toComposeHtml(editor.getJSON()) : ""),
      setHTML: (html: string) => editor?.commands.setContent(normalizeComposeHtml(html), { emitUpdate: false }),
      insertHTML: (html: string) => editor?.chain().focus().insertContent(normalizeComposeHtml(html)).run(),
      appendHTML: (html: string) => {
        if (!editor) return;
        editor.commands.insertContentAt(editor.state.doc.content.size, normalizeComposeHtml(html));
      },
      insertImage: (src: string, alt?: string) => editor?.chain().focus().setImage({ src, alt }).run(),
      replaceImageSrc: (from: string, to: string) => {
        if (!editor || editor.isDestroyed) return;
        const tr = editor.state.tr;
        let changed = false;
        editor.state.doc.descendants((node, pos) => {
          if (node.type.name === "image" && node.attrs.src === from) {
            tr.setNodeMarkup(pos, undefined, { ...node.attrs, src: to });
            changed = true;
          }
        });
        if (changed) editor.view.dispatch(tr.setMeta("addToHistory", false));
      },
      isEmpty: () => editor?.isEmpty ?? true,
      editor,
    }),
    [editor],
  );

  const font = composeFontByKey(composeFont);
  const style = font || composeFontSize ? { fontFamily: font?.stack, fontSize: composeFontSize ? `${composeFontSize}px` : undefined } : undefined;

  return (
    <div className="editor" style={style}>
      <EditorContent editor={editor} />
      {templateHit && (
        <div className="template-hint" role="status">
          <span>
            {t("Insert template")} <strong>{templateHit.name}</strong>
          </span>
          <kbd className="kbd">Tab</kbd>
        </div>
      )}
    </div>
  );
});
