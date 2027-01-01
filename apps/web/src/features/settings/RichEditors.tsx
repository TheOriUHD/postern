import { ApiError, formatBytes, type TemplatePlaceholder } from "@postern/core";
import { signaturePicturePath, type Identity, type Signature as SignatureItem, type SignaturePictureKind, type Template, type Upload } from "@postern/protocol";
import { Braces, ImagePlus, Paperclip, Plus, Signature, Trash2, X } from "lucide-react";
import { useCallback, useEffect, useRef, useState, type ComponentProps } from "react";
import { toast } from "sonner";
import { useHasCapability } from "../../app/hooks";
import { useMC } from "../../app/session";
import { cx, Dialog, Menu, MenuContent, MenuItem, MenuTrigger, Spinner } from "../../components/ui";
import { currentLanguage, N_, t } from "../../lib/i18n";
import { mapImageSources } from "../compose/draftHtml";
import { FormatBar, MailEditor, type EditorHandle } from "../compose/Editor";
import { MAX_SIGNATURES, newSignatureId, signaturePatch, signatureSettings, type SignatureSettings } from "../compose/signatures";
import { isPictureFile, PictureFormatError, pictureAlt, pictureUrl, picturesLoadInPage, resolveSignaturePictures, signaturePictureHtml, uploadSignaturePicture } from "../compose/signaturePictures";
import { errorMessage, savedToast } from "./common";
import { SignaturePadDialog } from "./SignaturePad";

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
 * carry it inside a template: say so instead of silently doing nothing. (Signatures take them:
 * see `SignatureEditor`.)
 */
function explainFiles(e: { preventDefault: () => void }, data: DataTransfer | null): void {
  if (!data?.files.length || data.types.includes("text/html")) return;
  // A dropped file would otherwise be opened by the browser in place of the app.
  e.preventDefault();
  toast(t("Pictures from your computer can't go into a template. Copy a picture from a web page instead."), { id: "editor-files" });
}

/** Words for a picture that didn't make it into the signature. */
function pictureError(e: unknown): string {
  if (e instanceof PictureFormatError) return t("This picture can't be read here. Try a PNG or JPEG file.");
  if (e instanceof ApiError && (e.status === 413 || e.code === "too_large")) return t("This picture is too large for a signature. Try a smaller one.");
  return errorMessage(e);
}

/**
 * One signature's text, with pictures (added, pasted, dropped) and handwriting. `onChange` gets
 * the HTML as it is stored (picture addresses as the Hub keeps them); `onReady` the same once
 * the editor has read the signature (its own spelling of the same HTML: not a change).
 */
