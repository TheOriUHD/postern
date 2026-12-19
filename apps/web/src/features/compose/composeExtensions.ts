/**
 * The composer's TipTap schema: everything in the compose HTML subset (docs/dev/COMPOSE-HTML.md)
 * and nothing else. No React here, so tests build the same editor headless.
 */
import { Extension, type AnyExtension, type Editor } from "@tiptap/core";
import { Placeholder } from "@tiptap/extension-placeholder";
import { Subscript } from "@tiptap/extension-subscript";
import { Superscript } from "@tiptap/extension-superscript";
import { Table, TableCell, TableHeader, TableRow } from "@tiptap/extension-table";
import { TextAlign } from "@tiptap/extension-text-align";
import { BackgroundColor, Color, FontFamily, FontSize, TextStyle } from "@tiptap/extension-text-style";
import { StarterKit } from "@tiptap/starter-kit";
import { MailImage } from "./editorImage";
import { MAX_INDENT, indentLevel, parseStyle } from "./composeHtml";

const INDENTED = ["paragraph", "heading"];

/** Indent levels (margin-left, 40px a level) on paragraphs and headings, and the cite marker on quotes. */
export const ComposeBlockAttributes = Extension.create({
  name: "composeBlockAttributes",
  addGlobalAttributes() {
    return [
      {
        types: INDENTED,
        attributes: {
          indent: {
            default: 0,
            parseHTML: (el) => {
              let px: string | undefined;
              for (const [p, v] of parseStyle(el.getAttribute("style"))) if (p === "margin-left" || p === "padding-left") px = v;
              return indentLevel(px);
            },
            renderHTML: (attrs) => (attrs.indent ? { style: `margin-left:${Number(attrs.indent) * 40}px` } : {}),
          },
        },
      },
      {
        types: ["blockquote"],
        attributes: {
          cite: {
            default: false,
            parseHTML: (el) => el.getAttribute("type") === "cite",
            renderHTML: (attrs) => (attrs.cite ? { type: "cite" } : {}),
          },
        },
      },
    ];
  },
  addKeyboardShortcuts() {
    return {
      // Lists nest with Tab (ListKeymap); elsewhere Tab indents a paragraph only when asked with Mod-].
      "Mod-]": () => indent(this.editor, 1),
      "Mod-[": () => indent(this.editor, -1),
      "Mod-\\": () => clearFormatting(this.editor),
      // Backspace on an empty quoted line takes the quote off.
      Backspace: () => unquoteEmptyLine(this.editor),
    };
  },
});

/** Lifts an empty quoted line at the caret out of its quote; false anywhere else. */
export function unquoteEmptyLine(editor: Editor): boolean {
  const { $from, empty } = editor.state.selection;
  if (!empty || $from.parent.content.size || $from.depth < 2 || $from.node(-1).type.name !== "blockquote") return false;
  return editor.commands.lift("blockquote");
}

/** Indent or outdent: list items nest, other blocks change their indent level. */
export function indent(editor: Editor, dir: 1 | -1): boolean {
  if (editor.isActive("listItem")) return dir > 0 ? editor.chain().focus().sinkListItem("listItem").run() : editor.chain().focus().liftListItem("listItem").run();
  const { state } = editor;
  const tr = state.tr;
  let changed = false;
  state.doc.nodesBetween(state.selection.from, state.selection.to, (node, pos) => {
    if (!INDENTED.includes(node.type.name)) return true;
    const next = Math.max(0, Math.min(MAX_INDENT, (Number(node.attrs.indent) || 0) + dir));
    if (next !== node.attrs.indent) {
      tr.setNodeMarkup(pos, undefined, { ...node.attrs, indent: next });
      changed = true;
    }
    return false;
  });
  if (changed) editor.view.dispatch(tr);
  editor.commands.focus();
  return changed;
}

/** Clear formatting (Mod-\): marks and text styles off, blocks back to plain paragraphs. */
export function clearFormatting(editor: Editor): boolean {
  return editor.chain().focus().unsetAllMarks().clearNodes().unsetTextAlign().updateAttributes("paragraph", { indent: 0 }).run();
}

export interface ComposeExtensionOptions {
  placeholder?: string;
}

export function composeExtensions(opts: ComposeExtensionOptions = {}): AnyExtension[] {
  const list: AnyExtension[] = [
    StarterKit.configure({
      heading: { levels: [1, 2, 3] },
      // An empty line the editor adds by itself would be written into the draft; the gap cursor
      // already lets the caret get below a table or list at the end.
      trailingNode: false,
      link: { openOnClick: false, autolink: true, defaultProtocol: "https", protocols: ["mailto", "tel"], HTMLAttributes: { rel: "noopener noreferrer", target: null } },
    }),
    MailImage,
    TextStyle,
    Color,
    BackgroundColor,
    FontFamily,
    FontSize,
    TextAlign.configure({ types: ["heading", "paragraph", "tableCell", "tableHeader"], alignments: ["left", "center", "right", "justify"] }),
    Subscript,
    Superscript,
    Table.configure({ resizable: false, allowTableNodeSelection: true }),
    TableRow,
    TableHeader,
    TableCell,
    ComposeBlockAttributes,
  ];
  if (opts.placeholder !== undefined) list.push(Placeholder.configure({ placeholder: opts.placeholder }));
  return list;
}
