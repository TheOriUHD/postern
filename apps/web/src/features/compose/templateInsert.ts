import { fillTemplate, type TemplateFillContext } from "@postern/core";
import type { Address, Contact, Identity, Template } from "@postern/protocol";
import type { Editor } from "@tiptap/react";
import { currentLanguage } from "../../lib/i18n";

/**
 * Templates with placeholders ({first name}, {Datum}, {cursor}, …): filled in from the first
 * recipient, the sending identity, the clock and the app language when inserted, with the caret
 * where {cursor} was.
 */

/** Stands in for {cursor} while the HTML goes into the editor; removed again right after. */
export const CARET_MARK = "\u2063";

/** The name to fill in for a recipient: the address book's when it has one. */
export function recipientForTemplate(to: Address | undefined, contacts: Iterable<Contact>): TemplateFillContext["to"] {
  if (!to) return null;
  const e = to.email.toLowerCase();
  for (const c of contacts) {
    if (c.name && c.emails.some((x) => x.toLowerCase() === e)) return { name: c.name, email: to.email };
  }
  return { name: to.name, email: to.email };
}

export interface FilledTemplate {
  html: string;
  subject: string | undefined;
}

export function fillTemplateFor(tpl: Template, ctx: { to: TemplateFillContext["to"]; identity: Identity | undefined; now?: Date }): FilledTemplate {
  const base: TemplateFillContext = {
    to: ctx.to,
    identity: ctx.identity ? { name: ctx.identity.name, email: ctx.identity.email } : null,
    now: ctx.now ?? new Date(),
    lang: currentLanguage(),
  };
  return {
    html: fillTemplate(tpl.html, { ...base, html: true, cursorMarker: CARET_MARK }).text,
    subject: tpl.subject ? fillTemplate(tpl.subject, base).text : undefined,
  };
}

/** After inserting filled HTML: take the caret mark out and put the caret there (if there is one). */
export function placeCaretAtMark(editor: Editor | null | undefined): void {
  if (!editor || editor.isDestroyed) return;
  const found: number[] = [];
  editor.state.doc.descendants((node, pos) => {
    if (!node.isText || !node.text) return;
    let i = node.text.indexOf(CARET_MARK);
    while (i >= 0) {
      found.push(pos + i);
      i = node.text.indexOf(CARET_MARK, i + 1);
    }
  });
  if (!found.length) return;
  const tr = editor.state.tr;
  for (const at of [...found].reverse()) tr.delete(at, at + 1);
  editor.view.dispatch(tr);
  editor.chain().focus().setTextSelection(found[0]!).run();
}