export function SignatureBodyEditor({ initialHTML, onChange, onReady: ready, onBusy, drawFirst }: { initialHTML: string; onChange: (html: string) => void; onReady: (html: string) => void; onBusy: (busy: boolean) => void; /** Open "Draw signature" at once; the drawing goes above the text. */ drawFirst?: boolean }) {
  const mc = useMC();
  const ref = useRef<EditorHandle>(null);
  const fileRef = useRef<HTMLInputElement>(null);
  const [uploading, setUploading] = useState(0);
  const [drawing, setDrawing] = useState(false);
  /** "Draw first": once, when the editor is there (and the dialog around it has taken its focus). */
  const drawn = useRef(false);
  const [, force] = useState(0);
  /** Where the page can't load a picture's address itself: address shown → address kept. */
  const toStored = useRef(new Map<string, string>());
  /** The caret was put somewhere in the signature. */
  const placed = useRef(false);
  const stored = useCallback(() => {
    const html = mapImageSources(ref.current?.getHTML() ?? "", toStored.current);
    return html === "<p></p>" ? "" : html;
  }, []);
  const busyRef = useRef(onBusy);
  busyRef.current = onBusy;
  useEffect(() => busyRef.current(uploading > 0), [uploading]);

  const live = useRef(true);
  useEffect(() => {
    live.current = true;
    return () => {
      live.current = false;
    };
  }, []);
  /** The editor is ready: report the signature as stored, and show its pictures where the page can't load them itself. */
  const onReady = () => {
    force((n) => n + 1);
    const html = stored();
    ready(html);
    if (drawFirst && !drawn.current) {
      drawn.current = true;
      setTimeout(() => live.current && setDrawing(true), 50);
    }
    void resolveSignaturePictures(mc, html).then((shown) => {
      if (!live.current) return;
      for (const [url, path] of shown) {
        toStored.current.set(url, path);
        ref.current?.replaceImageSrc(path, url);
      }
    });
  };

  /** Upload a picture as a signature picture and put it where the caret is. Rejects with words for a person. */
  const addPicture = async (file: File, kind: SignaturePictureKind): Promise<void> => {
    setUploading((n) => n + 1);
    try {
      const up = await uploadSignaturePicture(mc, file, kind);
      const path = signaturePicturePath(up.id);
      let src = path;
      if (!picturesLoadInPage(mc)) {
        src = await pictureUrl(mc, up.id);
        toStored.current.set(src, path);
      }
      const alt = kind === "handwriting" ? t("Handwritten signature") : pictureAlt(file.name) || t("Picture");
      const html = signaturePictureHtml(up, alt, src);
      // Where the caret was put; a signature that was never clicked into gets it at the end.
      if (placed.current) ref.current?.insertHTML(html);
      else if (drawFirst) {
        ref.current?.editor?.commands.focus("start");
        ref.current?.insertHTML(html);
        placed.current = true;
      } else ref.current?.appendHTML(html);
    } catch (e) {
      throw new Error(pictureError(e), { cause: e });
    } finally {
      setUploading((n) => n - 1);
    }
  };

  const addPictures = async (files: File[]) => {
    const pictures = files.filter(isPictureFile);
    if (pictures.length < files.length) toast(t("Only pictures can go into a signature."), { id: "editor-files" });
    for (const f of pictures) {
      try {
        await addPicture(f, "picture");
      } catch (e) {
        toast.error(t("{name} wasn't added. {reason}", { name: f.name, reason: e instanceof Error ? e.message : "" }));
      }
    }
  };

  /** A pasted or dropped picture file (a screenshot, a logo from the computer) goes in as a signature picture. */
  const takeFiles = (e: { preventDefault: () => void }, data: DataTransfer | null) => {
    if (!data?.files.length || data.types.includes("text/html")) return;
    // A dropped file would otherwise be opened by the browser in place of the app.
    e.preventDefault();
    void addPictures([...data.files]);
  };

  return (
    <div
      className="sig-editor"
      onPaste={(e) => takeFiles(e, e.clipboardData)}
      onDrop={(e) => takeFiles(e, e.dataTransfer)}
      onFocus={(e) => {
        if ((e.target as HTMLElement).closest(".editor-content")) placed.current = true;
      }}
    >
      <div className="sig-toolbar">
        <FormatBar editor={ref.current?.editor ?? null} />
        <div className="sig-tools" role="group" aria-label={t("Pictures")}>
          {uploading > 0 && <Spinner size={12} label={t("Adding the picture…")} />}
          <button type="button" className="btn btn-sm btn-ghost" onClick={() => fileRef.current?.click()}>
            <ImagePlus aria-hidden /> {t("Add picture")}
          </button>
          <button type="button" className="btn btn-sm btn-ghost" onClick={() => setDrawing(true)}>
            <Signature aria-hidden /> {t("Draw signature")}
          </button>
        </div>
      </div>
      <MailEditor ref={ref} {...plainEditorProps({ initialHTML: initialHTML || "<p></p>", placeholder: t("Add a signature"), onChange: () => onChange(stored()) })} onReady={onReady} />
      <input
        ref={fileRef}
        type="file"
        accept="image/*"
        multiple
        hidden
        onChange={(e) => {
          const files = [...(e.target.files ?? [])];
          e.target.value = "";
          void addPictures(files);
        }}
      />
      {drawing && <SignaturePadDialog onClose={() => setDrawing(false)} onPicture={(f) => addPicture(f, "handwriting")} />}
    </div>
  );
}

/**
 * An address's signatures: several named ones, which is used for new messages and which for
 * replies and forwards, and where it goes in a reply. Saved together with "Save signatures".
 * An older Hub keeps one signature per address: then there is one, for everything.
 */
