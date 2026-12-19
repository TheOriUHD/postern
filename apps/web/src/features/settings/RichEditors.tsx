import { ApiError } from "@postern/core";
import { signaturePicturePath, type Identity, type SignaturePictureKind, type Template } from "@postern/protocol";
import { ImagePlus, Signature } from "lucide-react";
import { useCallback, useEffect, useRef, useState, type ComponentProps } from "react";
import { toast } from "sonner";
import { useMC } from "../../app/session";
import { Dialog, Spinner } from "../../components/ui";
import { t } from "../../lib/i18n";
import { mapImageSources } from "../compose/draftHtml";
import { FormatBar, MailEditor, type EditorHandle } from "../compose/Editor";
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

export function SignatureEditor({ identity, onSave }: { identity: Identity; onSave: (html: string) => void }) {
  const mc = useMC();
  const ref = useRef<EditorHandle>(null);
  const fileRef = useRef<HTMLInputElement>(null);
  const [dirty, setDirty] = useState(false);
  const [uploading, setUploading] = useState(0);
  const [drawing, setDrawing] = useState(false);
  const [, force] = useState(0);
  /** Where the page can't load a picture's address itself: address shown → address kept. */
  const toStored = useRef(new Map<string, string>());
  /** The signature as it was opened (or last saved), as it is stored. */
  const baseline = useRef<string | null>(null);
  /** The caret was put somewhere in the signature. */
  const placed = useRef(false);
  const stored = useCallback(() => mapImageSources(ref.current?.getHTML() ?? "", toStored.current), []);

  /** The editor is ready: note the signature as stored, and show its pictures where the page can't load them itself. */
  const live = useRef(true);
  useEffect(() => {
    live.current = true;
    return () => {
      live.current = false;
    };
  }, []);
  const onReady = () => {
    force((n) => n + 1);
    baseline.current = stored();
    void resolveSignaturePictures(mc, baseline.current).then((shown) => {
      if (!live.current) return;
      for (const [url, path] of shown) {
        toStored.current.set(url, path);
        ref.current?.replaceImageSrc(path, url);
      }
    });
  };
  // Closing the window with an unsaved signature asks first.
  useEffect(() => {
    if (!dirty) return;
    const warn = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);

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
      else ref.current?.appendHTML(html);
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
      <MailEditor
        ref={ref}
        {...plainEditorProps({
          initialHTML: identity.signatureHtml || "<p></p>",
          placeholder: t("Add a signature"),
          onChange: () => setDirty(baseline.current !== null && stored() !== baseline.current),
        })}
        onReady={onReady}
      />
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
      <div className="row-end sig-actions">
        {dirty && <span className="hint">{t("Not saved yet")}</span>}
        <button
          type="button"
          className="btn btn-sm btn-primary"
          disabled={!dirty || uploading > 0}
          onClick={() => {
            const html = stored();
            onSave(html === "<p></p>" ? "" : html);
            baseline.current = html;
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
