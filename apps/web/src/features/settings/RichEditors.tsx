import { formatBytes, type TemplatePlaceholder } from "@postern/core";
import type { Identity, Template, Upload } from "@postern/protocol";
import { Braces, Paperclip, Plus, X } from "lucide-react";
import { useEffect, useRef, useState, type ComponentProps } from "react";
import { toast } from "sonner";
import { useHasCapability } from "../../app/hooks";
import { useMC } from "../../app/session";
import { Dialog, Menu, MenuContent, MenuItem, MenuTrigger, Spinner } from "../../components/ui";
import { currentLanguage, N_, t } from "../../lib/i18n";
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

/** The placeholders a template can use, as the menu offers them: a name and the token in the app language. */
export const PLACEHOLDER_MENU: ReadonlyArray<{ key: TemplatePlaceholder; label: string; en: string; de: string }> = [
  { key: "firstName", label: N_("First name"), en: "first name", de: "Vorname" },
  { key: "lastName", label: N_("Last name"), en: "last name", de: "Nachname" },
  { key: "name", label: N_("Full name"), en: "name", de: "Name" },
  { key: "email", label: N_("Their email address"), en: "email", de: "E-Mail" },
  { key: "myFirstName", label: N_("My first name"), en: "my first name", de: "Mein Vorname" },
  { key: "myName", label: N_("My name"), en: "my name", de: "Mein Name" },
  { key: "myEmail", label: N_("My email address"), en: "my email", de: "Meine E-Mail" },
  { key: "date", label: N_("Today's date"), en: "date", de: "Datum" },
  { key: "weekday", label: N_("Day of the week"), en: "weekday", de: "Wochentag" },
  { key: "time", label: N_("Current time"), en: "time", de: "Uhrzeit" },
  { key: "cursor", label: N_("Where the cursor goes"), en: "cursor", de: "Cursor" },
];

export function placeholderToken(p: (typeof PLACEHOLDER_MENU)[number]): string {
  return `{${currentLanguage() === "de" ? p.de : p.en}}`;
}

export function TemplateEditor({ tpl, onClose }: { tpl: Template | null; onClose: () => void }) {
  const mc = useMC();
  const ref = useRef<EditorHandle>(null);
  const subjectRef = useRef<HTMLInputElement>(null);
  const fileRef = useRef<HTMLInputElement>(null);
  const filesCap = useHasCapability("templateAttachments");
  const [name, setName] = useState(tpl?.name ?? "");
  const [shortcut, setShortcut] = useState(tpl?.shortcut ?? "");
  const [subject, setSubject] = useState(tpl?.subject ?? "");
  const [files, setFiles] = useState<Upload[]>(tpl?.attachments ?? []);
  const [uploading, setUploading] = useState(0);
  const [lastField, setLastField] = useState<"subject" | "text">("text");
  const [busy, setBusy] = useState(false);
  const [, force] = useState(0);
  useEffect(() => force((n) => n + 1), []);
  const insertPlaceholder = (token: string) => {
    const input = subjectRef.current;
    if (lastField === "subject" && input) {
      const at = input.selectionStart ?? subject.length;
      const end = input.selectionEnd ?? at;
      setSubject(subject.slice(0, at) + token + subject.slice(end));
      requestAnimationFrame(() => {
        input.focus();
        input.setSelectionRange(at + token.length, at + token.length);
      });
      return;
    }
    ref.current?.insertHTML(token.replace(/&/g, "&amp;").replace(/</g, "&lt;"));
  };
  const addFiles = async (list: File[]) => {
    setUploading((n) => n + list.length);
    for (const f of list) {
      try {
        const up = await mc.api.uploads.create(f);
        setFiles((l) => [...l, up]);
      } catch (e) {
        toast.error(t("Couldn't attach {name}", { name: f.name }), { description: errorMessage(e) });
      } finally {
        setUploading((n) => n - 1);
      }
    }
  };
  const save = async () => {
    if (!name.trim() || busy || uploading) return;
    setBusy(true);
    const input = {
      name: name.trim(),
      shortcut: shortcut.replace(/^;/, "") || undefined,
      subject: subject || undefined,
      html: ref.current?.getHTML() ?? "",
      ...(filesCap ? { attachmentIds: files.map((f) => f.id) } : {}),
    };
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
          <button type="button" className="btn btn-primary" onClick={() => void save()} disabled={!name.trim() || busy || uploading > 0}>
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
        <input ref={subjectRef} id="tp-subj" className="input" value={subject} onChange={(e) => setSubject(e.target.value)} onFocus={() => setLastField("subject")} />
      </div>
      <div className="field">
        <div className="tpl-text-head">
          <span className="label">{t("Text")}</span>
          <Menu>
            <MenuTrigger asChild>
              <button type="button" className="btn btn-sm btn-ghost" onMouseDown={(e) => e.preventDefault()}>
                <Braces aria-hidden /> {t("Insert placeholder")}
              </button>
            </MenuTrigger>
            <MenuContent align="end">
              {PLACEHOLDER_MENU.map((p) => {
                const token = placeholderToken(p);
                return (
                  <MenuItem key={p.key} right={token} onSelect={() => insertPlaceholder(token)}>
                    {t(p.label)}
                  </MenuItem>
                );
              })}
            </MenuContent>
          </Menu>
        </div>
        <div className="sig-editor" onPaste={(e) => explainFiles(e, e.clipboardData)} onDrop={(e) => explainFiles(e, e.dataTransfer)} onFocus={() => setLastField("text")}>
          <FormatBar editor={ref.current?.editor ?? null} />
          <MailEditor ref={ref} {...plainEditorProps({ initialHTML: tpl?.html ?? "<p></p>", onChange: () => undefined })} />
        </div>
        <p className="hint">{t("Placeholders like {placeholder} are filled in when you insert the template.", { placeholder: placeholderToken(PLACEHOLDER_MENU[0]!) })}</p>
      </div>
      {filesCap && (
        <div className="field">
          <span className="label">{t("Files")}</span>
          <div className="composer-atts">
            {files.map((f) => (
              <span key={f.id} className="att-chip">
                <Paperclip aria-hidden />
                <span className="att-chip-name">
                  {f.filename} <span className="muted">({formatBytes(f.size)})</span>
                </span>
                <button type="button" aria-label={t("Remove {name}", { name: f.filename })} onClick={() => setFiles((l) => l.filter((x) => x.id !== f.id))}>
                  <X aria-hidden />
                </button>
              </span>
            ))}
            {uploading > 0 && <Spinner size={12} label={t("Uploading")} />}
            <button type="button" className="btn btn-sm" onClick={() => fileRef.current?.click()}>
              <Plus aria-hidden /> {t("Add files…")}
            </button>
          </div>
          <input
            ref={fileRef}
            type="file"
            multiple
            hidden
            tabIndex={-1}
            onChange={(e) => {
              const list = [...(e.target.files ?? [])];
              e.target.value = "";
              if (list.length) void addFiles(list);
            }}
          />
        </div>
      )}
    </Dialog>
  );
}