export function SignatureSettingsEditor({ identity, onSave }: { identity: Identity; onSave: (change: Partial<Identity>) => Promise<unknown> }) {
  const hubHasList = identity.signatures !== undefined;
  const [state, setState] = useState<SignatureSettings>(() => signatureSettings(identity));
  const [baseline, setBaseline] = useState<SignatureSettings>(state);
  const [selected, setSelected] = useState<string>(() => state.newId || state.signatures[0]?.id || "");
  const [uploading, setUploading] = useState(false);
  const [saving, setSaving] = useState(false);
  const dirty = JSON.stringify(state) !== JSON.stringify(baseline);
  const current = state.signatures.find((x) => x.id === selected) ?? null;
  const idPrefix = `sig-${identity.id}`;

  // Closing the window with unsaved signatures asks first.
  useEffect(() => {
    if (!dirty) return;
    const warn = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);

  const setSig = (id: string, change: Partial<SignatureItem>) => setState((st) => ({ ...st, signatures: st.signatures.map((x) => (x.id === id ? { ...x, ...change } : x)) }));

  const add = () => {
    const id = newSignatureId();
    const n = state.signatures.length + 1;
    setState((st) => {
      const first = st.signatures.length === 0;
      // The first signature is used for everything, like the one signature before.
      return { ...st, signatures: [...st.signatures, { id, name: t("Signature {n}", { n }), html: "" }], ...(first ? { newId: id, replyId: id } : {}) };
    });
    setSelected(id);
  };

  const remove = (id: string) => {
    const rest = state.signatures.filter((x) => x.id !== id);
    setState((st) => ({ ...st, signatures: rest, newId: st.newId === id ? "" : st.newId, replyId: st.replyId === id ? "" : st.replyId }));
    setSelected(rest[0]?.id ?? "");
  };

  const save = async () => {
    setSaving(true);
    try {
      await onSave(signaturePatch(state, hubHasList));
      setBaseline(state);
      savedToast(t("Signatures saved"));
    } catch (e) {
      toast.error(t("The signatures weren't saved. {reason}", { reason: errorMessage(e) }));
    } finally {
      setSaving(false);
    }
  };

  const options = (
    <>
      <option value="">{t("None")}</option>
      {state.signatures.map((x) => (
        <option key={x.id} value={x.id}>
          {x.name.trim() || t("Signature")}
        </option>
      ))}
    </>
  );

  return (
    <div className="sig-set">
      {hubHasList && (
        <div className="sig-list" role="tablist" aria-label={t("Signatures")}>
          {state.signatures.map((x) => (
            <button key={x.id} type="button" role="tab" aria-selected={x.id === selected} className={cx("sig-tab", x.id === selected && "is-active")} onClick={() => setSelected(x.id)}>
              {x.name.trim() || t("Signature")}
            </button>
          ))}
          <button type="button" className="btn btn-sm btn-ghost" onClick={add} disabled={state.signatures.length >= MAX_SIGNATURES}>
            <Plus aria-hidden /> {t("Add signature")}
          </button>
        </div>
      )}
      {current ? (
        <div className="sig-one" role={hubHasList ? "tabpanel" : undefined}>
          {hubHasList && (
            <div className="sig-name-row">
              <label className="sr-only" htmlFor={`${idPrefix}-name`}>
                {t("Signature name")}
              </label>
              <input id={`${idPrefix}-name`} className="input input-sm" value={current.name} maxLength={60} onChange={(e) => setSig(current.id, { name: e.target.value })} placeholder={t("Signature name")} />
              <button type="button" className="btn btn-sm btn-ghost" onClick={() => remove(current.id)}>
                <Trash2 aria-hidden /> {t("Delete")}
              </button>
            </div>
          )}
          <SignatureBodyEditor
            key={current.id}
            initialHTML={current.html}
            onChange={(html) => setSig(current.id, { html })}
            onReady={(html) => {
              // The editor's spelling of the same signature is not a change.
              setSig(current.id, { html });
              setBaseline((b) => ({ ...b, signatures: b.signatures.map((x) => (x.id === current.id && x.html === current.html ? { ...x, html } : x)) }));
            }}
            onBusy={setUploading}
          />
        </div>
      ) : hubHasList ? (
        <p className="hint">{t("No signatures yet.")}</p>
      ) : (
        <SignatureBodyEditor
          key="new"
          initialHTML=""
          onChange={(html) => setState((st) => ({ ...st, signatures: [{ id: "sig_main", name: t("Signature"), html }], newId: "sig_main", replyId: "sig_main" }))}
          onReady={() => undefined}
          onBusy={setUploading}
        />
      )}
      {hubHasList && state.signatures.length > 0 && (
        <div className="sig-choices">
          <div className="field">
            <label htmlFor={`${idPrefix}-new`}>{t("For new messages")}</label>
            <select id={`${idPrefix}-new`} className="select select-sm" value={state.newId} onChange={(e) => setState((st) => ({ ...st, newId: e.target.value }))}>
              {options}
            </select>
          </div>
          <div className="field">
            <label htmlFor={`${idPrefix}-reply`}>{t("For replies and forwards")}</label>
            <select id={`${idPrefix}-reply`} className="select select-sm" value={state.replyId} onChange={(e) => setState((st) => ({ ...st, replyId: e.target.value }))}>
              {options}
            </select>
          </div>
          <div className="field">
            <label htmlFor={`${idPrefix}-place`}>{t("In replies, put the signature")}</label>
            <select id={`${idPrefix}-place`} className="select select-sm" value={state.placement} onChange={(e) => setState((st) => ({ ...st, placement: e.target.value === "below" ? "below" : "above" }))}>
              <option value="above">{t("Above the quoted text")}</option>
              <option value="below">{t("Below the quoted text")}</option>
            </select>
          </div>
        </div>
      )}
      <div className="row-end sig-actions">
        {dirty && <span className="hint">{t("Not saved yet")}</span>}
        <button type="button" className="btn btn-sm btn-primary" disabled={!dirty || uploading || saving} onClick={() => void save()}>
          {saving ? <Spinner size={12} /> : null} {hubHasList ? t("Save signatures") : t("Save signature")}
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
              <button type="button" className="btn btn-sm btn-ghost">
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
