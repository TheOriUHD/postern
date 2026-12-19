import { attachmentKind, attachmentSize, attachmentsTotal, thumbSize } from "@postern/core";
import type { Attachment } from "@postern/protocol";
import { Download, ExternalLink, File, FileArchive, FileAudio, FileImage, FileSpreadsheet, FileText, FileVideo, ImageOff, Presentation, X } from "lucide-react";
import { Dialog as RDialog } from "radix-ui";
import { useEffect, useState } from "react";
import { toast } from "sonner";
import { desktop, isDemo } from "../../app/client";
import { useMC } from "../../app/session";
import { IconButton, Spinner } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { plural, t } from "../../lib/i18n";

/**
 * URL for an attachment: direct Hub URL (cookie auth) or, in demo mode, a blob URL. null while it is being prepared.
 * `thumb`: a preview `thumb` pixels on its longer side (W-028; the server answers the original for
 * files it does not scale). Opening and downloading use the original.
 */
export function useAttachmentUrl(id: string | null, kind: "attachment" | "upload" = "attachment", thumb?: number): string | null {
  const mc = useMC();
  const direct = !!id && !isDemo && mc.api.authKind === "cookie";
  const px = kind === "attachment" ? thumb : undefined;
  const [blob, setBlob] = useState<{ id: string; px?: number; url: string } | null>(null);
  useEffect(() => {
    if (!id || direct) return;
    let revoked = false;
    let objectUrl: string | null = null;
    const load = kind === "upload" ? mc.api.uploads.blob(id) : mc.api.attachments.blob(id, { thumb: px });
    load
      .then((b) => {
        if (revoked) return;
        objectUrl = URL.createObjectURL(b);
        setBlob({ id, px, url: objectUrl });
      })
      .catch(() => undefined);
    return () => {
      revoked = true;
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    };
  }, [id, direct, mc, kind, px]);
  if (!id) return null;
  if (direct) return kind === "upload" ? mc.api.uploads.url(id) : px ? mc.api.attachments.thumbUrl(id, px) : mc.api.attachments.url(id);
  // Never the previous file's address while the next one loads.
  return blob?.id === id && blob.px === px ? blob.url : null;
}

/** The longer side of `.att-thumb` (132 × 92 CSS pixels, app.css). */
const THUMB_TILE_PX = 132;

/** "2.4 MB", or "about 2.4 MB" while the server only has an estimate (D-010). */
export const sizeText = (a: Pick<Attachment, "size" | "sizeEstimated">) => attachmentSize(a, (size) => t("about {size}", { size }));

export function iconFor(a: Pick<Attachment, "filename" | "contentType">) {
  switch (attachmentKind(a.filename, a.contentType)) {
    case "image":
      return <FileImage />;
    case "pdf":
    case "document":
      return <FileText />;
    case "spreadsheet":
      return <FileSpreadsheet />;
    case "presentation":
      return <Presentation />;
    case "archive":
      return <FileArchive />;
    case "audio":
      return <FileAudio />;
    case "video":
      return <FileVideo />;
    default:
      return <File />;
  }
}

export const previewable = (a: Attachment) => a.contentType.startsWith("image/") || a.contentType === "application/pdf";
const isCalendar = (a: Attachment) => /calendar|ics/i.test(a.contentType) || /\.ics$/i.test(a.filename);

function Thumb({ a, onOpen }: { a: Attachment; onOpen: () => void }) {
  // A preview sized for the tile at this screen's pixel density, not the whole original.
  const url = useAttachmentUrl(a.contentType.startsWith("image/") ? a.id : null, "attachment", thumbSize(THUMB_TILE_PX, window.devicePixelRatio));
  const [failed, setFailed] = useState(false);
  return (
    <button type="button" className="att-thumb" onClick={onOpen} aria-label={t("Preview {name}", { name: a.filename })} title={a.filename}>
      {failed ? <ImageOff aria-hidden className="att-thumb-off" /> : url ? <img src={url} alt="" loading="lazy" decoding="async" onError={() => setFailed(true)} /> : <Spinner size={14} />}
    </button>
  );
}

/** The address a download goes to (absolute, so the desktop app can fetch it too). */
function useDownloadHref(a: Attachment): string | null {
  const mc = useMC();
  const blobUrl = useAttachmentUrl(isDemo ? a.id : null);
  if (isDemo) return blobUrl;
  return new URL(mc.api.attachments.url(a.id, true), location.href).href;
}

export function DownloadLink({ a, className, children, label }: { a: Attachment; className?: string; children: React.ReactNode; label?: string }) {
  const href = useDownloadHref(a);
  return (
    <a className={className} href={href ?? undefined} download={a.filename} aria-label={label ?? t("Download {name}", { name: a.filename })} onClick={(e) => e.stopPropagation()} aria-disabled={!href}>
      {children}
    </a>
  );
}

