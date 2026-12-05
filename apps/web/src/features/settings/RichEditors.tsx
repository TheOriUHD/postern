import type { Identity, Template } from "@postern/protocol";
import { useEffect, useRef, useState, type ComponentProps } from "react";
import { toast } from "sonner";
import { useMC } from "../../app/session";
import { Dialog, Spinner } from "../../components/ui";
import { t } from "../../lib/i18n";
import { FormatBar, MailEditor, type EditorHandle } from "../compose/Editor";
import { errorMessage, savedToast } from "./common";

type EditorProps = ComponentProps<typeof MailEditor>;

/**
 * What the signature and template editors pass to the shared editor. They take no attachments, so
 * no `onFiles`: the editor then leaves pasted and dropped files to the browser, and a picture
 * copied from a web page arrives with its web address.
 */
function plainEditorProps(props: Pick<EditorProps, "initialHTML" | "placeholder" | "onChange">): EditorProps {
  return { ...props, onSend: () => undefined, templates: [], onTemplate: () => undefined };
}

/**
 * A picture file (a screenshot, a file from the computer) has no web address, and mail can't
 * carry it inside a signature or template: say so instead of silently doing nothing.
 */
function explainFiles(e: { preventDefault: () => void }, data: DataTransfer | null): void {
  if (!data?.files.length || data.types.includes("text/html")) return;
  // A dropped file would otherwise be opened by the browser in place of the app.
  e.preventDefault();
  toast(t("Pictures from your computer can't go into a signature or template. Copy a picture from a web page instead."), { id: "editor-files" });
}

export function SignatureEditor({ identity, onSave }: { identity: Identity; onSave: (html: string) => void }) {
  const ref = useRef<EditorHandle>(null);
  const [dirty, setDirty] = useState(false);
  const [, force] = useState(0);
  useEffect(() => force((n) => n + 1), []);
  // Closing the window with an unsaved signature asks first.
  useEffect(() => {
    if (!dirty) return;
    const warn = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);
  return (
    <div className="sig-editor" onPaste={(e) => explainFiles(e, e.clipboardData)} onDrop={(e) => explainFiles(e, e.dataTransfer)}>
      <FormatBar editor={ref.current?.editor ?? null} />
      <MailEditor ref={ref} {...plainEditorProps({ initialHTML: identity.signatureHtml || "<p></p>", placeholder: t("Add a signature"), onChange: () => setDirty(true) })} />
      <div className="row-end sig-actions">
        {dirty && <span className="hint">{t("Not saved yet")}</span>}
        <button
          type="button"
          className="btn btn-sm btn-primary"
          disabled={!dirty}
          onClick={() => {
            const html = ref.current?.getHTML() ?? "";
            onSave(html === "<p></p>" ? "" : html);
            setDirty(false);
          }}
        >
          {t("Save signature")}
        </button>
      </div>
    </div>
  );
}

export function TemplateEditor({ tpl, onClose }: { tpl: Template | null; onClose: () => void }) {
  const mc = useMC();
  const ref = useRef<EditorHandle>(null);
  const [name, setName] = useState(tpl?.name ?? "");
  const [shortcut, setShortcut] = useState(tpl?.shortcut ?? "");
  const [subject, setSubject] = useState(tpl?.subject ?? "");
  const [busy, setBusy] = useState(false);
  const [, force] = useState(0);
  useEffect(() => force((n) => n + 1), []);
  const save = async () => {
    if (!name.trim() || busy) return;
    setBusy(true);
    const input = { name: name.trim(), shortcut: shortcut.replace(/^;/, "") || undefined, subject: subject || undefined, html: ref.current?.getHTML() ?? "" };
    try {
      const saved = tpl ? await mc.api.templates.update(tpl.id, input) : await mc.api.templates.create(input);
      mc.store.upsert("template", saved);
      savedToast(t("Template saved"));
      onClose();
    } catch (e) {
      toast.error(t("The template wasn't saved. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && !busy && onClose()}
      outsideClose={false}
      wide
      title={tpl ? t("Edit template") : t("New template")}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose} disabled={busy}>
            {t("Cancel")}
          </button>
          <button type="button" className="btn btn-primary" onClick={() => void save()} disabled={!name.trim() || busy}>
            {busy ? <Spinner size={12} /> : null} {t("Save")}
          </button>
        </>
      }
    >
      <div className="field-row">
        <div className="field" style={{ flex: 2 }}>
          <label htmlFor="tp-name">{t("Name")}</label>
          <input id="tp-name" className="input" value={name} onChange={(e) => setName(e.target.value)} autoFocus />
        </div>
        <div className="field" style={{ flex: 1 }}>
          <label htmlFor="tp-short">{t("Shortcut")}</label>
          <input id="tp-short" className="input input-mono" value={shortcut} onChange={(e) => setShortcut(e.target.value.replace(/\s/g, ""))} placeholder=";thanks" spellCheck={false} />
        </div>
      </div>
      <div className="field">
        <label htmlFor="tp-subj">{t("Subject (optional)")}</label>
        <input id="tp-subj" className="input" value={subject} onChange={(e) => setSubject(e.target.value)} />
      </div>
      <div className="field">
        <span className="label">{t("Text")}</span>
        <div className="sig-editor" onPaste={(e) => explainFiles(e, e.clipboardData)} onDrop={(e) => explainFiles(e, e.dataTransfer)}>
          <FormatBar editor={ref.current?.editor ?? null} />
          <MailEditor ref={ref} {...plainEditorProps({ initialHTML: tpl?.html ?? "<p></p>", onChange: () => undefined })} />
        </div>
      </div>
    </Dialog>
  );
}
