import { Placeholder } from "@tiptap/extension-placeholder";
import { EditorContent, useEditor, type Editor, type UseEditorOptions } from "@tiptap/react";
import { StarterKit } from "@tiptap/starter-kit";
import { templateAtCaret } from "@postern/core";
import type { Template } from "@postern/protocol";
import { Bold, Italic, Link2, List, ListOrdered, Quote, Strikethrough, Underline, X } from "lucide-react";
import { forwardRef, useEffect, useImperativeHandle, useMemo, useRef, useState } from "react";
import { cx, IconButton } from "../../components/ui";
import { t } from "../../lib/i18n";
import { MailImage } from "./editorImage";
import { normalizeLink } from "./links";
import { pasteTakesFiles } from "./paste";
import { placeCaretAtMark } from "./templateInsert";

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
}

/** Rich text editor (TipTap) with markdown shortcuts, pasted images, and ;shortcut templates. */
export const MailEditor = forwardRef<EditorHandle, Props>(function MailEditor({ initialHTML, placeholder, onChange, onSend, onFiles, templates, onTemplate, fillTemplate, sendOnEnter, autoFocus, initialSelection, onSelection, onReady }, ref) {
  const [templateHit, setTemplateHit] = useState<Template | null>(null);
  const hitRef = useRef<Template | null>(null);
  hitRef.current = templateHit;
  const handlers = useRef({ onSend, onFiles, onChange, onTemplate, fillTemplate, templates, sendOnEnter, onSelection, onReady });
  handlers.current = { onSend, onFiles, onChange, onTemplate, fillTemplate, templates, sendOnEnter, onSelection, onReady };
  const applyRef = useRef<(tpl: Template) => void>(() => undefined);

  const extensions = useMemo(
    () => [
      StarterKit.configure({ heading: { levels: [2, 3] }, link: { openOnClick: false, autolink: true, defaultProtocol: "https", HTMLAttributes: { rel: "noopener noreferrer" } } }),
      MailImage,
      Placeholder.configure({ placeholder: placeholder ?? t("Write your message…") }),
    ],
    [placeholder],
  );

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
    content: initialHTML,
    autofocus: false,
    immediatelyRender: true,
    shouldRerenderOnTransaction: false,
    editorProps,
    onUpdate: ({ editor: ed }) => {
      handlers.current.onChange(ed.getHTML());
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
    editor.chain().focus().deleteRange({ from: from - len, to: from }).insertContent(handlers.current.fillTemplate?.(tpl) ?? tpl.html).run();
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
      getHTML: () => editor?.getHTML() ?? "",
      setHTML: (html: string) => editor?.commands.setContent(html, { emitUpdate: false }),
      insertHTML: (html: string) => editor?.chain().focus().insertContent(html).run(),
      appendHTML: (html: string) => {
        if (!editor) return;
        editor.commands.insertContentAt(editor.state.doc.content.size, html);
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

  return (
    <div className="editor">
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

export function FormatBar({ editor }: { editor: Editor | null }) {
  const [, force] = useState(0);
  /** null: the buttons. A string: the link field, with what is typed in it. */
  const [link, setLink] = useState<string | null>(null);
  const [linkError, setLinkError] = useState(false);
  const linkInput = useRef<HTMLInputElement>(null);
  const editing = link !== null;

  useEffect(() => {
    if (!editor) return;
    const update = () => force((n) => n + 1);
    editor.on("selectionUpdate", update);
    editor.on("transaction", update);
    return () => {
      editor.off("selectionUpdate", update);
      editor.off("transaction", update);
    };
  }, [editor]);

  const closeLink = (refocus = true) => {
    setLink(null);
    setLinkError(false);
    if (refocus) editor?.commands.focus();
  };

  // Esc in the link field closes the field and nothing else — not the composer, and not a
  // dialog the editor sits in (which listens on the document, before any handler on the field).
  useEffect(() => {
    if (!editing) return;
    linkInput.current?.focus();
    linkInput.current?.select();
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.target !== linkInput.current) return;
      e.stopPropagation();
      e.preventDefault();
      setLink(null);
      setLinkError(false);
      editor?.commands.focus();
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [editing, editor]);

  if (!editor) return null;

  const btn = (label: string, keys: string | undefined, active: boolean, run: () => void, icon: React.ReactNode) => (
    <IconButton size="sm" label={label} keys={keys} active={active} aria-pressed={active} onMouseDown={(e) => e.preventDefault()} onClick={run} tipSide="top">
      {icon}
    </IconButton>
  );

  const hasLink = editor.isActive("link");

  const applyLink = () => {
    const typed = (link ?? "").trim();
    if (!typed) {
      editor.chain().focus().extendMarkRange("link").unsetLink().run();
      closeLink(false);
      return;
    }
    const href = normalizeLink(typed);
    if (!href) {
      setLinkError(true);
      return;
    }
    if (editor.state.selection.empty && !hasLink) {
      // Nothing selected: the link itself becomes the text.
      editor.chain().focus().insertContent({ type: "text", text: typed, marks: [{ type: "link", attrs: { href } }] }).run();
    } else editor.chain().focus().extendMarkRange("link").setLink({ href }).run();
    closeLink(false);
  };

  if (editing) {
    return (
      <div className="format-bar format-link" role="group" aria-label={t("Link")}>
        <input
          ref={linkInput}
          className="input input-sm format-link-input"
          value={link}
          onChange={(e) => {
            setLink(e.target.value);
            setLinkError(false);
          }}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              e.stopPropagation();
              applyLink();
            }
          }}
          placeholder={t("Paste or type a link")}
          aria-label={t("Link address")}
          aria-invalid={linkError ? true : undefined}
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
        />
        <button type="button" className="btn btn-sm btn-primary" onClick={applyLink}>
          {t("Apply")}
        </button>
        {hasLink && (
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => {
              editor.chain().focus().extendMarkRange("link").unsetLink().run();
              closeLink(false);
            }}
          >
            {t("Remove link")}
          </button>
        )}
        <IconButton size="sm" label={t("Cancel")} onClick={() => closeLink()} tipSide="top">
          <X />
        </IconButton>
        {linkError && (
          <span className="format-link-error" role="alert">
            {t("That is not a link.")}
          </span>
        )}
      </div>
    );
  }

  return (
    <div className={cx("format-bar")} role="toolbar" aria-label={t("Formatting")}>
      {btn(t("Bold"), "mod+b", editor.isActive("bold"), () => editor.chain().focus().toggleBold().run(), <Bold />)}
      {btn(t("Italic"), "mod+i", editor.isActive("italic"), () => editor.chain().focus().toggleItalic().run(), <Italic />)}
      {btn(t("Underline"), "mod+u", editor.isActive("underline"), () => editor.chain().focus().toggleUnderline().run(), <Underline />)}
      {btn(t("Strikethrough"), undefined, editor.isActive("strike"), () => editor.chain().focus().toggleStrike().run(), <Strikethrough />)}
      <span className="format-sep" />
      {btn(t("Bulleted list"), undefined, editor.isActive("bulletList"), () => editor.chain().focus().toggleBulletList().run(), <List />)}
      {btn(t("Numbered list"), undefined, editor.isActive("orderedList"), () => editor.chain().focus().toggleOrderedList().run(), <ListOrdered />)}
      {btn(t("Quote"), undefined, editor.isActive("blockquote"), () => editor.chain().focus().toggleBlockquote().run(), <Quote />)}
      {btn(t("Link"), undefined, hasLink, () => setLink((editor.getAttributes("link").href as string | undefined) ?? ""), <Link2 />)}
    </div>
  );
}