/** Desktop app: open the file in the program that handles it. */
export function OpenButton({ a }: { a: Attachment }) {
  const href = useDownloadHref(a);
  const [busy, setBusy] = useState(false);
  const open = desktop as (typeof desktop & { openAttachment?: (url: string, filename?: string) => Promise<{ ok: boolean; error?: string }> }) | undefined;
  if (!open || typeof open.openAttachment !== "function" || !href) return null;
  return (
    <IconButton
      size="sm"
      label={t("Open {name}", { name: a.filename })}
      disabled={busy}
      onClick={(e) => {
        e.stopPropagation();
        setBusy(true);
        open
          .openAttachment!(href, a.filename)
          .then((r) => {
            if (!r.ok) toast.error(t("Couldn't open {name}. {reason}", { name: a.filename, reason: errorText(r.error) }));
          })
          .catch((err: unknown) => toast.error(t("Couldn't open {name}. {reason}", { name: a.filename, reason: errorText(err) })))
          .finally(() => setBusy(false));
      }}
    >
      {busy ? <Spinner size={12} /> : <ExternalLink />}
    </IconButton>
  );
}

function FileRow({ a, onPreview }: { a: Attachment; onPreview: () => void }) {
  const href = useDownloadHref(a);
  const body = (
    <>
      <span className="att-icon">{iconFor(a)}</span>
      <span className="att-text">
        <span className="att-name">{a.filename}</span>
        <span className="att-size tabular">{sizeText(a)}</span>
      </span>
    </>
  );
  return (
    <div className="att">
      {previewable(a) ? (
        <button type="button" className="att-main" onClick={onPreview} aria-label={t("Preview {name}", { name: a.filename })}>
          {body}
        </button>
      ) : (
        // Nothing to preview: the whole chip downloads the file.
        <a className="att-main" href={href ?? undefined} download={a.filename} aria-label={t("Download {name}", { name: a.filename })}>
          {body}
        </a>
      )}
      <OpenButton a={a} />
      <DownloadLink a={a} className="icon-btn icon-btn-sm">
        <Download aria-hidden />
      </DownloadLink>
    </div>
  );
}

export function AttachmentList({ attachments, hasInvite = false }: { attachments: Attachment[]; hasInvite?: boolean }) {
  // A calendar file is shown as the invite card when there is one; otherwise it is a file like any other.
  const files = attachments.filter((a) => !a.inline && !(hasInvite && isCalendar(a)));
  const [preview, setPreview] = useState<Attachment | null>(null);
  if (!files.length) return null;
  const images = files.filter((a) => a.contentType.startsWith("image/"));
  const others = files.filter((a) => !a.contentType.startsWith("image/"));

  return (
    <div className="atts">
      <div className="atts-head">
        {plural(files.length, "{n} attachment", "{n} attachments")} · <span className="tabular">{attachmentsTotal(files, (size) => t("about {size}", { size }))}</span>
      </div>
      {images.length > 0 && (
        <div className="att-grid">
          {images.map((a) => (
            <Thumb key={a.id} a={a} onOpen={() => setPreview(a)} />
          ))}
        </div>
      )}
      {others.length > 0 && (
        <div className="att-list">
          {others.map((a) => (
            <FileRow key={a.id} a={a} onPreview={() => setPreview(a)} />
          ))}
        </div>
      )}
      <AttachmentPreview a={preview} onClose={() => setPreview(null)} />
    </div>
  );
}

export function AttachmentPreview({ a, onClose }: { a: Attachment | null; onClose: () => void }) {
  const url = useAttachmentUrl(a?.id ?? null);
  const [failed, setFailed] = useState<string | null>(null);
  return (
    <RDialog.Root open={!!a} onOpenChange={(o) => !o && onClose()}>
      <RDialog.Portal>
        <RDialog.Overlay className="dialog-overlay lightbox-overlay" />
        <RDialog.Content className="lightbox" aria-describedby={undefined}>
          <div className="lightbox-bar">
            <RDialog.Title className="lightbox-title">{a?.filename}</RDialog.Title>
            <span className="lightbox-size tabular">{a ? sizeText(a) : ""}</span>
            <span className="grow" />
            {a && <OpenButton a={a} />}
            {a && (
              <DownloadLink a={a} className="btn btn-sm">
                <Download aria-hidden /> {t("Download")}
              </DownloadLink>
            )}
            <RDialog.Close asChild>
              <IconButton label={t("Close")} keys="esc">
                <X />
              </IconButton>
            </RDialog.Close>
          </div>
          <div className="lightbox-body">
            {!a ? null : failed === a.id ? (
              <p className="muted">{t("This file can't be shown here. Download it to open it.")}</p>
            ) : !url ? (
              <Spinner label={t("Loading {name}", { name: a.filename })} />
            ) : a.contentType === "application/pdf" ? (
              <iframe key={a.id} title={a.filename} src={url} className="lightbox-pdf" />
            ) : (
              <img key={a.id} src={url} alt={a.filename} className="lightbox-img" onError={() => setFailed(a.id)} />
            )}
          </div>
        </RDialog.Content>
      </RDialog.Portal>
    </RDialog.Root>
  );
}
